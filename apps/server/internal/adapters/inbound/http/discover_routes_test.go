package http

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/discover"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/place"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type fakeDiscover struct {
	sub       string
	nearby    discover.NearbyInput
	nights    int
	page      ports.PageRequest
	dismissed domain.ID
	fences    discover.GeofenceInput
	country   domain.CountryCode
	rec       discover.Recommendation
	err       error
}

func (f *fakeDiscover) Nearby(_ context.Context, sub string, in discover.NearbyInput) (discover.NearbyResult, error) {
	f.sub, f.nearby = sub, in
	url, open := "https://maps.google.com/?cid=1", true
	geom := domain.Point{Lat: 43, Lng: 141}
	return discover.NearbyResult{New: []discover.Recommendation{f.rec}, Google: []ports.GooglePlace{
		{ID: "g1", Name: "A", Geom: &geom, MapsURL: &url, CurrentHours: &ports.GoogleHours{OpenNow: &open}}, {ID: "g2", Name: "좌표 없음"}}}, f.err
}

func (f *fakeDiscover) Weekend(_ context.Context, sub string, nights int) (discover.WeekendPlan, error) {
	f.sub, f.nights = sub, nights
	cm := 32.0
	return discover.WeekendPlan{Saturday: "2027-01-02", MinutesLimit: 180, ComputedAt: time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC),
		Excluded: []discover.ExcludedArea{{AreaCode: "01202", Name: "函館市", Reason: place.ReasonSnowExcluded, SnowCM: &cm}}}, f.err
}

func (f *fakeDiscover) ListRevisits(_ context.Context, sub string, page ports.PageRequest) (ports.Page[discover.Recommendation], error) {
	f.sub, f.page = sub, page
	return ports.Page[discover.Recommendation]{Items: []discover.Recommendation{f.rec}}, f.err
}

func (f *fakeDiscover) Dismiss(_ context.Context, sub string, id domain.ID) error {
	f.sub, f.dismissed = sub, id
	return f.err
}

func (f *fakeDiscover) PlanGeofences(_ context.Context, sub string, in discover.GeofenceInput) (discover.GeofencePlan, error) {
	f.sub, f.fences = sub, in
	dwell := 5
	return discover.GeofencePlan{RefreshRadiusM: 5000, Items: []discover.GeofenceItem{{ID: "road_station:x:dwell", Kind: discover.GeofenceRoadStation,
		RefID: f.rec.ID, RadiusM: 200, Transition: discover.TransitionDwell, DwellMinutes: &dwell}}}, f.err
}

func (f *fakeDiscover) VisitedAreas(_ context.Context, sub string, country domain.CountryCode) (discover.VisitedAreas, error) {
	f.sub, f.country = sub, country
	return discover.VisitedAreas{Country: country, Total: 1892, BoundariesURL: "https://journey.example/areas/",
		Areas: []discover.VisitedArea{{Code: "01101", Name: places.Name{Original: "札幌市中央区"}, VisitCount: 2, FirstOn: "2026-01-02", LastOn: "2026-12-01", SpentJPY: 1200}}}, f.err
}

func TestDiscoverRoutes(t *testing.T) {
	id, err := domain.ParseID("01941f29-7c00-7000-8000-000000000001")
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeDiscover{rec: discover.Recommendation{ID: id, Place: places.SavedPlace{ID: id, Source: places.SourceOSM, Category: place.Cafe, Version: 1},
		Reasons: []place.Reason{{Code: place.ReasonNewArea}}}}
	ctx := context.WithValue(t.Context(), userKey{}, domain.User{Sub: "sub-a"})
	check := func(name string, response any, err error, want ...string) {
		t.Helper()
		raw, encodeErr := json.Marshal(response)
		if err != nil || encodeErr != nil || fake.sub != "sub-a" {
			t.Fatalf("%s: %v %v %q", name, err, encodeErr, fake.sub)
		}
		for _, part := range want {
			if !strings.Contains(string(raw), part) {
				t.Errorf("%s: %s 없음: %s", name, part, raw)
			}
		}
		fake.sub = ""
	}

	limit, mood := int32(3), gen.NearbyRequestMood("rest")
	nearby, err := HandleDiscoverNearby(ctx, fake, gen.DiscoverNearbyRequestObject{Body: &gen.NearbyRequest{Location: gen.Coordinates{Lat: 43.06, Lng: 141.35}, Mode: "walk", Limit: &limit,
		Mood: &mood, Categories: &[]gen.PlaceCategory{"cafe"}}})
	check("nearby", nearby, err, `"revisit":[]`, `"wished":[]`, `"weather":null`, `"place_id":"g1"`, `"open_now":true`, `"params":{}`, `"attribution":"© OpenStreetMap contributors"`, `"tags":[]`)
	if raw, _ := json.Marshal(nearby); strings.Contains(string(raw), "g2") {
		t.Error("좌표가 없는 Google 장소를 보냄")
	}
	if in := fake.nearby; in.At.Lat != 43.06 || in.Mode != discover.ModeWalk || *in.Limit != 3 || *in.Mood != place.MoodRest || len(in.Categories) != 1 {
		t.Error("nearby 입력이 다름")
	}

	weekend, err := HandleGetWeekendPlan(ctx, fake, gen.GetWeekendPlanRequestObject{})
	check("weekend", weekend, err, `"areas":[]`, `"origin_minutes_limit":180`, `"saturday":"2027-01-02"`, `"reason":"snow_excluded"`, `"snow_cm":32`)
	nights := gen.GetWeekendPlanParamsNights(1)
	if _, err = HandleGetWeekendPlan(ctx, fake, gen.GetWeekendPlanRequestObject{Params: gen.GetWeekendPlanParams{Nights: &nights}}); err != nil || fake.nights != 1 {
		t.Error("nights가 전달되지 않음", err)
	}

	revisits, err := HandleListRevisits(ctx, fake, gen.ListRevisitsRequestObject{})
	check("revisits", revisits, err, `"nextCursor":null`, `"minutes":null`)
	fences, err := HandlePlanGeofences(ctx, fake, gen.PlanGeofencesRequestObject{Body: &gen.GeofenceRequest{Location: gen.Coordinates{Lat: 43, Lng: 141}}})
	check("geofences", fences, err, `"refresh_radius_m":5000`, `"dwell_minutes":5`, `"transition":"dwell"`)
	areas, err := HandleGetVisitedAreas(ctx, fake, gen.GetVisitedAreasRequestObject{Params: gen.GetVisitedAreasParams{Country: "JP"}})
	check("areas", areas, err, `"visited":1`, `"total":1892`, `"spent_minor_jpy":1200`, `"first_on":"2026-01-02"`)

	if _, err = HandleDismissRecommendation(ctx, fake, gen.DismissRecommendationRequestObject{Id: gen.ID(id)}); err != nil || fake.dismissed != id {
		t.Error("장소 번호가 전달되지 않음", err)
	}
	fake.err = domain.ErrNotFound
	if _, err = HandleDismissRecommendation(ctx, fake, gen.DismissRecommendationRequestObject{Id: gen.ID(id)}); err != domain.ErrNotFound {
		t.Error("없는 장소의 오류가 바뀜", err)
	}
}
