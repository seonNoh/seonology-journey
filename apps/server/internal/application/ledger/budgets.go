package ledger

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
)

const (
	carryMonths     = 12 // 이월을 거슬러 계산하는 달 수
	followingMonths = 12 // CopyToFollowing으로 저장하는 달 수. 고른 달을 포함한다
	fullPage        = 100
)

// Months는 예산을 저장할 달이다. 여행 예산이면 nil이다.
func (in BudgetReplace) Months() []domain.Date {
	if in.Month == nil {
		return nil
	}
	count := 1
	if in.CopyToFollowing {
		count = followingMonths
	}
	months := make([]domain.Date, count)
	for i := range months {
		months[i] = addMonths(*in.Month, i)
	}
	return months
}

// checkBudgets는 저장할 예산을 확인하고 기본값을 채운다.
// 월 예산은 엔으로만 받는다. 현지 통화 예산은 여행에서만 쓴다.
func checkBudgets(userSub string, in BudgetReplace) (BudgetReplace, error) {
	if err := checkBudgetTarget(in.Month, in.TripID); err != nil {
		return in, err
	}
	if in.Month == nil && in.TripID == nil {
		return in, invalid("예산의 달 또는 여행")
	}
	type key struct {
		category domain.ID
		owner    string
		currency string
	}
	seen := make(map[key]bool, len(in.Budgets))
	budgets := make([]BudgetInput, 0, len(in.Budgets))
	for _, budget := range in.Budgets {
		if _, err := money.NewMoney(budget.Amount.Minor, budget.Amount.Currency); err != nil || budget.Amount.Minor < 0 || budget.Amount.Minor > maxMinor {
			return in, invalid("예산 금액")
		}
		if in.Month != nil && budget.Amount.Currency != money.BaseCurrency {
			return in, invalid("월 예산의 통화")
		}
		if budget.OwnerSub != nil && *budget.OwnerSub != userSub {
			return in, invalid("개인 예산의 주인")
		}
		rollover := valueOr(budget.Rollover, RolloverNone)
		if !slices.Contains([]Rollover{RolloverNone, RolloverSurplus, RolloverBoth}, rollover) {
			return in, invalid("이월")
		}
		budget.Rollover = &rollover
		k := key{valueOr(budget.CategoryID, domain.ID{}), valueOr(budget.OwnerSub, ""), budget.Amount.Currency}
		if seen[k] {
			return in, invalid("같은 분류의 예산")
		}
		seen[k] = true
		// 여행의 전체 예산 0은 예산을 정하지 않은 것과 같다. trips의 두 칸도 비운다.
		if in.TripID != nil && budget.CategoryID == nil && budget.OwnerSub == nil && budget.Amount.Minor == 0 {
			continue
		}
		budgets = append(budgets, budget)
	}
	in.Budgets = budgets
	return in, nil
}

func checkBudgetTarget(month *domain.Date, tripID *domain.ID) error {
	if month != nil && tripID != nil {
		return invalid("예산의 달 또는 여행")
	}
	if month != nil && (!month.Valid() || dateTime(*month).Day() != 1) {
		return invalid("예산의 달")
	}
	return nil
}

// BudgetSpending은 이월을 계산할 한 달, 한 분류의 지출이다. PersonalSub는 개인 지출의 주인이고 공동 지출이면 비어 있다.
type BudgetSpending struct {
	Month       domain.Date // 예산의 달. 월 시작일을 적용한 값
	CategoryID  domain.ID
	ParentID    *domain.ID
	PersonalSub string
	SpentJPY    int64
}

type budgetKey struct {
	month    domain.Date
	category domain.ID
	owner    string
}

func keyOf(budget Budget) budgetKey {
	return budgetKey{valueOr(budget.Month, ""), valueOr(budget.CategoryID, domain.ID{}), valueOr(budget.OwnerSub, "")}
}

// FillCarried는 월 예산에 지난달에서 넘어온 금액을 채운다. history와 spent에는 최근 12개월의 예산과 지출을 넣는다.
// 이월 방식은 받는 달의 예산이 정한다. 전체 예산은 모든 지출, 분류 예산은 하위 분류를 포함한 지출, 개인 예산은 주인의 개인 지출만 센다.
func FillCarried(budgets, history []Budget, spent []BudgetSpending) error {
	past := make(map[budgetKey]Budget, len(history))
	for _, budget := range history {
		past[keyOf(budget)] = budget
	}
	var carried func(budget Budget, depth int) (money.Money, error)
	carried = func(budget Budget, depth int) (money.Money, error) {
		none := money.Money{Currency: money.BaseCurrency}
		if budget.Kind != BudgetMonthly || budget.Month == nil || budget.Rollover == RolloverNone || depth == 0 {
			return none, nil
		}
		key := keyOf(budget)
		key.month = addMonths(key.month, -1)
		before, ok := past[key]
		if !ok {
			return none, nil
		}
		left, err := carried(before, depth-1)
		if err != nil {
			return none, err
		}
		if left, err = left.Add(before.Amount); err != nil {
			return none, err
		}
		for _, row := range spent {
			if row.Month != key.month || key.owner != "" && row.PersonalSub != key.owner ||
				before.CategoryID != nil && row.CategoryID != key.category && valueOr(row.ParentID, domain.ID{}) != key.category {
				continue
			}
			if left, err = left.Sub(money.Money{Minor: row.SpentJPY, Currency: money.BaseCurrency}); err != nil {
				return none, err
			}
		}
		if budget.Rollover == RolloverSurplus && left.Minor < 0 {
			return none, nil
		}
		return left, nil
	}
	for i := range budgets {
		value, err := carried(budgets[i], carryMonths)
		if err != nil {
			return fmt.Errorf("이월: %w", moneyError(err))
		}
		budgets[i].CarriedMinor = value.Minor
	}
	return nil
}

// sharedBudgets는 공동 예산을 전체 예산과 분류별 예산으로 나눈다. 개인 예산은 요약에 넣지 않는다.
// 이월한 초과분이 배정액보다 크면 0으로 본다.
func sharedBudgets(budgets []Budget) (whole []money.Money, categories map[domain.ID][]money.Money, err error) {
	categories = make(map[domain.ID][]money.Money)
	for _, budget := range budgets {
		if budget.OwnerSub != nil {
			continue
		}
		amount, err := budget.Amount.Add(money.Money{Minor: budget.CarriedMinor, Currency: budget.Amount.Currency})
		if err != nil {
			return nil, nil, err
		}
		amount.Minor = max(0, amount.Minor)
		if budget.CategoryID == nil {
			whole = append(whole, amount)
		} else {
			categories[*budget.CategoryID] = append(categories[*budget.CategoryID], amount)
		}
	}
	return whole, categories, nil
}

// totalJPY는 통화마다 엔으로 바꿔 더한다. 환율이 없는 통화가 있으면 일부만 더하지 않고 nil을 반환한다.
func totalJPY(amounts []money.Money, rates map[string]DatedRate) (*int64, error) {
	if len(amounts) == 0 {
		return nil, nil
	}
	total := money.Money{Currency: money.BaseCurrency}
	for _, amount := range amounts {
		value, err := prices(rates).toJPY(amount, 0)
		if errors.Is(err, ErrRateMissing) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if total, err = total.Add(yen(value)); err != nil {
			return nil, err
		}
	}
	return &total.Minor, nil
}

// withBudgets는 분류별 지출에 예산을 붙이고 지출이 많은 순서로 놓는다. 지출이 없는 예산도 넣는다.
func withBudgets(spent []CategoryAmount, budgets map[domain.ID][]money.Money, rates map[string]DatedRate) ([]CategoryAmount, error) {
	result := slices.Clone(spent)
	index := make(map[domain.ID]int, len(result))
	for i, row := range result {
		index[row.CategoryID] = i
	}
	for category, amounts := range budgets {
		total, err := totalJPY(amounts, rates)
		if err != nil {
			return nil, err
		}
		i, ok := index[category]
		if !ok {
			i = len(result)
			result = append(result, CategoryAmount{CategoryID: category})
		}
		result[i].BudgetJPY = total
	}
	slices.SortFunc(result, func(a, b CategoryAmount) int {
		return cmp.Or(cmp.Compare(b.SpentJPY, a.SpentJPY), cmp.Compare(a.CategoryID.String(), b.CategoryID.String()))
	})
	return result, nil
}

// allBudgets는 한 달이나 한 여행의 예산을 모두 읽는다. 100건까지는 한 번에 끝난다.
func (s *Service) allBudgets(ctx context.Context, userSub string, query BudgetQuery) ([]Budget, error) {
	limit := fullPage
	query.Limit = &limit
	var budgets []Budget
	for {
		page, err := s.Budgets.Budgets(ctx, userSub, query)
		if err != nil {
			return nil, err
		}
		budgets = append(budgets, page.Items...)
		if page.NextCursor == nil {
			return budgets, nil
		}
		query.Cursor = page.NextCursor
	}
}

func dateTime(date domain.Date) time.Time {
	value, _ := time.Parse(time.DateOnly, string(date))
	return value
}

func dateOf(value time.Time) domain.Date { return domain.Date(value.Format(time.DateOnly)) }

func addDays(date domain.Date, days int) domain.Date {
	return dateOf(dateTime(date).AddDate(0, 0, days))
}

// addMonths는 1일부터 28일까지의 날짜에만 쓴다. 그 뒤의 날짜는 다음 달로 넘어갈 수 있다.
func addMonths(date domain.Date, months int) domain.Date {
	return dateOf(dateTime(date).AddDate(0, months, 0))
}

// daysBetween은 두 날짜의 차이이다. 같은 날이면 0이다.
func daysBetween(from, to domain.Date) int {
	return int(dateTime(to).Sub(dateTime(from)) / (24 * time.Hour))
}
