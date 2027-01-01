package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"os"
	"slices"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

func reportID(t *testing.T) domain.ID {
	t.Helper()
	id, err := newID()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func ptr[T any](value T) *T { return &value }

func monthly(month domain.Date, category *domain.ID, amount int64, rollover Rollover) Budget {
	return Budget{Kind: BudgetMonthly, Month: &month, CategoryID: category, Amount: yen(amount), Rollover: rollover}
}

func TestMonthRange(t *testing.T) {
	period, err := NewMonthRange("2026-12", 25, "2027-01-01")
	want := MonthRange{From: "2026-12-25", To: "2027-01-24", PreviousFrom: "2026-11-25", PreviousTo: "2026-12-24", HistoryFrom: "2026-09-25", Today: "2027-01-01"}
	if err != nil || period != want || period.TwoMonthsAgo() != "2026-10-25" {
		t.Fatalf("range = %+v, %v", period, err)
	}
	if period, err = NewMonthRange("2027-02", 1, ""); err != nil || period.To != "2027-02-28" {
		t.Fatalf("february = %+v, %v", period, err)
	}
	for _, month := range []string{"", "2027-13", "2027-1", "2027-01-01"} {
		if _, err := NewMonthRange(month, 1, ""); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%q = %v", month, err)
		}
	}
}

// docs/04.md의 예시와 같은 값이 월 요약에 나와야 한다. 입력과 결과는 ledger.json에서 읽는다.
func TestSummaryMatchesVectors(t *testing.T) {
	raw, err := os.ReadFile("../../domain/testdata/ledger.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors struct {
		Budget []struct {
			In struct {
				Budget, Variable, Fixed int64
				FixedLeft               int64 `json:"fixed_left"`
				PastDaily               int64 `json:"past_daily"`
				Days, Day, Months       int
			}
			Out struct {
				Remaining, Forecast int64
				OverDay             int   `json:"over_day"`
				Allowance           int64 `json:"allowance_next_day"`
			}
		}
	}
	if err := json.Unmarshal(raw, &vectors); err != nil || len(vectors.Budget) == 0 {
		t.Fatalf("vectors = %d, %v", len(vectors.Budget), err)
	}
	for i, vector := range vectors.Budget {
		month := map[int]string{30: "2027-04", 31: "2027-05"}[vector.In.Days]
		period, err := NewMonthRange(month, 1, addDays(domain.Date(month+"-01"), vector.In.Day-1))
		if err != nil {
			t.Fatal(err)
		}
		figures := MonthFigures{
			ExpenseJPY: vector.In.Variable + vector.In.Fixed, PaceVariableJPY: vector.In.Variable, ReservedJPY: vector.In.FixedLeft,
			SpentTodayJPY: 3000, DailyVariable: slices.Repeat([]int64{vector.In.PastDaily}, 5), HistoryMonths: vector.In.Months,
		}
		got, err := summarizeMonth(month, period, figures, []Budget{monthly(domain.Date(month+"-01"), nil, vector.In.Budget, RolloverNone)})
		if err != nil {
			t.Fatal(err)
		}
		over := addDays(period.From, vector.Out.OverDay-1)
		if *got.RemainingJPY != vector.Out.Remaining || got.ForecastJPY != vector.Out.Forecast || got.OverOn == nil || *got.OverOn != over {
			t.Errorf("vector %d = remaining %d, forecast %d, over %v", i, *got.RemainingJPY, got.ForecastJPY, got.OverOn)
		}
		// 오늘 쓴 3,000엔은 권장액에서 빼지 않는다.
		if want := (vector.Out.Remaining + 3000) / int64(vector.In.Days-vector.In.Day+1); *got.DailyAllowanceJPY != want {
			t.Errorf("vector %d allowance = %d, want %d", i, *got.DailyAllowanceJPY, want)
		}
		// 다음 날에 같은 상태를 조회하면 예시의 「다음 날 하루 권장액」이다.
		period.Today, figures.SpentTodayJPY = addDays(period.Today, 1), 0
		if got, err = summarizeMonth(month, period, figures, []Budget{monthly(period.From, nil, vector.In.Budget, RolloverNone)}); err != nil || *got.DailyAllowanceJPY != vector.Out.Allowance {
			t.Errorf("vector %d next day = %v, %v", i, got.DailyAllowanceJPY, err)
		}
	}
}

func TestSummaryOutsideThisMonth(t *testing.T) {
	budgets := []Budget{monthly("2027-04-01", nil, 100000, RolloverNone)}
	figures := MonthFigures{ExpenseJPY: 120000, PaceVariableJPY: 120000, ReservedJPY: 5000, DailyVariable: []int64{9000}, HistoryMonths: 3}

	past, _ := NewMonthRange("2027-04", 1, "2027-05-10")
	got, err := summarizeMonth("2027-04", past, figures, budgets)
	if err != nil || got.ForecastJPY != 120000 || *got.RemainingJPY != -20000 || got.DailyAllowanceJPY != nil || got.OverOn == nil {
		t.Fatalf("past = %+v, %v", got, err)
	}
	future, _ := NewMonthRange("2027-04", 1, "2027-03-10")
	figures.ExpenseJPY, figures.PaceVariableJPY = 10000, 0
	got, err = summarizeMonth("2027-04", future, figures, budgets)
	if err != nil || got.ForecastJPY != 15000 || *got.DailyAllowanceJPY != 85000/30 || got.OverOn != nil {
		t.Fatalf("future = %+v, %v", got, err)
	}
	// 예산이 없어도 예상은 계산한다. 자료가 한 달이 안 되면 지금까지의 속도만 쓴다.
	now, _ := NewMonthRange("2027-04", 1, "2027-04-10")
	got, err = summarizeMonth("2027-04", now, MonthFigures{ExpenseJPY: 20000, PaceVariableJPY: 20000}, nil)
	if err != nil || got.ForecastJPY != 60000 || got.BudgetJPY != nil || got.RemainingJPY != nil || got.DailyAllowanceJPY != nil || got.OverOn != nil {
		t.Fatalf("no budget = %+v, %v", got, err)
	}
	// 환불이 더 많으면 속도가 음수가 되지 않는다.
	if got, err = summarizeMonth("2027-04", now, MonthFigures{ExpenseJPY: -3000, PaceVariableJPY: -3000}, nil); err != nil || got.ForecastJPY != -3000 {
		t.Fatalf("refund = %+v, %v", got, err)
	}
}

func TestSummaryCategories(t *testing.T) {
	food, home, travel := reportID(t), reportID(t), reportID(t)
	now, _ := NewMonthRange("2027-04", 1, "2027-04-10")
	personal := monthly("2027-04-01", &travel, 7000, RolloverNone)
	personal.OwnerSub = ptr("A")
	carried := monthly("2027-04-01", &food, 30000, RolloverBoth)
	carried.CarriedMinor = -4000
	got, err := summarizeMonth("2027-04", now, MonthFigures{Categories: []CategoryAmount{{CategoryID: food, SpentJPY: 100}, {CategoryID: travel, SpentJPY: 900}}},
		[]Budget{carried, monthly("2027-04-01", &home, 80000, RolloverNone), personal})
	if err != nil || len(got.Categories) != 3 {
		t.Fatalf("categories = %+v, %v", got.Categories, err)
	}
	if got.Categories[0].CategoryID != travel || got.Categories[0].BudgetJPY != nil || *got.Categories[1].BudgetJPY != 26000 || *got.Categories[2].BudgetJPY != 80000 || got.BudgetJPY != nil {
		t.Fatalf("categories = %+v", got.Categories)
	}
}

func TestCarried(t *testing.T) {
	food, eatout := reportID(t), reportID(t)
	history := []Budget{monthly("2027-01-01", &food, 1000, RolloverNone), monthly("2027-02-01", &food, 1000, RolloverBoth), monthly("2027-02-01", nil, 500, RolloverNone)}
	spent := []BudgetSpending{
		{Month: "2027-01-01", CategoryID: food, SpentJPY: 400}, {Month: "2027-01-01", CategoryID: eatout, ParentID: &food, SpentJPY: 900},
		{Month: "2027-02-01", CategoryID: food, SpentJPY: 600}, {Month: "2027-02-01", CategoryID: reportID(t), PersonalSub: "A", SpentJPY: 250},
		{Month: "2027-03-01", CategoryID: food, SpentJPY: 9999},
	}
	budgets := []Budget{
		monthly("2027-03-01", &food, 1000, RolloverBoth), monthly("2027-03-01", &food, 1000, RolloverNone),
		monthly("2027-03-01", nil, 500, RolloverSurplus), monthly("2027-03-01", nil, 500, RolloverBoth), monthly("2027-02-01", &food, 0, RolloverSurplus),
	}
	if err := FillCarried(budgets, history, spent); err != nil {
		t.Fatal(err)
	}
	// 1월: 1000 - 1300 = -300. 2월: 1000 - 300 - 600 = 100. 전체 예산의 2월: 500 - 850 = -350.
	for i, want := range []int64{100, 0, 0, -350, 0} {
		if budgets[i].CarriedMinor != want {
			t.Errorf("budget %d carried %d, want %d", i, budgets[i].CarriedMinor, want)
		}
	}
	own := monthly("2027-02-01", nil, 1000, RolloverNone)
	own.OwnerSub = ptr("A")
	next := monthly("2027-03-01", nil, 1000, RolloverBoth)
	next.OwnerSub = ptr("A")
	personal := []Budget{next}
	if err := FillCarried(personal, []Budget{own}, spent); err != nil || personal[0].CarriedMinor != 750 {
		t.Fatalf("personal = %+v, %v", personal, err)
	}
}

func TestCheckBudgets(t *testing.T) {
	month, trip, food := domain.Date("2026-12-01"), reportID(t), reportID(t)
	won := money.Money{Minor: 500000, Currency: "KRW"}
	in, err := checkBudgets("A", BudgetReplace{Month: &month, CopyToFollowing: true, Budgets: []BudgetInput{{Amount: yen(1)}, {CategoryID: &food, OwnerSub: ptr("A"), Amount: yen(0)}}})
	if err != nil || len(in.Budgets) != 2 || *in.Budgets[0].Rollover != RolloverNone {
		t.Fatalf("budgets = %+v, %v", in, err)
	}
	if months := in.Months(); len(months) != 12 || months[1] != "2027-01-01" || months[11] != "2027-11-01" {
		t.Fatalf("months = %v", months)
	}
	if in, err = checkBudgets("A", BudgetReplace{TripID: &trip, Budgets: []BudgetInput{{Amount: won}, {Amount: yen(0)}}}); err != nil || len(in.Budgets) != 1 {
		t.Fatalf("trip = %+v, %v", in, err)
	}
	for name, in := range map[string]BudgetReplace{
		"대상 없음":     {},
		"대상 둘":      {Month: &month, TripID: &trip},
		"1일이 아님":    {Month: ptr(domain.Date("2026-12-02"))},
		"음수":        {Month: &month, Budgets: []BudgetInput{{Amount: yen(-1)}}},
		"너무 큰 금액":   {Month: &month, Budgets: []BudgetInput{{Amount: yen(maxMinor + 1)}}},
		"없는 통화":     {TripID: &trip, Budgets: []BudgetInput{{Amount: money.Money{Minor: 1, Currency: "CHF"}}}},
		"월 예산의 원화":  {Month: &month, Budgets: []BudgetInput{{Amount: won}}},
		"상대의 개인 예산": {Month: &month, Budgets: []BudgetInput{{OwnerSub: ptr("B"), Amount: yen(1)}}},
		"같은 예산 두 개": {Month: &month, Budgets: []BudgetInput{{Amount: yen(1)}, {Amount: yen(2)}}},
		"없는 이월 방식":  {Month: &month, Budgets: []BudgetInput{{Amount: yen(1), Rollover: ptr(Rollover("all"))}}},
		"형식이 다른 날짜": {Month: ptr(domain.Date("2026-12"))},
	} {
		if _, err := checkBudgets("A", in); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestTripSummary(t *testing.T) {
	id := reportID(t)
	rates := map[string]DatedRate{"KRW": {Currency: "KRW", Date: "2027-01-01", PerJPY: "8"}}
	budgets := []Budget{{Kind: BudgetTrip, Amount: yen(100000)}, {Kind: BudgetTrip, Amount: money.Money{Minor: 80000, Currency: "KRW"}}}
	figures := TripFigures{StartDate: "2027-01-01", EndDate: "2027-01-05", SpentJPY: 35000, SpentBeforeJPY: 30000, SpentTodayJPY: 5000, ReservedJPY: 20000,
		Past: []PastTrip{{Days: 3, SpentJPY: 30000}, {Days: 1, SpentJPY: 5001}}}

	got, err := summarizeTrip(id, "2027-01-02", figures, budgets, rates)
	// (110,000 - 30,000 - 20,000) ÷ 4일 - 5,000 = 10,000엔
	if err != nil || *got.BudgetJPY != 110000 || *got.AllowanceTodayJPY != 10000 || got.DaysLeft != 4 || got.PerDayJPY != 17500 {
		t.Fatalf("trip = %+v, %v", got, err)
	}
	if got.PastTripCount != 2 || *got.PastPerDayJPY != 8750 || len(got.Budgets) != 2 {
		t.Fatalf("past = %+v", got)
	}
	for today, want := range map[domain.Date]struct {
		left   int
		perDay int64
	}{"2026-12-20": {5, 7000}, "2027-01-06": {0, 7000}} {
		if got, err = summarizeTrip(id, today, figures, budgets, rates); err != nil || got.DaysLeft != want.left || got.PerDayJPY != want.perDay || got.AllowanceTodayJPY != nil {
			t.Errorf("%s = %+v, %v", today, got, err)
		}
	}
	// 원화 환율이 없으면 엔 예산만 더한 값을 보여 주지 않는다.
	if got, err = summarizeTrip(id, "2027-01-02", figures, budgets, nil); err != nil || got.BudgetJPY != nil || got.AllowanceTodayJPY != nil || len(got.Budgets) != 2 {
		t.Fatalf("no rate = %+v, %v", got, err)
	}
	figures.Past = nil
	if got, err = summarizeTrip(id, "2027-01-02", figures, nil, nil); err != nil || got.PastPerDayJPY != nil || got.BudgetJPY != nil {
		t.Fatalf("first trip = %+v, %v", got, err)
	}
}

func TestBudgetDraft(t *testing.T) {
	trip, past, food, rare := reportID(t), reportID(t), reportID(t), reportID(t)
	got, err := draftBudget(trip, TripDraftFigures{Days: 3, ReservedJPY: 50000, Past: []domain.ID{past}, Daily: map[domain.ID][]int64{
		food: {4000, 5001}, rare: {90000, 0, 0},
	}})
	// 중앙값 4,500.5엔을 반올림하지 않고 3일을 곱한 뒤 한 번만 반올림한다.
	if err != nil || got.TotalJPY != 63502 || len(got.Daily) != 1 || got.Daily[0].SpentJPY != 4501 || got.Daily[0].Count != 2 || len(got.BasedOn) != 1 {
		t.Fatalf("draft = %+v, %v", got, err)
	}
	if got, err = draftBudget(trip, TripDraftFigures{Days: 3, ReservedJPY: 50000}); err != nil || got.TotalJPY != 50000 || got.Daily == nil {
		t.Fatalf("first trip = %+v, %v", got, err)
	}
}

func equalRow(t *testing.T, payer *string, total int64) SettlementRow {
	half := total / 2
	first, second := total-half, half
	if payer != nil && *payer == "B" {
		first, second = second, first
	}
	return SettlementRow{ID: reportID(t), InRange: true, Live: true, Scope: ScopeShared, Paid: []PersonAmount{{UserSub: payer, PaidJPY: total}},
		Shares: []TransactionShare{{UserSub: "A", ShareBps: 5000, OwedJPY: first}, {UserSub: "B", ShareBps: 5000, OwedJPY: second}}}
}

func preview(t *testing.T, rows []SettlementRow) (SettlementPreview, SettlementFigures) {
	t.Helper()
	figures, err := NewSettlementFigures(rows)
	if err != nil {
		t.Fatal(err)
	}
	result, err := previewSettlement("2027-01-01", "2027-01-31", []string{"A", "B"}, figures)
	if err != nil {
		t.Fatal(err)
	}
	return result, figures
}

func settled(t *testing.T, rows []SettlementRow) []SettlementRow {
	t.Helper()
	result := slices.Clone(rows)
	for i := range result {
		shares, err := result[i].SettledShares()
		if err != nil {
			t.Fatal(err)
		}
		bps, owed, net, total := 0, int64(0), int64(0), int64(0)
		for _, share := range shares {
			bps, owed, net = bps+share.ShareBps, owed+share.OwedJPY, net+share.SettledJPY
		}
		for _, paid := range result[i].Paid {
			total += paid.PaidJPY
		}
		// DB의 검사와 같은 조건이다.
		if bps != fullBps || owed != total || net != 0 {
			t.Fatalf("shares = %+v, total %d", shares, total)
		}
		result[i].Shares = shares
	}
	return result
}

func TestSettlement(t *testing.T) {
	a, b := ptr("A"), ptr("B")
	gift := SettlementRow{ID: reportID(t), InRange: true, Live: true, Scope: ScopePersonal, BeneficiarySub: b, Paid: []PersonAmount{{UserSub: a, PaidJPY: 3000}}}
	rows := []SettlementRow{equalRow(t, a, 120000), equalRow(t, b, 80000), gift, equalRow(t, nil, 50000)}
	rows[0].Estimated = true

	got, figures := preview(t, rows)
	if *got.FromSub != "B" || *got.ToSub != "A" || got.AmountJPY != 23000 || got.EstimatedCount != 1 || len(figures.TransactionIDs) != 3 {
		t.Fatalf("settlement = %+v, %d transactions", got, len(figures.TransactionIDs))
	}
	if got.People[0] != (SettlementPerson{UserSub: "A", PaidJPY: 123000, OwedJPY: 100000}) || got.People[1] != (SettlementPerson{UserSub: "B", PaidJPY: 80000, OwedJPY: 103000}) {
		t.Fatalf("people = %+v", got.People)
	}

	// 정산한 거래는 다시 정산하지 않는다.
	done := settled(t, rows)
	if got, figures = preview(t, done); got.AmountJPY != 0 || got.FromSub != nil || len(figures.TransactionIDs) != 0 || got.People[1].AdjustedJPY != 23000 {
		t.Fatalf("again = %+v, %v", got, figures.TransactionIDs)
	}
	// 기간의 일부만 겹쳐도 남은 금액이 어긋나지 않는다.
	if got, _ = preview(t, []SettlementRow{done[0], equalRow(t, b, 1001)}); *got.FromSub != "A" || got.AmountJPY != 500 {
		t.Fatalf("overlap = %+v", got)
	}

	// 다른 기간의 정산한 거래를 고치거나 지우면 차이만 다음 정산에 넣는다.
	edited := done[0]
	edited.InRange, edited.Paid = false, []PersonAmount{{UserSub: a, PaidJPY: 130000}}
	edited.Shares = []TransactionShare{{UserSub: "A", ShareBps: 5000, OwedJPY: 65000, SettledJPY: 60000}, {UserSub: "B", ShareBps: 5000, OwedJPY: 65000, SettledJPY: -60000}}
	if got, figures = preview(t, []SettlementRow{edited}); *got.FromSub != "B" || got.AmountJPY != 5000 || got.People[0].PaidJPY != 0 || len(figures.TransactionIDs) != 1 {
		t.Fatalf("edited = %+v", got)
	}
	moved := edited // 낸 계정을 상대의 계정으로 바꾼 거래
	moved.Paid = []PersonAmount{{UserSub: b, PaidJPY: 130000}}
	if got, _ = preview(t, []SettlementRow{moved}); *got.FromSub != "A" || got.AmountJPY != 125000 {
		t.Fatalf("moved = %+v", got)
	}
	deleted := done[2]
	deleted.Live = false
	if got, _ = preview(t, []SettlementRow{deleted}); *got.FromSub != "A" || got.AmountJPY != 3000 {
		t.Fatalf("deleted = %+v", got)
	}
	if again := settled(t, []SettlementRow{deleted}); again[0].Shares[0].SettledJPY != 0 || again[0].Shares[1].SettledJPY != 0 {
		t.Fatalf("deleted shares = %+v", again[0].Shares)
	}
}

func TestSettlementMixedPayers(t *testing.T) {
	a, b := ptr("A"), ptr("B")
	row := equalRow(t, a, 1001)
	row.Paid = []PersonAmount{{UserSub: a, PaidJPY: 600}, {UserSub: b, PaidJPY: 401}}
	if got, _ := preview(t, []SettlementRow{row}); *got.FromSub != "B" || got.AmountJPY != 99 { // B의 부담액 500 - 401
		t.Fatalf("two payers = %+v", got)
	}
	row.Paid = []PersonAmount{{UserSub: a, PaidJPY: 601}, {PaidJPY: 400}} // 공동 계정에서 낸 400엔은 뺀다
	if got, _ := preview(t, []SettlementRow{row}); *got.FromSub != "B" || got.AmountJPY != 300 || got.People[0].PaidJPY != 601 {
		t.Fatalf("joint account = %+v", got)
	}
	refund := equalRow(t, a, 1000)
	refund.Paid[0].PaidJPY, refund.Shares[0].OwedJPY, refund.Shares[1].OwedJPY = -1000, -500, -500
	if got, _ := preview(t, []SettlementRow{refund}); *got.FromSub != "A" || got.AmountJPY != 500 {
		t.Fatalf("refund = %+v", got)
	}
	missing := equalRow(t, a, 1000)
	missing.Shares = nil
	if _, err := NewSettlementFigures([]SettlementRow{missing}); err == nil {
		t.Fatal("거래의 분담이 없는데 정산함")
	}
}

func TestQuoteRates(t *testing.T) {
	stored := map[string]DatedRate{"KRW": {Currency: "KRW", Date: "2026-12-30", Source: "ecb", PerJPY: "8.2416"}, "USD": {Currency: "USD", Date: "2026-12-31", Source: "ecb", PerJPY: "0.0061746"}}
	got, err := quoteRates(FXQuery{Date: "2027-01-02", Base: "JPY", Quotes: []string{"KRW", "USD", "TWD", "JPY"}}, stored)
	if err != nil || got.Date != "2026-12-30" || got.Rates["KRW"] != "8.2416" || got.Rates["USD"] != "0.0061746" || got.Rates["JPY"] != "1" || len(got.Rates) != 3 {
		t.Fatalf("yen = %+v, %v", got, err)
	}
	got, err = quoteRates(FXQuery{Date: "2027-01-02", Base: "USD", Quotes: []string{"JPY", "KRW"}}, stored)
	if err != nil {
		t.Fatal(err)
	}
	want := new(big.Rat).SetFrac64(1, 61746)
	want.Mul(want, big.NewRat(10000000, 1))
	if got.Rates["JPY"] != want.FloatString(12) || got.Rates["KRW"] != "1334.758526868137" {
		t.Fatalf("dollar = %+v", got)
	}
	if got, err = quoteRates(FXQuery{Date: "2020-01-02", Base: "JPY", Quotes: []string{"KRW"}}, nil); err != nil || got.Date != "2020-01-02" || got.Rates == nil || len(got.Rates) != 0 {
		t.Fatalf("missing = %+v, %v", got, err)
	}
}

// 아래의 가짜 저장소는 부르지 않아야 할 함수를 부르면 nil 인터페이스 때문에 실패한다.
type reportTx struct{}

func (reportTx) WithinTx(ctx context.Context, run func(context.Context) error) error { return run(ctx) }

type reportSettings struct{ SettingsRepo }

func (reportSettings) Settings(context.Context, string) (HouseholdSettings, error) {
	return HouseholdSettings{MonthStartDay: 25}, nil
}
func (reportSettings) Members(context.Context, string) ([]string, error) {
	return []string{"A", "B"}, nil
}

type reportRepo struct {
	BudgetRepo
	SummaryRepo
	SettlementRepo
	period  MonthRange
	budgets []BudgetQuery
	rows    []SettlementRow
	saved   []domain.ID
}

func (r *reportRepo) MonthFigures(_ context.Context, _ string, period MonthRange) (MonthFigures, error) {
	r.period = period
	return MonthFigures{ExpenseJPY: 1000}, nil
}

func (r *reportRepo) Budgets(_ context.Context, _ string, query BudgetQuery) (ports.Page[Budget], error) {
	r.budgets = append(r.budgets, query)
	return ports.Page[Budget]{Items: []Budget{monthly("2026-12-01", nil, 5000, RolloverNone)}}, nil
}
func (r *reportRepo) ReplaceBudgets(context.Context, string, BudgetReplace) error {
	return domain.ErrNotFound
}
func (r *reportRepo) SettlementFigures(context.Context, string, domain.Date, domain.Date) (SettlementFigures, error) {
	return NewSettlementFigures(r.rows)
}

func (r *reportRepo) SaveSettlement(_ context.Context, _ string, value Settlement, ids []domain.ID) (Settlement, error) {
	r.saved = ids
	return value, nil
}

type reportRates struct{ stored map[string]DatedRate }

func (r reportRates) RatesOn(context.Context, domain.Date, []string) (map[string]DatedRate, error) {
	return r.stored, nil
}
func (reportRates) SaveRates(context.Context, []FXRate) error { return errors.New("조회 중 저장") }

type reportProvider struct{ calls *int }

func (p reportProvider) Rates(context.Context, time.Time) ([]FXRate, error) {
	*p.calls++
	return nil, nil
}

func TestReportService(t *testing.T) {
	repo, calls := &reportRepo{rows: []SettlementRow{equalRow(t, ptr("A"), 1000)}}, 0
	s := &Service{Tx: reportTx{}, Settings: reportSettings{}, Budgets: repo, Summaries: repo, Settlements: repo, Rates: reportRates{}, Provider: reportProvider{&calls},
		Now: func() time.Time { return time.Date(2026, 12, 31, 15, 30, 0, 0, time.UTC) }}
	ctx := t.Context()
	// 도쿄는 이미 1월 1일이고, 12월의 기간은 12월 25일부터 1월 24일까지이다.
	summary, err := s.GetSummary(ctx, "A", "2026-12")
	if err != nil || repo.period.Today != "2027-01-01" || repo.period.From != "2026-12-25" || *repo.budgets[0].Month != "2026-12-01" || *summary.RemainingJPY != 4000 {
		t.Fatalf("summary = %+v, %+v, %v", summary, repo.period, err)
	}
	if _, err := s.ReplaceBudgets(ctx, "A", BudgetReplace{TripID: ptr(reportID(t))}); !errors.Is(err, domain.ErrValidation) || errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing trip = %v", err)
	}
	if _, err := s.GetFXRates(ctx, "A", FXQuery{Date: "2020-01-01", Base: "JPY", Quotes: []string{"KRW"}}); err != nil || calls != 0 {
		t.Fatalf("rates = %v, provider calls %d", err, calls)
	}
	for _, query := range []FXQuery{{Date: "2020-01-01", Base: "JPY", Quotes: []string{""}}, {Date: "", Base: "JPY", Quotes: []string{"KRW"}}, {Date: "2020-01-01", Base: "CHF", Quotes: []string{"KRW"}}} {
		if _, err := s.GetFXRates(ctx, "A", query); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%+v = %v", query, err)
		}
	}

	in := SettlementInput{ID: reportID(t), From: "2026-12-01", To: "2026-12-31"}
	value, err := s.CreateSettlement(ctx, "B", in)
	if err != nil || value.FromSub != "B" || value.AmountJPY != 500 || value.TransactionID != nil || len(repo.saved) != 1 {
		t.Fatalf("settlement = %+v, %v", value, err)
	}
	one := in
	one.FromAccountID = ptr(reportID(t))
	reversed := in
	reversed.From, reversed.To = in.To, in.From
	for name, in := range map[string]SettlementInput{"계정 하나": one, "거꾸로 된 기간": reversed} {
		if _, err := s.CreateSettlement(ctx, "B", in); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
	repo.rows = nil
	if _, err := s.CreateSettlement(ctx, "B", in); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("nothing to settle = %v", err)
	}
}
