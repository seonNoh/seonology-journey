package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image"
	"io"
	"net/http"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gen2brain/webp"
	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
	"git.seonology.com/seonology/seonology-journey/apps/server/migrations"
)

// defectFixture는 서버 하나와 관찰용 DB 연결이다.
type defectFixture struct {
	alice, bob    apiClient
	addr, metrics string
	db            *pgx.Conn
	store         *postgres.Store
}

func (f defectFixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	_, err := f.db.Exec(f.alice.ctx, sql, args...)
	must(t, err)
}

func (f defectFixture) count(t *testing.T, sql string, args ...any) (n int) {
	t.Helper()
	must(t, f.db.QueryRow(f.alice.ctx, "SELECT count(*) FROM "+sql, args...).Scan(&n))
	return n
}

type tripFixture struct {
	Trip struct {
		ID      string
		Version int
	}
	Days []struct {
		ID     string
		Number int    `json:"day_number"`
		Date   string `json:"travel_date"`
	}
}

func (f defectFixture) trip(start, end string) tripFixture {
	f.alice.t.Helper()
	var trip tripFixture
	f.alice.request("POST", "/api/v1/trips", map[string]any{"title": "시험", "start_date": start, "end_date": end}, 201, &trip)
	return trip
}

func TestDefectsIntegration(t *testing.T) {
	ctx := integrationContext(t)
	dsn := startPostgres(t, ctx)
	storage := startMinIO(t, ctx)
	issuer, token := jwks(t)
	fcm := newFCMServer(t)
	addr, metrics := launchServer(t, ctx, dsn, issuer, minioFixture{}, append(fcm.settings(t),
		"JOURNEY_R2_ENDPOINT=http://"+storage.endpoint, "JOURNEY_R2_BUCKET="+bucket, "JOURNEY_R2_REGION=us-east-1",
		"JOURNEY_R2_ACCESS_KEY_ID="+storage.user, "JOURNEY_R2_SECRET_ACCESS_KEY="+storage.password)...)
	waitReady(t, ctx, addr)
	f := defectFixture{addr: addr, metrics: metrics,
		alice: apiClient{t: t, ctx: ctx, addr: addr, token: token("admin-1", "seon")},
		bob:   apiClient{t: t, ctx: ctx, addr: addr, token: token("admin-2", "kkogu")}}
	var err error
	f.store, err = postgres.Open(ctx, dsn, migrations.Files)
	must(t, err)
	t.Cleanup(f.store.Close)
	f.db, err = pgx.Connect(ctx, dsn)
	must(t, err)
	t.Cleanup(func() { _ = f.db.Close(context.Background()) })
	f.alice.request("GET", "/api/v1/trips", nil, 200, nil)
	f.bob.request("GET", "/api/v1/trips", nil, 200, nil)
	for _, check := range []struct {
		name string
		run  func(*testing.T, defectFixture)
	}{
		{"여행 기간과 일차 번호", checkTripPeriod},
		{"지워진 커서 뒤의 다음 쪽", checkDeletedCursor},
		{"여행 휴지통과 복구", checkTripTrash},
		{"기존 저장 요청의 동시 재전송", checkSaveKeyRace},
		{"기존 저장 요청의 응답 재전송", checkSaveKeyReplay},
		{"업로드 기록", checkUploadRecords},
		{"푸시 기기의 사용자 교체", checkPushDeviceOwner},
		{"설정의 첫 저장 동시 2건", checkSettingsRace},
		{"지표", checkMetrics},
		{"사전 요청", checkPreflight},
	} {
		t.Run(check.name, func(t *testing.T) {
			f := f
			f.alice.t, f.bob.t = t, t
			check.run(t, f)
		})
	}
}

func checkTripPeriod(t *testing.T, f defectFixture) {
	trip := f.trip("2026-11-29", "2026-12-01")
	path := "/api/v1/trips/" + trip.Trip.ID
	kept := trip.Days[0].ID
	for _, step := range []struct {
		start, end string
		dates      []string
		position   int
	}{
		{"2026-11-27", "2026-12-01", []string{"2026-11-27", "2026-11-28", "2026-11-29", "2026-11-30", "2026-12-01"}, 2},
		{"2026-11-28", "2026-11-29", []string{"2026-11-28", "2026-11-29"}, 1},
		{"2026-11-26", "2026-11-30", []string{"2026-11-26", "2026-11-27", "2026-11-28", "2026-11-29", "2026-11-30"}, 3},
	} {
		f.alice.request("PATCH", path, map[string]any{"version": trip.Trip.Version, "start_date": step.start, "end_date": step.end}, 200, nil)
		trip = tripFixture{}
		f.alice.request("GET", path, nil, 200, &trip)
		var dates []string
		for i, day := range trip.Days {
			dates = append(dates, day.Date)
			if day.Number != i+1 {
				t.Errorf("%s..%s: day %d has number %d", step.start, step.end, i+1, day.Number)
			}
		}
		if !slices.Equal(dates, step.dates) || trip.Days[step.position].ID != kept {
			t.Fatalf("%s..%s: %+v", step.start, step.end, trip.Days)
		}
	}
}

type idPage struct {
	Items      []struct{ ID string }
	NextCursor *string
}

func (p idPage) ids() []string {
	ids := make([]string, 0, len(p.Items))
	for _, item := range p.Items {
		ids = append(ids, item.ID)
	}
	return ids
}

func (f defectFixture) photo(t *testing.T, trip, sha string) domain.ID {
	t.Helper()
	id := kitID(t)
	f.exec(t, `INSERT INTO media_items (id,trip_id,uploader_sub,media_type,r2_original_key,sha256_hex,mime_type,byte_size,ai_status)
		VALUES ($1::uuid,$2,'admin-1','photo','media/'||$1::text,$3,'image/jpeg',10,'done')`, id, trip, strings.Repeat(sha, 64))
	return id
}

func checkDeletedCursor(t *testing.T, f defectFixture) {
	trip := f.trip("2026-11-29", "2026-11-29")
	path := "/api/v1/trips/" + trip.Trip.ID
	for i := range 4 {
		f.alice.request("POST", path+"/cards", map[string]any{"title": "카드", "category": "etc", "details": map[string]any{"category": "etc"}}, 201, nil)
		f.alice.request("POST", path+"/expenses", map[string]any{"category": "meal", "merchant_name": "식당", "amount": 100 + i, "currency": "JPY"}, 201, nil)
		f.alice.request("POST", path+"/checklists", map[string]any{"group_name": "packing", "title": "여권"}, 201, nil)
		f.photo(t, trip.Trip.ID, fmt.Sprint(i))
	}
	for name, list := range map[string]struct{ path, item string }{
		"cards":      {path + "/cards?", "/api/v1/cards/"},
		"expenses":   {path + "/expenses?", "/api/v1/expenses/"},
		"checklists": {path + "/checklists?", "/api/v1/checklists/"},
		"media":      {"/api/v1/media?tripId=" + trip.Trip.ID + "&", "/api/v1/media/"},
	} {
		var all, first, second idPage
		f.alice.request("GET", list.path+"limit=100", nil, 200, &all)
		f.alice.request("GET", list.path+"limit=2", nil, 200, &first)
		want := all.ids()
		if len(want) != 4 || first.NextCursor == nil || !slices.Equal(first.ids(), want[:2]) {
			t.Fatalf("%s: first page %+v of %v", name, first, want)
		}
		f.alice.request("DELETE", list.item+want[1], nil, 204, nil)
		f.alice.request("GET", list.path+"limit=2&cursor="+*first.NextCursor, nil, 200, &second)
		if !slices.Equal(second.ids(), want[2:]) || second.NextCursor != nil {
			t.Errorf("%s: second page %+v, want %v", name, second, want[2:])
		}
	}

	// 검색 벡터가 있으면 거리 순서로 이어진다. NaN이 되는 0 벡터도 섞는다.
	near := f.trip("2026-11-29", "2026-11-29")
	tripID, err := domain.ParseID(near.Trip.ID)
	must(t, err)
	for i, first := range []string{"1", "0.5", "0", "-1"} {
		id := f.photo(t, near.Trip.ID, fmt.Sprint(i))
		second := "0.2"
		if first == "0" {
			second = "0"
		}
		f.exec(t, "UPDATE media_items SET embedding=$2::text::vector WHERE id=$1", id,
			"["+first+","+second+strings.Repeat(",0", len(domain.Embedding{})-2)+"]")
	}
	query := domain.Embedding{0: 1}
	limit := 2
	search := func(limit int, cursor *string) (ids []domain.ID, next *string) {
		t.Helper()
		page, err := postgres.Media{Store: f.store}.List(f.alice.ctx, ports.MediaListQuery{TripID: &tripID,
			PageRequest: ports.PageRequest{Limit: &limit, Cursor: cursor}}, &query)
		must(t, err)
		for _, item := range page.Items {
			ids = append(ids, item.ID)
		}
		return ids, page.NextCursor
	}
	all, _ := search(100, nil)
	got, cursor := search(limit, nil)
	if len(all) != 4 || cursor == nil || !slices.Equal(got, all[:2]) {
		t.Fatalf("vector first page %v of %v", got, all)
	}
	f.exec(t, "DELETE FROM media_items WHERE id=$1", all[1])
	if got, _ = search(limit, cursor); !slices.Equal(got, all[2:]) {
		t.Errorf("vector second page %v, want %v", got, all[2:])
	}
}

type syncPage struct {
	Changes    []struct{ Entity, ID, Op string }
	NextCursor string
	HasMore    bool
}

func (f defectFixture) changes(t *testing.T, cursor string) (map[string]string, string) {
	t.Helper()
	var page syncPage
	f.alice.request("GET", "/api/v1/sync/changes?cursor="+cursor, nil, 200, &page)
	if page.HasMore {
		t.Fatal("unexpected second page")
	}
	changes := map[string]string{}
	for _, change := range page.Changes {
		changes[change.Entity+" "+change.ID] = change.Op
	}
	return changes, page.NextCursor
}

func checkTripTrash(t *testing.T, f defectFixture) {
	trip := f.trip("2026-11-29", "2026-11-30")
	path := "/api/v1/trips/" + trip.Trip.ID
	var card, check struct{ ID string }
	f.alice.request("POST", path+"/cards", map[string]any{"title": "카드", "category": "etc", "details": map[string]any{"category": "etc"}}, 201, &card)
	f.alice.request("POST", path+"/checklists", map[string]any{"group_name": "packing", "title": "여권"}, 201, &check)
	photo := f.photo(t, trip.Trip.ID, "e")
	var now syncPage
	f.alice.request("GET", "/api/v1/sync/changes?from=now", nil, 200, &now)

	f.alice.request("DELETE", path, nil, 204, nil)
	for _, hidden := range []string{path, path + "/days/" + trip.Days[0].ID} {
		f.alice.request("GET", hidden, nil, 404, nil)
	}
	f.alice.request("PATCH", "/api/v1/cards/"+card.ID, map[string]any{"version": 2, "title": "고침"}, 404, nil)
	f.alice.request("DELETE", path, nil, 404, nil)
	deleted, cursor := f.changes(t, now.NextCursor)
	entities := []string{"trip " + trip.Trip.ID, "trip_day " + trip.Days[0].ID, "trip_day " + trip.Days[1].ID,
		"plan_card " + card.ID, "checklist " + check.ID, "media " + photo.String()}
	all := func(op string) map[string]string {
		want := map[string]string{}
		for _, entity := range entities {
			want[entity] = op
		}
		return want
	}
	if want := all("delete"); !reflect.DeepEqual(deleted, want) {
		t.Fatalf("changes after deletion: %v\nwant %v", deleted, want)
	}

	key := kitID(t).String()
	var bodies [2]map[string]any
	for i := range bodies {
		status, raw := f.alice.send(t, "POST", path+"/restore", nil, http.Header{"Idempotency-Key": {key}})
		if status != 200 {
			t.Fatalf("restore %d: status %d: %s", i+1, status, raw)
		}
		must(t, json.Unmarshal(raw, &bodies[i]))
	}
	if !reflect.DeepEqual(bodies[0], bodies[1]) {
		t.Fatalf("replayed body differs: %v\n%v", bodies[0], bodies[1])
	}
	f.alice.request("POST", path+"/restore", nil, 404, nil)
	restored, _ := f.changes(t, cursor)
	if want := all("upsert"); !reflect.DeepEqual(restored, want) {
		t.Fatalf("changes after restore: %v\nwant %v", restored, want)
	}
	var cards idPage
	f.alice.request("GET", path+"/cards", nil, 200, &cards)
	if !slices.Equal(cards.ids(), []string{card.ID}) {
		t.Fatalf("cards after restore: %+v", cards)
	}

	f.alice.request("DELETE", path, nil, 204, nil)
	f.exec(t, "UPDATE trips SET deleted_at=now()-interval '31 days' WHERE id=$1", trip.Trip.ID)
	f.alice.request("POST", path+"/restore", nil, 404, nil)
}

// 같은 키의 요청이 한꺼번에 와도 한 번만 저장하고 같은 응답을 반환한다.
func checkSaveKeyRace(t *testing.T, f defectFixture) {
	trip := f.trip("2026-11-29", "2026-11-29")
	card := func(title string) map[string]any {
		return map[string]any{"title": title, "category": "etc", "details": map[string]any{"category": "etc"}}
	}
	period := func(title string) map[string]any {
		return map[string]any{"title": title, "start_date": "2026-11-29", "end_date": "2026-11-30"}
	}
	for _, c := range []struct {
		path, rows  string
		body, other map[string]any
	}{
		{"/api/v1/trips", "trips WHERE title='같은 키'", period("같은 키"), period("다른 내용")},
		{"/api/v1/trips/" + trip.Trip.ID + "/cards", "plan_cards WHERE title='같은 키'", card("같은 키"), card("다른 내용")},
	} {
		header := http.Header{"Idempotency-Key": {kitID(t).String()}}
		statuses, bodies := make([]int, 5), make([][]byte, 5)
		var wait sync.WaitGroup
		for i := range statuses {
			wait.Go(func() { statuses[i], bodies[i] = f.alice.send(t, "POST", c.path, c.body, header) })
		}
		wait.Wait()
		status, again := f.alice.send(t, "POST", c.path, c.body, header)
		for i, body := range append(bodies, again) {
			if append(statuses, status)[i] != 201 || !sameJSON(t, body, bodies[0]) {
				t.Errorf("%s request %d: %d %s\nfirst %s", c.path, i+1, append(statuses, status)[i], body, bodies[0])
			}
		}
		if rows := f.count(t, c.rows); rows != 1 {
			t.Errorf("%s saved %d rows", c.path, rows)
		}
		if status, body := f.alice.send(t, "POST", c.path, c.other, header); status != 400 || !strings.Contains(string(body), "IDEMPOTENCY_MISMATCH") {
			t.Errorf("%s with other body: %d %s", c.path, status, body)
		}
		if status, _ := f.alice.send(t, "POST", c.path, c.body, http.Header{"Idempotency-Key": {"key"}}); status != 400 {
			t.Errorf("%s with invalid key: %d", c.path, status)
		}
		// 키가 없는 1.15.1의 요청은 보낼 때마다 저장한다.
		f.alice.request("POST", c.path, c.body, 201, nil)
		if rows := f.count(t, c.rows); rows != 2 {
			t.Errorf("%s without key: %d rows", c.path, rows)
		}
	}
}

// 키를 받는 기존 저장 요청마다 두 번 보내 같은 응답이 오는지 확인한다. 두 번째에 다시 실행하면 버전 충돌이나 404가 된다.
func checkSaveKeyReplay(t *testing.T, f defectFixture) {
	trip := f.trip("2026-11-29", "2026-11-29")
	path := "/api/v1/trips/" + trip.Trip.ID
	photo := "/api/v1/media/" + f.photo(t, trip.Trip.ID, "f").String()
	replay := func(method, path string, body map[string]any, status int) string {
		t.Helper()
		key := kitID(t)
		header := http.Header{"Idempotency-Key": {key.String()}}
		var bodies [2][]byte
		for i := range bodies {
			var got int
			if got, bodies[i] = f.alice.send(t, method, path, body, header); got != status {
				t.Fatalf("%s %s request %d: %d %s", method, path, i+1, got, bodies[i])
			}
		}
		if f.count(t, "idempotency_keys WHERE key=$1 AND method=$2 AND path=$3 AND status_code=$4", key, method, path, status) != 1 {
			t.Errorf("%s %s: key was not saved", method, path)
		}
		if status == 204 {
			return ""
		}
		signed := path == photo
		if signed != (f.count(t, "idempotency_keys WHERE key=$1 AND response IS NULL", key) == 1) {
			t.Errorf("%s %s: stored response does not match signed=%v", method, path, signed)
		}
		var first struct {
			ID   string
			Trip struct{ ID string }
			URL  string `json:"original_url"`
		}
		must(t, json.Unmarshal(bodies[0], &first))
		if signed {
			var second struct {
				URL string `json:"original_url"`
			}
			must(t, json.Unmarshal(bodies[1], &second))
			if !strings.Contains(first.URL, "X-Amz-Signature") || !strings.Contains(second.URL, "X-Amz-Signature") {
				t.Errorf("%s %s: signed address is missing", method, path)
			}
			for i, url := range []string{first.URL, second.URL} {
				quoted, err := json.Marshal(url)
				must(t, err)
				bodies[i] = bytes.Replace(bodies[i], quoted, []byte(`""`), 1)
			}
		}
		if !sameJSON(t, bodies[0], bodies[1]) {
			t.Errorf("%s %s: %s\nreplayed %s", method, path, bodies[0], bodies[1])
		}
		return first.ID + first.Trip.ID
	}
	created := replay("POST", "/api/v1/trips", map[string]any{"title": "재전송", "start_date": "2026-11-29", "end_date": "2026-11-29"}, 201)
	replay("PATCH", "/api/v1/trips/"+created, map[string]any{"version": 1, "title": "고침"}, 200)
	replay("DELETE", "/api/v1/trips/"+created, nil, 204)
	replay("PATCH", path+"/days/"+trip.Days[0].ID, map[string]any{"version": 1, "daily_note": "메모"}, 200)
	card := replay("POST", path+"/cards", map[string]any{"title": "카드", "category": "transit", "day_id": trip.Days[0].ID, "cost_amount": 1200.5, "start_at": "2026-11-29T09:00:00+09:00",
		"details": map[string]any{"category": "transit", "mode": "rail"}}, 201)
	replay("POST", path+"/cards:reorder", map[string]any{"items": []map[string]any{{"card_id": card, "version": 1, "sort_order": 10}}}, 204)
	replay("PATCH", "/api/v1/cards/"+card, map[string]any{"version": 2, "title": "고침"}, 200)
	// 실패한 요청은 키를 남기지 않는다.
	failed := kitID(t)
	if status, body := f.alice.send(t, "PATCH", "/api/v1/cards/"+card, map[string]any{"version": 1, "title": "늦음"},
		http.Header{"Idempotency-Key": {failed.String()}}); status != 409 || f.count(t, "idempotency_keys WHERE key=$1", failed) != 0 {
		t.Errorf("failed request: %d %s", status, body)
	}
	replay("DELETE", "/api/v1/cards/"+card, nil, 204)
	check := replay("POST", path+"/checklists", map[string]any{"group_name": "packing", "title": "여권"}, 201)
	replay("PATCH", "/api/v1/checklists/"+check, map[string]any{"version": 1, "is_checked": true}, 200)
	replay("DELETE", "/api/v1/checklists/"+check, nil, 204)
	expense := replay("POST", path+"/expenses", map[string]any{"category": "meal", "merchant_name": "식당", "amount": 100.25, "currency": "KRW"}, 201)
	replay("PATCH", "/api/v1/expenses/"+expense, map[string]any{"version": 1, "amount": 200}, 200)
	replay("DELETE", "/api/v1/expenses/"+expense, nil, 204)
	replay("PATCH", photo, map[string]any{"version": 1, "is_favorite": true}, 200)
	replay("DELETE", photo, nil, 204)
	if f.count(t, "idempotency_keys WHERE response::text LIKE '%X-Amz-%'") != 0 {
		t.Error("signed address was stored")
	}
}

func sameJSON(t *testing.T, one, two []byte) bool {
	t.Helper()
	var values [2]any
	for i, raw := range [][]byte{one, two} {
		if err := json.Unmarshal(raw, &values[i]); err != nil {
			t.Errorf("response %q: %v", raw, err)
			return false
		}
	}
	return reflect.DeepEqual(values[0], values[1])
}

func checkUploadRecords(t *testing.T, f defectFixture) {
	trip := f.trip("2026-11-29", "2026-11-29")
	path := "/api/v1/trips/" + trip.Trip.ID + "/media:"
	video, err := os.ReadFile("testdata/video.mp4")
	must(t, err)
	var poster bytes.Buffer
	must(t, webp.Encode(&poster, image.NewNRGBA(image.Rect(0, 0, 64, 64)), webp.Options{Quality: 80}))
	in := map[string]any{"media_type": "video", "mime_type": "video/mp4", "byte_size": len(video), "sha256_hex": fmt.Sprintf("%x", sha256.Sum256(video)),
		"poster": map[string]any{"mime_type": "image/webp", "byte_size": poster.Len()}}
	type object struct {
		Key     string `json:"object_key"`
		URL     string `json:"upload_url"`
		Headers map[string]string
	}
	var presigned struct {
		Upload struct {
			object
			ID     string `json:"media_id"`
			Poster object `json:"poster_upload"`
		}
	}
	f.alice.request("POST", path+"presign", in, 200, &presigned)
	upload := presigned.Upload
	const rows = "media_uploads WHERE media_id=$1 AND role IN ('original','poster') AND created_by='admin-1' AND expires_at>now()+interval '2 days' AND status=$2"
	if f.count(t, rows, upload.ID, "open") != 2 {
		t.Fatal("presign did not record two open uploads")
	}
	putS3Upload(t, f.alice.ctx, upload.URL, upload.Headers, video)
	putS3Upload(t, f.alice.ctx, upload.Poster.URL, upload.Poster.Headers, poster.Bytes())
	delete(in, "poster")
	in["media_id"], in["object_key"], in["poster_object_key"] = upload.ID, upload.Key, upload.Poster.Key
	f.alice.request("POST", path+"confirm", in, 200, nil)
	if f.count(t, rows, upload.ID, "done") != 2 {
		t.Fatal("confirmation did not finish the uploads")
	}
}

func checkPushDeviceOwner(t *testing.T, f defectFixture) {
	body := map[string]string{"provider": "fcm", "token": "shared-phone"}
	var first, second struct{ DeviceID string }
	f.alice.request("POST", "/api/v1/push/devices", body, 201, &first)
	id, err := domain.ParseID(first.DeviceID)
	must(t, err)
	devices := postgres.PushDevices{Store: f.store}
	for _, session := range []struct {
		id     string
		online bool
	}{{"sync:one", false}, {"trip-room", true}} {
		must(t, devices.SetPushSession(f.alice.ctx, "admin-1", id, session.id, time.Now().Add(time.Minute)))
		online, err := devices.DeviceOnline(f.alice.ctx, id, time.Now())
		must(t, err)
		if online != session.online {
			t.Errorf("online with session %s = %v", session.id, online)
		}
	}
	f.bob.request("POST", "/api/v1/push/devices", body, 201, &second)
	if second.DeviceID != first.DeviceID || f.count(t, "push_devices WHERE endpoint='shared-phone' AND user_sub='admin-2'") != 1 ||
		f.count(t, "push_device_sessions WHERE device_id=$1", first.DeviceID) != 0 {
		t.Fatal("device was not handed over")
	}
	f.alice.request("DELETE", "/api/v1/push/devices/"+first.DeviceID, nil, 404, nil)
}

func checkSettingsRace(t *testing.T, f defectFixture) {
	var settings struct {
		Version       int
		Theme, Locale string
	}
	f.alice.request("GET", "/api/v1/me/settings", nil, 200, &settings)
	if settings.Version != 1 || settings.Theme != "system" || settings.Locale != "ko" {
		t.Fatalf("default settings %+v", settings)
	}
	themes := []string{"light", "dark"}
	statuses := make([]int, len(themes))
	var wait sync.WaitGroup
	for i, theme := range themes {
		wait.Go(func() {
			statuses[i], _ = f.alice.send(t, "PATCH", "/api/v1/me/settings", map[string]any{"version": 1, "theme": theme}, nil)
		})
	}
	wait.Wait()
	winner := slices.Index(statuses, 200)
	if winner < 0 || statuses[1-winner] != 409 {
		t.Fatalf("statuses %v", statuses)
	}
	f.alice.request("GET", "/api/v1/me/settings", nil, 200, &settings)
	if settings.Version != 2 || settings.Theme != themes[winner] {
		t.Fatalf("saved settings %+v, want theme %s", settings, themes[winner])
	}
	f.bob.request("GET", "/api/v1/me/settings", nil, 200, &settings)
	if settings.Version != 1 || settings.Theme != "system" {
		t.Fatalf("partner's settings %+v", settings)
	}
}

func checkMetrics(t *testing.T, f defectFixture) {
	f.exec(t, "INSERT INTO outbox_jobs (id,job_type,payload,next_run_at) VALUES (gen_random_uuid(),'test.wait','{}',now()-interval '1 minute')")
	// 처리할 것이 없는 작업을 하나 끝내 실행 시간을 남긴다.
	f.exec(t, "INSERT INTO outbox_jobs (id,job_type,payload,next_run_at) VALUES (gen_random_uuid(),'media.delete_objects','[]',now())")
	f.alice.request("GET", "/api/v1/trips", nil, 200, nil)
	want := []string{`journey_db_pool_connections{state="total"} `, `journey_db_round_trips_count{method="GET",route="ListTrips"} `,
		`journey_job_duration_seconds_count{job_type="media.delete_objects",outcome="done"} `, `journey_job_oldest_wait_seconds{job_type="test.wait"} 6`}
	deadline := time.Now().Add(10 * time.Second)
	for {
		req, err := http.NewRequestWithContext(f.alice.ctx, http.MethodGet, f.metrics+"/metrics", nil)
		must(t, err)
		resp, err := http.DefaultClient.Do(req)
		must(t, err)
		raw, err := io.ReadAll(resp.Body)
		must(t, err)
		must(t, resp.Body.Close())
		missing := slices.DeleteFunc(slices.Clone(want), func(line string) bool { return strings.Contains(string(raw), "\n"+line) })
		if resp.StatusCode == 200 && len(missing) == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("metrics status %d, missing %v", resp.StatusCode, missing)
		}
		time.Sleep(200 * time.Millisecond)
	}
	f.exec(t, "DELETE FROM outbox_jobs WHERE job_type='test.wait'")
}

func checkPreflight(t *testing.T, f defectFixture) {
	for origin, status := range map[string]int{"https://journey.seonology.com": 204, "https://other.example": 403} {
		req, err := http.NewRequestWithContext(f.alice.ctx, http.MethodOptions, f.addr+"/api/v1/me/settings", nil)
		must(t, err)
		req.Header.Set("Origin", origin)
		req.Header.Set("Access-Control-Request-Method", "PUT")
		req.Header.Set("Access-Control-Request-Headers", "authorization,idempotency-key,if-none-match")
		resp, err := http.DefaultClient.Do(req)
		must(t, err)
		must(t, resp.Body.Close())
		methods, headers := resp.Header.Get("Access-Control-Allow-Methods"), resp.Header.Get("Access-Control-Allow-Headers")
		allowed := strings.Contains(methods, "PUT") && strings.Contains(headers, "Idempotency-Key") && strings.Contains(headers, "If-None-Match") &&
			resp.Header.Get("Access-Control-Allow-Origin") == origin
		if resp.StatusCode != status || allowed != (status == 204) {
			t.Errorf("%s: status %d, methods %q, headers %q", origin, resp.StatusCode, methods, headers)
		}
	}
}

// send는 상태 코드를 미리 정하지 않고 요청한다. 여러 고루틴에서 불러도 된다.
func (api apiClient) send(t *testing.T, method, path string, in any, header http.Header) (int, []byte) {
	t.Helper()
	var body io.Reader
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			t.Error(err)
			return 0, nil
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(api.ctx, method, api.addr+path, body)
	if err != nil {
		t.Error(err)
		return 0, nil
	}
	for name, values := range header {
		req.Header[name] = values
	}
	req.Header.Set("Authorization", "Bearer "+api.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Error(err)
		return 0, nil
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Error(err)
	}
	return resp.StatusCode, raw
}
