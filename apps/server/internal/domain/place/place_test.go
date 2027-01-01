package place

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"os"
	"reflect"
	"slices"
	"strconv"
	"testing"
	"time"
)

// vectors는 기준 구현 build_discover.py가 만든 예시 전체이다. 모르는 항목이 있으면 읽기에 실패한다.
type vectors struct {
	Travel []struct {
		Meters, Minutes, Score float64
		Mode                   Travel
	}
	Weather []struct {
		Kind              Exposure
		Rain, Temp, Score float64
	}
	Budget []struct {
		Cost  *int64
		Left  int64
		Score float64
	}
	Taste []struct {
		Stars [][]float64
		Score float64
	}
	Novelty []struct {
		In struct {
			Wished   bool
			Stars    *float64
			Days     int
			Category string
			Again    []int
		}
		Score *float64
	}
	Nearby struct {
		In    struct{ T, O, W, B, L, N float64 }
		Score float64
	}
	WeekendTravel []struct {
		Minutes, Score float64
		Nights         int
	} `json:"weekend_travel"`
	Places []struct {
		Scores []float64
		Sum    float64
	}
	Visited []struct {
		Days  *int
		Score float64
	}
	Weekend []struct {
		In struct {
			T, W, P, V, E float64
			Snow          float64 `json:"snow_cm"`
		}
		Score *float64
	}
	MMR struct {
		Items  [][4]any
		K      int
		Picked []string
	}
	DriveFallback []struct{ Meters, Minutes float64 } `json:"drive_fallback"`
	Clusters      struct {
		Photos [][3]any
		Visits []struct {
			Start, End           time.Time
			Count                int
			Lat, Lng, Confidence float64
		}
	}
	PhotoVisit []struct {
		Count               int
		Minutes, Confidence float64
	} `json:"photo_visit"`
}

func ptr[T any](value T) *T { return &value }

// round4는 Python의 round(x, 4)와 같다. 정확한 십진 값으로 반올림한다.
func round4(value float64) float64 {
	rounded, _ := strconv.ParseFloat(strconv.FormatFloat(value, 'f', 4, 64), 64)
	return rounded
}

func equal(t *testing.T, name string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s: %v, 기대 %v", name, got, want)
	}
}

// optional은 제외를 뜻하는 null과 점수를 비교한다.
func optional(t *testing.T, name string, score float64, ok bool, want *float64) {
	t.Helper()
	if ok != (want != nil) {
		t.Errorf("%s: ok=%v, 기대 %v", name, ok, want != nil)
	} else if ok {
		equal(t, name, round4(score), *want)
	}
}

func TestVectors(t *testing.T) {
	file, err := os.Open("../testdata/discover.json")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	var v vectors
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&v); err != nil {
		t.Fatal(err)
	}
	counts := []int{len(v.Travel), len(v.Weather), len(v.Budget), len(v.Taste), len(v.Novelty), len(v.WeekendTravel), len(v.Places),
		len(v.Visited), len(v.Weekend), len(v.MMR.Items), len(v.DriveFallback), len(v.Clusters.Photos), len(v.Clusters.Visits), len(v.PhotoVisit)}
	equal(t, "예시 수", counts, []int{4, 6, 5, 3, 6, 4, 2, 3, 3, 5, 2, 7, 3, 4})

	for i, c := range v.Travel {
		minutes := c.Mode.Minutes(c.Meters)
		equal(t, fmt.Sprint("travel minutes ", i), round4(minutes), c.Minutes)
		equal(t, fmt.Sprint("travel score ", i), round4(c.Mode.Score(minutes)), c.Score)
	}
	for i, c := range v.Weather {
		equal(t, fmt.Sprint("weather ", i), round4(WeatherScore(c.Kind, c.Rain, c.Temp)), c.Score)
	}
	for i, c := range v.Budget {
		equal(t, fmt.Sprint("budget ", i), round4(BudgetScore(c.Cost, c.Left)), c.Score)
	}
	for i, c := range v.Taste {
		equal(t, fmt.Sprint("taste ", i), round4(TasteScore(c.Stars)), c.Score)
	}
	for i, c := range v.Novelty {
		score, ok := History{Category: c.In.Category, Wished: c.In.Wished, Stars: c.In.Stars, Days: c.In.Days, Again: c.In.Again}.Novelty()
		optional(t, fmt.Sprint("novelty ", i), score, ok, c.Score)
	}
	// 기준 구현은 반올림하지 않은 걷기 500m의 점수로 계산하고, 입력에는 반올림한 값을 적는다
	in, walk := v.Nearby.In, Walk.Score(Walk.Minutes(500))
	equal(t, "nearby 이동", round4(walk), in.T)
	equal(t, "nearby", round4(NearbyScores{walk, in.O, in.W, in.B, in.L, in.N}.Total()), v.Nearby.Score)
	for i, c := range v.WeekendTravel {
		equal(t, fmt.Sprint("weekend_travel ", i), round4(WeekendTravelScore(c.Minutes, c.Nights)), c.Score)
	}
	for i, c := range v.Places {
		equal(t, fmt.Sprint("places ", i), round4(SumPlaces(c.Scores)), c.Sum)
	}
	for i, c := range v.Visited {
		equal(t, fmt.Sprint("visited ", i), round4(VisitedScore(c.Days)), c.Score)
	}
	for i, c := range v.Weekend {
		score, ok := WeekendScores{c.In.T, c.In.W, c.In.P, c.In.V, c.In.E}.Total(c.In.Snow)
		optional(t, fmt.Sprint("weekend ", i), score, ok, c.Score)
	}
	picked := Diversify(v.MMR.Items, v.MMR.K, func(i [4]any) float64 { return i[1].(float64) },
		func(a, b [4]any) float64 { return PlaceSimilarity(a[2] == b[2], a[3] == b[3]) })
	var names []string
	for _, item := range picked {
		names = append(names, item[0].(string))
	}
	equal(t, "mmr", names, v.MMR.Picked)
	for i, c := range v.DriveFallback {
		equal(t, fmt.Sprint("drive_fallback ", i), round4(DriveFallback(c.Meters)), c.Minutes)
	}
	for i, c := range v.PhotoVisit {
		equal(t, fmt.Sprint("photo_visit ", i), PhotoConfidence(c.Count, time.Duration(c.Minutes)*time.Minute), c.Confidence)
	}

	var photos []Photo
	for i, c := range v.Clusters.Photos {
		at, err := time.Parse(time.RFC3339, c[0].(string))
		if err != nil {
			t.Fatal(err)
		}
		photos = append(photos, Photo{ID: strconv.Itoa(i), At: at, Point: Point{c[1].(float64), c[2].(float64)}})
	}
	slices.Reverse(photos) // 입력 순서와 상관없이 시간순으로 읽는다
	got := Clusters(photos)
	equal(t, "clusters 수", len(got), len(v.Clusters.Visits))
	for i, want := range v.Clusters.Visits[:min(len(got), len(v.Clusters.Visits))] {
		c := got[i]
		if !c.Start.Equal(want.Start) || !c.End.Equal(want.End) || len(c.PhotoIDs) != want.Count ||
			c.Center != (Point{want.Lat, want.Lng}) || c.Confidence != want.Confidence {
			t.Errorf("clusters %d: %+v, 기대 %+v", i, c, want)
		}
	}
	equal(t, "묶음의 사진", got[0].PhotoIDs, []string{"0", "1", "2"})
}

func TestMood(t *testing.T) {
	for mood, want := range map[Mood][]string{
		MoodMeal: {"restaurant", "bakery", "bar"},
		MoodRest: {"cafe", "onsen", "park"},
		MoodPlay: {"attraction", "museum", "aquarium_zoo", "activity", "shopping", "viewpoint"},
	} {
		got, indoorOnly := mood.Categories()
		equal(t, string(mood), got, want)
		equal(t, string(mood)+" 실내", indoorOnly, false)
	}
	rain, indoorOnly := MoodRain.Categories()
	equal(t, "비", []any{len(rain), indoorOnly}, []any{12, true})
	unknown, _ := Mood("x").Categories()
	equal(t, "모르는 기분", unknown == nil, true)
}

func TestNearbyItems(t *testing.T) {
	for _, c := range []struct {
		left  *int
		score float64
		ok    bool
	}{{nil, .5, true}, {ptr(0), 0, false}, {ptr(1), .3, true}, {ptr(44), .3, true}, {ptr(45), 1, true}} {
		score, ok := OpenScore(c.left)
		equal(t, "영업", []any{score, ok}, []any{c.score, c.ok})
	}
	for celsius, want := range map[float64]float64{-5: .4, 0: .4, 5: .7, 10: 1, 26: 1, 29: .7, 32: .4, 40: .4} {
		equal(t, fmt.Sprint("기온 ", celsius), round4(Comfort(celsius)), want)
	}
	equal(t, "온천 5도", WeatherScore(OnsenWater, 0, 5), 1.0)
	equal(t, "온천 6도", WeatherScore(OnsenWater, 0, 6), .7)
	equal(t, "온천 분류", ExposureOf(Onsen, ptr(true)), OnsenWater)
	equal(t, "실내", ExposureOf(Museum, ptr(true)), Indoor)
	equal(t, "실내 모름", ExposureOf(Activity, nil), Outdoor)
	equal(t, "예산 0, 비용 0", BudgetScore(ptr(int64(0)), 0), 1.0)
	equal(t, "예산 초과 상태", BudgetScore(ptr(int64(100)), -50), 0.0)
	equal(t, "평가한 사람 없음", round4(TasteScore(nil)), .625)
}

func TestWeekendItems(t *testing.T) {
	scores := WeekendScores{1, 1, 1, 1, 1}
	for snow, want := range map[float64]float64{0: 1, 14.9: 1, 15: .6, 29.9: .6} {
		got, ok := scores.Total(snow)
		equal(t, fmt.Sprint("강설 ", snow), []any{round4(got), ok}, []any{want, true})
	}
	if _, ok := scores.Total(30); ok {
		t.Error("강설 30cm인 지역이 남음")
	}
	equal(t, "숙소 40%", LodgingFactor(4000, 10000), 1.0)
	equal(t, "숙소 40% 초과", LodgingFactor(4001, 10000), .8)
	equal(t, "예산 없음", LodgingFactor(1, -1), .8)
	for month := time.January; month <= time.December; month++ {
		want := 1.0
		if month == 12 || month <= 3 {
			want = 1.25
		}
		equal(t, month.String(), WinterFactor(month), want)
	}
	equal(t, "계절과 찜", []float64{ExtraScore(false, false, false), ExtraScore(true, false, false), ExtraScore(false, true, true), ExtraScore(true, true, true)},
		[]float64{0, .5, .5, 1})
	equal(t, "볼거리 비율", NormalizePlaces([]float64{2, 1, 0}), []float64{1, .5, 0})
	equal(t, "볼거리 없음", NormalizePlaces([]float64{0, 0}), []float64{0, 0})
	input := []float64{.1, .9}
	SumPlaces(input)
	equal(t, "입력 보존", input, []float64{.1, .9})
}

func TestDiversify(t *testing.T) {
	score := func(v float64) float64 { return v }
	same := func(a, b float64) float64 { return 1 }
	equal(t, "개수보다 적음", Diversify([]float64{.1, .3, .2}, 10, score, same), []float64{.3, .2, .1})
	equal(t, "0개", len(Diversify([]float64{.1}, 0, score, same)), 0)
	type item struct {
		id    int
		score float64
	}
	got := Diversify([]item{{1, .5}, {2, .5}}, 1, func(i item) float64 { return i.score }, func(a, b item) float64 { return 0 })
	equal(t, "같은 점수", got, []item{{1, .5}})
}

func TestRevisit(t *testing.T) {
	// 설계서의 표: 별점 4.5인 장소가 0.6에 닿는 날
	for category, want := range map[string][2]float64{
		Cafe: {21, 23}, Restaurant: {45, 49}, Onsen: {45, 49}, Park: {90, 99}, Viewpoint: {90, 99}, Waterside: {90, 99},
		Museum: {270, 297}, AquariumZoo: {270, 297}, Shopping: {60, 66},
	} {
		equal(t, category+" 주기", RevisitDays(category), want[0])
		equal(t, category+" 재추천", math.Round(want[0]*math.Log(3)), want[1])
		for days, over := range map[int]bool{int(want[1]) - 1: false, int(want[1]) + 1: true} {
			score, ok := History{Category: category, Stars: ptr(4.5), Days: days}.Novelty()
			if !ok || (score > RevisitThreshold) != over {
				t.Errorf("%s %d일: %v %v", category, days, score, ok)
			}
		}
	}
	for name, c := range map[string]struct {
		history History
		score   float64
		ok      bool
	}{
		"다른 계절":     {History{Category: Park, Stars: ptr(2.0), Days: 1, OtherSeason: true}, 1, true},
		"찜한 재방문":    {History{Category: Cafe, Stars: ptr(3.0), Days: 1, Wished: true}, 1, true},
		"다른 계절도 그만": {History{Stars: ptr(5.0), Days: 400, OtherSeason: true, Again: []int{-1}}, 0, false},
		"오늘 방문":     {History{Stars: ptr(5.0)}, 0, true},
		"미래 날짜":     {History{Stars: ptr(5.0), Days: -3}, 0, true},
	} {
		score, ok := c.history.Novelty()
		equal(t, name, []any{score, ok}, []any{c.score, c.ok})
	}
	for _, c := range []struct {
		last, today string
		want        bool
	}{{"2026-05-06", "2026-10-28", true}, {"2026-03-01", "2026-05-31", false}, {"2025-12-31", "2026-02-28", false}, {"2026-02-28", "2026-03-01", true}, {"2025-10-01", "2026-10-01", false}} {
		equal(t, c.last+" "+c.today, DifferentSeason(day(t, c.last), day(t, c.today)), c.want)
	}
}

func day(t *testing.T, value string) time.Time {
	t.Helper()
	parsed, err := time.Parse(time.DateOnly, value)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

func TestSeasons(t *testing.T) {
	equal(t, "관측소 수", len(stations()), 57)
	for _, s := range stations() {
		if s.Name == "" || s.Sakura.day == 0 || s.Lat < 24 || s.Lat > 46 || s.Lng < 122 || s.Lng > 146 {
			t.Errorf("관측소 값: %+v", s)
		}
	}
	sapporo, naha, abashiri := Point{43.062, 141.354}, Point{26.212, 127.681}, Point{44.02, 144.27}
	for _, c := range []struct {
		name string
		at   Point
		day  string
		want SeasonKind
	}{
		{"삿포로 벚꽃 8일 전", sapporo, "2027-04-28", ""},
		{"삿포로 벚꽃 7일 전", sapporo, "2027-04-29", Sakura},
		{"삿포로 벚꽃 7일 뒤", sapporo, "2027-05-13", Sakura},
		{"삿포로 벚꽃 8일 뒤", sapporo, "2027-05-14", ""},
		{"삿포로 단풍 7일 전", sapporo, "2026-10-21", Maple},
		{"삿포로 단풍 7일 뒤", sapporo, "2026-11-04", Maple},
		{"삿포로 단풍 8일 뒤", sapporo, "2026-11-05", ""},
		{"나하 벚꽃", naha, "2027-02-04", Sakura},
		{"나하 단풍 없음", naha, "2026-12-01", ""},
		{"아바시리 단풍 없음", abashiri, "2026-10-20", ""},
		{"서울은 100km 밖", Point{37.566, 126.978}, "2027-04-05", ""},
	} {
		got, ok := SeasonAt(c.at, day(t, c.day))
		equal(t, c.name, []any{got, ok}, []any{c.want, c.want != ""})
	}
	// 현지 날짜만 본다
	tokyo := time.FixedZone("JST", 9*3600)
	got, _ := SeasonAt(sapporo, time.Date(2027, 5, 13, 23, 59, 0, 0, tokyo))
	equal(t, "밤 11시 59분", got, Sakura)
	equal(t, "해를 넘김", withinDays(monthDay{time.January, 2}, day(t, "2026-12-27"), 7), true)
	var bad monthDay
	if bad.UnmarshalText([]byte("13-40")) == nil {
		t.Error("잘못된 날짜를 읽음")
	}
	// 관측소에서 북쪽으로 100km
	edge := func(meters float64) Point { return Point{45.415 + meters/earthMeters*180/math.Pi, 141.678} }
	_, inside := nearestStation(edge(99_900), Sakura)
	_, outside := nearestStation(edge(100_100), Sakura)
	equal(t, "100km 경계", []bool{inside, outside}, []bool{true, false})
}

// 이름이 같은 다른 지역의 관측소 좌표가 들어가면 실패한다.
func TestSeasonStations(t *testing.T) {
	for _, c := range []struct {
		name          string
		at            Point
		station       string
		sakura, maple monthDay
	}{
		{"유노카와 온천", Point{41.782, 140.790}, "函館", monthDay{5, 2}, monthDay{11, 2}},
		{"하코다테 공항", Point{41.770, 140.822}, "函館", monthDay{5, 2}, monthDay{11, 2}},
		{"야마가타시", Point{38.255, 140.340}, "山形", monthDay{4, 18}, monthDay{11, 25}},
		{"시모노세키시", Point{33.958, 130.941}, "下関", monthDay{4, 4}, monthDay{12, 6}},
		{"사가시", Point{33.264, 130.301}, "佐賀", monthDay{4, 2}, monthDay{11, 30}},
		{"다카마쓰시", Point{34.343, 134.047}, "高松", monthDay{4, 4}, monthDay{11, 23}},
		{"이와테현 구지시", Point{40.190, 141.776}, "盛岡", monthDay{4, 24}, monthDay{11, 13}},
		{"니가타현 세키카와무라", Point{38.092, 139.563}, "新潟", monthDay{4, 13}, monthDay{11, 15}},
		{"고치현 구로시오초", Point{33.078, 133.102}, "高知", monthDay{3, 30}, monthDay{12, 2}},
	} {
		sakura, _ := nearestStation(c.at, Sakura)
		maple, _ := nearestStation(c.at, Maple)
		equal(t, c.name, []any{sakura.Name, sakura.Sakura, maple.Name, maple.Maple}, []any{c.station, c.sakura, c.station, c.maple})
	}
	yunokawa := Point{41.782, 140.790}
	for date, want := range map[string]SeasonKind{"2027-04-04": "", "2027-05-02": Sakura} {
		got, _ := SeasonAt(yunokawa, day(t, date))
		equal(t, "유노카와 "+date, got, want)
	}
}

func codes(reasons []Reason) []ReasonCode {
	list := []ReasonCode{}
	for _, r := range reasons {
		list = append(list, r.Code)
	}
	return list
}

func TestNearbyReasons(t *testing.T) {
	today := day(t, "2026-10-10")
	scores := NearbyScores{Travel: .5, Open: 1, Weather: .94, Budget: 1, Taste: .7, Novelty: .6}
	got := NearbyReasons(scores, NearbyFacts{Minutes: 8.4, Mode: "walk", OpenUntil: "21:00", Today: today, WithinBudget: true})
	equal(t, "설계서의 예", got, []Reason{{ReasonOpenNow, map[string]string{"time": "21:00"}}, {ReasonNear, map[string]string{"min": "8", "mode": "walk"}}})

	// 항목 하나만 점수가 있을 때의 이유
	for name, c := range map[string]struct {
		scores NearbyScores
		facts  NearbyFacts
		want   []Reason
	}{
		"차":        {NearbyScores{Travel: 1}, NearbyFacts{Minutes: .2, Mode: "car"}, []Reason{reason(ReasonNear, "min", "1", "mode", "car")}},
		"대중교통":     {NearbyScores{Travel: 1}, NearbyFacts{Minutes: 9, Mode: "transit"}, []Reason{}},
		"영업시간 모름":  {NearbyScores{Open: .5}, NearbyFacts{}, []Reason{}},
		"비 50%":    {NearbyScores{Weather: 1}, NearbyFacts{Indoor: true, Rain: .5}, []Reason{reason(ReasonRainIndoor)}},
		"비 49%":    {NearbyScores{Weather: 1}, NearbyFacts{Indoor: true, Rain: .49}, []Reason{}},
		"비 오는 야외":  {NearbyScores{Weather: 1}, NearbyFacts{Rain: .9}, []Reason{}},
		"예산":       {NearbyScores{Budget: 1}, NearbyFacts{WithinBudget: true}, []Reason{reason(ReasonWithinBudget)}},
		"예산 모름":    {NearbyScores{Budget: .6}, NearbyFacts{}, []Reason{}},
		"둘 다 또":    {NearbyScores{Taste: 1}, NearbyFacts{BothAgain: true}, []Reason{reason(ReasonBothAgain)}},
		"찜":        {NearbyScores{Novelty: 1}, NearbyFacts{WishedBy: "A", NewArea: true}, []Reason{reason(ReasonWish, "name", "A")}},
		"벚꽃":       {NearbyScores{Novelty: 1}, NearbyFacts{Season: Sakura}, []Reason{reason(ReasonSeason, "kind", "sakura")}},
		"단풍":       {NearbyScores{Novelty: 1}, NearbyFacts{Season: Maple}, []Reason{reason(ReasonSeason, "kind", "maple")}},
		"휴게소":      {NearbyScores{Novelty: 1}, NearbyFacts{Unstamped: true, NewArea: true}, []Reason{reason(ReasonRoadStation)}},
		"처음 가는 지역": {NearbyScores{Novelty: 1}, NearbyFacts{NewArea: true}, []Reason{reason(ReasonNewArea)}},
		"5개월 전":    {NearbyScores{Novelty: 1}, NearbyFacts{LastVisit: ptr(day(t, "2026-05-10")), Today: today}, []Reason{reason(ReasonLongAgo, "months", "5")}},
		"하루 모자람":   {NearbyScores{Novelty: 1}, NearbyFacts{LastVisit: ptr(day(t, "2026-05-11")), Today: today}, []Reason{reason(ReasonLongAgo, "months", "4")}},
		"해를 넘김":    {NearbyScores{Novelty: 1}, NearbyFacts{LastVisit: ptr(day(t, "2025-11-10")), Today: today}, []Reason{reason(ReasonLongAgo, "months", "11")}},
		"한 달 안":    {NearbyScores{Novelty: 1}, NearbyFacts{LastVisit: ptr(day(t, "2026-09-11")), Today: today}, []Reason{}},
	} {
		equal(t, name, NearbyReasons(c.scores, c.facts), c.want)
	}
}

func TestWeekendReasons(t *testing.T) {
	today := day(t, "2026-10-10")
	all := WeekendFacts{Minutes: 75, Today: today, Season: Maple, Unstamped: true, WishedBy: "A"}
	equal(t, "가까운 새 지역", codes(WeekendReasons(WeekendScores{Travel: 1, Visited: 1, Extra: 1}, all)), []ReasonCode{ReasonNear, ReasonNewArea})
	equal(t, "먼 새 지역", codes(WeekendReasons(WeekendScores{Travel: 0, Visited: 1, Extra: 1}, all)), []ReasonCode{ReasonNewArea, ReasonSeason})
	all.LastVisit, all.Season = ptr(today), ""
	equal(t, "찜과 휴게소", codes(WeekendReasons(WeekendScores{}, all)), []ReasonCode{ReasonRoadStation, ReasonWish})
	all.LastVisit = ptr(day(t, "2026-01-10"))
	equal(t, "9개월 전", WeekendReasons(WeekendScores{Visited: .78}, all)[0], reason(ReasonLongAgo, "months", "9"))

	for snow, want := range map[float64]Reason{
		14.9: {}, 15: reason(ReasonSnowWarning, "cm", "15"), 29.9: reason(ReasonSnowWarning, "cm", "29"), 30: reason(ReasonSnowExcluded, "cm", "30"),
	} {
		got, ok := SnowReason(snow)
		equal(t, fmt.Sprint("강설 ", snow), []any{got, ok}, []any{want, want.Code != ""})
	}
}

// north는 기준점에서 북쪽으로 meters만큼 떨어진 점이다.
func north(meters float64) Point {
	return Point{43 + meters/earthMeters*180/math.Pi, 141}
}

func TestClusterLimits(t *testing.T) {
	start := time.Date(2026, 10, 10, 10, 0, 0, 0, time.UTC)
	pair := func(meters float64, gap time.Duration, category string) int {
		return len(Clusters([]Photo{{At: start, Point: north(0)}, {At: start.Add(gap), Point: north(meters), Category: category}}))
	}
	for name, c := range map[string][2]int{
		"200m 안":       {pair(199.9, time.Hour, ""), 1},
		"200m 밖":       {pair(200.1, time.Hour, ""), 2},
		"공원 600m 안":    {pair(599.9, time.Hour, Park), 1},
		"스키장 600m 안":   {pair(599.9, time.Hour, Ski), 1},
		"동물원 600m 밖":   {pair(600.1, time.Hour, AquariumZoo), 2},
		"음식점은 200m":    {pair(300, time.Hour, Restaurant), 2},
		"3시간":          {pair(0, 3*time.Hour, ""), 1},
		"3시간 1초":       {pair(0, 3*time.Hour+time.Second, ""), 2},
		"시속 19.9km":    {pair(19_900, time.Hour, ""), 2},
		"시속 20.1km":    {pair(20_100, time.Hour, ""), 0},
		"같은 시각의 먼 사진":  {pair(1000, 0, ""), 0},
		"사진 없음":        {len(Clusters(nil)), 0},
		"사진 1장뿐이면 남긴다": {len(Clusters([]Photo{{At: start, Point: north(0)}})), 1},
	} {
		equal(t, name, c[0], c[1])
	}

	// 한쪽 이웃과의 속도만 느려도 남긴다
	got := Clusters([]Photo{{ID: "a", At: start, Point: north(0)}, {ID: "b", At: start.Add(time.Hour), Point: north(5000)}, {ID: "c", At: start.Add(2 * time.Hour), Point: north(90_000)}})
	equal(t, "이동 중 사진", len(got), 2)

	equal(t, "거리 1도", math.Round(Point{43, 141}.MetersTo(Point{44, 141})), 111195.0)
	equal(t, "지구 반대편", math.Round(Point{0, 0}.MetersTo(Point{0, 180})), math.Round(math.Pi*earthMeters))
	equal(t, "사진 3장 10분", PhotoConfidence(3, 10*time.Minute), .8)
	equal(t, "사진 3장 10분 미만", PhotoConfidence(3, 10*time.Minute-1), .6)
}

func TestVisitSignals(t *testing.T) {
	combined := CombineConfidence(PhotoConfidence(3, time.Hour), ArrivalConfidence)
	equal(t, "사진과 도착 알림", []any{round4(combined), Confirmed(combined)}, []any{.94, true})
	equal(t, "확정 경계", []bool{Confirmed(.9), Confirmed(.8999), Confirmed(CombineConfidence(.5, .8))}, []bool{true, false, true})
	equal(t, "이름이 맞은 영수증", Confirmed(ReceiptNameConfidence), false)
	equal(t, "체류 시간", []time.Duration{ArrivalDwell(Cafe), ArrivalDwell(Museum), ArrivalDwell(RoadStation)}, []time.Duration{10 * time.Minute, 15 * time.Minute, 5 * time.Minute})

	at := func(minutes int) time.Time { return time.Date(2026, 10, 10, 12, minutes, 0, 0, time.UTC) }
	equal(t, "60분 뒤", SameVisit(at(0), at(10), at(70), at(80)), true)
	equal(t, "61분 뒤", SameVisit(at(0), at(10), at(71), at(80)), false)
	equal(t, "순서가 반대", SameVisit(at(71), at(80), at(0), at(10)), false)
	equal(t, "겹침", SameVisit(at(0), at(60), at(10), at(20)), true)

	clusters := []Cluster{{Start: at(0), End: at(30)}, {Start: at(100), End: at(130)}}
	for minutes, want := range map[int]int{-91: -1, -90: 0, 10: 0, 60: 0, 70: 1, 110: 1, 220: 1, 221: -1} {
		equal(t, fmt.Sprint("영수증 ", minutes, "분"), ReceiptCluster(clusters, at(minutes)), want)
	}
}

func TestPhone(t *testing.T) {
	for _, c := range [][3]string{
		{"+81 11-123-4567", "", "81111234567"},
		{"+81 (0)11-123-4567", "", "81111234567"},
		{"011-123-4567", "JP", "81111234567"},
		{"０１１（１２３）４５６７", "JP", "81111234567"},
		{"010-1234-5678", "KR", "821012345678"},
		{"011-123-4567", "", "0111234567"},
		{"1588-0000", "KR", "15880000"},
		{"110", "JP", ""},
		{"전화 없음", "KR", ""},
	} {
		equal(t, c[0]+" "+c[1], NormalizePhone(c[0], c[1]), c[2])
	}
	equal(t, "비교 값", PhoneKeys("011-123-4567", "JP"), []string{"81111234567", "0111234567"})
	equal(t, "대표번호", PhoneKeys("1588-0000", "KR"), []string{"15880000"})
	equal(t, "번호 없음", len(PhoneKeys("", "JP")), 0)
}

func TestName(t *testing.T) {
	for in, want := range map[string]string{
		"㈱ＡＢＣ　Café": "abccafé", "株式会社 山田屋": "山田屋", "(주)커피-집": "커피집",
		"ｶﾞﾗｽ ﾊﾟﾝ・ｺｰﾋｰ": "ガラスパンコーヒー", "か\u3099・は\u309a・ウ\u3099": "がぱヴ", "「」": "",
	} {
		equal(t, in, NormalizeName(in), want)
	}
	equal(t, "같은 이름", NameSimilarity("ﾗｰﾒﾝ 一番", "ラーメン一番"), 1.0)
	equal(t, "빈 이름", []float64{NameSimilarity("", ""), NameSimilarity("a", "-")}, []float64{0, 0})
	// 「  a」「 ab」「ab 」와 「  a」「 ac」「ac 」
	equal(t, "일부", NameSimilarity("ab", "ac"), .2)
}

func TestFindCandidates(t *testing.T) {
	origin := north(0)
	lookup := Lookup{Name: "ラーメン一番", Phone: "011-123-4567", Country: "JP", GooglePlaceID: "g1", Point: &origin, AreaCode: "01101"}
	phone := Candidate{ID: "phone", Names: []string{"x"}, Phone: "+81 11-123-4567", Point: north(9000)}
	google := Candidate{ID: "google", Names: []string{"y"}, GooglePlaceID: "g1", Point: north(9000)}
	near := Candidate{ID: "near", Names: []string{"z", "ラーメン一番"}, Point: north(149)}
	area := Candidate{ID: "area", Names: []string{"ラーメン一番"}, AreaCode: "01101", Point: north(151)}
	other := Candidate{ID: "other", Names: []string{"ラーメン一番"}, AreaCode: "01102", Point: north(151)}

	all := []Candidate{other, area, near, google, phone}
	for _, want := range []string{"phone", "google", "near", "area"} {
		found, unique := FindCandidates(lookup, all)
		if !unique || len(found) != 1 || found[0].ID != want {
			t.Errorf("%v %v, 기대 %s", found, unique, want)
		}
		all = all[:len(all)-1]
	}
	found, unique := FindCandidates(lookup, all)
	equal(t, "맞는 곳 없음", []any{len(found), unique}, []any{0, false})

	// 「abcd」와 「abce」는 3/7=0.43, 「abxy」는 2/8=0.25
	lookup = Lookup{Name: "abcd", Point: &origin, AreaCode: "01101"}
	named := func(id, name string, meters float64) Candidate {
		return Candidate{ID: id, Names: []string{name}, Point: north(meters), AreaCode: "01101"}
	}
	found, unique = FindCandidates(lookup, []Candidate{named("1", "abce", 50), named("2", "abxy", 1)})
	equal(t, "150m 안 0.4", []any{len(found), unique}, []any{1, true})
	found, _ = FindCandidates(lookup, []Candidate{named("1", "abce", 500)})
	equal(t, "같은 지역 0.6", len(found), 0)

	found, unique = FindCandidates(lookup, []Candidate{named("1", "abce", 10), named("2", "abcd", 90), named("4", "abcd", 80), named("3", "abcd", 80)})
	var ids []string
	for _, c := range found {
		ids = append(ids, c.ID)
	}
	equal(t, "3곳까지", []any{ids, unique}, []any{[]string{"3", "4", "2"}, false})
}

func TestSignalWeight(t *testing.T) {
	equal(t, "중심", SignalWeight(0, Restaurant, false), 1.0)
	equal(t, "60m", round4(SignalWeight(60, Cafe, true)), .4782)
	equal(t, "150m 밖", SignalWeight(150.1, Cafe, true), 0.0)
	weights := map[float64]int{}
	for _, category := range []string{Restaurant, Cafe, Bakery, Bar, Grocery, Shopping, Onsen, Park, Viewpoint, Museum, Attraction, ShrineTemple,
		AquariumZoo, Ski, Camp, Waterside, Activity, Lodging, Station, RoadStation, Clinic, Other} {
		weights[SignalWeight(0, category, false)]++
	}
	equal(t, "분류별 가중치", maps.Equal(weights, map[float64]int{1: 12, .9: 5, .7: 2, .5: 1, .3: 2}), true)
}

func TestInZone(t *testing.T) {
	zones := []Zone{{north(0), 200}, {north(5000), 50}}
	for meters, want := range map[float64]bool{0: true, 199.9: true, 200.1: false, 4950.1: true, 4949: false} {
		equal(t, fmt.Sprint(meters), InZone(north(meters), zones), want)
	}
	equal(t, "구역 없음", InZone(north(0), nil), false)
	equal(t, "경계", InZone(north(100), []Zone{{north(0), north(100).MetersTo(north(0))}}), true)
	equal(t, "잘못된 좌표", InZone(Point{math.NaN(), 141}, zones), true)
}

func TestCanGeofence(t *testing.T) {
	for _, c := range []struct {
		source, provider string
		want             bool
	}{
		{"overture", "google_places", true}, {"osm", "", true}, {"tourapi", "", true}, {"road_station", "", true}, {"user", "", true},
		{"user", "google", false}, {"user", "google_places", false}, {"user", "kakao", false}, {"user", "kakao_mobility", false},
		{"google", "", false}, {"provider", "", false}, {"kakao", "", false}, {"", "", false},
	} {
		equal(t, c.source+"/"+c.provider, CanGeofence(c.source, c.provider), c.want)
	}
}
