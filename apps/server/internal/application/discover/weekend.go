package discover

import (
	"cmp"
	"context"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/place"
)

const (
	dayMinutes       = 180 // 이동 점수가 0이 되는 편도 시간. 당일
	overnightMinutes = 360 // 1박

	weekendAreas     = 5
	maxExcluded      = 10 // 눈 때문에 뺀 지역 가운데 점수가 높은 곳만 보여 준다
	hourlyShortlist  = 30 // 낮 시간의 예보를 따로 묻는 상위 지역
	hourlyParallel   = 8
	hourlyTotalLimit = 20 * time.Second

	goodDay     = .6     // 이 점수부터 나들이하기 좋은 날씨로 본다
	maxLegMeter = 30_000 // 반나절 코스에서 다음 장소까지의 직선거리
	daytimeFrom = 9
	daytimeTo   = 17
	wholeCourse = 9 // rank에 들어가는 코스의 최대 장소 수
)

// sightCategories는 볼거리 점수에 넣는 분류이다.
var sightCategories = []string{place.Attraction, place.Museum, place.AquariumZoo, place.Activity, place.Viewpoint, place.Park,
	place.ShrineTemple, place.Waterside, place.Onsen, place.Ski, place.Camp}

// weekendCategories에는 코스에만 쓰는 분류도 들어간다.
var weekendCategories = append(slices.Clone(sightCategories), place.Cafe, place.Restaurant, place.RoadStation)

func minutesLimit(nights int) int {
	if nights == 0 {
		return dayMinutes
	}
	return overnightMinutes
}

// weekendOf는 이번 주말의 토요일이다. 일요일에는 어제이다.
func weekendOf(day time.Time) domain.Date {
	if day.Weekday() == time.Sunday {
		return dateOf(day.AddDate(0, 0, -1))
	}
	return dateOf(day.AddDate(0, 0, int(time.Saturday-day.Weekday())))
}

func nextDay(date domain.Date) domain.Date { return dateOf(dayOf(date).AddDate(0, 0, 1)) }

// origin은 집의 위치와 시·군·구이다.
type origin struct {
	at   *domain.Point
	area string
}

func (s *Service) origin(ctx context.Context) (origin, error) {
	home, err := s.Candidates.Home(ctx)
	if err != nil || home == nil {
		return origin{}, err
	}
	area, err := s.Areas.AreaAt(ctx, *home)
	if err != nil {
		return origin{}, err
	}
	result := origin{at: home}
	if area != nil {
		result.area = area.Code
	}
	return result, nil
}

// landmass는 차로 오갈 수 있는 땅의 구분이다. 직선거리의 어림값은 바다를 구분하지 못한다.
func landmass(code string) string {
	for _, prefix := range []string{"01", "47", "KR-50", "KR-"} {
		if strings.HasPrefix(code, prefix) {
			return prefix
		}
	}
	return "JP"
}

// drive는 겨울 배율을 한 번 곱한 편도 시간이다. 이동 시간 표에도 없고 집 위치도 모르면 거짓이다.
func (o origin) drive(area AreaCandidate, month time.Month) (float64, bool) {
	var minutes float64
	switch {
	case area.Minutes != nil:
		minutes = float64(*area.Minutes)
	case o.at == nil, o.area != "" && landmass(o.area) != landmass(area.Code):
		return 0, false
	default:
		minutes = place.DriveFallback(metersBetween(*o.at, area.Center))
	}
	return minutes * place.WinterFactor(month), true
}

// weekendArea는 점수를 계산하는 중인 지역이다.
type weekendArea struct {
	*AreaCandidate
	minutes float64
	scores  place.WeekendScores
	days    []domain.Date // 점수에 넣은 날. 하루만 좋으면 그날만 들어간다
	snowCM  float64
	facts   place.WeekendFacts
	sights  float64
}

func (a *weekendArea) total() float64 {
	score, _ := a.scores.Total(a.snowCM)
	return score
}

func sortAreas(areas []*weekendArea) {
	slices.SortFunc(areas, func(a, b *weekendArea) int {
		return cmp.Or(cmp.Compare(b.total(), a.total()), cmp.Compare(a.Code, b.Code))
	})
}

// dayWeather는 하루 예보의 날씨 점수이다. 낮의 기온은 최고와 평균의 중간으로 어림한다.
func dayWeather(w Weather) (float64, bool) {
	if w.RainProb == nil || w.TempMax == nil || w.TempMin == nil {
		return 0, false
	}
	return place.WeatherScore(place.Outdoor, float64(*w.RainProb)/100, (3**w.TempMax+*w.TempMin)/4), true
}

// daytimeWeather는 그날 9~17시의 날씨 점수를 평균한 값이다.
func daytimeWeather(hours []HourWeather, day domain.Date) (float64, bool) {
	var sum float64
	count := 0
	for _, hour := range hours {
		at := hour.At.In(localZone)
		if dateOf(at) != day || at.Hour() < daytimeFrom || at.Hour() >= daytimeTo || hour.RainProb == nil || hour.Temp == nil {
			continue
		}
		sum += place.WeatherScore(place.Outdoor, float64(*hour.RainProb)/100, *hour.Temp)
		count++
	}
	return sum / float64(max(1, count)), count > 0
}

// goodDays는 점수에 넣을 날이다. 이틀 가운데 하루만 좋으면 그날만 반환하고 only가 참이다.
func goodDays(forecast []Weather, saturday domain.Date) (days []domain.Date, only bool) {
	both := []domain.Date{saturday, nextDay(saturday)}
	known := 0
	for _, w := range forecast {
		if score, ok := dayWeather(w); ok && slices.Contains(both, w.On) {
			known++
			if score >= goodDay {
				days = append(days, w.On)
			}
		}
	}
	if known == len(both) && len(days) == 1 {
		return days, true
	}
	return both, false
}

// weatherScore는 days의 점수를 평균한다. 예보가 하루도 없으면 중립값이다.
func weatherScore(days []domain.Date, score func(domain.Date) (float64, bool)) float64 {
	var sum float64
	count := 0
	for _, day := range days {
		if value, ok := score(day); ok {
			sum += value
			count++
		}
	}
	if count == 0 {
		return neutralWeather
	}
	return sum / float64(count)
}

// computeWeekend는 당일과 1박을 계산해 저장한다.
func (s *Service) computeWeekend(ctx context.Context, saturday domain.Date) ([]SavedWeekend, error) {
	from, err := s.origin(ctx)
	if err != nil {
		return nil, err
	}
	candidates, err := s.Candidates.WeekendCandidates(ctx, weekendCategories)
	if err != nil {
		return nil, err
	}
	members, err := s.Candidates.Members(ctx)
	if err != nil {
		return nil, err
	}
	taste, err := s.tastes(ctx, members)
	if err != nil {
		return nil, err
	}
	codes := make([]string, len(candidates))
	for i, c := range candidates {
		codes[i] = c.Code
	}
	forecast, err := s.Weathers.Weather(ctx, codes, saturday, nextDay(saturday))
	if err != nil {
		return nil, err
	}

	plans := make([][]*weekendArea, 2)
	for nights := range plans {
		plans[nights] = scoreAreas(candidates, from, taste, forecast, saturday, nights)
	}
	s.refineWeather(ctx, plans)

	var result []SavedWeekend
	for nights, areas := range plans {
		plan, err := pickWeekend(areas, taste, saturday, nights)
		if err != nil {
			return nil, err
		}
		plan.ComputedAt = s.Now()
		if err := s.Tx.WithinTx(ctx, func(ctx context.Context) error { return s.Recommendations.SaveWeekend(ctx, plan) }); err != nil {
			return nil, err
		}
		result = append(result, plan)
	}
	return result, nil
}

func scoreAreas(candidates []AreaCandidate, from origin, taste *tastes, forecast map[string][]Weather, saturday domain.Date, nights int) []*weekendArea {
	day := dayOf(saturday)
	var areas []*weekendArea
	for i := range candidates {
		c := &candidates[i]
		minutes, ok := from.drive(*c, day.Month())
		if !ok || minutes > float64(minutesLimit(nights)) {
			continue
		}
		days, only := goodDays(forecast[c.Code], saturday)
		if only && nights > 0 && place.WeekendTravelScore(minutes, 0) > 0 {
			continue // 하루만 좋은 가까운 지역은 당일로만 제안한다
		}
		area := &weekendArea{AreaCandidate: c, minutes: minutes, days: days}
		if nights > 0 {
			area.days = []domain.Date{saturday, nextDay(saturday)}
		}
		for _, w := range forecast[c.Code] {
			if w.SnowCM != nil {
				area.snowCM += *w.SnowCM
			}
		}
		area.facts = place.WeekendFacts{Minutes: minutes, Today: day, Unstamped: c.Stamped != nil && !*c.Stamped}
		if kind, ok := place.SeasonAt(place.Point(c.Center), day); ok {
			area.facts.Season = kind
		}
		var sinceVisit *int
		if c.LastOn != nil {
			last, passed := dayOf(*c.LastOn), daysBetween(*c.LastOn, saturday)
			area.facts.LastVisit, sinceVisit = &last, &passed
		}
		var sights []float64
		bothWished := false
		for _, p := range c.Places {
			bothWished = bothWished || p.LikedCount >= 2
			if novelty, ok := p.History.Novelty(); ok && slices.Contains(sightCategories, p.Category) {
				sights = append(sights, taste.of(p.Category)*novelty)
			}
		}
		area.sights = place.SumPlaces(sights)
		area.scores = place.WeekendScores{
			Travel:  place.WeekendTravelScore(minutes, nights),
			Visited: place.VisitedScore(sinceVisit),
			Extra:   place.ExtraScore(area.facts.Season != "", area.facts.Unstamped, bothWished),
			Weather: weatherScore(area.days, func(day domain.Date) (float64, bool) {
				for _, w := range forecast[c.Code] {
					if w.On == day {
						return dayWeather(w)
					}
				}
				return 0, false
			}),
		}
		areas = append(areas, area)
	}
	sums := make([]float64, len(areas))
	for i, area := range areas {
		sums[i] = area.sights
	}
	for i, score := range place.NormalizePlaces(sums) {
		areas[i].scores.Places = score
	}
	sortAreas(areas)
	return areas
}

// refineWeather는 상위 지역의 날씨 점수를 낮 시간의 예보로 바꾼다. 받지 못한 지역은 하루 예보의 점수를 쓴다.
func (s *Service) refineWeather(ctx context.Context, plans [][]*weekendArea) {
	if s.Forecast == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, hourlyTotalLimit)
	defer cancel()
	shortlist := map[string][]*weekendArea{}
	for _, areas := range plans {
		for _, area := range areas[:min(len(areas), hourlyShortlist)] {
			shortlist[area.Code] = append(shortlist[area.Code], area)
		}
	}
	slots := make(chan struct{}, hourlyParallel)
	var calls sync.WaitGroup
	for _, areas := range shortlist {
		calls.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			hours := external(ctx, s, "open-meteo", func(ctx context.Context) ([]HourWeather, error) { return s.Forecast.Hourly(ctx, areas[0].AreaPoint) })
			for _, area := range areas {
				daytime := func(day domain.Date) (float64, bool) { return daytimeWeather(hours, day) }
				if !slices.ContainsFunc(area.days, func(day domain.Date) bool { _, ok := daytime(day); return !ok }) {
					area.scores.Weather = weatherScore(area.days, daytime)
				}
			}
		})
	}
	calls.Wait()
	for _, areas := range plans {
		sortAreas(areas)
	}
}

// pickWeekend는 상위 5곳과 눈 때문에 뺀 곳을 고른다. 홋카이도에서는 진흥국이 서로 다르다.
func pickWeekend(areas []*weekendArea, taste *tastes, saturday domain.Date, nights int) (SavedWeekend, error) {
	plan := SavedWeekend{Saturday: saturday, Nights: nights}
	var snowy []*weekendArea
	regions := map[string]bool{}
	for _, area := range areas {
		snow, hasSnow := place.SnowReason(area.snowCM)
		if snow.Code == place.ReasonSnowExcluded {
			snowy = append(snowy, area)
			continue
		}
		if len(plan.Areas) == weekendAreas {
			continue
		}
		if area.Subregion != nil && landmass(area.Code) == "01" {
			if regions[*area.Subregion] {
				continue
			}
			regions[*area.Subregion] = true
		}
		id, err := discoverID()
		if err != nil {
			return plan, err
		}
		reasons := place.WeekendReasons(area.scores, area.facts)
		if hasSnow {
			reasons = append(reasons, snow)
		}
		plan.Areas = append(plan.Areas, SavedArea{ID: id, AreaCode: area.Code, Score: area.total(), Reasons: reasons, PlaceIDs: course(*area.AreaCandidate, taste)})
	}
	dry := func(area *weekendArea) float64 { score, _ := area.scores.Total(0); return score }
	slices.SortStableFunc(snowy, func(a, b *weekendArea) int { return cmp.Compare(dry(b), dry(a)) })
	for _, area := range snowy[:min(len(snowy), maxExcluded)] {
		id, err := discoverID()
		if err != nil {
			return plan, err
		}
		snow, _ := place.SnowReason(area.snowCM)
		plan.Excluded = append(plan.Excluded, SavedArea{ID: id, AreaCode: area.Code, Score: dry(area), Reasons: []place.Reason{snow}})
	}
	return plan, nil
}

// course는 카페, 볼거리, 점심, 온천, 도로 휴게소를 가까운 순서로 이은 반나절 코스이다.
// 점수가 가장 높은 볼거리를 먼저 정하고, 카페는 그 가까이에서, 나머지는 바로 앞 장소의 가까이에서 고른다.
func course(area AreaCandidate, taste *tastes) []domain.ID {
	value := func(p AreaPlace) float64 {
		novelty, ok := p.History.Novelty()
		if !ok {
			return -1
		}
		return taste.of(p.Category) * novelty
	}
	var sight *AreaPlace
	for i, p := range area.Places {
		// 온천은 코스에 따로 들어간다.
		if p.Category == place.Onsen || !slices.Contains(sightCategories, p.Category) || value(p) < 0 {
			continue
		}
		if sight == nil || value(p) > value(*sight) {
			sight = &area.Places[i]
		}
	}
	nearest := func(category string, to domain.Point) *AreaPlace {
		var found *AreaPlace
		best := float64(maxLegMeter)
		for i, p := range area.Places {
			if p.Category != category || value(p) < 0 {
				continue
			}
			if meters := metersBetween(p.Geom, to); meters <= best {
				found, best = &area.Places[i], meters
			}
		}
		return found
	}
	at := area.Center
	if sight != nil {
		at = sight.Geom
	}
	var ids []domain.ID
	add := func(p *AreaPlace) {
		if p != nil && len(ids) < wholeCourse {
			ids, at = append(ids, p.PlaceID), p.Geom
		}
	}
	if cafe := nearest(place.Cafe, at); cafe != nil {
		add(cafe)
	}
	add(sight)
	for _, category := range []string{place.Restaurant, place.Onsen, place.RoadStation} {
		add(nearest(category, at))
	}
	return ids
}

// Weekend는 저장한 계획에 지역 이름, 이동 시간, 날씨, 장소의 내용을 붙인다.
func (s *Service) Weekend(ctx context.Context, userSub string, nights int) (WeekendPlan, error) {
	if nights != 0 && nights != 1 {
		return WeekendPlan{}, discoverInvalid("숙박 수")
	}
	saturday := weekendOf(s.local())
	plan := WeekendPlan{Saturday: saturday, Nights: nights, MinutesLimit: minutesLimit(nights), ComputedAt: s.Now(), Areas: []AreaRecommendation{}}
	saved, err := s.Recommendations.Weekend(ctx, saturday, nights)
	if errors.Is(err, domain.ErrNotFound) {
		return plan, nil
	}
	if err != nil {
		return plan, err
	}
	plan.ComputedAt = saved.ComputedAt

	// 분류를 비우면 장소를 읽지 않고 지역만 반환하므로 빠르다.
	candidates, err := s.Candidates.WeekendCandidates(ctx, nil)
	if err != nil {
		return plan, err
	}
	areas := make(map[string]AreaCandidate, len(candidates))
	for _, c := range candidates {
		areas[c.Code] = c
	}
	from, err := s.origin(ctx)
	if err != nil {
		return plan, err
	}
	members, err := s.Candidates.Members(ctx)
	if err != nil {
		return plan, err
	}
	var codes []string
	var ids []domain.ID
	for _, area := range saved.Areas {
		codes, ids = append(codes, area.AreaCode), append(ids, area.PlaceIDs...)
	}
	forecast, err := s.Weathers.Weather(ctx, codes, saturday, nextDay(saturday))
	if err != nil {
		return plan, err
	}
	found, err := s.Places.PlacesByID(ctx, userSub, ids)
	if err != nil {
		return plan, err
	}
	for _, item := range saved.Areas {
		area, ok := areas[item.AreaCode]
		if !ok {
			continue
		}
		minutes, ok := from.drive(area, dayOf(saturday).Month())
		if !ok {
			continue // 계산한 뒤에 집 위치를 지웠다
		}
		value := AreaRecommendation{ID: item.ID, AreaCode: area.Code, Minutes: int(math.Round(minutes)), Visited: area.LastOn != nil,
			LastVisitedOn: area.LastOn, Weather: forecast[area.Code], Reasons: item.Reasons, Score: item.Score}
		value.AreaName.Original, value.AreaName.Ko = area.Name, area.NameKo
		if days, only := goodDays(value.Weather, saturday); only && nights == 0 {
			value.Weather = slices.DeleteFunc(slices.Clone(value.Weather), func(w Weather) bool { return w.On != days[0] })
		}
		var spend int64
		for _, id := range item.PlaceIDs {
			p, ok := found[id]
			if !ok || p.Hidden {
				continue
			}
			value.Places = append(value.Places, p)
			if p.SpendPerPersonJPY != nil {
				spend += *p.SpendPerPersonJPY * int64(max(1, len(members)))
				value.EstimatedJPY = &spend
			}
		}
		plan.Areas = append(plan.Areas, value)
	}
	for _, item := range saved.Excluded {
		area, ok := areas[item.AreaCode]
		if !ok {
			continue
		}
		plan.Excluded = append(plan.Excluded, ExcludedArea{AreaCode: area.Code, Name: area.Name, NameKo: area.NameKo,
			Reason: place.ReasonSnowExcluded, SnowCM: snowOf(item.Reasons)})
	}
	return plan, nil
}

func snowOf(reasons []place.Reason) *float64 {
	for _, reason := range reasons {
		if cm, err := strconv.ParseFloat(reason.Params["cm"], 64); err == nil {
			return &cm
		}
	}
	return nil
}
