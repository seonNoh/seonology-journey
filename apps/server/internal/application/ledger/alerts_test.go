package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/notices"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// alertWorld는 사람마다 다른 자료를 주는 저장소이다. 알림은 실제 notices.Service로 저장하고 보낸다.
type alertWorld struct {
	SettingsRepo
	AccountRepo
	TransactionRepo
	BudgetRepo
	SummaryRepo

	now       time.Time
	startDay  int
	summaries map[string]LedgerSummary
	months    []string
	failFor   string
	upcoming  map[string][]UpcomingItem
	accounts  map[domain.ID]Account
	hidden    map[domain.ID]string // 계정을 볼 수 있는 사람
	totals    map[string]TransactionTotals
	queries   []TransactionQuery
	forecasts map[string]map[domain.Date]Forecast
	warranty  map[string][]Warranty
	warranted [2]domain.Date
	trips     []AlertTrip
	figures   map[string]TripFigures
	budget    []Budget
	todays    []domain.Date

	saved  []notices.Saved
	jobs   []kit.Job
	pushed []ports.PushMessage
}

func (w *alertWorld) Settings(context.Context, string) (HouseholdSettings, error) {
	return HouseholdSettings{MonthStartDay: w.startDay}, nil
}
func (w *alertWorld) Members(context.Context, string) ([]string, error) {
	return []string{"A", "B"}, nil
}
func (w *alertWorld) GetSummary(_ context.Context, sub, month string) (LedgerSummary, error) {
	w.months = append(w.months, month)
	if sub == w.failFor {
		return LedgerSummary{}, domain.ErrProviderUnavailable
	}
	return w.summaries[sub], nil
}
func (w *alertWorld) Upcoming(_ context.Context, sub string, from, to domain.Date) ([]UpcomingItem, error) {
	var items []UpcomingItem
	for _, item := range w.upcoming[sub] {
		if from <= item.DueOn && item.DueOn <= to {
			items = append(items, item)
		}
	}
	return items, nil
}
func (w *alertWorld) AccountsByID(_ context.Context, sub string, ids []domain.ID) (map[domain.ID]Account, error) {
	found := map[domain.ID]Account{}
	for _, id := range ids {
		if account, ok := w.accounts[id]; ok && (w.hidden[id] == "" || w.hidden[id] == sub) {
			found[id] = account
		}
	}
	return found, nil
}
func (w *alertWorld) Transactions(_ context.Context, sub string, query TransactionQuery) (TransactionPage, error) {
	w.queries = append(w.queries, query)
	return TransactionPage{Totals: w.totals[sub]}, nil
}
func (w *alertWorld) RecordForecast(_ context.Context, sub string, forecast Forecast) (*Forecast, error) {
	if w.forecasts[sub] == nil {
		w.forecasts[sub] = map[domain.Date]Forecast{}
	}
	w.forecasts[sub][forecast.On] = forecast
	if past, ok := w.forecasts[sub][addDays(forecast.On, -1)]; ok && past.Month == forecast.Month {
		return &past, nil
	}
	return nil, nil
}
func (w *alertWorld) Warranties(_ context.Context, sub string, from, to domain.Date) ([]Warranty, error) {
	w.warranted = [2]domain.Date{from, to}
	return slices.DeleteFunc(slices.Clone(w.warranty[sub]), func(v Warranty) bool { return v.Until < from || v.Until > to }), nil
}
func (w *alertWorld) TripsAround(context.Context, domain.Date) ([]AlertTrip, error) {
	return w.trips, nil
}
func (w *alertWorld) TripFigures(_ context.Context, sub string, _ domain.ID, today domain.Date) (TripFigures, error) {
	w.todays = append(w.todays, today)
	return w.figures[sub], nil
}
func (w *alertWorld) Budgets(context.Context, string, BudgetQuery) (ports.Page[Budget], error) {
	return ports.Page[Budget]{Items: w.budget}, nil
}

// 아래는 notices.Service의 저장소이다.
type alertNotices struct{ *alertWorld }

func (w alertNotices) Insert(_ context.Context, notice notices.Saved) (bool, error) {
	if slices.ContainsFunc(w.saved, func(old notices.Saved) bool { return old.UserSub == notice.UserSub && old.DedupKey == notice.DedupKey }) {
		return false, nil
	}
	w.saved = append(w.saved, notice)
	return true, nil
}
func (w alertNotices) Claim(_ context.Context, sub string, selection notices.Selection, _ time.Time) ([]notices.Saved, error) {
	var claimed []notices.Saved
	for _, notice := range w.saved {
		if notice.UserSub == sub && (selection.ID != nil && *selection.ID == notice.ID ||
			selection.ID == nil && !notice.CreatedAt.Before(selection.From) && notice.CreatedAt.Before(selection.Until)) {
			claimed = append(claimed, notice)
		}
	}
	return claimed, nil
}
func (alertNotices) Release(context.Context, string, []domain.ID) error { return nil }
func (alertNotices) Get(context.Context, string) (ports.UserSettings, error) {
	return ports.UserSettings{}, nil
}
func (w alertNotices) EnqueueJob(_ context.Context, job kit.Job) (bool, error) {
	w.jobs = append(w.jobs, job)
	return true, nil
}
func (alertNotices) ListDevices(context.Context, string) ([]domain.ID, error) {
	return []domain.ID{{15: 1}}, nil
}
func (alertNotices) GetDevice(context.Context, string, domain.ID) (ports.PushDevice, error) {
	return ports.PushDevice{}, nil
}
func (alertNotices) DeleteDevice(context.Context, string, domain.ID) error { return nil }
func (w alertNotices) PushDevice(_ context.Context, _ ports.PushDevice, message ports.PushMessage) error {
	w.pushed = append(w.pushed, message)
	return nil
}

func newAlertWorld(at time.Time) *alertWorld {
	return &alertWorld{now: at, startDay: 1, summaries: map[string]LedgerSummary{}, upcoming: map[string][]UpcomingItem{}, accounts: map[domain.ID]Account{},
		hidden: map[domain.ID]string{}, totals: map[string]TransactionTotals{}, forecasts: map[string]map[domain.Date]Forecast{},
		warranty: map[string][]Warranty{}, figures: map[string]TripFigures{}}
}

func (w *alertWorld) notices() *notices.Service {
	store := alertNotices{w}
	return &notices.Service{Tx: reportTx{}, Repo: store, Jobs: store, Settings: store, Devices: store, Sender: store, Now: func() time.Time { return w.now }}
}

func (w *alertWorld) alerts() *Alerts {
	now := func() time.Time { return w.now }
	return &Alerts{Ledger: &Service{Tx: reportTx{}, Settings: w, Accounts: w, Transactions: w, Budgets: w, Summaries: w, Now: now}, Summary: w, Repo: w, Upcoming: w, Notifier: w.notices(), Now: now}
}

// run은 작업을 두 번 실행한다. 두 번째 실행에서 알림이 늘면 실패한다. 새로 저장된 알림을 반환한다.
func (w *alertWorld) run(t *testing.T, kind string, scheduled time.Time) []notices.Saved {
	t.Helper()
	payload, _ := json.Marshal(map[string]string{"scheduled_at": scheduled.UTC().Format(time.RFC3339)})
	before := len(w.saved)
	var after int
	for range 2 {
		if err := w.alerts().JobHandlers()[kind](t.Context(), domain.OutboxJob{Payload: payload}); err != nil {
			t.Fatal(err)
		}
		if after != 0 && len(w.saved) != after {
			t.Fatalf("다시 실행해 알림이 %d건에서 %d건으로 늘어남", after, len(w.saved))
		}
		after = len(w.saved)
	}
	return w.saved[before:]
}

func (w *alertWorld) checkBudget(t *testing.T) []string {
	t.Helper()
	return alertKeys(w.run(t, BudgetCheckJob, w.now))
}

func alertKeys(saved []notices.Saved) []string {
	keys := []string{}
	for _, notice := range saved {
		keys = append(keys, notice.UserSub+" "+notice.DedupKey)
	}
	return keys
}

func wantKeys(t *testing.T, name string, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s: %q, want %q", name, got, want)
	}
}

// tokyo는 일본 시각이다.
func tokyo(month time.Month, day, hour int) time.Time {
	return time.Date(2027, month, day, hour, 0, 0, 0, homeLocation)
}

func TestBudgetThresholdAlerts(t *testing.T) {
	food, hobby, unset := reportID(t), reportID(t), reportID(t)
	w := newAlertWorld(tokyo(1, 5, 9))
	spend := func(sub string, amount int64) {
		w.summaries[sub] = LedgerSummary{From: "2027-01-01", Categories: []CategoryAmount{{CategoryID: food, SpentJPY: amount, BudgetJPY: ptr(int64(10000))}, {CategoryID: unset, SpentJPY: 99999}, {CategoryID: hobby, BudgetJPY: ptr(int64(0))}}}
	}
	key := "budget_threshold:2027-01:" + food.String()
	spend("A", 7999)
	wantKeys(t, "79.99%", w.checkBudget(t))
	// 상대의 비공개 지출은 B의 요약에 없으므로 A에게만 알린다.
	spend("A", 8000)
	spend("B", 7000)
	wantKeys(t, "80%", w.checkBudget(t), "A "+key+":80")
	spend("A", 9999)
	wantKeys(t, "같은 단계", w.checkBudget(t))
	spend("A", 10000)
	spend("B", 15000) // 두 단계를 한 번에 넘으면 100%만 알린다
	wantKeys(t, "100%", w.checkBudget(t), "A "+key+":100", "B "+key+":100")
	if params := w.saved[1].Params; params["amount_minor"] != "10000" || params["budget_minor"] != "10000" || params["percent"] != "100" || params["category_id"] != food.String() || params["month"] != "2027-01" {
		t.Errorf("params = %v", params)
	}
	w.now = tokyo(2, 1, 9)
	wantKeys(t, "다음 달", w.checkBudget(t), "A budget_threshold:2027-02:"+food.String()+":100", "B budget_threshold:2027-02:"+food.String()+":100")
}

func TestBudgetMonthStart(t *testing.T) {
	w := newAlertWorld(tokyo(1, 24, 9))
	w.startDay = 25
	w.checkBudget(t)
	w.now = tokyo(1, 25, 9)
	w.checkBudget(t)
	if got := slices.Compact(w.months); !slices.Equal(got, []string{"2026-12", "2027-01"}) {
		t.Fatalf("months = %v", got)
	}
}

func TestBudgetForecastAlerts(t *testing.T) {
	w := newAlertWorld(tokyo(1, 8, 9))
	day := func(name string, on int, forecast int64, want ...string) {
		t.Helper()
		w.now = tokyo(1, on, 9)
		w.summaries["A"] = LedgerSummary{From: "2027-01-01", BudgetJPY: ptr(int64(10000)), ForecastJPY: forecast}
		wantKeys(t, name, w.checkBudget(t), want...)
	}
	day("8일", 8, 20000)
	day("9일", 9, 20000)
	day("10일의 첫 초과", 10, 20000)
	day("정확히 105%", 11, 10500)
	day("다시 첫 초과", 12, 10501)
	day("이틀 연속", 13, 10501, "A budget_forecast:2027-W02")
	day("같은 주", 14, 20000)
	day("하루 비어 있음", 18, 20000)
	day("다음 주", 19, 20000, "A budget_forecast:2027-W03")
	if len(w.forecasts["A"]) != 7 || len(w.forecasts["B"]) != 0 {
		t.Errorf("기록 %d, %d건", len(w.forecasts["A"]), len(w.forecasts["B"]))
	}
}

func alertItem(t *testing.T, kind string, account domain.ID, due domain.Date, amount int64) UpcomingItem {
	return UpcomingItem{UpcomingPayment: UpcomingPayment{Kind: kind, RefID: reportID(t), Name: "비밀이름", DueOn: due, Amount: yen(amount)}, AccountID: account, Type: TypeExpense}
}

func TestRecurringAlerts(t *testing.T) {
	bank, poor, card, secret := reportID(t), reportID(t), reportID(t), reportID(t)
	setup := func(items ...UpcomingItem) *alertWorld {
		w := newAlertWorld(tokyo(1, 5, 9))
		w.accounts = map[domain.ID]Account{bank: {Kind: AccountBank, Currency: "JPY", BalanceMinor: 10000}, poor: {Kind: AccountBank, Currency: "JPY", BalanceMinor: 100},
			card: {Kind: AccountCreditCard, Currency: "JPY", BalanceMinor: -50000}, secret: {Kind: AccountBank, Currency: "JPY"}}
		w.hidden[secret] = "A"
		w.upcoming["A"] = items
		return w
	}
	key := func(item UpcomingItem) string {
		return "A recurring_due:" + item.RefID.String() + ":" + string(item.DueOn)
	}
	one := func(account domain.ID, due domain.Date, amount int64) UpcomingItem {
		return alertItem(t, "recurring", account, due, amount)
	}

	tomorrow, later := one(bank, "2027-01-06", 1000), one(bank, "2027-01-07", 1000)
	w := setup(tomorrow, later)
	wantKeys(t, "하루 전", w.checkBudget(t), key(tomorrow))
	w.now = tokyo(1, 6, 9)
	wantKeys(t, "다음 날", w.checkBudget(t), key(later))

	soon, far := one(poor, "2027-01-08", 1000), one(poor, "2027-01-09", 1000)
	w = setup(soon, far)
	wantKeys(t, "잔액 부족 3일 전", w.checkBudget(t), key(soon))
	if w.saved[0].Params["short"] != "true" || w.saved[0].Link != "/ledger/recurring" {
		t.Errorf("notice = %+v", w.saved[0].Params)
	}
	w.now = tokyo(1, 7, 9)
	wantKeys(t, "건마다 한 번", w.checkBudget(t), key(far))

	// 앞의 지출까지 더하면 모자라는 항목만 3일 전에 알린다.
	first, second := one(bank, "2027-01-07", 6000), one(bank, "2027-01-08", 6000)
	wantKeys(t, "누적", setup(first, second).checkBudget(t), key(second))
	income := one(bank, "2027-01-08", 5000)
	income.Type = TypeIncome
	wantKeys(t, "같은 날의 수입", setup(first, second, income).checkBudget(t))
	// 이미 만든 거래는 잔액에 들어 있으므로 다시 빼지 않는다.
	posted := one(bank, "2027-01-07", 9000)
	posted.TransactionID = ptr(reportID(t))
	wantKeys(t, "만든 거래", setup(posted, second).checkBudget(t))
	// 신용카드로 내는 정기 지출과 통화가 다른 항목은 잔액을 판정하지 않는다.
	won := one(poor, "2027-01-08", 1000)
	won.Amount.Currency = "KRW"
	wantKeys(t, "판정 제외", setup(one(card, "2027-01-08", 1000), won, alertItem(t, "installment", poor, "2027-01-06", 1000)).checkBudget(t))

	w = setup(one(secret, "2027-01-06", 1000))
	if w.checkBudget(t); len(w.saved) != 1 || w.saved[0].UserSub != "A" {
		t.Errorf("비공개 계정의 알림 %q", alertKeys(w.saved))
	}
}

func TestCardStatementAlerts(t *testing.T) {
	bank, card, orphan := reportID(t), reportID(t), reportID(t)
	setup := func(balance int64, items ...UpcomingItem) *alertWorld {
		w := newAlertWorld(tokyo(1, 5, 9))
		w.accounts = map[domain.ID]Account{bank: {Kind: AccountBank, Currency: "JPY", BalanceMinor: balance},
			card: {Kind: AccountCreditCard, Currency: "JPY", SettleAccountID: &bank, BalanceMinor: -9000}, orphan: {Kind: AccountCreditCard, Currency: "JPY", BalanceMinor: -9000}}
		for i := range items {
			items[i].Type = TypeTransfer
		}
		w.upcoming["A"] = items
		return w
	}
	key := func(item UpcomingItem) string {
		return "A card_statement_due:" + item.RefID.String() + ":" + string(item.DueOn)
	}
	near, far := alertItem(t, "card", card, "2027-01-10", 9000), alertItem(t, "card", card, "2027-01-27", 9000)
	w := setup(10000, near)
	wantKeys(t, "5일 전", w.checkBudget(t), key(near))
	if w.saved[0].Params["short"] != "false" || w.saved[0].Link != "/ledger/cards" {
		t.Errorf("notice = %+v", w.saved[0].Params)
	}
	w = setup(10000, far)
	wantKeys(t, "22일 전", w.checkBudget(t))
	w.now = tokyo(1, 21, 9)
	wantKeys(t, "6일 전", w.checkBudget(t))
	w.now = tokyo(1, 22, 9)
	wantKeys(t, "5일 전까지 기다림", w.checkBudget(t), key(far))
	w = setup(8999, far)
	wantKeys(t, "잔액이 모자라면 확인한 날", w.checkBudget(t), key(far))
	w.now = tokyo(1, 22, 9)
	wantKeys(t, "결제일마다 한 번", w.checkBudget(t))
	wantKeys(t, "출금 계정을 모름", setup(0, alertItem(t, "card", orphan, "2027-01-27", 9000)).checkBudget(t))
	zero := alertItem(t, "card", card, "2027-01-06", 0)
	wantKeys(t, "나갈 돈이 없음", setup(0, zero).checkBudget(t))
}

func TestWarrantyAlerts(t *testing.T) {
	w, id, far := newAlertWorld(tokyo(1, 5, 9)), reportID(t), reportID(t)
	w.warranty["A"] = []Warranty{{TransactionID: id, Merchant: "비밀가게", Until: "2027-02-04"}, {TransactionID: far, Until: "2027-02-05"}}
	wantKeys(t, "30일 전", w.checkBudget(t), "A warranty_expiring:"+id.String()+":2027-02-04")
	w.now = tokyo(1, 6, 9)
	wantKeys(t, "31일 남았던 물건", w.checkBudget(t), "A warranty_expiring:"+far.String()+":2027-02-05")
	if w.warranted != [2]domain.Date{"2027-01-06", "2027-02-05"} || w.saved[0].Link != "/ledger/warranties" {
		t.Errorf("기간 %v, 링크 %s", w.warranted, w.saved[0].Link)
	}
}

func TestTripSpendAlerts(t *testing.T) {
	trip := reportID(t)
	setup := func(zone string, at time.Time) *alertWorld {
		w := newAlertWorld(at)
		w.trips = []AlertTrip{{ID: trip, Title: "교토", StartDate: "2027-01-04", EndDate: "2027-01-06", Timezone: zone}, {ID: reportID(t), StartDate: "2027-01-04", EndDate: "2027-01-06", Timezone: "잘못된/시간대"}}
		w.budget = []Budget{{Kind: BudgetTrip, Amount: yen(30000)}}
		return w
	}
	// 5일의 권장액은 (30,000 - 10,000) ÷ 2일 = 10,000엔이다.
	spent := func(today int64) TripFigures {
		return TripFigures{StartDate: "2027-01-04", EndDate: "2027-01-06", SpentBeforeJPY: 10000, SpentTodayJPY: today, SpentJPY: 10000 + today, Days: []DayAmount{{Date: "2027-01-04", SpentJPY: 10000}, {Date: "2027-01-05", SpentJPY: today}}}
	}
	key := "trip_daily_spend:" + trip.String() + ":2027-01-05"
	w := setup("Asia/Tokyo", tokyo(1, 5, 21))
	w.figures = map[string]TripFigures{"A": spent(12001), "B": spent(12000)}
	wantKeys(t, "120% 초과", alertKeys(w.run(t, TripSpendJob, w.now)), "A "+key)
	if p := w.saved[0].Params; p["amount_minor"] != "12001" || p["allowance_minor"] != "10000" || p["date"] != "2027-01-05" || w.saved[0].Link != "/trips/"+trip.String()+"/ledger" {
		t.Errorf("notice = %v %s", p, w.saved[0].Link)
	}
	for hour := range 24 {
		if hour == 21 {
			continue
		}
		w = setup("Asia/Tokyo", tokyo(1, 5, hour))
		w.figures = map[string]TripFigures{"A": spent(99999)}
		wantKeys(t, "21시가 아님", alertKeys(w.run(t, TripSpendJob, w.now)))
	}
	// 파리의 21시는 일본의 다음 날 5시이다. 현지 날짜의 지출과 권장액으로 계산한다.
	w = setup("Europe/Paris", tokyo(1, 6, 5))
	w.figures = map[string]TripFigures{"A": spent(12001)}
	wantKeys(t, "현지 날짜", alertKeys(w.run(t, TripSpendJob, w.now)), "A "+key)
	if slices.ContainsFunc(w.todays, func(on domain.Date) bool { return on != "2027-01-05" }) {
		t.Errorf("조회한 날짜 %v", w.todays)
	}
	// 조금 늦게 실행되어도 예약된 시각으로 판정하고, 오래된 작업은 지난 날을 알리지 않는다.
	w = setup("Asia/Tokyo", tokyo(1, 5, 22))
	w.figures = map[string]TripFigures{"A": spent(12001)}
	wantKeys(t, "1시간 늦음", alertKeys(w.run(t, TripSpendJob, tokyo(1, 5, 21))), "A "+key)
	w = setup("Asia/Tokyo", tokyo(1, 6, 8))
	w.figures = map[string]TripFigures{"A": spent(12001)}
	wantKeys(t, "11시간 늦음", alertKeys(w.run(t, TripSpendJob, tokyo(1, 5, 21))))
	// 여행이 끝난 뒤와 예산이 없는 여행
	w = setup("Asia/Tokyo", tokyo(1, 7, 21))
	w.figures = map[string]TripFigures{"A": spent(12001)}
	wantKeys(t, "끝난 여행", alertKeys(w.run(t, TripSpendJob, w.now)))
	w = setup("Asia/Tokyo", tokyo(1, 5, 21))
	w.budget, w.figures = nil, map[string]TripFigures{"A": spent(12001)}
	wantKeys(t, "예산 없음", alertKeys(w.run(t, TripSpendJob, w.now)))
	// 이미 예산을 넘긴 여행의 권장액은 0이다.
	w = setup("Asia/Tokyo", tokyo(1, 5, 21))
	over := spent(1)
	over.SpentBeforeJPY = 40000
	w.figures = map[string]TripFigures{"A": over}
	wantKeys(t, "예산을 넘긴 여행", alertKeys(w.run(t, TripSpendJob, w.now)), "A "+key)
	if w.saved[0].Params["allowance_minor"] != "0" {
		t.Errorf("권장액 %s", w.saved[0].Params["allowance_minor"])
	}
}

func TestWeeklyAlerts(t *testing.T) {
	sunday := tokyo(1, 10, 19)
	w := newAlertWorld(sunday)
	w.summaries = map[string]LedgerSummary{"A": {ReviewCount: 5}, "B": {ReviewCount: 4}}
	w.totals = map[string]TransactionTotals{"A": {ExpenseJPY: 3000, IncomeJPY: 200, Count: 7}, "B": {ExpenseJPY: 1000, Count: 2}}
	wantKeys(t, "일요일", alertKeys(w.run(t, WeeklyJob, sunday)), "A review_captures:2027-W01", "A weekly_summary:2027-W01", "B weekly_summary:2027-W01")
	if w.saved[0].Params["count"] != "5" || w.saved[0].Link != "/review" || w.saved[1].Params["amount_minor"] != "3000" || w.saved[2].Params["amount_minor"] != "1000" || !strings.HasPrefix(w.saved[1].Link, "/household") {
		t.Errorf("notices = %v %v %v", w.saved[0].Params, w.saved[1].Params, w.saved[2].Params)
	}
	// 월요일로 넘어가서 다시 시도해도 끝난 주를 요약하고 횟수가 늘지 않는다.
	w.now = tokyo(1, 11, 1)
	wantKeys(t, "월요일의 재시도", alertKeys(w.run(t, WeeklyJob, sunday)))
	for _, query := range w.queries {
		if *query.From != "2027-01-04" || *query.To != "2027-01-10" {
			t.Fatalf("기간 %s ~ %s", *query.From, *query.To)
		}
	}
	w.now = tokyo(1, 17, 19)
	if got := w.run(t, WeeklyJob, w.now); len(got) != 3 {
		t.Errorf("다음 주 %q", alertKeys(got))
	}
}

func TestMonthlyAlerts(t *testing.T) {
	first := tokyo(1, 1, 8)
	w := newAlertWorld(first)
	w.summaries = map[string]LedgerSummary{"A": {ExpenseJPY: 3000, IncomeJPY: 9000}, "B": {ExpenseJPY: 1000}}
	wantKeys(t, "1일", alertKeys(w.run(t, MonthlyJob, first)), "A monthly_report:2026-12", "B monthly_report:2026-12")
	if p := w.saved[0].Params; p["amount_minor"] != "3000" || p["income_minor"] != "9000" || p["month"] != "2026-12" || w.saved[1].Params["amount_minor"] != "1000" {
		t.Errorf("params = %v", p)
	}
	// 시작일이 25일이면 1월 1일에 끝나 있는 달은 11월이다.
	w = newAlertWorld(first)
	w.startDay = 25
	wantKeys(t, "월급날 시작", alertKeys(w.run(t, MonthlyJob, first)), "A monthly_report:2026-11", "B monthly_report:2026-11")
}

func TestAlertsContinueAfterFailure(t *testing.T) {
	w, id := newAlertWorld(tokyo(1, 5, 9)), reportID(t)
	w.failFor = "A"
	w.warranty = map[string][]Warranty{"A": {{TransactionID: id, Until: "2027-01-20"}}, "B": {{TransactionID: id, Until: "2027-01-20"}}}
	err := w.alerts().JobHandlers()[BudgetCheckJob](t.Context(), domain.OutboxJob{})
	if !errors.Is(err, domain.ErrProviderUnavailable) {
		t.Fatal(err)
	}
	key := " warranty_expiring:" + id.String() + ":2027-01-20"
	wantKeys(t, "나머지", alertKeys(w.saved), "A"+key, "B"+key)
}

// 푸시에는 금액, 이름, 가게가 없다. 그 값은 알림함의 Params에만 있다.
func TestAlertPushHidesDetails(t *testing.T) {
	const amount = 87654321
	w, bank, food, trip := newAlertWorld(tokyo(1, 13, 9)), reportID(t), reportID(t), reportID(t)
	w.accounts[bank] = Account{Kind: AccountBank, Currency: "JPY"}
	w.summaries["A"] = LedgerSummary{From: "2027-01-01", BudgetJPY: ptr(int64(1)), ForecastJPY: amount, ExpenseJPY: amount, IncomeJPY: amount, ReviewCount: 9,
		Categories: []CategoryAmount{{CategoryID: food, SpentJPY: amount, BudgetJPY: ptr(int64(1))}}}
	w.forecasts["A"] = map[domain.Date]Forecast{"2027-01-12": {Month: "2027-01-01", ForecastJPY: amount, BudgetJPY: 1}}
	w.upcoming["A"] = []UpcomingItem{alertItem(t, "recurring", bank, "2027-01-14", amount), alertItem(t, "card", bank, "2027-01-14", amount)}
	w.warranty["A"] = []Warranty{{TransactionID: food, Merchant: "비밀가게", Until: "2027-01-20"}}
	w.totals["A"] = TransactionTotals{ExpenseJPY: amount, IncomeJPY: amount}
	w.trips = []AlertTrip{{ID: trip, Title: "비밀여행", StartDate: "2027-01-13", EndDate: "2027-01-13", Timezone: "Asia/Tokyo"}}
	w.budget = []Budget{{Kind: BudgetTrip, Amount: yen(1)}}
	w.figures["A"] = TripFigures{StartDate: "2027-01-13", EndDate: "2027-01-13", SpentTodayJPY: amount, SpentJPY: amount, Days: []DayAmount{{Date: "2027-01-13", SpentJPY: amount}}}
	w.run(t, BudgetCheckJob, w.now)
	w.run(t, WeeklyJob, w.now)
	w.run(t, MonthlyJob, w.now)
	w.now = tokyo(1, 13, 21)
	w.run(t, TripSpendJob, w.now)
	merchant := "비밀가게"
	tx := Transaction{ID: reportID(t), Total: money.Money{Minor: amount, Currency: "KRW"}, MerchantName: &merchant}
	for range 2 {
		if _, err := w.notices().Notify(t.Context(), AutoConfirmedNotice("A", tx)); err != nil {
			t.Fatal(err)
		}
	}
	kinds := map[notices.Kind]int{}
	for _, notice := range w.saved {
		if notice.UserSub == "A" {
			kinds[notice.Kind]++
		}
	}
	if len(kinds) != 10 || slices.ContainsFunc(slices.Collect(maps.Values(kinds)), func(n int) bool { return n != 1 }) {
		t.Fatalf("종류별 알림 %v", kinds)
	}
	if p := w.saved[len(w.saved)-1].Params; p["amount_minor"] != "87654321" || p["currency"] != "KRW" || p["merchant"] != merchant {
		t.Errorf("자동 확정 %v", p)
	}
	w.now = w.now.Add(time.Hour)
	for _, job := range w.jobs {
		payload, err := json.Marshal(job.Payload)
		if err != nil {
			t.Fatal(err)
		}
		if err := w.notices().JobHandlers()[notices.PushJob](t.Context(), domain.OutboxJob{Payload: payload}); err != nil {
			t.Fatal(err)
		}
	}
	if len(w.pushed) != len(w.saved) {
		t.Fatalf("푸시 %d건, 알림 %d건", len(w.pushed), len(w.saved))
	}
	for _, message := range w.pushed {
		raw, _ := json.Marshal(message)
		for _, hidden := range []string{"87654321", "비밀", "amount"} {
			if strings.Contains(string(raw), hidden) {
				t.Errorf("푸시에 %s이 있음: %s", hidden, raw)
			}
		}
	}
}
