package http

import (
	"context"
	"math/big"
	"net/http/httptest"
	"strings"
	"testing"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/household"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

type fakeHousehold struct {
	id    domain.ID
	users []string
	err   error
}

func (f *fakeHousehold) GetOverview(_ context.Context, user, month string) (household.Overview, error) {
	f.users = append(f.users, user)
	worth := int64(12)
	return household.Overview{
		Month: month, NetWorthJPY: 12, SavingsRate: big.NewRat(1, 4), MonthEnd: household.MonthEnd{CashJPY: 100, IncomeJPY: 5, RecurringJPY: 10, CardJPY: 20, VariableJPY: 30},
		Debts: []household.AccountGroup{{Kind: ledger.AccountCreditCard, AmountJPY: 9, PreviousJPY: 8}}, HiddenAccountCount: 1,
		Trend: []household.MonthPoint{{Month: "2026-12"}, {Month: "2027-01", TravelJPY: 3, NetWorthJPY: &worth}},
	}, f.err
}

func (f *fakeHousehold) GetReport(ctx context.Context, user, month string) (household.Report, error) {
	overview, err := f.GetOverview(ctx, user, month)
	return household.Report{
		Month: month, Overview: overview, Summary: ledger.LedgerSummary{Month: month, From: "2027-01-01", To: "2027-01-31", ExpenseJPY: 7},
		Highlights: []household.Highlight{{Code: "category_up", Params: map[string]string{"current": "5"}}},
		Proposals:  []household.Proposal{{CategoryID: f.id, CurrentJPY: 1, ProposedJPY: 2, Reason: "median_above"}},
	}, err
}

func (f *fakeHousehold) GetWeek(_ context.Context, user string, on domain.Date) (household.Week, error) {
	f.users = append(f.users, user)
	return household.Week{From: on, To: "2027-01-10", ExpenseJPY: 3, PreviousJPY: 4, HiddenCount: 1}, f.err
}

func (f *fakeHousehold) GetBenchmarks(_ context.Context, user string, source household.Source, _ string) ([]household.Benchmark, error) {
	f.users = append(f.users, user)
	if source == household.SourceKosis {
		return nil, ledger.ErrNotReady
	}
	return []household.Benchmark{{Source: source, Period: "2026-11", Household: "two_person", Credit: household.EStatCredit,
		Items: []household.BenchmarkItem{{Code: "060", NameKo: "식비", NameJa: "食料", AverageMinor: 2, OursMinor: 1, Currency: "JPY"}}}}, f.err
}

func TestHouseholdRoutes(t *testing.T) {
	const key = "01941f29-7c00-7000-8000-000000000001"
	id, err := domain.ParseID(key)
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeHousehold{id: id}
	request := func(target string) (int, string) {
		recorder := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/api/v1/household"+target, nil)
		(&API{Household: fake}).Handler().ServeHTTP(recorder, r.WithContext(context.WithValue(r.Context(), userKey{}, domain.User{Sub: "sub-a"})))
		return recorder.Code, strings.TrimSpace(recorder.Body.String())
	}
	overview := `{"assets":[],"benchmarks":[],"card_due":[],"debts":[{"amount_minor_jpy":9,"kind":"credit_card","previous_minor_jpy":8}],"disposable_minor_jpy":0,` +
		`"engel_home_ratio":null,"engel_ratio":null,"fixed_ratio":null,"fx_effect_minor_jpy":0,"goals":[],"hidden_accounts":1,"month":"2027-01",` +
		`"month_end":{"card_minor_jpy":20,"cash_minor_jpy":100,"income_minor_jpy":5,"recurring_minor_jpy":10,"variable_minor_jpy":30},"month_end_cash_minor_jpy":45,` +
		`"net_worth_change_minor_jpy":0,"net_worth_minor_jpy":12,"savings_rate":0.25,"travel_effect_minor_jpy":null,` +
		`"trend":[{"consumption_minor_jpy":0,"income_minor_jpy":0,"month":"2026-12","net_worth_minor_jpy":null,"non_consumption_minor_jpy":0,"travel_minor_jpy":0},` +
		`{"consumption_minor_jpy":0,"income_minor_jpy":0,"month":"2027-01","net_worth_minor_jpy":12,"non_consumption_minor_jpy":0,"travel_minor_jpy":3}]}`
	for _, sample := range []struct {
		target string
		status int
		want   string
	}{
		{"/overview?month=2027-01", 200, overview},
		{"/overview", 400, ""},
		{"/reports/2027-01", 200, `"overview":` + overview + `,"proposals":[{"category_id":"` + key + `","current_minor_jpy":1,"proposed_minor_jpy":2,"reason":"median_above"}],"summary":{`},
		{"/weeks/2027-01-04", 200, `{"categories":[],"days":[],"expense_minor_jpy":3,"from":"2027-01-04","hidden_count":1,"previous_minor_jpy":4,"review_count":0,"to":"2027-01-10","upcoming":[]}`},
		{"/weeks/2027-13-04", 400, ""},
		{"/benchmarks/estat?month=2027-01", 200, `{"benchmarks":[{"credit":"` + household.EStatCredit + `","household":"two_person","items":[{"average_minor":2,"code":"060","currency":"JPY",` +
			`"name_ja":"食料","name_ko":"식비","ours_minor":1}],"period":"2026-11","source":"estat"}],"source":"estat"}`},
		{"/benchmarks/kosis?month=2027-01", 503, "PROVIDER_UNAVAILABLE"},
	} {
		status, body := request(sample.target)
		if status != sample.status || !strings.Contains(body, sample.want) {
			t.Errorf("%s = %d %s", sample.target, status, body)
		}
	}
	fake.err = domain.ErrValidation
	for _, target := range []string{"/overview?month=2099-01", "/reports/2099-01", "/weeks/2027-01-04"} {
		if status, _ := request(target); status != 400 {
			t.Errorf("%s = %d", target, status)
		}
	}
	for _, user := range fake.users {
		if user != "sub-a" {
			t.Errorf("조회하는 사람 = %q", user)
		}
	}
}
