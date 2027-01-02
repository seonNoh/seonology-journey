package http

import (
	"context"
	"math/big"

	"github.com/oapi-codegen/nullable"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/household"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
)

// GetHouseholdOverview는 GET /api/v1/household/overview이다.
func (a *API) GetHouseholdOverview(ctx context.Context, req gen.GetHouseholdOverviewRequestObject) (gen.GetHouseholdOverviewResponseObject, error) {
	value, err := a.Household.GetOverview(ctx, sub(ctx), req.Params.Month)
	if err != nil {
		return nil, err
	}
	return gen.GetHouseholdOverview200JSONResponse(overviewModel(value)), nil
}

// GetMonthlyReport는 GET /api/v1/household/reports/{month}이다.
func (a *API) GetMonthlyReport(ctx context.Context, req gen.GetMonthlyReportRequestObject) (gen.GetMonthlyReportResponseObject, error) {
	value, err := a.Household.GetReport(ctx, sub(ctx), req.Month)
	if err != nil {
		return nil, err
	}
	return gen.GetMonthlyReport200JSONResponse{
		Month: value.Month, Overview: overviewModel(value.Overview), Summary: ledgerSummaryModel(value.Summary),
		Highlights: mapItems(value.Highlights, func(item household.Highlight) gen.ReportHighlight {
			return gen.ReportHighlight{Code: item.Code, Params: item.Params}
		}),
		Proposals: mapItems(value.Proposals, func(item household.Proposal) gen.BudgetProposal {
			return gen.BudgetProposal{CategoryId: gen.ID(item.CategoryID), CurrentMinorJpy: item.CurrentJPY, ProposedMinorJpy: item.ProposedJPY, Reason: item.Reason}
		}),
	}, nil
}

// GetWeeklySummary는 GET /api/v1/household/weeks/{date}이다.
func (a *API) GetWeeklySummary(ctx context.Context, req gen.GetWeeklySummaryRequestObject) (gen.GetWeeklySummaryResponseObject, error) {
	value, err := a.Household.GetWeek(ctx, sub(ctx), dateInput(req.Date))
	if err != nil {
		return nil, err
	}
	return gen.GetWeeklySummary200JSONResponse{
		From: dateModel(value.From), To: dateModel(value.To), ExpenseMinorJpy: value.ExpenseJPY, PreviousMinorJpy: value.PreviousJPY,
		Categories: mapItems(value.Categories, categoryAmountModel), Days: mapItems(value.Days, dayAmountModel),
		Upcoming: mapItems(value.Upcoming, upcomingPaymentModel), ReviewCount: int32(value.ReviewCount), HiddenCount: int32(value.HiddenCount),
	}, nil
}

// GetHouseholdBenchmarks는 GET /api/v1/household/benchmarks/{source}이다. 통계마다 따로 503을 반환한다.
func (a *API) GetHouseholdBenchmarks(ctx context.Context, req gen.GetHouseholdBenchmarksRequestObject) (gen.GetHouseholdBenchmarksResponseObject, error) {
	values, err := a.Household.GetBenchmarks(ctx, sub(ctx), household.Source(req.Source), req.Params.Month)
	if err != nil {
		return nil, err
	}
	return gen.GetHouseholdBenchmarks200JSONResponse{Source: req.Source, Benchmarks: mapItems(values, func(value household.Benchmark) gen.Benchmark {
		return gen.Benchmark{
			Source: gen.BenchmarkSource(value.Source), Period: value.Period, Household: value.Household, Credit: value.Credit,
			Items: mapItems(value.Items, func(item household.BenchmarkItem) gen.BenchmarkItem {
				return gen.BenchmarkItem{Code: item.Code, NameKo: item.NameKo, NameJa: item.NameJa, AverageMinor: item.AverageMinor,
					OursMinor: item.OursMinor, Currency: gen.CurrencyCode(item.Currency)}
			}),
		}
	})}, nil
}

func overviewModel(value household.Overview) gen.HouseholdOverview {
	return gen.HouseholdOverview{
		Month: value.Month, NetWorthMinorJpy: value.NetWorthJPY, NetWorthChangeMinorJpy: value.NetWorthChangeJPY,
		FxEffectMinorJpy: value.FXEffectJPY, DisposableMinorJpy: value.DisposableJPY, TravelEffectMinorJpy: nullableValue(value.TravelEffectJPY),
		SavingsRate: ratioModel(value.SavingsRate), FixedRatio: ratioModel(value.FixedRatio),
		EngelRatio: ratioModel(value.EngelRatio), EngelHomeRatio: ratioModel(value.EngelHomeRatio),
		Assets: mapItems(value.Assets, accountGroupModel), Debts: mapItems(value.Debts, accountGroupModel),
		CardDue: mapItems(value.CardDue, upcomingPaymentModel), Goals: mapItems(value.Goals, savingsGoalModel),
		MonthEndCashMinorJpy: value.MonthEnd.Total(),
		MonthEnd: gen.MonthEndCash{CashMinorJpy: value.MonthEnd.CashJPY, IncomeMinorJpy: value.MonthEnd.IncomeJPY,
			RecurringMinorJpy: value.MonthEnd.RecurringJPY, CardMinorJpy: value.MonthEnd.CardJPY, VariableMinorJpy: value.MonthEnd.VariableJPY},
		Trend: mapItems(value.Trend, func(point household.MonthPoint) gen.MonthPoint {
			return gen.MonthPoint{Month: point.Month, IncomeMinorJpy: point.IncomeJPY, ConsumptionMinorJpy: point.ConsumptionJPY,
				NonConsumptionMinorJpy: point.NonConsumptionJPY, TravelMinorJpy: point.TravelJPY, NetWorthMinorJpy: nullableValue(point.NetWorthJPY)}
		}),
		Benchmarks: []gen.Benchmark{}, HiddenAccounts: int32(value.HiddenAccountCount),
	}
}

// ratioModel은 유리수를 응답을 만들 때만 실수로 바꾼다.
func ratioModel(value *big.Rat) nullable.Nullable[float64] {
	if value == nil {
		return nullable.NewNullNullable[float64]()
	}
	result, _ := value.Float64()
	return nullable.NewNullableWithValue(result)
}

func accountGroupModel(value household.AccountGroup) gen.AccountGroupAmount {
	return gen.AccountGroupAmount{Kind: gen.AccountKind(value.Kind), AmountMinorJpy: value.AmountJPY, PreviousMinorJpy: value.PreviousJPY}
}

func ledgerSummaryModel(value ledger.LedgerSummary) gen.LedgerSummary {
	return gen.LedgerSummary{
		Month: value.Month, From: dateModel(value.From), To: dateModel(value.To),
		IncomeMinorJpy: value.IncomeJPY, ExpenseMinorJpy: value.ExpenseJPY, FixedMinorJpy: value.FixedJPY, VariableMinorJpy: value.VariableJPY,
		BudgetMinorJpy: nullableValue(value.BudgetJPY), RemainingMinorJpy: nullableValue(value.RemainingJPY),
		DailyAllowanceMinorJpy: nullableValue(value.DailyAllowanceJPY), SpentTodayMinorJpy: value.SpentTodayJPY,
		ForecastMinorJpy: value.ForecastJPY, OverOn: nullableValue(mapPointer(value.OverOn, dateModel)),
		Categories: mapItems(value.Categories, categoryAmountModel), Days: mapItems(value.Days, dayAmountModel),
		People: mapItems(value.People, personAmountModel), Upcoming: mapItems(value.Upcoming, upcomingPaymentModel),
		ReviewCount: int32(value.ReviewCount), HiddenCount: int32(value.HiddenCount),
	}
}
