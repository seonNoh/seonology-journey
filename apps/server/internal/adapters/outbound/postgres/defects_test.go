package postgres

import (
	"context"
	"encoding/base64"
	"errors"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type statement struct {
	sql  string
	args []any
}

// recorder는 DB 없이 저장소가 보낸 SQL과 인자를 남긴다. SQL의 실행 결과는 통합 시험에서 확인한다.
type recorder struct {
	pgx.Tx
	row  pgx.Row
	sent []statement
}

func (r *recorder) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	r.sent = append(r.sent, statement{sql, args})
	return pgconn.NewCommandTag("UPDATE 1"), nil
}
func (r *recorder) Query(_ context.Context, sql string, args ...any) (pgx.Rows, error) {
	r.sent = append(r.sent, statement{sql, args})
	return nil, errRecorded
}
func (r *recorder) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	r.sent = append(r.sent, statement{sql, args})
	if r.row != nil {
		return r.row
	}
	return failedRow{}
}

var errRecorded = errors.New("recorded")

type failedRow struct{}

func (failedRow) Scan(...any) error { return errRecorded }

type emptyRow struct{}

func (emptyRow) Scan(...any) error { return nil }

func record(t *testing.T, run func(context.Context, *Store)) []statement {
	t.Helper()
	store, tx := &Store{}, &recorder{}
	run(context.WithValue(context.Background(), txKey{}, transaction{store, tx}), store)
	return tx.sent
}

func testID(t *testing.T) domain.ID {
	t.Helper()
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatal(err)
	}
	return domain.ID(id)
}

func TestCursorRoundTrip(t *testing.T) {
	id := testID(t)
	for _, value := range []float64{0, -1.5, 0.1 + 0.2, math.Nextafter(1000, 1001), math.SmallestNonzeroFloat64, math.MaxFloat64, math.NaN()} {
		raw, err := encodeCursor(mediaCursor{Distance: exactFloat(value), At: 1764547200123456, ID: id})
		if err != nil {
			t.Fatal(err)
		}
		got, err := decodeCursor[mediaCursor](raw)
		if err != nil || got.ID != id || got.At != 1764547200123456 ||
			(math.Float64bits(float64(got.Distance)) != math.Float64bits(value) && !(math.IsNaN(value) && math.IsNaN(float64(got.Distance)))) {
			t.Fatalf("%v became %+v (%v)", value, got, err)
		}
	}
	encode := func(text string) string { return base64.RawURLEncoding.EncodeToString([]byte(text)) }
	for name, cursor := range map[string]string{
		"3.3.0 UUID": id.String(), "empty": "", "not base64": "!!", "no id": encode(`{"s":"1"}`), "bad number": encode(`{"s":"x","i":"` + id.String() + `"}`),
	} {
		if _, err := decodeCursor[orderCursor](cursor); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// 커서의 항목을 다시 읽지 않아야 그 항목이 지워져도 다음 쪽이 이어진다.
func TestListsContinueWithoutCursorRow(t *testing.T) {
	trip, id := testID(t), testID(t)
	at := time.Date(2026, 12, 1, 9, 0, 0, 123456000, time.UTC)
	order, err := encodeCursor(orderCursor{SortOrder: 1000.25, ID: id})
	if err != nil {
		t.Fatal(err)
	}
	spent, err := encodeCursor(timeCursor{At: at.UnixMicro(), ID: id})
	if err != nil {
		t.Fatal(err)
	}
	ranked, err := encodeCursor(mediaCursor{Distance: 0.125, At: at.UnixMicro(), ID: id})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		cursor string
		list   func(context.Context, *Store, ports.PageRequest) error
		values []any
	}{
		{"cards", order, func(ctx context.Context, s *Store, page ports.PageRequest) error {
			_, err := Cards{s}.List(ctx, trip, ports.CardListQuery{PageRequest: page})
			return err
		}, []any{1000.25}},
		{"checklists", order, func(ctx context.Context, s *Store, page ports.PageRequest) error {
			_, err := Checklists{s}.List(ctx, trip, ports.ChecklistListQuery{PageRequest: page})
			return err
		}, []any{1000.25}},
		{"expenses", spent, func(ctx context.Context, s *Store, page ports.PageRequest) error {
			_, err := Expenses{s}.List(ctx, trip, page)
			return err
		}, []any{at}},
		{"media", ranked, func(ctx context.Context, s *Store, page ports.PageRequest) error {
			_, err := Media{s}.List(ctx, ports.MediaListQuery{TripID: &trip, PageRequest: page}, nil)
			return err
		}, []any{0.125, at}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sent := record(t, func(ctx context.Context, s *Store) {
				if err := tc.list(ctx, s, ports.PageRequest{Cursor: &tc.cursor}); !errors.Is(err, errRecorded) {
					t.Fatal(err)
				}
				old := id.String()
				if err := tc.list(ctx, s, ports.PageRequest{Cursor: &old}); !errors.Is(err, domain.ErrValidation) {
					t.Fatalf("old cursor: %v", err)
				}
			})
			if len(sent) != 1 {
				t.Fatalf("statements = %d", len(sent))
			}
			var got []any
			for _, arg := range sent[0].args {
				switch value := arg.(type) {
				case *float64:
					got = append(got, *value)
				case *time.Time:
					got = append(got, *value)
				}
			}
			if !slices.Equal(got, tc.values) {
				t.Fatalf("cursor values = %v, want %v", got, tc.values)
			}
		})
	}

	// 정렬 값이 같은 항목까지 포함해, 받은 쪽의 마지막 항목을 지워도 나머지를 빠짐없이 한 번씩 읽는다.
	type row struct {
		order float64
		id    domain.ID
	}
	var rows []row
	for i := range 7 {
		rows = append(rows, row{float64(i / 3), testID(t)})
	}
	var cursor *string
	read := 0
	for {
		var after *orderCursor
		if cursor != nil {
			value, err := decodeCursor[orderCursor](*cursor)
			if err != nil {
				t.Fatal(err)
			}
			after = &value
		}
		var left []row
		for _, r := range rows {
			if after == nil || r.order > float64(after.SortOrder) || r.order == float64(after.SortOrder) && r.id.String() > after.ID.String() {
				left = append(left, r)
			}
		}
		page, err := makeCursorPage(left[:min(len(left), 3)], 2, func(r row) orderCursor { return orderCursor{exactFloat(r.order), r.id} })
		if err != nil {
			t.Fatal(err)
		}
		read += len(page.Items)
		if page.NextCursor == nil {
			break
		}
		last := page.Items[len(page.Items)-1].id
		rows = slices.DeleteFunc(rows, func(r row) bool { return r.id == last })
		cursor = page.NextCursor
	}
	if read != 7 {
		t.Fatalf("read %d of 7", read)
	}
}

// conditions는 SELECT의 FROM 뒤, 나머지는 WHERE 뒤의 SQL이다. 읽는 열에도 deleted_at이 있으므로 조건만 확인한다.
func conditions(sql string) string {
	start := "WHERE "
	if strings.HasPrefix(sql, "SELECT") {
		start = "FROM "
	}
	_, found, _ := strings.Cut(sql, start)
	return found
}

func TestTrashConditions(t *testing.T) {
	id := testID(t)
	const trip, card, media, checklist = "trips.deleted_at IS NULL", "plan_cards.deleted_at IS NULL", "media_items.deleted_at IS NULL", "checklists.deleted_at IS NULL"
	for _, tc := range []struct {
		name string
		run  func(context.Context, *Store)
		want []string
	}{
		{"trip get", func(ctx context.Context, s *Store) { _, _ = Trips{s}.Get(ctx, id) }, []string{"deleted_at IS NULL"}},
		{"trip update", func(ctx context.Context, s *Store) { _, _ = Trips{s}.Update(ctx, domain.Trip{ID: id}, 1) }, []string{"deleted_at IS NULL"}},
		{"trip list", func(ctx context.Context, s *Store) { _, _ = Trips{s}.List(ctx, ports.TripListQuery{}) }, []string{"deleted_at IS NULL"}},
		{"day get", func(ctx context.Context, s *Store) { _, _ = Days{s}.Get(ctx, id, id) }, []string{trip}},
		{"day update", func(ctx context.Context, s *Store) { _ = Days{s}.Update(ctx, domain.TripDay{ID: id}) }, []string{trip}},
		{"day list", func(ctx context.Context, s *Store) { _, _ = Days{s}.ListByTrip(ctx, id) }, []string{trip}},
		{"card get", func(ctx context.Context, s *Store) { _, _ = Cards{s}.Get(ctx, id) }, []string{trip, card}},
		{"card update", func(ctx context.Context, s *Store) { _, _ = Cards{s}.Update(ctx, domain.PlanCard{ID: id}, 1) }, []string{trip, card}},
		{"card delete", func(ctx context.Context, s *Store) { _ = Cards{s}.Delete(ctx, id) }, []string{trip, card}},
		{"card nearby", func(ctx context.Context, s *Store) { _, _ = Cards{s}.ListNearby(ctx, id, ports.NearbyCardQuery{}) }, []string{trip, card}},
		{"photo match", func(ctx context.Context, s *Store) { _, _ = Cards{s}.MatchPhoto(ctx, id, time.Now(), nil) }, []string{trip, card}},
		{"photo match with location", func(ctx context.Context, s *Store) { _, _ = Cards{s}.MatchPhoto(ctx, id, time.Now(), &domain.Point{}) }, []string{trip, card}},
		{"checklist get", func(ctx context.Context, s *Store) { _, _ = Checklists{s}.Get(ctx, id) }, []string{trip, checklist}},
		{"checklist update", func(ctx context.Context, s *Store) { _ = Checklists{s}.Update(ctx, domain.Checklist{ID: id}) }, []string{trip, checklist}},
		{"checklist delete", func(ctx context.Context, s *Store) { _ = Checklists{s}.Delete(ctx, id) }, []string{trip, checklist}},
		{"expense get", func(ctx context.Context, s *Store) { _, _ = Expenses{s}.Get(ctx, id) }, []string{trip}},
		{"expense update", func(ctx context.Context, s *Store) { _ = Expenses{s}.Update(ctx, domain.Expense{ID: id}) }, []string{trip}},
		{"expense delete", func(ctx context.Context, s *Store) { _ = Expenses{s}.Delete(ctx, id) }, []string{trip}},
		{"expense totals", func(ctx context.Context, s *Store) { _, _ = Expenses{s}.Totals(ctx, id) }, []string{trip}},
		{"media get", func(ctx context.Context, s *Store) { _, _ = Media{s}.Get(ctx, id) }, []string{trip, media}},
		{"media update", func(ctx context.Context, s *Store) { _ = Media{s}.Update(ctx, domain.MediaItem{ID: id}) }, []string{trip, media}},
		{"media delete", func(ctx context.Context, s *Store) { _ = Media{s}.Delete(ctx, id) }, []string{trip, media}},
		{"media burst", func(ctx context.Context, s *Store) { _, _ = Media{s}.BurstNeighbors(ctx, domain.MediaItem{ID: id}) }, []string{trip, media}},
		{"highlights", func(ctx context.Context, s *Store) { _, _ = Highlights{s}.ListHighlights(ctx, id) }, []string{trip, media}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sent := record(t, tc.run)
			if len(sent) != 1 {
				t.Fatalf("statements = %d", len(sent))
			}
			for _, want := range tc.want {
				if !strings.Contains(conditions(sent[0].sql), want) {
					t.Errorf("%q is missing in %s", want, sent[0].sql)
				}
			}
		})
	}
	sent := record(t, func(ctx context.Context, s *Store) { _, _ = Media{s}.GetByTripSHA256(ctx, id, "") })
	if sql := conditions(sent[0].sql); sql == "" || strings.Contains(sql, "deleted_at") {
		t.Error("duplicate lookup must include trashed media")
	}
}

func TestTripTrashStatements(t *testing.T) {
	id := testID(t)
	sent := record(t, func(ctx context.Context, s *Store) {
		_ = Trips{s}.Delete(ctx, id)
		_, _ = Trips{s}.Restore(ctx, id, "admin", time.Now())
		_ = Trips{s}.ClearCover(ctx, id)
	})
	want := []string{"UPDATE trips SET deleted_at=now(),", "UPDATE trip_days SET", "UPDATE checklists SET", "UPDATE media_items SET", "UPDATE budgets SET",
		"UPDATE albums SET", "UPDATE trip_tracks SET",
		"UPDATE trips SET deleted_at=NULL,", "UPDATE trips SET cover_media_id=NULL,"}
	if len(sent) != len(want) {
		t.Fatalf("statements = %d, want %d", len(sent), len(want))
	}
	for i, prefix := range want {
		if !strings.HasPrefix(sent[i].sql, prefix) || !strings.Contains(sent[i].sql, "version=version+1") {
			t.Errorf("statement %d: %s", i, sent[i].sql)
		}
	}
}

// 복구한 여행의 하위 자료는 버전을 올려야 다른 기기에 다시 전달된다.
func TestRestoreBumpsChildren(t *testing.T) {
	store, tx := &Store{}, &recorder{row: emptyRow{}}
	ctx := context.WithValue(context.Background(), txKey{}, transaction{store, tx})
	if _, err := (Trips{store}).Restore(ctx, testID(t), "admin", time.Now()); err != nil {
		t.Fatal(err)
	}
	if len(tx.sent) != 7 {
		t.Fatalf("statements = %d", len(tx.sent))
	}
	for i, table := range []string{"trips", "trip_days", "checklists", "media_items", "budgets", "albums", "trip_tracks"} {
		if sql := tx.sent[i].sql; !strings.HasPrefix(sql, "UPDATE "+table+" ") || !strings.Contains(sql, "version=version+1") {
			t.Errorf("statement %d: %s", i, sql)
		}
	}
}

func TestRenumberUsesTemporaryNumbers(t *testing.T) {
	sent := record(t, func(ctx context.Context, s *Store) {
		if err := (Days{s}).Renumber(ctx, testID(t)); err != nil {
			t.Fatal(err)
		}
	})
	if len(sent) != 2 || !strings.Contains(sent[0].sql, "SET day_number=-n.position") ||
		!strings.Contains(sent[1].sql, "SET day_number=-day_number") || !strings.Contains(sent[1].sql, "day_number<0") {
		t.Fatalf("statements = %+v", sent)
	}
}

func TestSaveDeviceReplacesUser(t *testing.T) {
	sent := record(t, func(ctx context.Context, s *Store) {
		_, _ = PushDevices{s}.SaveDevice(ctx, "second", ports.PushDevice{ID: testID(t), Provider: ports.PushFCM, Endpoint: "token"})
	})
	if len(sent) != 2 || !strings.HasPrefix(sent[0].sql, "DELETE FROM push_device_sessions") || !strings.Contains(sent[0].sql, "user_sub<>$3") ||
		!strings.Contains(sent[1].sql, "user_sub=excluded.user_sub") || strings.Contains(sent[1].sql, "WHERE push_devices.user_sub") {
		t.Fatalf("statements = %+v", sent)
	}
}

type settingsRow struct {
	raw     string
	version int
}

func (r settingsRow) Scan(targets ...any) error {
	*targets[0].(*[]byte), *targets[1].(*int) = []byte(r.raw), r.version
	return nil
}

func TestUserSettingsStorage(t *testing.T) {
	value, err := scanUserSettings(settingsRow{`{"locale":"ja","notify":{"budget":false}}`, 4})
	if err != nil || value.Version != 4 || value.Locale != "ja" || value.Theme != "system" || value.Notify["budget"] || len(value.Notify) != 1 || value.CapturePackages == nil {
		t.Fatalf("settings = %+v (%v)", value, err)
	}
	for version, want := range map[int]string{1: "INSERT INTO user_settings", 2: "UPDATE user_settings"} {
		sent := record(t, func(ctx context.Context, s *Store) {
			_, _ = UserSettings{s}.Save(ctx, "admin", ports.DefaultUserPreferences(), version)
		})
		if len(sent) != 1 || !strings.HasPrefix(sent[0].sql, want) {
			t.Errorf("version %d: %+v", version, sent)
		}
	}
}
