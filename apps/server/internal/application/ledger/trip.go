package ledger

import (
	"cmp"
	"math/big"
	"slices"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
)

// summarizeTrip은 여행 지출 요약을 계산한다. 하루 평균은 이번 여행과 지난 여행 모두 총액을 날 수로 나눈 값이다.
// 여행 중에는 오늘까지의 날 수로, 출발 전에는 여행 전체의 날 수로 나눈다.
func summarizeTrip(tripID domain.ID, today domain.Date, figures TripFigures, budgets []Budget, rates map[string]DatedRate) (TripLedgerSummary, error) {
	whole, categories, err := sharedBudgets(budgets)
	if err != nil {
		return TripLedgerSummary{}, err
	}
	summary := TripLedgerSummary{
		TripID: tripID, Budgets: whole, Spent: figures.Spent, SpentJPY: figures.SpentJPY, ReservedJPY: figures.ReservedJPY,
		Days: figures.Days, People: figures.People, PastTripCount: len(figures.Past),
	}
	if summary.BudgetJPY, err = totalJPY(whole, rates); err != nil {
		return TripLedgerSummary{}, err
	}
	if summary.Categories, err = withBudgets(figures.Categories, categories, rates); err != nil {
		return TripLedgerSummary{}, err
	}
	if today <= figures.EndDate {
		summary.DaysLeft = daysBetween(max(today, figures.StartDate), figures.EndDate) + 1
	}
	days := daysBetween(figures.StartDate, figures.EndDate) + 1
	elapsed := days
	if figures.StartDate <= today && today <= figures.EndDate {
		elapsed = daysBetween(figures.StartDate, today) + 1
		if summary.BudgetJPY != nil {
			value, err := money.ComputeTripToday(*summary.BudgetJPY, figures.SpentBeforeJPY, figures.ReservedJPY, figures.SpentTodayJPY, summary.DaysLeft)
			if err != nil {
				return TripLedgerSummary{}, err
			}
			summary.AllowanceTodayJPY = &value.Left
		}
	}
	if summary.PerDayJPY, err = average(figures.SpentJPY, elapsed); err != nil {
		return TripLedgerSummary{}, err
	}
	if len(figures.Past) > 0 {
		total, days := yen(0), 0
		for _, past := range figures.Past {
			if total, err = total.Add(yen(past.SpentJPY)); err != nil {
				return TripLedgerSummary{}, err
			}
			days += past.Days
		}
		perDay, err := average(total.Minor, days)
		if err != nil {
			return TripLedgerSummary{}, err
		}
		summary.PastPerDayJPY = &perDay
	}
	return summary, nil
}

// average는 하루 평균이다. 반올림은 한 번만 한다.
func average(total int64, days int) (int64, error) {
	if days < 1 {
		return 0, invalid("여행의 날 수")
	}
	// (2 × 합계 + 날 수) ÷ (2 × 날 수)의 내림은 0.5를 올리는 반올림이다. big.Int.Div는 음수도 작은 쪽으로 내린다.
	value := new(big.Int).Mul(big.NewInt(total), big.NewInt(2))
	value.Add(value, big.NewInt(int64(days)))
	return value.Div(value, big.NewInt(2*int64(days))).Int64(), nil
}

// draftBudget은 확정한 예약 금액에 분류별 하루 중앙값과 여행 날 수를 곱한 금액을 더한다.
// Daily의 SpentJPY는 하루 금액이고 Count는 지난 여행에서 그 분류에 쓴 날 수이다. 근거로 쓴 여행 수는 BasedOn의 길이이다.
func draftBudget(tripID domain.ID, figures TripDraftFigures) (BudgetDraft, error) {
	medians := make(map[string]*big.Rat, len(figures.Daily))
	for category, daily := range figures.Daily {
		// 절반이 넘는 날에 쓰지 않은 분류는 중앙값이 0이라 초안에 넣지 않는다.
		if median := money.Median(daily); median != nil && median.Sign() > 0 {
			medians[category.String()] = median
		}
	}
	draft, err := money.ComputeTripDraft(figures.ReservedJPY, figures.Days, medians)
	if err != nil {
		return BudgetDraft{}, err
	}
	result := BudgetDraft{TripID: tripID, ReservedJPY: draft.Reserved, TotalJPY: draft.Total, BasedOn: figures.Past, Daily: []CategoryAmount{}}
	for category, daily := range figures.Daily {
		amount, ok := draft.Daily[category.String()]
		if !ok {
			continue
		}
		count := 0
		for _, spent := range daily {
			if spent != 0 {
				count++
			}
		}
		result.Daily = append(result.Daily, CategoryAmount{CategoryID: category, SpentJPY: amount, Count: count})
	}
	slices.SortFunc(result.Daily, func(a, b CategoryAmount) int {
		return cmp.Or(cmp.Compare(b.SpentJPY, a.SpentJPY), cmp.Compare(a.CategoryID.String(), b.CategoryID.String()))
	})
	return result, nil
}
