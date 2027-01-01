package places

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	shared "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type take struct {
	key, day     string
	count, limit int
}

// memoryQuota는 PostgreSQL 구현과 같은 규칙으로 센다.
type memoryQuota struct {
	takes []take
	used  map[string]int
}

func (q *memoryQuota) TakeN(_ context.Context, key, day string, count, limit int) error {
	q.takes = append(q.takes, take{key, day, count, limit})
	if q.used == nil {
		q.used = make(map[string]int)
	}
	if q.used[key+day]+count > limit {
		return ports.ErrQuotaExceeded
	}
	q.used[key+day] += count
	return nil
}

func googleFixture(t *testing.T, limits GoogleDailyLimits, handler http.HandlerFunc) (*GooglePlacesAdapter, *memoryQuota) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Goog-Api-Key") != "fixture" || strings.Contains(r.URL.RawQuery, "fixture") {
			t.Error("API key must be sent in the header only")
		}
		handler(w, r)
	}))
	t.Cleanup(server.Close)
	quota := &memoryQuota{}
	budget, err := NewGoogleBudget(quota, limits)
	if err != nil {
		t.Fatal(err)
	}
	a, err := NewGooglePlacesAdapter(GooglePlacesConfig{HTTP: shared.HTTP{BaseURL: server.URL}, APIKey: "fixture", Budget: budget})
	if err != nil {
		t.Fatal(err)
	}
	return a, quota
}

func decodeBody(t *testing.T, r *http.Request) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		t.Error(err)
	}
	return body
}

func TestGoogleAutocompleteSession(t *testing.T) {
	a, quota := googleFixture(t, GoogleDailyLimits{GoogleAutocomplete: 1}, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/places:autocomplete":
			body := decodeBody(t, r)
			regions, _ := json.Marshal(body["includedRegionCodes"])
			if body["input"] != "라멘" || body["sessionToken"] != "session-1" || body["languageCode"] != "ko" || string(regions) != `["jp"]` || body["locationBias"] == nil {
				t.Errorf("request = %v", body)
			}
			_, _ = w.Write([]byte(`{"suggestions":[{"queryPrediction":{"text":{"text":"query"}}},
				{"placePrediction":{"placeId":"b","text":{"text":"B, Tokyo"},"structuredFormat":{"mainText":{"text":"B"},"secondaryText":{"text":"Tokyo"}},"types":["restaurant"]}},
				{"placePrediction":{"placeId":"a","text":{"text":"A"}}}]}`))
		case "/v1/places/b":
			if r.Header.Get("X-Goog-FieldMask") != "id,location,types,formattedAddress" || r.URL.Query().Get("sessionToken") != "session-1" {
				t.Errorf("selection mask=%q query=%q", r.Header.Get("X-Goog-FieldMask"), r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"id":"b","types":["restaurant"],"formattedAddress":"Tokyo","location":{"latitude":35.6,"longitude":139.7}}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})
	query := ports.GoogleSuggestQuery{Input: "라멘", SessionToken: "session-1", CountryCode: shared.Ptr(domain.CountryJP), Near: &domain.Point{Lat: 35.6, Lng: 139.7}}
	out, err := a.Autocomplete(t.Context(), query)
	if err != nil || len(out) != 2 || out[0].PlaceID != "b" || out[0].Name != "B" || *out[0].Address != "Tokyo" || out[1].Name != "A" || out[1].Address != nil {
		t.Fatalf("suggestions = %+v, %v", out, err)
	}
	// 자동완성을 다 써도 고른 장소는 받을 수 있다.
	if _, err := a.Autocomplete(t.Context(), query); !errors.Is(err, ports.ErrQuotaExceeded) {
		t.Fatalf("second request: %v", err)
	}
	place, err := a.GetSelection(t.Context(), "b", "session-1", "")
	if err != nil || place.Geom == nil || place.Geom.Lat != 35.6 || *place.Address != "Tokyo" {
		t.Fatalf("selection = %+v, %v", place, err)
	}
	if keys := []string{quota.takes[0].key, quota.takes[2].key}; !slices.Equal(keys, []string{"google.autocomplete", "google.select"}) {
		t.Fatalf("keys = %v", keys)
	}
	used := len(quota.takes)
	for _, session := range []string{"", "with space", strings.Repeat("a", 37)} {
		query.SessionToken = session
		_, first := a.Autocomplete(t.Context(), query)
		_, second := a.GetSelection(t.Context(), "b", session, "")
		if !errors.Is(first, domain.ErrValidation) || !errors.Is(second, domain.ErrValidation) {
			t.Errorf("session %q: %v, %v", session, first, second)
		}
	}
	if len(quota.takes) != used {
		t.Fatal("invalid requests used the quota")
	}
}

func TestGoogleNearby(t *testing.T) {
	calls := 0
	a, _ := googleFixture(t, GoogleDailyLimits{GoogleNearby: 1}, func(w http.ResponseWriter, r *http.Request) {
		calls++
		body := decodeBody(t, r)
		mask := r.Header.Get("X-Goog-FieldMask")
		if r.URL.Path != "/v1/places:searchNearby" || body["maxResultCount"] != float64(20) || !strings.Contains(mask, "places.currentOpeningHours") || strings.Contains(mask, "hone") {
			t.Errorf("path=%s mask=%s body=%v", r.URL.Path, mask, body)
		}
		_, _ = w.Write([]byte(`{"places":[{"id":"far","displayName":{"text":"Far"},"rating":3.1,"userRatingCount":7,"googleMapsUri":"https://maps.google.com/?cid=1",
			"currentOpeningHours":{"openNow":true,"nextCloseTime":"2027-01-01T12:00:00Z"}},{"id":"near","displayName":{"text":"Near"},"rating":4.9}]}`))
	})
	query := ports.GoogleNearbyQuery{Center: domain.Point{Lat: 35.6, Lng: 139.7}, RadiusM: 1500, Types: []string{"restaurant"}, Limit: 50}
	out, err := a.SearchNearby(t.Context(), query)
	if err != nil || len(out) != 2 || out[0].ID != "far" || *out[0].UserRatingCount != 7 || !*out[0].CurrentHours.OpenNow ||
		!out[0].CurrentHours.NextCloseAt.Equal(time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)) || out[1].CurrentHours != nil {
		t.Fatalf("places = %+v, %v", out, err)
	}
	if _, err := a.SearchNearby(t.Context(), query); !errors.Is(err, ports.ErrQuotaExceeded) || !errors.Is(err, domain.ErrRateLimited) {
		t.Fatalf("over the limit: %v", err)
	}
	query.RadiusM = 50001
	if _, err := a.SearchNearby(t.Context(), query); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("radius: %v", err)
	}
	if calls != 1 {
		t.Fatalf("calls = %d", calls)
	}
}

func TestGoogleDetailsAndPhotos(t *testing.T) {
	a, _ := googleFixture(t, GoogleDailyLimits{GoogleDetails: 2, GooglePhotos: 4}, func(w http.ResponseWriter, r *http.Request) {
		if name, ok := strings.CutSuffix(r.URL.Path, "/media"); ok {
			if r.URL.Query().Get("skipHttpRedirect") != "true" || r.URL.Query().Get("maxWidthPx") != "800" {
				t.Errorf("photo query %q", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"name":"x","photoUri":"https://lh3.googleusercontent.com` + name + `"}`))
			return
		}
		mask := strings.Split(r.Header.Get("X-Goog-FieldMask"), ",")
		for _, field := range []string{"regularOpeningHours", "currentOpeningHours", "rating", "websiteUri", "nationalPhoneNumber"} {
			if !slices.Contains(mask, field) {
				t.Errorf("mask %v has no %s", mask, field)
			}
		}
		if r.URL.Query().Has("sessionToken") || slices.Contains(mask, "reviews") {
			t.Error("unexpected details request")
		}
		_, _ = w.Write([]byte(`{"id":"a","nationalPhoneNumber":"03-1234-5678","websiteUri":"https://example.test","rating":4.2,
			"regularOpeningHours":{"openNow":false,"weekdayDescriptions":["Monday: Closed"]},
			"photos":[{"name":"places/a/photos/1","widthPx":10,"heightPx":20,"authorAttributions":[{"displayName":"Kim","uri":"https://example.test/kim"}]},
				{"name":"places/a/photos/2"},{"name":"places/a/photos/3"},{"name":"places/a/photos/4"}]}`))
	})
	place, err := a.GetDetails(t.Context(), "a", "ja")
	if err != nil || *place.Phone != "03-1234-5678" || *place.RegularHours.OpenNow || len(place.Photos) != 4 || place.Photos[0].Authors[0].Name != "Kim" {
		t.Fatalf("details = %+v, %v", place, err)
	}
	photos, err := a.GetPhotos(t.Context(), place.Photos, 800)
	if err != nil || len(photos) != 3 || photos[2].URL != "https://lh3.googleusercontent.com/v1/places/a/photos/3" || photos[0].Authors[0].Name != "Kim" {
		t.Fatalf("photos = %+v, %v", photos, err)
	}
	photos, err = a.GetPhotos(t.Context(), place.Photos, 800)
	if !errors.Is(err, ports.ErrQuotaExceeded) || len(photos) != 1 {
		t.Fatalf("partial photos = %+v, %v", photos, err)
	}
	if _, err := a.GetPhotos(t.Context(), []ports.GooglePhoto{{Name: "places/a/photos/../../x"}}, 800); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("photo name: %v", err)
	}
}

func TestGoogleSearchQuota(t *testing.T) {
	a, quota := googleFixture(t, GoogleDailyLimits{GoogleText: 3, GoogleDetails: 1}, func(w http.ResponseWriter, r *http.Request) {
		phone := strings.Contains(r.Header.Get("X-Goog-FieldMask"), "nationalPhoneNumber")
		body := map[string]any{}
		if r.Method == http.MethodPost {
			body = decodeBody(t, r)
		}
		if lodging := r.Method == http.MethodGet || body["includedType"] == "lodging"; phone != lodging {
			t.Errorf("phone fields = %t, lodging = %t", phone, lodging)
		}
		if body["textQuery"] == "broken" {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(`{}`))
	})
	query := ports.PlaceSearchQuery{Query: "Tokyo"}
	_, err := a.SearchPlaces(t.Context(), ports.PlaceSearchQuery{Query: "broken"})
	if !errors.Is(err, shared.ErrUnavailable) {
		t.Fatalf("failed request: %v", err)
	}
	if _, err := a.SearchPlaces(t.Context(), query); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SearchLodgingPlaces(t.Context(), query, "ja"); err != nil {
		t.Fatal(err)
	}
	// 실패한 호출도 돌려주지 않고, 숙소 검색도 이름 검색 한도를 쓴다.
	if _, err := a.SearchLodgingPlaces(t.Context(), query, "ja"); !errors.Is(err, ports.ErrQuotaExceeded) {
		t.Fatalf("shared text limit: %v", err)
	}
	if _, err := a.GetLodgingPlace(t.Context(), "a", nil, "ja"); err != nil {
		t.Fatal(err)
	}
	if last := quota.takes[len(quota.takes)-1]; last.key != "google.details" || last.limit != 1 {
		t.Fatalf("lodging details = %+v", last)
	}
}
