package postgres

import (
	"context"
	"encoding/json"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
	"time"
)

type Cards struct{ *Store }

var _ ports.CardRepository = Cards{}

const plan_cardsColumns = `id, trip_id, day_id, category, status, title, subtitle, start_at, end_at, timezone, all_day, sort_order, country_code, place_name, place_name_local, address, ST_Y(geom::geometry), ST_X(geom::geometry), geofence_radius_m, external_provider, external_place_id, cost_amount::text, cost_currency, booking_ref, notes, calendar_sync_on, alarm_minutes, details, created_by, updated_by, version, created_at, updated_at, phone, coord_source`

func scanPlanCard(row scanner, extra ...any) (domain.PlanCard, error) {
	var value domain.PlanCard
	var lat, lng *float64
	var amount *string
	var details []byte
	fields := []any{&value.ID, &value.TripID, &value.DayID, &value.Category, &value.Status, &value.Title, &value.Subtitle, &value.StartAt, &value.EndAt, &value.Timezone, &value.AllDay, &value.SortOrder, &value.CountryCode, &value.PlaceName, &value.PlaceNameLocal, &value.Address, &lat, &lng, &value.GeofenceRadiusM, &value.ExternalProvider, &value.ExternalPlaceID, &amount, &value.CostCurrency, &value.BookingRef, &value.Notes, &value.CalendarSyncOn, &value.AlarmMinutes, &details, &value.CreatedBy, &value.UpdatedBy, &value.Version, &value.CreatedAt, &value.UpdatedAt, &value.Phone, &value.CoordSource}
	if err := row.Scan(append(fields, extra...)...); err != nil {
		return value, databaseError(err)
	}
	value.Geom = point(lat, lng)
	if amount != nil {
		value.CostAmount = new(domain.Amount)
		if err := value.CostAmount.UnmarshalJSON([]byte(*amount)); err != nil {
			return value, err
		}
	}
	var err error
	value.Details, err = domain.DecodeCardDetails(value.Category, details)
	if err != nil {
		return value, err
	}
	return value, nil
}
func scanCard(row scanner) (domain.PlanCard, error) { return scanPlanCard(row) }

// liveCard는 카드와 그 여행이 모두 휴지통에 없는 조건이다.
var liveCard = "plan_cards.deleted_at IS NULL AND " + liveTrip("plan_cards")

func (r Cards) Get(ctx context.Context, id domain.ID) (domain.PlanCard, error) {
	return scanCard(r.db(ctx).QueryRow(ctx, `SELECT `+plan_cardsColumns+` FROM plan_cards WHERE id=$1 AND `+liveCard, id))
}

// coordSource는 카드 좌표의 출처이다. Google 좌표는 30일만 보관하므로 이름이 달라도 google로 통일한다.
func coordSource(value domain.PlanCard) *string {
	if value.Geom == nil {
		return nil
	}
	source := "user"
	if value.ExternalProvider != nil {
		switch provider := *value.ExternalProvider; provider {
		case "google", "google_places":
			source = "google"
		case "overture", "osm", "tourapi", "road_station":
			source = provider
		default:
			source = "provider"
		}
	}
	return &source
}

// linkedPlace는 외부 장소 번호와 이어진 저장된 장소를 찾는 SQL이다. 없으면 NULL이다.
func linkedPlace(provider, id string) string {
	return `(SELECT coalesce(p.merged_into, p.id) FROM places p
		WHERE (` + provider + `::text IN ('google','google_places') AND p.google_place_id=` + id + `::text) OR (p.source=` + provider + `::text AND p.source_id=` + id + `::text)
		ORDER BY p.merged_into IS NOT NULL, p.created_at, p.id LIMIT 1)`
}

const (
	sameCoordinates   = `(ST_X(geom::geometry) IS NOT DISTINCT FROM $16::float8 AND ST_Y(geom::geometry) IS NOT DISTINCT FROM $17::float8)`
	sameExternalPlace = `(external_provider IS NOT DISTINCT FROM $19::text AND external_place_id IS NOT DISTINCT FROM $20::text)`
)

func (r Cards) Create(ctx context.Context, value domain.PlanCard) error {
	lat, lng := coordinates(value.Geom)
	details, err := json.Marshal(value.Details)
	if err != nil {
		return err
	}
	return execute(ctx, r.db(ctx), `INSERT INTO plan_cards (id, trip_id, day_id, category, status, title, subtitle, start_at, end_at, timezone, all_day, sort_order, country_code, place_name, place_name_local, address, geom, geofence_radius_m, external_provider, external_place_id, cost_amount, cost_currency, booking_ref, notes, calendar_sync_on, alarm_minutes, details, created_by, updated_by, version, created_at, updated_at, phone, coord_source, coord_fetched_at, place_id)
 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, ST_SetSRID(ST_MakePoint($17::float8, $18::float8),4326)::geography, $19, $20, $21, $22::text::numeric, $23, $24, $25, $26, $27, $28, $29, $30, $31, $32, $33, $34, $35, CASE WHEN $35::text IS NOT NULL THEN $33::timestamptz END, `+linkedPlace("$20", "$21")+`)`, value.ID, value.TripID, value.DayID, value.Category, value.Status, value.Title, value.Subtitle, value.StartAt, value.EndAt, value.Timezone, value.AllDay, value.SortOrder, value.CountryCode, value.PlaceName, value.PlaceNameLocal, value.Address, lng, lat, value.GeofenceRadiusM, value.ExternalProvider, value.ExternalPlaceID, amountText(value.CostAmount), value.CostCurrency, value.BookingRef, value.Notes, value.CalendarSyncOn, finiteArray(value.AlarmMinutes), details, value.CreatedBy, value.UpdatedBy, initialVersion(value.Version), value.CreatedAt, value.UpdatedAt, value.Phone, coordSource(value))
}

func (r Cards) Update(ctx context.Context, value domain.PlanCard, expectedVersion int) (domain.PlanCard, error) {
	lat, lng := coordinates(value.Geom)
	details, err := json.Marshal(value.Details)
	if err != nil {
		return value, err
	}
	return updateVersion(ctx, r.db(ctx), scanCard, `UPDATE plan_cards SET
 day_id=$2, category=$3, status=$4, title=$5, subtitle=$6, start_at=$7, end_at=$8, timezone=$9, all_day=$10, sort_order=$11, country_code=$12, place_name=$13, place_name_local=$14, address=$15, geom=ST_SetSRID(ST_MakePoint($16::float8, $17::float8),4326)::geography, geofence_radius_m=$18, external_provider=$19, external_place_id=$20, cost_amount=$21::text::numeric, cost_currency=$22, booking_ref=$23, notes=$24, calendar_sync_on=$25, alarm_minutes=$26, details=$27, updated_by=$28, updated_at=$29, phone=$31, version=version+1,
 coord_source=CASE WHEN `+sameCoordinates+` THEN coord_source ELSE $32::text END,
 coord_fetched_at=CASE WHEN `+sameCoordinates+` THEN coord_fetched_at WHEN $32::text IS NOT NULL THEN $29::timestamptz END,
 place_id=CASE WHEN `+sameExternalPlace+` AND (external_place_id IS NOT NULL OR `+sameCoordinates+`) THEN place_id ELSE `+linkedPlace("$19", "$20")+` END
 WHERE id=$1 AND version=$30 AND `+liveCard+` RETURNING `+plan_cardsColumns,
		`SELECT version FROM plan_cards WHERE id=$1 AND `+liveCard, value.ID, value.DayID, value.Category, value.Status, value.Title, value.Subtitle, value.StartAt, value.EndAt, value.Timezone, value.AllDay, value.SortOrder, value.CountryCode, value.PlaceName, value.PlaceNameLocal, value.Address, lng, lat, value.GeofenceRadiusM, value.ExternalProvider, value.ExternalPlaceID, amountText(value.CostAmount), value.CostCurrency, value.BookingRef, value.Notes, value.CalendarSyncOn, finiteArray(value.AlarmMinutes), details, value.UpdatedBy, value.UpdatedAt, expectedVersion, value.Phone, coordSource(value))
}
func (r Cards) Delete(ctx context.Context, id domain.ID) error {
	return deleteRow(ctx, r.db(ctx), "DELETE FROM plan_cards WHERE id=$1 AND "+liveCard, id)
}

func (r Cards) BumpVersions(ctx context.Context, tripID domain.ID) error {
	return execute(ctx, r.db(ctx), "UPDATE plan_cards SET version=version+1, updated_at=now() WHERE trip_id=$1 AND deleted_at IS NULL", tripID)
}

func (r Cards) List(ctx context.Context, tripID domain.ID, query ports.CardListQuery) (ports.Page[domain.PlanCard], error) {
	limit, cursor, err := cursorParams[orderCursor](query.PageRequest)
	if err != nil {
		return ports.Page[domain.PlanCard]{}, err
	}
	var after *float64
	var id *domain.ID
	if cursor != nil {
		after, id = (*float64)(&cursor.SortOrder), &cursor.ID
	}
	items, err := collect(ctx, r.db(ctx), scanCard, `SELECT `+plan_cardsColumns+` FROM plan_cards
		WHERE trip_id=$1 AND ($2::text IS NULL OR category=$2)
			AND ($3::uuid IS NULL OR day_id=$3)
			AND ($4::bool IS NULL OR (day_id IS NULL)=$4)
			AND ($5::uuid IS NULL OR (sort_order, id) > ($6::float8, $5::uuid))
			AND `+liveCard+`
		ORDER BY sort_order,id LIMIT $7`, tripID, query.Category, query.DayID, query.Unassigned, id, after, limit+1)
	if err != nil {
		return ports.Page[domain.PlanCard]{}, err
	}
	return makeCursorPage(items, limit, func(value domain.PlanCard) orderCursor {
		return orderCursor{SortOrder: exactFloat(value.SortOrder), ID: value.ID}
	})
}

func (r Cards) ListNearby(ctx context.Context, tripID domain.ID, query ports.NearbyCardQuery) ([]domain.NearbyCard, error) {
	return collect(ctx, r.db(ctx), func(row scanner) (domain.NearbyCard, error) {
		var item domain.NearbyCard
		var err error
		item.Card, err = scanPlanCard(row, &item.DistanceM)
		return item, err
	}, `SELECT `+plan_cardsColumns+`, ST_Distance(geom, origin) AS distance_m
		FROM plan_cards, (SELECT ST_SetSRID(ST_MakePoint($2,$3),4326)::geography AS origin) AS point
		WHERE trip_id=$1 AND ST_DWithin(geom, origin, CASE WHEN $4::float8=0 THEN greatest(geofence_radius_m,200) ELSE $4 END)
			AND ($5::timestamptz IS NULL OR start_at BETWEEN $5 - interval '90 minutes' AND $5 + interval '90 minutes')
			AND `+liveCard+`
		ORDER BY distance_m,id`, tripID, query.Point.Lng, query.Point.Lat, query.RadiusM, optionalTime(query.At))
}

func (r Cards) MatchPhoto(ctx context.Context, tripID domain.ID, at time.Time, location *domain.Point) (domain.ID, error) {
	var id domain.ID
	var err error
	if location != nil {
		err = r.db(ctx).QueryRow(ctx, `SELECT id FROM plan_cards,
			(SELECT ST_SetSRID(ST_MakePoint($3,$4),4326)::geography AS origin) AS point
			WHERE trip_id=$1 AND start_at BETWEEN $2::timestamptz - interval '90 minutes' AND $2 + interval '90 minutes'
			AND ST_DWithin(geom,origin,500) AND `+liveCard+`
			ORDER BY ST_Distance(geom,origin), abs(extract(epoch FROM (start_at-$2))), id LIMIT 1`, tripID, at, location.Lng, location.Lat).Scan(&id)
	} else {
		err = r.db(ctx).QueryRow(ctx, `SELECT id FROM plan_cards
			WHERE trip_id=$1 AND start_at <= $2 AND coalesce(end_at,start_at) >= $2 AND `+liveCard+`
			ORDER BY start_at DESC,id LIMIT 1`, tripID, at).Scan(&id)
	}
	return id, databaseError(err)
}

func optionalTime(at time.Time) *time.Time {
	if at.IsZero() {
		return nil
	}
	return &at
}
