// 정기 지출의 예정일 계산.

package ledger

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Frequency는 RRULE의 FREQ이다.
type Frequency string

const (
	Weekly  Frequency = "WEEKLY"
	Monthly Frequency = "MONTHLY"
	Yearly  Frequency = "YEARLY"
)

const maxInterval = 60

var weekdayCodes = []string{"SU", "MO", "TU", "WE", "TH", "FR", "SA"} // time.Weekday의 순서

// Recurrence는 한 주기에 하루만 있는 반복이다. 날짜는 모두 UTC의 0시이다.
//
// RFC 5545의 BYMONTHDAY=31은 31일이 없는 달을 건너뛰지만 결제일은 그달의 말일로 당긴다.
type Recurrence struct {
	Freq     Frequency
	Interval int
	Weekday  time.Weekday // 매주
	Month    time.Month   // 매년
	Day      int          // 매월, 매년. 1~31
}

// ParseRecurrence는 매주, 매월, 매년과 INTERVAL만 받는다. 요일이나 날짜가 없으면 anchor의 값을 쓴다.
func ParseRecurrence(rule string, anchor time.Time) (Recurrence, error) {
	r := Recurrence{Interval: 1, Weekday: anchor.Weekday(), Month: anchor.Month(), Day: anchor.Day()}
	rule = strings.ToUpper(strings.TrimSpace(rule))
	seen := map[string]bool{}
	for part := range strings.SplitSeq(strings.TrimPrefix(rule, "RRULE:"), ";") {
		key, value, ok := strings.Cut(part, "=")
		if !ok || seen[key] {
			return r, recurrenceError()
		}
		seen[key] = true
		number, err := strconv.Atoi(value)
		switch key {
		case "FREQ":
			r.Freq, err = Frequency(value), nil
		case "INTERVAL":
			r.Interval = number
		case "BYDAY":
			at := slices.Index(weekdayCodes, value)
			if at < 0 {
				return r, recurrenceError()
			}
			r.Weekday, err = time.Weekday(at), nil
		case "BYMONTHDAY":
			if number == -1 { // 말일
				number = 31
			}
			r.Day = number
		case "BYMONTH":
			r.Month = time.Month(number)
		case "WKST":
			err = nil
		default:
			return r, recurrenceError()
		}
		if err != nil {
			return r, recurrenceError()
		}
	}
	allowed := map[Frequency][]string{Weekly: {"BYDAY"}, Monthly: {"BYMONTHDAY"}, Yearly: {"BYMONTH", "BYMONTHDAY"}}[r.Freq]
	for _, key := range []string{"BYDAY", "BYMONTH", "BYMONTHDAY"} {
		if seen[key] && !slices.Contains(allowed, key) {
			return r, recurrenceError()
		}
	}
	if allowed == nil || r.Interval < 1 || r.Interval > maxInterval || r.Day < 1 || r.Day > 31 || r.Month < 1 || r.Month > 12 ||
		r.Freq == Yearly && r.Day > lastDay(2024, r.Month) { // 2월 29일은 윤년이 아니면 28일로 당긴다.
		return r, recurrenceError()
	}
	return r, nil
}

func recurrenceError() error { return fmt.Errorf("%w: 반복 규칙", ErrValidation) }

// String은 저장할 RRULE이다.
func (r Recurrence) String() string {
	rule := "FREQ=" + string(r.Freq)
	if r.Interval > 1 {
		rule += ";INTERVAL=" + strconv.Itoa(r.Interval)
	}
	switch r.Freq {
	case Weekly:
		return rule + ";BYDAY=" + weekdayCodes[r.Weekday]
	case Yearly:
		rule += ";BYMONTH=" + strconv.Itoa(int(r.Month))
	}
	return rule + ";BYMONTHDAY=" + strconv.Itoa(r.Day)
}

// In은 on이 들어 있는 주, 달, 해의 날짜이다. 한 주는 월요일에 시작한다.
func (r Recurrence) In(on time.Time) time.Time { return r.at(on, 0) }

// Next는 on의 주기에서 INTERVAL만큼 뒤의 날짜이다.
func (r Recurrence) Next(on time.Time) time.Time { return r.at(on, r.Interval) }

// First는 from이거나 그 뒤의 가장 빠른 날짜이다.
func (r Recurrence) First(from time.Time) time.Time {
	if on := r.In(from); !on.Before(from) {
		return on
	}
	return r.at(from, 1)
}

// Nearest는 on과 가장 가까운 날짜이다. INTERVAL은 보지 않는다.
func (r Recurrence) Nearest(on time.Time) time.Time {
	best := r.In(on)
	for _, periods := range []int{-1, 1} {
		if other := r.at(on, periods); daysApart(other, on) < daysApart(best, on) {
			best = other
		}
	}
	return best
}

func (r Recurrence) at(on time.Time, periods int) time.Time {
	switch r.Freq {
	case Weekly:
		monday := on.AddDate(0, 0, -mondayIndex(on.Weekday()))
		return monday.AddDate(0, 0, 7*periods+mondayIndex(r.Weekday))
	case Yearly:
		return clampedDate(on.Year()+periods, r.Month, r.Day)
	}
	return clampedDate(on.Year(), on.Month()+time.Month(periods), r.Day)
}

func mondayIndex(day time.Weekday) int { return (int(day) + 6) % 7 }

// clampedDate는 그달에 없는 날짜를 말일로 당긴다. month는 1~12를 벗어나도 된다.
func clampedDate(year int, month time.Month, day int) time.Time {
	first := time.Date(year, month, 1, 0, 0, 0, 0, time.UTC)
	return first.AddDate(0, 0, min(day, lastDay(first.Year(), first.Month()))-1)
}

func lastDay(year int, month time.Month) int {
	return time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

func daysApart(a, b time.Time) int {
	days := int(a.Sub(b) / (24 * time.Hour))
	return max(days, -days)
}

// ShiftWeekend는 토요일과 일요일을 평일로 옮긴다. step이 1이면 뒤, -1이면 앞, 0이면 그대로이다. 공휴일은 보지 않는다.
func ShiftWeekend(on time.Time, step int) time.Time {
	for step != 0 && (on.Weekday() == time.Saturday || on.Weekday() == time.Sunday) {
		on = on.AddDate(0, 0, step)
	}
	return on
}

// Unshift는 ShiftWeekend로 옮긴 날짜의 원래 날짜이다. 규칙에 맞는 날짜가 없으면 on을 그대로 반환한다.
func (r Recurrence) Unshift(on time.Time, step int) time.Time {
	for back := range 3 { // 주말은 이틀이므로 이틀까지만 옮겨진다.
		if day := on.AddDate(0, 0, -step*back); r.In(day).Equal(day) && ShiftWeekend(day, step).Equal(on) {
			return day
		}
	}
	return on
}

// PastPayment는 후보를 찾을 지난 거래이다.
type PastPayment struct {
	On    time.Time
	Minor int64
}

const (
	minOccurrences = 3
	similarBps     = 1000 // 금액의 차이 10%까지 같은 정기 지출로 본다
)

// cadences는 후보로 찾는 주기와 그 사이의 날 수이다. 주말과 말일 때문에 며칠씩 달라진다.
var cadences = []struct {
	freq     Frequency
	interval int
	from, to int
}{
	{Weekly, 1, 6, 8}, {Weekly, 2, 13, 15}, {Monthly, 1, 26, 35}, {Monthly, 2, 56, 66}, {Monthly, 3, 86, 97}, {Monthly, 6, 177, 189}, {Yearly, 1, 358, 372},
}

// FindRecurrence는 한 가게의 거래에서 금액이 비슷하고 간격이 일정한 거래를 찾는다. payments는 최근 거래가 먼저이다.
// 반환하는 번호는 payments의 위치이고 최근 거래가 먼저이다. 3회보다 적거나 이미 끊긴 지출은 찾지 않는다.
func FindRecurrence(payments []PastPayment, today time.Time) (Recurrence, []int, bool) {
	used := make([]bool, len(payments))
	for first := range payments {
		if used[first] || payments[first].Minor <= 0 {
			continue
		}
		var group []int // 같은 가게에서 다른 물건을 산 거래가 섞이지 않게 금액으로 먼저 나눈다.
		for i := first; i < len(payments); i++ {
			if !used[i] && similarAmount(payments[i].Minor, payments[first].Minor) {
				used[i] = true
				group = append(group, i)
			}
		}
		if len(group) < minOccurrences {
			continue
		}
		gap := daysApart(payments[group[0]].On, payments[group[1]].On)
		for _, cadence := range cadences {
			if gap < cadence.from || gap > cadence.to || daysApart(today, payments[group[0]].On) > cadence.to*3/2 {
				continue
			}
			run := []int{group[0]}
			for _, i := range group[1:] {
				if gap := daysApart(payments[run[len(run)-1]].On, payments[i].On); gap < cadence.from || gap > cadence.to {
					break
				}
				run = append(run, i)
			}
			if len(run) >= minOccurrences {
				return fitRecurrence(cadence.freq, cadence.interval, payments, run), run, true
			}
		}
	}
	return Recurrence{}, nil, false
}

func similarAmount(a, b int64) bool {
	// 몫으로 비교해 금액이 커도 넘치지 않는다.
	gap := max(a, b) - min(a, b)
	return gap <= max(a, b)/10000*similarBps+max(a, b)%10000*similarBps/10000
}

// fitRecurrence는 지난 날짜와의 차이가 가장 작은 요일이나 날짜를 고른다. 차이가 같으면 이른 쪽이다.
func fitRecurrence(freq Frequency, interval int, payments []PastPayment, run []int) Recurrence {
	latest := payments[run[0]].On
	best := Recurrence{Freq: freq, Interval: interval, Weekday: latest.Weekday(), Month: latest.Month(), Day: latest.Day()}
	cost := func(r Recurrence) int {
		sum := 0
		for _, i := range run {
			sum += daysApart(r.Nearest(payments[i].On), payments[i].On)
		}
		return sum
	}
	least := -1
	choices := 31
	switch freq {
	case Weekly:
		choices = 7
	case Yearly:
		choices = lastDay(2024, best.Month)
	}
	for choice := range choices {
		next := best
		if freq == Weekly {
			next.Weekday = time.Weekday(choice)
		} else {
			next.Day = choice + 1
		}
		if sum := cost(next); least < 0 || sum < least {
			best, least = next, sum
		}
	}
	return best
}
