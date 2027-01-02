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
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres"
	pgkit "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	pgledger "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/ledger"
	pgmedia "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/media"
	pgsync "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/syncer"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/receipts"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/syncer"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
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
	t.Run("Ledger", func(t *testing.T) { checkSyncLedger(t, ctx, f, store) })
	t.Run("LedgerVisibility", func(t *testing.T) { checkSyncLedgerVisibility(t, ctx, f, store) })
	t.Run("Places", func(t *testing.T) { checkSyncPlaces(t, ctx, f) })
	t.Run("PlaceVisibility", func(t *testing.T) { checkSyncPlaceVisibility(t, ctx, f, store) })
	t.Run("MediaAndAlbums", func(t *testing.T) { checkSyncMedia(t, ctx, f, store) })
	t.Run("Tracks", func(t *testing.T) { checkSyncTracks(t, ctx, f, store) })
	t.Run("Phones", func(t *testing.T) { checkSyncPhones(t, ctx, f) })
	t.Run("ExpiredCursor", func(t *testing.T) { checkSyncExpired(t, ctx, f) })
}

// seededRows는 마이그레이션이 넣는 분류 38건, 가구 설정 1건, 결제 알림 규칙 1건이다. 처음 받기에만 나온다.
const seededRows = 38 + 1 + 1

// 2단계까지의 8종과 5단계의 2종을 한 건씩 넣고 처음 받기와 커서 뒤의 변경이 같은 본문을 주는지 확인한다.
func checkSyncEntities(t *testing.T, ctx context.Context, f syncFixture) {
	now, err := f.service.ListChanges(ctx, "admin-1", "", syncer.FromNow, nil)
	must(t, err)
	trip := f.trip(t, ctx)
	day, card, check, template, photo, notice, album, track := kitID(t), kitID(t), kitID(t), kitID(t), kitID(t), kitID(t), kitID(t), kitID(t)
	f.exec(t, ctx, "INSERT INTO trip_days (id,trip_id,day_number,travel_date) VALUES ($1,$2,1,'2026-12-30')", day, trip)
	f.exec(t, ctx, `INSERT INTO plan_cards (id,trip_id,day_id,category,title,start_at,geom,cost_amount,details,created_by,updated_by)
		VALUES ($1,$2,$3,'dining','저녁',now(),ST_SetSRID(ST_MakePoint(135.5,34.7),4326)::geography,1200.50,'{}','admin-1','admin-1')`, card, trip, day)
	f.exec(t, ctx, "INSERT INTO checklists (id,trip_id,group_name,title) VALUES ($1,$2,'packing','여권')", check, trip)
	f.exec(t, ctx, `INSERT INTO checklist_templates (id,name,items,season) VALUES ($1,'겨울','[{"group":"packing","title":"장갑"}]','winter')`, template)
	f.exec(t, ctx, `INSERT INTO media_items (id,trip_id,uploader_sub,media_type,r2_original_key,sha256_hex,mime_type,byte_size,geom,ai_tags)
		VALUES ($1::uuid,$2,'admin-1','photo','media/'||$1::text,repeat('a',64),'image/jpeg',10,ST_SetSRID(ST_MakePoint(135.5,34.7),4326)::geography,'{sea}')`, photo, trip)
	f.exec(t, ctx, `INSERT INTO user_settings (user_sub,settings) VALUES ('admin-1','{"locale":"ja"}')`)
	f.exec(t, ctx, `INSERT INTO notifications (id,user_sub,kind,dedup_key,params) VALUES ($1,'admin-1','trip.daily_digest','k','{"minutes":15}')`, notice)
	f.exec(t, ctx, "INSERT INTO albums (id,title,trip_id,created_by) VALUES ($1,'앨범',$2,'admin-2')", album, trip)
	f.exec(t, ctx, "INSERT INTO album_items (album_id,media_id,position) VALUES ($1,$2,1)", album, photo)
	f.exec(t, ctx, `INSERT INTO trip_tracks (id,trip_id,user_sub,mode,started_at,ended_at,geom,distance_m)
		VALUES ($1,$2,'admin-2','walk','2026-12-30T01:00:00Z','2026-12-30T02:00:00Z',ST_LineFromEncodedPolyline('_p~iF~ps|U_ulLnnqC',5)::geography,7)`, track, trip)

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
		{Entity: syncer.Media, ID: photo.String()}: func(v any) bool {
			d, ok := v.(ports.MediaView)
			return ok && *d.Value.TripID == trip && d.Value.Geom.Lat == 34.7 && d.Value.AITags[0] == "sea" && d.Value.OriginalState == domain.OriginalStored && d.Value.ProcessingStatus == domain.ProcessingReady
		},
		{Entity: syncer.Album, ID: album.String()}: func(v any) bool {
			d, ok := v.(media.Album)
			return ok && d.CreatedBy == "admin-2" && *d.TripID == trip && slices.Equal(d.MediaIDs, []domain.ID{photo})
		},
		{Entity: syncer.Track, ID: track.String()}: func(v any) bool {
			d, ok := v.(media.Track)
			return ok && d.UserSub == "admin-2" && d.TripID == trip && d.Polyline == "_p~iF~ps|U_ulLnnqC" && d.DistanceM == 7
		},
		{Entity: syncer.UserSettings, ID: "admin-1"}:       func(v any) bool { d, ok := v.(syncer.Settings); return ok && len(d.Values) > 2 },
		{Entity: syncer.Notification, ID: notice.String()}: func(v any) bool { d, ok := v.(syncer.Notice); return ok && d.Params["minutes"] == "15" },
	}
	for name, cursor := range map[string]string{"initial": "", "after cursor": now.NextCursor} {
		seeded := map[syncer.Entity]int{}
		queries, batches := f.tracer.queries.Load(), f.tracer.batches.Load()
		page := f.list(t, ctx, "admin-1", cursor, syncer.MaxLimit)
		if trips := f.tracer.queries.Load() - queries + f.tracer.batches.Load() - batches; trips > 3 {
			t.Errorf("%s used %d round trips", name, trips)
		}
		rows := len(want)
		if cursor == "" {
			rows += seededRows
		}
		if page.HasMore || len(page.Changes) != rows {
			t.Fatalf("%s: %d changes, want %d: %+v", name, len(page.Changes), rows, page.Changes)
		}
		for _, change := range page.Changes {
			if change.Entity == syncer.Category || change.Entity == syncer.HouseholdSettings || change.Entity == syncer.CaptureRule {
				seeded[change.Entity]++
				continue
			}
			if check := want[change.Key]; check == nil || change.Op != syncer.Upsert || *change.Version != 1 || !check(change.Data) {
				t.Errorf("%s: %+v", name, change)
			}
		}
		if cursor == "" && (seeded[syncer.Category] != 38 || seeded[syncer.HouseholdSettings] != 1 || seeded[syncer.CaptureRule] != 1) || cursor != "" && len(seeded) != 0 {
			t.Errorf("%s: seeded rows %v", name, seeded)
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

// ledgerFixture는 실제 가계부 서비스로 자료를 저장한다. 영수증과 수집한 결제는 SQL로 넣는다.
type ledgerFixture struct {
	syncFixture
	*ledger.Service
	card, food domain.ID
}

func newLedgerFixture(t *testing.T, ctx context.Context, f syncFixture, store *postgres.Store) ledgerFixture {
	t.Helper()
	repo := pgledger.Repository{Source: store}
	l := ledgerFixture{syncFixture: f, card: kitID(t), Service: &ledger.Service{Tx: store, Settings: repo, Accounts: repo, Categories: repo, Merchants: repo,
		Rules: repo, Transactions: repo, History: repo, Budgets: repo, Rates: repo}}
	_, err := l.CreateAccount(ctx, "admin-1", ledger.AccountInput{ID: l.card, Name: "공동 카드", Kind: ledger.AccountCreditCard, Currency: "JPY"})
	must(t, err)
	must(t, f.db.QueryRow(ctx, "SELECT id FROM ledger_categories WHERE code='food.grocery'").Scan(&l.food))
	return l
}

func (f ledgerFixture) spend(t *testing.T, ctx context.Context, sub, merchant string, minor int64, at time.Time, visibility ledger.Visibility) ledger.Transaction {
	t.Helper()
	tx, err := f.Create(ctx, sub, ledger.TransactionInput{ID: kitID(t), Type: ledger.TypeExpense, OccurredAt: at, OccurredTZ: "Asia/Tokyo",
		Total: money.Money{Minor: minor, Currency: "JPY"}, MerchantName: &merchant, AccountID: &f.card, CategoryID: &f.food, Visibility: &visibility})
	must(t, err)
	return tx
}

// receipt는 사진 한 장과 영수증 한 장이 있는 스캔을 거래에 붙인다.
func (f ledgerFixture) receipt(t *testing.T, ctx context.Context, sub string, tx domain.ID, visibility ledger.Visibility) (scan, receipt domain.ID) {
	t.Helper()
	scan, receipt = kitID(t), kitID(t)
	f.exec(t, ctx, "INSERT INTO receipt_scans (id,source,owner_sub,visibility,state,raw_result) VALUES ($1,'camera',$2,$3,'done','{}')", scan, sub, visibility)
	f.exec(t, ctx, `INSERT INTO receipt_files (id,scan_id,page,r2_key,mime_type,byte_size,sha256_hex)
		VALUES ($1,$2::uuid,1,'receipts/'||$2::text,'image/jpeg',10,repeat('c',64))`, kitID(t), scan)
	f.exec(t, ctx, `INSERT INTO receipts (id,scan_id,seq,pages,owner_sub,visibility,transaction_id,merchant_name,total_minor,currency,issued_on,review_state)
		VALUES ($1,$2,1,'{1}',$3,$4,$5,'가게',1200,'JPY','2026-12-10','confirmed')`, receipt, scan, sub, visibility, tx)
	return scan, receipt
}

// 가계부와 영수증 9종의 본문이 처음 받기와 커서 뒤의 변경에서 같고, 예산의 이월이 예산 목록과 같은지 확인한다.
func checkSyncLedger(t *testing.T, ctx context.Context, f syncFixture, store *postgres.Store) {
	// 예산의 분류와 주인마다 지난 지출이 다르므로 이월을 모두 비교한다.
	now, err := f.service.ListChanges(ctx, "admin-1", "", syncer.FromNow, nil)
	must(t, err)
	l := newLedgerFixture(t, ctx, f, store)
	at := time.Date(2026, 12, 10, 3, 0, 0, 0, time.UTC)
	tx := l.spend(t, ctx, "admin-1", "동기화 가게", 1200, at, ledger.VisibilityShared)
	l.spend(t, ctx, "admin-1", "동기화 가게", 700, at, ledger.VisibilityPrivate)
	l.spend(t, ctx, "admin-2", "동기화 가게", 5000, at, ledger.VisibilityPrivate)
	l.spend(t, ctx, "admin-2", "동기화 가게", 300, at.AddDate(0, -1, 0), ledger.VisibilityShared)
	scan, receipt := l.receipt(t, ctx, "admin-1", tx.ID, ledger.VisibilityShared)
	rule, err := l.CreateRule(ctx, "admin-1", ledger.CategoryRuleInput{ID: kitID(t), Field: "merchant", Operator: "equals", Value: "동기화 규칙", CategoryID: l.food})
	must(t, err)
	f.exec(t, ctx, "UPDATE household_settings SET month_start_day=5,version=version+1")
	t.Cleanup(func() { f.exec(t, ctx, "UPDATE household_settings SET month_start_day=1,version=version+1") })
	var parent domain.ID
	must(t, f.db.QueryRow(ctx, "SELECT parent_id FROM ledger_categories WHERE id=$1", l.food).Scan(&parent))
	me, both, surplus := "admin-1", ledger.RolloverBoth, ledger.RolloverSurplus
	yen := func(minor int64) money.Money { return money.Money{Minor: minor, Currency: "JPY"} }
	for _, month := range []domain.Date{"2026-11-01", "2026-12-01", "2027-01-01"} {
		_, err := l.ReplaceBudgets(ctx, me, ledger.BudgetReplace{Month: &month, Budgets: []ledger.BudgetInput{
			{Amount: yen(1000), Rollover: &both}, {CategoryID: &parent, Amount: yen(2000), Rollover: &surplus},
			{CategoryID: &l.food, OwnerSub: &me, Amount: yen(600), Rollover: &both}, {CategoryID: &l.food, Amount: yen(400)}}})
		must(t, err)
	}

	queries, batches := f.tracer.queries.Load(), f.tracer.batches.Load()
	changed := f.list(t, ctx, me, now.NextCursor, syncer.MaxLimit)
	if trips := f.tracer.queries.Load() - queries + f.tracer.batches.Load() - batches; trips > 3 {
		t.Errorf("ledger changes used %d round trips", trips)
	}
	fresh := map[syncer.Key]any{}
	for cursor, more := "", true; more; {
		page := f.list(t, ctx, me, cursor, 1) // 모든 종류가 한 번씩 쪽의 마지막이 된다.
		for _, change := range page.Changes {
			fresh[change.Key] = change.Data
		}
		cursor, more = page.NextCursor, page.HasMore
	}
	found := map[syncer.Entity]int{}
	data := map[syncer.Key]any{}
	for _, change := range changed.Changes {
		found[change.Entity]++
		data[change.Key] = change.Data
		if change.Op != syncer.Upsert || !reflect.DeepEqual(change.Data, fresh[change.Key]) {
			t.Errorf("%v %s: %+v, initial %+v", change.Key, change.Op, change.Data, fresh[change.Key])
		}
	}
	// 거래는 공동 2건과 내 개인 거래 1건이다.
	want := map[syncer.Entity]int{syncer.HouseholdSettings: 1, syncer.Account: 1, syncer.Merchant: 1, syncer.CategoryRule: 1, syncer.Budget: 12,
		syncer.Transaction: 3, syncer.ReceiptScan: 1, syncer.Receipt: 1}
	if !reflect.DeepEqual(found, want) {
		t.Errorf("changes %v, want %v", found, want)
	}
	key := func(entity syncer.Entity, id fmt.Stringer) syncer.Key {
		return syncer.Key{Entity: entity, ID: id.String()}
	}
	if v, ok := data[syncer.Key{Entity: syncer.HouseholdSettings, ID: "1"}].(ledger.HouseholdSettings); !ok || v.MonthStartDay != 5 {
		t.Errorf("household settings %+v", v)
	}
	if v, ok := data[key(syncer.Account, l.card)].(ledger.Account); !ok || v.BalanceMinor != -7200 {
		t.Errorf("account %+v", v)
	}
	if v, ok := data[key(syncer.CategoryRule, rule.ID)].(ledger.CategoryRule); !ok || v.CategoryID != l.food {
		t.Errorf("rule %+v", v)
	}
	if v, ok := data[key(syncer.Transaction, tx.ID)].(ledger.Transaction); !ok || len(v.Entries) != 1 || len(v.Splits) != 1 || len(v.Shares) != 2 ||
		!slices.Equal(v.ReceiptIDs, []domain.ID{receipt}) || v.Entries[0].BaseJPY+v.Splits[0].BaseJPY != 0 || *v.MerchantName != "동기화 가게" {
		t.Errorf("transaction %+v", v)
	}
	if v, ok := data[key(syncer.ReceiptScan, scan)].(receipts.Scan); !ok || !slices.Equal(v.ReceiptIDs, []domain.ID{receipt}) {
		t.Errorf("scan %+v", v)
	}
	// 이 서비스에는 저장소가 없으므로 R2 키 대신 빈 목록을 보낸다.
	if v, ok := data[key(syncer.Receipt, receipt)].(receipts.Receipt); !ok || v.TransactionID == nil || *v.TransactionID != tx.ID || len(v.Images) != 0 {
		t.Errorf("receipt %+v", v)
	}

	for _, sub := range []string{"admin-1", "admin-2"} {
		limit := 100
		page, err := l.ListBudgets(ctx, sub, ledger.BudgetQuery{PageRequest: ports.PageRequest{Limit: &limit}})
		must(t, err)
		synced := map[syncer.Key]any{}
		for _, change := range f.list(t, ctx, sub, now.NextCursor, syncer.MaxLimit).Changes {
			if change.Entity == syncer.Budget {
				synced[change.Key] = change.Data
			}
		}
		carried := 0
		for _, budget := range page.Items {
			if budget.CarriedMinor != 0 {
				carried++
			}
			if got := synced[key(syncer.Budget, budget.ID)]; !reflect.DeepEqual(got, budget) {
				t.Errorf("%s budget %+v, list %+v", sub, got, budget)
			}
		}
		if len(synced) != len(page.Items) || carried < 3 {
			t.Errorf("%s: %d synced budgets, %d listed, %d carried", sub, len(synced), len(page.Items), carried)
		}
	}

	// 여행을 휴지통에 옮기면 여행 예산도 사라진다.
	trip, budget := f.trip(t, ctx), kitID(t)
	f.exec(t, ctx, "INSERT INTO budgets (id,kind,trip_id,amount_minor,currency) VALUES ($1,'trip',$2,1000,'JPY')", budget, trip)
	copied := map[syncer.Key]int{}
	cursor := f.drain(t, ctx, me, now.NextCursor, 100, copied)
	if copied[key(syncer.Budget, budget)] == 0 {
		t.Error("trip budget is missing")
	}
	f.exec(t, ctx, "UPDATE trips SET deleted_at=now(),version=version+1 WHERE id=$1", trip)
	f.exec(t, ctx, "UPDATE budgets SET version=version+1 WHERE id=$1", budget)
	f.drain(t, ctx, me, cursor, 100, copied)
	if copied[key(syncer.Budget, budget)] != 0 {
		t.Error("budget of a trashed trip is still synced")
	}
}

// 공동에서 개인으로 바꾼 거래는 상대의 기기에서 지워지고, 그 뒤로 개인 자료는 상대에게 한 건도 가지 않아야 한다.
func checkSyncLedgerVisibility(t *testing.T, ctx context.Context, f syncFixture, store *postgres.Store) {
	l := newLedgerFixture(t, ctx, f, store)
	at := time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)
	tx := l.spend(t, ctx, "admin-1", "공개 가게", 900, at, ledger.VisibilityShared)
	scan, receipt := l.receipt(t, ctx, "admin-1", tx.ID, ledger.VisibilityShared)
	open := l.spend(t, ctx, "admin-1", "공개 가게", 100, at, ledger.VisibilityShared)
	device := map[syncer.Key]int{}
	cursor := f.drain(t, ctx, "admin-2", "", 100, device)
	switched := []syncer.Key{{Entity: syncer.Transaction, ID: tx.ID.String()}, {Entity: syncer.ReceiptScan, ID: scan.String()}, {Entity: syncer.Receipt, ID: receipt.String()}}
	for _, key := range switched {
		if device[key] == 0 {
			t.Fatalf("partner did not receive the shared %v", key)
		}
	}

	private := ledger.VisibilityPrivate
	saved, err := l.Patch(ctx, "admin-1", tx.ID, ledger.TransactionPatch{Version: tx.Version, Visibility: &private})
	must(t, err)
	if saved.Visibility != private {
		t.Fatalf("patched transaction %+v", saved)
	}
	f.exec(t, ctx, "UPDATE receipt_scans SET visibility='private',version=version+1 WHERE id=$1", scan)
	f.exec(t, ctx, "UPDATE receipts SET visibility='private',version=version+1 WHERE id=$1", receipt)
	page := f.list(t, ctx, "admin-2", cursor, syncer.MaxLimit)
	deleted := map[syncer.Key]bool{}
	for _, change := range page.Changes {
		if change.Op == syncer.Delete && change.Data == nil {
			deleted[change.Key] = true
		}
	}
	for _, key := range switched {
		if !deleted[key] {
			t.Errorf("%v was not deleted for the partner: %+v", key, page.Changes)
		}
	}
	cursor = page.NextCursor

	// 처음부터 개인인 자료, 개인으로 바꾼 뒤의 수정, 공동 거래에 붙은 개인 영수증과 수집한 결제
	secret := l.spend(t, ctx, "admin-1", "비밀 가게", 7777, at, private)
	saved, err = l.Patch(ctx, "admin-1", tx.ID, ledger.TransactionPatch{Version: saved.Version, Note: ports.PatchField[string]{Set: true, Value: new(string)}})
	must(t, err)
	hiddenScan, hiddenReceipt := l.receipt(t, ctx, "admin-1", open.ID, private)
	capture := kitID(t)
	f.exec(t, ctx, "INSERT INTO ledger_captures (id,source,dedup_key,owner_sub,transaction_id) VALUES ($1,'notification','sync','admin-1',$2)", capture, open.ID)
	account := kitID(t)
	me := "admin-1"
	_, err = l.CreateAccount(ctx, me, ledger.AccountInput{ID: account, Name: "비상금", Kind: ledger.AccountBank, Currency: "JPY", OwnerSub: &me, Visibility: &private})
	must(t, err)
	budget := kitID(t)
	f.exec(t, ctx, "INSERT INTO budgets (id,kind,month,owner_sub,amount_minor,currency) VALUES ($1,'monthly','2030-01-01','admin-1',1000,'JPY')", budget)
	f.exec(t, ctx, "UPDATE ledger_transactions SET version=version+1 WHERE id=$1", open.ID)

	mine := map[syncer.Key]any{}
	for _, change := range f.list(t, ctx, "admin-1", cursor, syncer.MaxLimit).Changes {
		mine[change.Key] = change.Data
	}
	hidden := []syncer.Key{{Entity: syncer.Transaction, ID: secret.ID.String()}, {Entity: syncer.Transaction, ID: saved.ID.String()},
		{Entity: syncer.ReceiptScan, ID: hiddenScan.String()}, {Entity: syncer.Receipt, ID: hiddenReceipt.String()},
		{Entity: syncer.Account, ID: account.String()}, {Entity: syncer.Budget, ID: budget.String()}}
	for _, key := range hidden {
		if mine[key] == nil {
			t.Errorf("the owner did not receive %v", key)
		}
	}
	openKey := syncer.Key{Entity: syncer.Transaction, ID: open.ID.String()}
	if v, ok := mine[openKey].(ledger.Transaction); !ok || !slices.Equal(v.ReceiptIDs, []domain.ID{hiddenReceipt}) || !slices.Equal(v.CaptureIDs, []domain.ID{capture}) {
		t.Errorf("owner's transaction %+v", v)
	}

	for name, start := range map[string]string{"initial": "", "changes": cursor} {
		seen := false
		for at, more := start, true; more; {
			page := f.list(t, ctx, "admin-2", at, 7)
			for _, change := range page.Changes {
				body, err := json.Marshal(change.Data)
				must(t, err)
				if slices.Contains(hidden, change.Key) || slices.Contains(switched, change.Key) {
					t.Errorf("%s: partner received %v %s", name, change.Key, change.Op)
				}
				for _, private := range []string{"비밀 가게", "비상금", tx.ID.String(), secret.ID.String(), scan.String(), receipt.String(),
					hiddenScan.String(), hiddenReceipt.String(), capture.String(), account.String(), budget.String()} {
					if strings.Contains(string(body), private) {
						t.Errorf("%s: %v contains private data %s", name, change.Key, private)
					}
				}
				if v, ok := change.Data.(ledger.Transaction); ok && change.Key == openKey {
					seen = len(v.ReceiptIDs) == 0 && len(v.CaptureIDs) == 0
				}
			}
			at, more = page.NextCursor, page.HasMore
		}
		if !seen {
			t.Errorf("%s: the shared transaction is missing or lists private attachments", name)
		}
	}
}

// placeRows는 4단계의 6종을 한 건씩 넣은 행의 번호이다.
type placeRows struct{ place, hidden, visit, dish, wish, zone domain.ID }

func (f syncFixture) placeRows(t *testing.T, ctx context.Context) placeRows {
	t.Helper()
	r := placeRows{place: kitID(t), hidden: kitID(t), visit: kitID(t), dish: kitID(t), wish: kitID(t), zone: kitID(t)}
	const point = "ST_SetSRID(ST_MakePoint(141.05,43.05),4326)::geography"
	for id, used := range map[domain.ID]bool{r.place: true, r.hidden: false} {
		f.exec(t, ctx, `INSERT INTO places (id,source,source_id,name,category,country_code,geom,in_use,spend_per_person_jpy)
			VALUES ($1::uuid,'overture',$1::uuid::text,'장소','cafe','JP',`+point+`,$2,900)`, id, used)
	}
	f.exec(t, ctx, "INSERT INTO place_profiles (place_id,memo,tags) VALUES ($1,'메모','{조용함}')", r.place)
	f.exec(t, ctx, `INSERT INTO place_visits (id,place_id,state,source,arrived_at,timezone,visited_on,place_name,geom,confidence,visitors,candidates,created_by)
		VALUES ($1,$2,'confirmed','manual','2026-12-20T03:00:00Z','Asia/Tokyo','2026-12-20','장소',`+point+`,0.9,'{admin-1}',
			jsonb_build_array(jsonb_build_object('name',jsonb_build_object('original','후보'),'catalog_id',$3::text,'confidence',0.5)),'admin-1')`, r.visit, r.place, r.hidden.String())
	f.exec(t, ctx, "INSERT INTO visit_ratings (visit_id,user_sub,stars,again) VALUES ($1,'admin-1',5,1),($1,'admin-2',4,0)", r.visit)
	f.exec(t, ctx, "INSERT INTO visit_dishes (id,visit_id,name,price_minor,currency,liked_by) VALUES ($1,$2,'메뉴',900,'JPY','{admin-1}')", r.dish, r.visit)
	f.exec(t, ctx, "INSERT INTO wish_places (id,place_id,added_by,liked_by) VALUES ($1,$2,'admin-1','{admin-1,admin-2}')", r.wish, r.place)
	f.exec(t, ctx, "INSERT INTO private_zones (id,user_sub,label,geom) VALUES ($1,'admin-1','집',"+point+")", r.zone)
	return r
}

// 4단계의 6종도 처음 받기와 커서 뒤의 변경이 같은 본문을 주고, 쓰지 않는 장소는 보내지 않는다.
func checkSyncPlaces(t *testing.T, ctx context.Context, f syncFixture) {
	now, err := f.service.ListChanges(ctx, "admin-1", "", syncer.FromNow, nil)
	must(t, err)
	r := f.placeRows(t, ctx)
	want := map[syncer.Key]func(any) bool{
		{Entity: syncer.Place, ID: r.place.String()}: func(v any) bool {
			d, ok := v.(places.SavedPlace)
			return ok && d.Name.Original == "장소" && *d.Memo == "메모" && d.Wished && d.VisitCount == 1 && *d.LastVisitedOn == "2026-12-20" &&
				*d.AverageStars == 4.5 && slices.Equal(d.AgainBy, []string{"admin-1"}) && *d.SpendPerPersonJPY == 900 && d.Geom.Lat == 43.05
		},
		{Entity: syncer.PlaceProfile, ID: r.place.String()}: func(v any) bool {
			d, ok := v.(places.Profile)
			return ok && d.PlaceID == r.place && d.Tags[0] == "조용함"
		},
		{Entity: syncer.Visit, ID: r.visit.String()}: func(v any) bool {
			d, ok := v.(places.Visit)
			return ok && *d.PlaceID == r.place && d.VisitedOn == "2026-12-20" && len(d.Ratings) == 2 && len(d.Dishes) == 1 && *d.Candidates[0].CatalogID == r.hidden && d.SpentJPY == nil
		},
		{Entity: syncer.VisitDish, ID: r.dish.String()}:   func(v any) bool { d, ok := v.(places.Dish); return ok && d.VisitID == r.visit && d.Price.Minor == 900 },
		{Entity: syncer.WishPlace, ID: r.wish.String()}:   func(v any) bool { d, ok := v.(places.Wish); return ok && d.PlaceID == r.place && len(d.LikedBy) == 2 },
		{Entity: syncer.PrivateZone, ID: r.zone.String()}: func(v any) bool { d, ok := v.(places.Zone); return ok && d.Label == "집" && d.RadiusM == 200 },
	}
	for name, cursor := range map[string]string{"initial": "", "after cursor": now.NextCursor} {
		queries, batches := f.tracer.queries.Load(), f.tracer.batches.Load()
		page := f.list(t, ctx, "admin-1", cursor, syncer.MaxLimit)
		if trips := f.tracer.queries.Load() - queries + f.tracer.batches.Load() - batches; trips > 3 {
			t.Errorf("%s used %d round trips", name, trips)
		}
		found := 0
		for _, change := range page.Changes {
			if change.ID == r.hidden.String() {
				t.Errorf("%s: a place that nobody uses was sent", name)
			}
			check := want[change.Key]
			if check == nil {
				continue
			}
			if found++; change.Op != syncer.Upsert || !check(change.Data) {
				t.Errorf("%s: %s %+v", name, change.Entity, change.Data)
			}
		}
		if found != len(want) || cursor != "" && len(page.Changes) != len(want) {
			t.Errorf("%s: %d of %d rows, %d changes", name, found, len(want), len(page.Changes))
		}
	}
}

func checkSyncPlaceVisibility(t *testing.T, ctx context.Context, f syncFixture, store *postgres.Store) {
	r := f.placeRows(t, ctx)
	mine, theirs := map[syncer.Key]int{}, map[syncer.Key]int{}
	zone := syncer.Key{Entity: syncer.PrivateZone, ID: r.zone.String()}
	f.drain(t, ctx, "admin-1", "", 100, mine)
	cursor := f.drain(t, ctx, "admin-2", "", 100, theirs)
	if mine[zone] != 1 || theirs[zone] != 0 {
		t.Fatalf("zone: mine %d, theirs %d", mine[zone], theirs[zone])
	}
	// 상대의 구역은 만들거나 지워도 삭제 신호가 가지 않는다.
	f.exec(t, ctx, "INSERT INTO private_zones (id,user_sub,label,geom) VALUES ($1,'admin-1','직장',ST_SetSRID(ST_MakePoint(141,43),4326)::geography)", kitID(t))
	f.exec(t, ctx, "DELETE FROM private_zones WHERE id=$1", r.zone)
	if page := f.list(t, ctx, "admin-2", cursor, 100); len(page.Changes) != 0 {
		t.Errorf("partner's zone: %+v", page.Changes)
	}

	// 방문에 연결된 개인 지출은 누구의 동기화에도 들어가지 않는다.
	books := newLedgerFixture(t, ctx, f, store)
	tx := books.spend(t, ctx, "admin-1", "비밀 가게", 7654321, time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC), ledger.VisibilityPrivate)
	f.exec(t, ctx, "UPDATE ledger_transactions SET visit_id=$2,place_id=$3,version=version+1 WHERE id=$1", tx.ID, r.visit, r.place)
	f.exec(t, ctx, "UPDATE place_visits SET note='고침',version=version+1 WHERE id=$1", r.visit)
	for _, sub := range []string{"admin-1", "admin-2"} {
		page := f.list(t, ctx, sub, cursor, syncer.MaxLimit)
		at := slices.IndexFunc(page.Changes, func(c syncer.Change) bool { return c.Key == syncer.Key{Entity: syncer.Visit, ID: r.visit.String()} })
		if at < 0 || page.Changes[at].Data.(places.Visit).SpentJPY != nil {
			t.Errorf("%s: visit change %+v", sub, page.Changes)
		}
	}

	// 합친 장소와 지운 방문은 삭제로 가고, 지운 방문의 메뉴는 처음 받기에서 빠진다.
	cursor = f.drain(t, ctx, "admin-2", "", 100, theirs)
	f.exec(t, ctx, "UPDATE places SET merged_into=$2,version=version+1 WHERE id=$1", r.place, r.hidden)
	f.exec(t, ctx, "UPDATE place_visits SET deleted_at=now(),version=version+1 WHERE id=$1", r.visit)
	deleted := map[syncer.Key]bool{}
	for _, change := range f.list(t, ctx, "admin-2", cursor, 100).Changes {
		deleted[change.Key] = change.Op == syncer.Delete
	}
	place, visit := syncer.Key{Entity: syncer.Place, ID: r.place.String()}, syncer.Key{Entity: syncer.Visit, ID: r.visit.String()}
	if !deleted[place] || !deleted[visit] {
		t.Errorf("deleted %v", deleted)
	}
	fresh := map[syncer.Key]int{}
	f.drain(t, ctx, "admin-2", "", 100, fresh)
	for _, key := range []syncer.Key{place, visit, {Entity: syncer.VisitDish, ID: r.dish.String()}} {
		if fresh[key] != 0 {
			t.Errorf("initial copy has %s", key.Entity)
		}
	}
}

// addressMaker는 저장소의 키를 그대로 주소로 쓴다.
type addressMaker struct{}

func (addressMaker) PresignDownload(_ context.Context, key string, _ time.Duration) (ports.SignedURL, error) {
	return ports.SignedURL{URL: "https://storage.example/" + key}, nil
}

func (addressMaker) PresignObject(_ context.Context, request ports.ObjectDownload) (ports.SignedURL, error) {
	return ports.SignedURL{URL: "https://storage.example/" + request.Key}, nil
}

// 상대가 만든 앨범과 사진의 5단계 필드를 받고, 여행을 휴지통에 옮기거나 되살리면 앨범도 함께 바뀌는지 확인한다.
func checkSyncMedia(t *testing.T, ctx context.Context, f syncFixture, store *postgres.Store) {
	f.service = &syncer.Service{Repository: f.service.Repository, Storage: addressMaker{}}
	trips := postgres.Trips{Store: store}
	trip := f.trip(t, ctx)
	first, second, loose := kitID(t), kitID(t), kitID(t)
	for id, parent := range map[domain.ID]*domain.ID{first: &trip, second: &trip, loose: nil} {
		f.exec(t, ctx, `INSERT INTO media_items (id,trip_id,uploader_sub,media_type,r2_original_key,sha256_hex,mime_type,byte_size,original_name,duration_ms,original_state,taken_on)
			VALUES ($1::uuid,$2,'admin-1','video','media/'||$1::text,replace($1::text,'-','')||repeat('0',32),'video/mp4',10,'a.mp4',5000,'pending','2026-12-30')`, id, parent)
		for _, kind := range []string{"sm", "playback", "share"} {
			f.exec(t, ctx, "INSERT INTO media_variants (media_id,kind,r2_key,mime_type,byte_size,width_px) VALUES ($1::uuid,$2::text,$2||'/'||$1::text,'image/webp',9,512)", id, kind)
		}
	}
	shared, mixed := kitID(t), kitID(t)
	f.exec(t, ctx, "INSERT INTO albums (id,title,trip_id,created_by) VALUES ($1,'여행 앨범',$2,'admin-1')", shared, trip)
	f.exec(t, ctx, "INSERT INTO albums (id,title,created_by) VALUES ($1,'모음','admin-1')", mixed)
	f.exec(t, ctx, "INSERT INTO album_items (album_id,media_id,position) VALUES ($1,$3,2),($1,$4,1),($2,$3,1),($2,$5,2)", shared, mixed, first, second, loose)

	// receive는 상대의 기기가 cursor 뒤에 받은 앨범을 device에 적용한다. 값이 nil이면 삭제이다.
	receive := func(cursor string) (map[domain.ID]*media.Album, map[string]ports.MediaView, string) {
		t.Helper()
		albums, photos := map[domain.ID]*media.Album{}, map[string]ports.MediaView{}
		for more := true; more; {
			page := f.list(t, ctx, "admin-2", cursor, 100)
			for _, change := range page.Changes {
				switch data := change.Data.(type) {
				case media.Album:
					albums[data.ID] = &data
				case ports.MediaView:
					photos[change.ID] = data
				default:
					if change.Entity == syncer.Album {
						id, err := domain.ParseID(change.ID)
						must(t, err)
						albums[id] = nil
					}
				}
			}
			cursor, more = page.NextCursor, page.HasMore
		}
		return albums, photos, cursor
	}
	albums, photos, cursor := receive("")
	if got := albums[shared]; got == nil || got.CreatedBy != "admin-1" || !slices.Equal(got.MediaIDs, []domain.ID{second, first}) ||
		got.CoverURL == nil || *got.CoverURL != "https://storage.example/sm/"+second.String() {
		t.Fatalf("partner's album %+v", got)
	}
	if got := albums[mixed]; got == nil || !slices.Equal(got.MediaIDs, []domain.ID{first, loose}) {
		t.Fatalf("partner's album without a trip %+v", got)
	}
	photo := photos[first.String()]
	kinds := make([]string, 0, 2)
	for _, variant := range photo.Variants {
		kinds = append(kinds, string(variant.Kind)+" "+variant.URL)
	}
	if want := []string{"playback https://storage.example/playback/" + first.String(), "sm https://storage.example/sm/" + first.String()}; !slices.Equal(kinds, want) {
		t.Errorf("variants %v, want %v", kinds, want)
	}
	if v := photo.Value; v.OriginalName == nil || *v.OriginalName != "a.mp4" || v.DurationMs == nil || *v.DurationMs != 5000 || v.OriginalState != domain.OriginalPending ||
		v.TakenOn == nil || *v.TakenOn != "2026-12-30" || photo.OriginalURL != nil || photo.ThumbSMURL == nil {
		t.Errorf("media %+v", photo)
	}

	must(t, trips.Delete(ctx, trip))
	albums, _, cursor = receive(cursor)
	if got, found := albums[shared]; !found || got != nil {
		t.Errorf("album of a trashed trip %+v %v", got, found)
	}
	if got := albums[mixed]; got == nil || !slices.Equal(got.MediaIDs, []domain.ID{loose}) {
		t.Errorf("album with photos of a trashed trip %+v", got)
	}
	if fresh, _, _ := receive(""); fresh[shared] != nil {
		t.Errorf("initial copy has the album of a trashed trip")
	}
	_, err := trips.Restore(ctx, trip, "admin-1", time.Now().Add(-time.Hour))
	must(t, err)
	albums, _, _ = receive(cursor)
	if albums[shared] == nil || len(albums[shared].MediaIDs) != 2 || albums[mixed] == nil || len(albums[mixed].MediaIDs) != 2 {
		t.Errorf("albums after the trip was restored %+v %+v", albums[shared], albums[mixed])
	}
}

// 기록 제외 구역에 닿는 경로는 저장하지 않고, 저장한 경로는 상대에게도 같은 내용으로 간다.
func checkSyncTracks(t *testing.T, ctx context.Context, f syncFixture, store *postgres.Store) {
	service := &media.Tracks{Tx: store, Store: pgmedia.TrackStore{Source: store}}
	trip, day := f.trip(t, ctx), kitID(t)
	f.exec(t, ctx, "INSERT INTO trip_days (id,trip_id,day_number,travel_date) VALUES ($1,$2,1,'2026-12-30')", day, trip)
	// 위도 10도에서 동쪽으로 0.01도씩 네 번 간다. 구역은 둘째와 셋째 점 사이이고, 같은 자리의 상대 구역은 셋째와 넷째 점 사이이다.
	const line = "_c`|@_gayB?o}@?o}@?o}@?o}@"
	f.exec(t, ctx, "INSERT INTO private_zones (id,user_sub,label,geom) VALUES ($1,'admin-1','시험',ST_SetSRID(ST_MakePoint(20.015,10),4326)::geography)", kitID(t))
	f.exec(t, ctx, "INSERT INTO private_zones (id,user_sub,label,geom) VALUES ($1,'admin-2','시험',ST_SetSRID(ST_MakePoint(20.035,10),4326)::geography)", kitID(t))
	now, err := f.service.ListChanges(ctx, "admin-2", "", syncer.FromNow, nil)
	must(t, err)
	began := time.Date(2026, 12, 29, 15, 30, 0, 0, time.UTC) // 일본 시각으로는 30일 0시 30분
	track := media.TrackInput{ID: kitID(t), Mode: "walk", StartedAt: began, EndedAt: began.Add(40 * time.Minute), Polyline: line, DistanceM: 4380}
	must(t, service.UploadTracks(ctx, "admin-1", trip, []media.TrackInput{track}))

	limit := 1
	var saved []media.Track
	for cursor, more := (*string)(nil), true; more; {
		page, err := service.ListTracks(ctx, "admin-2", trip, ports.PageRequest{Cursor: cursor, Limit: &limit})
		must(t, err)
		saved = append(saved, page.Items...)
		cursor, more = page.NextCursor, page.NextCursor != nil
	}
	if len(saved) != 2 || saved[0].ID != track.ID || !saved[0].StartedAt.Equal(began) || saved[0].DayID == nil || *saved[0].DayID != day || !saved[1].EndedAt.Equal(track.EndedAt) {
		t.Fatalf("tracks %+v", saved)
	}
	var inside int
	must(t, f.db.QueryRow(ctx, `SELECT count(*) FROM trip_tracks t JOIN private_zones z ON z.user_sub=t.user_sub
		WHERE t.trip_id=$1 AND ST_DWithin(t.geom,z.geom,z.radius_m)`, trip).Scan(&inside))
	if inside != 0 {
		t.Errorf("%d tracks touch the private zone", inside)
	}
	page := f.list(t, ctx, "admin-2", now.NextCursor, syncer.MaxLimit)
	if len(page.Changes) != 2 {
		t.Fatalf("partner's changes %+v", page.Changes)
	}
	for i, change := range page.Changes {
		if got, ok := change.Data.(media.Track); change.Op != syncer.Upsert || !ok || got.UserSub != "admin-1" || !slices.ContainsFunc(saved, func(v media.Track) bool { return reflect.DeepEqual(v, got) }) {
			t.Errorf("partner's track %d: %+v", i, change)
		}
	}

	// 같은 구간은 번호를 바꿔 보내도 시작 시각이 같으면 저장하지 않는다.
	renamed := track
	renamed.ID = kitID(t)
	must(t, service.UploadTracks(ctx, "admin-1", trip, []media.TrackInput{track, renamed}))
	if again := f.list(t, ctx, "admin-2", page.NextCursor, 100); len(again.Changes) != 0 {
		t.Errorf("repeated upload made %+v", again.Changes)
	}

	must(t, postgres.Trips{Store: store}.Delete(ctx, trip))
	deleted := 0
	for _, change := range f.list(t, ctx, "admin-2", page.NextCursor, 100).Changes {
		if change.Entity == syncer.Track && change.Op == syncer.Delete {
			deleted++
		}
	}
	if deleted != 2 {
		t.Errorf("%d tracks of the trashed trip were deleted", deleted)
	}
	if _, err := service.ListTracks(ctx, "admin-2", trip, ports.PageRequest{}); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("tracks of a trashed trip: %v", err)
	}
	if err := service.UploadTracks(ctx, "admin-1", trip, []media.TrackInput{track}); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("upload to a trashed trip: %v", err)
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
