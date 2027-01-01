package discover

import (
	"testing"
	"time"
)

func clock(t *testing.T, value string) time.Time {
	t.Helper()
	at, err := time.ParseInLocation("2006-01-02 15:04", value, localZone)
	if err != nil {
		t.Fatal(err)
	}
	return at
}

func TestOpeningHours(t *testing.T) {
	// 2027-01-04는 월요일이다.
	for _, tc := range []struct {
		hours, at string
		state     openState
		closes    string
	}{
		{"Mo-Fr 09:00-17:00", "2027-01-04 10:00", hoursOpen, "2027-01-04 17:00"},
		{"Mo-Fr 09:00-17:00", "2027-01-04 17:00", hoursClosed, ""},
		{"Mo-Fr 09:00-17:00", "2027-01-03 10:00", hoursClosed, ""},
		{"11:00-14:00,17:00-22:00", "2027-01-04 15:00", hoursClosed, ""},
		{"11:00-14:00, 17:00-22:00", "2027-01-04 18:00", hoursOpen, "2027-01-04 22:00"},
		{"Mo-Fr 09:00-12:00, Sa 10:00-15:00", "2027-01-09 14:00", hoursOpen, "2027-01-09 15:00"},
		{"Mo-Su 10:00-19:00; We off", "2027-01-06 12:00", hoursClosed, ""},
		{"10:00-19:00; Tu[1,3] off", "2027-01-05 12:00", hoursClosed, ""},
		{"10:00-19:00; Tu[1,3] off", "2027-01-12 12:00", hoursOpen, "2027-01-12 19:00"},
		{"10:00-19:00; Su[-1] off", "2027-01-31 12:00", hoursClosed, ""},
		{"Fr-Mo 10:00-19:00", "2027-01-03 12:00", hoursOpen, "2027-01-03 19:00"},
		{"18:00-26:00", "2027-01-05 01:00", hoursOpen, "2027-01-05 02:00"},
		{"Mo 22:00-02:00", "2027-01-05 01:30", hoursOpen, "2027-01-05 02:00"},
		{"Mo 22:00-02:00", "2027-01-04 01:30", hoursClosed, ""},
		{"Apr-Oct 09:00-18:00; Nov-Mar 10:00-16:00", "2027-01-04 17:00", hoursClosed, ""},
		{"Apr-Oct: Mo-Su 09:00-18:00", "2027-05-04 17:00", hoursOpen, "2027-05-04 18:00"},
		{"09:00-17:00; Dec 29-Jan 03 off", "2027-01-02 10:00", hoursClosed, ""},
		{"09:00-17:00; Jan 1 off", "2027-01-01 10:00", hoursClosed, ""},
		{"Mar 10:00-17:00", "2027-03-20 11:00", hoursOpen, "2027-03-20 17:00"},
		{"Mo-Fr,PH 09:00-17:00; PH off", "2027-01-04 10:00", hoursOpen, "2027-01-04 17:00"},
		{"17:00+", "2027-01-04 19:00", hoursUnknown, ""},
		{"17:00+", "2027-01-04 12:00", hoursClosed, ""},
		{"mo-fr 9:00–17:00", "2027-01-04 10:00", hoursOpen, "2027-01-04 17:00"},
	} {
		hours, ok := parseHours(tc.hours)
		if !ok {
			t.Errorf("%q를 읽지 못함", tc.hours)
			continue
		}
		state, closes := hours.at(clock(t, tc.at))
		if state != tc.state || tc.closes != "" && !closes.Equal(clock(t, tc.closes)) {
			t.Errorf("%q %s: %d %s", tc.hours, tc.at, state, closes)
		}
	}
	always, ok := parseHours("24/7")
	if state, closes := always.at(clock(t, "2027-01-04 10:00")); !ok || state != hoursOpen || closes.Sub(clock(t, "2027-01-04 10:00")) < 24*time.Hour {
		t.Error("24/7을 계속 여는 곳으로 보지 않음", state, closes)
	}
}

func TestUnknownOpeningHours(t *testing.T) {
	for _, hours := range []string{"", "약 10시부터", "sunrise-sunset", "Mo-Fr 09:00-17:00 \"예약\"", "2026 Mo 09:00-10:00", "week 1-10 09:00-10:00",
		"Mo-Fr 10:00", "09:00-25:70", "09:00-17:00 || \"전화\"", "PH -1 day off", "Mo[6] off", "99:00-100:00", "10:00-12:00 off", "월-금 09:00-18:00"} {
		if _, ok := parseHours(hours); ok {
			t.Errorf("%q를 읽은 것으로 처리함", hours)
		}
	}
}
