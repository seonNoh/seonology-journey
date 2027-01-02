// 적립 목표의 적립액 계산.

package ledger

import "fmt"

// AddToGoal은 적립한 뒤의 합계이다. 꺼내는 금액은 음수이고, 모은 금액보다 많이 꺼낼 수 없다.
func AddToGoal(saved, amount int64) (int64, error) {
	if amount == 0 {
		return 0, fmt.Errorf("%w: 적립 금액", ErrValidation)
	}
	total, err := addMinor(saved, amount)
	if err != nil {
		return 0, err
	}
	if total < 0 {
		return 0, fmt.Errorf("%w: 모은 금액보다 많이 꺼낼 수 없습니다", ErrValidation)
	}
	return total, nil
}
