package weather

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	shared "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider/providertest"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/discover"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

func areas(count int) []discover.AreaPoint {
	list := make([]discover.AreaPoint, count)
	for i := range list {
		list[i] = discover.AreaPoint{Code: fmt.Sprintf("%05d", i), Center: domain.Point{Lat: 30 + float64(i)/100, Lng: 141.123456}}
	}
	return list
}

const day = `{"daily":{"time":["2027-01-01","2027-01-02"],"weather_code":[85,null],"temperature_2m_max":[0.8,-3.9],"temperature_2m_min":[-7.5,-7.9],` +
	`"precipitation_sum":[12.1,0.5],"precipitation_probability_max":[100,87],"snowfall_sum":[7.28,0.28]}}`

func TestDailyInChunks(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		lat := strings.Split(r.URL.Query().Get("latitude"), ",")
		if lat[0] == "31.0000" { // 두 번째 묶음
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		if len(lat) == 1 {
			_, _ = w.Write([]byte(day))
			return
		}
		if strings.Split(r.URL.Query().Get("longitude"), ",")[0] != "141.1235" || r.URL.Query().Get("timezone") != "Asia/Tokyo" {
			t.Error("요청 값이 다름")
		}
		_, _ = w.Write([]byte("[" + strings.Repeat(day+",", len(lat)-1) + day + "]"))
	}))
	defer server.Close()
	// 201곳은 100, 100, 1곳으로 나뉘고 마지막은 배열이 아닌 객체로 온다.
	days, err := NewOpenMeteo(shared.HTTP{BaseURL: server.URL}, shared.Cache{}).Daily(t.Context(), areas(201))
	if calls.Load() != 3 || !errors.Is(err, domain.ErrRateLimited) || len(days) != 101*2 {
		t.Fatalf("요청 %d, 결과 %d, %v", calls.Load(), len(days), err)
	}
	first, last := days[0], days[len(days)-1]
	if first.AreaCode != "00000" || first.On != "2027-01-01" || *first.Code != 85 || *first.SnowCM != 7.28 || *first.RainProb != 100 || *first.TempMax != .8 {
		t.Errorf("첫날 %v", first.AreaCode)
	}
	if last.AreaCode != "00200" || last.Code != nil || *last.TempMin != -7.9 {
		t.Errorf("마지막 날 %v", last.AreaCode)
	}
}

func TestDailyRejectsBrokenAnswers(t *testing.T) {
	for _, body := range []string{"text", "[]", `{"daily":{"time":["tomorrow"]}}`, `{"error":true,"reason":"limit"}`} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) }))
		if days, err := NewOpenMeteo(shared.HTTP{BaseURL: server.URL}, shared.Cache{}).Daily(t.Context(), areas(1)); err == nil || len(days) != 0 {
			t.Errorf("%s를 받아들임", body)
		}
		server.Close()
	}
}

func TestHourlyIsCachedForAnHour(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte(`{"hourly":{"time":[1798729200,1798732800],"temperature_2m":[0.8,null],"precipitation_probability":[100,90]}}`))
	}))
	defer server.Close()
	now, repository := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), &providertest.Repository{}
	adapter := NewOpenMeteo(shared.HTTP{BaseURL: server.URL}, shared.Cache{Repository: repository, Now: func() time.Time { return now }})
	for range 2 {
		hours, err := adapter.Hourly(t.Context(), areas(1)[0])
		if err != nil || len(hours) != 2 || !hours[0].At.Equal(time.Unix(1798729200, 0)) || *hours[0].Temp != .8 || hours[1].Temp != nil || *hours[1].RainProb != 90 {
			t.Fatal(err, len(hours))
		}
	}
	if calls.Load() != 1 {
		t.Error("한 시간 안에 다시 물음")
	}
	now = now.Add(time.Hour)
	if _, err := adapter.Hourly(t.Context(), areas(1)[0]); err != nil || calls.Load() != 2 {
		t.Error("한 시간이 지나도 다시 묻지 않음", err)
	}
}

func TestSnowDepth(t *testing.T) {
	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.URL.RequestURI())
		switch r.URL.Path {
		case "/bosai/amedas/data/latest_time.txt":
			_, _ = w.Write([]byte("2027-01-01T21:20:00+09:00\n"))
		case "/bosai/amedas/const/amedastable.json":
			_ = json.NewEncoder(w).Encode(map[string]any{"near": map[string]any{"lat": []float64{43, 3}, "lon": []float64{141, 21}},
				"bad": map[string]any{"lat": []float64{43, 3}, "lon": []float64{141, 21.1}}, "far": map[string]any{"lat": []float64{43, 30}, "lon": []float64{141, 21}}})
		case "/bosai/amedas/data/map/20270101210000.json":
			_, _ = w.Write([]byte(`{"near":{"snow":[40,0],"temp":[-1,0]},"far":{"snow":[90,0]},"bad":{"snow":[99,6]},"none":{"temp":[1,0]},"broken":{"snow":[null,null]}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	now := time.Date(2027, 1, 1, 12, 20, 0, 0, time.UTC)
	adapter := NewJMA(shared.HTTP{BaseURL: server.URL}, shared.Cache{Repository: &providertest.Repository{}, Now: func() time.Time { return now }})
	for range 2 {
		if depth, err := adapter.SnowDepth(t.Context(), domain.Point{Lat: 43.06, Lng: 141.354}); err != nil || depth == nil || *depth != 40 {
			t.Fatal("가장 가까운 정상 관측값이 아님", err)
		}
	}
	if depth, err := adapter.SnowDepth(t.Context(), domain.Point{Lat: 35, Lng: 139}); err != nil || depth != nil {
		t.Error("먼 관측소의 값을 씀", err)
	}
	if len(requests) != 3 {
		t.Error("한 시간 안에 다시 물음", requests)
	}
	for _, request := range requests {
		if strings.Contains(request, "43.0") || strings.Contains(request, "?") {
			t.Error("위치를 보냄")
		}
	}
	// 5~11월에는 부르지 않는다. UTC로는 4월이어도 일본이 5월이면 부르지 않는다.
	for _, month := range []time.Time{time.Date(2027, 4, 30, 15, 0, 0, 0, time.UTC), time.Date(2027, 11, 30, 14, 0, 0, 0, time.UTC)} {
		now = month
		if depth, err := adapter.SnowDepth(t.Context(), domain.Point{Lat: 43.06, Lng: 141.354}); err != nil || depth != nil || len(requests) != 3 {
			t.Error("관측하지 않는 달에 부름", month, err)
		}
	}
}
