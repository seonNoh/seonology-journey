package discover

import (
	"cmp"
	"context"
	"math"
	"slices"
	"sync"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/place"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

var _ UseCases = (*Service)(nil)

const (
	walkRadius = 1_500
	carRadius  = 30_000
	cityMeters = 5_000 // 차로 갈 때 이 거리까지는 시내, 나머지는 교외의 속도로 계산한다

	defaultNearby = 10
	maxNearby     = 50
	maxDiversify  = 60 // 이 수의 상위 후보에서 비슷한 곳이 몰리지 않게 고른다
	maxRouted     = 20 // 실제 이동 시간을 묻는 상위 후보
	maxGoogle     = 10

	neutralWeather = .5 // 예보를 모를 때의 날씨 점수
)

// nearbyCategories는 분류와 기분을 고르지 않았을 때의 분류이다.
var nearbyCategories = []string{place.Restaurant, place.Cafe, place.Bakery, place.Bar, place.Onsen, place.Park, place.Viewpoint,
	place.Museum, place.Attraction, place.ShrineTemple, place.AquariumZoo, place.Waterside, place.Activity, place.Shopping, place.RoadStation}

// allCategories는 요청에서 받을 수 있는 분류이다.
var allCategories = append(slices.Clone(nearbyCategories), place.Grocery, place.Ski, place.Camp, place.Lodging, place.Station, place.Clinic, place.Other)

// googleTypes는 Google 장소 종류 Table A의 값이다. 없는 분류는 Google에서 찾지 않는다.
// https://developers.google.com/maps/documentation/places/web-service/place-types
var googleTypes = map[string][]string{
	place.Restaurant:   {"restaurant"},
	place.Cafe:         {"cafe"},
	place.Bakery:       {"bakery"},
	place.Bar:          {"bar"},
	place.Grocery:      {"grocery_store"},
	place.Shopping:     {"shopping_mall"},
	place.Onsen:        {"public_bath"},
	place.Park:         {"park"},
	place.Viewpoint:    {"observation_deck"},
	place.Museum:       {"museum"},
	place.Attraction:   {"tourist_attraction"},
	place.ShrineTemple: {"shinto_shrine", "buddhist_temple"},
	place.AquariumZoo:  {"aquarium", "zoo"},
	place.Ski:          {"ski_resort"},
	place.Camp:         {"campground"},
	place.Waterside:    {"beach"},
	place.Activity:     {"amusement_park"},
	place.RoadStation:  {"rest_stop"},
}

type nearbyQuery struct {
	at         domain.Point
	mode       Mode
	radius     int
	maxMinutes float64
	categories []string
	indoorOnly bool
	limit      int
}

func newNearbyQuery(in NearbyInput) (nearbyQuery, error) {
	q := nearbyQuery{at: coarse(in.At), mode: in.Mode, maxMinutes: math.Inf(1), limit: defaultNearby, radius: carRadius}
	switch in.Mode {
	case ModeWalk:
		q.radius = walkRadius
	case ModeCar, ModeTransit:
	default:
		return q, discoverInvalid("이동 수단")
	}
	if !in.At.Valid() {
		return q, discoverInvalid("위치")
	}
	if in.Limit != nil {
		if q.limit = *in.Limit; q.limit < 1 || q.limit > maxNearby {
			return q, discoverInvalid("추천 수")
		}
	}
	if in.MaxMinutes != nil {
		if *in.MaxMinutes < 1 {
			return q, discoverInvalid("이동 시간")
		}
		q.maxMinutes = float64(*in.MaxMinutes)
	}
	for _, category := range in.Categories {
		if !slices.Contains(allCategories, category) {
			return q, discoverInvalid("분류")
		}
	}
	q.categories = nearbyCategories
	if in.Mood != nil {
		if q.categories, q.indoorOnly = in.Mood.Categories(); q.categories == nil {
			return q, discoverInvalid("기분")
		}
		if len(in.Categories) > 0 {
			q.categories = slices.DeleteFunc(q.categories, func(c string) bool { return !slices.Contains(in.Categories, c) })
		}
	} else if len(in.Categories) > 0 {
		q.categories = slices.Compact(slices.Sorted(slices.Values(in.Categories)))
	}
	return q, nil
}

// minutes는 직선거리로 어림한 이동 시간이다.
func (q nearbyQuery) minutes(meters int) float64 {
	d := float64(meters)
	if q.mode == ModeWalk {
		return place.Walk.Minutes(d)
	}
	return place.City.Minutes(min(d, cityMeters)) + place.Suburb.Minutes(max(0, d-cityMeters))
}

func (q nearbyQuery) travelScore(minutes float64) float64 {
	if q.mode == ModeWalk {
		return place.Walk.Score(minutes)
	}
	return place.City.Score(minutes)
}

// outside는 외부에서 받은 자료이다. 받지 못한 값은 비어 있다.
type outside struct {
	hours  []HourWeather
	snow   *float64
	google []ports.GooglePlace
}

// Nearby는 저장한 장소를 점수순으로 고른다. 외부 호출은 동시에 실행하며 모두 실패해도 결과를 반환한다.
func (s *Service) Nearby(ctx context.Context, userSub string, in NearbyInput) (NearbyResult, error) {
	q, err := newNearbyQuery(in)
	if err != nil {
		return NearbyResult{}, err
	}
	now := s.local()
	today := dateOf(now)
	area, err := s.Areas.AreaAt(ctx, q.at)
	if err != nil {
		return NearbyResult{}, err
	}
	members, err := s.Candidates.Members(ctx)
	if err != nil {
		return NearbyResult{}, err
	}

	var center *AreaPoint
	if area != nil {
		center = &AreaPoint{Code: area.Code, Center: area.Centroid}
	}
	outer, cancel := context.WithCancel(ctx)
	var calls sync.WaitGroup
	defer calls.Wait() // DB 조회가 실패해 먼저 끝나도 호출이 남지 않게 한다. cancel이 먼저 실행된다
	defer cancel()
	var got outside
	if center != nil && s.Forecast != nil {
		calls.Go(func() {
			got.hours = external(outer, s, "open-meteo", func(ctx context.Context) ([]HourWeather, error) { return s.Forecast.Hourly(ctx, *center) })
		})
	}
	if center != nil && s.Snow != nil && area.CountryCode == domain.CountryJP {
		calls.Go(func() {
			got.snow = external(outer, s, "jma", func(ctx context.Context) (*float64, error) { return s.Snow.SnowDepth(ctx, center.Center) })
		})
	}
	if s.Google != nil {
		calls.Go(func() { got.google = s.searchGoogle(outer, q, localeOf(members, userSub)) })
	}

	candidates, err := s.Candidates.NearbyCandidates(ctx, userSub, q.at, q.radius, q.categories, today)
	if err != nil {
		return NearbyResult{}, err
	}
	taste, err := s.tastes(ctx, members)
	if err != nil {
		return NearbyResult{}, err
	}
	budget, err := s.Candidates.BudgetLeft(ctx, userSub, today)
	if err != nil {
		return NearbyResult{}, err
	}
	var day *Weather
	if center != nil {
		days, err := s.Weathers.Weather(ctx, []string{center.Code}, today, today)
		if err != nil {
			return NearbyResult{}, err
		}
		if list := days[center.Code]; len(list) > 0 {
			day = &list[0]
		}
	}
	calls.Wait()

	scorer := nearbyScorer{q: q, now: now, taste: taste, budget: budget, people: int64(max(1, len(members))), hours: got.hours, day: day}
	result := NearbyResult{Google: got.google}
	if center != nil {
		result.Weather = currentWeather(center.Code, today, day, got)
	}

	var ranked []nearbyItem
	for _, c := range candidates {
		if q.indoorOnly && (c.Indoor == nil || !*c.Indoor) {
			continue
		}
		if item, ok := scorer.score(c, q.minutes(c.DistanceM)); ok {
			ranked = append(ranked, item)
		}
	}
	sortItems(ranked)
	if area != nil {
		ranked = s.routed(ctx, scorer, area.CountryCode, ranked)
	}
	if err := s.fillNearby(ctx, userSub, today, q.limit, ranked, &result); err != nil {
		return NearbyResult{}, err
	}
	return result, nil
}

func localeOf(members []Member, userSub string) string {
	for _, member := range members {
		if member.Sub == userSub {
			return member.Locale
		}
	}
	return ""
}

func (s *Service) searchGoogle(ctx context.Context, q nearbyQuery, locale string) []ports.GooglePlace {
	var types []string
	for _, category := range q.categories {
		types = append(types, googleTypes[category]...)
	}
	if len(types) == 0 || q.indoorOnly { // Google은 실내인지 알려 주지 않는다
		return nil
	}
	return external(ctx, s, "google.nearby", func(ctx context.Context) ([]ports.GooglePlace, error) {
		return s.Google.SearchNearby(ctx, ports.GoogleNearbyQuery{Center: q.at, RadiusM: float64(q.radius), Types: types, Language: locale, Limit: maxGoogle})
	})
}

// currentWeather는 화면에 보일 오늘 날씨이다. 저장한 예보가 없으면 시간별 예보로 만들고,
// 눈은 관측한 적설이 있으면 예상 강설량 대신 넣는다.
func currentWeather(code string, today domain.Date, day *Weather, got outside) *Weather {
	var w Weather
	if day != nil {
		w = *day
	} else {
		w = Weather{AreaCode: code, On: today}
		for _, hour := range got.hours {
			if dateOf(hour.At.In(localZone)) != today {
				continue
			}
			if hour.Temp != nil {
				if w.TempMax == nil || *hour.Temp > *w.TempMax {
					w.TempMax = hour.Temp
				}
				if w.TempMin == nil || *hour.Temp < *w.TempMin {
					w.TempMin = hour.Temp
				}
			}
			if hour.RainProb != nil && (w.RainProb == nil || *hour.RainProb > *w.RainProb) {
				w.RainProb = hour.RainProb
			}
		}
	}
	if got.snow != nil {
		w.SnowCM = got.snow
	}
	if day == nil && w.TempMax == nil && w.RainProb == nil && w.SnowCM == nil {
		return nil
	}
	return &w
}

// nearbyItem의 saved는 직선거리로 계산한 값이다. Google에서 받은 이동 시간은 저장할 수 없으므로 DB에는 이 값을 쓴다.
type nearbyItem struct {
	candidate Candidate
	minutes   float64
	score     float64
	reasons   []place.Reason
	openUntil *string
	saved     SavedRecommendation
}

func sortItems(items []nearbyItem) {
	slices.SortStableFunc(items, func(a, b nearbyItem) int {
		return cmp.Or(cmp.Compare(b.score, a.score), cmp.Compare(a.candidate.DistanceM, b.candidate.DistanceM))
	})
}

type nearbyScorer struct {
	q      nearbyQuery
	now    time.Time
	taste  *tastes
	budget *int64
	people int64
	hours  []HourWeather
	day    *Weather
}

// conditions는 그 시각의 비 올 확률(0~1)과 기온이다. 시간별 예보가 없으면 하루 예보를 쓴다.
func (n nearbyScorer) conditions(at time.Time) (rain, temp float64, ok bool) {
	for _, hour := range n.hours {
		if !at.Before(hour.At) && at.Before(hour.At.Add(time.Hour)) && hour.Temp != nil && hour.RainProb != nil {
			return float64(*hour.RainProb) / 100, *hour.Temp, true
		}
	}
	if d := n.day; d != nil && d.RainProb != nil && d.TempMax != nil && d.TempMin != nil {
		return float64(*d.RainProb) / 100, (*d.TempMax + *d.TempMin) / 2, true
	}
	return 0, 0, false
}

// score는 쉬는 날, 「그만」으로 평가한 곳, 정한 시간보다 먼 곳이면 거짓을 반환한다.
func (n nearbyScorer) score(c Candidate, minutes float64) (nearbyItem, bool) {
	if minutes > n.q.maxMinutes {
		return nearbyItem{}, false
	}
	arrive := n.now.Add(time.Duration(minutes * float64(time.Minute)))
	season := seasonOf(c.Category, c.Geom, n.now)
	facts := place.NearbyFacts{Minutes: minutes, Mode: string(n.q.mode), Today: n.now, Season: season, BothAgain: c.BothAgain,
		Indoor: c.Indoor != nil && *c.Indoor, Unstamped: c.Category == place.RoadStation && c.Visits == 0, NewArea: c.NewArea}
	if c.WishedBy != nil {
		facts.WishedBy = *c.WishedBy
	}
	if c.LastOn != nil {
		last := dayOf(*c.LastOn)
		facts.LastVisit = &last
	}

	item := nearbyItem{candidate: c, minutes: minutes}
	scores := place.NearbyScores{Travel: n.q.travelScore(minutes), Weather: neutralWeather, Taste: n.taste.of(c.Category)}
	var left *int
	if c.OpeningHours != nil {
		if hours, ok := parseHours(*c.OpeningHours); ok {
			if state, closes := hours.at(arrive); state != hoursUnknown {
				value := 0
				if state == hoursOpen {
					value = int(closes.Sub(arrive) / time.Minute)
				}
				left = &value
				// 지금도 열려 있을 때만 「영업 중」으로 보여 준다. 하루 넘게 이어서 여는 곳은 마감을 적지 않는다.
				if nowState, _ := hours.at(n.now); state == hoursOpen && nowState == hoursOpen && closes.Sub(n.now) < 24*time.Hour {
					facts.OpenUntil = closes.Format("15:04")
					item.openUntil = &facts.OpenUntil
				}
			}
		}
	}
	var ok bool
	if scores.Open, ok = place.OpenScore(left); !ok {
		return nearbyItem{}, false
	}
	if rain, temp, ok := n.conditions(arrive); ok {
		facts.Rain = rain
		scores.Weather = place.WeatherScore(place.ExposureOf(c.Category, c.Indoor), rain, temp)
	}
	scores.Budget = place.BudgetScore(nil, 0)
	if c.SpendPerPersonJPY != nil && n.budget != nil {
		cost := *c.SpendPerPersonJPY * n.people
		scores.Budget = place.BudgetScore(&cost, *n.budget)
		facts.WithinBudget = cost <= *n.budget
	}
	if scores.Novelty, ok = c.history(n.now, season).Novelty(); !ok {
		return nearbyItem{}, false
	}
	item.score, item.reasons = scores.Total(), place.NearbyReasons(scores, facts)
	item.saved = SavedRecommendation{PlaceID: c.PlaceID, Score: item.score, Reasons: item.reasons}
	return item, true
}

// routed는 상위 20곳의 이동 시간을 실제 경로로 바꿔 다시 계산한다. 받지 못한 곳은 어림값을 그대로 쓴다.
func (s *Service) routed(ctx context.Context, scorer nearbyScorer, country domain.CountryCode, items []nearbyItem) []nearbyItem {
	mode := domain.TransitCar
	switch scorer.q.mode {
	case ModeWalk:
		mode = domain.TransitWalk
	case ModeTransit:
		return items
	}
	// 경로 조회는 일본만 지원한다.
	if s.Routes == nil || len(items) == 0 || country != domain.CountryJP {
		return items
	}
	count := min(len(items), maxRouted)
	query := ports.RouteMatrixQuery{CountryCode: country, Origin: scorer.q.at, Mode: mode}
	for _, item := range items[:count] {
		query.Destinations = append(query.Destinations, item.candidate.Geom)
	}
	elements := external(ctx, s, "google.matrix", func(ctx context.Context) ([]ports.RouteMatrixElement, error) {
		return s.Routes.ComputeRouteMatrix(ctx, query)
	})
	if len(elements) != count {
		return items
	}
	result := make([]nearbyItem, 0, len(items))
	for i, item := range items {
		if i < count && elements[i].DurationMin != nil {
			saved := item.saved
			var ok bool
			if item, ok = scorer.score(item.candidate, float64(*elements[i].DurationMin)); !ok {
				continue
			}
			item.saved = saved
		}
		result = append(result, item)
	}
	sortItems(result)
	return result
}

// fillNearby는 다녀온 곳, 찜한 곳, 새로운 곳으로 나눠 고르고 장소의 내용을 붙인다.
func (s *Service) fillNearby(ctx context.Context, userSub string, on domain.Date, limit int, ranked []nearbyItem, result *NearbyResult) error {
	groups := make([][]nearbyItem, 3)
	for _, item := range ranked {
		group := 2
		switch {
		case item.candidate.Visits > 0:
			group = 0
		case item.candidate.Wished:
			group = 1
		}
		if len(groups[group]) < maxDiversify {
			groups[group] = append(groups[group], item)
		}
	}
	var ids []domain.ID
	for i, group := range groups {
		groups[i] = place.Diversify(group, limit, func(item nearbyItem) float64 { return item.score }, func(a, b nearbyItem) float64 {
			return place.PlaceSimilarity(a.candidate.Category == b.candidate.Category,
				metersBetween(a.candidate.Geom, b.candidate.Geom) <= place.SimilarMeters)
		})
		for _, item := range groups[i] {
			ids = append(ids, item.candidate.PlaceID)
		}
	}
	found, err := s.Places.PlacesByID(ctx, userSub, ids)
	if err != nil {
		return err
	}
	var saved []SavedRecommendation
	for i, target := range []*[]Recommendation{&result.Revisit, &result.Wished, &result.New} {
		for _, item := range groups[i] {
			value, ok := found[item.candidate.PlaceID]
			if !ok {
				continue
			}
			value.DistanceM = &item.candidate.DistanceM
			if item.saved.ID, err = discoverID(); err != nil {
				return err
			}
			saved = append(saved, item.saved)
			minutes := max(1, int(math.Round(item.minutes)))
			*target = append(*target, Recommendation{ID: item.saved.ID, Place: value, Score: item.score, Reasons: item.reasons,
				Minutes: &minutes, OpenUntil: item.openUntil})
		}
	}
	return s.Tx.WithinTx(ctx, func(ctx context.Context) error { return s.Recommendations.ReplaceNearby(ctx, userSub, on, saved) })
}
