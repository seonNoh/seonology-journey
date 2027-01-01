package ledger

import (
	"fmt"
	"math/big"
	"slices"
)

// BudgetInput은 예산 하나의 기간 계산에 쓰는 값이다. 금액은 예산 통화의 최소 단위이다.
type BudgetInput struct {
	Budget    int64    // 배정액 + 이월액
	Days      int      // 기간의 날 수
	Day       int      // 오늘까지 지난 날 수. 첫날이 1
	Variable  int64    // 변동 지출. 일회성 지출과 여행 지출은 제외
	Fixed     int64    // 이미 나간 나머지 지출
	FixedLeft int64    // 아직 나가지 않은 정기 지출과 결제 전 예약금
	PastDaily *big.Rat // 최근 3개월의 하루 변동 지출 중앙값. 없으면 nil
	Months    int      // 자료가 쌓인 달 수
}

type BudgetResult struct {
	Remaining        int64  `json:"remaining"`
	PacePerDay       int64  `json:"pace_per_day"`
	Forecast         int64  `json:"forecast"`
	Over             int64  `json:"over"`
	OverDay          *int   `json:"over_day"`           // 예산을 넘는 날. 넘지 않으면 nil
	AllowanceNextDay *int64 `json:"allowance_next_day"` // 다음 날부터의 하루 권장액. 마지막 날이면 nil
}

// ComputeBudget은 남은 돈, 지출 속도, 기간 말 예상을 구한다.
// 반올림한 속도로 예상을 다시 계산하지 않고, 유리수로 끝까지 계산한 값을 각각 한 번 반올림한다.
func ComputeBudget(in BudgetInput) (BudgetResult, error) {
	if in.Budget < 0 || in.Day < 1 || in.Days < in.Day {
		return BudgetResult{}, fmt.Errorf("%w: 예산 기간", ErrValidation)
	}
	past := in.PastDaily
	if past == nil {
		past = new(big.Rat)
	}

	weight := ratInt(1)
	if in.Months >= 1 {
		weight = big.NewRat(int64(in.Day), int64(in.Days))
	}
	pace := new(big.Rat).Mul(weight, big.NewRat(in.Variable, int64(in.Day)))
	pace.Add(pace, new(big.Rat).Mul(new(big.Rat).Sub(ratInt(1), weight), past))

	committed := sumMinor([]int64{in.Variable, in.Fixed, in.FixedLeft})
	remaining := new(big.Int).Sub(big.NewInt(in.Budget), committed)
	daysLeft := in.Days - in.Day
	forecast := new(big.Rat).Mul(pace, ratInt(int64(daysLeft)))
	forecast.Add(forecast, new(big.Rat).SetInt(committed))
	over := roundHalfUp(new(big.Rat).Sub(forecast, ratInt(in.Budget)))
	if over.Sign() < 0 {
		over.SetInt64(0)
	}

	var result BudgetResult
	for _, field := range []struct {
		target *int64
		value  *big.Int
	}{
		{&result.Remaining, remaining},
		{&result.PacePerDay, roundHalfUp(pace)},
		{&result.Forecast, roundHalfUp(forecast)},
		{&result.Over, over},
	} {
		value, err := toMinor(field.value)
		if err != nil {
			return BudgetResult{}, err
		}
		*field.target = value
	}

	if result.Over > 0 {
		day := in.Day
		if result.Remaining > 0 {
			// 남은 돈이 있는데 초과가 예상되면 속도는 항상 양수이고, 남은 날 안에 바닥난다.
			untilEmpty := ceilRat(new(big.Rat).Quo(new(big.Rat).SetInt(remaining), pace))
			day = min(in.Days, in.Day+int(untilEmpty.Int64()))
		}
		result.OverDay = &day
	}
	if daysLeft > 0 {
		allowance := max(0, result.Remaining) / int64(daysLeft)
		result.AllowanceNextDay = &allowance
	}
	return result, nil
}

// AllowanceToday는 오늘의 하루 권장액이다. remainingYesterday는 어제까지의 지출로 구한 남은 돈이다.
// 오늘 쓴 돈은 빼지 않는다. 화면에서 따로 빼서 보여 준다.
func AllowanceToday(remainingYesterday int64, days, day int) (int64, error) {
	if day < 1 || days < day {
		return 0, fmt.Errorf("%w: 예산 기간", ErrValidation)
	}
	return max(0, remainingYesterday) / int64(days-day+1), nil
}

// TripToday는 여행 중 하루 권장액과 오늘 남은 돈이다. 예산을 넘겼으면 음수이다.
type TripToday struct {
	Allowance int64
	Left      int64
}

// ComputeTripToday는 여행 중 오늘 남은 돈을 구한다.
// spentBefore는 어제까지 쓴 돈이고 daysLeft는 오늘을 포함한다. 오늘 쓴 돈을 spentBefore에 넣으면 두 번 빠진다.
func ComputeTripToday(budget, spentBefore, pendingBooking, spentToday int64, daysLeft int) (TripToday, error) {
	if daysLeft < 1 {
		return TripToday{}, fmt.Errorf("%w: 여행의 남은 날", ErrValidation)
	}
	left := new(big.Int).Sub(big.NewInt(budget), sumMinor([]int64{spentBefore, pendingBooking}))
	allowance, err := toMinor(floorRat(new(big.Rat).SetFrac(left, big.NewInt(int64(daysLeft)))))
	if err != nil {
		return TripToday{}, err
	}
	today, err := subMinor(allowance, spentToday)
	if err != nil {
		return TripToday{}, err
	}
	return TripToday{Allowance: allowance, Left: today}, nil
}

// Median은 중앙값이다. 값이 짝수 개이면 가운데 두 값의 평균이고, 없으면 nil이다.
func Median(values []int64) *big.Rat {
	if len(values) == 0 {
		return nil
	}
	sorted := slices.Sorted(slices.Values(values))
	middle := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return ratInt(sorted[middle])
	}
	return new(big.Rat).SetFrac(sumMinor(sorted[middle-1:middle+1]), big.NewInt(2))
}

// IsOneOff는 평소 변동 지출 중앙값의 10배가 넘는 거래인지 판별한다. 비교할 자료가 없으면 거짓이다.
func IsOneOff(amount int64, median *big.Rat) bool {
	if median == nil || median.Sign() <= 0 {
		return false
	}
	return ratInt(amount).Cmp(new(big.Rat).Mul(median, ratInt(10))) > 0
}

// TripDraft는 여행 예산 초안이다. Daily는 표시용 하루 금액이고 Total은 반올림하지 않은 중앙값으로 계산한다.
type TripDraft struct {
	Reserved int64
	Daily    map[string]int64
	Total    int64
}

// ComputeTripDraft는 확정한 예약 금액에 분류별 하루 중앙값과 여행 날 수를 곱한 금액을 더한다.
// 지난 여행이 없으면 dailyMedians를 비워 예약 금액만 돌려준다.
func ComputeTripDraft(reserved int64, days int, dailyMedians map[string]*big.Rat) (TripDraft, error) {
	if reserved < 0 || days < 1 {
		return TripDraft{}, fmt.Errorf("%w: 여행 예산", ErrValidation)
	}
	draft := TripDraft{Reserved: reserved, Daily: make(map[string]int64, len(dailyMedians))}
	perDay := new(big.Rat)
	for category, median := range dailyMedians {
		if median == nil {
			continue
		}
		perDay.Add(perDay, median)
		daily, err := toMinor(roundHalfUp(median))
		if err != nil {
			return TripDraft{}, err
		}
		draft.Daily[category] = daily
	}
	total := perDay.Mul(perDay, ratInt(int64(days)))
	var err error
	draft.Total, err = toMinor(roundHalfUp(total.Add(total, ratInt(reserved))))
	return draft, err
}
