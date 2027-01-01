package discover

import (
	"context"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/discover"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// weatherAreasSQL은 기본 지역(홋카이도, 서울, 부산, 제주)과 예보 기간 안에 시작하는 여행의 시·군·구이다.
// 카드의 지역은 연결한 장소로 찾고, 없으면 좌표로 찾는다. Google과 카카오의 좌표는 지역 판정에 쓸 수 없다.
const weatherAreasSQL = `WITH trip_areas AS (
	SELECT coalesce(p.area_code, (SELECT ap.code FROM area_parts ap
		WHERE k.coord_source IN ('user', 'overture', 'osm', 'tourapi', 'road_station')
			AND coalesce(k.external_provider, '') !~* '^(google|kakao)' AND ST_Covers(ap.geom, k.geom::geometry) LIMIT 1)) AS code
	FROM trips t JOIN plan_cards k ON k.trip_id = t.id AND k.deleted_at IS NULL
	LEFT JOIN places p ON p.id = k.place_id
	WHERE t.deleted_at IS NULL AND t.end_date >= $1::text::date AND t.start_date < $1::text::date + $2::integer
)
SELECT a.code, ST_Y(a.centroid::geometry), ST_X(a.centroid::geometry) FROM areas a
WHERE a.name <> $3 AND (a.country_code = 'JP' AND a.code LIKE '01%' OR a.country_code = 'KR' AND a.code ~ '^KR-(11|26|50)'
	OR a.code IN (SELECT code FROM trip_areas))
ORDER BY a.code`

// forecastDays는 예보를 받는 날짜 수이다. outbound/weather의 일별 예보와 같다.
const forecastDays = 10

func (r Store) WeatherAreas(ctx context.Context, on domain.Date) ([]app.AreaPoint, error) {
	return collect(ctx, r, func(row pgx.CollectableRow) (app.AreaPoint, error) {
		var a app.AreaPoint
		err := row.Scan(&a.Code, &a.Center.Lat, &a.Center.Lng)
		return a, err
	}, weatherAreasSQL, string(on), forecastDays, undecided)
}

// SaveWeather는 같은 날의 예보를 새 값으로 바꾼다. 그사이에 지워진 지역은 건너뛴다.
func (r Store) SaveWeather(ctx context.Context, days []app.Weather) error {
	areas, dates := make([]string, len(days)), make([]string, len(days))
	codes, probs := make([]*int, len(days)), make([]*int, len(days))
	highs, lows, rains, snows := make([]*float64, len(days)), make([]*float64, len(days)), make([]*float64, len(days)), make([]*float64, len(days))
	for i, day := range days {
		areas[i], dates[i], codes[i], probs[i] = day.AreaCode, string(day.On), day.Code, day.RainProb
		highs[i], lows[i], rains[i], snows[i] = day.TempMax, day.TempMin, day.RainMM, day.SnowCM
	}
	_, err := r.DB(ctx).Exec(ctx, `INSERT INTO area_weather (area_code, on_date, code, temp_max, temp_min, rain_mm, rain_prob, snow_cm, fetched_at)
		SELECT DISTINCT ON (d.area, d.on_date) d.area, d.on_date::date, d.code, d.high, d.low, d.rain, d.prob, d.snow, now()
		FROM unnest($1::text[], $2::text[], $3::integer[], $4::float8[], $5::float8[], $6::float8[], $7::integer[], $8::float8[])
			AS d(area, on_date, code, high, low, rain, prob, snow) JOIN areas a ON a.code = d.area
		ON CONFLICT (area_code, on_date) DO UPDATE SET code = excluded.code, temp_max = excluded.temp_max, temp_min = excluded.temp_min,
			rain_mm = excluded.rain_mm, rain_prob = excluded.rain_prob, snow_cm = excluded.snow_cm, fetched_at = excluded.fetched_at`,
		areas, dates, codes, highs, lows, rains, probs, snows)
	return kit.DatabaseError(err)
}

func (r Store) Weather(ctx context.Context, areaCodes []string, from, to domain.Date) (map[string][]app.Weather, error) {
	result := map[string][]app.Weather{}
	if len(areaCodes) == 0 {
		return result, nil
	}
	days, err := collect(ctx, r, func(row pgx.CollectableRow) (app.Weather, error) {
		var w app.Weather
		err := row.Scan(&w.AreaCode, &w.On, &w.Code, &w.TempMax, &w.TempMin, &w.RainMM, &w.RainProb, &w.SnowCM)
		return w, err
	}, `SELECT area_code, on_date::text, code::integer, temp_max::float8, temp_min::float8, rain_mm::float8, rain_prob::integer, snow_cm::float8
		FROM area_weather WHERE area_code = ANY($1::text[]) AND on_date BETWEEN $2::text::date AND $3::text::date ORDER BY area_code, on_date`,
		areaCodes, string(from), string(to))
	for _, day := range days {
		result[day.AreaCode] = append(result[day.AreaCode], day)
	}
	return result, err
}
