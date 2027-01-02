// 카드 마감일과 출금일 계산.

package ledger

import "time"

// CardPeriodEnd는 on에 쓴 금액이 들어가는 마감일이다. 그달에 없는 마감일은 말일이다.
func CardPeriodEnd(on time.Time, closingDay int) time.Time {
	if end := clampedDate(on.Year(), on.Month(), closingDay); !end.Before(on) {
		return end
	}
	return clampedDate(on.Year(), on.Month()+1, closingDay)
}

// CardPeriodStart는 마감일이 end인 이용 기간의 첫날이다.
func CardPeriodStart(end time.Time, closingDay int) time.Time {
	previous := clampedDate(end.Year(), end.Month(), closingDay)
	if !previous.Before(end) {
		previous = clampedDate(end.Year(), end.Month()-1, closingDay)
	}
	return previous.AddDate(0, 0, 1)
}

// CardDueOn은 마감일이 end인 금액의 출금일이다. offset은 마감한 달에서 더할 달 수이다.
// 출금일이 마감일보다 늦지 않으면 그다음 달이다.
func CardDueOn(end time.Time, paymentDay, offset int) time.Time {
	due := clampedDate(end.Year(), end.Month()+time.Month(offset), paymentDay)
	if !due.After(end) {
		due = clampedDate(end.Year(), end.Month()+time.Month(offset)+1, paymentDay)
	}
	return due
}
