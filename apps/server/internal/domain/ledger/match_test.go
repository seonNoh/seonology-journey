package ledger

import (
	"math/big"
	"slices"
	"testing"
	"time"
)

func matchDay(text string) time.Time {
	value, err := time.Parse(time.DateOnly, text)
	if err != nil {
		panic(err)
	}
	return value
}

func TestMatchPeriods(t *testing.T) {
	for name, test := range map[string]struct {
		period   func(time.Time) (time.Time, time.Time)
		from, to string
	}{
		"명세서": {StatementPeriod, "2026-12-31", "2027-01-08"},
		"취소":  {func(on time.Time) (time.Time, time.Time) { return CancelPeriod(on, false) }, "2026-11-02", "2027-01-01"},
		"정정":  {func(on time.Time) (time.Time, time.Time) { return CancelPeriod(on, true) }, "2026-12-25", "2027-01-01"},
	} {
		if from, to := test.period(matchDay("2027-01-01")); !from.Equal(matchDay(test.from)) || !to.Equal(matchDay(test.to)) {
			t.Errorf("%s: %s부터 %s까지", name, from.Format(time.DateOnly), to.Format(time.DateOnly))
		}
	}
}

func TestNearEstimate(t *testing.T) {
	for _, test := range []struct {
		billed, estimated int64
		want              bool
	}{{105, 100, true}, {106, 100, false}, {95, 100, true}, {94, 100, false}, {-6100, 6038, true}, {0, 0, true}, {1, 0, false},
		{1_000_000_000_000_000, 1_000_000_000_000_000, true}} {
		if got := NearEstimate(test.billed, test.estimated); got != test.want {
			t.Errorf("%d와 %d: %v", test.billed, test.estimated, got)
		}
	}
}

func TestDecidePayment(t *testing.T) {
	one := func(id string, score int, estimated, card, merchant bool) PaymentCandidate {
		return PaymentCandidate{MatchCandidate{id, score}, estimated, card, merchant}
	}
	for name, test := range map[string]struct {
		candidates []PaymentCandidate
		repeated   bool
		link       string
		review     []string
	}{
		"같은 금액":       {[]PaymentCandidate{one("a", 80, false, false, false)}, false, "a", nil},
		"추정, 근거 없음":   {[]PaymentCandidate{one("a", 85, true, false, false)}, false, "", []string{"a"}},
		"추정, 같은 카드":   {[]PaymentCandidate{one("a", 80, true, true, false)}, false, "a", nil},
		"추정, 같은 가게":   {[]PaymentCandidate{one("a", 85, true, false, true)}, false, "a", nil},
		"추정, 낮은 점수":   {[]PaymentCandidate{one("a", 79, true, true, true)}, false, "", []string{"a"}},
		"추정, 반복한 결제":  {[]PaymentCandidate{one("a", 95, true, true, true)}, true, "", []string{"a"}},
		"추정, 가까운 후보":  {[]PaymentCandidate{one("a", 85, true, true, true), one("b", 71, false, false, false)}, false, "", []string{"a", "b"}},
		"추정과 먼 다음 후보": {[]PaymentCandidate{one("b", 55, false, false, false), one("a", 85, true, true, true)}, false, "a", nil},
		"없음":          {nil, false, "", nil},
	} {
		got := DecidePayment(test.candidates, test.repeated)
		checkDecision(t, name, got, test.link, test.review)
	}
}

func checkDecision(t *testing.T, name string, got MatchDecision, link string, review []string) {
	t.Helper()
	linked := ""
	if got.Link != nil {
		linked = got.Link.ID
	}
	var ids []string
	for _, candidate := range got.Review {
		ids = append(ids, candidate.ID)
	}
	if linked != link || !slices.Equal(ids, review) {
		t.Errorf("%s: 연결 %q, 후보 %v", name, linked, ids)
	}
}

func TestDecideSure(t *testing.T) {
	a, b := MatchCandidate{"a", 55}, MatchCandidate{"b", 70}
	checkDecision(t, "하나", DecideSure([]SureCandidate{{a, true}}), "a", nil)
	checkDecision(t, "확실한 하나", DecideSure([]SureCandidate{{b, false}, {a, true}}), "a", nil)
	checkDecision(t, "확실한 둘", DecideSure([]SureCandidate{{a, true}, {b, true}}), "", []string{"b", "a"})
	checkDecision(t, "불확실", DecideSure([]SureCandidate{{a, false}}), "", []string{"a"})
	checkDecision(t, "없음", DecideSure(nil), "", nil)
}

func TestSureCancel(t *testing.T) {
	same, other := big.NewRat(1, 1), big.NewRat(1, 2)
	for _, test := range []struct {
		correction, card bool
		name             *big.Rat
		want             bool
	}{
		{false, true, nil, true}, {false, true, same, true}, {false, true, other, false}, {false, false, same, true}, {false, false, nil, false},
		{true, true, same, true}, {true, true, nil, false}, {true, false, same, false}, {true, true, other, false},
	} {
		if got := SureCancel(test.correction, test.card, test.name); got != test.want {
			t.Errorf("정정 %v, 카드 %v, 이름 %v: %v", test.correction, test.card, test.name, got)
		}
	}
}
