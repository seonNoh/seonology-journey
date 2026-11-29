package postgres

import (
	"context"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type Days struct{ *Store }

var _ ports.DayRepository = Days{}

const trip_daysColumns = `id, trip_id, day_number, travel_date::text, region_label, daily_note, version`

func scanTripDay(row scanner) (domain.TripDay, error) {
	var value domain.TripDay

	if err := row.Scan(&value.ID, &value.TripID, &value.DayNumber, &value.TravelDate, &value.RegionLabel, &value.DailyNote, &value.Version); err != nil {
		return value, databaseError(err)
	}

	return value, nil
}

func (r Days) Get(ctx context.Context, tripID, id domain.ID) (domain.TripDay, error) {
	return scanTripDay(r.db(ctx).QueryRow(ctx, `SELECT `+trip_daysColumns+` FROM trip_days WHERE id=$1 AND trip_id=$2`, id, tripID))
}

func (r Days) create(ctx context.Context, value domain.TripDay) error {

	return execute(ctx, r.db(ctx), `INSERT INTO trip_days (id, trip_id, day_number, travel_date, region_label, daily_note, version)
 VALUES ($1, $2, $3, $4::text::date, $5, $6, $7)`, value.ID, value.TripID, value.DayNumber, string(value.TravelDate), value.RegionLabel, value.DailyNote, initialVersion(value.Version))
}

func (r Days) Update(ctx context.Context, value domain.TripDay) error {
	_, err := r.update(ctx, value, value.Version)
	return err
}
func (r Days) update(ctx context.Context, value domain.TripDay, expectedVersion int) (domain.TripDay, error) {

	return updateVersion(ctx, r.db(ctx), scanTripDay, `UPDATE trip_days SET
 region_label=$2, daily_note=$3, version=version+1
 WHERE id=$1 AND version=$4 RETURNING `+trip_daysColumns,
		`SELECT version FROM trip_days WHERE id=$1`, value.ID, value.RegionLabel, value.DailyNote, expectedVersion)
}

func (r Days) ListByTrip(ctx context.Context, tripID domain.ID) ([]domain.TripDay, error) {
	return collect(ctx, r.db(ctx), scanTripDay, `SELECT `+trip_daysColumns+` FROM trip_days WHERE trip_id=$1 ORDER BY day_number`, tripID)
}

func (r Days) CreateMany(ctx context.Context, days []domain.TripDay) error {
	return r.WithinTx(ctx, func(ctx context.Context) error {
		for _, day := range days {
			if err := r.create(ctx, day); err != nil {
				return err
			}
		}
		return nil
	})
}
