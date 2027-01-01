package places

import (
	"context"
	"errors"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/place"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type placesStatement struct {
	sql     string
	args    []any
	columns int // Scan이 받은 칸의 수
}

// placesRecorder는 DB 대신 보낸 문장을 기록한다. rows가 없으면 모든 조회에 빈 값이 든 한 행을 준다.
type placesRecorder struct {
	sent []*placesStatement
	rows [][]any
	tag  string
}

func (r *placesRecorder) DB(context.Context) kit.Queryer { return r }
func (r *placesRecorder) record(sql string, args []any) *placesRows {
	sent := &placesStatement{sql: sql, args: args}
	r.sent = append(r.sent, sent)
	rows := r.rows
	if rows == nil {
		rows = [][]any{nil}
	}
	return &placesRows{sent: sent, rows: rows}
}
func (r *placesRecorder) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	r.record(sql, args)
	if r.tag != "" {
		return pgconn.NewCommandTag(r.tag), nil
	}
	return pgconn.NewCommandTag("UPDATE 1"), nil
}
func (r *placesRecorder) Query(_ context.Context, sql string, args ...any) (pgx.Rows, error) {
	return r.record(sql, args), nil
}
func (r *placesRecorder) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	rows := r.record(sql, args)
	rows.Next()
	return rows
}
func (r *placesRecorder) SendBatch(_ context.Context, batch *pgx.Batch) pgx.BatchResults {
	results := &placesResults{}
	for _, query := range batch.QueuedQueries {
		results.rows = append(results.rows, r.record(query.SQL, query.Arguments))
		results.reads = append(results.reads, query.Fn)
	}
	return results
}

type placesRows struct {
	pgx.Rows
	sent *placesStatement
	rows [][]any
	at   int
}

func (r *placesRows) Next() bool                  { r.at++; return r.at <= len(r.rows) }
func (*placesRows) Err() error                    { return nil }
func (*placesRows) Close()                        {}
func (*placesRows) CommandTag() pgconn.CommandTag { return pgconn.CommandTag{} }
func (r *placesRows) Scan(targets ...any) error {
	r.sent.columns = len(targets)
	values := r.rows[r.at-1]
	for i, target := range targets {
		switch value := target.(type) {
		case *bool:
			*value = true
		case *[]byte:
			*value = []byte("null")
		}
		if i < len(values) {
			reflect.ValueOf(target).Elem().Set(reflect.ValueOf(values[i]))
		}
	}
	return nil
}

// placesResults는 실제 묶음처럼 Close에서 남은 결과를 읽는다.
type placesResults struct {
	rows  []*placesRows
	reads []func(pgx.BatchResults) error
	at    int
}

func (r *placesResults) Exec() (pgconn.CommandTag, error) { return pgconn.CommandTag{}, nil }
func (r *placesResults) Query() (pgx.Rows, error)         { return r.rows[r.at], nil }
func (r *placesResults) QueryRow() pgx.Row                { r.rows[r.at].Next(); return r.rows[r.at] }
func (r *placesResults) Close() error {
	for i, read := range r.reads {
		r.at = i
		if read == nil {
			continue
		}
		if err := read(r); err != nil {
			return err
		}
	}
	return nil
}

func placesSQLID() domain.ID     { return domain.ID(uuid.Must(uuid.NewV7())) }
func placesAt[T any](value T) *T { return &value }

func placesFullQuery(sort app.Sort) app.PlaceQuery {
	return app.PlaceQuery{Status: app.StatusAll, Q: "카페 100%", Category: placesAt("cafe"), AreaCode: placesAt("01101"), TripID: placesAt(placesSQLID()),
		Sort: sort, Near: &domain.Point{Lat: 1.5, Lng: 2.5}}
}

// placesSendAll은 Store의 모든 문장을 보낸다.
func placesSendAll(t *testing.T, me string) []*placesStatement {
	t.Helper()
	ctx, id, other := t.Context(), placesSQLID(), placesSQLID()
	db := &placesRecorder{}
	s := Store{db}
	check := func(_ any, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, sort := range []app.Sort{app.SortRecent, app.SortStars, app.SortVisits, app.SortDistance, app.SortName} {
		query := placesFullQuery(sort)
		cursor, err := kit.EncodeCursor(placesCursor{Sort: sort, Number: 1, Text: "가", ID: id})
		if err != nil {
			t.Fatal(err)
		}
		query.Cursor = &cursor
		check(s.Places(ctx, me, query))
	}
	check(s.Places(ctx, me, app.PlaceQuery{Status: app.StatusVisited, Sort: app.SortRecent}))
	check(s.Places(ctx, me, app.PlaceQuery{Status: app.StatusWished, Sort: app.SortName}))
	check(s.PlacesByID(ctx, me, []domain.ID{id}))
	check(s.Place(ctx, me, id))
	check(s.InsertPlace(ctx, me, app.PlaceInput{ID: id, CountryCode: "JP", Phone: placesAt("011-231-0000")}, nil))
	check(s.StartUsing(ctx, me, id, placesAt("g")))
	check(s.LockProfile(ctx, me, id))
	check(s.SaveProfile(ctx, me, app.Profile{PlaceID: id}, 0))
	check(s.SaveProfile(ctx, me, app.Profile{PlaceID: id}, 2))
	check(s.History(ctx, me, id, "2027-01-01"))
	check(s.Catalog(ctx, me, place.Lookup{Name: "가게"}))
	check(s.AreaAt(ctx, domain.Point{Lat: 1.5, Lng: 2.5}))
	check(s.AreasNamed(ctx, "서울 중구", placesAt(domain.CountryCode("KR"))))

	state := app.VisitConfirmed
	check(s.Visits(ctx, me, app.VisitQuery{State: &state, PlaceID: &id, TripID: &id, From: placesAt(domain.Date("2027-01-01")), To: placesAt(domain.Date("2027-01-02"))}))
	check(s.Visit(ctx, me, id))
	check(s.LockVisit(ctx, me, id))
	check(s.SaveVisit(ctx, me, app.Visit{ID: id, PlaceID: &id, Visitors: []string{me, "you"}}, 0))
	check(s.SaveVisit(ctx, me, app.Visit{ID: id, PlaceID: &id, Visitors: []string{me}}, 2))
	check(nil, s.DeleteVisit(ctx, me, id))
	check(s.SaveRating(ctx, me, id, app.Rating{Stars: placesAt(5)}))
	check(s.SaveRating(ctx, me, id, app.Rating{}))
	check(s.LockDish(ctx, me, id))
	check(s.SaveDish(ctx, me, app.Dish{ID: id, VisitID: id, ReceiptItemID: &id}, 0))
	check(s.SaveDish(ctx, me, app.Dish{ID: id, Price: &money.Money{Minor: 1, Currency: "JPY"}}, 2))
	check(nil, s.DeleteDish(ctx, me, id))

	check(s.Wishes(ctx, me, app.WishQuery{TripID: &id}))
	check(s.Wishes(ctx, me, app.WishQuery{Archived: true}))
	check(s.LockWish(ctx, me, id))
	check(s.LockActiveWish(ctx, me, id))
	check(s.SaveWish(ctx, me, app.Wish{ID: id, PlaceID: id}, 0))
	check(s.SaveWish(ctx, me, app.Wish{ID: id, PlaceID: id}, 2))
	check(nil, s.DeleteWish(ctx, me, id))

	check(s.Zones(ctx, me))
	check(s.InsertZone(ctx, me, app.ZoneInput{ID: id, RadiusM: placesAt(200)}))
	check(nil, s.DeleteZone(ctx, me, id))
	check(s.InZones(ctx, me, []domain.Point{{Lat: 1.5, Lng: 2.5}}))

	merge := &placesRecorder{rows: [][]any{{id, false}, {other, false}}}
	check(nil, Store{merge}.MergePlace(ctx, me, id, other))
	return append(db.sent, merge.sent...)
}

var (
	placesReadsPrivate = regexp.MustCompile(`(?:FROM|JOIN|UPDATE)\s+(ledger_accounts|ledger_transactions|ledger_entries|ledger_captures|receipts|receipt_items|receipt_scans)\b(?:\s+(?:AS\s+)?([a-z]\w*))?`)
	placesPlaceholder  = regexp.MustCompile(`\$(\d+)`)
)

// 거래와 영수증을 읽는 모든 문장에는 조회하는 사람의 공개 범위가 있어야 한다.
func TestPlacesEveryReadChecksVisibility(t *testing.T) {
	const me = "me"
	checked := 0
	for _, sent := range placesSendAll(t, me) {
		used := map[int]bool{}
		for _, match := range placesPlaceholder.FindAllStringSubmatch(sent.sql, -1) {
			number, _ := strconv.Atoi(match[1])
			used[number] = true
		}
		for number := range len(sent.args) {
			if !used[number+1] {
				t.Errorf("쓰지 않는 $%d: %s", number+1, sent.sql)
			}
		}
		if len(used) != len(sent.args) {
			t.Errorf("자리 %d개, 인자 %d개: %s", len(used), len(sent.args), sent.sql)
		}
		for _, match := range placesReadsPrivate.FindAllStringSubmatch(sent.sql, -1) {
			// 연결만 바꾸고 내용은 반환하지 않는 두 문장과, 두 사람에게 공개된 항목인지만 확인하는 문장이다.
			if strings.HasPrefix(sent.sql, "UPDATE ledger_transactions SET visit_id=NULL,") || strings.HasPrefix(sent.sql, "UPDATE ledger_transactions SET place_id=$2,") ||
				sent.sql == visitsSharedItem {
				if strings.Contains(sent.sql, "RETURNING") {
					t.Errorf("내용을 반환함: %s", sent.sql)
				}
				continue
			}
			checked++
			if !slices.ContainsFunc(sent.args, func(arg any) bool {
				return arg == me && strings.Contains(sent.sql, kit.VisibleClause(match[2], slices.Index(sent.args, arg)+1))
			}) {
				t.Errorf("%s %q의 공개 범위를 확인하지 않음: %s", match[1], match[2], sent.sql)
			}
		}
	}
	if checked < 20 {
		t.Fatalf("확인한 조회 %d개", checked)
	}
}

func TestPlacesListSQL(t *testing.T) {
	id := placesSQLID()
	for sort, want := range map[app.Sort]string{
		app.SortRecent: "(k.number,k.id)<($3::float8,$4::uuid) ORDER BY k.number DESC,k.id DESC LIMIT $1",
		app.SortStars:  "(k.number,k.id)<($3::float8,$4::uuid) ORDER BY k.number DESC,k.id DESC LIMIT $1",
		app.SortVisits: "(k.number,k.id)<($3::float8,$4::uuid) ORDER BY k.number DESC,k.id DESC LIMIT $1",
		app.SortName:   "(k.label,k.id)>($3::text,$4::uuid) ORDER BY k.label ASC,k.id ASC LIMIT $1",
	} {
		sql, args := placesListSQL("me", app.PlaceQuery{Sort: sort}, 50, &placesCursor{Sort: sort, Number: 2, Text: "가", ID: id})
		if !strings.Contains(sql, want) || args[0] != 51 || args[3] != id || (sort == app.SortName) != (args[2] == "가") {
			t.Errorf("%s: %s %v", sort, sql, args)
		}
	}
	sql, args := placesListSQL("me", app.PlaceQuery{Sort: app.SortDistance, Near: &domain.Point{Lat: 1.5, Lng: 2.5}}, 50, nil)
	if !strings.Contains(sql, "ORDER BY k.number ASC,k.id ASC LIMIT $1") || !slices.Equal(args[2:], []any{2.5, 1.5}) {
		t.Errorf("%s %v", sql, args)
	}
	// 휴지통에 있는 일정 카드의 장소는 전체 목록과 여행별 목록에 나오지 않는다.
	if all, _ := placesListSQL("me", placesFullQuery(app.SortRecent), 50, nil); strings.Count(all, "FROM plan_cards k") != 2 || strings.Count(all, "k.deleted_at IS NULL") != 2 {
		t.Error(all)
	}
	visited, _ := placesListSQL("me", app.PlaceQuery{Status: app.StatusVisited}, 50, nil)
	if strings.Contains(visited, "UNION") || !strings.Contains(visited, "p.merged_into IS NULL") {
		t.Error(visited)
	}
	if got := placesLike(`100%_\`); got != `%100\%\_\\%` {
		t.Error(got)
	}
	cursor, err := kit.EncodeCursor(placesCursor{Sort: app.SortStars, ID: id})
	if err != nil {
		t.Fatal(err)
	}
	db := &placesRecorder{}
	if _, err := (Store{db}).Places(t.Context(), "me", app.PlaceQuery{PageRequest: ports.PageRequest{Cursor: &cursor}, Sort: app.SortName}); !errors.Is(err, domain.ErrValidation) || len(db.sent) != 0 {
		t.Errorf("정렬이 다른 커서: %v", err)
	}
}

func TestPlacesEmptyLookups(t *testing.T) {
	db := &placesRecorder{}
	s := Store{db}
	found, err := s.PlacesByID(t.Context(), "me", nil)
	areas, areaErr := s.AreasNamed(t.Context(), " 중 ", nil)
	inside, zoneErr := s.InZones(t.Context(), "me", nil)
	if err := errors.Join(err, areaErr, zoneErr); err != nil || len(found)+len(areas)+len(inside) != 0 || len(db.sent) != 0 {
		t.Fatalf("%v, 문장 %d개", err, len(db.sent))
	}
}

func TestPlacesMerge(t *testing.T) {
	from, into := placesSQLID(), placesSQLID()
	for name, test := range map[string]struct {
		rows [][]any
		into domain.ID
		want error
	}{
		"정상":      {[][]any{{from, false}, {into, false}}, into, nil},
		"없는 장소":   {[][]any{{into, false}}, into, domain.ErrNotFound},
		"이미 합침":   {[][]any{{from, true}, {into, false}}, into, domain.ErrNotFound},
		"없는 대상":   {[][]any{{from, false}}, into, domain.ErrValidation},
		"합쳐진 대상":  {[][]any{{from, false}, {into, true}}, into, domain.ErrValidation},
		"자기 자신으로": {[][]any{{from, false}}, from, domain.ErrValidation},
	} {
		db := &placesRecorder{rows: test.rows}
		if err := (Store{db}).MergePlace(t.Context(), "me", from, test.into); !errors.Is(err, test.want) || (err == nil) != (len(db.sent) > 1) {
			t.Errorf("%s: %v, 문장 %d개", name, err, len(db.sent))
		}
	}
	all := strings.Join(placesMergeSQL, "\n")
	for _, table := range []string{"place_visits", "wish_places", "plan_cards", "ledger_transactions", "merchants", "media_items", "search_documents", "place_dismissals", "place_profiles"} {
		if !strings.Contains(all, table) {
			t.Errorf("%s를 옮기지 않음", table)
		}
	}
	if last := placesMergeSQL[len(placesMergeSQL)-1]; !strings.Contains(last, "OR merged_into=$1") {
		t.Error("앞서 합친 장소가 없어진 장소를 가리킴")
	}
}

func TestPlacesDishSummaries(t *testing.T) {
	got := placesDishSummaries([]placesDishRow{
		{name: "라멘", likedBy: []string{"a"}},
		{name: "교자", comment: placesAt("바삭함")},
		{name: " 라멘 ", priceMinor: placesAt(int64(900)), currency: placesAt("JPY"), dislikedBy: []string{"a", "b"}, comment: placesAt("짬")},
		{name: "라멘", priceMinor: placesAt(int64(800)), currency: placesAt("JPY"), likedBy: []string{"b"}},
	})
	if len(got) != 2 || got[0].Name != "라멘" || got[0].Times != 3 || got[0].LastPrice.Minor != 900 || *got[0].Comment != "짬" ||
		!slices.Equal(got[0].LikedBy, []string{"a"}) || !slices.Equal(got[0].DislikedBy, []string{"b"}) || got[1].Name != "교자" || got[1].LastPrice != nil {
		t.Fatalf("%+v", got)
	}
}
