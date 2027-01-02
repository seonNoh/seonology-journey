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

const (
	statementDaysBefore = 1  // 명세서의 이용일보다 먼저 적힌 거래를 찾는 기간
	statementDaysAfter  = 7  // 명세서의 이용일보다 늦게 적힌 거래를 찾는 기간
	estimatePercent     = 5  // 외화 결제의 추정 금액과 청구액의 차이
	cancelDays          = 60 // 취소 알림의 원래 결제를 찾는 기간
	correctionDays      = 7  // 정정 알림의 원래 결제를 찾는 기간
)

// sameName은 다른 표기여도 같은 가게로 보는 유사도이다.
var sameName = big.NewRat(9, 10)

// StatementPeriod는 명세서의 이용일에 맞는 거래의 기간이다. 둘 다 포함한다.
func StatementPeriod(usedOn time.Time) (from, to time.Time) {
	return usedOn.AddDate(0, 0, -statementDaysBefore), usedOn.AddDate(0, 0, statementDaysAfter)
}

// CancelPeriod는 취소나 정정 알림의 원래 결제를 찾는 기간이다. 정정은 금액이 달라 금액으로 고를 수 없으므로 기간이 짧다.
func CancelPeriod(on time.Time, correction bool) (from, to time.Time) {
	if correction {
		return on.AddDate(0, 0, -correctionDays), on
	}
	return on.AddDate(0, 0, -cancelDays), on
}

// NearEstimate는 청구액이 추정 금액의 5% 이내인지 확인한다. 두 값은 같은 통화이고 부호는 보지 않는다.
func NearEstimate(billed, estimated int64) bool {
	billed, estimated = max(billed, -billed), max(estimated, -estimated)
	gap := new(big.Int).Sub(big.NewInt(billed), big.NewInt(estimated))
	gap.Abs(gap).Mul(gap, big.NewInt(100))
	return gap.Cmp(new(big.Int).Mul(big.NewInt(estimated), big.NewInt(estimatePercent))) <= 0
}

// SameName은 두 이름의 유사도가 같은 가게로 볼 만큼 높은지 확인한다. 이름을 모르면(nil) 거짓이다.
func SameName(similarity *big.Rat) bool { return similarity != nil && similarity.Cmp(sameName) >= 0 }

// PaymentCandidate는 결제와 연결할 후보이다.
type PaymentCandidate struct {
	MatchCandidate
	// Estimated는 금액이 정확히 같지 않은 후보이다. 외화의 추정 금액과 정기 지출의 예정액이 해당한다.
	Estimated bool
	Card      bool // 카드 끝 4자리나 계정이 같다
	Merchant  bool // SameName
}

// DecidePayment는 DecideMatch와 같은 기준으로 고르되, 금액이 추정인 후보는 가게나 카드까지 같을 때만 자동으로 연결한다.
func DecidePayment(candidates []PaymentCandidate, repeated bool) MatchDecision {
	scores := make([]MatchCandidate, len(candidates))
	for i, candidate := range candidates {
		scores[i] = candidate.MatchCandidate
	}
	decision := DecideMatch(scores, repeated)
	if decision.Link == nil {
		return decision
	}
	at := slices.IndexFunc(candidates, func(c PaymentCandidate) bool { return c.ID == decision.Link.ID })
	if linked := candidates[at]; linked.Estimated && !linked.Card && !linked.Merchant {
		return DecideMatch(scores, true)
	}
	return decision
}

// SureCandidate는 점수 대신 조건으로 고르는 후보이다. 취소, 정정, 충전, 이체에 쓴다.
type SureCandidate struct {
	MatchCandidate
	Sure bool
}

// DecideSure는 확실한 후보가 하나일 때만 자동으로 연결한다. 그렇지 않으면 모든 후보를 점수가 높은 순서로 보여 준다.
func DecideSure(candidates []SureCandidate) MatchDecision {
	var sure *MatchCandidate
	count := 0
	all := make([]MatchCandidate, len(candidates))
	for i, candidate := range candidates {
		all[i] = candidate.MatchCandidate
		if candidate.Sure {
			sure = &all[i]
			count++
		}
	}
	if count == 1 {
		return MatchDecision{Link: &MatchCandidate{ID: sure.ID, Score: sure.Score}}
	}
	slices.SortFunc(all, func(a, b MatchCandidate) int {
		return cmp.Or(cmp.Compare(b.Score, a.Score), cmp.Compare(a.ID, b.ID))
	})
	return MatchDecision{Review: all}
}

// SureCancel은 취소나 정정 알림의 원래 결제가 확실한지 정한다. 카드가 다른 후보는 부르기 전에 뺀다.
// 정정은 금액이 달라지므로 카드와 가게가 모두 같아야 한다. 취소는 하나만 같아도 되지만 서로 다른 가게는 인정하지 않는다.
func SureCancel(correction, card bool, nameSimilarity *big.Rat) bool {
	merchant := SameName(nameSimilarity)
	if correction {
		return card && merchant
	}
	return merchant || card && nameSimilarity == nil
}
