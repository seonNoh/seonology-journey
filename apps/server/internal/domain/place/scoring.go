// Package place는 추천 점수, 다시 갈 곳, 방문 판정을 계산한다.
// 식의 기준 구현은 build_discover.py이고, 예시 값은 ../testdata/discover.json이다.
package place

import (
	"math"
	"slices"
	"time"
)

// 장소 분류. places.category의 값과 같다.
const (
	Restaurant   = "restaurant"
	Cafe         = "cafe"
	Bakery       = "bakery"
	Bar          = "bar"
	Grocery      = "grocery"
	Shopping     = "shopping"
	Onsen        = "onsen"
	Park         = "park"
	Viewpoint    = "viewpoint"
	Museum       = "museum"
	Attraction   = "attraction"
	ShrineTemple = "shrine_temple"
	AquariumZoo  = "aquarium_zoo"
	Ski          = "ski"
	Camp         = "camp"
	Waterside    = "waterside"
	Activity     = "activity"
	Lodging      = "lodging"
	Station      = "station"
	RoadStation  = "road_station"
	Clinic       = "clinic"
	Other        = "other"
)

// Mood는 「지금 갈 만한 곳」에서 고르는 기분이다.
type Mood string

const (
	MoodMeal Mood = "meal" // 식사
	MoodRest Mood = "rest" // 쉬기
	MoodPlay Mood = "play" // 놀기
	MoodRain Mood = "rain" // 비
)

var (
	mealCategories = []string{Restaurant, Bakery, Bar}
	restCategories = []string{Cafe, Onsen, Park}
	playCategories = []string{Attraction, Museum, AquariumZoo, Activity, Shopping, Viewpoint}
)

// Categories는 기분에 맞는 분류이다. indoorOnly가 참이면 places.indoor가 참인 곳만 남긴다.
// 모르는 기분이면 categories가 nil이다.
func (m Mood) Categories() (categories []string, indoorOnly bool) {
	switch m {
	case MoodMeal:
		return slices.Clone(mealCategories), false
	case MoodRest:
		return slices.Clone(restCategories), false
	case MoodPlay:
		return slices.Clone(playCategories), false
	case MoodRain:
		return slices.Concat(mealCategories, restCategories, playCategories), true
	}
	return nil, false
}

// Travel은 이동 수단과 속도이다.
type Travel string

const (
	Walk   Travel = "walk"   // 분당 80m
	City   Travel = "city"   // 시내의 차, 시속 25km
	Suburb Travel = "suburb" // 교외의 차, 시속 50km
)

const detour = 1.35 // 직선거리에 곱해 도로 거리로 바꾸는 값

// linear는 (x0, y0)과 (x1, y1)을 잇는 직선의 값이다. 범위 밖은 양 끝의 값이다.
func linear(x, x0, y0, x1, y1 float64) float64 {
	switch {
	case x <= x0:
		return y0
	case x >= x1:
		return y1
	}
	return y0 + (y1-y0)*(x-x0)/(x1-x0)
}

// Minutes는 직선거리로 어림한 이동 시간(분)이다.
func (t Travel) Minutes(meters float64) float64 {
	speed := 25000.0 / 60
	switch t {
	case Walk:
		speed = 80
	case Suburb:
		speed = 50000.0 / 60
	}
	return meters * detour / speed
}

// Score는 이동 점수이다. 걷기가 아니면 모두 차의 식을 쓴다.
func (t Travel) Score(minutes float64) float64 {
	if t == Walk {
		return math.Exp(-minutes / 12)
	}
	return math.Exp(-minutes / 25)
}

const closingSoonMinutes = 45

// OpenScore는 영업 점수이다. minutesLeft는 도착 시각부터 마감까지의 분이고, 영업시간을 모르면 nil이다.
// 도착할 때 닫혀 있으면 ok가 거짓이고, 그 장소는 추천에서 뺀다.
func OpenScore(minutesLeft *int) (score float64, ok bool) {
	switch {
	case minutesLeft == nil:
		return .5, true
	case *minutesLeft <= 0:
		return 0, false
	case *minutesLeft < closingSoonMinutes:
		return .3, true
	}
	return 1, true
}

// Exposure는 날씨 점수를 계산하는 방법이다.
type Exposure string

const (
	Indoor     Exposure = "indoor"
	Outdoor    Exposure = "outdoor"
	OnsenWater Exposure = "onsen"
)

// ExposureOf는 장소의 분류와 실내 표시로 날씨 점수의 계산 방법을 정한다.
// 실내인지 모르는 장소는 야외로 본다. 날씨가 나쁠 때 잘못 추천하지 않기 위해서이다.
func ExposureOf(category string, indoor *bool) Exposure {
	switch {
	case category == Onsen:
		return OnsenWater
	case indoor != nil && *indoor:
		return Indoor
	}
	return Outdoor
}

// Comfort는 기온 점수이다. 10~26도는 1, 0도 이하와 32도 이상은 0.4이다.
func Comfort(celsius float64) float64 {
	if celsius < 10 {
		return linear(celsius, 0, .4, 10, 1)
	}
	return linear(celsius, 26, 1, 32, .4)
}

// WeatherScore는 날씨 점수이다. rain은 비 올 확률이고 0~1이다.
func WeatherScore(exposure Exposure, rain, celsius float64) float64 {
	switch {
	case exposure == OnsenWater && celsius <= 5:
		return 1
	case exposure == Indoor || exposure == OnsenWater:
		return .7 + .3*rain
	}
	return (1 - rain) * Comfort(celsius)
}

// BudgetScore는 예산 점수이다. 금액은 같은 통화의 최소 단위이고, 비용을 모르면 cost가 nil이다.
func BudgetScore(cost *int64, left int64) float64 {
	switch {
	case cost == nil:
		return .6
	case *cost <= left:
		return 1
	case left <= 0:
		return 0
	}
	return max(0, 1-float64(*cost-left)/float64(left))
}

const (
	priorStars = 3.5
	priorCount = 4
)

// TasteScore는 취향 점수이다. people은 사람마다 그 분류에 준 별점이고, 별점이 없는 사람은 빈 목록으로 넣는다.
func TasteScore(people [][]float64) float64 {
	if len(people) == 0 {
		people = [][]float64{nil}
	}
	var total float64
	lowest := math.Inf(1)
	for _, stars := range people {
		var sum float64
		for _, star := range stars {
			sum += star
		}
		value := ((priorStars*priorCount+sum)/float64(priorCount+len(stars)) - 1) / 4
		total += value
		lowest = min(lowest, value)
	}
	return .6*total/float64(len(people)) + .4*lowest
}

// 「지금 갈 만한 곳」의 가중치
const (
	nearbyTravel  = .25
	nearbyOpen    = .15
	nearbyWeather = .15
	nearbyBudget  = .10
	nearbyTaste   = .20
	nearbyNovelty = .15
)

// NearbyScores는 「지금 갈 만한 곳」의 항목별 점수이다. 모두 0~1이다.
type NearbyScores struct {
	Travel, Open, Weather, Budget, Taste, Novelty float64
}

// Total은 가중치를 곱해 더한 점수이다.
func (s NearbyScores) Total() float64 {
	return nearbyTravel*s.Travel + nearbyOpen*s.Open + nearbyWeather*s.Weather +
		nearbyBudget*s.Budget + nearbyTaste*s.Taste + nearbyNovelty*s.Novelty
}

// WinterFactor는 이동 시간에 곱하는 값이다. 12~3월은 1.25이다.
// weekend_candidates.sql의 $3에 넘기면 결과의 분에 이미 곱해져 있으므로 다시 곱하지 않는다.
func WinterFactor(month time.Month) float64 {
	if month == time.December || month <= time.March {
		return 1.25
	}
	return 1
}

// WeekendTravelScore는 편도 시간의 점수이다. nights가 0이면 당일, 그 밖에는 1박의 식을 쓴다.
func WeekendTravelScore(minutes float64, nights int) float64 {
	if nights == 0 {
		return linear(minutes, 90, 1, 180, 0)
	}
	return linear(minutes, 180, 1, 360, 0)
}

const maxAreaPlaces = 8

// SumPlaces는 한 지역의 볼거리 합계이다. scores는 장소마다 계산한 취향×새로움이다.
func SumPlaces(scores []float64) float64 {
	sorted := slices.Clone(scores)
	slices.SortFunc(sorted, func(a, b float64) int {
		switch {
		case a > b:
			return -1
		case a < b:
			return 1
		}
		return 0
	})
	var sum float64
	for i, score := range sorted[:min(len(sorted), maxAreaPlaces)] {
		sum += score * math.Pow(.8, float64(i))
	}
	return sum
}

// NormalizePlaces는 지역별 볼거리 합계를 가장 큰 값으로 나눠 0~1로 바꾼다.
func NormalizePlaces(sums []float64) []float64 {
	var highest float64
	for _, sum := range sums {
		highest = max(highest, sum)
	}
	scores := make([]float64, len(sums))
	if highest > 0 {
		for i, sum := range sums {
			scores[i] = sum / highest
		}
	}
	return scores
}

// VisitedScore는 지역의 방문 점수이다. days는 마지막 방문부터 지난 날짜이고, 처음 가는 지역이면 nil이다.
func VisitedScore(days *int) float64 {
	if days == nil {
		return 1
	}
	return 1 - math.Exp(-float64(max(*days, 0))/180)
}

// 「계절과 찜」 점수의 구성
const (
	extraSeason      = .5
	extraRoadStation = .3
	extraBothWished  = .2
)

// ExtraScore는 「계절과 찜」 점수이다.
func ExtraScore(inSeason, unstampedRoadStation, bothWished bool) float64 {
	var score float64
	if inSeason {
		score += extraSeason
	}
	if unstampedRoadStation {
		score += extraRoadStation
	}
	if bothWished {
		score += extraBothWished
	}
	return score
}

// 주말 지역의 가중치
const (
	weekendTravel  = .25
	weekendWeather = .25
	weekendPlaces  = .25
	weekendVisited = .15
	weekendExtra   = .10
)

const (
	snowWarningCM  = 15
	snowExcludedCM = 30
)

// WeekendScores는 주말 지역의 항목별 점수이다. 모두 0~1이다.
type WeekendScores struct {
	Travel, Weather, Places, Visited, Extra float64
}

// Total은 강설까지 반영한 점수이다. snowCM은 이틀 동안의 예상 강설량이다.
// 30cm 이상이면 ok가 거짓이고 그 지역을 뺀다.
func (s WeekendScores) Total(snowCM float64) (score float64, ok bool) {
	if snowCM >= snowExcludedCM {
		return 0, false
	}
	score = weekendTravel*s.Travel + weekendWeather*s.Weather + weekendPlaces*s.Places +
		weekendVisited*s.Visited + weekendExtra*s.Extra
	if snowCM >= snowWarningCM {
		score *= .6
	}
	return score, true
}

// LodgingFactor는 1박 점수에 곱하는 값이다.
// 숙소의 최저가가 남은 여행 예산의 40%를 넘으면 0.8이다. 두 금액의 통화는 같아야 한다.
func LodgingFactor(lowest, budgetLeft int64) float64 {
	if float64(lowest) > .4*float64(max(budgetLeft, 0)) {
		return .8
	}
	return 1
}

// SimilarMeters 안에 있는 두 장소는 가까운 곳으로 본다.
const SimilarMeters = 300

// PlaceSimilarity는 추천 목록에서 두 장소가 비슷한 정도이다.
func PlaceSimilarity(sameCategory, near bool) float64 {
	var value float64
	if sameCategory {
		value += .7
	}
	if near {
		value += .3
	}
	return value
}

// Diversify는 비슷한 곳이 몰리지 않게 limit개를 고른다(MMR).
// 0.7×점수 - 0.3×이미 고른 곳과의 가장 큰 유사도가 큰 순서이고, 값이 같으면 앞의 것을 고른다.
func Diversify[T any](items []T, limit int, score func(T) float64, similarity func(a, b T) float64) []T {
	const lambda = .7
	rest := slices.Clone(items)
	var picked []T
	for len(rest) > 0 && len(picked) < limit {
		best, bestValue := 0, math.Inf(-1)
		for i, item := range rest {
			var similar float64
			for _, other := range picked {
				similar = max(similar, similarity(item, other))
			}
			if value := lambda*score(item) - (1-lambda)*similar; value > bestValue {
				best, bestValue = i, value
			}
		}
		picked = append(picked, rest[best])
		rest = slices.Delete(rest, best, best+1)
	}
	return picked
}
