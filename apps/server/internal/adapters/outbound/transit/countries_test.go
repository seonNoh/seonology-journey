package transit

import (
	"context"
	"errors"
	"testing"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

func TestNaturalEarthCountries(t *testing.T) {
	for _, tc := range []struct {
		name     string
		lat, lng float64
		want     domain.CountryCode
	}{
		{"Seoul", 37.5665, 126.978, domain.CountryKR},
		{"Jeju", 33.4996, 126.5312, domain.CountryKR},
		{"Ulleung", 37.50, 130.87, domain.CountryKR},
		{"Busan beach inland", 35.160, 129.162, domain.CountryKR},
		{"Busan offshore", 35.145, 129.169, ""},
		{"Tokyo", 35.6812, 139.7671, domain.CountryJP},
		{"Okinawa", 26.2124, 127.6809, domain.CountryJP},
		{"Ishigaki", 24.37, 124.17, domain.CountryJP},
		{"Tokyo Bay", 35.52, 139.85, ""},
		{"Pyongyang", 39.0392, 125.7625, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := (NaturalEarthCountries{}).CountryAt(context.Background(), domain.Point{Lat: tc.lat, Lng: tc.lng})
			if got != tc.want || (tc.want != "" && err != nil) || (tc.want == "" && !errors.Is(err, domain.ErrProviderUnavailable)) {
				t.Fatalf("CountryAt = %q, %v, want %q", got, err, tc.want)
			}
		})
	}
}
