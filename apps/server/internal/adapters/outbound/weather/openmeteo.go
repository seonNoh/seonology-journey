// Package weather는 Open-Meteo의 예보와 일본 기상청의 적설 관측을 읽는다.
//
// Open-Meteo에는 시·군·구의 중심만 보낸다. 기상청에는 위치를 보내지 않고 모든 관측소의 값을 받아 서버에서 고른다.
package weather

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	shared "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/discover"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

const (
	OpenMeteoProvider = "open-meteo"

	dailyAreas    = 100 // 한 번에 묻는 지역
	dailyParallel = 3
	dailyDays     = 10
	hourlyDays    = 7
	hourlyTTL     = time.Hour
)

// OpenMeteo는 discover.Forecaster를 구현한다. 키가 필요 없다.
type OpenMeteo struct {
	http  shared.HTTP
	cache shared.Cache
}

var _ discover.Forecaster = (*OpenMeteo)(nil)

func NewOpenMeteo(http shared.HTTP, cache shared.Cache) *OpenMeteo {
	return &OpenMeteo{http: http.WithDefault("https://api.open-meteo.com"), cache: cache}
}

// forecastQuery의 시간대는 일본과 한국이 같으므로 하나만 쓴다.
func forecastQuery(areas []discover.AreaPoint, days int) url.Values {
	lat, lng := make([]string, len(areas)), make([]string, len(areas))
	for i, area := range areas {
		lat[i], lng[i] = strconv.FormatFloat(area.Center.Lat, 'f', 4, 64), strconv.FormatFloat(area.Center.Lng, 'f', 4, 64)
	}
	return url.Values{"latitude": {strings.Join(lat, ",")}, "longitude": {strings.Join(lng, ",")},
		"timezone": {"Asia/Tokyo"}, "forecast_days": {strconv.Itoa(days)}}
}

type dailyForecast struct {
	Daily struct {
		Time        []string
		WeatherCode []*int     `json:"weather_code"`
		TempMax     []*float64 `json:"temperature_2m_max"`
		TempMin     []*float64 `json:"temperature_2m_min"`
		RainMM      []*float64 `json:"precipitation_sum"`
		RainProb    []*int     `json:"precipitation_probability_max"`
		SnowCM      []*float64 `json:"snowfall_sum"`
	}
}

func (a *OpenMeteo) Daily(ctx context.Context, areas []discover.AreaPoint) ([]discover.Weather, error) {
	chunks := slices.Collect(slices.Chunk(areas, dailyAreas))
	results, failures := make([][]discover.Weather, len(chunks)), make([]error, len(chunks))
	slots := make(chan struct{}, dailyParallel)
	var calls sync.WaitGroup
	for i, chunk := range chunks {
		calls.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			results[i], failures[i] = a.dailyChunk(ctx, chunk)
		})
	}
	calls.Wait()
	return slices.Concat(results...), errors.Join(failures...)
}

func (a *OpenMeteo) dailyChunk(ctx context.Context, areas []discover.AreaPoint) ([]discover.Weather, error) {
	query := forecastQuery(areas, dailyDays)
	query.Set("daily", "weather_code,temperature_2m_max,temperature_2m_min,precipitation_sum,precipitation_probability_max,snowfall_sum")
	raw, err := a.http.Do(ctx, http.MethodGet, "/v1/forecast", query, nil, nil)
	if err != nil {
		return nil, err
	}
	var forecasts []dailyForecast
	// 좌표가 하나이면 배열이 아니라 객체로 온다.
	if !bytes.HasPrefix(bytes.TrimSpace(raw), []byte("[")) {
		raw = slices.Concat([]byte("["), raw, []byte("]"))
	}
	if json.Unmarshal(raw, &forecasts) != nil || len(forecasts) != len(areas) {
		return nil, shared.ErrUnavailable
	}
	var result []discover.Weather
	for i, forecast := range forecasts {
		d := forecast.Daily
		if len(d.Time) == 0 {
			return nil, shared.ErrUnavailable
		}
		for n, on := range d.Time {
			if !domain.Date(on).Valid() {
				return nil, shared.ErrUnavailable
			}
			result = append(result, discover.Weather{AreaCode: areas[i].Code, On: domain.Date(on), Code: at(d.WeatherCode, n), TempMax: at(d.TempMax, n),
				TempMin: at(d.TempMin, n), RainMM: at(d.RainMM, n), RainProb: at(d.RainProb, n), SnowCM: at(d.SnowCM, n)})
		}
	}
	return result, nil
}

// at은 빠진 값을 nil로 바꾼다.
func at[T any](values []*T, i int) *T {
	if i >= len(values) {
		return nil
	}
	return values[i]
}

func (a *OpenMeteo) Hourly(ctx context.Context, area discover.AreaPoint) ([]discover.HourWeather, error) {
	return shared.Cached(ctx, a.cache, OpenMeteoProvider, "hourly", area.Code, hourlyTTL, func() ([]discover.HourWeather, error) {
		query := forecastQuery([]discover.AreaPoint{area}, hourlyDays)
		query.Set("hourly", "temperature_2m,precipitation_probability")
		query.Set("timeformat", "unixtime")
		var out struct {
			Hourly struct {
				Time     []int64
				Temp     []*float64 `json:"temperature_2m"`
				RainProb []*int     `json:"precipitation_probability"`
			}
		}
		if err := a.http.Request(ctx, http.MethodGet, "/v1/forecast", query, nil, nil, &out); err != nil {
			return nil, err
		}
		if len(out.Hourly.Time) == 0 {
			return nil, shared.ErrUnavailable
		}
		hours := make([]discover.HourWeather, len(out.Hourly.Time))
		for i, unix := range out.Hourly.Time {
			hours[i] = discover.HourWeather{At: time.Unix(unix, 0).UTC(), Temp: at(out.Hourly.Temp, i), RainProb: at(out.Hourly.RainProb, i)}
		}
		return hours, nil
	})
}
