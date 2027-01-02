package household_test

import (
	"context"
	"net"
	"os"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres"
	pghousehold "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/household"
	pgledger "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/ledger"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/household"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	household "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/household"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
	"git.seonology.com/seonology/seonology-journey/apps/server/migrations"
)

// 이 파일의 시험은 비어 있는 PostgreSQL이 필요하다. 가계부 저장소의 시험과 같은 주소를 쓰며, 없으면 건너뛴다.
const testDSN = "JOURNEY_LEDGER_TEST_DSN"

const (
	me    = "sub-a"
	other = "sub-b"
)

type fixture struct {
	*testing.T
	conn *pgx.Conn
	repo pghousehold.Repository
}

func open(t *testing.T) *fixture {
	t.Helper()
	dsn := os.Getenv(testDSN)
	if dsn == "" {
		t.Skip(testDSN + "가 없음")
	}
	t.Parallel() // 시험마다 DB를 새로 만든다
	admin, err := pgx.Connect(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	name := "household_" + uuid.NewString()[:8]
	if _, err := admin.Exec(t.Context(), "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	config, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	config.Database = name
	conn, err := pgx.ConnectConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{T: t, conn: conn}
	f.exec("CREATE EXTENSION postgis; CREATE EXTENSION vector; CREATE EXTENSION pgcrypto")
	target := "postgres://" + config.User + "@" + net.JoinHostPort(config.Host, strconv.Itoa(int(config.Port))) + "/" + name + "?sslmode=disable"
	store, err := postgres.OpenWithTracer(t.Context(), target, migrations.Files, postgres.RoundTripTracer{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx := context.Background()
		store.Close()
		_ = conn.Close(ctx)
		if _, err := admin.Exec(ctx, "DROP DATABASE "+name+" WITH (FORCE)"); err != nil {
			t.Error(err)
		}
		_ = admin.Close(ctx)
	})
	f.repo = pghousehold.Repository{Source: store}
	f.exec("INSERT INTO users (sub, username, display_name) VALUES ($1, 'seon', 'A'), ($2, 'kkogu', 'B')", me, other)
	return f
}

func (f *fixture) exec(sql string, args ...any) {
	f.Helper()
	if _, err := f.conn.Exec(f.Context(), sql, args...); err != nil {
		f.Fatalf("%v: %s", err, sql)
	}
}

func (f *fixture) must(err error) {
	f.Helper()
	if err != nil {
		f.Fatal(err)
	}
}

func newID() domain.ID { return domain.ID(uuid.Must(uuid.NewV7())) }

func (f *fixture) account(kind, currency string, owner *string, visibility string) domain.ID {
	f.Helper()
	id := newID()
	f.exec("INSERT INTO ledger_accounts (id, name, kind, currency, owner_sub, visibility) VALUES ($1, 'secret-name', $2, $3, $4, $5)", id, kind, currency, owner, visibility)
	return id
}

func (f *fixture) category(code string) (id domain.ID) {
	f.Helper()
	f.must(f.conn.QueryRow(f.Context(), "SELECT id FROM ledger_categories WHERE code = $1", code).Scan(&id))
	return id
}

type entry struct {
	kind, on, category string
	minor              int64 // 계정의 통화. 나가면 음수
	base               int64 // 엔. 0이면 minor
	account            domain.ID
	by                 string
	private, oneOff    bool
	trip, recurring    *domain.ID
}

func (f *fixture) add(v entry) {
	f.Helper()
	if v.by == "" {
		v.by = me
	}
	if v.base == 0 {
		v.base = v.minor
	}
	visibility := "shared"
	if v.private {
		visibility = "private"
	}
	id := newID()
	tx, err := f.conn.Begin(f.Context())
	f.must(err)
	_, err = tx.Exec(f.Context(), `INSERT INTO ledger_transactions (id, type, occurred_at, occurred_tz, booked_on, total_minor, currency, base_minor_jpy, scope, visibility, one_off, trip_id, recurring_id, recurring_on, created_by)
		VALUES ($1, $2, $3::text::date, 'Asia/Tokyo', $3::text::date, abs($4::bigint), 'JPY', abs($4::bigint), 'personal', $5, $6, $7, $8::uuid, CASE WHEN $8::uuid IS NOT NULL THEN $3::text::date END, $9)`,
		id, v.kind, v.on, v.base, visibility, v.oneOff, v.trip, v.recurring, v.by)
	f.must(err)
	_, err = tx.Exec(f.Context(), "INSERT INTO ledger_entries (id, transaction_id, account_id, amount_minor, base_minor_jpy) VALUES ($1, $2, $3, $4, $5)", newID(), id, v.account, v.minor, v.base)
	f.must(err)
	if v.category != "" {
		_, err = tx.Exec(f.Context(), "INSERT INTO ledger_splits (id, transaction_id, category_id, amount_minor, currency, base_minor_jpy) SELECT $1, $2, id, $3, 'JPY', $3 FROM ledger_categories WHERE code = $4", newID(), id, -v.base, v.category)
		f.must(err)
	}
	f.must(tx.Commit(f.Context()))
}

func (f *fixture) within(limit int, run func(context.Context) error) {
	f.Helper()
	ctx, count := postgres.WithRoundTripCounter(f.Context())
	f.must(run(ctx))
	if count() > limit {
		f.Errorf("DB 왕복 %d회, 한도 %d회", count(), limit)
	}
}

func (f *fixture) figures(user string, month, today domain.Date) (value app.Figures) {
	f.Helper()
	f.within(1, func(ctx context.Context) (err error) {
		value, err = f.repo.Figures(ctx, user, month, today)
		return err
	})
	return value
}

func (f *fixture) rate(on, currency, perJPY string) {
	f.exec("INSERT INTO fx_rates (rate_date, base, quote, source, rate) VALUES ($1::text::date, 'JPY', $2, 'ecb', $3::text::numeric)", on, currency, perJPY)
}

func balancesOf(figures app.Figures, id domain.ID) map[domain.Date]app.Balance {
	found := make(map[domain.Date]app.Balance)
	for _, balance := range figures.Balances {
		if balance.AccountID == id {
			found[balance.Month] = balance
		}
	}
	return found
}

func some[T any](value T) *T { return &value }

func TestBalances(t *testing.T) {
	f := open(t)
	joint := f.account("bank", "JPY", nil, "shared")
	dollars := f.account("cash", "USD", some(me), "shared")
	secret := f.account("bank", "JPY", some(other), "private")
	shown := f.account("bank", "JPY", some(other), "balance_only")
	fund := f.account("investment", "JPY", some(me), "shared")
	excluded := f.account("bank", "JPY", some(me), "shared")
	f.exec("UPDATE ledger_accounts SET in_net_worth = false WHERE id = $1", excluded)
	for _, v := range []entry{
		{kind: "opening", on: "2027-02-10", minor: 1000, account: joint}, {kind: "opening", on: "2027-03-31", minor: 200, account: joint},
		{kind: "opening", on: "2027-04-20", minor: 30, account: joint}, // 오늘보다 뒤의 거래도 계정 화면의 잔액에 들어간다
		{kind: "expense", on: "2027-04-10", minor: -5, account: joint, by: other, private: true, category: "misc"},
		{kind: "opening", on: "2027-04-01", minor: 100, base: 15000, account: dollars}, {kind: "opening", on: "2027-04-01", minor: 7, account: secret, by: other},
		{kind: "opening", on: "2027-04-01", minor: 9, account: shown, by: other}, {kind: "opening", on: "2027-04-01", minor: 11, account: excluded},
		{kind: "opening", on: "2027-02-01", minor: 50000, account: fund}, {kind: "opening", on: "2027-04-05", minor: 3000, account: fund},
	} {
		f.add(v)
	}
	f.exec("INSERT INTO balance_snapshots (account_id, on_date, balance_minor, market_value_minor, base_minor_jpy) VALUES ($1, '2027-03-31', 50000, 64000, 64000), ($1, '2027-04-10', 53000, NULL, 53000)", fund)
	f.rate("2027-03-30", "USD", "0.0064")
	f.rate("2027-04-14", "USD", "0.0065")
	f.rate("2027-04-16", "USD", "0.9") // 오늘보다 뒤

	got := f.figures(me, "2027-04-01", "2027-04-15")
	balances := balancesOf(got, joint)
	if len(balances) != 13 || balances["2027-04-01"].Amount.Minor != 1225 || balances["2027-03-01"].Amount.Minor != 1200 || balances["2027-02-01"].Amount.Minor != 1000 || balances["2027-01-01"].Known || !balances["2027-02-01"].Known {
		t.Errorf("joint = %+v", balances)
	}
	if values := balancesOf(got, fund); values["2027-04-01"].Amount.Minor != 67000 || values["2027-03-01"].Amount.Minor != 64000 || values["2027-02-01"].Amount.Minor != 50000 {
		t.Errorf("investment = %+v", values)
	}
	if len(balancesOf(got, secret)) != 0 || len(balancesOf(got, excluded)) != 0 || got.HiddenCount != 1 || balancesOf(got, shown)["2027-04-01"].Amount.Minor != 9 {
		t.Errorf("공개 범위 = hidden %d", got.HiddenCount)
	}
	rates := make(map[domain.Date]string)
	for _, rate := range got.Rates {
		rates[rate.Month] = rate.Rate.PerJPY
	}
	if !reflect.DeepEqual(rates, map[domain.Date]string{"2027-03-01": "0.0064", "2027-04-01": "0.0065"}) {
		t.Errorf("rates = %v", rates)
	}
	theirs := f.figures(other, "2027-04-01", "2027-04-15")
	if len(balancesOf(theirs, secret)) != 13 || theirs.HiddenCount != 0 {
		t.Error("주인이 자기 계정을 보지 못함")
	}
	// 지난달은 그 달 말의 잔액이고, 월 시작일이 25일이면 3월은 4월 24일까지이다.
	if values := balancesOf(f.figures(me, "2027-03-01", "2027-04-15"), joint); values["2027-03-01"].Amount.Minor != 1200 {
		t.Errorf("past = %+v", values["2027-03-01"])
	}
	f.exec("UPDATE household_settings SET month_start_day = 25")
	got = f.figures(me, "2027-03-01", "2027-04-25")
	if values := balancesOf(got, joint); got.MonthStartDay != 25 || values["2027-03-01"].Amount.Minor != 1225 || values["2027-02-01"].Amount.Minor != 1000 {
		t.Errorf("start day = %+v", values)
	}
}

// 잔액만 공개한 계정은 주인이 아니면 평가액과 포인트의 가치를 합계로도 알 수 없다.
func TestBalanceOnly(t *testing.T) {
	f := open(t)
	fund, points := f.account("investment", "JPY", some(other), "balance_only"), f.account("points", "JPY", some(other), "balance_only")
	f.add(entry{kind: "opening", on: "2027-04-01", minor: 50000, account: fund, by: other})
	f.add(entry{kind: "opening", on: "2027-04-01", minor: 100, account: points, by: other})
	f.exec("INSERT INTO balance_snapshots (account_id, on_date, balance_minor, market_value_minor, base_minor_jpy) VALUES ($1, '2027-04-02', 50000, 64000, 64000)", fund)
	f.exec("UPDATE ledger_accounts SET point_rate = 0.5 WHERE id = $1", points)
	for user, want := range map[string]int64{me: 50000, other: 64000} {
		got := f.figures(user, "2027-04-01", "2027-04-15")
		if value := balancesOf(got, fund)["2027-04-01"].Amount.Minor; value != want {
			t.Errorf("%s = %d, want %d", user, value, want)
		}
		if rate := balancesOf(got, points)["2027-04-01"].PointRate; (rate != nil) != (user == other) {
			t.Errorf("%s: 포인트의 가치 공개 %v", user, rate != nil)
		}
	}
}

func TestFlows(t *testing.T) {
	f := open(t)
	bank, card := f.account("bank", "JPY", nil, "shared"), f.account("credit_card", "JPY", nil, "shared")
	trip, rule := newID(), newID()
	f.exec("INSERT INTO trips (id, title, countries, start_date, end_date, status, created_by, updated_by) VALUES ($1, 'trip', '{KR}', '2027-04-01', '2027-04-03', 'planning', $2, $2)", trip, me)
	f.exec("INSERT INTO recurring_rules (id, name, rrule, account_id, amount_minor, currency, created_by) VALUES ($1, 'r', 'FREQ=MONTHLY', $2, 1, 'JPY', $3)", rule, bank, me)
	child := newID()
	f.exec("INSERT INTO ledger_categories (id, parent_id, code, name_ko, name_ja, flow, icon, sort_order) VALUES ($1, $2, 'user.lunch', 'a', 'a', 'expense', 'x', 999)", child, f.category("food"))
	for _, v := range []entry{
		{kind: "income", on: "2027-04-02", minor: 300000, account: bank, category: "in.salary"},
		{kind: "expense", on: "2027-04-02", minor: -40000, account: bank, category: "nc.tax"}, {kind: "expense", on: "2027-04-02", minor: -2000, account: bank, category: "nc.loan"},
		{kind: "expense", on: "2027-04-03", minor: -80000, account: bank, category: "home.rent", recurring: &rule},
		{kind: "expense", on: "2027-04-04", minor: -5000, account: bank, category: "food.grocery"}, {kind: "expense", on: "2027-04-04", minor: -3000, account: card, category: "food.eatout"},
		{kind: "expense", on: "2027-04-05", minor: -700, account: bank, category: "user.lunch"}, {kind: "refund", on: "2027-04-06", minor: 1000, account: bank, category: "food.grocery"},
		{kind: "expense", on: "2027-04-02", minor: -9000, account: bank, category: "food.eatout", trip: &trip}, {kind: "expense", on: "2027-04-07", minor: -400, account: bank, category: "transport.daily"},
		{kind: "expense", on: "2027-04-08", minor: -60000, account: bank, category: "living", oneOff: true}, {kind: "expense", on: "2027-04-09", minor: -250, account: bank, category: "living", recurring: &rule},
		{kind: "expense", on: "2027-04-09", minor: -123, account: bank, category: "living", by: other, private: true},
		{kind: "expense", on: "2027-01-01", minor: -11, account: bank, category: "living"}, {kind: "expense", on: "2026-12-31", minor: -12, account: bank, category: "living"},
		{kind: "expense", on: "2026-03-31", minor: -13, account: bank, category: "living"}, {kind: "expense", on: "2027-05-01", minor: -14, account: bank, category: "living"},
	} {
		f.add(v)
	}
	got := f.figures(me, "2027-04-01", "2027-04-15")
	want := household.Flow{Income: 300000, Consumption: 157350, NonConsumption: 42000, Fixed: 122000, Food: 16700, EatOut: 12000, Travel: 9000, Everyday: 8100}
	if got.Flows["2027-04-01"] != want || len(got.Flows) != 3 || got.Flows["2026-12-01"].Consumption != 12 {
		t.Errorf("flows = %+v", got.Flows)
	}
	// 정기 지출, 여행, 일회성 지출, 카드로 낸 지출, 상대의 비공개 지출은 현금의 변동 지출이 아니다.
	sum := make(map[domain.Date]int64)
	for _, row := range got.Paid {
		sum[row.Date] += row.SpentJPY
	}
	if !reflect.DeepEqual(sum, map[domain.Date]int64{"2027-01-01": 11, "2027-04-04": 5000, "2027-04-05": 700, "2027-04-06": -1000, "2027-04-07": 400}) {
		t.Errorf("paid = %v", sum)
	}
	f.exec("UPDATE household_settings SET income_gross = true")
	if flow := f.figures(me, "2027-04-01", "2027-04-15").Flows["2027-04-01"]; flow.Deducted != 40000 || flow.Fixed != 82000 || flow.NonConsumption != 42000 {
		t.Errorf("gross = %+v", flow)
	}
	// 정기 지출은 지출 속도에서 빠지고 지출 합계에는 남는다.
	period, err := ledger.NewMonthRange("2027-04", 1, "2027-04-15")
	f.must(err)
	month, err := pgledger.Repository{Source: f.repo.Source}.MonthFigures(t.Context(), me, period)
	if err != nil || month.PaceVariableJPY != 5000+3000+700-1000+400 || month.VariableJPY != 5000+3000+700-1000+9000+400+60000+250 {
		t.Errorf("month = pace %d, variable %d, %v", month.PaceVariableJPY, month.VariableJPY, err)
	}
}

func TestLeavingRules(t *testing.T) {
	f := open(t)
	bank, saving, card := f.account("bank", "JPY", nil, "shared"), f.account("investment", "JPY", nil, "shared"), f.account("credit_card", "JPY", nil, "shared")
	cash, secret := f.account("cash", "JPY", some(me), "shared"), f.account("bank", "JPY", some(other), "private")
	rule := func(kind string, from domain.ID, to *domain.ID) domain.ID {
		id := newID()
		f.exec("INSERT INTO recurring_rules (id, name, type, rrule, account_id, to_account_id, amount_minor, currency, created_by) VALUES ($1, 'r', $2, 'FREQ=MONTHLY', $3, $4, 1, 'JPY', $5)", id, kind, from, to, me)
		return id
	}
	invest, hidden := rule("transfer", bank, &saving), rule("transfer", bank, &secret)
	rule("transfer", bank, &card)
	rule("transfer", bank, &cash)
	rule("expense", bank, nil)
	rule("transfer", secret, &saving)
	if got := f.figures(me, "2027-04-01", "2027-04-15").LeavingRules; !reflect.DeepEqual(got, map[domain.ID]bool{invest: true, hidden: true}) {
		t.Errorf("rules = %v", got)
	}
}

func TestWeekAndReport(t *testing.T) {
	f := open(t)
	bank := f.account("bank", "JPY", nil, "shared")
	food, eatout := f.category("food"), f.category("food.eatout")
	f.exec("INSERT INTO budgets (id, kind, month, category_id, owner_sub, amount_minor, currency) VALUES ($1, 'monthly', '2027-04-01', $3, NULL, 100, 'JPY'), ($2, 'monthly', '2027-04-01', $3, $4, 5, 'JPY')", newID(), newID(), food, me)
	for _, v := range []entry{
		{kind: "expense", on: "2027-04-12", minor: -10, account: bank, category: "food.eatout"}, {kind: "expense", on: "2027-04-18", minor: -20, account: bank, category: "food.eatout"},
		{kind: "expense", on: "2027-04-11", minor: -3, account: bank, category: "food.eatout"}, {kind: "expense", on: "2027-04-05", minor: -4, account: bank, category: "living"},
		{kind: "expense", on: "2027-04-04", minor: -99, account: bank, category: "living"}, {kind: "expense", on: "2027-04-19", minor: -98, account: bank, category: "living"},
		{kind: "expense", on: "2027-04-13", minor: -7, account: bank, category: "health", by: other, private: true},
	} {
		f.add(v)
	}
	f.within(1, func(ctx context.Context) error {
		week, err := f.repo.WeekFigures(ctx, me, "2027-04-12", "2027-04-18", "2027-04-05")
		if err != nil || len(week.Categories) != 2 || week.HiddenCount != 1 || len(week.Days) != 2 {
			t.Errorf("week = %+v, %v", week, err)
		}
		for _, row := range week.Categories {
			if row.CategoryID == eatout && (row.SpentJPY != 30 || row.PreviousJPY != 3 || row.Count != 2) || row.CategoryID == food {
				t.Errorf("category = %+v", row)
			}
		}
		return err
	})
	report := func() (value app.ReportFigures) {
		f.within(1, func(ctx context.Context) (err error) {
			value, err = f.repo.ReportFigures(ctx, me, "2027-04-01")
			return err
		})
		return value
	}
	got := report()
	if len(got.Categories) != 2 || !reflect.DeepEqual(got.Budgets, map[domain.ID]int64{food: 100}) {
		t.Errorf("report = %+v", got)
	}
	for _, row := range got.Categories {
		if row.CategoryID == eatout && (row.Month != "2027-04-01" || *row.ParentID != food || row.SpentJPY != 33) {
			t.Errorf("row = %+v", row)
		}
	}
	f.exec("INSERT INTO budgets (id, kind, month, category_id, amount_minor, currency) VALUES ($1, 'monthly', '2027-05-01', $2, 200, 'JPY')", newID(), food)
	if got = report(); got.Budgets[food] != 200 {
		t.Errorf("다음 달 예산 = %v", got.Budgets)
	}
}

func TestBenchmarkValues(t *testing.T) {
	f := open(t)
	average := func(source app.Source, table, period, kind, code string, amount int64) app.Average {
		return app.Average{Source: source, TableID: table, Period: period, Household: kind, Code: code, AverageMinor: amount, Currency: "JPY"}
	}
	size, age := average("estat", "a", "2026-10", "two_person", "060", 1), average("estat", "b", "2026-09", "two_or_more_30", "060", 2)
	f.must(f.repo.SaveAverages(t.Context(), []app.Average{size, age, average("estat", "a", "2026-11", "two_person", "060", 3), average("kosis", "c", "2026-Q3", "two_person", "교육", 4)}))
	size.AverageMinor = 9 // 나중에 고친 값
	f.must(f.repo.SaveAverages(t.Context(), []app.Average{size}))
	if got, err := f.repo.LatestAverages(t.Context(), app.SourceEStat, "2026-10"); err != nil || !reflect.DeepEqual(got, []app.Average{size, age}) {
		t.Errorf("latest = %+v, %v", got, err)
	}
	if got, err := f.repo.LatestAverages(t.Context(), app.SourceKosis, "2026-Q4"); err != nil || len(got) != 1 {
		t.Errorf("quarter = %+v, %v", got, err)
	}
	if got, err := f.repo.LatestAverages(t.Context(), app.SourceKosis, "2026-Q2"); err != nil || len(got) != 0 {
		t.Errorf("before = %+v, %v", got, err)
	}

	bank := f.account("bank", "JPY", nil, "shared")
	f.exec("INSERT INTO ledger_categories (id, parent_id, code, name_ko, name_ja, flow, icon, sort_order) VALUES ($1, $2, 'user.cafe', 'a', 'a', 'expense', 'x', 999)", newID(), f.category("leisure"))
	for _, v := range []entry{
		{kind: "expense", on: "2026-10-01", minor: -10, account: bank, category: "food.eatout"}, {kind: "expense", on: "2026-10-31", minor: -20, account: bank, category: "user.cafe"},
		{kind: "expense", on: "2026-10-31", minor: -5, account: bank, category: "insurance"}, {kind: "expense", on: "2026-10-31", minor: -6, account: bank, category: "nc.tax"},
		{kind: "expense", on: "2026-11-01", minor: -40, account: bank, category: "food.eatout"}, {kind: "expense", on: "2026-10-02", minor: -80, account: bank, category: "food", by: other, private: true},
	} {
		f.add(v)
	}
	f.rate("2026-10-30", "KRW", "8.25")
	got, err := f.repo.Comparable(t.Context(), me, app.SourceEStat, "2026-10-01", "2026-10-31")
	if err != nil || got.Rate != nil || !reflect.DeepEqual(got.SpentJPY, map[string]int64{"098": 10, "156": 20}) {
		t.Errorf("estat = %+v, %v", got, err)
	}
	got, err = f.repo.Comparable(t.Context(), me, app.SourceKosis, "2026-10-01", "2026-10-31")
	if err != nil || got.Rate == nil || got.Rate.PerJPY != "8.25" || got.Rate.Date != "2026-10-30" || !reflect.DeepEqual(got.SpentJPY, map[string]int64{"음식·숙박": 10, "오락·문화": 20}) {
		t.Errorf("kosis = %+v, %v", got, err)
	}
}

type noPlans struct{}

func (noPlans) Upcoming(context.Context, string, domain.Date, domain.Date) ([]ledger.UpcomingItem, error) {
	return nil, nil
}

func (noPlans) ListGoals(context.Context, string, ledger.GoalQuery) (ports.Page[ledger.SavingsGoal], error) {
	return ports.Page[ledger.SavingsGoal]{}, nil
}

// 가계 현황의 잔액은 계정 화면의 잔액을 더한 것과 같다.
func TestOverviewMatchesAccounts(t *testing.T) {
	f := open(t)
	for i, kind := range []string{"bank", "credit_card", "cash"} {
		f.add(entry{kind: "opening", on: "2027-04-01", minor: int64(1000*(i+1)) * map[bool]int64{true: -1, false: 1}[kind == "credit_card"], account: f.account(kind, "JPY", nil, "shared")})
	}
	f.add(entry{kind: "opening", on: "2027-04-01", minor: 77, account: f.account("bank", "JPY", some(other), "private"), by: other})
	plans := noPlans{}
	service := app.Service{Repo: f.repo, Upcoming: plans, Goals: plans, Now: func() time.Time { return time.Date(2027, 4, 15, 3, 0, 0, 0, time.UTC) }}
	got, err := service.GetOverview(t.Context(), me, "2027-04")
	f.must(err)
	accounts, err := pgledger.Repository{Source: f.repo.Source}.Accounts(t.Context(), me, ledger.AccountQuery{})
	f.must(err)
	var total int64
	for _, account := range accounts.Items {
		total += account.BalanceMinor
	}
	if total != 2000 || got.NetWorthJPY != total || got.MonthEnd.CashJPY != 4000 || got.HiddenAccountCount != 1 {
		t.Errorf("net worth = %d, accounts = %d, %+v", got.NetWorthJPY, total, got.MonthEnd)
	}
}
