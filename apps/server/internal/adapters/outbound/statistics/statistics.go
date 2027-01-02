// Package statistics는 e-Stat과 KOSIS에서 가계 통계를 받는다.
//
// 두 API 모두 키를 주소에 넣는다. 오류에는 결과 코드만 넣고 주소, 키, 응답 본문은 넣지 않는다.
package statistics

import (
	"fmt"
	"math/big"
	"regexp"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
)

// HouseholdTwo는 2인 가구이다. 연령대의 값은 householdAge로 만든다.
const HouseholdTwo = "two_person"

func invalidResponse(source, reason string) error {
	return fmt.Errorf("%s 응답: %s: %w", source, reason, provider.ErrUnavailable)
}

// amountPattern은 「-」, 「***」처럼 값이 없다는 표시와 지나치게 긴 값을 뺀다.
var amountPattern = regexp.MustCompile(`^-?[0-9]{1,15}(\.[0-9]{1,12})?$`)

func amount(text string) (*big.Rat, bool) {
	if !amountPattern.MatchString(text) {
		return nil, false
	}
	return new(big.Rat).SetString(text)
}

// whole은 반올림한 정수이다. 평균 지출이므로 음수는 0으로 본다.
func whole(value *big.Rat) int64 {
	if value.Sign() <= 0 {
		return 0
	}
	half := new(big.Rat).Add(value, big.NewRat(1, 2))
	return new(big.Int).Quo(half.Num(), half.Denom()).Int64()
}
