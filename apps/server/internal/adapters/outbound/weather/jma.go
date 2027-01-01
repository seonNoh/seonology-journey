package weather

import (
	"context"
	"net/http"
	"strings"
	"time"

	shared "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/discover"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/place"
)

const (
	JMAProvider = "jma"

	snowTTL     = time.Hour
	stationsTTL = 24 * time.Hour
	snowMeters  = 30_000 // 이보다 먼 관측소의 적설은 그 지역의 값으로 보지 않는다
)

var japan = time.FixedZone("JST", 9*60*60)

// JMA는 discover.SnowObserver를 구현한다. 키가 필요 없다.
type JMA struct {
	http  shared.HTTP
	cache shared.Cache
}

var _ discover.SnowObserver = (*JMA)(nil)

func NewJMA(http shared.HTTP, cache shared.Cache) *JMA {
	return &JMA{http: http.WithDefault("https://www.jma.go.jp"), cache: cache}
}

// snowStation은 적설을 관측한 곳이다.
type snowStation struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
	CM  float64 `json:"cm"`
}

func (a *JMA) SnowDepth(ctx context.Context, at domain.Point) (*float64, error) {
	if month := a.cache.Time().In(japan).Month(); month > time.April && month < time.December {
		return nil, nil
	}
	observed, err := shared.Cached(ctx, a.cache, JMAProvider, "snow", "latest", snowTTL, func() ([]snowStation, error) { return a.observed(ctx) })
	if err != nil {
		return nil, err
	}
	var depth *float64
	nearest := float64(snowMeters)
	for i, station := range observed {
		if meters := place.Point(at).MetersTo(place.Point{Lat: station.Lat, Lng: station.Lng}); meters <= nearest {
			depth, nearest = &observed[i].CM, meters
		}
	}
	return depth, nil
}

// observed는 가장 최근 정시의 관측값과 관측소의 좌표를 합친다. 적설은 정시마다 관측한다.
func (a *JMA) observed(ctx context.Context) ([]snowStation, error) {
	latest, err := a.http.Do(ctx, http.MethodGet, "/bosai/amedas/data/latest_time.txt", nil, nil, nil)
	if err != nil {
		return nil, err
	}
	published, err := time.Parse(time.RFC3339, strings.TrimSpace(string(latest)))
	if err != nil {
		return nil, shared.ErrUnavailable
	}
	stations, err := a.stations(ctx)
	if err != nil {
		return nil, err
	}
	// 값은 [적설, 품질]이다. 품질이 0인 정상값만 쓰고, 관측하지 못하면 적설이 null이다.
	var values map[string]struct{ Snow []*float64 }
	hour := published.In(japan).Truncate(time.Hour).Format("20060102150405")
	if err := a.http.Request(ctx, http.MethodGet, "/bosai/amedas/data/map/"+hour+".json", nil, nil, nil, &values); err != nil {
		return nil, err
	}
	result := []snowStation{}
	for code, value := range values {
		point, ok := stations[code]
		if !ok || len(value.Snow) < 2 || value.Snow[0] == nil || value.Snow[1] == nil || *value.Snow[1] != 0 {
			continue
		}
		result = append(result, snowStation{Lat: point.Lat, Lng: point.Lng, CM: *value.Snow[0]})
	}
	return result, nil
}

func (a *JMA) stations(ctx context.Context) (map[string]domain.Point, error) {
	return shared.Cached(ctx, a.cache, JMAProvider, "stations", "amedas", stationsTTL, func() (map[string]domain.Point, error) {
		// 좌표는 [도, 분]이다.
		var table map[string]struct{ Lat, Lon []float64 }
		if err := a.http.Request(ctx, http.MethodGet, "/bosai/amedas/const/amedastable.json", nil, nil, nil, &table); err != nil {
			return nil, err
		}
		points := make(map[string]domain.Point, len(table))
		for code, station := range table {
			if len(station.Lat) == 2 && len(station.Lon) == 2 {
				points[code] = domain.Point{Lat: station.Lat[0] + station.Lat[1]/60, Lng: station.Lon[0] + station.Lon[1]/60}
			}
		}
		if len(points) == 0 {
			return nil, shared.ErrUnavailable
		}
		return points, nil
	})
}
