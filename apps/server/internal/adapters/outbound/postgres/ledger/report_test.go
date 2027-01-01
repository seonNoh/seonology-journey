package ledger_test

import (
	"context"
	"errors"
	"net"
	"os"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres"
	pgledger "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/ledger"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/migrations"
)

// 이 파일의 시험은 비어 있는 PostgreSQL이 필요하다. 주소가 없으면 건너뛴다.
//
//	JOURNEY_LEDGER_TEST_DSN='postgres://postgres@127.0.0.1:55463/postgres?sslmode=disable' go test ./internal/adapters/outbound/postgres/ledger/
const reportDSN = "JOURNEY_LEDGER_TEST_DSN"

const (
	viewer   = "sub-a"
	other    = "sub-b"
	wonPrice = "0.125" // 1원의 엔 가격. fx_rates에는 8로 저장한다
)

type reportFixture struct {
	*testing.T
	conn    *pgx.Conn
	store   *postgres.Store
	repo    pgledger.Repository
	service *app.Service
	now     time.Time
}

func newReportFixture(t *testing.T) *reportFixture {
	t.Helper()
	dsn := os.Getenv(reportDSN)
	if dsn == "" {
		t.Skip(reportDSN + "가 없음")
	}
	t.Parallel() // 시험마다 DB를 새로 만든다
	ctx := t.Context()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	name := "report_" + uuid.NewString()[:8]
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	config, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	config.Database = name
	conn, err := pgx.ConnectConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	f := &reportFixture{T: t, conn: conn, now: time.Date(2027, 4, 15, 3, 0, 0, 0, time.UTC)}
	f.exec("CREATE EXTENSION postgis; CREATE EXTENSION vector; CREATE EXTENSION pgcrypto")
	target := "postgres://" + config.User + "@" + net.JoinHostPort(config.Host, strconv.Itoa(int(config.Port))) + "/" + name + "?sslmode=disable"
	if f.store, err = postgres.OpenWithTracer(ctx, target, migrations.Files, postgres.RoundTripTracer{}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx := context.Background()
		f.store.Close()
		_ = conn.Close(ctx)
		_, err := admin.Exec(ctx, "DROP DATABASE "+name+" WITH (FORCE)")
		if err != nil {
			t.Error(err)
		}
		_ = admin.Close(ctx)
	})
	f.repo = pgledger.Repository{Source: f.store}
	f.service = &app.Service{Tx: f.store, Settings: f.repo, Accounts: f.repo, Categories: f.repo, Merchants: f.repo, Rules: f.repo, Transactions: f.repo, History: f.repo, Budgets: f.repo, Summaries: f.repo, Settlements: f.repo, Rates: f.repo,
		Now: func() time.Time { return f.now }}
	f.exec(`INSERT INTO users (sub, username, display_name, role, home_tz) VALUES ($1, 'seon', 'A', 'journey-admin', 'Asia/Tokyo'), ($2, 'kkogu', 'B', 'journey-admin', 'Asia/Tokyo')`, viewer, other)
	return f
}

func (f *reportFixture) exec(sql string, args ...any) {
	f.Helper()
	if _, err := f.conn.Exec(f.Context(), sql, args...); err != nil {
		f.Fatalf("%v: %s", err, sql)
	}
}

func (f *reportFixture) value(sql string, args ...any) (value int64) {
	f.Helper()
	if err := f.conn.QueryRow(f.Context(), sql, args...).Scan(&value); err != nil {
		f.Fatalf("%v: %s", err, sql)
	}
	return value
}

func (f *reportFixture) must(err error) {
	f.Helper()
	if err != nil {
		f.Fatal(err)
	}
}

func reportID() domain.ID { return domain.ID(uuid.Must(uuid.NewV7())) }

func some[T any](value T) *T { return &value }

func jpy(minor int64) money.Money { return money.Money{Minor: minor, Currency: "JPY"} }

func (f *reportFixture) account(owner *string) domain.ID {
	id := reportID()
	f.exec("INSERT INTO ledger_accounts (id, name, kind, currency, owner_sub) VALUES ($1, 'card', 'credit_card', 'JPY', $2)", id, owner)
	return id
}

func (f *reportFixture) trip(country, start, end string) domain.ID {
	id := reportID()
	f.exec(`INSERT INTO trips (id, title, countries, start_date, end_date, status, created_by, updated_by) VALUES ($1, 'trip', $2, $3::text::date, $4::text::date, 'planning', $5, $5)`,
		id, []string{country}, start, end, viewer)
	return id
}

func (f *reportFixture) category(code string) (id domain.ID) {
	f.Helper()
	f.must(f.conn.QueryRow(f.Context(), "SELECT id FROM ledger_categories WHERE code = $1", code).Scan(&id))
	return id
}

type reportTx struct {
	kind, on, category string
	minor              int64
	currency           string // 비우면 JPY
	account            domain.ID
	by                 string
	private, oneOff    bool
	personal           *string // 쓴 사람
	trip, card         *domain.ID
	status, review     string
	estimated          bool
	even               bool // 반반으로 나눈 분담을 저장한다
}

func (f *reportFixture) add(v reportTx) domain.ID {
	f.Helper()
	or := func(value, fallback string) string {
		if value == "" {
			return fallback
		}
		return value
	}
	id := reportID()
	v.kind, v.currency, v.by = or(v.kind, "expense"), or(v.currency, "JPY"), or(v.by, viewer)
	jpy := v.minor
	if v.currency == "KRW" {
		converted, err := money.Money{Minor: v.minor, Currency: v.currency}.ToJPY(wonPrice, 0)
		f.must(err)
		jpy = converted.Minor
	}
	visibility, scope := "shared", "shared"
	if v.private {
		visibility, scope = "private", "personal"
	}
	if v.personal != nil {
		scope = "personal"
	}
	state := "final"
	if v.estimated {
		state = "estimated"
	}
	sign := int64(1) // 분류 쪽 부호
	if v.kind == "refund" || v.kind == "income" {
		sign = -1
	}
	db, err := f.conn.Begin(f.Context())
	f.must(err)
	run := func(sql string, args ...any) {
		f.Helper()
		if _, err := db.Exec(f.Context(), sql, args...); err != nil {
			f.Fatalf("%v: %s", err, sql)
		}
	}
	run(`INSERT INTO ledger_transactions (id, type, status, review_state, occurred_at, occurred_tz, booked_on, total_minor, currency, base_minor_jpy, scope, beneficiary_sub, visibility, one_off, trip_id, card_id, created_by)
		VALUES ($1, $2, $3, $4, $5::text::date, 'Asia/Tokyo', $5::text::date, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)`,
		id, v.kind, or(v.status, "posted"), or(v.review, "confirmed"), v.on, v.minor, v.currency, jpy, scope, v.personal, visibility, v.oneOff, v.trip, v.card, v.by)
	run("INSERT INTO ledger_entries (id, transaction_id, account_id, amount_minor, base_minor_jpy, amount_state) VALUES ($1, $2, $3, $4, $4, $5)", reportID(), id, v.account, -sign*jpy, state)
	run("INSERT INTO ledger_splits (id, transaction_id, category_id, amount_minor, currency, base_minor_jpy) SELECT $1, $2, id, $4, $5, $6 FROM ledger_categories WHERE code = $3",
		reportID(), id, or(v.category, "food.grocery"), sign*v.minor, v.currency, sign*jpy)
	if v.even {
		run("INSERT INTO ledger_shares (transaction_id, user_sub, share_bps, owed_minor_jpy) VALUES ($1, $2, 5000, $4), ($1, $3, 5000, $5)", id, viewer, other, sign*(jpy-jpy/2), sign*(jpy/2))
	}
	f.must(db.Commit(f.Context()))
	return id
}

// within은 요청 하나의 DB 왕복 횟수를 함께 확인한다.
func (f *reportFixture) within(limit int, run func(ctx context.Context) error) {
	f.Helper()
	ctx, count := postgres.WithRoundTripCounter(f.Context())
	f.must(run(ctx))
	if count() > limit {
		f.Errorf("DB 왕복 %d회, 한도 %d회", count(), limit)
	}
}

func (f *reportFixture) summary(user, month string) (value app.LedgerSummary) {
	f.Helper()
	f.within(3, func(ctx context.Context) (err error) {
		value, err = f.service.GetSummary(ctx, user, month)
		return err
	})
	return value
}

func (f *reportFixture) tripLedger(user string, id domain.ID) (value app.TripLedgerSummary) {
	f.Helper()
	f.within(3, func(ctx context.Context) (err error) {
		value, err = f.service.GetTripLedger(ctx, user, id)
		return err
	})
	return value
}

func TestMonthSummary(t *testing.T) {
	f := newReportFixture(t)
	joint, mine, theirs := f.account(nil), f.account(some(viewer)), f.account(some(other))
	trashed := f.trip("JP", "2027-04-01", "2027-04-03")
	f.exec("UPDATE trips SET deleted_at = now() WHERE id = $1", trashed)
	live := f.trip("JP", "2027-04-20", "2027-04-22")

	for day := domain.Date("2027-01-01"); day < "2027-04-01"; day = nextDay(day) {
		f.add(reportTx{on: string(day), minor: 7000, account: joint})
	}
	f.add(reportTx{on: "2027-04-02", minor: 60000, account: mine, category: "food.eatout"})
	f.add(reportTx{on: "2027-04-03", minor: 70000, account: theirs, category: "food"})
	f.add(reportTx{kind: "refund", on: "2027-04-15", minor: 10000, account: mine, category: "food.eatout"})
	f.add(reportTx{on: "2027-04-01", minor: 80000, account: joint, category: "home.rent"})
	f.add(reportTx{kind: "income", on: "2027-04-05", minor: 300000, account: joint, category: "in.salary"})
	// 합계에는 넣고 지출 속도에서는 빼는 거래
	f.add(reportTx{on: "2027-04-02", minor: 1000, account: joint, trip: &trashed, category: "travel.activity"})
	f.add(reportTx{on: "2027-04-04", minor: 2000, account: joint, oneOff: true})
	f.add(reportTx{on: "2027-04-04", minor: 500000, account: joint, category: "living"}) // 평소의 10배 초과
	// 합계에서 빼는 거래
	f.add(reportTx{on: "2027-04-04", minor: 111, account: joint, status: "voided"})
	f.exec("UPDATE ledger_transactions SET deleted_at = now() WHERE id = $1", f.add(reportTx{on: "2027-04-04", minor: 222, account: joint}))
	f.add(reportTx{on: "2027-04-06", minor: 333, account: theirs, by: other, private: true, category: "beauty", review: "needs_review"})
	f.add(reportTx{on: "2027-04-06", minor: 50, account: mine, private: true, category: "health", review: "needs_review"})
	// 결제 전 예약금. 결제한 카드와 후보는 뺀다
	card := func(title, status, state string, cost int, currency string) domain.ID {
		id := reportID()
		f.exec(`INSERT INTO plan_cards (id, trip_id, category, status, title, cost_amount, cost_currency, cost_state, created_by, updated_by)
			VALUES ($1, $2, 'lodging', $3, $4, $5, $6, $7, $8, $8)`, id, live, status, title, cost, currency, state, viewer)
		return id
	}
	card("reserved", "planned", "reserved", 30000, "JPY")
	card("confirmed", "confirmed", "estimated", 80000, "KRW")
	card("plan", "planned", "estimated", 9999, "JPY")
	card("candidate", "candidate", "reserved", 9999, "JPY")
	paid := card("paid", "confirmed", "reserved", 5000, "JPY")
	f.add(reportTx{on: "2027-04-10", minor: 5000, account: joint, trip: &live, card: &paid, category: "travel.lodging"})
	f.must(f.repo.SaveRates(t.Context(), []app.FXRate{{Date: reportDate("2027-04-14"), Base: "JPY", Quote: "KRW", Source: "ecb", Rate: "8"}}))
	// 확인함
	scan := func(owner, visibility, state string) domain.ID {
		id := reportID()
		f.exec("INSERT INTO receipt_scans (id, source, owner_sub, visibility, state) VALUES ($1, 'web', $2, $3, $4)", id, owner, visibility, state)
		return id
	}
	scan(viewer, "shared", "failed")
	scan(other, "private", "failed")
	f.exec("INSERT INTO receipts (id, scan_id, seq, owner_sub, visibility) VALUES ($1, $2, 1, $3, 'shared')", reportID(), scan(other, "shared", "done"), other)

	food, eatout, home := f.category("food"), f.category("food.eatout"), f.category("home")
	_, err := f.service.ReplaceBudgets(t.Context(), viewer, app.BudgetReplace{Month: some(domain.Date("2027-04-01")), Budgets: []app.BudgetInput{
		{Amount: jpy(900000)}, {CategoryID: &food, Amount: jpy(150000)}, {CategoryID: &home, OwnerSub: some(viewer), Amount: jpy(1)},
	}})
	f.must(err)

	got := f.summary(viewer, "2027-04")
	const spent = 60000 + 70000 - 10000 + 80000 + 1000 + 2000 + 500000 + 5000 + 50
	if got.ExpenseJPY != spent || got.FixedJPY != 80000 || got.VariableJPY != spent-80000 || got.IncomeJPY != 300000 || got.SpentTodayJPY != -10000 {
		t.Errorf("totals = %d %d %d %d %d", got.ExpenseJPY, got.FixedJPY, got.VariableJPY, got.IncomeJPY, got.SpentTodayJPY)
	}
	// 속도 = 0.5 × 120,050÷15 + 0.5 × 7,000. 예약금 40,000엔은 남은 돈에서 뺀다.
	if want := int64(spent + 40000 + (120050+7000*15)/2); got.ForecastJPY != want || *got.RemainingJPY != 900000-spent-40000 {
		t.Errorf("forecast = %d, want %d, remaining %d", got.ForecastJPY, want, *got.RemainingJPY)
	}
	index := func(id domain.ID) app.CategoryAmount {
		i := slices.IndexFunc(got.Categories, func(v app.CategoryAmount) bool { return v.CategoryID == id })
		if i < 0 {
			t.Fatalf("분류 %s가 없음", id)
		}
		return got.Categories[i]
	}
	// 예산이 있는 상위 분류는 하위 분류의 지출을 포함한다. 지난달의 31일은 모두 장보기 7,000엔이다.
	if v := index(food); v.SpentJPY != 122000 || *v.BudgetJPY != 150000 || v.PreviousJPY != 217000 || v.Count != 4 {
		t.Errorf("food = %+v, budget %v", v, v.BudgetJPY)
	}
	if v := index(eatout); v.SpentJPY != 50000 || v.BudgetJPY != nil || v.Count != 2 {
		t.Errorf("eatout = %+v", v)
	}
	if got.HiddenCount != 1 || got.ReviewCount != 3 || len(got.Upcoming) != 0 {
		t.Errorf("hidden %d, review %d", got.HiddenCount, got.ReviewCount)
	}
	if len(got.People) != 3 || got.People[0].UserSub != nil || *got.People[1].UserSub != viewer || got.People[1].PaidJPY != 50050 || got.People[2].PaidJPY != 70000 {
		t.Errorf("people = %+v", got.People)
	}
	total := int64(0)
	for _, day := range got.Days {
		total += day.SpentJPY
	}
	if total != spent || got.Days[0].Date != "2027-04-01" {
		t.Errorf("days = %+v", got.Days)
	}

	// 상대에게는 내 개인 거래 50엔 대신 상대의 개인 거래 333엔이 들어간다.
	theirsView := f.summary(other, "2027-04")
	if theirsView.ExpenseJPY != spent-50+333 || theirsView.HiddenCount != 1 || theirsView.ReviewCount != 4 {
		t.Errorf("other = %d, hidden %d, review %d", theirsView.ExpenseJPY, theirsView.HiddenCount, theirsView.ReviewCount)
	}
	for _, row := range theirsView.Categories {
		if row.CategoryID == f.category("health") {
			t.Error("상대에게 내 개인 거래의 분류가 보임")
		}
	}
}

func TestMonthHistory(t *testing.T) {
	f := newReportFixture(t)
	joint := f.account(nil)
	period, err := app.NewMonthRange("2027-04", 1, "2027-04-15")
	f.must(err)
	figures := func() app.MonthFigures {
		value, err := f.repo.MonthFigures(t.Context(), viewer, period)
		f.must(err)
		return value
	}
	if v := figures(); v.HistoryMonths != 0 || len(v.DailyVariable) != 0 {
		t.Fatalf("empty = %+v", v)
	}
	f.add(reportTx{on: "2027-03-20", minor: 100, account: joint})
	if v := figures(); v.HistoryMonths != 0 || len(v.DailyVariable) != 12 {
		t.Fatalf("12일 = %d개월, %d일", v.HistoryMonths, len(v.DailyVariable))
	}
	f.add(reportTx{on: "2027-02-01", minor: 100, account: joint})
	if v := figures(); v.HistoryMonths != 2 || len(v.DailyVariable) != 59 {
		t.Fatalf("2개월 = %d개월, %d일", v.HistoryMonths, len(v.DailyVariable))
	}
	f.add(reportTx{on: "2026-05-01", minor: 100, account: joint})
	if v := figures(); v.HistoryMonths != 3 || len(v.DailyVariable) != 90 {
		t.Fatalf("3개월 = %d개월, %d일", v.HistoryMonths, len(v.DailyVariable))
	}
}

func TestBudgets(t *testing.T) {
	f := newReportFixture(t)
	joint, theirs := f.account(nil), f.account(some(other))
	food := f.category("food")
	f.exec("UPDATE household_settings SET month_start_day = 25")
	march, april := domain.Date("2027-03-01"), domain.Date("2027-04-01")
	replace := func(user string, in app.BudgetReplace) []app.Budget {
		t.Helper()
		page, err := f.service.ReplaceBudgets(t.Context(), user, in)
		f.must(err)
		return page.Items
	}
	both := app.RolloverBoth
	replace(viewer, app.BudgetReplace{Month: &march, Budgets: []app.BudgetInput{{Amount: jpy(10000)}, {CategoryID: &food, Amount: jpy(5000)}, {OwnerSub: some(viewer), Amount: jpy(700)}}})
	replace(other, app.BudgetReplace{Month: &march, Budgets: []app.BudgetInput{{Amount: jpy(10000)}, {CategoryID: &food, Amount: jpy(5000)}, {OwnerSub: some(other), Amount: jpy(9)}}})
	if n := f.value("SELECT count(*) FROM budgets"); n != 4 {
		t.Fatalf("상대의 저장이 내 개인 예산을 바꿈: %d행", n)
	}
	if n := f.value("SELECT max(version) FROM budgets"); n != 1 {
		t.Fatalf("같은 값인데 version이 %d", n)
	}
	// 3월은 3월 25일부터 4월 24일까지이다.
	f.add(reportTx{on: "2027-03-24", minor: 9999, account: joint})
	f.add(reportTx{on: "2027-03-25", minor: 3000, account: joint, category: "food.eatout"})
	f.add(reportTx{on: "2027-04-24", minor: 500, account: joint, category: "living"})
	f.add(reportTx{on: "2027-04-24", minor: 77, account: theirs, by: other, private: true, category: "food"})
	items := replace(viewer, app.BudgetReplace{Month: &april, Budgets: []app.BudgetInput{{Amount: jpy(10000), Rollover: &both}, {CategoryID: &food, Amount: jpy(5000), Rollover: &both}, {OwnerSub: some(viewer), Amount: jpy(700), Rollover: &both}}})
	if len(items) != 3 {
		t.Fatalf("april = %+v", items)
	}
	for _, item := range items {
		want := int64(6500) // 10,000 - 3,000 - 500
		if item.CategoryID != nil {
			want = 2000
		} else if item.OwnerSub != nil {
			want = 700
		}
		if item.CarriedMinor != want {
			t.Errorf("carried = %+v, want %d", item, want)
		}
	}
	var page []app.Budget
	f.within(1, func(ctx context.Context) error {
		result, err := f.service.ListBudgets(ctx, other, app.BudgetQuery{Month: &april})
		page = result.Items
		return err
	})
	if len(page) != 2 || page[0].CategoryID != nil || page[0].CarriedMinor != 6500-77 {
		t.Fatalf("other = %+v", page)
	}
	// 쪽을 나눠도 빠지거나 겹치지 않는다.
	seen := map[domain.ID]bool{}
	query := app.BudgetQuery{}
	query.Limit = some(2)
	for {
		result, err := f.service.ListBudgets(t.Context(), viewer, query)
		f.must(err)
		for _, item := range result.Items {
			seen[item.ID] = true
		}
		if query.Cursor = result.NextCursor; query.Cursor == nil {
			break
		}
	}
	if len(seen) != 6 {
		t.Fatalf("pages = %d", len(seen))
	}

	may := domain.Date("2027-05-01")
	replace(viewer, app.BudgetReplace{Month: &may, CopyToFollowing: true, Budgets: []app.BudgetInput{{Amount: jpy(1)}}})
	if n := f.value("SELECT count(*) FROM budgets WHERE month BETWEEN '2027-05-01' AND '2028-04-01'"); n != 12 {
		t.Fatalf("copied = %d", n)
	}
	replace(viewer, app.BudgetReplace{Month: &may, CopyToFollowing: true})
	if n := f.value("SELECT count(*) FROM budgets WHERE month >= '2027-05-01'"); n != 0 {
		t.Fatalf("cleared = %d", n)
	}
	if _, err := f.service.ReplaceBudgets(t.Context(), viewer, app.BudgetReplace{Month: &may, Budgets: []app.BudgetInput{{CategoryID: some(reportID()), Amount: jpy(1)}}}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("missing category = %v", err)
	}
}

func TestTripBudgetSync(t *testing.T) {
	f := newReportFixture(t)
	trip := f.trip("KR", "2027-04-10", "2027-04-12")
	food := f.category("food")
	won := money.Money{Minor: 300000, Currency: "KRW"}
	state := func() (jpy, krw *int64, version int) {
		t.Helper()
		f.must(f.conn.QueryRow(t.Context(), "SELECT budget_jpy, budget_krw, version FROM trips WHERE id = $1", trip).Scan(&jpy, &krw, &version))
		return jpy, krw, version
	}
	replace := func(budgets ...app.BudgetInput) {
		t.Helper()
		_, err := f.service.ReplaceBudgets(t.Context(), viewer, app.BudgetReplace{TripID: &trip, Budgets: budgets})
		f.must(err)
	}
	replace(app.BudgetInput{Amount: jpy(50000)}, app.BudgetInput{Amount: won}, app.BudgetInput{CategoryID: &food, Amount: jpy(100)})
	if jpy, krw, version := state(); *jpy != 50000 || *krw != 300000 || version != 2 {
		t.Fatalf("trip = %v %v %d", *jpy, *krw, version)
	}
	replace(app.BudgetInput{Amount: jpy(50000)}, app.BudgetInput{Amount: won})
	if _, _, version := state(); version != 2 {
		t.Fatalf("전체 예산이 같은데 여행의 version이 %d", version)
	}
	replace(app.BudgetInput{CategoryID: &food, Amount: jpy(100)}, app.BudgetInput{Amount: won})
	if jpy, krw, version := state(); jpy != nil || *krw != 300000 || version != 3 {
		t.Fatalf("trip = %v %v %d", jpy, krw, version)
	}

	// 여행에서 예산으로
	f.must(f.store.WithinTx(t.Context(), func(ctx context.Context) error {
		return pgledger.SyncTripBudgetsFromTrip(ctx, f.store.DB(ctx), trip, some(int64(7000)), some(int64(0)))
	}))
	whole := "FROM budgets WHERE trip_id = $1 AND category_id IS NULL"
	if n := f.value("SELECT count(*) "+whole, trip); n != 1 || f.value("SELECT amount_minor "+whole, trip) != 7000 {
		t.Fatalf("budgets = %d", n)
	}
	f.must(f.repo.SetTripTotals(t.Context(), viewer, trip, nil, nil))
	if n := f.value("SELECT count(*) FROM budgets WHERE trip_id = $1", trip); n != 1 { // 분류 예산은 남는다
		t.Fatalf("budgets = %d", n)
	}
	if _, _, version := state(); version != 3 {
		t.Fatalf("trip version = %d", version)
	}

	f.exec("UPDATE trips SET deleted_at = now() WHERE id = $1", trip)
	if _, err := f.service.ReplaceBudgets(t.Context(), viewer, app.BudgetReplace{TripID: &trip}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("trashed trip = %v", err)
	}
	if n := f.value("SELECT count(*) FROM budgets WHERE trip_id = $1", trip); n != 1 {
		t.Fatal("실패한 저장이 예산을 지움")
	}
	if _, err := f.service.GetTripLedger(t.Context(), viewer, trip); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("trashed ledger = %v", err)
	}
	if _, err := f.service.GetBudgetDraft(t.Context(), viewer, trip); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("trashed draft = %v", err)
	}
}

func TestTripLedger(t *testing.T) {
	f := newReportFixture(t)
	joint, theirs := f.account(nil), f.account(some(other))
	japan, korea := f.trip("JP", "2027-01-01", "2027-01-02"), f.trip("KR", "2027-02-01", "2027-02-03")
	f.trip("KR", "2027-03-01", "2027-03-02") // 지출이 없는 여행은 비교하지 않는다
	now := f.trip("KR", "2027-04-14", "2027-04-17")
	f.must(f.repo.SaveRates(t.Context(), []app.FXRate{{Date: reportDate("2027-04-14"), Base: "JPY", Quote: "KRW", Source: "ecb", Rate: "8"}}))
	f.add(reportTx{on: "2027-01-01", minor: 90000, account: joint, trip: &japan})
	f.add(reportTx{on: "2027-01-10", minor: 1000, account: joint, trip: &korea, category: "travel.transport"}) // 출발 전 결제
	f.add(reportTx{on: "2027-02-01", minor: 4000, account: joint, trip: &korea, category: "food.eatout"})
	f.add(reportTx{on: "2027-02-02", minor: 6000, account: joint, trip: &korea, category: "food.eatout"})
	f.add(reportTx{on: "2027-02-03", minor: 5000, account: joint, trip: &korea, category: "food.eatout"})
	f.add(reportTx{on: "2027-02-03", minor: 7000, account: joint, trip: &korea, category: "souvenir"})
	f.add(reportTx{on: "2027-02-02", minor: 777, account: theirs, by: other, private: true, trip: &korea, category: "food.eatout"})

	f.add(reportTx{on: "2027-03-01", minor: 20000, account: joint, trip: &now, category: "travel.transport"})
	f.add(reportTx{on: "2027-04-14", minor: 80000, currency: "KRW", account: joint, trip: &now, category: "food.eatout"})
	f.add(reportTx{on: "2027-04-15", minor: 3000, account: joint, trip: &now, category: "food.eatout"})
	f.add(reportTx{kind: "refund", on: "2027-04-14", minor: 8000, currency: "KRW", account: joint, trip: &now, category: "food.eatout"})
	f.add(reportTx{on: "2027-04-15", minor: 555, account: theirs, by: other, private: true, trip: &now, category: "beauty"})
	f.exec(`INSERT INTO plan_cards (id, trip_id, category, status, title, cost_amount, cost_currency, cost_state, created_by, updated_by) VALUES
		($1, $3, 'lodging', 'planned', 'unpaid', 6000, 'JPY', 'reserved', $4, $4), ($2, $3, 'transit', 'planned', 'paid', 20000, 'JPY', 'paid', $4, $4)`, reportID(), reportID(), now, viewer)
	_, err := f.service.ReplaceBudgets(t.Context(), viewer, app.BudgetReplace{TripID: &now, Budgets: []app.BudgetInput{{Amount: jpy(50000)}, {Amount: money.Money{Minor: 80000, Currency: "KRW"}}}})
	f.must(err)

	got := f.tripLedger(viewer, now)
	// 60,000 - (20,000 + 10,000 - 1,000) - 6,000 = 25,000. 남은 3일로 나누면 8,333엔이고 오늘 쓴 3,000엔을 뺀다.
	if got.SpentJPY != 32000 || *got.BudgetJPY != 60000 || got.ReservedJPY != 6000 || *got.AllowanceTodayJPY != 5333 || got.DaysLeft != 3 {
		t.Errorf("trip = %+v, allowance %v", got, *got.AllowanceTodayJPY)
	}
	if !slices.Equal(got.Spent, []money.Money{jpy(23000), {Minor: 72000, Currency: "KRW"}}) {
		t.Errorf("spent = %+v", got.Spent)
	}
	// 같은 나라의 여행만 비교한다. 23,000엔 ÷ 3일
	if got.PastTripCount != 1 || *got.PastPerDayJPY != 7667 || got.PerDayJPY != 16000 || len(got.Categories) != 2 {
		t.Errorf("past = %d, %v, %d", got.PastTripCount, *got.PastPerDayJPY, got.PerDayJPY)
	}
	if v := f.tripLedger(other, now); v.SpentJPY != 32555 || *v.PastPerDayJPY != 7926 {
		t.Errorf("other = %+v", v)
	}

	var draft app.BudgetDraft
	f.within(1, func(ctx context.Context) (err error) {
		draft, err = f.service.GetBudgetDraft(ctx, viewer, now)
		return err
	})
	if draft.ReservedJPY != 26000 { // 결제한 20,000엔도 포함한다
		t.Errorf("draft = %+v", draft)
	}
}

// 초안의 「오늘」은 실제 시각이므로 이미 끝난 여행으로 확인한다.
func TestTripDraft(t *testing.T) {
	f := newReportFixture(t)
	joint, theirs := f.account(nil), f.account(some(other))
	next := f.trip("TW", "2030-05-01", "2030-05-04")
	draft := func(user string) app.BudgetDraft {
		value, err := f.service.GetBudgetDraft(t.Context(), user, next)
		f.must(err)
		return value
	}
	if got := draft(viewer); got.TotalJPY != 0 || len(got.BasedOn) != 0 || len(got.Daily) != 0 {
		t.Fatalf("first trip = %+v", got)
	}
	elsewhere := f.trip("JP", "2025-01-01", "2025-01-03")
	for i, minor := range []int64{4000, 6000, 5000} {
		f.add(reportTx{on: "2025-01-0" + string(rune('1'+i)), minor: minor, account: joint, trip: &elsewhere, category: "food.eatout"})
	}
	f.add(reportTx{on: "2025-01-03", minor: 7000, account: joint, trip: &elsewhere, category: "souvenir"})
	f.add(reportTx{on: "2025-01-03", minor: 9000, account: theirs, by: other, private: true, trip: &elsewhere, category: "food.eatout"})
	if got := draft(viewer); got.TotalJPY != 20000 || !slices.Equal(got.BasedOn, []domain.ID{elsewhere}) || len(got.Daily) != 1 || got.Daily[0].Count != 3 {
		t.Fatalf("other country = %+v", got)
	}
	if got := draft(other); got.TotalJPY != 24000 {
		t.Fatalf("other = %+v", got)
	}
	same := f.trip("TW", "2025-02-01", "2025-02-01")
	f.add(reportTx{on: "2025-02-01", minor: 1000, account: joint, trip: &same, category: "food.eatout"})
	if got := draft(viewer); got.TotalJPY != 4000 || !slices.Equal(got.BasedOn, []domain.ID{same}) {
		t.Fatalf("same country = %+v", got)
	}
}

func TestSettlements(t *testing.T) {
	f := newReportFixture(t)
	joint, mine, theirs := f.account(nil), f.account(some(viewer)), f.account(some(other))
	first := f.add(reportTx{on: "2027-04-01", minor: 120000, account: mine, even: true, estimated: true})
	f.add(reportTx{on: "2027-04-02", minor: 80000, account: theirs, by: other, even: true})
	gift := f.add(reportTx{on: "2027-04-03", minor: 3000, account: mine, personal: some(other)})
	f.add(reportTx{on: "2027-04-03", minor: 50000, account: joint, even: true})
	f.add(reportTx{on: "2027-04-03", minor: 400, account: mine, private: true})
	f.add(reportTx{on: "2027-04-03", minor: 500, account: theirs, by: other, private: true})
	// 공동 지출로 표시한 개인 거래도 정산에 넣지 않는다.
	f.exec("UPDATE ledger_transactions SET scope = 'shared' WHERE visibility = 'private'")
	f.add(reportTx{on: "2027-03-31", minor: 999, account: mine, even: true})

	preview := func(user string, from, to domain.Date) (value app.SettlementPreview) {
		t.Helper()
		f.within(3, func(ctx context.Context) (err error) {
			value, err = f.service.PreviewSettlement(ctx, user, from, to)
			return err
		})
		return value
	}
	for _, user := range []string{viewer, other} {
		got := preview(user, "2027-04-01", "2027-04-30")
		if *got.FromSub != other || *got.ToSub != viewer || got.AmountJPY != 23000 || got.EstimatedCount != 1 || len(got.People) != 2 {
			t.Fatalf("%s = %+v", user, got)
		}
	}

	version := f.value("SELECT version FROM ledger_transactions WHERE id = $1", gift)
	in := app.SettlementInput{ID: reportID(), From: "2027-04-01", To: "2027-04-30"}
	// 두 사람이 동시에 눌러도 한 번만 정산된다.
	results := make(chan error, 2)
	for _, user := range []string{viewer, other} {
		request := in
		if user == other {
			request.ID = reportID()
		}
		go func() {
			_, err := f.service.CreateSettlement(t.Context(), user, request)
			results <- err
		}()
	}
	failed := 0
	for range 2 {
		if err := <-results; errors.Is(err, domain.ErrValidation) {
			failed++
		} else {
			f.must(err)
		}
	}
	if failed != 1 || f.value("SELECT count(*) FROM settlements") != 1 || f.value("SELECT amount_minor_jpy FROM settlements") != 23000 {
		t.Fatalf("동시 정산: 실패 %d건", failed)
	}
	if n := f.value("SELECT version FROM ledger_transactions WHERE id = $1", gift); n != version+1 {
		t.Fatalf("version = %d", n)
	}
	if n := f.value("SELECT settled_minor_jpy FROM ledger_shares WHERE transaction_id = $1 AND user_sub = $2", first, other); n != -60000 {
		t.Fatalf("settled = %d", n)
	}
	if n := f.value("SELECT count(*) FROM ledger_shares s JOIN ledger_transactions t ON t.id = s.transaction_id WHERE t.visible_to IS NOT NULL OR s.settlement_id IS NOT NULL AND t.booked_on < '2027-04-01'"); n != 0 {
		t.Fatalf("정산하면 안 되는 거래 %d건", n)
	}
	if got := preview(viewer, "2027-04-01", "2027-04-30"); got.AmountJPY != 0 || got.FromSub != nil {
		t.Fatalf("again = %+v", got)
	}

	// 정산한 거래를 고치면 차액이 다음 달의 정산에 들어간다.
	f.exec(`WITH e AS (UPDATE ledger_entries SET amount_minor = -130000, base_minor_jpy = -130000 WHERE transaction_id = $1),
		s AS (UPDATE ledger_splits SET amount_minor = 130000, base_minor_jpy = 130000 WHERE transaction_id = $1),
		h AS (UPDATE ledger_shares SET owed_minor_jpy = 65000 WHERE transaction_id = $1)
		UPDATE ledger_transactions SET total_minor = 130000, base_minor_jpy = 130000, version = version + 1, updated_at = clock_timestamp() WHERE id = $1`, first)
	if got := preview(other, "2027-05-01", "2027-05-31"); got.AmountJPY != 5000 || *got.FromSub != other {
		t.Fatalf("edited = %+v", got)
	}
	f.exec("UPDATE ledger_transactions SET deleted_at = clock_timestamp(), updated_at = clock_timestamp() WHERE id = $1", gift)
	if got := preview(other, "2027-05-01", "2027-05-31"); got.AmountJPY != 2000 || *got.FromSub != other {
		t.Fatalf("deleted = %+v", got)
	}
	in.ID = reportID()
	in.From, in.To = "2027-05-01", "2027-05-31"
	saved, err := f.service.CreateSettlement(t.Context(), viewer, in)
	f.must(err)
	if saved.AmountJPY != 2000 || saved.CreatedAt.IsZero() || saved.CreatedBy != viewer {
		t.Fatalf("second = %+v", saved)
	}
	if got := preview(viewer, "2027-05-01", "2027-05-31"); got.AmountJPY != 0 {
		t.Fatalf("settled edit = %+v", got)
	}

	query := app.BudgetQuery{}
	query.Limit = some(1)
	page, err := f.service.ListSettlements(t.Context(), other, query.PageRequest)
	f.must(err)
	if len(page.Items) != 1 || page.Items[0].ID != saved.ID || page.NextCursor == nil {
		t.Fatalf("page = %+v", page)
	}
	query.Cursor = page.NextCursor
	if page, err = f.service.ListSettlements(t.Context(), other, query.PageRequest); err != nil || len(page.Items) != 1 || page.NextCursor != nil {
		t.Fatalf("last page = %+v, %v", page, err)
	}
}

// 정산을 완료하면 이체 거래가 생기고 지출 합계와 다음 정산은 그대로이다. 정산한 거래를 Writer로 고치면 차액만 남는다.
func TestSettlementTransfer(t *testing.T) {
	f := newReportFixture(t)
	mine, theirs := f.account(some(viewer)), f.account(some(other))
	f.exec("UPDATE ledger_accounts SET visibility = 'balance_only' WHERE id = $1", theirs)
	expense := f.add(reportTx{on: "2027-04-01", minor: 10000, account: mine, even: true})
	gift := f.add(reportTx{on: "2027-04-02", minor: 3000, account: mine, personal: some(other)})
	in := app.SettlementInput{ID: reportID(), From: "2027-04-01", To: "2027-04-30", FromAccountID: &theirs, ToAccountID: &mine}
	reversed := in
	reversed.FromAccountID, reversed.ToAccountID = &mine, &theirs
	if _, err := f.service.CreateSettlement(t.Context(), viewer, reversed); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("reversed accounts = %v", err)
	}
	before := f.summary(viewer, "2027-04").ExpenseJPY
	// 상대가 잔액만 공개한 계정에서는 돈을 보낼 수 없다. 계정 주인이 정산을 완료한다.
	if _, err := f.service.CreateSettlement(t.Context(), viewer, in); !errors.Is(err, domain.ErrValidation) || f.value("SELECT count(*) FROM settlements") != 0 {
		t.Fatalf("상대의 계정에서 보냄: %v", err)
	}
	saved, err := f.service.CreateSettlement(t.Context(), other, in)
	f.must(err)
	if saved.AmountJPY != 8000 || saved.TransactionID == nil {
		t.Fatalf("settlement = %+v", saved)
	}
	for _, user := range []string{viewer, other} {
		transfer, err := f.service.GetTransaction(t.Context(), user, *saved.TransactionID)
		f.must(err)
		if transfer.Type != app.TypeTransfer || transfer.Visibility != app.VisibilityShared || transfer.BaseJPY != 8000 || len(transfer.Splits) != 0 {
			t.Fatalf("transfer = %+v", transfer)
		}
	}
	if n := f.value("SELECT sum(base_minor_jpy) FROM ledger_entries WHERE transaction_id = $1", saved.TransactionID); n != 0 {
		t.Fatalf("이체의 합 = %d", n)
	}
	if after := f.summary(viewer, "2027-04").ExpenseJPY; after != before {
		t.Fatalf("expense = %d, want %d", after, before)
	}

	patch := func(id domain.ID, in app.TransactionPatch) {
		t.Helper()
		current, err := f.service.GetTransaction(t.Context(), viewer, id)
		f.must(err)
		in.Version = current.Version
		_, err = f.service.Patch(t.Context(), viewer, id, in)
		f.must(err)
	}
	amount := func(want int64) {
		t.Helper()
		got, err := f.service.PreviewSettlement(t.Context(), other, "2027-05-01", "2027-05-31")
		f.must(err)
		if got.AmountJPY != want || want > 0 && *got.FromSub != other {
			t.Fatalf("next = %+v, want %d", got, want)
		}
	}
	amount(0)
	patch(expense, app.TransactionPatch{Total: some(jpy(12000))})
	amount(1000)
	patch(gift, app.TransactionPatch{Total: some(jpy(3500))})
	amount(1500)
	f.must(f.service.Delete(t.Context(), viewer, expense)) // 5,000엔을 돌려주고 500엔을 받는다
	got, err := f.service.PreviewSettlement(t.Context(), other, "2027-05-01", "2027-05-31")
	f.must(err)
	if got.AmountJPY != 4500 || *got.FromSub != viewer {
		t.Fatalf("deleted = %+v", got)
	}
}

func TestRates(t *testing.T) {
	f := newReportFixture(t)
	f.must(f.repo.SaveRates(t.Context(), []app.FXRate{
		{Date: reportDate("2026-12-31"), Base: "JPY", Quote: "KRW", Source: "ecb", Rate: "8.2416"},
		{Date: reportDate("2027-01-04"), Base: "JPY", Quote: "KRW", Source: "ecb", Rate: "8.3"},
		{Date: reportDate("2026-12-31"), Base: "JPY", Quote: "USD", Source: "ecb", Rate: "0.0061746"},
	}))
	f.must(f.repo.SaveRates(t.Context(), []app.FXRate{{Date: reportDate("2027-01-04"), Base: "JPY", Quote: "KRW", Source: "ecb", Rate: "8.31"}}))
	get := func(on domain.Date) (value app.FXRates) {
		t.Helper()
		f.within(1, func(ctx context.Context) (err error) {
			value, err = f.service.GetFXRates(ctx, viewer, app.FXQuery{Date: on, Base: "JPY", Quotes: []string{"KRW", "USD", "TWD"}})
			return err
		})
		return value
	}
	// 1월 2일은 토요일이라 직전 고시일의 값이다.
	if got := get("2027-01-02"); got.Date != "2026-12-31" || got.Rates["KRW"] != "8.2416" || got.Rates["USD"] != "0.0061746" || len(got.Rates) != 2 {
		t.Fatalf("weekend = %+v", got)
	}
	if got := get("2027-01-04"); got.Rates["KRW"] != "8.31" {
		t.Fatalf("updated = %+v", got)
	}
	if got := get("2020-01-01"); len(got.Rates) != 0 {
		t.Fatalf("old = %+v", got)
	}
}

func reportDate(value string) time.Time {
	result, err := time.Parse(time.DateOnly, value)
	if err != nil {
		panic(err)
	}
	return result
}

func nextDay(value domain.Date) domain.Date {
	return domain.Date(reportDate(string(value)).AddDate(0, 0, 1).Format(time.DateOnly))
}
