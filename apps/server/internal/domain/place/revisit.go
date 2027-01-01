package place

import (
	"math"
	"slices"
	"time"
)

// RevisitThreshold를 넘은 곳만 「다시 갈 곳」에 보여 준다.
const RevisitThreshold = .6

const (
	newPlaceNovelty = .6
	neverAgain      = -1 // visit_ratings.again의 「그만」
)

// revisitDays는 분류별 주기이다.
// 물가는 build_discover.py의 표에 없지만 설계서의 표에 90일로 적혀 있다.
var revisitDays = map[string]float64{
	Cafe:        21,
	Restaurant:  45,
	Onsen:       45,
	Park:        90,
	Viewpoint:   90,
	Waterside:   90,
	Museum:      270,
	AquariumZoo: 270,
}

// RevisitDays는 다시 가고 싶어지는 주기(일)이다. 표에 없는 분류는 60일이다.
func RevisitDays(category string) float64 {
	if days, ok := revisitDays[category]; ok {
		return days
	}
	return 60
}

// History는 한 장소를 찜하고 다녀온 기록이다.
type History struct {
	Category    string
	Wished      bool
	Stars       *float64 // 사람마다 가장 최근 별점의 평균. 평가가 없으면 nil
	Days        int      // 마지막 방문부터 지난 날짜
	Again       []int    // 사람마다 가장 최근의 재방문 의사
	OtherSeason bool     // 벚꽃이나 단풍 명소이고 지난 방문과 계절이 다름
}

// Novelty는 새로움 점수이다. 한 사람이라도 「그만」으로 평가했으면 ok가 거짓이고 추천에서 뺀다.
// 별점이 없으면 다녀온 곳도 처음 가는 곳과 같은 점수이다.
func (h History) Novelty() (score float64, ok bool) {
	if slices.Contains(h.Again, neverAgain) {
		return 0, false
	}
	var wished float64
	if h.Wished {
		wished = 1
	}
	switch {
	case h.Stars == nil:
		return max(wished, newPlaceNovelty), true
	case h.OtherSeason:
		return 1, true
	}
	elapsed := 1 - math.Exp(-float64(max(h.Days, 0))/RevisitDays(h.Category))
	return max(wished, *h.Stars/5*elapsed), true
}

// DifferentSeason은 두 현지 날짜의 계절이 다른지 확인한다. 3~5월, 6~8월, 9~11월, 12~2월로 나눈다.
func DifferentSeason(last, today time.Time) bool {
	return quarter(last) != quarter(today)
}

func quarter(day time.Time) int {
	return int(day.Month()) % 12 / 3
}
