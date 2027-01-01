package places

import (
	"context"

	pgkit "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

var _ app.LegRepo = SignalStore{}

const sigTripStopSQL = `SELECT c.id, c.trip_id, c.day_id, c.place_id, ST_Y(c.geom::geometry), ST_X(c.geom::geometry), c.start_at, c.end_at
FROM plan_cards c JOIN trips t ON t.id = c.trip_id AND t.deleted_at IS NULL LEFT JOIN trip_days d ON d.id = c.day_id
WHERE c.trip_id = $1 AND c.deleted_at IS NULL AND c.geom IS NOT NULL AND c.status NOT IN ('candidate', 'skipped')
ORDER BY d.day_number NULLS LAST, c.sort_order, c.id`

func (s SignalStore) TripStops(ctx context.Context, tripID domain.ID) ([]app.CardStop, error) {
	return sigCollect(ctx, s.DB(ctx), sigScanStop, sigTripStopSQL, tripID)
}

const (
	sigClearLegsSQL = `DELETE FROM card_legs l USING plan_cards c WHERE c.id = l.from_card_id AND c.trip_id = $1 AND l.source = 'estimate'`
	// 계산하는 사이에 지운 카드는 건너뛰고, 사람이 적었거나 경로 서버로 계산한 이동은 덮어쓰지 않는다.
	sigSaveLegsSQL = `INSERT INTO card_legs (from_card_id, to_card_id, mode, minutes, distance_m, source)
SELECT a.id, b.id, t.mode, t.minutes, t.distance_m, 'estimate'
FROM unnest($2::uuid[], $3::uuid[], $4::text[], $5::integer[], $6::integer[]) AS t(from_id, to_id, mode, minutes, distance_m)
JOIN plan_cards a ON a.id = t.from_id AND a.trip_id = $1 JOIN plan_cards b ON b.id = t.to_id AND b.trip_id = $1
ON CONFLICT (from_card_id, to_card_id, mode) DO NOTHING`
)

func (s SignalStore) ReplaceLegs(ctx context.Context, tripID domain.ID, legs []app.Leg) error {
	db, err := s.sigTx(ctx)
	if err != nil {
		return err
	}
	if _, err := db.Exec(ctx, sigClearLegsSQL, tripID); err != nil || len(legs) == 0 {
		return pgkit.DatabaseError(err)
	}
	from, to := make([]domain.ID, len(legs)), make([]domain.ID, len(legs))
	modes := make([]string, len(legs))
	minutes, distances := make([]int, len(legs)), make([]int, len(legs))
	for i, leg := range legs {
		from[i], to[i], modes[i], minutes[i], distances[i] = leg.FromCardID, leg.ToCardID, leg.Mode, leg.Minutes, leg.DistanceM
	}
	_, err = db.Exec(ctx, sigSaveLegsSQL, tripID, from, to, modes, minutes, distances)
	return pgkit.DatabaseError(err)
}
