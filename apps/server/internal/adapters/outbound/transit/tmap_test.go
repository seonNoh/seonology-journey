package transit

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	shared "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider/providertest"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

func TestTmapPedestrianOfficialRouteAndExpiry(t *testing.T) {
	fixture := providertest.Fixture(t, "tmap-pedestrian-9.json")
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodPost || r.URL.Path != "/tmap/routes/pedestrian" || r.URL.RawQuery != "version=1" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("appKey") != "fixture" || r.Header.Get("Accept") != "application/json" || r.Header.Get("Content-Type") != "application/json" {
			t.Error("unexpected request headers")
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		expected := map[string]any{
			"startX": 126.9246033, "startY": 33.45241976, "endX": 126.9041895, "endY": 33.4048969,
			"startName": "%EC%B6%9C%EB%B0%9C", "endName": "%EB%8F%84%EC%B0%A9",
			"reqCoordType": "WGS84GEO", "resCoordType": "WGS84GEO",
		}
		if !reflect.DeepEqual(body, expected) {
			t.Errorf("request body = %#v, want %#v", body, expected)
		}
		providertest.Write(w, fixture)
	}))
	defer server.Close()

	now := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	repo := &providertest.Repository{}
	adapter, err := NewTmapPedestrianAdapter(TmapPedestrianConfig{HTTP: shared.HTTP{BaseURL: server.URL}, AppKey: "fixture"}, shared.Cache{Repository: repo, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	q := testRouteQ(domain.CountryKR, domain.TransitWalk)
	q.Origin = domain.Point{Lat: 33.45241976, Lng: 126.9246033}
	q.Destination = domain.Point{Lat: 33.4048969, Lng: 126.9041895}
	q.DepartureAt = shared.Ptr(now.Add(time.Hour))
	route, err := adapter.SearchWalkingRoute(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	wantSummary := TmapWalkingSummary{DurationSeconds: 4759, DistanceMeters: 6337}
	wantLine := polyline([]domain.Point{
		{Lat: 33.45246490322578, Lng: 126.92446165373754},
		{Lat: 33.451978843222065, Lng: 126.92430056778345},
		{Lat: 33.45191773823414, Lng: 126.92426168367138},
		{Lat: 33.45192606781316, Lng: 126.92408669863882},
		{Lat: 33.45193717400851, Lng: 126.9238589403364},
	})
	if route.Summary != wantSummary || route.Polyline == nil || *route.Polyline != *wantLine {
		t.Fatalf("walking route = %#v", route)
	}

	details, err := json.Marshal(route.Summary)
	if err != nil || string(details) != `{"duration_seconds":4759,"distance_meters":6337}` {
		t.Fatalf("card details = %s, error = %v", details, err)
	}
	entries := repo.Entries()
	if len(entries) != 1 || entries[0].Provider != "tmap" || entries[0].ExpiresAt.Sub(now) != 24*time.Hour {
		t.Fatalf("unexpected route cache: %#v", entries)
	}
	var cached TmapPedestrianRoute
	if err := json.Unmarshal(entries[0].Payload, &cached); err != nil || !reflect.DeepEqual(cached, route) {
		t.Fatalf("cached walking route = %#v, error = %v", cached, err)
	}

	now = entries[0].ExpiresAt.Add(-time.Nanosecond)
	q.DepartureAt = nil
	page, err := adapter.SearchRoutes(t.Context(), q)
	if err != nil || len(page.Items) != 1 || calls.Load() != 1 {
		t.Fatalf("cached route = %#v, error = %v, requests = %d", page, err, calls.Load())
	}
	item := page.Items[0]
	if item.Provider != "tmap" || item.DurationMin == nil || *item.DurationMin != 80 ||
		item.Polyline == nil || *item.Polyline != *wantLine || len(item.Segments) != 1 ||
		item.Segments[0].Mode != domain.TransitWalk || item.Segments[0].Polyline != nil {
		t.Fatalf("route projection = %#v", item)
	}

	now = entries[0].ExpiresAt
	if _, err := adapter.SearchRoutes(t.Context(), q); err != nil || calls.Load() != 2 {
		t.Fatalf("at expiry: error = %v, requests = %d", err, calls.Load())
	}
	if next := repo.Entries(); len(next) != 1 || next[0].ExpiresAt.Sub(now) != 24*time.Hour {
		t.Fatalf("refreshed cache: %#v", next)
	}
}

func TestTmapPedestrianErrors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{"daily quota", 429, `{"error":{"id":"429","category":"gw","code":"QUOTA_EXCEEDED","message":"Limit Exceeded"}}`, shared.ErrRateLimited},
		{"throttled", 429, `{"error":{"id":"429","category":"gw","code":"THROTTLED","message":"Too Many Requests"}}`, shared.ErrRateLimited},
		{"invalid app key", 403, `{"error":{"id":"403","category":"gw","code":"INVALID_API_KEY","message":"Forbidden"}}`, shared.ErrUnavailable},
		{"key omitted", 401, `{"error":{"id":"401","category":"gw","code":"UNAUTHORIZED","message":"Unauthorized"}}`, shared.ErrUnavailable},
		{"upstream failure", 504, `{"error":{"category":"gw","code":"INTEGRATION_FAILURE"}}`, shared.ErrUnavailable},
		{"no result", 204, "", shared.ErrUnavailable},
		{"unsupported area", 400, `{"error":{"category":"tmap","code":"3002"}}`, shared.ErrUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				if tc.body != "" {
					providertest.Write(w, []byte(tc.body))
				}
			}))
			defer server.Close()
			repo := &providertest.Repository{}
			adapter, err := NewTmapPedestrianAdapter(TmapPedestrianConfig{HTTP: shared.HTTP{BaseURL: server.URL}, AppKey: "fixture"}, shared.Cache{Repository: repo})
			if err != nil {
				t.Fatal(err)
			}
			_, err = adapter.SearchRoutes(t.Context(), testRouteQ(domain.CountryKR, domain.TransitWalk))
			if !errors.Is(err, tc.want) || err.Error() != tc.want.Error() || len(repo.Entries()) != 0 {
				t.Fatalf("error = %v, want %v without caching", err, tc.want)
			}
		})
	}
}

func TestTmapPedestrianConfiguration(t *testing.T) {
	if err := (TmapPedestrianConfig{}).Validate(); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("missing app key: %v", err)
	}
	if _, err := NewTmapPedestrianAdapter(TmapPedestrianConfig{AppKey: "fixture"}, shared.Cache{}); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("missing cache: %v", err)
	}
}

func TestTmapPedestrianLineIndex(t *testing.T) {
	raw := []byte(`{"type":"FeatureCollection","features":[
		{"geometry":{"type":"LineString","coordinates":[[127.1,37.1],[127.2,37.2]]},"properties":{"lineIndex":1}},
		{"geometry":{"type":"Point","coordinates":[127,37]},"properties":{"pointType":"SP","totalDistance":200,"totalTime":121}},
		{"geometry":{"type":"LineString","coordinates":[[127,37],[127.1,37.1]]},"properties":{"lineIndex":0}}
	]}`)
	route, err := decodeTmapPedestrianRoute(raw)
	want := polyline([]domain.Point{{Lat: 37, Lng: 127}, {Lat: 37.1, Lng: 127.1}, {Lat: 37.2, Lng: 127.2}})
	if err != nil || route.Polyline == nil || *route.Polyline != *want || route.Summary.DurationSeconds != 121 {
		t.Fatalf("out-of-order features: %#v, %v", route, err)
	}
}
