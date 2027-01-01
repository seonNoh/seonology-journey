package transit

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places"
	shared "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider/providertest"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

func TestKakaoRoutesAreNotStored(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		providertest.Write(w, []byte(`{"routes":[{"result_code":0,"summary":{"duration":800},"sections":[]}]}`))
	}))
	defer server.Close()
	repo := &providertest.Repository{}
	a, err := NewKakaoMobilityAdapter(KakaoMobilityConfig{APIKey: "fixture", HTTP: shared.HTTP{BaseURL: server.URL}}, shared.Cache{Repository: repo})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if out, err := a.SearchRoutes(t.Context(), testRouteQ(domain.CountryKR, domain.TransitCar)); err != nil || len(out.Items) != 1 {
			t.Fatalf("routes = %+v, %v", out, err)
		}
	}
	if calls != 2 || len(repo.Entries()) != 0 {
		t.Fatalf("calls=%d stored=%d", calls, len(repo.Entries()))
	}
}

func TestGoogleTrafficPreference(t *testing.T) {
	future, past := time.Now().Add(time.Hour), time.Now().Add(-time.Hour)
	for _, tc := range []struct {
		name       string
		mode       domain.TransitMode
		traffic    bool
		departure  *time.Time
		preference any
		sent       bool
	}{
		{"search", domain.TransitCar, false, &future, "TRAFFIC_UNAWARE", false},
		{"alert", domain.TransitCar, true, nil, "TRAFFIC_AWARE", false},
		{"alert with departure", domain.TransitCar, true, &future, "TRAFFIC_AWARE", true},
		{"past departure", domain.TransitCar, true, &past, "TRAFFIC_AWARE", false},
		{"walk", domain.TransitWalk, true, &future, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				if _, sent := body["departureTime"]; body["routingPreference"] != tc.preference || sent != tc.sent {
					t.Errorf("request = %v", body)
				}
				providertest.Write(w, []byte(`{"routes":[{"duration":"60s"}]}`))
			}))
			defer server.Close()
			a, err := NewGoogleRoutesDriveWalkAdapter(GoogleRoutesDriveWalkConfig{HTTP: shared.HTTP{BaseURL: server.URL}, APIKey: "fixture"})
			if err != nil {
				t.Fatal(err)
			}
			q := testRouteQ(domain.CountryJP, tc.mode)
			q.Traffic, q.DepartureAt = tc.traffic, tc.departure
			if _, err := a.SearchRoutes(t.Context(), q); err != nil {
				t.Fatal(err)
			}
		})
	}
}

type countQuota struct{ used int }

func (q *countQuota) TakeN(_ context.Context, key, _ string, count, limit int) error {
	if key != "google.matrix" {
		return errors.New("unexpected quota key " + key)
	}
	if q.used+count > limit {
		return ports.ErrQuotaExceeded
	}
	q.used += count
	return nil
}

func TestGoogleRouteMatrix(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var body struct {
			Origins, Destinations []struct {
				Waypoint struct {
					Location struct {
						LatLng struct{ Latitude, Longitude float64 }
					}
				}
			}
			TravelMode, RoutingPreference string
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if r.URL.Path != "/distanceMatrix/v2:computeRouteMatrix" || r.Header.Get("X-Goog-FieldMask") != "originIndex,destinationIndex,status,condition,distanceMeters,duration" ||
			len(body.Origins) != 1 || len(body.Destinations) != 4 || body.Destinations[3].Waypoint.Location.LatLng.Latitude != 38 ||
			body.TravelMode != "DRIVE" || body.RoutingPreference != "TRAFFIC_UNAWARE" {
			t.Errorf("path=%s body=%+v", r.URL.Path, body)
		}
		// 순서는 보장되지 않고, 번호 0과 거리 0은 빠질 수 있다.
		providertest.Write(w, []byte(`[{"originIndex":0,"destinationIndex":3,"status":{},"condition":"ROUTE_EXISTS","distanceMeters":900,"duration":"61s"},
			{"status":{},"condition":"ROUTE_EXISTS","duration":"0s"},
			{"destinationIndex":1,"status":{"code":5,"message":"x"},"condition":"ROUTE_EXISTS"},
			{"destinationIndex":2,"status":{},"condition":"ROUTE_NOT_FOUND"}]`))
	}))
	defer server.Close()
	quota := &countQuota{}
	budget, err := places.NewGoogleBudget(quota, places.GoogleDailyLimits{places.GoogleMatrix: 7})
	if err != nil {
		t.Fatal(err)
	}
	a, err := NewGoogleRoutesDriveWalkAdapter(GoogleRoutesDriveWalkConfig{HTTP: shared.HTTP{BaseURL: server.URL}, APIKey: "fixture", Budget: budget})
	if err != nil {
		t.Fatal(err)
	}
	q := ports.RouteMatrixQuery{CountryCode: domain.CountryJP, Origin: domain.Point{Lat: 35, Lng: 139}, Mode: domain.TransitCar,
		Destinations: []domain.Point{{Lat: 35, Lng: 139}, {Lat: 36, Lng: 139}, {Lat: 37, Lng: 139}, {Lat: 38, Lng: 139}}}
	out, err := a.ComputeRouteMatrix(t.Context(), q)
	if err != nil || len(out) != 4 || *out[3].DurationMin != 2 || *out[3].DistanceM != 900 || *out[0].DurationMin != 0 || *out[0].DistanceM != 0 ||
		out[1] != (ports.RouteMatrixElement{}) || out[2] != (ports.RouteMatrixElement{}) {
		t.Fatalf("matrix = %+v, %v", out, err)
	}
	// 남은 3건으로는 4곳을 물을 수 없다.
	if _, err := a.ComputeRouteMatrix(t.Context(), q); !errors.Is(err, ports.ErrQuotaExceeded) {
		t.Fatalf("over the limit: %v", err)
	}
	q.Destinations = make([]domain.Point, 21)
	if _, err := a.ComputeRouteMatrix(t.Context(), q); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("21 destinations: %v", err)
	}
	q.Destinations, q.CountryCode = q.Destinations[:1], domain.CountryKR
	if _, err := a.ComputeRouteMatrix(t.Context(), q); !errors.Is(err, shared.ErrUnavailable) {
		t.Fatalf("KR: %v", err)
	}
	if calls != 1 || quota.used != 4 {
		t.Fatalf("calls=%d used=%d", calls, quota.used)
	}
}
