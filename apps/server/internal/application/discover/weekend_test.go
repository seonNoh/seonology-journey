package discover

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/place"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const sat, sun = domain.Date("2027-05-22"), domain.Date("2027-05-23")

func area(code, region string, minutes int) AreaCandidate {
	return AreaCandidate{AreaPoint: AreaPoint{Code: code, Center: at(float64(minutes) * 1000)}, Name: code, Subregion: &region, Minutes: &minutes}
}

func (w *world) forecast(code string, satRain, sunRain int, snow float64) {
	w.weather[code] = []Weather{sunny(code, sat, satRain, 18, snow/2), sunny(code, sun, sunRain, 18, snow/2)}
}

func job(slot time.Time) domain.OutboxJob {
	payload, _ := json.Marshal(map[string]string{"scheduled_at": slot.UTC().Format(time.RFC3339)})
	return domain.OutboxJob{Payload: payload}
}

func areaCodes(areas []SavedArea) []string {
	var result []string
	for _, a := range areas {
		result = append(result, a.AreaCode)
	}
	return result
}

func TestWeekendOf(t *testing.T) {
	for day, want := range map[string]domain.Date{"2027-05-20": sat, "2027-05-22": sat, "2027-05-23": sat, "2027-05-24": "2027-05-29"} {
		if got := weekendOf(dayOf(domain.Date(day))); got != want {
			t.Errorf("%s: %s", day, got)
		}
	}
}

func TestWeekendPicksOnePerSubregion(t *testing.T) {
	w := newWorld()
	for i := range 7 {
		// 두 곳씩 같은 진흥국이다.
		w.areas = append(w.areas, area(fmt.Sprintf("01%d01", i), fmt.Sprint("진흥국", i/2), 60+i))
		w.forecast(w.areas[i].Code, 0, 0, 0)
	}
	w.areas = append(w.areas, area("13101", "", 80), area("13102", "", 81), area("13103", "", 400))
	plans, err := w.service(t, noon).computeWeekend(t.Context(), sat)
	if err != nil {
		t.Fatal(err)
	}
	if got := areaCodes(plans[0].Areas); !slices.Equal(got, []string{"01001", "01201", "01401", "01601", "13101"}) {
		t.Errorf("지역 %v", got)
	}
}

func TestWeekendSnow(t *testing.T) {
	w := newWorld()
	w.areas = []AreaCandidate{area("01101", "a", 60), area("01202", "b", 60), area("01203", "c", 60)}
	w.forecast("01101", 0, 0, 14.9)
	w.forecast("01202", 0, 0, 18)
	w.forecast("01203", 0, 0, 32)
	service := w.service(t, noon)
	plans, err := service.computeWeekend(t.Context(), sat)
	if err != nil || !slices.Equal(areaCodes(plans[0].Areas), []string{"01101", "01202"}) || !slices.Equal(areaCodes(plans[0].Excluded), []string{"01203"}) {
		t.Fatal(err, areaCodes(plans[0].Areas), areaCodes(plans[0].Excluded))
	}
	if ratio := plans[0].Areas[1].Score / plans[0].Areas[0].Score; math.Abs(ratio-.6) > 1e-9 {
		t.Errorf("감점 %f", ratio)
	}
	warning := plans[0].Areas[1].Reasons
	if last := warning[len(warning)-1]; last.Code != place.ReasonSnowWarning || last.Params["cm"] != "18" {
		t.Errorf("경고 %v", last)
	}
	plan, err := service.Weekend(t.Context(), me, 0)
	if err != nil || len(plan.Excluded) != 1 || plan.Excluded[0].Reason != place.ReasonSnowExcluded || *plan.Excluded[0].SnowCM != 32 {
		t.Fatal("제외한 지역을 읽지 못함", err)
	}
}

// 하루만 좋으면 그날을 당일로 제안한다. 당일로 갈 수 없는 먼 지역은 1박에 남는다.
func TestWeekendSingleGoodDay(t *testing.T) {
	w := newWorld()
	w.areas = []AreaCandidate{area("01101", "a", 60), area("01202", "b", 200)}
	w.forecast("01101", 90, 0, 0)
	w.forecast("01202", 90, 0, 0)
	service := w.service(t, noon)
	plans, err := service.computeWeekend(t.Context(), sat)
	if err != nil || !slices.Equal(areaCodes(plans[0].Areas), []string{"01101"}) || !slices.Equal(areaCodes(plans[1].Areas), []string{"01202"}) {
		t.Fatal(err, areaCodes(plans[0].Areas), areaCodes(plans[1].Areas))
	}
	plan, err := service.Weekend(t.Context(), me, 0)
	if err != nil || len(plan.Areas[0].Weather) != 1 || plan.Areas[0].Weather[0].On != sun {
		t.Error("좋은 날만 보여 주지 않음", err)
	}
	// 이동 1, 날씨 1, 볼거리 0, 방문 1, 계절 0
	if got := plan.Areas[0].Score; math.Abs(got-.65) > 1e-9 {
		t.Errorf("좋은 날의 날씨로 계산하지 않음: %f", got)
	}
	if plan, err = service.Weekend(t.Context(), me, 1); err != nil || len(plan.Areas[0].Weather) != 2 || plan.MinutesLimit != 360 {
		t.Error("1박은 이틀을 보여 주어야 함", err)
	}
}

func TestWeekendUsesDaytimeForecast(t *testing.T) {
	w := newWorld()
	w.areas = []AreaCandidate{area("01101", "a", 60)}
	w.forecast("01101", 100, 100, 0) // 비는 밤에만 온다
	for _, day := range []domain.Date{sat, sun} {
		for hour := range 24 {
			rain := 100
			if hour >= 9 && hour < 17 {
				rain = 0
			}
			w.hours["01101"] = append(w.hours["01101"], HourWeather{At: dayOf(day).Add(time.Duration(hour) * time.Hour).UTC(), Temp: ptr(18.0), RainProb: &rain})
		}
	}
	plans, err := w.service(t, noon).computeWeekend(t.Context(), sat)
	if err != nil || math.Abs(plans[0].Areas[0].Score-.65) > 1e-9 {
		t.Error("9~17시의 예보를 쓰지 않음", err, plans[0].Areas[0].Score)
	}
}

func TestDriveMinutes(t *testing.T) {
	home := origin{at: &sapporo, area: "01101"}
	known := area("01202", "a", 100)
	unknown := known
	unknown.Minutes, unknown.Center = nil, at(80_000)
	// 표에 있는 값과 어림값 모두 겨울 배율을 한 번만 곱한다.
	if got, ok := home.drive(known, time.January); !ok || got != 125 {
		t.Error("표의 값", got)
	}
	if got, ok := home.drive(unknown, time.May); !ok || math.Abs(got-(5+80*1.35/80*60)) > .2 {
		t.Error("어림값", got)
	}
	winter, _ := home.drive(unknown, time.March)
	if summer, _ := home.drive(unknown, time.April); math.Abs(winter/summer-1.25) > 1e-9 {
		t.Error("겨울 배율", winter/summer)
	}
	unknown.Code = "02201"
	if _, ok := home.drive(unknown, time.May); ok {
		t.Error("바다 건너를 차로 가는 것으로 계산함")
	}
	if _, ok := (origin{}).drive(unknown, time.May); ok {
		t.Error("집 위치가 없는데 어림함")
	}
	if got, ok := (origin{}).drive(known, time.May); !ok || got != 100 {
		t.Error("집 위치가 없어도 표의 값은 써야 함")
	}
}

func TestWeekendWithoutHome(t *testing.T) {
	w := newWorld()
	w.areas = []AreaCandidate{area("01101", "a", 60)}
	w.areas[0].Minutes = nil
	service := w.service(t, "2027-05-20 18:00")
	if err := service.runWeekend(t.Context(), job(clock(t, "2027-05-20 18:00"))); err != nil || len(w.pushed) != 0 {
		t.Fatal("추천이 없는데 알림을 보냄", err)
	}
	plan, err := service.Weekend(t.Context(), me, 0)
	if err != nil || plan.Areas == nil || len(plan.Areas) != 0 || plan.Saturday != sat || plan.ComputedAt.IsZero() {
		t.Error("빈 계획이 아님", err)
	}
	w.home = ptr(at(30_000))
	if plans, err := service.computeWeekend(t.Context(), sat); err != nil || len(plans[0].Areas) != 1 {
		t.Error("집 위치로 어림하지 않음", err)
	}
}

func TestCourse(t *testing.T) {
	stop := func(n byte, category string, meters float64) AreaPlace {
		return AreaPlace{PlaceID: placeID(n), Category: category, Geom: at(meters), History: place.History{Category: category}}
	}
	best := stop(3, place.Museum, 5000)
	best.History.Wished = true
	never := stop(4, place.Restaurant, 5001)
	never.History.Again = []int{-1}
	a := area("01101", "a", 60)
	a.Center = at(0)
	a.Places = []AreaPlace{stop(1, place.Cafe, 0), stop(2, place.Cafe, 4800), best, never, stop(5, place.Restaurant, 6000), stop(6, place.Park, 0),
		stop(7, place.Onsen, 0), stop(8, place.Onsen, 7000), stop(9, place.RoadStation, 60_000)}
	got := course(a, &tastes{scores: map[string]float64{}})
	if want := []domain.ID{placeID(2), placeID(3), placeID(5), placeID(8)}; !slices.Equal(got, want) {
		t.Errorf("코스 %v", got)
	}
	a.Places = a.Places[:1]
	if got = course(a, &tastes{scores: map[string]float64{}}); !slices.Equal(got, []domain.ID{placeID(1)}) {
		t.Error("볼거리가 없는 지역의 코스", got)
	}
}

func TestWeekendJob(t *testing.T) {
	w := newWorld()
	w.areas = []AreaCandidate{area("01101", "a", 60)}
	w.areas[0].LastOn = ptr(domain.Date("2026-11-01"))
	w.areas[0].Places = []AreaPlace{{PlaceID: placeID(1), Category: place.Cafe, Geom: w.areas[0].Center}, {PlaceID: placeID(2), Category: place.Museum, Geom: w.areas[0].Center}}
	w.forecast("01101", 0, 0, 0)
	w.hidden[placeID(1)] = true
	service := w.service(t, "2027-05-20 18:01")
	if err := service.JobHandlers()[WeekendJob](t.Context(), job(clock(t, "2027-05-20 18:00"))); err != nil {
		t.Fatal(err)
	}
	if len(w.weekends) != 2 || len(w.weatherSaved) == 0 || len(w.pushed) != 2 {
		t.Fatal("당일과 1박, 날씨, 알림을 모두 처리하지 않음", len(w.weekends), len(w.pushed))
	}
	if w.pushed[me].Data["kind"] != PushKindWeekend || w.pushed[me].Title == w.pushed[partner].Title {
		t.Error("알림의 종류나 언어가 다름")
	}
	plan, err := service.Weekend(t.Context(), me, 0)
	if err != nil {
		t.Fatal(err)
	}
	got := plan.Areas[0]
	if got.Minutes != 60 || !got.Visited || len(got.Places) != 1 || got.Places[0].ID != placeID(2) || *got.EstimatedJPY != 2000 {
		t.Error("지역의 내용이 다름")
	}

	// 한 사람에게 실패해도 작업은 성공해야 다른 사람이 두 번 받지 않는다. 날씨를 받지 못해도 저장된 예보로 계산한다.
	w.pushDown, w.down, w.pushed = true, true, map[string]ports.PushMessage{}
	if err := service.runWeekend(t.Context(), job(clock(t, "2027-05-20 18:00"))); err != nil || len(w.pushed) != 1 {
		t.Error(err, len(w.pushed))
	}
}

func TestWeatherJobRecomputesOnFridayEvening(t *testing.T) {
	for slot, want := range map[string]int{"2027-05-21 18:00": 2, "2027-05-21 07:00": 0, "2027-05-20 18:00": 0} {
		w := newWorld()
		w.areas = []AreaCandidate{area("01101", "a", 60)}
		w.forecast("01101", 0, 0, 0)
		// 늦게 실행해도 예약된 시각으로 판단한다.
		service := w.service(t, "2027-05-22 01:00")
		if err := service.JobHandlers()[WeatherJob](t.Context(), job(clock(t, slot))); err != nil || len(w.weekends) != want || len(w.pushed) != 0 || len(w.weatherSaved) == 0 {
			t.Errorf("%s: %v, 계획 %d", slot, err, len(w.weekends))
		}
	}
	w := newWorld()
	w.down = true
	if err := w.service(t, noon).runWeather(t.Context(), domain.OutboxJob{}); err == nil {
		t.Error("예보를 받지 못했는데 다시 시도하지 않음")
	}
}
