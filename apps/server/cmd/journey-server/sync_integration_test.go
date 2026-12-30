package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres"
	pgkit "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	pgsync "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/syncer"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/syncer"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
	"git.seonology.com/seonology/seonology-journey/apps/server/migrations"
)

type syncFixture struct {
	db      *pgx.Conn
	service *syncer.Service
	tracer  *roundTrips
}

func (f syncFixture) exec(t *testing.T, ctx context.Context, sql string, args ...any) {
	t.Helper()
	_, err := f.db.Exec(ctx, sql, args...)
	must(t, err)
}

func (f syncFixture) list(t *testing.T, ctx context.Context, sub, cursor string, limit int) syncer.Page {
	t.Helper()
	page, err := f.service.ListChanges(ctx, sub, cursor, "", &limit)
	must(t, err)
	return page
}

// drain은 cursor부터 남은 쪽을 모두 적용하고 마지막 커서를 반환한다.
func (f syncFixture) drain(t *testing.T, ctx context.Context, sub, cursor string, limit int, copied map[syncer.Key]int) string {
	t.Helper()
	for {
		page := f.list(t, ctx, sub, cursor, limit)
		for _, change := range page.Changes {
			if change.Op == syncer.Delete {
				delete(copied, change.Key)
			} else {
				copied[change.Key] = *change.Version
			}
		}
		if cursor = page.NextCursor; !page.HasMore {
			return cursor
		}
	}
}

func (f syncFixture) trip(t *testing.T, ctx context.Context) domain.ID {
	t.Helper()
	id := kitID(t)
	f.exec(t, ctx, `INSERT INTO trips (id,title,start_date,end_date,status,created_by,updated_by)
		VALUES ($1,'시험','2026-12-30','2026-12-31','planning','admin-1','admin-1')`, id)
	return id
}

func TestSyncIntegration(t *testing.T) {
	ctx := integrationContext(t)
	dsn := startPostgres(t, ctx)
	f := syncFixture{tracer: new(roundTrips)}
	store, err := postgres.OpenWithTracer(ctx, dsn, migrations.Files, f.tracer)
	must(t, err)
	t.Cleanup(store.Close)
	f.db, err = pgx.Connect(ctx, dsn)
	must(t, err)
	t.Cleanup(func() { _ = f.db.Close(context.Background()) })
	for sub, name := range map[string]domain.Username{"admin-1": domain.UserSeon, "admin-2": domain.UserKkogu} {
		must(t, postgres.Users{Store: store}.Upsert(ctx, domain.User{Sub: sub, Username: name, DisplayName: string(name),
			Role: domain.RoleJourneyAdmin, HomeTZ: "Asia/Seoul", CreatedAt: time.Now().UTC()}))
	}
	f.service = &syncer.Service{Repository: pgsync.Repository{Source: store}, Phones: pgsync.Phones{Source: store}, Jobs: pgkit.Jobs{Source: store}, Sender: quietSender{}}

	t.Run("ReadsEveryEntity", func(t *testing.T) { checkSyncEntities(t, ctx, f) })
	t.Run("InitialKeepsConcurrentChanges", func(t *testing.T) { checkSyncInitial(t, ctx, f) })
	t.Run("TrashedTripHidesChildren", func(t *testing.T) { checkSyncTrash(t, ctx, f) })
	t.Run("Visibility", func(t *testing.T) { checkSyncVisibility(t, ctx, f) })
	t.Run("Phones", func(t *testing.T) { checkSyncPhones(t, ctx, f) })
	t.Run("ExpiredCursor", func(t *testing.T) { checkSyncExpired(t, ctx, f) })
}

// 8종을 한 건씩 넣고 처음 받기와 커서 뒤의 변경이 같은 본문을 주는지 확인한다.
func checkSyncEntities(t *testing.T, ctx context.Context, f syncFixture) {
	now, err := f.service.ListChanges(ctx, "admin-1", "", syncer.FromNow, nil)
	must(t, err)
	trip := f.trip(t, ctx)
	day, card, check, template, media, notice := kitID(t), kitID(t), kitID(t), kitID(t), kitID(t), kitID(t)
	f.exec(t, ctx, "INSERT INTO trip_days (id,trip_id,day_number,travel_date) VALUES ($1,$2,1,'2026-12-30')", day, trip)
	f.exec(t, ctx, `INSERT INTO plan_cards (id,trip_id,day_id,category,title,start_at,geom,cost_amount,details,created_by,updated_by)
		VALUES ($1,$2,$3,'dining','저녁',now(),ST_SetSRID(ST_MakePoint(135.5,34.7),4326)::geography,1200.50,'{}','admin-1','admin-1')`, card, trip, day)
	f.exec(t, ctx, "INSERT INTO checklists (id,trip_id,group_name,title) VALUES ($1,$2,'packing','여권')", check, trip)
	f.exec(t, ctx, `INSERT INTO checklist_templates (id,name,items,season) VALUES ($1,'겨울','[{"group":"packing","title":"장갑"}]','winter')`, template)
	f.exec(t, ctx, `INSERT INTO media_items (id,trip_id,uploader_sub,media_type,r2_original_key,sha256_hex,mime_type,byte_size,geom,ai_tags)
		VALUES ($1::uuid,$2,'admin-1','photo','media/'||$1::text,repeat('a',64),'image/jpeg',10,ST_SetSRID(ST_MakePoint(135.5,34.7),4326)::geography,'{sea}')`, media, trip)
	f.exec(t, ctx, `INSERT INTO user_settings (user_sub,settings) VALUES ('admin-1','{"locale":"ja"}')`)
	f.exec(t, ctx, `INSERT INTO notifications (id,user_sub,kind,dedup_key,params) VALUES ($1,'admin-1','trip.daily_digest','k','{"minutes":15}')`, notice)

	want := map[syncer.Key]func(any) bool{
		{Entity: syncer.Trip, ID: trip.String()}: func(v any) bool {
			d, ok := v.(domain.Trip)
			return ok && d.Title == "시험" && d.StartDate == "2026-12-30"
		},
		{Entity: syncer.TripDay, ID: day.String()}: func(v any) bool { d, ok := v.(domain.TripDay); return ok && d.TripID == trip && d.DayNumber == 1 },
		{Entity: syncer.PlanCard, ID: card.String()}: func(v any) bool {
			d, ok := v.(domain.PlanCard)
			return ok && *d.DayID == day && *d.CostAmount == 120050 && d.Geom.Lat == 34.7 && d.Geom.Lng == 135.5 && d.Details != nil
		},
		{Entity: syncer.Checklist, ID: check.String()}: func(v any) bool { d, ok := v.(domain.Checklist); return ok && d.Title == "여권" },
		{Entity: syncer.ChecklistTemplate, ID: template.String()}: func(v any) bool {
			d, ok := v.(syncer.Template)
			return ok && *d.Season == "winter" && len(d.Items) == 1 && d.Items[0].Group == domain.ChecklistPacking
		},
		{Entity: syncer.Media, ID: media.String()}: func(v any) bool {
			d, ok := v.(ports.MediaView)
			return ok && *d.Value.TripID == trip && d.Value.Geom.Lat == 34.7 && d.Value.AITags[0] == "sea"
		},
		{Entity: syncer.UserSettings, ID: "admin-1"}:       func(v any) bool { d, ok := v.(syncer.Settings); return ok && len(d.Values) > 2 },
		{Entity: syncer.Notification, ID: notice.String()}: func(v any) bool { d, ok := v.(syncer.Notice); return ok && d.Params["minutes"] == "15" },
	}
	for name, cursor := range map[string]string{"initial": "", "after cursor": now.NextCursor} {
		queries, batches := f.tracer.queries.Load(), f.tracer.batches.Load()
		page := f.list(t, ctx, "admin-1", cursor, syncer.MaxLimit)
		if trips := f.tracer.queries.Load() - queries + f.tracer.batches.Load() - batches; trips > 3 {
			t.Errorf("%s used %d round trips", name, trips)
		}
		if page.HasMore || len(page.Changes) != len(want) {
			t.Fatalf("%s: %d changes, want %d: %+v", name, len(page.Changes), len(want), page.Changes)
		}
		for _, change := range page.Changes {
			if check := want[change.Key]; check == nil || change.Op != syncer.Upsert || *change.Version != 1 || !check(change.Data) {
				t.Errorf("%s: %+v", name, change)
			}
		}
	}
}

// 쪽마다 이미 받은 여행을 고치고, 지우고, 새로 넣어도 마지막에는 서버와 같아야 한다.
func checkSyncInitial(t *testing.T, ctx context.Context, f syncFixture) {
	var trips []domain.ID
	for range 7 {
		trips = append(trips, f.trip(t, ctx))
	}
	copied := map[syncer.Key]int{}
	page := f.list(t, ctx, "admin-1", "", 2)
	for step := 0; ; step++ {
		for _, change := range page.Changes {
			copied[change.Key] = *change.Version
		}
		if !page.HasMore {
			break
		}
		if step < len(trips) {
			f.exec(t, ctx, "UPDATE trips SET title='고침',version=version+1 WHERE id=$1", trips[step])
			f.exec(t, ctx, "DELETE FROM trips WHERE id=$1", trips[len(trips)-1-step])
			f.trip(t, ctx)
		}
		page = f.list(t, ctx, "admin-1", page.NextCursor, 2)
	}
	f.drain(t, ctx, "admin-1", page.NextCursor, 3, copied)

	rows, err := f.db.Query(ctx, "SELECT id::text,version FROM trips")
	must(t, err)
	server := map[string]int{}
	var id string
	var version int
	_, err = pgx.ForEachRow(rows, []any{&id, &version}, func() error { server[id] = version; return nil })
	must(t, err)
	device := map[string]int{}
	for key, version := range copied {
		if key.Entity == syncer.Trip {
			device[key.ID] = version
		}
	}
	if fmt.Sprint(device) != fmt.Sprint(server) {
		t.Fatalf("device %v\nserver %v", device, server)
	}
}

func checkSyncTrash(t *testing.T, ctx context.Context, f syncFixture) {
	trip, day, loose := f.trip(t, ctx), kitID(t), kitID(t)
	f.exec(t, ctx, "INSERT INTO trip_days (id,trip_id,day_number,travel_date) VALUES ($1,$2,1,'2026-12-30')", day, trip)
	f.exec(t, ctx, `INSERT INTO media_items (id,uploader_sub,media_type,r2_original_key,sha256_hex,mime_type,byte_size)
		VALUES ($1::uuid,'admin-1','photo','media/'||$1::text,repeat('b',64),'image/jpeg',10)`, loose)
	copied := map[syncer.Key]int{}
	cursor := f.drain(t, ctx, "admin-1", "", 100, copied)
	tripKey, dayKey := syncer.Key{Entity: syncer.Trip, ID: trip.String()}, syncer.Key{Entity: syncer.TripDay, ID: day.String()}
	if copied[tripKey] == 0 || copied[dayKey] == 0 || copied[syncer.Key{Entity: syncer.Media, ID: loose.String()}] == 0 {
		t.Fatal("trip, day or media without a trip is missing")
	}
	f.exec(t, ctx, "UPDATE trips SET deleted_at=now(),version=version+1 WHERE id=$1", trip)
	f.exec(t, ctx, "UPDATE trip_days SET daily_note='x',version=version+1 WHERE id=$1", day)
	f.drain(t, ctx, "admin-1", cursor, 100, copied)
	fresh := map[syncer.Key]int{}
	f.drain(t, ctx, "admin-1", "", 100, fresh)
	for name, device := range map[string]map[syncer.Key]int{"changes": copied, "initial": fresh} {
		if device[tripKey] != 0 || device[dayKey] != 0 {
			t.Errorf("%s: trashed trip %d, day %d", name, device[tripKey], device[dayKey])
		}
	}
}

func checkSyncVisibility(t *testing.T, ctx context.Context, f syncFixture) {
	mine, theirs := map[syncer.Key]int{}, map[syncer.Key]int{}
	cursor := f.drain(t, ctx, "admin-1", "", 100, mine)
	notice := kitID(t)
	f.exec(t, ctx, "INSERT INTO notifications (id,user_sub,kind,dedup_key) VALUES ($1,'admin-2','x','private')", notice)
	page := f.list(t, ctx, "admin-1", cursor, 100)
	if len(page.Changes) != 0 || page.NextCursor == cursor {
		t.Fatalf("partner's notification: %+v", page)
	}
	f.drain(t, ctx, "admin-1", "", 100, mine)
	f.drain(t, ctx, "admin-2", "", 100, theirs)
	key := syncer.Key{Entity: syncer.Notification, ID: notice.String()}
	if mine[key] != 0 || theirs[key] != 1 {
		t.Fatalf("mine %d, theirs %d", mine[key], theirs[key])
	}
}

type quietSender struct{}

func (quietSender) SyncPushEnabled() bool                             { return true }
func (quietSender) SendSyncPush(context.Context, string, int64) error { return nil }

func checkSyncPhones(t *testing.T, ctx context.Context, f syncFixture) {
	phone, browser := kitID(t), kitID(t)
	f.exec(t, ctx, "INSERT INTO push_devices (id,user_sub,provider,endpoint) VALUES ($1,'admin-1','fcm','token')", phone)
	f.exec(t, ctx, "INSERT INTO push_devices (id,user_sub,provider,endpoint,p256dh,auth) VALUES ($1,'admin-1','web_push','https://push.example','p','a')", browser)
	for range 2 {
		must(t, f.service.QueuePush(ctx))
	}
	var jobs int
	must(t, f.db.QueryRow(ctx, "SELECT count(*) FROM outbox_jobs WHERE job_type=$1 AND next_run_at>now() AND payload->>'deviceId'=$2", syncer.PushJob, phone.String()).Scan(&jobs))
	if jobs != 1 {
		t.Fatalf("%d push jobs", jobs)
	}
	connected := func(want bool) {
		t.Helper()
		got, err := f.service.Phones.Phone(ctx, phone, time.Now())
		must(t, err)
		if got.Token != "token" || got.Connected != want {
			t.Fatalf("phone %+v, want connected %v", got, want)
		}
	}
	connected(false)
	f.exec(t, ctx, "INSERT INTO push_device_sessions VALUES ($1,'trip-room',now()+interval '1 minute')", phone)
	connected(false)
	f.exec(t, ctx, "INSERT INTO push_device_sessions VALUES ($1,$2,now()+interval '1 minute')", phone, syncer.SessionPrefix+"one")
	connected(true)
	must(t, f.service.Phones.ForgetPhone(ctx, phone, "changed"))
	connected(true)
	must(t, f.service.Phones.ForgetPhone(ctx, phone, "token"))
	if _, err := f.service.Phones.Phone(ctx, phone, time.Now()); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("forgotten phone: %v", err)
	}
}

func checkSyncExpired(t *testing.T, ctx context.Context, f syncFixture) {
	old, err := f.service.ListChanges(ctx, "admin-1", "", syncer.FromNow, nil)
	must(t, err)
	f.trip(t, ctx)
	boundary, err := f.service.ListChanges(ctx, "admin-1", "", syncer.FromNow, nil)
	must(t, err)
	f.trip(t, ctx)
	// system.cleanup과 같은 방식으로 마지막 한 줄만 남긴다.
	f.exec(t, ctx, "DELETE FROM sync_changes WHERE seq < (SELECT last_seq FROM sync_head)")
	f.exec(t, ctx, "UPDATE sync_head SET first_seq=last_seq")
	if _, err := f.service.ListChanges(ctx, "admin-1", old.NextCursor, "", nil); !errors.Is(err, domain.ErrCursorExpired) {
		t.Fatalf("cursor before the first sequence: %v", err)
	}
	page, err := f.service.ListChanges(ctx, "admin-1", boundary.NextCursor, "", nil)
	must(t, err)
	if len(page.Changes) != 1 {
		t.Fatalf("cursor at first_seq-1: %+v", page.Changes)
	}
}

// fcmServer는 FCM 대신 받은 메시지의 토큰과 종류를 모은다.
type fcmServer struct {
	*httptest.Server
	messages chan string
}

func newFCMServer(t *testing.T) fcmServer {
	t.Helper()
	f := fcmServer{messages: make(chan string, 20)}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/fcm-token" {
			writeFixture(w, `{"access_token":"test-fcm-access","token_type":"Bearer","expires_in":3600}`)
			return
		}
		var body struct {
			Message struct {
				Token string
				Data  map[string]string
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		f.messages <- body.Message.Token + " " + body.Message.Data["type"]
		writeFixture(w, `{"name":"projects/fixture/messages/example"}`)
	}))
	t.Cleanup(f.Close)
	return f
}

func (f fcmServer) settings(t *testing.T) []string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	must(t, err)
	account, err := json.Marshal(map[string]string{"type": "service_account", "project_id": "fixture", "client_email": "fixture@example.test",
		"private_key": string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))})
	must(t, err)
	return []string{"JOURNEY_FCM_SERVICE_ACCOUNT_JSON=" + string(account), "JOURNEY_FCM_BASE_URL=" + f.URL, "JOURNEY_FCM_TOKEN_URL=" + f.URL + "/fcm-token"}
}

func dialSync(t *testing.T, ctx context.Context, base, token, query string) *websocket.Conn {
	t.Helper()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(base, "http")+"/ws/v1/sync"+query, &websocket.DialOptions{Subprotocols: []string{"bearer", token}})
	must(t, err)
	t.Cleanup(func() { _ = conn.CloseNow() })
	return conn
}

// 서버 2대를 띄워 신호, 만료된 커서, 휴대폰 신호의 중복 방지를 확인한다.
func TestSyncServerIntegration(t *testing.T) {
	ctx := integrationContext(t)
	dsn := startPostgres(t, ctx)
	issuer, token := jwks(t)
	fcm := newFCMServer(t)
	settings := fcm.settings(t)
	one, _ := launchServer(t, ctx, dsn, issuer, minioFixture{}, settings...)
	two, _ := launchServer(t, ctx, dsn, issuer, minioFixture{}, settings...)
	waitReady(t, ctx, one)
	waitReady(t, ctx, two)
	client := apiClient{t: t, ctx: ctx, addr: one, token: token("admin-1", "seon")}
	db, err := pgx.Connect(ctx, dsn)
	must(t, err)
	t.Cleanup(func() { _ = db.Close(context.Background()) })

	var away, connected struct{ DeviceID string }
	client.request("POST", "/api/v1/push/devices", map[string]string{"provider": "fcm", "token": "away"}, 201, &away)
	client.request("POST", "/api/v1/push/devices", map[string]string{"provider": "fcm", "token": "connected"}, 201, &connected)
	var start syncPage
	client.request("GET", "/api/v1/sync/changes?from=now", nil, 200, &start)
	conns := []*websocket.Conn{dialSync(t, ctx, one, client.token, ""), dialSync(t, ctx, two, client.token, "?deviceId="+connected.DeviceID)}

	var trip struct{ Trip struct{ ID string } }
	client.request("POST", "/api/v1/trips", map[string]any{"title": "동기화", "start_date": "2026-11-29", "end_date": "2026-11-30"}, 201, &trip)
	var card struct{ ID string }
	client.request("POST", "/api/v1/trips/"+trip.Trip.ID+"/cards", map[string]any{"title": "카드", "category": "etc", "details": map[string]any{"category": "etc"}}, 201, &card)
	var last int64
	must(t, db.QueryRow(ctx, "SELECT last_seq FROM sync_head").Scan(&last))
	for i, conn := range conns {
		for {
			var signal struct{ Seq int64 }
			event(t, ctx, conn, "sync.changed", &signal)
			if signal.Seq == last {
				break
			}
			if signal.Seq > last {
				t.Fatalf("server %d: seq %d, last %d", i+1, signal.Seq, last)
			}
		}
	}
	var changes syncPage
	client.request("GET", "/api/v1/sync/changes?cursor="+start.NextCursor, nil, 200, &changes)
	if len(changes.Changes) != 4 || changes.Changes[len(changes.Changes)-1].ID != card.ID {
		t.Fatalf("changes %+v", changes.Changes)
	}

	// 신호를 보낸 뒤 휴대폰 작업을 등록하므로 두 서버가 모두 등록을 마칠 시간을 준다.
	time.Sleep(time.Second)
	var jobs, windows int
	must(t, db.QueryRow(ctx, `WITH due AS (UPDATE outbox_jobs SET next_run_at=now() WHERE job_type='push.sync' AND status='queued' RETURNING payload->>'deviceId' AS device,split_part(dedup_key,':',3) AS slot)
		SELECT count(*),count(DISTINCT slot) FROM due`).Scan(&jobs, &windows))
	if windows < 1 || jobs != 2*windows {
		t.Fatalf("%d push jobs in %d windows", jobs, windows)
	}
	deadline := time.Now().Add(15 * time.Second)
	for done := 0; done < jobs; {
		if time.Now().After(deadline) {
			t.Fatalf("%d of %d push jobs finished", done, jobs)
		}
		time.Sleep(100 * time.Millisecond)
		must(t, db.QueryRow(ctx, "SELECT count(*) FROM outbox_jobs WHERE job_type='push.sync' AND status='done'").Scan(&done))
	}
	if len(fcm.messages) != windows {
		t.Fatalf("%d messages for %d windows", len(fcm.messages), windows)
	}
	for range windows {
		if message := <-fcm.messages; message != "away sync.changed" {
			t.Fatalf("message %q", message)
		}
	}

	_, err = db.Exec(ctx, "DELETE FROM sync_changes WHERE seq < (SELECT last_seq FROM sync_head)")
	must(t, err)
	_, err = db.Exec(ctx, "UPDATE sync_head SET first_seq=last_seq")
	must(t, err)
	var expired struct{ Error struct{ Code string } }
	client.request("GET", "/api/v1/sync/changes?cursor="+start.NextCursor, nil, 410, &expired)
	if expired.Error.Code != "CURSOR_EXPIRED" {
		t.Fatalf("expired cursor: %+v", expired)
	}
}
