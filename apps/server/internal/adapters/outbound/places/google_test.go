package places

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	shared "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider/providertest"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

func TestGooglePlacesTextSearch(t *testing.T) {
	raw := providertest.Fixture(t, "google-places-2.json")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/places:searchText" || r.Header.Get("X-Goog-Api-Key") != "fixture" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		mask := r.Header.Get("X-Goog-FieldMask")
		if !strings.Contains(mask, "places.displayName") || !strings.Contains(mask, "nextPageToken") || strings.Contains(mask, "places.rating") {
			t.Errorf("unexpected mask %q", mask)
		}
		var input map[string]any
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Error(err)
		}
		if input["textQuery"] != "Vegetarian food in Sydney" || input["languageCode"] != "en" || input["pageToken"] != "next" || input["pageSize"] != float64(2) {
			t.Errorf("unexpected query %#v", input)
		}
		providertest.Write(w, raw)
	}))
	defer server.Close()
	a, err := NewGooglePlacesAdapter(GooglePlacesConfig{HTTP: shared.HTTP{BaseURL: server.URL}, APIKey: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	out, err := a.SearchPlacesInLanguage(context.Background(), ports.PlaceSearchQuery{Query: "Vegetarian food in Sydney", PageRequest: ports.PageRequest{Cursor: shared.Ptr("next"), Limit: shared.Ptr(2)}}, "en")
	if err != nil || len(out.Items) != 2 || out.Items[0].Name != "Mother Chu's Vegetarian Kitchen" || out.Items[0].Address == nil {
		t.Fatalf("unexpected places %#v, %v", out, err)
	}
}

func TestGooglePlacesProviderErrors(t *testing.T) {
	for _, tc := range []struct {
		status int
		want   error
	}{{401, shared.ErrUnavailable}, {403, shared.ErrUnavailable}, {429, shared.ErrRateLimited}, {503, shared.ErrUnavailable}} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "response body fixture", tc.status) }))
		a, err := NewGooglePlacesAdapter(GooglePlacesConfig{HTTP: shared.HTTP{BaseURL: server.URL}, APIKey: "fixture"})
		if err != nil {
			server.Close()
			t.Fatal(err)
		}
		_, err = a.SearchPlaces(context.Background(), ports.PlaceSearchQuery{Query: "Tokyo"})
		server.Close()
		if !errors.Is(err, tc.want) || strings.Contains(err.Error(), "fixture") {
			t.Errorf("status %d: %v", tc.status, err)
		}
	}
}
