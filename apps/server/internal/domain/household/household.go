// Package household는 순자산, 저축률, 엥겔 계수, 월말 잔액의 계산이다. 비율은 유리수로 계산한다.
package household

import (
	"cmp"
	"errors"
	"math/big"
	"slices"
)

// ErrOverflow는 합계가 저장할 수 있는 범위를 벗어난 경우이다. 로그에 남으므로 금액을 넣지 않는다.
var ErrOverflow = errors.New("가계 현황의 금액이 저장할 수 있는 범위를 벗어났습니다")

// UsualMonths는 평소의 식비와 교통비를 구하는 달 수이다.
const UsualMonths = 6

// MaxChanges는 월말 보고에 넣는 분류와 예산 조정안의 수이다.
const MaxChanges = 3

// Flow는 한 달의 수입과 지출이다. 환불은 지출에서 뺀 금액이다.
type Flow struct {
	Income         int64
	Consumption    int64 // 소비지출
	NonConsumption int64 // 세금, 사회보험료, 대출 이자
	Deducted       int64 // 수입에서 빼는 세금과 사회보험료. 월급을 실수령액으로 기록하면 0
	Fixed          int64 // 고정비 분류의 지출. Deducted를 포함하지 않는다
	Food           int64 // 외식을 포함한 식비
	EatOut         int64
	Travel         int64 // 여행에 연결한 지출
	Everyday       int64 // 여행 밖의 식비와 교통비
}

// Ratios는 분모가 0 이하이면 nil이다.
type Ratios struct {
	Disposable int64
	Savings    *big.Rat
	Fixed      *big.Rat
	Engel      *big.Rat
	EngelHome  *big.Rat // 외식을 뺀 값
}

func (f Flow) Ratios() (Ratios, error) {
	disposable, err := Sum(f.Income, -f.Deducted)
	if err != nil {
		return Ratios{}, err
	}
	return Ratios{
		Disposable: disposable,
		Savings:    ratio(difference(disposable, f.Consumption), disposable),
		Fixed:      ratio(big.NewInt(f.Fixed), disposable),
		Engel:      ratio(big.NewInt(f.Food), f.Consumption),
		EngelHome:  ratio(difference(f.Food, f.EatOut), f.Consumption),
	}, nil
}

func ratio(part *big.Int, whole int64) *big.Rat {
	if whole <= 0 {
		return nil
	}
	return new(big.Rat).SetFrac(part, big.NewInt(whole))
}

func difference(a, b int64) *big.Int { return new(big.Int).Sub(big.NewInt(a), big.NewInt(b)) }

// Sum은 합이 저장할 수 있는 범위를 벗어나면 ErrOverflow이다.
func Sum(values ...int64) (int64, error) {
	total := new(big.Int)
	for _, value := range values {
		total.Add(total, big.NewInt(value))
	}
	return toInt(total)
}

func toInt(value *big.Int) (int64, error) {
	if !value.IsInt64() {
		return 0, ErrOverflow
	}
	return value.Int64(), nil
}

// Round는 0에서 먼 쪽으로 반올림한다. 부호만 다른 두 금액의 결과도 부호만 다르다.
func Round(value *big.Rat) (int64, error) {
	twice := new(big.Int).Mul(new(big.Int).Abs(value.Num()), big.NewInt(2))
	twice.Add(twice, value.Denom())
	rounded := twice.Quo(twice, new(big.Int).Mul(value.Denom(), big.NewInt(2)))
	if value.Sign() < 0 {
		rounded.Neg(rounded)
	}
	return toInt(rounded)
}

// ForeignAsset은 외화 자산과 두 달 말의 환율이다. 환율은 외화 1단위의 엔 가격이다.
type ForeignAsset struct {
	Amount   *big.Rat // 통화의 기본 단위. 달러이면 센트가 아니라 달러
	Current  *big.Rat
	Previous *big.Rat
}

// FXEffect는 외화 자산에 두 달 말의 환율 차이를 곱한 금액이다. 모두 더한 뒤 한 번만 반올림한다.
func FXEffect(assets []ForeignAsset) (int64, error) {
	total := new(big.Rat)
	for _, asset := range assets {
		change := new(big.Rat).Sub(asset.Current, asset.Previous)
		total.Add(total, change.Mul(change, asset.Amount))
	}
	return Round(total)
}

// TravelEffect는 여행이 가계에 준 영향이다. 여행 지출에서, 여행을 가서 줄어든 평소의 식비와 교통비를 뺀다.
// usual은 직전 UsualMonths달의 여행 밖 식비와 교통비의 중앙값이다. usual이나 여행 지출이 없으면 nil이다.
// 아직 끝나지 않은 달은 평소의 금액을 지난 날 수만큼만 비교한다. 그러지 않으면 월초에 지출이 크게 줄어든 것으로 계산된다.
func TravelEffect(flow Flow, usual *big.Rat, day, days int) (*int64, error) {
	if flow.Travel == 0 || usual == nil || days < 1 {
		return nil, nil
	}
	effect := new(big.Rat).Mul(usual, big.NewRat(int64(min(day, days)), int64(days)))
	effect.Sub(new(big.Rat).SetInt64(flow.Everyday), effect)
	value, err := Round(effect.Add(effect, new(big.Rat).SetInt64(flow.Travel)))
	return &value, err
}

// CategoryHistory는 분류 하나의 달별 지출이다. Key는 분류의 식별자이다.
type CategoryHistory struct {
	Key      string
	Current  int64
	Previous int64
	LastYear *int64 // 작년 같은 달의 자료가 없으면 nil
}

func (c CategoryHistory) change() *big.Int {
	change := difference(c.Current, c.Previous)
	if c.LastYear != nil {
		if year := difference(c.Current, *c.LastYear); year.CmpAbs(change) > 0 {
			return year
		}
	}
	return change
}

// Increased는 더 크게 바뀐 쪽과 비교했을 때 늘었는지 나타낸다.
func (c CategoryHistory) Increased() bool { return c.change().Sign() > 0 }

// LargestChanges는 지난달이나 작년 같은 달보다 많이 늘거나 준 분류를 변화가 큰 순서로 고른다.
func LargestChanges(rows []CategoryHistory) []CategoryHistory {
	changed := slices.DeleteFunc(slices.Clone(rows), func(row CategoryHistory) bool { return row.change().Sign() == 0 })
	slices.SortFunc(changed, func(a, b CategoryHistory) int {
		return cmp.Or(b.change().CmpAbs(a.change()), cmp.Compare(a.Key, b.Key))
	})
	return changed[:min(MaxChanges, len(changed))]
}

// CategoryBudget은 분류 하나의 예산과 최근 3개월 지출의 중앙값이다.
type CategoryBudget struct {
	Key    string
	Budget int64
	Median *big.Rat
}

// Adjustment는 예산의 조정안이다. Proposed는 최근 3개월의 중앙값이다.
type Adjustment struct {
	Key      string
	Budget   int64
	Proposed int64
}

// Adjustments는 중앙값이 예산과 15% 이상 다른 분류를 차이가 큰 순서로 고른다. 환불이 더 많은 분류는 0으로 본다.
func Adjustments(rows []CategoryBudget) ([]Adjustment, error) {
	var found []Adjustment
	for _, row := range rows {
		median := row.Median
		if median.Sign() < 0 {
			median = new(big.Rat)
		}
		gap := new(big.Rat).Sub(median, new(big.Rat).SetInt64(row.Budget))
		limit := new(big.Rat).Mul(new(big.Rat).SetInt64(row.Budget), big.NewRat(15, 100))
		if gap.Sign() == 0 || gap.Abs(gap).Cmp(limit) < 0 {
			continue
		}
		proposed, err := Round(median)
		if err != nil {
			return nil, err
		}
		found = append(found, Adjustment{Key: row.Key, Budget: row.Budget, Proposed: proposed})
	}
	slices.SortFunc(found, func(a, b Adjustment) int {
		return cmp.Or(difference(b.Proposed, b.Budget).CmpAbs(difference(a.Proposed, a.Budget)), cmp.Compare(a.Key, b.Key))
	})
	return found[:min(MaxChanges, len(found))], nil
}
