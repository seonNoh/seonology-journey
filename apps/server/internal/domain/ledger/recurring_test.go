package ledger

import (
	"errors"
	"slices"
	"testing"
	"time"
)

func day(t testing.TB, value string) time.Time {
	t.Helper()
	on, err := time.Parse(time.DateOnly, value)
	if err != nil {
		t.Fatal(err)
	}
	return on
}

func recurrence(t testing.TB, rule string) Recurrence {
	t.Helper()
	r, err := ParseRecurrence(rule, day(t, "2027-01-15"))
	if err != nil {
		t.Fatalf("%s: %v", rule, err)
	}
	return r
}

func TestParseRecurrence(t *testing.T) {
	for rule, want := range map[string]string{
		"FREQ=MONTHLY;BYMONTHDAY=27":              "FREQ=MONTHLY;BYMONTHDAY=27",
		"RRULE:FREQ=MONTHLY;INTERVAL=1":           "FREQ=MONTHLY;BYMONTHDAY=15",
		"freq=monthly;interval=2;bymonthday=-1":   "FREQ=MONTHLY;INTERVAL=2;BYMONTHDAY=31",
		"FREQ=WEEKLY":                             "FREQ=WEEKLY;BYDAY=FR",
		"FREQ=WEEKLY;INTERVAL=2;BYDAY=MO;WKST=MO": "FREQ=WEEKLY;INTERVAL=2;BYDAY=MO",
		"FREQ=YEARLY;BYMONTH=2;BYMONTHDAY=29":     "FREQ=YEARLY;BYMONTH=2;BYMONTHDAY=29",
		"FREQ=YEARLY":                             "FREQ=YEARLY;BYMONTH=1;BYMONTHDAY=15",
	} {
		if got := recurrence(t, rule).String(); got != want {
			t.Errorf("%s = %s, want %s", rule, got, want)
		}
		if again := recurrence(t, want).String(); again != want {
			t.Errorf("다시 읽은 %s = %s", want, again)
		}
	}
	for _, rule := range []string{"", "MONTHLY", "FREQ=DAILY", "FREQ=MONTHLY;COUNT=3", "FREQ=MONTHLY;UNTIL=20270101T000000Z", "FREQ=MONTHLY;BYMONTHDAY=32",
		"FREQ=MONTHLY;BYMONTHDAY=0", "FREQ=MONTHLY;BYMONTHDAY=-2", "FREQ=MONTHLY;BYMONTHDAY=1,15", "FREQ=MONTHLY;BYDAY=MO", "FREQ=WEEKLY;BYDAY=MO,TU",
		"FREQ=WEEKLY;BYDAY=1MO", "FREQ=WEEKLY;BYMONTHDAY=1", "FREQ=YEARLY;BYMONTH=13;BYMONTHDAY=1", "FREQ=YEARLY;BYMONTH=4;BYMONTHDAY=31",
		"FREQ=MONTHLY;INTERVAL=0", "FREQ=MONTHLY;INTERVAL=61", "FREQ=MONTHLY;INTERVAL=a", "FREQ=MONTHLY;FREQ=WEEKLY", "INTERVAL=2"} {
		if _, err := ParseRecurrence(rule, day(t, "2027-01-15")); !errors.Is(err, ErrValidation) {
			t.Errorf("%q: %v", rule, err)
		}
	}
}

// 31일 결제일은 평년과 윤년의 2월, 30일까지인 달에서 말일이 되고 다음 달에는 31일로 돌아온다.
func TestRecurrenceNext(t *testing.T) {
	for _, sample := range []struct {
		rule, from string
		want       []string
	}{
		{"FREQ=MONTHLY;BYMONTHDAY=31", "2027-01-31", []string{"2027-02-28", "2027-03-31", "2027-04-30", "2027-05-31", "2027-06-30", "2027-07-31",
			"2027-08-31", "2027-09-30", "2027-10-31", "2027-11-30", "2027-12-31", "2028-01-31", "2028-02-29", "2028-03-31"}},
		{"FREQ=MONTHLY;BYMONTHDAY=30", "2027-01-30", []string{"2027-02-28", "2027-03-30"}},
		{"FREQ=MONTHLY;INTERVAL=3;BYMONTHDAY=31", "2026-11-30", []string{"2027-02-28", "2027-05-31", "2027-08-31"}},
		{"FREQ=WEEKLY;BYDAY=SU", "2026-12-27", []string{"2027-01-03", "2027-01-10"}},
		{"FREQ=WEEKLY;INTERVAL=2;BYDAY=MO", "2026-12-28", []string{"2027-01-11", "2027-01-25"}},
		{"FREQ=YEARLY;BYMONTH=2;BYMONTHDAY=29", "2027-02-28", []string{"2028-02-29", "2029-02-28"}},
		{"FREQ=YEARLY;INTERVAL=2;BYMONTH=12;BYMONTHDAY=31", "2026-12-31", []string{"2028-12-31"}},
	} {
		r, on := recurrence(t, sample.rule), day(t, sample.from)
		for _, want := range sample.want {
			if on = r.Next(on); !on.Equal(day(t, want)) {
				t.Errorf("%s: %s, want %s", sample.rule, on.Format(time.DateOnly), want)
			}
		}
	}
}

func TestRecurrenceFirst(t *testing.T) {
	for _, sample := range [][3]string{
		{"FREQ=MONTHLY;BYMONTHDAY=27", "2027-01-27", "2027-01-27"}, {"FREQ=MONTHLY;BYMONTHDAY=27", "2027-01-28", "2027-02-27"},
		{"FREQ=MONTHLY;BYMONTHDAY=31", "2027-02-28", "2027-02-28"}, {"FREQ=MONTHLY;INTERVAL=6;BYMONTHDAY=1", "2027-12-02", "2028-01-01"},
		{"FREQ=WEEKLY;BYDAY=MO", "2027-01-03", "2027-01-04"}, {"FREQ=YEARLY;BYMONTH=3;BYMONTHDAY=1", "2027-03-02", "2028-03-01"},
	} {
		if got := recurrence(t, sample[0]).First(day(t, sample[1])); !got.Equal(day(t, sample[2])) {
			t.Errorf("%v: %s", sample, got.Format(time.DateOnly))
		}
	}
}

func TestShiftWeekend(t *testing.T) {
	for _, sample := range []struct {
		on, next, previous string
	}{
		{"2027-02-27", "2027-03-01", "2027-02-26"}, // 토요일. 다음 달로 넘어간다
		{"2027-02-28", "2027-03-01", "2027-02-26"}, // 일요일
		{"2027-03-01", "2027-03-01", "2027-03-01"}, // 월요일
		{"2027-01-01", "2027-01-01", "2027-01-01"}, // 공휴일이지만 금요일
	} {
		on := day(t, sample.on)
		if next, previous := ShiftWeekend(on, 1), ShiftWeekend(on, -1); !next.Equal(day(t, sample.next)) || !previous.Equal(day(t, sample.previous)) || !ShiftWeekend(on, 0).Equal(on) {
			t.Errorf("%s: %v %v", sample.on, next, previous)
		}
	}
	// 옮긴 날짜에서 다음 회차를 계산해도 달을 건너뛰지 않는다.
	for _, rule := range []string{"FREQ=MONTHLY;BYMONTHDAY=31", "FREQ=MONTHLY;BYMONTHDAY=1", "FREQ=WEEKLY;BYDAY=SA", "FREQ=WEEKLY;BYDAY=SU", "FREQ=YEARLY;BYMONTH=2;BYMONTHDAY=29"} {
		r := recurrence(t, rule)
		for _, step := range []int{-1, 0, 1} {
			on := r.First(day(t, "2027-01-01"))
			for range 60 {
				if back := r.Unshift(ShiftWeekend(on, step), step); !back.Equal(on) {
					t.Fatalf("%s %d: %s에서 %s", rule, step, on, back)
				}
				on = r.Next(on)
			}
		}
	}
}

func TestFindRecurrence(t *testing.T) {
	payments := func(minor int64, dates ...string) []PastPayment {
		var list []PastPayment
		for _, date := range dates {
			list = append(list, PastPayment{On: day(t, date), Minor: minor})
		}
		return list
	}
	today := day(t, "2027-01-15")
	mixed := payments(980, "2026-12-27", "2026-11-27", "2026-10-27")
	mixed = append(mixed, PastPayment{On: day(t, "2026-12-29"), Minor: 15000}, PastPayment{On: day(t, "2026-12-10"), Minor: 3200})
	slices.SortFunc(mixed, func(a, b PastPayment) int { return b.On.Compare(a.On) })
	varied := payments(1000, "2026-12-27", "2026-11-27", "2026-10-27")
	varied[1].Minor, varied[2].Minor = 1100, 910
	for name, sample := range map[string]struct {
		in    []PastPayment
		want  string
		count int
	}{
		"매월":           {payments(980, "2026-12-28", "2026-11-27", "2026-10-27", "2026-09-28"), "FREQ=MONTHLY;BYMONTHDAY=27", 4},
		"말일":           {payments(980, "2026-12-31", "2026-11-30", "2026-10-31"), "FREQ=MONTHLY;BYMONTHDAY=31", 3},
		"다른 금액이 섞인 가게": {mixed, "FREQ=MONTHLY;BYMONTHDAY=27", 3},
		"비슷한 금액":       {varied, "FREQ=MONTHLY;BYMONTHDAY=27", 3},
		"매주":           {payments(500, "2027-01-11", "2027-01-04", "2026-12-28"), "FREQ=WEEKLY;BYDAY=MO", 3},
		"두 달마다":        {payments(500, "2026-12-10", "2026-10-10", "2026-08-10"), "FREQ=MONTHLY;INTERVAL=2;BYMONTHDAY=10", 3},
		"매년":           {payments(500, "2026-03-05", "2025-03-05", "2024-03-05"), "FREQ=YEARLY;BYMONTH=3;BYMONTHDAY=5", 3},
		"두 번":          {payments(980, "2026-12-27", "2026-11-27"), "", 0},
		"끊긴 지출":        {payments(980, "2026-10-27", "2026-09-27", "2026-08-27"), "", 0},
		"간격이 다른 지출":    {payments(980, "2027-01-10", "2027-01-07", "2026-12-20", "2026-11-02"), "", 0},
		"다른 금액":        {append(payments(980, "2026-12-27", "2026-11-27"), payments(2000, "2026-10-27")...), "", 0},
		"0엔":           {payments(0, "2026-12-27", "2026-11-27", "2026-10-27"), "", 0},
	} {
		r, run, ok := FindRecurrence(sample.in, today)
		if ok != (sample.want != "") || len(run) != sample.count || ok && r.String() != sample.want {
			t.Errorf("%s: %s %v %v", name, r, run, ok)
		}
	}
	if similarAmount(1_000_000_000_000_000, 800_000_000_000_000) || !similarAmount(1_000_000_000_000_000, 900_000_000_000_000) {
		t.Error("큰 금액의 비교")
	}
}
