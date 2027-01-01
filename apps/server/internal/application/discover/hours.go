package discover

import (
	"slices"
	"strings"
	"time"
)

// openingHours는 OSM opening_hours에서 자주 쓰는 형식만 읽은 것이다.
//
// 요일(Mo-Fr, Tu[1,3]), 달과 날짜(Apr-Oct, Dec 29-Jan 03), 시각(09:00-17:00, 18:00-26:00, 17:00+), 24/7, off를 읽는다.
// 공휴일 달력이 없으므로 PH와 SH만 적힌 규칙은 건너뛴다. 해, 주 번호, 일출, 일몰, 따옴표 설명, ||가 있으면 읽지 않는다.
type openingHours []hoursRule

type hoursRule struct {
	dates  []dateRange
	days   []dayRange
	spans  []span
	off    bool
	follow bool // 쉼표로 이은 규칙. 앞 규칙의 시각을 지우지 않고 더한다
	skip   bool // PH나 SH에만 적용하는 규칙
}

type dateRange struct{ from, to int } // 월*100+일

type dayRange struct {
	from, to time.Weekday
	nth      []int // 그 달의 몇 번째 요일. 음수는 끝에서부터 센다
}

// span은 그날 자정부터의 분이다. 자정을 넘기면 end가 1440보다 크다.
type span struct {
	start, end int
	openEnd    bool // 마감 시각이 정해지지 않음
}

type openState int

const (
	hoursUnknown openState = iota
	hoursClosed
	hoursOpen
)

const minutesPerDay = 24 * 60

var (
	weekdayNames = []string{"su", "mo", "tu", "we", "th", "fr", "sa"}
	monthNames   = []string{"jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec"}
)

// parseHours는 모르는 형식이 하나라도 있으면 거짓을 반환한다.
func parseHours(text string) (openingHours, bool) {
	text = strings.NewReplacer("–", "-", "—", "-", "~", "-").Replace(strings.ToLower(text))
	if strings.Contains(text, "||") {
		return nil, false
	}
	var rules openingHours
	for part := range strings.SplitSeq(text, ";") {
		r := reader{rest: strings.TrimSpace(part)}
		for follow := false; r.rest != ""; follow = true {
			rule, ok := r.rule()
			if !ok {
				return nil, false
			}
			rule.follow = follow
			rules = append(rules, rule)
			if r.space(); r.rest != "" && !r.take(",") {
				return nil, false
			}
			r.space()
		}
	}
	return rules, len(rules) > 0
}

// reader는 앞에서부터 글자를 읽는다. 읽지 못하면 위치를 되돌린다.
type reader struct{ rest string }

func (r *reader) space() { r.rest = strings.TrimLeft(r.rest, " \t\n") }

func (r *reader) take(prefix string) bool {
	rest, ok := strings.CutPrefix(r.rest, prefix)
	r.rest = rest
	return ok
}

// word는 이름 목록에서 하나를 읽고 순서를 반환한다. monday처럼 더 긴 낱말이면 읽지 않는다.
func (r *reader) word(names []string) (int, bool) {
	for i, name := range names {
		rest, ok := strings.CutPrefix(r.rest, name)
		if ok && (rest == "" || rest[0] < 'a' || rest[0] > 'z') {
			r.rest = rest
			return i, true
		}
	}
	return 0, false
}

func (r *reader) number() (int, bool) {
	value, size := 0, 0
	for size < len(r.rest) && size < 3 && r.rest[size] >= '0' && r.rest[size] <= '9' {
		value = value*10 + int(r.rest[size]-'0')
		size++
	}
	if size == 0 || size > 2 {
		return 0, false
	}
	r.rest = r.rest[size:]
	return value, true
}

// dash는 앞뒤의 공백과 함께 -를 읽는다.
func (r *reader) dash() bool {
	before := r.rest
	r.space()
	if r.take("-") {
		r.space()
		return true
	}
	r.rest = before
	return false
}

func (r *reader) rule() (hoursRule, bool) {
	var rule hoursRule
	if r.take("24/7") {
		rule.spans = []span{{end: minutesPerDay}}
		return rule, true
	}
	var ok bool
	if rule.dates, ok = r.dates(); !ok {
		return rule, false
	}
	if r.space(); len(rule.dates) > 0 && r.take(":") {
		r.space()
	}
	var holiday bool
	if rule.days, holiday, ok = r.days(); !ok {
		return rule, false
	}
	rule.skip = holiday && len(rule.days) == 0
	if r.space(); (holiday || len(rule.days) > 0) && r.take(":") {
		r.space()
	}
	if _, off := r.word([]string{"off", "closed"}); off {
		rule.off = true
		return rule, true
	}
	if rule.spans, ok = r.spans(); !ok {
		return rule, false
	}
	_, open := r.word([]string{"open"})
	if len(rule.spans) == 0 {
		// 시각이 없으면 하루 종일이다. 「Mo-Fr」처럼 조건만 있어도 연다는 뜻이다.
		if !open && !holiday && len(rule.dates) == 0 && len(rule.days) == 0 {
			return rule, false
		}
		rule.spans = []span{{end: minutesPerDay}}
	}
	return rule, true
}

func (r *reader) dates() ([]dateRange, bool) {
	var list []dateRange
	for {
		before := r.rest
		month, ok := r.word(monthNames)
		if !ok {
			r.rest = before
			return list, len(list) == 0 || !strings.HasPrefix(r.rest, ",")
		}
		month++
		day, hasDay := r.dayOfMonth()
		value := dateRange{month*100 + 1, month*100 + 31}
		if hasDay {
			value = dateRange{month*100 + day, month*100 + day}
		}
		if r.dash() {
			if next, ok := r.word(monthNames); ok {
				month = next + 1
				if day, hasDay = r.dayOfMonth(); !hasDay {
					day = 31
				}
			} else if day, ok = r.dayOfMonth(); !ok || !hasDay {
				return nil, false
			}
			value.to = month*100 + day
		}
		list = append(list, value)
		before = r.rest
		r.space()
		if !r.take(",") {
			r.rest = before
			return list, true
		}
		r.space()
	}
}

// dayOfMonth는 「Mar 10:00-17:00」의 10을 날짜로 읽지 않는다.
func (r *reader) dayOfMonth() (int, bool) {
	before := r.rest
	r.space()
	day, ok := r.number()
	if ok && day >= 1 && day <= 31 && !strings.HasPrefix(r.rest, ":") {
		return day, true
	}
	r.rest = before
	return 0, false
}

func (r *reader) days() (list []dayRange, holiday, ok bool) {
	for {
		if _, found := r.word([]string{"ph", "sh"}); found {
			holiday = true
		} else {
			from, found := r.word(weekdayNames)
			if !found {
				return list, holiday, true
			}
			value := dayRange{from: time.Weekday(from), to: time.Weekday(from)}
			if r.take("[") {
				if value.nth, ok = r.nth(); !ok {
					return nil, false, false
				}
			} else if r.dash() {
				to, found := r.word(weekdayNames)
				if !found {
					return nil, false, false
				}
				value.to = time.Weekday(to)
			}
			list = append(list, value)
		}
		before := r.rest
		r.space()
		if !r.take(",") {
			r.rest = before
			return list, holiday, true
		}
		r.space()
	}
}

func (r *reader) nth() ([]int, bool) {
	var list []int
	for {
		sign := 1
		if r.take("-") {
			sign = -1
		}
		value, ok := r.number()
		if !ok || value < 1 || value > 5 {
			return nil, false
		}
		list = append(list, sign*value)
		if sign > 0 && r.take("-") {
			last, ok := r.number()
			if !ok || last <= value || last > 5 {
				return nil, false
			}
			for value++; value <= last; value++ {
				list = append(list, value)
			}
		}
		switch {
		case r.take("]"):
			return list, true
		case !r.take(","):
			return nil, false
		}
	}
}

func (r *reader) spans() ([]span, bool) {
	var list []span
	for {
		before := r.rest
		start, ok := r.clock()
		if !ok {
			// 쉼표 뒤가 시각이 아니면 이어지는 다음 규칙이다.
			if r.rest = before; len(list) > 0 {
				r.rest = "," + before
			}
			return list, true
		}
		value := span{start: start, end: start}
		switch {
		case r.take("+"):
			value.openEnd = true
		case r.dash():
			if value.end, ok = r.clock(); !ok {
				return nil, false
			}
			if value.end <= start {
				value.end += minutesPerDay
			}
			value.openEnd = r.take("+")
		default:
			return nil, false
		}
		list = append(list, value)
		r.space()
		if !r.take(",") {
			return list, true
		}
		r.space()
	}
}

func (r *reader) clock() (int, bool) {
	hour, ok := r.number()
	if !ok || hour > 48 || !r.take(":") {
		return 0, false
	}
	minute, ok := r.number()
	return hour*60 + minute, ok && minute < 60
}

func (r hoursRule) matches(day time.Time) bool {
	if r.skip {
		return false
	}
	return (len(r.dates) == 0 || slices.ContainsFunc(r.dates, func(d dateRange) bool { return d.contains(day) })) &&
		(len(r.days) == 0 || slices.ContainsFunc(r.days, func(d dayRange) bool { return d.contains(day) }))
}

func (d dateRange) contains(day time.Time) bool {
	value := int(day.Month())*100 + day.Day()
	if d.from <= d.to {
		return d.from <= value && value <= d.to
	}
	return value >= d.from || value <= d.to
}

func (d dayRange) contains(day time.Time) bool {
	if (day.Weekday()-d.from+7)%7 > (d.to-d.from+7)%7 {
		return false
	}
	if len(d.nth) == 0 {
		return true
	}
	last := time.Date(day.Year(), day.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
	return slices.Contains(d.nth, (day.Day()-1)/7+1) || slices.Contains(d.nth, -((last-day.Day())/7+1))
}

// on은 그날 시작하는 영업 시간이다. 뒤의 규칙이 앞의 규칙을 대신한다.
func (h openingHours) on(day time.Time) []span {
	var spans []span
	for _, rule := range h {
		switch {
		case !rule.matches(day):
		case rule.off:
			spans = nil
		case rule.follow:
			spans = slices.Concat(spans, rule.spans)
		default:
			spans = rule.spans
		}
	}
	return spans
}

// at은 그 시각의 영업 상태와, 열려 있을 때의 마감 시각이다. at은 현지 시각이어야 한다.
func (h openingHours) at(at time.Time) (openState, time.Time) {
	state, closes := hoursClosed, at
	// 자정을 넘기는 영업과 24시간 영업은 다음 시간대로 이어진다. 일주일을 넘으면 계속 여는 곳으로 본다.
	for closes.Sub(at) < 7*24*time.Hour {
		next, openEnd := h.covering(closes)
		if !next.After(closes) {
			if openEnd && state == hoursClosed {
				return hoursUnknown, time.Time{}
			}
			break
		}
		state, closes = hoursOpen, next
	}
	return state, closes
}

// covering은 그 시각이 든 영업 시간 가운데 가장 늦은 마감이다. 없으면 zero이고,
// 마감이 정해지지 않은 영업이 그날 먼저 시작했으면 openEnd가 참이다.
func (h openingHours) covering(at time.Time) (closes time.Time, openEnd bool) {
	for _, before := range []int{1, 0} {
		day := time.Date(at.Year(), at.Month(), at.Day()-before, 0, 0, 0, 0, at.Location())
		for _, s := range h.on(day) {
			start, end := day.Add(time.Duration(s.start)*time.Minute), day.Add(time.Duration(s.end)*time.Minute)
			if at.Before(start) {
				continue
			}
			if at.Before(end) && end.After(closes) {
				closes = end
			}
			openEnd = openEnd || s.openEnd && at.Before(day.AddDate(0, 0, 1).Add(5*time.Hour))
		}
	}
	return closes, openEnd
}
