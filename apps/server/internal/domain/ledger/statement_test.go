package ledger

import (
	"testing"
	"time"
)

func TestCardPeriod(t *testing.T) {
	for _, sample := range []struct {
		on                 string
		closing, pay, move int
		start, end, due    string
	}{
		{"2027-01-15", 15, 10, 1, "2026-12-16", "2027-01-15", "2027-02-10"},
		{"2027-01-16", 15, 10, 1, "2027-01-16", "2027-02-15", "2027-03-10"},
		{"2027-02-10", 31, 27, 1, "2027-02-01", "2027-02-28", "2027-03-27"},
		{"2028-02-10", 31, 31, 1, "2028-02-01", "2028-02-29", "2028-03-31"},
		{"2027-03-31", 31, 31, 1, "2027-03-01", "2027-03-31", "2027-04-30"}, // 31일 결제일이 4월 30일
		{"2027-12-20", 15, 31, 2, "2027-12-16", "2028-01-15", "2028-03-31"},
		{"2027-01-03", 5, 27, 0, "2026-12-06", "2027-01-05", "2027-01-27"},
		{"2027-01-20", 31, 10, 0, "2027-01-01", "2027-01-31", "2027-02-10"}, // 마감일보다 빠른 결제일은 다음 달
	} {
		end := CardPeriodEnd(day(t, sample.on), sample.closing)
		start, due := CardPeriodStart(end, sample.closing), CardDueOn(end, sample.pay, sample.move)
		if !end.Equal(day(t, sample.end)) || !start.Equal(day(t, sample.start)) || !due.Equal(day(t, sample.due)) {
			t.Errorf("%+v: %s ~ %s, %s", sample, start.Format(time.DateOnly), end.Format(time.DateOnly), due.Format(time.DateOnly))
		}
	}
	// 이용 기간은 빈 날이나 겹치는 날 없이 이어진다.
	for closing := 1; closing <= 31; closing++ {
		for on := day(t, "2027-01-01"); on.Before(day(t, "2028-04-01")); on = on.AddDate(0, 0, 1) {
			end := CardPeriodEnd(on, closing)
			if start := CardPeriodStart(end, closing); on.Before(start) || on.After(end) || !CardPeriodEnd(start.AddDate(0, 0, -1), closing).Equal(start.AddDate(0, 0, -1)) {
				t.Fatalf("마감일 %d, %s: %s ~ %s", closing, on, start, end)
			}
		}
	}
}
