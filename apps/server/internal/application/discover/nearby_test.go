package discover

import (
	"errors"
	"math"
	"slices"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/place"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// 2027-05-20은 목요일이고 벚꽃과 단풍의 시기가 아니다.
const noon = "2027-05-20 12:00"

func at(meters float64) domain.Point {
	return domain.Point{Lat: sapporo.Lat + meters/111_195, Lng: sapporo.Lng}
}

func cafe(n byte, meters int) Candidate {
	return Candidate{PlaceID: placeID(n), Category: place.Cafe, Indoor: ptr(true), Geom: at(float64(meters)), DistanceM: meters}
}

func walk() NearbyInput { return NearbyInput{At: sapporo, Mode: ModeWalk} }

// 외부 서비스가 모두 실패하거나 연결되지 않아도 저장한 장소로 추천해야 한다.
func TestNearbyWithoutExternalServices(t *testing.T) {
	w := newWorld()
	w.down = true
	w.candidates = []Candidate{cafe(1, 500)}
	service := w.service(t, noon)
	bare := *service
	bare.Forecast, bare.Snow, bare.Google, bare.Routes, bare.Push = nil, nil, nil, nil, nil
	for name, s := range map[string]*Service{"실패": service, "연결 없음": &bare} {
		result, err := s.Nearby(t.Context(), me, walk())
		if err != nil || len(result.New) != 1 || len(result.Google) != 0 || result.Weather != nil {
			t.Fatalf("%s: %v %d", name, err, len(result.New))
		}
		// 걷기 8.4분, 영업시간과 날씨와 예산은 모름, 취향 0.625, 처음 가는 곳
		want := .25*math.Exp(-500*1.35/80/12) + .15*.5 + .15*.5 + .1*.6 + .2*.625 + .15*.6
		if got := result.New[0]; math.Abs(got.Score-want) > 1e-9 || *got.Minutes != 8 || *got.Place.DistanceM != 500 {
			t.Errorf("%s: 점수 %f, 기대 %f", name, got.Score, want)
		}
	}
}

// 설계서의 예시. 걸어서 8분, 영업 중, 실내, 비 10%, 예산 안, 처음 가는 카페이며 별점이 없어 취향만 0.625이다.
func TestNearbyScoresAndReasons(t *testing.T) {
	w := newWorld()
	c := cafe(1, 500)
	c.OpeningHours, c.SpendPerPersonJPY = ptr("09:00-21:00"), ptr(int64(1500))
	w.candidates, w.budget = []Candidate{c}, ptr(int64(3000))
	w.hours["01101"] = []HourWeather{{At: clock(t, noon), Temp: ptr(18.0), RainProb: ptr(10)}}
	w.snow = ptr(0.0)
	w.google = []ports.GooglePlace{{ID: "b"}, {ID: "a"}}
	result, err := w.service(t, noon).Nearby(t.Context(), me, NearbyInput{At: domain.Point{Lat: 43.0620049, Lng: 141.3540049}, Mode: ModeWalk})
	if err != nil || len(result.New) != 1 {
		t.Fatal(err, len(result.New))
	}
	got := result.New[0]
	want := .25*math.Exp(-500*1.35/80/12) + .15 + .15*.73 + .1 + .2*.625 + .15*.6
	if math.Abs(got.Score-want) > 1e-9 || got.OpenUntil == nil || *got.OpenUntil != "21:00" {
		t.Errorf("점수 %f, 기대 %f", got.Score, want)
	}
	if !slices.Equal(codes(got.Reasons), []place.ReasonCode{place.ReasonOpenNow, place.ReasonNear}) {
		t.Errorf("이유 %v", codes(got.Reasons))
	}
	if result.Weather == nil || *result.Weather.RainProb != 10 || *result.Weather.SnowCM != 0 {
		t.Error("시간별 예보로 오늘 날씨를 만들지 않음")
	}
	if len(result.Google) != 2 || result.Google[0].ID != "b" {
		t.Error("Google 결과의 순서가 바뀜")
	}
	if w.googleQuery.Center != (domain.Point{Lat: 43.062, Lng: 141.354}) || w.googleQuery.Language != "ko" {
		t.Error("Google에 보낸 위치를 줄이지 않음")
	}
	// 날씨 서비스에는 시·군·구의 중심만 보낸다.
	if len(w.sent) != 1 || w.sent[0] != (domain.Point{Lat: 43.03, Lng: 141.3}) {
		t.Error("현재 위치를 날씨 서비스에 보냄")
	}
}

func TestNearbyGroupsAndExcludes(t *testing.T) {
	w := newWorld()
	visited, wished, closed, never, outdoor, far := cafe(1, 100), cafe(2, 200), cafe(3, 10), cafe(4, 10), cafe(5, 300), cafe(6, 1400)
	visited.Visits, visited.LastOn, visited.Stars = 2, ptr(domain.Date("2027-01-10")), ptr(5.0)
	wished.Wished, wished.WishedBy = true, ptr("선")
	closed.OpeningHours = ptr("Th off; Fr-We 10:00-20:00")
	never.Again = ptr(-1)
	outdoor.Indoor = nil
	w.candidates = []Candidate{visited, wished, closed, never, outdoor, far}
	in := walk()
	in.MaxMinutes = ptr(15)
	result, err := w.service(t, noon).Nearby(t.Context(), me, in)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ids(result.Revisit), []domain.ID{placeID(1)}) || !slices.Equal(ids(result.Wished), []domain.ID{placeID(2)}) || !slices.Equal(ids(result.New), []domain.ID{placeID(5)}) {
		t.Errorf("묶음이 다름: %v %v %v", ids(result.Revisit), ids(result.Wished), ids(result.New))
	}
	if !slices.Contains(codes(result.Wished[0].Reasons), place.ReasonWish) {
		t.Errorf("찜한 이유가 없음: %v", codes(result.Wished[0].Reasons))
	}
	if len(w.nearbySaved) != 3 || w.nearbySaved[0].ID != result.Revisit[0].ID {
		t.Error("보여 준 추천을 저장하지 않음")
	}

	// 「비」는 실내로 표시된 곳만 남긴다.
	in.Mood = ptr(place.MoodRain)
	if result, err = w.service(t, noon).Nearby(t.Context(), me, in); err != nil || len(result.New) != 0 || len(result.Wished) != 1 || len(result.Google) != 0 {
		t.Error("실내가 아닌 곳이 남음", err)
	}
	in.Categories = []string{place.Onsen}
	if _, err = w.service(t, noon).Nearby(t.Context(), me, in); err != nil || !slices.Equal(w.nearbyQuery.categories, []string{place.Onsen}) {
		t.Error("기분과 분류를 함께 적용하지 않음", err, w.nearbyQuery.categories)
	}
}

// Google에서 받은 이동 시간은 화면에만 쓰고 저장하지 않는다.
func TestNearbyRoutesAreNotSaved(t *testing.T) {
	w := newWorld()
	w.candidates = []Candidate{cafe(1, 500), cafe(2, 900)}
	w.matrix = func(query ports.RouteMatrixQuery) []ports.RouteMatrixElement {
		if query.Mode != domain.TransitWalk || len(query.Destinations) != 2 {
			t.Error("경로 요청이 다름")
		}
		return []ports.RouteMatrixElement{{DurationMin: ptr(40)}, {}}
	}
	result, err := w.service(t, noon).Nearby(t.Context(), me, walk())
	if err != nil || !slices.Equal(ids(result.New), []domain.ID{placeID(2), placeID(1)}) || *result.New[1].Minutes != 40 || *result.New[0].Minutes != 15 {
		t.Fatal("실제 시간으로 다시 정렬하지 않음", err)
	}
	for _, saved := range w.nearbySaved {
		for _, reason := range saved.Reasons {
			if reason.Params["min"] == "40" {
				t.Error("Google의 이동 시간을 저장함")
			}
		}
		if saved.PlaceID == placeID(1) && saved.Score <= result.New[1].Score {
			t.Error("Google의 이동 시간으로 계산한 점수를 저장함")
		}
	}
}

func TestNearbyInputs(t *testing.T) {
	w := newWorld()
	for name, change := range map[string]func(*NearbyInput){
		"수단": func(in *NearbyInput) { in.Mode = "fly" }, "위치": func(in *NearbyInput) { in.At.Lat = 91 },
		"수": func(in *NearbyInput) { in.Limit = ptr(0) }, "시간": func(in *NearbyInput) { in.MaxMinutes = ptr(0) },
		"분류": func(in *NearbyInput) { in.Categories = []string{"office"} }, "기분": func(in *NearbyInput) { in.Mood = ptr(place.Mood("sad")) },
	} {
		in := walk()
		change(&in)
		if _, err := w.service(t, noon).Nearby(t.Context(), me, in); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
	q, _ := newNearbyQuery(NearbyInput{At: sapporo, Mode: ModeCar})
	if q.radius != carRadius || math.Abs(q.minutes(5000)-16.2) > 1e-9 || math.Abs(q.minutes(15000)-32.4) > 1e-9 {
		t.Error("차의 이동 시간이 다름", q.minutes(5000), q.minutes(15000))
	}
}

func TestRevisits(t *testing.T) {
	w := newWorld()
	visit := func(n byte, category string, days int, stars float64) Candidate {
		last := dateOf(clock(t, noon).AddDate(0, 0, -days))
		return Candidate{PlaceID: placeID(n), Category: category, Geom: sapporo, Visits: 1, LastOn: &last, Stars: &stars}
	}
	yesterday := visit(3, place.Cafe, 1, 5)
	yesterday.Wished = true
	w.candidates = []Candidate{visit(1, place.Cafe, 23, 4.5), visit(2, place.Cafe, 24, 4.5), yesterday, visit(4, place.Cafe, 200, 5), visit(5, place.Cafe, 200, 5)}
	service := w.service(t, noon)
	page, err := service.ListRevisits(t.Context(), me, ports.PageRequest{Limit: ptr(2)})
	if err != nil || !slices.Equal(ids(page.Items), []domain.ID{placeID(4), placeID(5)}) || page.NextCursor == nil {
		t.Fatal(err, ids(page.Items))
	}
	if !slices.Contains(codes(page.Items[0].Reasons), place.ReasonLongAgo) {
		t.Error("오래된 이유가 없음")
	}
	// 카페는 별점 4.5이면 23.07일을 넘긴 24일째부터 나온다. 자정이 지나도 첫 쪽의 날짜로 이어진다.
	service.Now = func() time.Time { return clock(t, noon).AddDate(0, 0, 1) }
	page, err = service.ListRevisits(t.Context(), me, ports.PageRequest{Limit: ptr(2), Cursor: page.NextCursor})
	if err != nil || !slices.Equal(ids(page.Items), []domain.ID{placeID(2)}) || page.NextCursor != nil {
		t.Fatal(err, ids(page.Items))
	}
	for _, bad := range []ports.PageRequest{{Limit: ptr(0)}, {Limit: ptr(101)}, {Cursor: ptr("x")}} {
		if _, err := service.ListRevisits(t.Context(), me, bad); !errors.Is(err, domain.ErrValidation) {
			t.Error(err)
		}
	}
}

func TestDismissForFourteenDays(t *testing.T) {
	w := newWorld()
	if err := w.service(t, noon).Dismiss(t.Context(), me, placeID(1)); err != nil || w.dismissedUntil != "2027-06-03" {
		t.Error(err, w.dismissedUntil)
	}
}

func TestGeofences(t *testing.T) {
	w := newWorld()
	for i, kind := range []GeofenceKind{GeofenceRoadStation, GeofenceRevisit, GeofenceWish, GeofenceToday} {
		for n := range 40 {
			w.fences = append(w.fences, GeofenceCandidate{Kind: kind, RefID: placeID(byte(i*40 + n)), Category: place.Cafe})
		}
	}
	plan, err := w.service(t, noon).PlanGeofences(t.Context(), me, GeofenceInput{At: sapporo, Limit: ptr(100)})
	if err != nil || len(plan.Items) != 95 || plan.RefreshRadiusM != 5000 || !plan.ExpiresAt.Equal(clock(t, "2027-05-21 00:00")) {
		t.Fatal(err, len(plan.Items))
	}
	type rule struct {
		count, radius int
		transition    Transition
		dwell         bool
	}
	got, seen := map[GeofenceKind]rule{}, map[string]bool{}
	for _, item := range plan.Items {
		got[item.Kind] = rule{got[item.Kind].count + 1, item.RadiusM, item.Transition, item.DwellMinutes != nil}
		seen[item.ID] = true
	}
	for kind, want := range map[GeofenceKind]rule{GeofenceToday: {30, 150, TransitionEnter, false}, GeofenceWish: {30, 200, TransitionEnter, false},
		GeofenceRevisit: {20, 150, TransitionEnter, true}, GeofenceRoadStation: {15, 200, TransitionDwell, true}} {
		if got[kind] != want {
			t.Errorf("%s: %+v", kind, got[kind])
		}
	}
	if len(seen) != 95 {
		t.Error("구역 번호가 겹침")
	}
	if plan, _ = w.service(t, noon).PlanGeofences(t.Context(), me, GeofenceInput{At: sapporo, Limit: ptr(10)}); len(plan.Items) != 10 || plan.Items[9].Kind != GeofenceToday {
		t.Error("수가 모자랄 때 오늘 일정을 먼저 남기지 않음")
	}
	if _, err = w.service(t, noon).PlanGeofences(t.Context(), me, GeofenceInput{At: sapporo, Limit: ptr(0)}); !errors.Is(err, domain.ErrValidation) {
		t.Error(err)
	}
}

func TestWorthReturning(t *testing.T) {
	yesterday := domain.Date("2027-05-19")
	for _, tc := range []struct {
		c    Candidate
		want bool
	}{
		{Candidate{Category: place.Cafe, Visits: 3, LastOn: &yesterday}, true},
		{Candidate{Category: place.Cafe, Visits: 1, LastOn: &yesterday, Stars: ptr(5.0), Wished: true}, false},
		{Candidate{Category: place.Cafe, Visits: 1, LastOn: ptr(domain.Date("2027-01-01")), Stars: ptr(5.0)}, true},
		{Candidate{Category: place.Cafe, Visits: 9, LastOn: &yesterday, Again: ptr(-1)}, false},
	} {
		if got := tc.c.WorthReturning("2027-05-20"); got != tc.want {
			t.Errorf("방문 %d회: %t", tc.c.Visits, got)
		}
	}
}

func TestVisitedAreasCountry(t *testing.T) {
	service := newWorld().service(t, noon)
	areas, err := service.VisitedAreas(t.Context(), me, domain.CountryJP)
	if err != nil || areas.BoundariesURL != "https://journey.example/areas/" || areas.Country != domain.CountryJP {
		t.Error(err)
	}
	if _, err = service.VisitedAreas(t.Context(), me, "OTHER"); !errors.Is(err, domain.ErrValidation) {
		t.Error(err)
	}
}
