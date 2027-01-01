package place

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"time"
)

// ReasonCode는 추천 이유이다. 문장은 웹과 앱이 화면 언어로 만든다.
type ReasonCode string

const (
	ReasonNear         ReasonCode = "near"
	ReasonOpenNow      ReasonCode = "open_now"
	ReasonRainIndoor   ReasonCode = "rain_indoor"
	ReasonWithinBudget ReasonCode = "within_budget"
	ReasonWish         ReasonCode = "wish"
	ReasonBothAgain    ReasonCode = "both_again"
	ReasonLongAgo      ReasonCode = "long_ago"
	ReasonSeason       ReasonCode = "season"
	ReasonNewArea      ReasonCode = "new_area"
	ReasonRoadStation  ReasonCode = "road_station"

	ReasonSnowWarning  ReasonCode = "snow_warning"  // 이틀 강설 15cm 이상. 점수를 낮춤
	ReasonSnowExcluded ReasonCode = "snow_excluded" // 이틀 강설 30cm 이상. 목록에서 뺌
)

const (
	maxReasons  = 2
	rainyChance = .5 // 이 확률부터 「비가 와도 괜찮은 실내」로 설명한다
)

// Reason은 코드와 문장에 넣을 값이다. Params는 nil이 아니다.
type Reason struct {
	Code   ReasonCode
	Params map[string]string
}

func reason(code ReasonCode, params ...string) Reason {
	values := make(map[string]string, len(params)/2)
	for pair := range slices.Chunk(params, 2) {
		values[pair[0]] = pair[1]
	}
	return Reason{Code: code, Params: values}
}

// contribution은 이유 하나와 그 항목이 점수에 더한 값이다.
type contribution struct {
	reason Reason
	value  float64
}

// topReasons는 점수에 크게 기여한 순서로 2개를 고른다. 값이 같으면 앞의 것을 고른다.
func topReasons(list []contribution) []Reason {
	list = slices.DeleteFunc(list, func(c contribution) bool { return c.reason.Code == "" || c.value <= 0 })
	slices.SortStableFunc(list, func(a, b contribution) int { return cmp.Compare(b.value, a.value) })
	reasons := make([]Reason, 0, maxReasons)
	for _, c := range list[:min(len(list), maxReasons)] {
		reasons = append(reasons, c.reason)
	}
	return reasons
}

// NearbyFacts는 「지금 갈 만한 곳」의 이유를 고를 때 쓰는 사실이다. 모르는 값은 비워 둔다.
type NearbyFacts struct {
	Minutes      float64
	Mode         string  // walk, car. 그 밖의 수단은 이동 이유를 만들지 않음
	OpenUntil    string  // 영업 중일 때의 마감 시각. 「21:00」
	Rain         float64 // 비 올 확률
	Indoor       bool
	WithinBudget bool       // 예상 비용을 알고 남은 예산 안
	BothAgain    bool       // 두 사람 모두 또 가고 싶다고 평가
	WishedBy     string     // 찜한 사람의 이름
	LastVisit    *time.Time // 마지막 방문의 현지 날짜
	Today        time.Time
	Season       SeasonKind // 벚꽃이나 단풍 명소이고 지금이 볼 만한 시기
	Unstamped    bool       // 아직 스탬프가 없는 도로 휴게소
	NewArea      bool       // 처음 가는 시·군·구
}

// NearbyReasons는 점수에 가장 크게 기여한 항목 2개의 이유이다. 항목마다 이유는 하나만 만든다.
func NearbyReasons(scores NearbyScores, facts NearbyFacts) []Reason {
	list := []contribution{{nearReason(facts.Minutes, facts.Mode), nearbyTravel * scores.Travel}}
	if facts.OpenUntil != "" {
		list = append(list, contribution{reason(ReasonOpenNow, "time", facts.OpenUntil), nearbyOpen * scores.Open})
	}
	if facts.Indoor && facts.Rain >= rainyChance {
		list = append(list, contribution{reason(ReasonRainIndoor), nearbyWeather * scores.Weather})
	}
	if facts.WithinBudget {
		list = append(list, contribution{reason(ReasonWithinBudget), nearbyBudget * scores.Budget})
	}
	if facts.BothAgain {
		list = append(list, contribution{reason(ReasonBothAgain), nearbyTaste * scores.Taste})
	}
	return topReasons(append(list, contribution{noveltyReason(facts), nearbyNovelty * scores.Novelty}))
}

func noveltyReason(facts NearbyFacts) Reason {
	switch {
	case facts.WishedBy != "":
		return reason(ReasonWish, "name", facts.WishedBy)
	case facts.Season != "":
		return reason(ReasonSeason, "kind", string(facts.Season))
	case facts.LastVisit != nil:
		return longAgoReason(*facts.LastVisit, facts.Today)
	case facts.Unstamped:
		return reason(ReasonRoadStation)
	case facts.NewArea:
		return reason(ReasonNewArea)
	}
	return Reason{}
}

// WeekendFacts는 주말 지역의 이유를 고를 때 쓰는 사실이다.
type WeekendFacts struct {
	Minutes   float64    // 차로 가는 편도 시간
	LastVisit *time.Time // 처음 가는 지역이면 nil
	Today     time.Time
	Season    SeasonKind
	Unstamped bool
	WishedBy  string // 두 사람이 모두 찜한 곳이 있을 때의 이름
}

// WeekendReasons는 점수에 가장 크게 기여한 항목 2개의 이유이다. 강설은 SnowReason으로 따로 만든다.
func WeekendReasons(scores WeekendScores, facts WeekendFacts) []Reason {
	visited := reason(ReasonNewArea)
	if facts.LastVisit != nil {
		visited = longAgoReason(*facts.LastVisit, facts.Today)
	}
	list := []contribution{
		{nearReason(facts.Minutes, "car"), weekendTravel * scores.Travel},
		{visited, weekendVisited * scores.Visited},
	}
	if facts.Season != "" {
		list = append(list, contribution{reason(ReasonSeason, "kind", string(facts.Season)), weekendExtra * extraSeason})
	}
	if facts.Unstamped {
		list = append(list, contribution{reason(ReasonRoadStation), weekendExtra * extraRoadStation})
	}
	if facts.WishedBy != "" {
		list = append(list, contribution{reason(ReasonWish, "name", facts.WishedBy), weekendExtra * extraBothWished})
	}
	return topReasons(list)
}

// SnowReason은 이틀 동안의 예상 강설량이 15cm 이상일 때의 이유이다.
func SnowReason(snowCM float64) (Reason, bool) {
	code := ReasonSnowWarning
	switch {
	case snowCM >= snowExcludedCM:
		code = ReasonSnowExcluded
	case snowCM < snowWarningCM:
		return Reason{}, false
	}
	// 29.6cm를 30cm로 올려 적으면 제외 기준과 어긋나므로 내린다.
	return reason(code, "cm", strconv.Itoa(int(snowCM))), true
}

func nearReason(minutes float64, mode string) Reason {
	if mode != "walk" && mode != "car" {
		return Reason{}
	}
	return reason(ReasonNear, "min", strconv.Itoa(max(1, int(math.Round(minutes)))), "mode", mode)
}

// longAgoReason은 한 달이 지나지 않은 방문에는 이유를 만들지 않는다.
func longAgoReason(last, today time.Time) Reason {
	months := (today.Year()-last.Year())*12 + int(today.Month()-last.Month())
	if today.Day() < last.Day() {
		months--
	}
	if months < 1 {
		return Reason{}
	}
	return reason(ReasonLongAgo, "months", strconv.Itoa(months))
}
