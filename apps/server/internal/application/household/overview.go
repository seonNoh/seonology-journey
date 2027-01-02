package household

import (
	"cmp"
	"context"
	"errors"
	"math/big"
	"slices"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	household "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/household"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
)

// UpcomingItem의 Kind이다.
const (
	kindRecurring   = "recurring"
	kindCard        = "card"
	kindInstallment = "installment"
)

// GetOverview는 저장소를 세 번 부른다. 자료 전체, 출금 예정, 적립 목표이다.
func (s *Service) GetOverview(ctx context.Context, userSub, month string) (Overview, error) {
	overview, _, err := s.overview(ctx, userSub, month)
	return overview, err
}

func (s *Service) overview(ctx context.Context, userSub, month string) (Overview, Figures, error) {
	first, err := firstOf(month)
	if err != nil {
		return Overview{}, Figures{}, err
	}
	today := s.today()
	figures, err := s.Repo.Figures(ctx, userSub, first, today)
	if err != nil {
		return Overview{}, Figures{}, err
	}
	period, err := ledger.NewMonthRange(month, figures.MonthStartDay, today)
	if err != nil {
		return Overview{}, Figures{}, err
	}
	if period.From > today {
		return Overview{}, Figures{}, invalid("월")
	}
	var upcoming []ledger.UpcomingItem
	if today <= period.To {
		// 다음 달의 카드 대금도 보여 준다. 이번 달에 쓴 카드 대금은 보통 다음 달에 나간다.
		if upcoming, err = s.Upcoming.Upcoming(ctx, userSub, today, addDays(addMonths(period.From, 2), -1)); err != nil {
			return Overview{}, Figures{}, err
		}
	}
	goals, err := s.Goals.ListGoals(ctx, userSub, ledger.GoalQuery{})
	if err != nil {
		return Overview{}, Figures{}, err
	}
	overview, err := buildOverview(first, period, figures, upcoming)
	overview.Goals = goals.Items
	return overview, figures, calculated(err)
}

func buildOverview(first domain.Date, period ledger.MonthRange, figures Figures, upcoming []ledger.UpcomingItem) (Overview, error) {
	overview := Overview{Month: monthName(first), HiddenAccountCount: figures.HiddenCount}
	flow := figures.Flows[first]
	ratios, err := flow.Ratios()
	if err != nil {
		return Overview{}, err
	}
	overview.DisposableJPY, overview.SavingsRate, overview.FixedRatio = ratios.Disposable, ratios.Savings, ratios.Fixed
	overview.EngelRatio, overview.EngelHomeRatio = ratios.Engel, ratios.EngelHome

	days := daysFrom(period.From, period.To) + 1
	day := min(days, daysFrom(period.From, period.Today)+1)
	if overview.TravelEffectJPY, err = household.TravelEffect(flow, money.Median(usualSpending(first, figures.Flows)), day, days); err != nil {
		return Overview{}, err
	}

	rates, err := pricesOf(figures.Rates)
	if err != nil {
		return Overview{}, err
	}
	worth, err := addBalances(figures.Balances, rates)
	if err != nil {
		return Overview{}, err
	}
	previous := addMonths(first, -1)
	overview.NetWorthJPY = worth.total[first]
	if overview.NetWorthChangeJPY, err = household.Sum(worth.total[first], -worth.total[previous]); err != nil {
		return Overview{}, err
	}
	overview.Assets, overview.Debts = worth.groups(first, previous)
	if overview.FXEffectJPY, err = fxEffect(first, previous, figures.Balances, rates); err != nil {
		return Overview{}, err
	}
	for i := range TrendMonths {
		month := addMonths(first, i+1-TrendMonths)
		flow := figures.Flows[month]
		point := MonthPoint{Month: monthName(month), IncomeJPY: flow.Income, ConsumptionJPY: flow.Consumption,
			NonConsumptionJPY: flow.NonConsumption, TravelJPY: flow.Travel}
		if total, ok := worth.total[month]; ok {
			point.NetWorthJPY = &total
		}
		overview.Trend = append(overview.Trend, point)
	}

	for _, item := range upcoming {
		if item.Kind == kindCard || item.Kind == kindInstallment {
			overview.CardDue = append(overview.CardDue, item.UpcomingPayment)
		}
	}
	overview.MonthEnd, err = monthEnd(first, period, figures, upcoming, worth.cash[first], day, days)
	return overview, err
}

// usualSpending은 직전 6개월의 여행 밖 식비와 교통비이다. 기록을 시작하기 전의 달은 뺀다.
func usualSpending(month domain.Date, flows map[domain.Date]household.Flow) []int64 {
	started := month
	for recorded := range flows {
		started = min(started, recorded)
	}
	var usual []int64
	for before := max(started, addMonths(month, -household.UsualMonths)); before < month; before = addMonths(before, 1) {
		usual = append(usual, flows[before].Everyday)
	}
	return usual
}

// monthEnd는 월말의 현금성 잔액을 예상한다. 지난달이면 그 달 말의 잔액만 있다.
// 이미 만든 거래는 잔액에 들어 있고, 신용카드로 내는 정기 지출은 카드 대금으로 나가므로 세지 않는다.
func monthEnd(month domain.Date, period ledger.MonthRange, figures Figures, upcoming []ledger.UpcomingItem, cash int64, day, days int) (MonthEnd, error) {
	end := MonthEnd{CashJPY: cash}
	if period.Today > period.To {
		return end, nil
	}
	cashAccounts := make(map[domain.ID]bool)
	for _, balance := range figures.Balances {
		if balance.Month == month && slices.Contains(CashKinds, balance.Kind) {
			cashAccounts[balance.AccountID] = true
		}
	}
	var err error
	add := func(target *int64, value int64) {
		if err == nil {
			*target, err = household.Sum(*target, value)
		}
	}
	for _, item := range upcoming {
		if item.DueOn > period.To || item.TransactionID != nil {
			continue
		}
		switch {
		case item.Kind == kindCard || item.Kind == kindInstallment:
			add(&end.CardJPY, item.BaseJPY)
		case item.Kind != kindRecurring || !cashAccounts[item.AccountID]:
		case item.Type == ledger.TypeIncome:
			add(&end.IncomeJPY, item.BaseJPY)
		case item.Type == ledger.TypeExpense, figures.LeavingRules[item.RefID]:
			add(&end.RecurringJPY, item.BaseJPY)
		}
	}
	if err != nil {
		return MonthEnd{}, err
	}
	spent, daily, months, err := pace(period, figures.Paid)
	if err != nil {
		return MonthEnd{}, err
	}
	end.VariableJPY, err = variableLeft(spent, daily, day, days, months)
	return end, err
}

// pace는 이번 달의 변동 지출과 지난 3개월의 하루 지출이다. 지출이 없는 날은 0이고, 첫 지출 전의 날은 넣지 않는다.
func pace(period ledger.MonthRange, paid []ledger.DayAmount) (spent int64, daily []int64, months int, err error) {
	byDay := make(map[domain.Date]int64)
	first := period.From
	for _, row := range paid {
		if row.Date < period.From {
			if byDay[row.Date], err = household.Sum(byDay[row.Date], row.SpentJPY); err != nil {
				return 0, nil, 0, err
			}
			first = min(first, row.Date)
		}
	}
	for day := first; day < period.From; day = addDays(day, 1) {
		daily = append(daily, byDay[day])
	}
	if first <= period.PreviousFrom {
		months = 1
	}
	median := money.Median(daily)
	for _, row := range paid {
		if row.Date >= period.From && !money.IsOneOff(row.SpentJPY, median) {
			if spent, err = household.Sum(spent, row.SpentJPY); err != nil {
				return 0, nil, 0, err
			}
		}
	}
	return spent, daily, months, nil
}

// variableLeft는 기간의 남은 날에 나갈 변동 지출의 예상이다. 지출 속도는 예산의 식과 같다.
func variableLeft(spent int64, daily []int64, day, days, months int) (int64, error) {
	spent = max(0, spent)
	in := money.BudgetInput{Days: days, Day: day, Variable: spent, Months: months}
	if median := money.Median(daily); median != nil && median.Sign() > 0 {
		in.PastDaily = median
	}
	result, err := money.ComputeBudget(in)
	return result.Forecast - spent, err
}

type rateKey struct {
	month    domain.Date
	currency string
}

func pricesOf(rates []MonthRate) (map[rateKey]string, error) {
	prices := make(map[rateKey]string, len(rates))
	for _, rate := range rates {
		price, err := rate.Rate.Price()
		if err != nil {
			return nil, err
		}
		prices[rateKey{rate.Month, rate.Rate.Currency}] = price
	}
	return prices, nil
}

type worth struct {
	total map[domain.Date]int64 // 기록이 없는 달은 없다
	cash  map[domain.Date]int64
	kinds map[domain.Date]map[ledger.AccountKind]int64
}

// addBalances는 계정마다 엔으로 바꿔 더한다. 환율을 고시하지 않는 통화의 계정은 계산할 수 없어 뺀다.
func addBalances(balances []Balance, prices map[rateKey]string) (worth, error) {
	result := worth{total: map[domain.Date]int64{}, cash: map[domain.Date]int64{}, kinds: map[domain.Date]map[ledger.AccountKind]int64{}}
	for _, balance := range balances {
		if !balance.Known {
			continue
		}
		value, err := balanceJPY(balance, prices)
		if errors.Is(err, ledger.ErrRateMissing) {
			continue
		}
		if err != nil {
			return worth{}, err
		}
		month := balance.Month
		if result.total[month], err = household.Sum(result.total[month], value); err != nil {
			return worth{}, err
		}
		if result.kinds[month] == nil {
			result.kinds[month] = map[ledger.AccountKind]int64{}
		}
		if result.kinds[month][balance.Kind], err = household.Sum(result.kinds[month][balance.Kind], value); err != nil {
			return worth{}, err
		}
		if slices.Contains(CashKinds, balance.Kind) {
			if result.cash[month], err = household.Sum(result.cash[month], value); err != nil {
				return worth{}, err
			}
		}
	}
	return result, nil
}

func balanceJPY(balance Balance, prices map[rateKey]string) (int64, error) {
	if balance.Kind == ledger.AccountPoints && balance.PointRate != nil {
		// 쓸 수 없는 포인트의 가치는 0이며 환산 함수는 0을 받지 않는다.
		if rate, ok := new(big.Rat).SetString(*balance.PointRate); ok && rate.Sign() == 0 {
			return 0, nil
		}
		return money.ConvertPointsToJPY(balance.Amount.Minor, *balance.PointRate)
	}
	if balance.Amount.Currency == money.BaseCurrency {
		return balance.Amount.Minor, nil
	}
	price, ok := prices[rateKey{balance.Month, balance.Amount.Currency}]
	if !ok {
		return 0, ledger.ErrRateMissing
	}
	value, err := balance.Amount.ToJPY(price, 0)
	return value.Minor, err
}

func isDebt(kind ledger.AccountKind) bool {
	return kind == ledger.AccountCreditCard || kind == ledger.AccountLoan
}

// groups는 금액이 큰 순서이고, 두 달 모두 0인 종류는 뺀다.
func (w worth) groups(month, previous domain.Date) (assets, debts []AccountGroup) {
	kinds := make(map[ledger.AccountKind]bool)
	for _, values := range []map[ledger.AccountKind]int64{w.kinds[month], w.kinds[previous]} {
		for kind, value := range values {
			kinds[kind] = kinds[kind] || value != 0
		}
	}
	for kind, used := range kinds {
		group := AccountGroup{Kind: kind, AmountJPY: w.kinds[month][kind], PreviousJPY: w.kinds[previous][kind]}
		switch {
		case !used:
		case isDebt(kind):
			group.AmountJPY, group.PreviousJPY = -group.AmountJPY, -group.PreviousJPY
			debts = append(debts, group)
		default:
			assets = append(assets, group)
		}
	}
	for _, groups := range [][]AccountGroup{assets, debts} {
		slices.SortFunc(groups, func(a, b AccountGroup) int {
			return cmp.Or(cmp.Compare(b.AmountJPY, a.AmountJPY), cmp.Compare(a.Kind, b.Kind))
		})
	}
	return assets, debts
}

// fxEffect는 지금 가진 외화 자산의 금액에 두 달 말의 환율 차이를 곱한다. 두 환율이 모두 있는 통화만 계산한다.
func fxEffect(month, previous domain.Date, balances []Balance, prices map[rateKey]string) (int64, error) {
	var assets []household.ForeignAsset
	for _, balance := range balances {
		if balance.Month != month || !balance.Known || isDebt(balance.Kind) || balance.Kind == ledger.AccountPoints {
			continue
		}
		current, now := prices[rateKey{month, balance.Amount.Currency}]
		before, then := prices[rateKey{previous, balance.Amount.Currency}]
		if !now || !then {
			continue
		}
		exponent, err := money.CurrencyExponent(balance.Amount.Currency)
		if err != nil {
			return 0, err
		}
		unit := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(exponent)), nil)
		currentRate, _ := new(big.Rat).SetString(current)
		previousRate, _ := new(big.Rat).SetString(before)
		assets = append(assets, household.ForeignAsset{
			Amount: new(big.Rat).SetFrac(big.NewInt(balance.Amount.Minor), unit), Current: currentRate, Previous: previousRate,
		})
	}
	return household.FXEffect(assets)
}
