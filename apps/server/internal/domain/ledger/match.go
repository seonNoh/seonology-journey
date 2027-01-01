package ledger

import (
	"cmp"
	"math/big"
	"slices"
	"time"
)

const (
	autoLinkScore   = 80 // 이 점수 이상이면 자동 연결 대상
	autoLinkMargin  = 15 // 다음 후보와 벌어져야 하는 점수
	reviewScore     = 60 // 이 점수 이상이면 확인함에서 후보로 표시
	repeatedPayment = 10 * time.Minute
)

// MatchScore는 결제와 거래의 연결 점수이다. 금액과 통화가 같은 후보에만 쓴다.
// 카드 끝 4자리가 서로 다른 후보는 점수를 구하기 전에 뺀다.
//
// minutes는 두 시각의 차이이고 모르면 nil, nameSimilarity는 Similarity의 값이고 가게 이름이 없으면 nil이다.
func MatchScore(minutes *int, sameDay, last4 bool, nameSimilarity *big.Rat) int {
	score := 50
	switch {
	case minutes != nil && max(*minutes, -*minutes) <= 5:
		score += 25
	case minutes != nil && max(*minutes, -*minutes) <= 10:
		score += 15
	case sameDay:
		score += 5
	}
	if last4 {
		score += 15
	}
	if nameSimilarity != nil {
		score += int(roundHalfEven(new(big.Rat).Mul(nameSimilarity, ratInt(10))).Int64())
	}
	return score
}

// roundHalfEven은 기준 구현 build_ledger.py의 round와 같다. 연결 점수에만 쓰고 금액에는 쓰지 않는다.
func roundHalfEven(value *big.Rat) *big.Int {
	rounded := roundHalfUp(value)
	half := new(big.Rat).Sub(new(big.Rat).SetInt(rounded), value)
	if half.Cmp(big.NewRat(1, 2)) == 0 && rounded.Bit(0) == 1 {
		rounded.Sub(rounded, big.NewInt(1))
	}
	return rounded
}

// MatchCandidate는 점수를 계산한 후보이다.
type MatchCandidate struct {
	ID    string
	Score int
}

// MatchDecision의 Link는 자동 연결할 후보이고, Review는 확인함에 보여 줄 후보이다.
// 둘 다 비어 있으면 연결하지 않고 따로 둔다.
type MatchDecision struct {
	Link   *MatchCandidate
	Review []MatchCandidate
}

// DecideMatch는 가장 높은 후보를 자동으로 연결할지 정한다.
// repeated는 같은 카드에서 같은 금액이 10분 안에 두 번 나왔는지를 뜻하며, 참이면 자동 연결하지 않는다.
func DecideMatch(candidates []MatchCandidate, repeated bool) MatchDecision {
	sorted := slices.SortedFunc(slices.Values(candidates), func(a, b MatchCandidate) int {
		return cmp.Or(cmp.Compare(b.Score, a.Score), cmp.Compare(a.ID, b.ID))
	})
	if len(sorted) == 0 {
		return MatchDecision{}
	}
	clear := len(sorted) == 1 || sorted[0].Score-sorted[1].Score >= autoLinkMargin
	if sorted[0].Score >= autoLinkScore && clear && !repeated {
		return MatchDecision{Link: &sorted[0]}
	}
	return MatchDecision{Review: slices.DeleteFunc(sorted, func(candidate MatchCandidate) bool {
		return candidate.Score < reviewScore
	})}
}

// HasRepeatedPayment는 같은 카드, 같은 금액의 결제 시각 가운데 10분 이내의 두 건이 있는지 확인한다.
func HasRepeatedPayment(times []time.Time) bool {
	sorted := slices.SortedFunc(slices.Values(times), time.Time.Compare)
	for i := 1; i < len(sorted); i++ {
		if sorted[i].Sub(sorted[i-1]) <= repeatedPayment {
			return true
		}
	}
	return false
}
