package ledger

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

var _ app.AlertRepo = Repository{}

// recordForecastSQL의 마지막 조회는 저장하기 전의 표를 읽는다. 어제의 행은 이 문장이 바꾸지 않는다.
const recordForecastSQL = `WITH saved AS (
		INSERT INTO budget_forecasts (user_sub, on_date, month, forecast_minor_jpy, budget_minor_jpy)
		VALUES ($1, $2::text::date, $3::text::date, $4, $5)
		ON CONFLICT (user_sub, on_date) DO UPDATE
			SET month = excluded.month, forecast_minor_jpy = excluded.forecast_minor_jpy, budget_minor_jpy = excluded.budget_minor_jpy
	)
	SELECT f.on_date::text, f.month::text, f.forecast_minor_jpy, f.budget_minor_jpy FROM budget_forecasts f
	WHERE f.user_sub = $1 AND f.on_date = $2::text::date - 1 AND f.month = $3::text::date`

func (r Repository) RecordForecast(ctx context.Context, userSub string, forecast app.Forecast) (*app.Forecast, error) {
	var past app.Forecast
	err := r.DB(ctx).QueryRow(ctx, recordForecastSQL, userSub, string(forecast.On), string(forecast.Month), forecast.ForecastJPY, forecast.BudgetJPY).
		Scan(&past.On, &past.Month, &past.ForecastJPY, &past.BudgetJPY)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, kit.DatabaseError(err)
	}
	return &past, nil
}

var warrantiesSQL = `SELECT t.id, coalesce(m.name, t.merchant_text, ''), t.warranty_until::text
	FROM ledger_transactions t LEFT JOIN merchants m ON m.id = t.merchant_id
	WHERE t.warranty_until BETWEEN $2::text::date AND $3::text::date AND ` + counted("t", 1) + `
	ORDER BY t.warranty_until, t.id`

func (r Repository) Warranties(ctx context.Context, userSub string, from, to domain.Date) ([]app.Warranty, error) {
	rows, err := r.DB(ctx).Query(ctx, warrantiesSQL, userSub, string(from), string(to))
	if err != nil {
		return nil, kit.DatabaseError(err)
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (app.Warranty, error) {
		var item app.Warranty
		err := row.Scan(&item.TransactionID, &item.Merchant, &item.Until)
		return item, err
	})
	return items, kit.DatabaseError(err)
}

// tripsAroundSQL의 여행은 두 사람이 함께 본다. 지출은 사람마다 TripFigures로 따로 읽는다.
const tripsAroundSQL = `SELECT t.id, t.title, t.start_date::text, t.end_date::text, t.timezone FROM trips t
	WHERE t.deleted_at IS NULL AND t.start_date <= $1::text::date + 1 AND t.end_date >= $1::text::date - 1 ORDER BY t.id`

func (r Repository) TripsAround(ctx context.Context, on domain.Date) ([]app.AlertTrip, error) {
	rows, err := r.DB(ctx).Query(ctx, tripsAroundSQL, string(on))
	if err != nil {
		return nil, kit.DatabaseError(err)
	}
	trips, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (app.AlertTrip, error) {
		var trip app.AlertTrip
		err := row.Scan(&trip.ID, &trip.Title, &trip.StartDate, &trip.EndDate, &trip.Timezone)
		return trip, err
	})
	return trips, kit.DatabaseError(err)
}
