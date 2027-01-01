package places

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"

	pgkit "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
)

var _ app.CoordinateRepo = SignalStore{}

// sigCardSQL은 좌표가 없는 교통 카드는 빼지만, 30일이 지난 Google 좌표는 보관할 수 없으므로 교통 카드도 반환한다.
// 같은 날 다른 카드의 좌표는 시·군·구 판정에 쓰므로 Google 좌표를 뺀다.
const sigCardSQL = `SELECT c.id, c.trip_id, c.version, c.title, c.place_name, c.place_name_local, c.address, c.phone, c.country_code,
	ST_Y(c.geom::geometry), ST_X(c.geom::geometry), c.coord_source, c.coord_fetched_at, c.place_id, c.external_provider, c.external_place_id,
	t.countries, t.regions,
	(SELECT coalesce(jsonb_agg(jsonb_build_object('lat', ST_Y(n.geom::geometry), 'lng', ST_X(n.geom::geometry)) ORDER BY n.sort_order, n.id), '[]')
		FROM plan_cards n WHERE n.trip_id = c.trip_id AND n.day_id = c.day_id AND n.id <> c.id AND n.deleted_at IS NULL
			AND n.geom IS NOT NULL AND n.coord_source <> 'google')
FROM plan_cards c JOIN trips t ON t.id = c.trip_id AND t.deleted_at IS NULL
WHERE c.deleted_at IS NULL AND (c.geom IS NULL AND c.category <> 'transit'
	OR c.geom IS NOT NULL AND c.coord_source = 'google' AND (c.coord_fetched_at IS NULL OR c.coord_fetched_at < $1))
ORDER BY t.end_date < current_date, c.coord_fetched_at NULLS FIRST, t.start_date, c.id
LIMIT $2`

func (s SignalStore) CardsToLocate(ctx context.Context, staleBefore time.Time, limit int) ([]app.CardPlace, error) {
	return sigCollect(ctx, s.DB(ctx), func(row pgx.CollectableRow) (app.CardPlace, error) {
		var card app.CardPlace
		var lat, lng *float64
		var nearby []byte
		if err := row.Scan(&card.CardID, &card.TripID, &card.Version, &card.Title, &card.PlaceName, &card.PlaceNameLocal, &card.Address,
			&card.Phone, &card.CountryCode, &lat, &lng, &card.CoordSource, &card.CoordFetchedAt, &card.PlaceID, &card.ExternalProvider,
			&card.ExternalPlaceID, &card.TripCountries, &card.TripRegions, &nearby); err != nil {
			return app.CardPlace{}, err
		}
		card.Geom = sigPoint(lat, lng)
		return card, json.Unmarshal(nearby, &card.Nearby)
	}, sigCardSQL, staleBefore, limit)
}

const (
	sigSaveCardSQL = `UPDATE plan_cards SET geom = ST_SetSRID(ST_MakePoint($3::float8, $4::float8), 4326)::geography, coord_source = $5,
	coord_fetched_at = $6, place_id = $7, version = version + 1, updated_at = now()
WHERE id = $1 AND version = $2 AND deleted_at IS NULL RETURNING version`
	sigCardVersionSQL = `SELECT version FROM plan_cards WHERE id = $1 AND deleted_at IS NULL`
	// 일정에 쓰는 장소는 휴대폰에도 보낸다.
	sigUsePlaceSQL = `UPDATE places SET in_use = true, version = version + 1, updated_at = now() WHERE id = $1 AND NOT in_use`
)

func (s SignalStore) SaveCardCoordinates(ctx context.Context, in app.CardCoordinates) error {
	db, err := s.sigTx(ctx)
	if err != nil {
		return err
	}
	var lat, lng *float64
	var source *app.CoordSource
	if in.Geom != nil {
		lat, lng, source = &in.Geom.Lat, &in.Geom.Lng, in.Source
	}
	if _, err := pgkit.UpdateVersion(ctx, db, func(row pgx.Row) (int, error) {
		var version int
		err := row.Scan(&version)
		return version, err
	}, sigSaveCardSQL, sigCardVersionSQL, in.CardID, in.Expected, lng, lat, source, in.FetchedAt, in.PlaceID); err != nil {
		return err
	}
	if in.PlaceID == nil || in.Geom == nil {
		return nil
	}
	_, err = db.Exec(ctx, sigUsePlaceSQL, *in.PlaceID)
	return pgkit.DatabaseError(err)
}
