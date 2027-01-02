package household

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	household "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/household"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

func newID() domain.ID { return domain.ID(uuid.Must(uuid.NewV7())) }

type fakeRepo struct {
	Repo
	figures    Figures
	week       ledger.MonthFigures
	report     ReportFigures
	averages   []Average
	comparable Comparable
	saved      []Average
	failSave   error
	calls      []string
}

func (f *fakeRepo) call(name string, args ...any) {
	f.calls = append(f.calls, fmt.Sprint(append([]any{name}, args...)...))
}

func (f *fakeRepo) Figures(_ context.Context, user string, month, today domain.Date) (Figures, error) {
	f.call("figures ", user, " ", month, " ", today)
	return f.figures, nil
}

func (f *fakeRepo) WeekFigures(_ context.Context, _ string, from, to, previous domain.Date) (ledger.MonthFigures, error) {
	f.call("week ", from, " ", to, " ", previous)
	return f.week, nil
}

func (f *fakeRepo) ReportFigures(context.Context, string, domain.Date) (ReportFigures, error) {
	return f.report, nil
}

func (f *fakeRepo) LatestAverages(_ context.Context, source Source, period string) ([]Average, error) {
	f.call("latest ", source, " ", period)
	return f.averages, nil
}

func (f *fakeRepo) SaveAverages(_ context.Context, averages []Average) error {
	f.saved = append(f.saved, averages...)
	return f.failSave
}

func (f *fakeRepo) Comparable(_ context.Context, user string, source Source, from, to domain.Date) (Comparable, error) {
	f.call("ours ", user, " ", source, " ", from, " ", to)
	return f.comparable, nil
}

type fakePlans struct {
	items []ledger.UpcomingItem
	asked []string
	goals []ledger.SavingsGoal
}

func (f *fakePlans) Upcoming(_ context.Context, _ string, from, to domain.Date) ([]ledger.UpcomingItem, error) {
	f.asked = append(f.asked, string(from)+" "+string(to))
	return f.items, nil
}

func (f *fakePlans) ListGoals(context.Context, string, ledger.GoalQuery) (ports.Page[ledger.SavingsGoal], error) {
	return ports.Page[ledger.SavingsGoal]{Items: f.goals}, nil
}

func item(kind string, kindOf ledger.TransactionType, account domain.ID, due domain.Date, amount int64) ledger.UpcomingItem {
	return ledger.UpcomingItem{UpcomingPayment: ledger.UpcomingPayment{Kind: kind, RefID: newID(), DueOn: due, BaseJPY: amount}, AccountID: account, Type: kindOf}
}

func fixture(now string) (*Service, *fakeRepo, *fakePlans) {
	at, err := time.Parse(time.RFC3339, now)
	if err != nil {
		panic(err)
	}
	repo, plans := &fakeRepo{figures: Figures{MonthStartDay: 1}}, &fakePlans{}
	return &Service{Repo: repo, Upcoming: plans, Goals: plans, Now: func() time.Time { return at }}, repo, plans
}

func TestOverview(t *testing.T) {
	s, repo, plans := fixture("2027-04-15T03:00:00Z")
	bank, card, fund, dollars, points := newID(), newID(), newID(), newID(), newID()
	balance := func(id domain.ID, month domain.Date, kind ledger.AccountKind, minor int64, currency string) Balance {
		return Balance{AccountID: id, Month: month, Kind: kind, Amount: money.Money{Minor: minor, Currency: currency}, Known: true}
	}
	rate := "0.5"
	pointsNow := balance(points, "2027-04-01", ledger.AccountPoints, 300, "JPY")
	pointsNow.PointRate = &rate
	unknown := balance(points, "2027-03-01", ledger.AccountPoints, 0, "JPY")
	unknown.Known = false
	repo.figures.Balances = []Balance{
		balance(bank, "2027-03-01", ledger.AccountBank, 500000, "JPY"), balance(bank, "2027-04-01", ledger.AccountBank, 600000, "JPY"),
		balance(card, "2027-03-01", ledger.AccountCreditCard, -40000, "JPY"), balance(card, "2027-04-01", ledger.AccountCreditCard, -90000, "JPY"),
		balance(fund, "2027-04-01", ledger.AccountInvestment, 1000000, "JPY"),
		balance(dollars, "2027-03-01", ledger.AccountCash, 10000, "USD"), balance(dollars, "2027-04-01", ledger.AccountCash, 10000, "USD"),
		balance(newID(), "2027-04-01", ledger.AccountCash, 999, "TWD"), // 고시하지 않는 통화
		unknown, pointsNow,
	}
	// 1엔의 달러 가격이 0.008이면 1달러는 125엔, 0.00625이면 160엔이다.
	repo.figures.Rates = []MonthRate{{"2027-03-01", ledger.DatedRate{Currency: "USD", PerJPY: "0.008"}}, {"2027-04-01", ledger.DatedRate{Currency: "USD", PerJPY: "0.00625"}}}
	repo.figures.Flows = map[domain.Date]household.Flow{
		"2027-02-01": {Consumption: 1, Everyday: 20000},
		"2027-03-01": {Income: 100, Consumption: 50, Everyday: 40000},
		"2027-04-01": {Income: 400000, Consumption: 200000, Food: 60000, EatOut: 20000, Fixed: 100000, Travel: 80000, Everyday: 10000, NonConsumption: 7},
	}
	repo.figures.HiddenCount = 2
	// 하루 중앙값 1,000엔, 이번 달은 15일에 30,000엔이다. 300,000엔은 일회성 지출로 본다.
	for day := domain.Date("2027-02-01"); day < "2027-04-01"; day = addDays(day, 1) {
		repo.figures.Paid = append(repo.figures.Paid, ledger.DayAmount{Date: day, SpentJPY: 1000})
	}
	for range 3 {
		repo.figures.Paid = append(repo.figures.Paid, ledger.DayAmount{Date: "2027-04-10", SpentJPY: 10000})
	}
	repo.figures.Paid = append(repo.figures.Paid, ledger.DayAmount{Date: "2027-04-11", SpentJPY: 300000})

	posted := item(kindRecurring, ledger.TypeExpense, bank, "2027-04-28", 70000)
	posted.TransactionID = ptr(newID())
	saving, moving := item(kindRecurring, ledger.TypeTransfer, bank, "2027-04-20", 33000), item(kindRecurring, ledger.TypeTransfer, bank, "2027-04-20", 44000)
	repo.figures.LeavingRules = map[domain.ID]bool{saving.RefID: true}
	plans.items = []ledger.UpcomingItem{
		item(kindRecurring, ledger.TypeExpense, bank, "2027-04-20", 12000), item(kindRecurring, ledger.TypeExpense, card, "2027-04-21", 500),
		item(kindRecurring, ledger.TypeIncome, bank, "2027-04-25", 250000), posted, saving, moving,
		item(kindCard, ledger.TypeTransfer, bank, "2027-04-27", 90000), item(kindInstallment, ledger.TypeTransfer, bank, "2027-04-27", 5000),
		item(kindCard, ledger.TypeTransfer, bank, "2027-05-27", 11111), item(kindRecurring, ledger.TypeExpense, bank, "2027-05-20", 12000),
	}
	plans.goals = []ledger.SavingsGoal{{Name: "여행"}}

	got, err := s.GetOverview(t.Context(), "me", "2027-04")
	if err != nil {
		t.Fatal(err)
	}
	// 600,000 - 90,000 + 1,000,000 + 100달러 16,000 + 포인트 150
	if got.NetWorthJPY != 1526150 || got.NetWorthChangeJPY != 1526150-472500 || got.FXEffectJPY != 3500 {
		t.Errorf("net worth = %d, %d, fx %d", got.NetWorthJPY, got.NetWorthChangeJPY, got.FXEffectJPY)
	}
	if got.SavingsRate.RatString() != "1/2" || got.FixedRatio.RatString() != "1/4" || got.EngelRatio.RatString() != "3/10" || got.EngelHomeRatio.RatString() != "1/5" {
		t.Errorf("ratios = %v %v %v %v", got.SavingsRate, got.FixedRatio, got.EngelRatio, got.EngelHomeRatio)
	}
	// 평소 30,000엔의 15일분 15,000엔에서 10,000엔을 써서 5,000엔이 줄었다.
	if got.TravelEffectJPY == nil || *got.TravelEffectJPY != 75000 {
		t.Errorf("travel = %v", got.TravelEffectJPY)
	}
	// 하루 속도는 15÷30 × 2,000 + 15÷30 × 1,000 = 1,500엔이고 15일 남았다.
	want := MonthEnd{CashJPY: 616000, IncomeJPY: 250000, RecurringJPY: 45000, CardJPY: 95000, VariableJPY: 22500}
	if got.MonthEnd != want || got.MonthEnd.Total() != 703500 {
		t.Errorf("month end = %+v", got.MonthEnd)
	}
	if len(got.Assets) != 4 || got.Assets[0].Kind != ledger.AccountInvestment || !reflect.DeepEqual(got.Debts, []AccountGroup{{ledger.AccountCreditCard, 90000, 40000}}) {
		t.Errorf("groups = %+v, %+v", got.Assets, got.Debts)
	}
	if len(got.CardDue) != 3 || len(got.Goals) != 1 || got.HiddenAccountCount != 2 {
		t.Errorf("due = %+v, goals %d, hidden %d", got.CardDue, len(got.Goals), got.HiddenAccountCount)
	}
	if len(got.Trend) != TrendMonths || got.Trend[0].Month != "2026-05" || got.Trend[0].NetWorthJPY != nil || *got.Trend[10].NetWorthJPY != 472500 || got.Trend[11].TravelJPY != 80000 || got.Trend[11].NonConsumptionJPY != 7 {
		t.Errorf("trend = %+v", got.Trend)
	}
	if !slices.Equal(repo.calls, []string{"figures me 2027-04-01 2027-04-15"}) || !slices.Equal(plans.asked, []string{"2027-04-15 2027-05-31"}) {
		t.Errorf("calls = %v, %v", repo.calls, plans.asked)
	}
}

func TestOverviewPeriods(t *testing.T) {
	s, repo, plans := fixture("2027-04-15T03:00:00Z")
	account := newID()
	repo.figures.Balances = []Balance{{AccountID: account, Month: "2027-03-01", Kind: ledger.AccountBank, Amount: money.Money{Minor: 700, Currency: "JPY"}, Known: true}}
	repo.figures.Paid = []ledger.DayAmount{{Date: "2027-03-02", SpentJPY: 10}}
	got, err := s.GetOverview(t.Context(), "me", "2027-03")
	if err != nil || got.MonthEnd != (MonthEnd{CashJPY: 700}) || len(plans.asked) != 0 || len(got.CardDue) != 0 {
		t.Errorf("지난달 = %+v, %v, %v", got.MonthEnd, plans.asked, err)
	}
	if got.SavingsRate != nil || got.FixedRatio != nil || got.EngelRatio != nil || got.EngelHomeRatio != nil || got.TravelEffectJPY != nil {
		t.Errorf("기록 없는 달 = %+v", got)
	}
	// 월 시작일이 25일이면 4월 15일은 3월이고, 4월은 아직 시작하지 않았다.
	repo.figures.MonthStartDay = 25
	if _, err = s.GetOverview(t.Context(), "me", "2027-03"); err != nil || !slices.Equal(plans.asked, []string{"2027-04-15 2027-05-24"}) {
		t.Errorf("시작일 = %v, %v", plans.asked, err)
	}
	for _, month := range []string{"2027-04", "2027-4", "", "2027-13"} {
		if _, err := s.GetOverview(t.Context(), "me", month); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%q = %v", month, err)
		}
	}
}

type fakeLedger struct{ ledger.ReportUseCases }

func (fakeLedger) GetSummary(_ context.Context, _, month string) (ledger.LedgerSummary, error) {
	return ledger.LedgerSummary{Month: month, ExpenseJPY: 5}, nil
}

func TestReport(t *testing.T) {
	s, repo, _ := fixture("2027-05-01T00:00:00Z")
	s.Ledger = fakeLedger{}
	food, eatout, home, misc := newID(), newID(), newID(), newID()
	repo.figures.Flows = map[domain.Date]household.Flow{"2027-03-01": {Income: 300, Consumption: 200}, "2027-04-01": {Income: 300, Consumption: 150}}
	row := func(month domain.Date, id domain.ID, parent *domain.ID, spent int64) CategoryMonth {
		return CategoryMonth{Month: month, CategoryID: id, ParentID: parent, SpentJPY: spent}
	}
	repo.report = ReportFigures{
		Categories: []CategoryMonth{
			row("2026-04-01", eatout, &food, 9000),
			row("2027-02-01", eatout, &food, 10000), row("2027-02-01", food, nil, 20000), row("2027-02-01", home, nil, 80000),
			row("2027-03-01", eatout, &food, 12000), row("2027-03-01", food, nil, 30000), row("2027-03-01", home, nil, 80000),
			row("2027-04-01", eatout, &food, 30000), row("2027-04-01", food, nil, 25000), row("2027-04-01", home, nil, 80000), row("2027-04-01", misc, nil, 100),
		},
		Budgets: map[domain.ID]int64{food: 30000, eatout: 20000, home: 82000, misc: 5000},
	}
	got, err := s.GetReport(t.Context(), "me", "2027-04")
	if err != nil {
		t.Fatal(err)
	}
	want := []Highlight{
		{"savings_rate", map[string]string{"current": "0.5000", "previous": "0.3333"}},
		{"net_worth", map[string]string{"current": "0", "change": "0"}},
		{"category_up", map[string]string{"category_id": home.String(), "current": "80000", "previous": "80000", "last_year": "0"}},
		{"category_up", map[string]string{"category_id": food.String(), "current": "25000", "previous": "30000", "last_year": "0"}},
		{"category_up", map[string]string{"category_id": eatout.String(), "current": "30000", "previous": "12000", "last_year": "9000"}},
	}
	if !reflect.DeepEqual(got.Highlights, want) {
		t.Errorf("highlights = %+v", got.Highlights)
	}
	// 식비는 외식을 포함해 30,000, 42,000, 55,000엔이고 중앙값은 42,000엔이다. 집은 예산과 15% 이상 다르지 않다.
	if !reflect.DeepEqual(got.Proposals, []Proposal{{food, 30000, 42000, "median_above"}, {eatout, 20000, 12000, "median_below"}, {misc, 5000, 0, "median_below"}}) {
		t.Errorf("proposals = %+v", got.Proposals)
	}
	if got.Summary.ExpenseJPY != 5 || got.Month != "2027-04" {
		t.Errorf("report = %+v", got)
	}
	repo.report.Categories = repo.report.Categories[4:] // 두 달의 자료만 있다
	if got, err = s.GetReport(t.Context(), "me", "2027-04"); err != nil || got.Proposals != nil || got.Highlights[2].Params["last_year"] != "" {
		t.Errorf("짧은 기록 = %+v, %v", got.Proposals, err)
	}
}

func TestWeek(t *testing.T) {
	s, repo, plans := fixture("2027-01-02T03:00:00Z") // 토요일
	a, b := newID(), newID()
	repo.week = ledger.MonthFigures{Categories: []ledger.CategoryAmount{{CategoryID: a, SpentJPY: 10, PreviousJPY: 7}, {CategoryID: b, SpentJPY: 30}}, HiddenCount: 1, ReviewCount: 3}
	plans.items = []ledger.UpcomingItem{item(kindRecurring, ledger.TypeIncome, a, "2027-01-05", 1), item(kindCard, ledger.TypeTransfer, a, "2027-01-05", 2)}
	for _, day := range []domain.Date{"2026-12-28", "2027-01-02", "2027-01-03"} {
		got, err := s.GetWeek(t.Context(), "me", day)
		if err != nil || got.From != "2026-12-28" || got.To != "2027-01-03" || got.ExpenseJPY != 40 || got.PreviousJPY != 7 || got.Categories[0].CategoryID != b ||
			len(got.Upcoming) != 1 || got.Upcoming[0].Kind != kindCard || got.HiddenCount != 1 || got.ReviewCount != 3 {
			t.Errorf("%s = %+v, %v", day, got, err)
		}
	}
	if repo.calls[0] != "week 2026-12-28 2027-01-03 2026-12-21" || plans.asked[0] != "2027-01-04 2027-01-10" {
		t.Errorf("calls = %v, %v", repo.calls, plans.asked)
	}
	plans.asked = nil
	if got, err := s.GetWeek(t.Context(), "me", "2026-12-10"); err != nil || len(plans.asked) != 0 || len(got.Upcoming) != 0 {
		t.Errorf("지난주 = %v, %v", plans.asked, err)
	}
	// 지난주에서 본 다음 주는 오늘부터만 조회한다.
	if _, err := s.GetWeek(t.Context(), "me", "2026-12-21"); err != nil || plans.asked[0] != "2027-01-02 2027-01-03" {
		t.Errorf("이번 주 = %v, %v", plans.asked, err)
	}
	if _, err := s.GetWeek(t.Context(), "me", "2026-02-30"); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("날짜 = %v", err)
	}
}

type fakeProvider struct {
	values []Average
	err    error
	asked  string
}

func (f *fakeProvider) Averages(_ context.Context, from, to string) ([]Average, error) {
	f.asked = from + " " + to
	return f.values, f.err
}

func TestFetchBenchmarks(t *testing.T) {
	s, repo, _ := fixture("2027-01-09T19:00:00Z")
	job := s.JobHandlers()[BenchmarkJob]
	if err := job(t.Context(), domain.OutboxJob{}); err != nil || len(repo.saved) != 0 {
		t.Fatalf("키 없음 = %v", err)
	}
	failed := errors.New("실패")
	japan, korea := &fakeProvider{err: failed}, &fakeProvider{values: []Average{{Source: SourceKosis}}}
	s.Providers = map[Source]Provider{SourceEStat: japan, SourceKosis: korea}
	if err := job(t.Context(), domain.OutboxJob{}); !errors.Is(err, failed) || len(repo.saved) != 1 || japan.asked != "2026-01 2027-01" {
		t.Errorf("한쪽 실패 = %v, 저장 %d, %s", err, len(repo.saved), japan.asked)
	}
	japan.err, japan.values, korea.err, repo.saved = nil, []Average{{Source: SourceEStat}}, failed, nil
	if err := job(t.Context(), domain.OutboxJob{}); !errors.Is(err, failed) || len(repo.saved) != 1 || repo.saved[0].Source != SourceEStat {
		t.Errorf("다른 쪽 실패 = %v, %v", err, repo.saved)
	}
	korea.err, korea.values, repo.saved = nil, nil, nil
	if err := job(t.Context(), domain.OutboxJob{}); err != nil || len(repo.saved) != 1 {
		t.Errorf("발표 없음 = %v", err)
	}
	repo.failSave = failed
	if err := job(t.Context(), domain.OutboxJob{}); !errors.Is(err, failed) {
		t.Errorf("저장 실패 = %v", err)
	}
}

func TestGetBenchmarks(t *testing.T) {
	s, repo, _ := fixture("2027-01-10T00:00:00Z")
	if _, err := s.GetBenchmarks(t.Context(), "me", SourceEStat, "2026-12"); !errors.Is(err, domain.ErrProviderUnavailable) || len(repo.calls) != 0 {
		t.Fatalf("키 없음 = %v", err)
	}
	japan, korea := &fakeProvider{}, &fakeProvider{}
	s.Providers = map[Source]Provider{SourceEStat: japan, SourceKosis: korea}
	if _, err := s.GetBenchmarks(t.Context(), "me", SourceEStat, "2026-12"); !errors.Is(err, domain.ErrProviderUnavailable) {
		t.Fatalf("아직 받지 못함 = %v", err)
	}
	average := func(period, kind, code string, amount int64) Average {
		return Average{Period: period, Household: kind, Code: code, AverageMinor: amount}
	}
	repo.calls = nil
	repo.averages = []Average{average("2026-11", "two_person", "060", 80000), average("2026-11", "two_person", "145", 40000), average("2026-11", "two_or_more_30", "060", 75000)}
	repo.comparable = Comparable{SpentJPY: map[string]int64{"060": 30000, "098": 12000, "097": 1000, "146": 5000, "151": 6000, "194": 99999}}
	got, err := s.GetBenchmarks(t.Context(), "me", SourceEStat, "2026-12")
	if err != nil || len(got) != 2 || got[0].Household != "two_person" || got[0].Period != "2026-11" || got[1].Household != "two_or_more_30" {
		t.Fatalf("estat = %+v, %v", got, err)
	}
	if items := got[0].Items; len(items) != 2 || items[0] != (BenchmarkItem{"060", "식비(외식 포함)", "食料", 80000, 43000, "JPY"}) || items[1].OursMinor != 11000 {
		t.Errorf("items = %+v", items)
	}
	if got[0].Credit != "このサービスは、政府統計総合窓口(e-Stat)のAPI機能を使用していますが、サービスの内容は国によって保証されたものではありません。" {
		t.Error("출처 문구가 원문과 다름")
	}
	if !slices.Equal(repo.calls, []string{"latest estat 2026-12", "ours me estat 2026-11-01 2026-11-30"}) {
		t.Errorf("calls = %v", repo.calls)
	}

	repo.calls = nil
	repo.averages = []Average{average("2026-Q3", "two_person", "음식·숙박", 400000)}
	repo.comparable = Comparable{SpentJPY: map[string]int64{"음식·숙박": 90000}, Rate: &ledger.DatedRate{Currency: "KRW", PerJPY: "8.5"}}
	if got, err = s.GetBenchmarks(t.Context(), "me", SourceKosis, "2026-11"); err != nil || got[0].Items[0] != (BenchmarkItem{"음식·숙박", "음식·숙박", "飲食・宿泊", 400000, 255000, "KRW"}) {
		t.Errorf("kosis = %+v, %v", got, err)
	}
	if !slices.Equal(repo.calls, []string{"latest kosis 2026-Q4", "ours me kosis 2026-07-01 2026-09-30"}) {
		t.Errorf("calls = %v", repo.calls)
	}
	repo.comparable.Rate = nil
	if _, err = s.GetBenchmarks(t.Context(), "me", SourceKosis, "2026-11"); !errors.Is(err, domain.ErrProviderUnavailable) {
		t.Errorf("환율 없음 = %v", err)
	}
	// 조회하는 동안 외부를 부르지 않는다.
	if japan.asked != "" || korea.asked != "" {
		t.Error("조회 중에 통계를 받음")
	}
}

func TestJapaneseItem(t *testing.T) {
	want := map[string]string{"001": "", "059": "", "060": "060", "098": "060", "102": "102", "103": "102", "107": "107", "146": "145", "151": "145", "161": "156", "173": "165", "194": ""}
	got := make(map[string]string, len(want))
	for code := range want {
		got[code] = japaneseItem(code)
	}
	if !maps.Equal(got, want) {
		t.Errorf("items = %v", got)
	}
}

func TestVariableLeft(t *testing.T) {
	// docs/04.md 「예산」의 예시와 같은 속도 7,500엔이 15일 남는다.
	if got, err := variableLeft(120000, []int64{7000}, 15, 30, 3); err != nil || got != 112500 {
		t.Errorf("left = %d, %v", got, err)
	}
	if got, err := variableLeft(-500, nil, 10, 30, 0); err != nil || got != 0 {
		t.Errorf("환불 = %d, %v", got, err)
	}
	if got, err := variableLeft(3000, nil, 30, 30, 0); err != nil || got != 0 {
		t.Errorf("마지막 날 = %d, %v", got, err)
	}
}

func ptr[T any](value T) *T { return &value }
