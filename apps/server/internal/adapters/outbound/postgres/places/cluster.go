package places

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	pgkit "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// sigNearWeight는 discover/place_match.sql의 가중치이다. 값은 domain/place의 SignalWeight와 같다.
const sigNearWeight = `exp(-ST_Distance(p.geom, h.g) / 60) * CASE
	WHEN p.in_use THEN 1.3
	WHEN p.category IN ('restaurant', 'cafe', 'onsen', 'attraction', 'park', 'viewpoint', 'museum', 'shrine_temple', 'aquarium_zoo', 'ski', 'camp', 'waterside') THEN 1.0
	WHEN p.category IN ('bakery', 'bar', 'lodging', 'activity', 'road_station') THEN 0.9
	WHEN p.category IN ('shopping', 'grocery') THEN 0.7
	WHEN p.category = 'station' THEN 0.5
	ELSE 0.3 END`

const sigNearestSQL = `SELECT p.id, p.source, p.name, p.name_ko, p.name_ja, p.category, p.country_code, p.area_code, p.address, p.phone,
	ST_Y(p.geom::geometry), ST_X(p.geom::geometry), p.google_place_id, p.in_use, round(ST_Distance(p.geom, h.g))::integer
FROM (SELECT ST_SetSRID(ST_MakePoint($1::float8, $2::float8), 4326)::geography AS g) h
JOIN places p ON ST_DWithin(p.geom, h.g, 150)
WHERE p.merged_into IS NULL AND p.missing_since IS NULL
ORDER BY ` + sigNearWeight + ` DESC, p.id LIMIT 3`

func (s SignalStore) NearestPlaces(ctx context.Context, at domain.Point) ([]app.CatalogPlace, error) {
	return sigCollect(ctx, s.DB(ctx), func(row pgx.CollectableRow) (app.CatalogPlace, error) {
		var value app.CatalogPlace
		err := row.Scan(&value.ID, &value.Source, &value.Name.Original, &value.Name.Ko, &value.Name.Ja, &value.Category, &value.CountryCode,
			&value.AreaCode, &value.Address, &value.Phone, &value.Geom.Lat, &value.Geom.Lng, &value.GooglePlaceID, &value.InUse, &value.DistanceM)
		return value, err
	}, sigNearestSQL, at.Lng, at.Lat)
}

// sigPhotoSQL의 분류는 사진의 위치에서 가중치가 가장 큰 장소의 값이다.
const sigPhotoSQL = `SELECT m.id, m.taken_at, m.taken_tz, ST_Y(m.geom::geometry), ST_X(m.geom::geometry), coalesce(near.category, ''),
	coalesce(m.ai_scene = 'food', false), m.trip_id, m.visit_id
FROM media_items m
LEFT JOIN LATERAL (
	SELECT p.category FROM places p, (SELECT m.geom AS g) h
	WHERE ST_DWithin(p.geom, h.g, 150) AND p.merged_into IS NULL AND p.missing_since IS NULL
	ORDER BY ` + sigNearWeight + ` DESC, p.id LIMIT 1
) near ON true
WHERE m.uploader_sub = $1 AND m.media_type = 'photo' AND m.deleted_at IS NULL AND m.geom IS NOT NULL
	AND m.taken_at >= $2 AND m.taken_at < $3
	AND (m.trip_id IS NULL OR EXISTS (SELECT 1 FROM trips t WHERE t.id = m.trip_id AND t.deleted_at IS NULL))
ORDER BY m.taken_at, m.id`

const sigPointSQL = `SELECT l.recorded_at, ST_Y(l.geom::geometry), ST_X(l.geom::geometry), l.accuracy_m, l.source
FROM location_points l WHERE l.user_sub = $1 AND l.recorded_at >= $2 AND l.recorded_at < $3 ORDER BY l.recorded_at`

// 비공개 영수증과 거래는 소유자의 작업에서도 뺀다. 방문은 두 사람에게 모두 보인다.
var sigDayReceiptSQL = sigReceiptSQL + `
WHERE r.deleted_at IS NULL AND r.visibility = 'shared' AND t.visibility = 'shared' AND ` + pgkit.VisibleClause("r", 1) + `
	AND r.kind = 'sale' AND r.review_state IN ('confirmed', 'auto_confirmed') AND r.time_known
	AND r.issued_at >= $2 AND r.issued_at < $3
ORDER BY r.issued_at, r.id`

// 머문 기록은 알림 구역과 같은 방식으로 판정하므로 place.CanGeofence처럼 Google과 카카오의 좌표를 뺀다.
const sigStopSQL = `SELECT c.id, c.trip_id, c.day_id, c.place_id, ST_Y(c.geom::geometry), ST_X(c.geom::geometry), c.start_at, c.end_at
FROM plan_cards c JOIN trips t ON t.id = c.trip_id AND t.deleted_at IS NULL
WHERE c.deleted_at IS NULL AND c.geom IS NOT NULL AND NOT c.all_day AND c.category <> 'transit' AND c.status NOT IN ('candidate', 'skipped')
	AND (c.coord_source IN ('overture', 'osm', 'tourapi', 'road_station')
		OR c.coord_source = 'user' AND lower(coalesce(c.external_provider, '')) !~ '^(google|kakao)')
	AND c.start_at >= $1 AND c.start_at < $2
ORDER BY c.start_at, c.id`

func sigScanStop(row pgx.CollectableRow) (app.CardStop, error) {
	var stop app.CardStop
	err := row.Scan(&stop.CardID, &stop.TripID, &stop.DayID, &stop.PlaceID, &stop.At.Lat, &stop.At.Lng, &stop.StartAt, &stop.EndAt)
	return stop, err
}

func (s SignalStore) ClusterSources(ctx context.Context, userSub string, from, to time.Time) (app.ClusterSources, error) {
	db, err := s.sigLock(ctx)
	if err != nil {
		return app.ClusterSources{}, err
	}
	var result app.ClusterSources
	if result.Photos, err = sigCollect(ctx, db, func(row pgx.CollectableRow) (app.PhotoSample, error) {
		var photo app.PhotoSample
		err := row.Scan(&photo.MediaID, &photo.TakenAt, &photo.Timezone, &photo.At.Lat, &photo.At.Lng, &photo.Category, &photo.Food, &photo.TripID, &photo.VisitID)
		return photo, err
	}, sigPhotoSQL, userSub, from, to); err != nil {
		return app.ClusterSources{}, err
	}
	if result.Points, err = sigCollect(ctx, db, func(row pgx.CollectableRow) (app.LocationPoint, error) {
		var point app.LocationPoint
		err := row.Scan(&point.RecordedAt, &point.At.Lat, &point.At.Lng, &point.AccuracyM, &point.Source)
		return point, err
	}, sigPointSQL, userSub, from, to); err != nil {
		return app.ClusterSources{}, err
	}
	if result.Receipts, err = sigCollect(ctx, db, func(row pgx.CollectableRow) (app.ReceiptSource, error) {
		source, _, err := sigScanReceipt(row)
		return source, err
	}, sigDayReceiptSQL, userSub, from, to); err != nil {
		return app.ClusterSources{}, err
	}
	if result.Stops, err = sigCollect(ctx, db, sigScanStop, sigStopSQL, from, to); err != nil {
		return app.ClusterSources{}, err
	}
	return result, nil
}
