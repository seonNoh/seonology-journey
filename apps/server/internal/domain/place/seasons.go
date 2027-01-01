package place

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"sync"
	"time"
)

// SeasonKind는 볼 만한 시기의 종류이다.
type SeasonKind string

const (
	Sakura SeasonKind = "sakura"
	Maple  SeasonKind = "maple"
)

const (
	seasonDays   = 7
	seasonMeters = 100_000
)

// seasons.json은 build_seasons.py의 결과에서 이름이 같은 다른 관측소의 좌표가 들어간 4곳
// (高松, 山形, 下関, 佐賀)을 기상청 amedastable.json의 지방기상대 좌표로 고친 것이다.
//
//go:embed seasons.json
var seasonsJSON []byte

// monthDay는 해마다 되풀이되는 날짜이다. 관측하지 않는 값은 0이다.
type monthDay struct {
	month time.Month
	day   int
}

func (d *monthDay) UnmarshalText(text []byte) error {
	parsed, err := time.Parse("01-02", string(text))
	if err != nil {
		return err
	}
	*d = monthDay{parsed.Month(), parsed.Day()}
	return nil
}

type station struct {
	Name   string   `json:"station"`
	Lat    float64  `json:"lat"`
	Lng    float64  `json:"lng"`
	Sakura monthDay `json:"sakura_full"`
	Maple  monthDay `json:"maple"`
}

func (s station) normal(kind SeasonKind) monthDay {
	if kind == Sakura {
		return s.Sakura
	}
	return s.Maple
}

var stations = sync.OnceValue(func() []station {
	var list []station
	if err := json.Unmarshal(seasonsJSON, &list); err != nil {
		panic(fmt.Sprintf("seasons.json: %v", err)) // 실행 파일에 포함한 자료이므로 시험에서 드러난다
	}
	return list
})

// SeasonAt은 그 날짜가 벚꽃이나 단풍을 볼 만한 시기인지 판정한다.
// 평년일의 앞뒤 7일이며, 100km 안에서 그 꽃이나 단풍을 관측하는 가장 가까운 관측소를 쓴다.
// day는 현지 날짜이고 시각은 보지 않는다.
func SeasonAt(at Point, day time.Time) (SeasonKind, bool) {
	for _, kind := range []SeasonKind{Sakura, Maple} {
		if s, ok := nearestStation(at, kind); ok && withinDays(s.normal(kind), day, seasonDays) {
			return kind, true
		}
	}
	return "", false
}

// nearestStation은 100km 안에서 kind를 관측하는 가장 가까운 관측소이다.
func nearestStation(at Point, kind SeasonKind) (station, bool) {
	var found station
	nearest := math.Inf(1)
	for _, s := range stations() {
		if s.normal(kind).day == 0 {
			continue
		}
		if meters := at.MetersTo(Point{s.Lat, s.Lng}); meters <= seasonMeters && meters < nearest {
			found, nearest = s, meters
		}
	}
	return found, found.Name != ""
}

func withinDays(normal monthDay, day time.Time, limit int) bool {
	today := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
	for year := day.Year() - 1; year <= day.Year()+1; year++ {
		gap := today.Sub(time.Date(year, normal.month, normal.day, 0, 0, 0, 0, time.UTC)).Abs()
		if gap <= time.Duration(limit)*24*time.Hour {
			return true
		}
	}
	return false
}
