package household

import (
	"errors"
	"math"
	"math/big"
	"testing"
)

func text(value *big.Rat) string {
	if value == nil {
		return "nil"
	}
	return value.RatString()
}

func TestRatios(t *testing.T) {
	for name, sample := range map[string]struct {
		flow                                 Flow
		disposable                           int64
		savings, fixed, engel, engelWithHome string
	}{
		"일반":          {Flow{Income: 350000, Deducted: 50000, Consumption: 200000, Fixed: 90000, Food: 60000, EatOut: 20000}, 300000, "1/3", "3/10", "3/10", "1/5"},
		"적자":          {Flow{Income: 100, Consumption: 150}, 100, "-1/2", "0", "0", "0"},
		"수입 없음":       {Flow{Consumption: 100, Food: 30, Fixed: 10}, 0, "nil", "nil", "3/10", "3/10"},
		"지출 없음":       {Flow{Income: 100}, 100, "1", "0", "nil", "nil"},
		"환불이 더 많음":    {Flow{Income: 100, Consumption: -5, Food: -5}, 100, "21/20", "0", "nil", "nil"},
		"세금이 수입보다 많음": {Flow{Income: 100, Deducted: 200}, -100, "nil", "nil", "nil", "nil"},
		"기록 없음":       {Flow{}, 0, "nil", "nil", "nil", "nil"},
	} {
		got, err := sample.flow.Ratios()
		if err != nil || got.Disposable != sample.disposable || text(got.Savings) != sample.savings || text(got.Fixed) != sample.fixed ||
			text(got.Engel) != sample.engel || text(got.EngelHome) != sample.engelWithHome {
			t.Errorf("%s = %d %s %s %s %s, %v", name, got.Disposable, text(got.Savings), text(got.Fixed), text(got.Engel), text(got.EngelHome), err)
		}
	}
	if _, err := (Flow{Income: math.MinInt64, Deducted: 1}).Ratios(); !errors.Is(err, ErrOverflow) {
		t.Errorf("overflow = %v", err)
	}
}

func TestFXEffect(t *testing.T) {
	rate := func(value string) *big.Rat { result, _ := new(big.Rat).SetString(value); return result }
	dollar := ForeignAsset{Amount: rate("1000.5"), Current: rate("151.5"), Previous: rate("150")}
	won := ForeignAsset{Amount: rate("1000000"), Current: rate("0.10"), Previous: rate("0.11")}
	for _, sample := range []struct {
		assets []ForeignAsset
		want   int64
	}{{nil, 0}, {[]ForeignAsset{dollar}, 1501}, {[]ForeignAsset{won}, -10000}, {[]ForeignAsset{dollar, won}, -8499}} {
		if got, err := FXEffect(sample.assets); err != nil || got != sample.want {
			t.Errorf("effect = %d, want %d, %v", got, sample.want, err)
		}
	}
}

func TestTravelEffect(t *testing.T) {
	flow := Flow{Travel: 120000, Everyday: 45000}
	usual := big.NewRat(59500, 1)
	for name, sample := range map[string]struct {
		flow      Flow
		usual     *big.Rat
		day, days int
		want      *int64
	}{
		"끝난 달":    {flow, usual, 30, 30, ptr(int64(105500))}, // 120,000 - (59,500 - 45,000)
		"진행 중인 달": {flow, usual, 15, 30, ptr(int64(135250))}, // 평소 금액의 절반과 비교
		"여행 없음":   {Flow{Everyday: 45000}, usual, 30, 30, nil},
		"기록 없음":   {flow, nil, 30, 30, nil},
	} {
		got, err := TravelEffect(sample.flow, sample.usual, sample.day, sample.days)
		if err != nil || (got == nil) != (sample.want == nil) || got != nil && *got != *sample.want {
			t.Errorf("%s = %v, %v", name, got, err)
		}
	}
}

func TestLargestChanges(t *testing.T) {
	rows := []CategoryHistory{
		{Key: "a", Current: 100, Previous: 90, LastYear: ptr(int64(600))}, // 작년보다 500 감소
		{Key: "b", Current: 400, Previous: 100, LastYear: ptr(int64(390))},
		{Key: "c", Current: 50, Previous: 50, LastYear: ptr(int64(50))},
		{Key: "d", Current: 0, Previous: 200},
		{Key: "e", Current: 210, Previous: 200},
	}
	got := LargestChanges(rows)
	if len(got) != 3 || got[0].Key != "a" || got[0].Increased() || got[1].Key != "b" || !got[1].Increased() || got[2].Key != "d" || got[2].Increased() {
		t.Errorf("changes = %+v", got)
	}
}

func TestAdjustments(t *testing.T) {
	got, err := Adjustments([]CategoryBudget{
		{Key: "경계 안", Budget: 10000, Median: big.NewRat(11499, 1)},
		{Key: "경계", Budget: 10000, Median: big.NewRat(11500, 1)},
		{Key: "많이 줄어듦", Budget: 50000, Median: big.NewRat(20000, 1)},
		{Key: "예산 0", Budget: 0, Median: big.NewRat(2000, 1)},
		{Key: "환불", Budget: 9000, Median: big.NewRat(-10, 1)},
		{Key: "둘 다 0", Budget: 0, Median: big.NewRat(0, 1)},
	})
	if err != nil || len(got) != 3 || got[0] != (Adjustment{"많이 줄어듦", 50000, 20000}) || got[1] != (Adjustment{"환불", 9000, 0}) || got[2] != (Adjustment{"예산 0", 0, 2000}) {
		t.Errorf("adjustments = %+v, %v", got, err)
	}
	if got, err = Adjustments([]CategoryBudget{{Key: "경계", Budget: 10000, Median: big.NewRat(11500, 1)}}); err != nil || len(got) != 1 || got[0].Proposed != 11500 {
		t.Errorf("15%% = %+v, %v", got, err)
	}
}

func TestRound(t *testing.T) {
	for value, want := range map[string]int64{"1/2": 1, "-1/2": -1, "3/2": 2, "49/100": 0, "-149/100": -1, "7": 7} {
		rat, _ := new(big.Rat).SetString(value)
		if got, err := Round(rat); err != nil || got != want {
			t.Errorf("Round(%s) = %d, %v", value, got, err)
		}
	}
}

func ptr[T any](value T) *T { return &value }
