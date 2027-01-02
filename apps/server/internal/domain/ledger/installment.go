// 할부 회차의 원금과 수수료 계산.

package ledger

import (
	"fmt"
	"time"
)

const (
	MinInstallments = 2
	MaxInstallments = 60
)

// InstallmentCharge는 할부 한 회차이다.
type InstallmentCharge struct {
	DueOn     time.Time
	Principal int64
	Fee       int64
}

// InstallmentTerms의 PaymentDay는 카드의 결제일이다. FirstDue가 짧은 달의 말일이면 다음 달부터 이 날짜로 돌아간다.
type InstallmentTerms struct {
	Total      int64
	Fee        int64
	Count      int
	FirstDue   time.Time
	PaymentDay *int
}

// SplitInstallment는 원금과 수수료를 회차로 나눈다. 원금의 합은 항상 Total이고 수수료의 합은 항상 Fee이다.
// 나누고 남은 금액은 첫 회차에 더한다. paid는 이미 낸 앞 회차이며 바꾸지 않고, 나머지 금액을 남은 회차로 나눈다.
func SplitInstallment(terms InstallmentTerms, paid []InstallmentCharge) ([]InstallmentCharge, error) {
	if terms.Count < MinInstallments || terms.Count > MaxInstallments || terms.Total <= 0 || terms.Fee < 0 {
		return nil, fmt.Errorf("%w: 할부", ErrValidation)
	}
	principal, fee, left := terms.Total, terms.Fee, terms.Count-len(paid)
	for _, charge := range paid {
		var err error
		if principal, err = subMinor(principal, charge.Principal); err != nil {
			return nil, err
		}
		if fee, err = subMinor(fee, charge.Fee); err != nil {
			return nil, err
		}
	}
	if left < 0 || principal < 0 || fee < 0 || left == 0 && (principal != 0 || fee != 0) {
		return nil, fmt.Errorf("%w: 이미 낸 할부 회차", ErrValidation)
	}
	charges := append(make([]InstallmentCharge, 0, terms.Count), paid...)
	if left == 0 {
		return charges, nil
	}
	weights := make([]int64, left)
	for i := range weights {
		weights[i] = 1
	}
	principals, err := Allocate(principal, weights)
	if err != nil {
		return nil, err
	}
	fees, err := Allocate(fee, weights)
	if err != nil {
		return nil, err
	}
	first := terms.FirstDue
	day := first.Day()
	if terms.PaymentDay != nil && clampedDate(first.Year(), first.Month(), *terms.PaymentDay).Equal(first) {
		day = *terms.PaymentDay
	}
	for i := range left {
		due := clampedDate(first.Year(), first.Month()+time.Month(len(paid)+i), day)
		charges = append(charges, InstallmentCharge{DueOn: due, Principal: principals[i], Fee: fees[i]})
	}
	return charges, nil
}
