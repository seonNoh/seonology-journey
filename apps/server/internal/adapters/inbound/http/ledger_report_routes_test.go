package http

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// fakeReports는 요약 기능만 답한다. 다른 기능을 부르면 nil 인터페이스 때문에 실패한다.
type fakeReports struct {
	ledger.UseCases
	id      domain.ID
	users   []string
	budgets ledger.BudgetReplace
	settle  ledger.SettlementInput
	fx      ledger.FXQuery
	err     error
}

func (f *fakeReports) seen(userSub string) error {
	f.users = append(f.users, userSub)
	return f.err
}

func (f *fakeReports) ListBudgets(_ context.Context, userSub string, query ledger.BudgetQuery) (ports.Page[ledger.Budget], error) {
	next := "next"
	return ports.Page[ledger.Budget]{Items: []ledger.Budget{{ID: f.id, Kind: ledger.BudgetMonthly, Month: query.Month, Amount: money.Money{Minor: 5000, Currency: "JPY"},
		Rollover: ledger.RolloverBoth, CarriedMinor: -10, Version: 3}}, NextCursor: &next}, f.seen(userSub)
}

func (f *fakeReports) ReplaceBudgets(_ context.Context, userSub string, in ledger.BudgetReplace) (ports.Page[ledger.Budget], error) {
	f.budgets = in
	return ports.Page[ledger.Budget]{}, f.seen(userSub)
}

func (f *fakeReports) GetSummary(_ context.Context, userSub, month string) (ledger.LedgerSummary, error) {
	value := ledger.LedgerSummary{Month: month, From: "2027-01-01", To: "2027-01-31", ExpenseJPY: 700, HiddenCount: 2, ReviewCount: 1,
		Days: []ledger.DayAmount{{Date: "2027-01-02", SpentJPY: 700}}, People: []ledger.PersonAmount{{PaidJPY: 700}}}
	over, remaining := domain.Date("2027-01-20"), int64(-1)
	value.OverOn, value.RemainingJPY = &over, &remaining
	return value, f.seen(userSub)
}

func (f *fakeReports) GetTripLedger(_ context.Context, userSub string, id domain.ID) (ledger.TripLedgerSummary, error) {
	return ledger.TripLedgerSummary{TripID: id, Spent: []money.Money{{Minor: 9, Currency: "KRW"}}, PastTripCount: 1}, f.seen(userSub)
}

func (f *fakeReports) GetBudgetDraft(_ context.Context, userSub string, id domain.ID) (ledger.BudgetDraft, error) {
	return ledger.BudgetDraft{TripID: id, TotalJPY: 10, BasedOn: []domain.ID{f.id}}, f.seen(userSub)
}

func (f *fakeReports) PreviewSettlement(_ context.Context, userSub string, from, to domain.Date) (ledger.SettlementPreview, error) {
	return ledger.SettlementPreview{From: from, To: to, People: []ledger.SettlementPerson{{UserSub: "a", PaidJPY: 1, OwedJPY: 2, AdjustedJPY: 3}}, EstimatedCount: 4}, f.seen(userSub)
}

func (f *fakeReports) ListSettlements(_ context.Context, userSub string, _ ports.PageRequest) (ports.Page[ledger.Settlement], error) {
	return ports.Page[ledger.Settlement]{}, f.seen(userSub)
}

func (f *fakeReports) CreateSettlement(_ context.Context, userSub string, in ledger.SettlementInput) (ledger.Settlement, error) {
	f.settle = in
	return ledger.Settlement{ID: in.ID, From: in.From, To: in.To, FromSub: "b", ToSub: "a", AmountJPY: 23000, CreatedAt: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)}, f.seen(userSub)
}

func (f *fakeReports) GetFXRates(_ context.Context, userSub string, query ledger.FXQuery) (ledger.FXRates, error) {
	f.fx = query
	return ledger.FXRates{Date: "2026-12-31", Base: query.Base, Rates: map[string]string{"KRW": "8.2416"}, Source: "ecb"}, f.seen(userSub)
}

func TestLedgerReportRoutes(t *testing.T) {
	const key = "01941f29-7c00-7000-8000-000000000001"
	id, err := domain.ParseID(key)
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeReports{id: id}
	request := func(method, target, body string) (int, string) {
		recorder := httptest.NewRecorder()
		r := httptest.NewRequest(method, "/api/v1"+target, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		(&API{Ledger: fake}).Handler().ServeHTTP(recorder, r.WithContext(context.WithValue(r.Context(), userKey{}, domain.User{Sub: "sub-a"})))
		return recorder.Code, strings.TrimSpace(recorder.Body.String())
	}
	for _, sample := range []struct {
		method, target, body string
		status               int
		want                 string
	}{
		{"GET", "/ledger/budgets?month=2027-01-01", "", 200, `{"items":[{"amount":{"currency":"JPY","minor":5000},"carried_minor":-10,"category_id":null,"id":"` + key +
			`","kind":"monthly","month":"2027-01-01","owner_sub":null,"rollover":"both","trip_id":null,"version":3}],"nextCursor":"next"}`},
		{"PUT", "/ledger/budgets", `{"month":"2027-01-01","copy_to_following":true,"budgets":[{"amount":{"minor":1,"currency":"JPY"},"category_id":"` + key + `","owner_sub":null,"rollover":"surplus"}]}`,
			200, `{"items":[],"nextCursor":null}`},
		{"GET", "/ledger/summary?month=2027-01", "", 200, `{"budget_minor_jpy":null,"categories":[],"daily_allowance_minor_jpy":null,"days":[{"date":"2027-01-02","spent_minor_jpy":700}],` +
			`"expense_minor_jpy":700,"fixed_minor_jpy":0,"forecast_minor_jpy":0,"from":"2027-01-01","hidden_count":2,"income_minor_jpy":0,"month":"2027-01","over_on":"2027-01-20",` +
			`"people":[{"paid_minor_jpy":700,"user_sub":null}],"remaining_minor_jpy":-1,"review_count":1,"spent_today_minor_jpy":0,"to":"2027-01-31","upcoming":[],"variable_minor_jpy":0}`},
		{"GET", "/trips/" + key + "/ledger", "", 200, `{"allowance_today_minor_jpy":null,"budget_minor_jpy":null,"budgets":[],"categories":[],"days":[],"days_left":0,"household_net_minor_jpy":null,` +
			`"past_per_day_minor_jpy":null,"past_trip_count":1,"people":[],"per_day_minor_jpy":0,"reserved_minor_jpy":0,"spent":[{"currency":"KRW","minor":9}],"spent_minor_jpy":0,"trip_id":"` + key + `"}`},
		{"GET", "/trips/" + key + "/budget-draft", "", 200, `{"based_on":["` + key + `"],"daily":[],"reserved_minor_jpy":0,"total_minor_jpy":10,"trip_id":"` + key + `"}`},
		{"GET", "/ledger/settlement?from=2027-01-01&to=2027-01-31", "", 200, `{"amount_minor_jpy":0,"estimated_count":4,"from":"2027-01-01","from_sub":null,` +
			`"people":[{"adjusted_minor_jpy":3,"owed_minor_jpy":2,"paid_minor_jpy":1,"user_sub":"a"}],"to":"2027-01-31","to_sub":null}`},
		{"GET", "/ledger/settlements", "", 200, `{"items":[],"nextCursor":null}`},
		{"POST", "/ledger/settlements", `{"id":"` + key + `","from":"2027-01-01","to":"2027-01-31","from_account_id":"` + key + `","to_account_id":"` + key + `"}`, 201,
			`{"amount_minor_jpy":23000,"created_at":"2027-01-01T00:00:00Z","from":"2027-01-01","from_sub":"b","id":"` + key + `","to":"2027-01-31","to_sub":"a","transaction_id":null}`},
		{"GET", "/ledger/fx?date=2027-01-02&base=JPY&quotes=KRW,USD", "", 200, `{"base":"JPY","date":"2026-12-31","rates":{"KRW":"8.2416"},"source":"ecb"}`},
		{"GET", "/ledger/fx?base=JPY&quotes=KRW", "", 400, ""},
	} {
		status, body := request(sample.method, sample.target, sample.body)
		if status != sample.status || sample.want != "" && body != sample.want {
			t.Errorf("%s %s = %d %s", sample.method, sample.target, status, body)
		}
	}
	for _, user := range fake.users {
		if user != "sub-a" {
			t.Errorf("조회하는 사람 = %q", user)
		}
	}
	if in := fake.budgets; !in.CopyToFollowing || *in.Month != "2027-01-01" || in.TripID != nil || *in.Budgets[0].CategoryID != id || in.Budgets[0].OwnerSub != nil || *in.Budgets[0].Rollover != ledger.RolloverSurplus {
		t.Errorf("budgets = %+v", in)
	}
	if fake.settle.FromAccountID == nil || *fake.settle.ToAccountID != id || !reflect.DeepEqual(fake.fx.Quotes, []string{"KRW", "USD"}) {
		t.Errorf("settlement = %+v, fx = %+v", fake.settle, fake.fx)
	}
	for err, want := range map[error]int{domain.ErrNotFound: 404, domain.ErrValidation: 400} {
		fake.err = err
		if status, _ := request(http.MethodGet, "/trips/"+key+"/ledger", ""); status != want {
			t.Errorf("%v = %d", err, status)
		}
	}
}
