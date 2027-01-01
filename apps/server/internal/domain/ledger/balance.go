package ledger

import (
	"cmp"
	"fmt"
	"math/big"
	"slices"
)

const fullShareBps = 10000

// CheckBalance는 엔으로 환산한 계정 금액과 분류 금액의 합이 0인지 검사한다.
// 나간 돈은 음수, 지출 분류는 양수이다. 시작 잔액(opening)은 분류가 없으므로 검사하지 않는다.
func CheckBalance(entriesJPY, splitsJPY []int64) error {
	total := sumMinor(entriesJPY)
	if total.Add(total, sumMinor(splitsJPY)).Sign() != 0 {
		return ErrUnbalanced
	}
	return nil
}

// Allocate는 total을 weights의 비율로 나눈다. 결과의 합은 항상 total이다.
// 나누어떨어지지 않는 금액은 절댓값이 가장 큰 쪽에 더하고, 같으면 앞쪽에 더한다.
func Allocate(total int64, weights []int64) ([]int64, error) {
	if len(weights) == 0 {
		return nil, fmt.Errorf("%w: 나눌 비율", ErrValidation)
	}
	parts := make([]int64, len(weights))
	sum := sumMinor(weights)
	if sum.Sign() == 0 {
		if total != 0 {
			return nil, fmt.Errorf("%w: 나눌 비율", ErrValidation)
		}
		return parts, nil
	}

	largest := 0
	rest := big.NewInt(total)
	for i, weight := range weights {
		// Quo는 0 쪽으로 버리므로 환불을 나눈 결과가 원래 거래의 부호만 바꾼 값이 된다.
		part := new(big.Int).Mul(big.NewInt(total), big.NewInt(weight))
		part.Quo(part, sum)
		value, err := toMinor(part)
		if err != nil {
			return nil, err
		}
		parts[i] = value
		rest.Sub(rest, part)
		if big.NewInt(weight).CmpAbs(big.NewInt(weights[largest])) > 0 {
			largest = i
		}
	}
	value, err := toMinor(rest.Add(rest, big.NewInt(parts[largest])))
	if err != nil {
		return nil, err
	}
	parts[largest] = value
	return parts, nil
}

// CategoryAmount는 분류 하나의 금액이다.
type CategoryAmount struct {
	Category string `json:"category"`
	Minor    int64  `json:"minor"`
}

// SplitByCategory는 품목 금액을 분류별로 더한 뒤 거래 금액에 맞춰 나눈다.
// 전체 할인과 외세를 품목 금액의 비율로 나누는 것과 같으며 반올림은 한 번만 한다.
// 두 분류 이하이고 작은 쪽이 합계의 5% 미만이면 큰 쪽으로 합친다.
func SplitByCategory(items []CategoryAmount, total int64) ([]CategoryAmount, error) {
	sums := make(map[string]*big.Int)
	for _, item := range items {
		if item.Category == "" {
			return nil, fmt.Errorf("%w: 분류", ErrValidation)
		}
		if sums[item.Category] == nil {
			sums[item.Category] = new(big.Int)
		}
		sums[item.Category].Add(sums[item.Category], big.NewInt(item.Minor))
	}

	splits := make([]CategoryAmount, 0, len(sums))
	for category, sum := range sums {
		minor, err := toMinor(sum)
		if err != nil {
			return nil, err
		}
		splits = append(splits, CategoryAmount{Category: category, Minor: minor})
	}
	// 맵의 순서가 결과에 영향을 주지 않도록 금액이 큰 순서, 분류 코드 순서로 고정한다.
	slices.SortFunc(splits, func(a, b CategoryAmount) int {
		return cmp.Or(
			big.NewInt(b.Minor).CmpAbs(big.NewInt(a.Minor)),
			cmp.Compare(a.Category, b.Category),
		)
	})

	weights := make([]int64, len(splits))
	for i, split := range splits {
		weights[i] = split.Minor
	}
	parts, err := Allocate(total, weights)
	if err != nil {
		return nil, err
	}
	for i := range splits {
		splits[i].Minor = parts[i]
	}

	if len(splits) == 2 && underFivePercent(splits[1].Minor, total) {
		return []CategoryAmount{{Category: splits[0].Category, Minor: total}}, nil
	}
	return slices.DeleteFunc(splits, func(split CategoryAmount) bool {
		return split.Minor == 0 && split.Category != splits[0].Category
	}), nil
}

func underFivePercent(part, total int64) bool {
	scaled := new(big.Int).Mul(big.NewInt(part), big.NewInt(20))
	return part == 0 || scaled.CmpAbs(big.NewInt(total)) < 0
}

// ShareMode는 household_settings.share_mode의 값이다.
type ShareMode string

const (
	ShareEqual  ShareMode = "equal"
	ShareIncome ShareMode = "income"
	ShareCustom ShareMode = "custom"
)

// ResolveShareBps는 분담 방식을 사람별 비율로 바꾼다. 합은 항상 10000이다.
// income은 확정한 최근 3개월 실수입, custom은 직접 지정한 비율이다.
func ResolveShareBps(mode ShareMode, users []string, income map[string]int64, custom map[string]int) (map[string]int, error) {
	users = slices.Sorted(slices.Values(users))
	if len(users) == 0 || users[0] == "" || len(slices.Compact(slices.Clone(users))) != len(users) {
		return nil, fmt.Errorf("%w: 분담할 사람", ErrValidation)
	}

	weights := make([]int64, len(users))
	for i, user := range users {
		switch mode {
		case ShareEqual:
			weights[i] = 1
		case ShareIncome:
			weights[i] = income[user]
		case ShareCustom:
			share, ok := custom[user]
			if !ok {
				return nil, fmt.Errorf("%w: 분담할 사람", ErrValidation)
			}
			weights[i] = int64(share)
		default:
			return nil, fmt.Errorf("%w: 분담 방식", ErrValidation)
		}
		if weights[i] < 0 {
			return nil, fmt.Errorf("%w: 분담 비율", ErrValidation)
		}
	}
	if mode == ShareCustom && (len(custom) != len(users) || sumMinor(weights).Cmp(big.NewInt(fullShareBps)) != 0) {
		return nil, fmt.Errorf("%w: 분담 비율", ErrValidation)
	}

	parts, err := Allocate(fullShareBps, weights)
	if err != nil {
		return nil, err
	}
	bps := make(map[string]int, len(users))
	for i, user := range users {
		bps[user] = int(parts[i])
	}
	return bps, nil
}

// ComputeShares는 거래 금액을 비율대로 나눈다. 나누어떨어지지 않는 금액은 낸 사람이 부담한다.
// 환불처럼 음수인 금액은 같은 금액의 지출과 부호만 다르다.
func ComputeShares(total int64, bps map[string]int, payer string) (map[string]int64, error) {
	if _, ok := bps[payer]; !ok {
		return nil, fmt.Errorf("%w: 낸 사람", ErrValidation)
	}
	owed := make(map[string]int64, len(bps))
	rest := big.NewInt(total)
	sum := 0
	for user, share := range bps {
		if share < 0 || share > fullShareBps {
			return nil, fmt.Errorf("%w: 분담 비율", ErrValidation)
		}
		sum += share
		part := new(big.Int).Mul(big.NewInt(total), big.NewInt(int64(share)))
		part.Quo(part, big.NewInt(fullShareBps))
		owed[user] = part.Int64()
		rest.Sub(rest, part)
	}
	if sum != fullShareBps {
		return nil, fmt.Errorf("%w: 분담 비율의 합", ErrValidation)
	}
	owed[payer] += rest.Int64()
	return owed, nil
}

// SharedExpense는 개인 계정에서 나간 공동 지출이다. 공동 계정에서 나간 지출은 넣지 않는다.
// Owed에는 거래를 저장할 때 남긴 부담액을 넣는다. 설정을 바꿔도 지난 거래는 바뀌지 않는다.
type SharedExpense struct {
	Payer string
	Total int64
	Owed  map[string]int64
}

// PersonalExpense는 한 사람이 대신 낸 상대의 개인 지출이다.
type PersonalExpense struct {
	Payer       string
	Beneficiary string
	Total       int64
}

// SettlementTransfer는 이미 보낸 정산이다.
type SettlementTransfer struct {
	From   string
	To     string
	Amount int64
}

// SettlementPerson의 Net은 Paid - Owed + Adjusted이다. 양수이면 그만큼 받는다.
type SettlementPerson struct {
	Paid     int64
	Owed     int64
	Adjusted int64 // 보낸 정산 - 받은 정산
	Net      int64
}

// Settlement의 From이 To에게 Amount를 보낸다. 보낼 돈이 없으면 From과 To가 비어 있다.
type Settlement struct {
	People map[string]SettlementPerson
	From   string
	To     string
	Amount int64
}

// ComputeSettlement는 두 사람의 차액을 구한다.
func ComputeSettlement(shared []SharedExpense, personal []PersonalExpense, transfers []SettlementTransfer) (Settlement, error) {
	type sums struct{ paid, owed, adjusted big.Int }
	people := make(map[string]*sums)
	person := func(user string) *sums {
		if people[user] == nil {
			people[user] = new(sums)
		}
		return people[user]
	}

	for _, expense := range shared {
		owed := new(big.Int)
		for user, amount := range expense.Owed {
			person(user).owed.Add(&person(user).owed, big.NewInt(amount))
			owed.Add(owed, big.NewInt(amount))
		}
		if owed.Cmp(big.NewInt(expense.Total)) != 0 {
			return Settlement{}, fmt.Errorf("%w: 부담액의 합", ErrValidation)
		}
		person(expense.Payer).paid.Add(&person(expense.Payer).paid, big.NewInt(expense.Total))
	}
	for _, expense := range personal {
		person(expense.Payer).paid.Add(&person(expense.Payer).paid, big.NewInt(expense.Total))
		person(expense.Beneficiary).owed.Add(&person(expense.Beneficiary).owed, big.NewInt(expense.Total))
	}
	for _, transfer := range transfers {
		if transfer.From == transfer.To || transfer.Amount < 0 {
			return Settlement{}, fmt.Errorf("%w: 정산 이체", ErrValidation)
		}
		person(transfer.From).adjusted.Add(&person(transfer.From).adjusted, big.NewInt(transfer.Amount))
		person(transfer.To).adjusted.Sub(&person(transfer.To).adjusted, big.NewInt(transfer.Amount))
	}
	if people[""] != nil || len(people) > 2 {
		return Settlement{}, fmt.Errorf("%w: 정산할 사람", ErrValidation)
	}

	result := Settlement{People: make(map[string]SettlementPerson, len(people))}
	total := new(big.Int)
	for user, sum := range people {
		net := new(big.Int).Sub(&sum.paid, &sum.owed)
		net.Add(net, &sum.adjusted)
		total.Add(total, net)
		for _, value := range []*big.Int{&sum.paid, &sum.owed, &sum.adjusted, net} {
			if _, err := toMinor(value); err != nil {
				return Settlement{}, err
			}
		}
		result.People[user] = SettlementPerson{
			Paid: sum.paid.Int64(), Owed: sum.owed.Int64(), Adjusted: sum.adjusted.Int64(), Net: net.Int64(),
		}
		switch net.Sign() {
		case 1:
			result.To, result.Amount = user, net.Int64()
		case -1:
			result.From = user
		}
	}
	if total.Sign() != 0 {
		return Settlement{}, ErrUnbalanced
	}
	return result, nil
}
