package discover

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/discover"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/place"
)

// confirmed는 세는 방문이다. alias는 place_visits의 별칭이다.
func confirmed(alias string) string {
	return alias + ".state = 'confirmed' AND " + alias + ".deleted_at IS NULL"
}

// ratingsSQL은 사람마다 가장 최근 평가만 쓴 요약이다. 바깥의 장소는 p이다.
var ratingsSQL = `SELECT avg(x.stars)::float8 AS stars, min(x.again)::integer AS again, count(*) FILTER (WHERE x.again = 1) AS liked FROM (
		SELECT DISTINCT ON (vr.user_sub) vr.stars, vr.again
		FROM visit_ratings vr JOIN place_visits pv ON pv.id = vr.visit_id
		WHERE pv.place_id = p.id AND ` + confirmed("pv") + `
		ORDER BY vr.user_sub, pv.arrived_at DESC
	) x`

const notDismissed = `NOT EXISTS (SELECT 1 FROM place_dismissals d WHERE d.place_id = p.id AND d.user_sub = $1 AND d.until_on > $2::text::date)`

// candidateSQL은 app.Candidate의 칸이다. $1은 조회하는 사람, $2는 현지 날짜이고 cand에는 장소 번호와 거리(m)가 있다.
var candidateSQL = `SELECT p.id, p.category, p.indoor, p.opening_hours, p.area_code, p.spend_per_person_jpy,
	ST_Y(p.geom::geometry), ST_X(p.geom::geometry), c.meters,
	w.id IS NOT NULL, u.display_name, coalesce(cardinality(w.liked_by), 0), v.visits, v.last_on::text, r.stars, r.again,
	r.liked >= 2 AND r.liked >= (SELECT count(*) FROM users),
	p.area_code IS NOT NULL AND NOT EXISTS (SELECT 1 FROM been WHERE been.area_code = p.area_code)
FROM cand c JOIN places p ON p.id = c.id
LEFT JOIN wish_places w ON w.place_id = p.id AND w.archived_at IS NULL AND w.deleted_at IS NULL
LEFT JOIN users u ON u.sub = w.added_by
LEFT JOIN place_profiles f ON f.place_id = p.id
CROSS JOIN LATERAL (
	SELECT count(*)::integer AS visits, max(pv.visited_on) AS last_on FROM place_visits pv WHERE pv.place_id = p.id AND ` + confirmed("pv") + `
) v
CROSS JOIN LATERAL (` + ratingsSQL + `) r
WHERE NOT coalesce(f.hidden, false) AND r.again IS DISTINCT FROM -1 AND ` + notDismissed

// beenSQL은 다녀온 시·군·구이다. 방문에 지역이 없으면 장소의 지역을 쓴다.
var beenSQL = `been AS (
	SELECT DISTINCT coalesce(pv.area_code, q.area_code) AS area_code
	FROM place_visits pv LEFT JOIN places q ON q.id = pv.place_id WHERE ` + confirmed("pv") + `
)`

func scanCandidate(row pgx.CollectableRow) (app.Candidate, error) {
	var c app.Candidate
	err := row.Scan(&c.PlaceID, &c.Category, &c.Indoor, &c.OpeningHours, &c.AreaCode, &c.SpendPerPersonJPY, &c.Geom.Lat, &c.Geom.Lng, &c.DistanceM,
		&c.Wished, &c.WishedBy, &c.LikedCount, &c.Visits, &c.LastOn, &c.Stars, &c.Again, &c.BothAgain, &c.NewArea)
	return c, err
}

// nearbySQL은 분류마다 가까운 40곳에 범위 안의 다녀온 곳과 찜한 곳을 모두 더한다. $3 경도, $4 위도, $5 반경(m), $6 분류이다.
var nearbySQL = `WITH here AS MATERIALIZED (SELECT ST_SetSRID(ST_MakePoint($3, $4), 4326)::geography AS g),
near AS (
	SELECT p.id FROM here, unnest($6::text[]) AS c(category), LATERAL (
		SELECT id FROM places
		WHERE category = c.category AND ST_DWithin(geom, here.g, $5) AND missing_since IS NULL AND merged_into IS NULL
		ORDER BY geom <-> here.g LIMIT 40
	) p
	UNION
	SELECT p.id FROM here, places p
	WHERE p.in_use AND p.category = ANY($6) AND ST_DWithin(p.geom, here.g, $5) AND p.merged_into IS NULL
), cand AS (
	SELECT p.id, round(ST_Distance(p.geom, here.g))::integer AS meters FROM here, near JOIN places p USING (id)
), ` + beenSQL + `
` + candidateSQL

func (r Store) NearbyCandidates(ctx context.Context, userSub string, at domain.Point, radiusM int, categories []string, on domain.Date) ([]app.Candidate, error) {
	return collect(ctx, r, scanCandidate, nearbySQL, userSub, string(on), at.Lng, at.Lat, radiusM, categories)
}

var revisitSQL = `WITH cand AS (
	SELECT DISTINCT p.id, 0 AS meters FROM place_visits pv JOIN places p ON p.id = pv.place_id
	WHERE ` + confirmed("pv") + ` AND p.merged_into IS NULL
), ` + beenSQL + `
` + candidateSQL

func (r Store) RevisitCandidates(ctx context.Context, userSub string, on domain.Date) ([]app.Candidate, error) {
	return collect(ctx, r, scanCandidate, revisitSQL, userSub, string(on))
}

// weekendSQL은 discover/weekend_candidates.sql이다. 이동 시간 표가 비어 있어도 지역을 반환하고, 시간 한도와 겨울 배율은 서비스가 적용한다.
// 같은 도로 휴게소가 OSM에도 있으므로 모두 다녀왔는지는 국토교통성 목록으로만 판정한다.
// 장소는 지역과 분류마다 12곳까지이며 찜한 곳이 먼저이다. $1은 분류, $2는 소속이 없는 지역의 이름이다.
var weekendSQL = `WITH visited AS (
	SELECT coalesce(pv.area_code, q.area_code) AS area_code, max(pv.visited_on) AS last_on
	FROM place_visits pv LEFT JOIN places q ON q.id = pv.place_id WHERE ` + confirmed("pv") + ` GROUP BY 1
), ranked AS (
	SELECT p.id, p.area_code, p.category, p.geom, p.spend_per_person_jpy, w.id IS NOT NULL AS wished,
		coalesce(cardinality(w.liked_by), 0) AS liked,
		row_number() OVER (PARTITION BY p.area_code, p.category ORDER BY (w.id IS NOT NULL) DESC, p.in_use DESC, p.confidence DESC NULLS LAST, p.id) AS position
	FROM places p
	LEFT JOIN wish_places w ON w.place_id = p.id AND w.archived_at IS NULL AND w.deleted_at IS NULL
	LEFT JOIN place_profiles f ON f.place_id = p.id
	WHERE p.area_code IS NOT NULL AND p.category = ANY($1::text[]) AND p.missing_since IS NULL AND p.merged_into IS NULL
		AND NOT coalesce(f.hidden, false)
), listed AS (
	SELECT p.area_code, jsonb_agg(jsonb_build_object('id', p.id, 'category', p.category, 'lat', ST_Y(p.geom::geometry), 'lng', ST_X(p.geom::geometry),
		'spend', p.spend_per_person_jpy, 'wished', p.wished, 'liked', p.liked, 'stars', r.stars, 'again', r.again,
		'days', greatest(0, (now() AT TIME ZONE 'Asia/Tokyo')::date - v.last_on)) ORDER BY p.category, p.position) AS places
	FROM ranked p
	CROSS JOIN LATERAL (SELECT max(pv.visited_on) AS last_on FROM place_visits pv WHERE pv.place_id = p.id AND ` + confirmed("pv") + `) v
	CROSS JOIN LATERAL (` + ratingsSQL + `) r
	WHERE p.position <= 12 GROUP BY p.area_code
), stations AS (
	SELECT p.area_code, bool_and(EXISTS (SELECT 1 FROM place_visits pv WHERE pv.place_id = p.id AND ` + confirmed("pv") + `)) AS stamped
	FROM places p WHERE p.category = 'road_station' AND p.source = 'road_station' AND cardinality($1::text[]) > 0 AND p.missing_since IS NULL AND p.merged_into IS NULL
	GROUP BY p.area_code
)
SELECT a.code, a.name, a.name_ko, a.subregion, ST_Y(a.centroid::geometry), ST_X(a.centroid::geometry), t.minutes, v.last_on::text, s.stamped, l.places
FROM areas a
LEFT JOIN area_travel_times t ON t.area_code = a.code AND t.origin = 'home' AND t.mode = 'car'
LEFT JOIN visited v ON v.area_code = a.code
LEFT JOIN stations s ON s.area_code = a.code
LEFT JOIN listed l ON l.area_code = a.code
WHERE a.name <> $2 AND (l.places IS NOT NULL OR cardinality($1::text[]) = 0)
ORDER BY a.code`

type weekendPlace struct {
	ID       domain.ID `json:"id"`
	Category string    `json:"category"`
	Lat      float64   `json:"lat"`
	Lng      float64   `json:"lng"`
	Spend    *int64    `json:"spend"`
	Wished   bool      `json:"wished"`
	Liked    int       `json:"liked"`
	Stars    *float64  `json:"stars"`
	Again    *int      `json:"again"`
	Days     *int      `json:"days"`
}

func (p weekendPlace) place() app.AreaPlace {
	result := app.AreaPlace{PlaceID: p.ID, Category: p.Category, Geom: domain.Point{Lat: p.Lat, Lng: p.Lng}, SpendPerPersonJPY: p.Spend, LikedCount: p.Liked,
		History: place.History{Category: p.Category, Wished: p.Wished, Stars: p.Stars}}
	if p.Days != nil {
		result.History.Days = *p.Days
	}
	if p.Again != nil {
		result.History.Again = []int{*p.Again}
	}
	return result
}

// WeekendCandidates는 분류가 비어 있으면 장소와 도로 휴게소를 읽지 않고 모든 지역을 반환한다.
func (r Store) WeekendCandidates(ctx context.Context, categories []string) ([]app.AreaCandidate, error) {
	return collect(ctx, r, func(row pgx.CollectableRow) (app.AreaCandidate, error) {
		var a app.AreaCandidate
		var raw []byte
		if err := row.Scan(&a.Code, &a.Name, &a.NameKo, &a.Subregion, &a.Center.Lat, &a.Center.Lng, &a.Minutes, &a.LastOn, &a.Stamped, &raw); err != nil || raw == nil {
			return a, err
		}
		var places []weekendPlace
		if err := json.Unmarshal(raw, &places); err != nil {
			return a, err
		}
		for _, p := range places {
			a.Places = append(a.Places, p.place())
		}
		return a, nil
	}, weekendSQL, append([]string{}, categories...), undecided)
}

func (r Store) Stars(ctx context.Context) (map[string]map[string][]float64, error) {
	result := map[string]map[string][]float64{}
	rows, err := r.DB(ctx).Query(ctx, `SELECT p.category, vr.user_sub, array_agg(vr.stars::float8)
		FROM visit_ratings vr JOIN place_visits pv ON pv.id = vr.visit_id JOIN places p ON p.id = pv.place_id
		WHERE vr.stars IS NOT NULL AND `+confirmed("pv")+` GROUP BY p.category, vr.user_sub`)
	if err != nil {
		return nil, kit.DatabaseError(err)
	}
	var category, sub string
	var stars []float64
	_, err = pgx.ForEachRow(rows, []any{&category, &sub, &stars}, func() error {
		if result[category] == nil {
			result[category] = map[string][]float64{}
		}
		result[category][sub] = append([]float64(nil), stars...)
		return nil
	})
	return result, kit.DatabaseError(err)
}

func (r Store) Home(ctx context.Context) (*domain.Point, error) {
	var lat, lng *float64
	err := r.DB(ctx).QueryRow(ctx, `SELECT ST_Y(home_geom::geometry), ST_X(home_geom::geometry) FROM household_settings WHERE id = 1`).Scan(&lat, &lng)
	if err != nil || lat == nil || lng == nil {
		return nil, kit.DatabaseError(err)
	}
	return &domain.Point{Lat: *lat, Lng: *lng}, nil
}

// budgetSQL은 공동의 전체 예산에서 조회하는 사람이 볼 수 있는 지출을 뺀다. 지출의 조건은 가계부의 월 요약과 같다.
// 환율을 모르는 예산이 있으면 금액을 알 수 없으므로 NULL이다. 여행 예산은 오늘을 포함해 남은 날짜로 나눈다.
var budgetSQL = `WITH trip AS (
	SELECT id, end_date - $2::text::date + 1 AS days FROM trips
	WHERE deleted_at IS NULL AND $2::text::date BETWEEN start_date AND end_date ORDER BY start_date DESC, id DESC LIMIT 1
), month AS (
	SELECT date_trunc('month', ($2::text::date - (month_start_day - 1))::timestamp)::date AS first, month_start_day - 1 AS shift
	FROM household_settings WHERE id = 1
), budget AS (
	SELECT CASE WHEN bool_and(b.currency = 'JPY' OR x.rate IS NOT NULL) THEN
		sum(CASE WHEN b.currency = 'JPY' THEN b.amount_minor ELSE b.amount_minor / power(10::numeric, c.exponent) / x.rate END) END AS total
	FROM budgets b JOIN currencies c ON c.code = b.currency
	LEFT JOIN LATERAL (
		SELECT f.rate FROM fx_rates f WHERE f.base = 'JPY' AND f.quote = b.currency AND f.rate_date <= $2::text::date AND f.rate > 0
		ORDER BY f.rate_date DESC, f.source LIMIT 1
	) x ON true
	WHERE b.category_id IS NULL AND b.owner_sub IS NULL AND CASE WHEN EXISTS (SELECT 1 FROM trip)
		THEN b.kind = 'trip' AND b.trip_id = (SELECT id FROM trip)
		ELSE b.kind = 'monthly' AND b.month = (SELECT first FROM month) END
), spent AS (
	SELECT coalesce(sum(s.base_minor_jpy), 0) AS total
	FROM ledger_transactions t JOIN ledger_splits s ON s.transaction_id = t.id
	WHERE t.type IN ('expense', 'refund') AND t.status <> 'voided' AND t.deleted_at IS NULL AND ` + kit.VisibleClause("t", 1) + `
		AND CASE WHEN EXISTS (SELECT 1 FROM trip) THEN t.trip_id = (SELECT id FROM trip)
			ELSE t.booked_on >= (SELECT first + shift FROM month)
				AND t.booked_on < (SELECT (first + interval '1 month')::date + shift FROM month) END
)
SELECT floor((budget.total - spent.total) / coalesce((SELECT days FROM trip), 1))::bigint FROM budget, spent`

func (r Store) BudgetLeft(ctx context.Context, userSub string, on domain.Date) (*int64, error) {
	var left *int64
	err := r.DB(ctx).QueryRow(ctx, budgetSQL, userSub, string(on)).Scan(&left)
	return left, kit.DatabaseError(err)
}

// Dismiss는 합쳐진 장소이면 남은 장소를 뺀다.
func (r Store) Dismiss(ctx context.Context, userSub string, placeID domain.ID, until domain.Date) error {
	tag, err := r.DB(ctx).Exec(ctx, `INSERT INTO place_dismissals (user_sub, place_id, until_on)
		SELECT $1, coalesce(merged_into, id), $3::text::date FROM places WHERE id = $2
		ON CONFLICT (user_sub, place_id) DO UPDATE SET until_on = excluded.until_on`, userSub, placeID, string(until))
	if err == nil && tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return kit.DatabaseError(err)
}

// visitedSQL의 금액은 조회하는 사람이 볼 수 있는 거래만 더한다. 거래의 지역은 연결된 방문, 장소의 순서로 정한다.
var visitedSQL = `WITH visits AS (
	SELECT coalesce(pv.area_code, q.area_code) AS code, count(*)::integer AS visits, min(pv.visited_on) AS first_on, max(pv.visited_on) AS last_on
	FROM place_visits pv LEFT JOIN places q ON q.id = pv.place_id WHERE ` + confirmed("pv") + ` GROUP BY 1
), spent AS (
	SELECT coalesce(pv.area_code, q.area_code) AS code, sum(s.base_minor_jpy)::bigint AS total
	FROM ledger_transactions t JOIN ledger_splits s ON s.transaction_id = t.id
	LEFT JOIN place_visits pv ON pv.id = t.visit_id AND pv.deleted_at IS NULL
	LEFT JOIN places q ON q.id = coalesce(t.place_id, pv.place_id)
	WHERE t.type IN ('expense', 'refund') AND t.status <> 'voided' AND t.deleted_at IS NULL AND ` + kit.VisibleClause("t", 1) + ` GROUP BY 1
)
SELECT a.code, a.name, a.name_ko, a.prefecture, v.visits, v.first_on::text, v.last_on::text, coalesce(s.total, 0)
FROM visits v JOIN areas a ON a.code = v.code LEFT JOIN spent s ON s.code = a.code
WHERE a.country_code = $2 AND a.name <> $3 ORDER BY a.code`

func (r Store) VisitedAreas(ctx context.Context, userSub string, country domain.CountryCode) (app.VisitedAreas, error) {
	result := app.VisitedAreas{Country: country}
	err := r.DB(ctx).QueryRow(ctx, "SELECT count(*)::integer FROM areas WHERE country_code = $1 AND name <> $2", string(country), undecided).Scan(&result.Total)
	if err != nil {
		return result, kit.DatabaseError(err)
	}
	result.Areas, err = collect(ctx, r, func(row pgx.CollectableRow) (app.VisitedArea, error) {
		var a app.VisitedArea
		err := row.Scan(&a.Code, &a.Name.Original, &a.Name.Ko, &a.Prefecture, &a.VisitCount, &a.FirstOn, &a.LastOn, &a.SpentJPY)
		return a, err
	}, visitedSQL, userSub, string(country), undecided)
	return result, err
}

func (r Store) Members(ctx context.Context) ([]app.Member, error) {
	return collect(ctx, r, func(row pgx.CollectableRow) (app.Member, error) {
		var m app.Member
		err := row.Scan(&m.Sub, &m.Locale)
		return m, err
	}, `SELECT u.sub, CASE WHEN s.settings->>'locale' = 'ja' THEN 'ja' ELSE 'ko' END
		FROM users u LEFT JOIN user_settings s ON s.user_sub = u.sub ORDER BY u.sub`)
}

// geofenceMeters 밖의 장소는 등록하지 않는다. 앱은 5km를 벗어날 때마다 목록을 다시 받는다.
const geofenceMeters = 50_000

// outsideZones는 조회하는 사람의 기록 제외 구역 안에 있는 곳을 뺀다.
const outsideZones = `NOT EXISTS (SELECT 1 FROM private_zones z WHERE z.user_sub = $1 AND ST_DWithin(z.geom, p.geom, z.radius_m))`

// todayCardsSQL은 카드와 연결된 장소의 좌표와 출처를 모두 읽는다. 알림 구역에 쓸 좌표는 cardFence가 고른다.
const todayCardsSQL = `SELECT k.id, coalesce(k.place_name, k.title), coalesce(p.category, ''),
	ST_Y(k.geom::geometry), ST_X(k.geom::geometry), coalesce(k.coord_source, ''), coalesce(k.external_provider, ''),
	round(ST_Distance(k.geom, h.g))::integer,
	ST_Y(p.geom::geometry), ST_X(p.geom::geometry), coalesce(p.source, ''), round(ST_Distance(p.geom, h.g))::integer
FROM (SELECT ST_SetSRID(ST_MakePoint($3, $4), 4326)::geography AS g) h
CROSS JOIN plan_cards k JOIN trip_days d ON d.id = k.day_id JOIN trips t ON t.id = k.trip_id
LEFT JOIN places p ON p.id = k.place_id AND p.merged_into IS NULL
WHERE d.travel_date = $2::text::date AND t.deleted_at IS NULL AND k.deleted_at IS NULL AND k.status IN ('planned', 'confirmed')
	AND NOT EXISTS (SELECT 1 FROM private_zones z WHERE z.user_sub = $1
		AND (ST_DWithin(z.geom, k.geom, z.radius_m) OR ST_DWithin(z.geom, p.geom, z.radius_m)))`

// located는 좌표와 출처이다. 좌표가 없으면 lat이 nil이다.
type located struct {
	lat, lng         *float64
	source, provider string
	meters           *int
}

func (l located) usable() bool {
	return l.lat != nil && l.lng != nil && l.meters != nil && place.CanGeofence(l.source, l.provider)
}

// cardFence는 카드의 좌표를 먼저 쓴다. Google이나 카카오에서 받은 좌표이면 연결한 장소 자료의 좌표를 쓰고, 그것도 없으면 거짓이다.
func cardFence(value app.GeofenceCandidate, card, linked located) (app.GeofenceCandidate, bool) {
	from := card
	if !from.usable() {
		from = linked
	}
	if !from.usable() {
		return value, false
	}
	value.Geom, value.DistanceM = domain.Point{Lat: *from.lat, Lng: *from.lng}, *from.meters
	return value, true
}

func fencePlacesSQL(where string) string {
	return `SELECT p.id, coalesce(f.alias, p.name), p.category, ST_Y(p.geom::geometry), ST_X(p.geom::geometry), round(ST_Distance(p.geom, h.g))::integer, p.source
FROM (SELECT ST_SetSRID(ST_MakePoint($3, $4), 4326)::geography AS g) h
JOIN places p ON ST_DWithin(p.geom, h.g, $5)
LEFT JOIN place_profiles f ON f.place_id = p.id
WHERE p.merged_into IS NULL AND NOT coalesce(f.hidden, false) AND ` + notDismissed + ` AND ` + outsideZones + ` AND ` + where + `
ORDER BY p.geom <-> h.g LIMIT $6`
}

const activeWish = `EXISTS (SELECT 1 FROM wish_places w WHERE w.place_id = p.id AND w.archived_at IS NULL AND w.deleted_at IS NULL AND w.notify_nearby)`

var (
	wishFenceSQL    = fencePlacesSQL("p.in_use AND " + activeWish)
	stationFenceSQL = fencePlacesSQL("p.category = 'road_station' AND p.missing_since IS NULL AND NOT " + activeWish)
	// 다시 갈 곳의 판정은 domain/place의 식이므로 다녀온 곳을 읽은 뒤 고른다.
	revisitFenceSQL = `WITH here AS MATERIALIZED (SELECT ST_SetSRID(ST_MakePoint($3, $4), 4326)::geography AS g),
cand AS (
	SELECT p.id, round(ST_Distance(p.geom, here.g))::integer AS meters FROM here, places p
	WHERE p.in_use AND p.category <> 'road_station' AND p.merged_into IS NULL AND ST_DWithin(p.geom, here.g, $5) AND NOT ` + activeWish + ` AND ` + outsideZones + `
		AND EXISTS (SELECT 1 FROM place_visits pv WHERE pv.place_id = p.id AND ` + confirmed("pv") + `)
), ` + beenSQL + `
` + candidateSQL + ` ORDER BY c.meters, p.id`
)

func (r Store) GeofenceCandidates(ctx context.Context, userSub string, at domain.Point, on domain.Date, limits map[app.GeofenceKind]int) ([]app.GeofenceCandidate, error) {
	result, err := r.todayFences(ctx, userSub, at, on, limits[app.GeofenceToday])
	if err != nil {
		return nil, err
	}
	for _, group := range []struct {
		kind app.GeofenceKind
		sql  string
	}{{app.GeofenceWish, wishFenceSQL}, {app.GeofenceRoadStation, stationFenceSQL}} {
		items, err := collect(ctx, r, func(row pgx.CollectableRow) (*app.GeofenceCandidate, error) {
			c := app.GeofenceCandidate{Kind: group.kind}
			var source string
			err := row.Scan(&c.RefID, &c.Name, &c.Category, &c.Geom.Lat, &c.Geom.Lng, &c.DistanceM, &source)
			if !place.CanGeofence(source, "") {
				return nil, err
			}
			return &c, err
		}, group.sql, userSub, string(on), at.Lng, at.Lat, geofenceMeters, limits[group.kind])
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			if item != nil {
				result = append(result, *item)
			}
		}
	}
	revisits, err := r.revisitFences(ctx, userSub, at, on, limits[app.GeofenceRevisit])
	return append(result, revisits...), err
}

func (r Store) todayFences(ctx context.Context, userSub string, at domain.Point, on domain.Date, limit int) ([]app.GeofenceCandidate, error) {
	rows, err := r.DB(ctx).Query(ctx, todayCardsSQL, userSub, string(on), at.Lng, at.Lat)
	if err != nil {
		return nil, kit.DatabaseError(err)
	}
	var result []app.GeofenceCandidate
	value := app.GeofenceCandidate{Kind: app.GeofenceToday}
	var card, linked located
	_, err = pgx.ForEachRow(rows, []any{&value.RefID, &value.Name, &value.Category, &card.lat, &card.lng, &card.source, &card.provider, &card.meters,
		&linked.lat, &linked.lng, &linked.source, &linked.meters}, func() error {
		if item, ok := cardFence(value, card, linked); ok {
			result = append(result, item)
		}
		return nil
	})
	return nearestFences(result, limit), kit.DatabaseError(err)
}

func (r Store) revisitFences(ctx context.Context, userSub string, at domain.Point, on domain.Date, limit int) ([]app.GeofenceCandidate, error) {
	visited, err := collect(ctx, r, scanCandidate, revisitFenceSQL, userSub, string(on), at.Lng, at.Lat, geofenceMeters)
	if err != nil {
		return nil, err
	}
	var result []app.GeofenceCandidate
	var ids []domain.ID
	for _, c := range visited {
		if len(result) < limit && c.WorthReturning(on) {
			result = append(result, app.GeofenceCandidate{Kind: app.GeofenceRevisit, RefID: c.PlaceID, Category: c.Category, Geom: c.Geom, DistanceM: c.DistanceM})
			ids = append(ids, c.PlaceID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	names := map[domain.ID]string{}
	rows, err := r.DB(ctx).Query(ctx, `SELECT p.id, coalesce(f.alias, p.name) FROM places p LEFT JOIN place_profiles f ON f.place_id = p.id WHERE p.id = ANY($1)`, ids)
	if err != nil {
		return nil, kit.DatabaseError(err)
	}
	var id domain.ID
	var name string
	if _, err = pgx.ForEachRow(rows, []any{&id, &name}, func() error { names[id] = name; return nil }); err != nil {
		return nil, kit.DatabaseError(err)
	}
	for i := range result {
		result[i].Name = names[result[i].RefID]
	}
	return result, nil
}

// nearestFences는 가까운 순서로 limit개까지 남긴다.
func nearestFences(items []app.GeofenceCandidate, limit int) []app.GeofenceCandidate {
	slices.SortStableFunc(items, func(a, b app.GeofenceCandidate) int { return cmp.Compare(a.DistanceM, b.DistanceM) })
	return items[:min(len(items), limit)]
}
