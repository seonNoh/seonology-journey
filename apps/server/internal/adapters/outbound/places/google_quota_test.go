package places

import (
	"errors"
	"maps"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

func TestParseGoogleDailyLimits(t *testing.T) {
	full := GoogleDailyLimits{GoogleAutocomplete: 300, GoogleText: 150, GoogleNearby: 30, GoogleDetails: 30, GooglePhotos: 30, GoogleMatrix: 300}
	got, err := ParseGoogleDailyLimits("autocomplete=300,text=150,nearby=30, details = 30 ,photo=30,matrix=300")
	if err != nil || !maps.Equal(got, full) {
		t.Fatalf("limits = %v, %v", got, err)
	}
	for _, raw := range []string{"", "text=5"} {
		got, err = ParseGoogleDailyLimits(raw)
		if err != nil || len(got) != len(full) || got[GoogleMatrix] != 0 {
			t.Errorf("%q: %v, %v", raw, got, err)
		}
	}
	for _, raw := range []string{"unknown=1", "select=1", "text=-1", "text=1,text=1", "text", "text=", "text=1.5", "text=99999999999", "text=1,"} {
		if got, err := ParseGoogleDailyLimits(raw); err == nil {
			t.Errorf("%q was accepted: %v", raw, got)
		}
	}
}

func TestGoogleBudgetUsesPacificDate(t *testing.T) {
	quota := &memoryQuota{}
	budget, err := NewGoogleBudget(quota, GoogleDailyLimits{GoogleText: 1})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ at, day string }{
		{"2027-01-01T07:59:59Z", "2026-12-31"}, {"2027-01-01T08:00:00Z", "2027-01-01"}, // 표준시
		{"2027-07-02T06:59:59Z", "2027-07-01"}, {"2027-07-02T07:00:00Z", "2027-07-02"}, // 서머타임
	} {
		at, err := time.Parse(time.RFC3339, tc.at)
		if err != nil {
			t.Fatal(err)
		}
		budget.now = func() time.Time { return at }
		if err := budget.Take(t.Context(), GoogleText, 1); err != nil {
			t.Fatal(err)
		}
		if last := quota.takes[len(quota.takes)-1]; last.day != tc.day || last.key != "google.text" {
			t.Errorf("%s: %+v", tc.at, last)
		}
	}
	if err := budget.Take(t.Context(), GoogleNearby, 1); !errors.Is(err, ports.ErrQuotaExceeded) {
		t.Fatalf("missing limit: %v", err)
	}
	if _, err := NewGoogleBudget(nil, nil); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("nil quota: %v", err)
	}
}
