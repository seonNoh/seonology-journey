package ledger

import (
	"context"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
)

// HouseholdToday는 지금 시각으로 구한 가구의 오늘이다.
func HouseholdToday() domain.Date { return dateOf(time.Now().In(homeLocation)) }

// TwoMonthsAgo는 두 달 전 기간의 시작일이다.
func (r MonthRange) TwoMonthsAgo() domain.Date { return addMonths(r.HistoryFrom, 1) }

// NewMonthRange는 월 시작일을 적용한 기간이다. 2026-12의 시작일이 25일이면 12월 25일부터 1월 24일까지이다.
func NewMonthRange(month string, startDay int, today domain.Date) (MonthRange, error) {
	first, err := time.Parse("2006-01", month)
	if err != nil || startDay < 1 || startDay > 28 {
		return MonthRange{}, invalid("월")
	}
	from := dateOf(first.AddDate(0, 0, startDay-1))
	return MonthRange{
		From: from, To: addDays(addMonths(from, 1), -1),
		PreviousFrom: addMonths(from, -1), PreviousTo: addDays(from, -1),
		HistoryFrom: addMonths(from, -3), Today: today,
	}, nil
}

// PlannedService는 월 요약에 남은 정기 지출과 출금 예정을 넣은 UseCases이다. 나머지 기능은 *Service와 같다.
// 정기 지출을 맡은 *Plans가 *Service를 쓰므로 *Service는 Plans를 직접 가질 수 없다.
type PlannedService struct {
	*Service
	Plans UpcomingReader
}

var _ UseCases = PlannedService{}

func (s PlannedService) GetSummary(ctx context.Context, userSub, month string) (LedgerSummary, error) {
	service := *s.Service
	planned := &plannedFigures{SummaryRepo: service.Summaries, plans: s.Plans}
	service.Summaries = planned
	summary, err := service.GetSummary(ctx, userSub, month)
	summary.Upcoming = planned.payments
	return summary, err
}

// plannedFigures는 요청 하나에서만 쓴다.
type plannedFigures struct {
	SummaryRepo
	plans    UpcomingReader
	payments []UpcomingPayment
}

// MonthFigures는 아직 나가지 않은 정기 지출을 결제 전 예약금에 더한다. 지난달이면 더 나갈 돈이 없다.
// 이미 만든 pending 거래는 지출 합계에 들어 있고, 카드 대금과 할부 회차는 산 날의 지출이므로 더하지 않는다.
func (r *plannedFigures) MonthFigures(ctx context.Context, userSub string, period MonthRange) (MonthFigures, error) {
	figures, err := r.SummaryRepo.MonthFigures(ctx, userSub, period)
	if err != nil || period.Today > period.To {
		return figures, err
	}
	items, err := r.plans.Upcoming(ctx, userSub, max(period.From, period.Today), period.To)
	if err != nil {
		return MonthFigures{}, err
	}
	reserved := yen(figures.ReservedJPY)
	for _, item := range items {
		if item.Type == TypeIncome {
			continue
		}
		r.payments = append(r.payments, item.UpcomingPayment)
		if item.Kind != "recurring" || item.Type != TypeExpense || item.TransactionID != nil {
			continue
		}
		if reserved, err = reserved.Add(yen(item.BaseJPY)); err != nil {
			return MonthFigures{}, moneyError(err)
		}
	}
	figures.ReservedJPY = reserved.Minor
	return figures, nil
}

// summarizeMonth는 월 요약을 계산한다. 식은 docs/04.md의 「예산」이다.
//   - 지난달이면 예상은 쓴 돈과 같고 권장액이 없다. 결제하지 않은 예약금도 더 나가지 않는 것으로 본다.
//   - 다음 달이면 지출 속도를 계산하지 않는다.
func summarizeMonth(month string, period MonthRange, figures MonthFigures, budgets []Budget) (LedgerSummary, error) {
	summary := LedgerSummary{
		Month: month, From: period.From, To: period.To,
		IncomeJPY: figures.IncomeJPY, ExpenseJPY: figures.ExpenseJPY,
		FixedJPY: figures.FixedJPY, VariableJPY: figures.VariableJPY, SpentTodayJPY: figures.SpentTodayJPY,
		Days: figures.Days, People: figures.People, ReviewCount: figures.ReviewCount, HiddenCount: figures.HiddenCount,
	}
	whole, categories, err := sharedBudgets(budgets)
	if err != nil {
		return LedgerSummary{}, err
	}
	if summary.BudgetJPY, err = totalJPY(whole, nil); err != nil {
		return LedgerSummary{}, err
	}
	if summary.Categories, err = withBudgets(figures.Categories, categories, nil); err != nil {
		return LedgerSummary{}, err
	}

	days := daysBetween(period.From, period.To) + 1
	day := min(days, daysBetween(period.From, period.Today)+1)
	in := money.BudgetInput{Budget: valueOr(summary.BudgetJPY, 0), Days: days, Day: max(1, day), Fixed: figures.ExpenseJPY}
	if period.Today <= period.To {
		in.FixedLeft = figures.ReservedJPY
	}
	if day >= 1 {
		// 환불이 지출보다 많으면 속도는 0이다.
		in.Variable = max(0, figures.PaceVariableJPY)
		rest, err := yen(figures.ExpenseJPY).Sub(yen(in.Variable))
		if err != nil {
			return LedgerSummary{}, err
		}
		in.Fixed, in.Months = rest.Minor, figures.HistoryMonths
		if median := money.Median(figures.DailyVariable); median != nil && median.Sign() > 0 {
			in.PastDaily = median
		}
	}
	result, err := money.ComputeBudget(in)
	if err != nil {
		return LedgerSummary{}, err
	}
	summary.ForecastJPY = result.Forecast
	if summary.BudgetJPY == nil {
		return summary, nil
	}
	summary.RemainingJPY = &result.Remaining
	if day >= 1 && result.OverDay != nil {
		over := addDays(period.From, *result.OverDay-1)
		summary.OverOn = &over
	}
	if period.Today <= period.To {
		yesterday, err := yen(result.Remaining).Add(yen(figures.SpentTodayJPY))
		if err != nil {
			return LedgerSummary{}, err
		}
		allowance, err := money.AllowanceToday(yesterday.Minor, days, max(1, day))
		if err != nil {
			return LedgerSummary{}, err
		}
		summary.DailyAllowanceJPY = &allowance
	}
	return summary, nil
}

func yen(minor int64) money.Money { return money.Money{Minor: minor, Currency: money.BaseCurrency} }
