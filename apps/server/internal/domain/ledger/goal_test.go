package ledger

import (
	"errors"
	"math"
	"testing"
)

func TestAddToGoal(t *testing.T) {
	for _, sample := range [][3]int64{{0, 5000, 5000}, {5000, -5000, 0}, {5000, -2000, 3000}} {
		if got, err := AddToGoal(sample[0], sample[1]); err != nil || got != sample[2] {
			t.Errorf("%v: %d %v", sample, got, err)
		}
	}
	for _, sample := range [][2]int64{{5000, 0}, {5000, -5001}} {
		if _, err := AddToGoal(sample[0], sample[1]); !errors.Is(err, ErrValidation) {
			t.Errorf("%v: %v", sample, err)
		}
	}
	if _, err := AddToGoal(math.MaxInt64, 1); !errors.Is(err, ErrOverflow) {
		t.Error("넘친 금액을 거절하지 않음")
	}
}
