package ledger

import (
	"context"

	"github.com/jackc/pgx/v5"

	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

const inTrip = "t.trip_id = $2::uuid"

var tripTotalsSQL = `SELECT coalesce(sum(s.base_minor_jpy), 0)::bigint,
		coalesce(sum(s.base_minor_jpy) FILTER (WHERE t.booked_on <> $3::text::date), 0)::bigint,
		coalesce(sum(s.base_minor_jpy) FILTER (WHERE t.booked_on = $3::text::date), 0)::bigint
	FROM ledger_transactions t JOIN ledger_splits s ON s.transaction_id = t.id
	WHERE ` + spending("t", 1) + ` AND ` + inTrip

var tripCurrenciesSQL = `SELECT sum(CASE t.type WHEN 'refund' THEN -t.total_minor ELSE t.total_minor END)::bigint, t.currency
	FROM ledger_transactions t WHERE ` + spending("t", 1) + ` AND ` + inTrip + ` GROUP BY t.currency ORDER BY t.currency`

// pastTripsSQL은 비교할 지난 여행이다. 지출이 있는 여행만 고르고, 같은 나라의 여행이 하나도 없으면 모든 여행을 쓴다.
// 비교에는 목록에 보이는 여행만 쓰므로 휴지통에 있는 여행은 뺀다. $2는 여행, $3은 오늘이다.
var pastTripsSQL = `past AS (
	SELECT p.id, p.start_date, p.end_date, p.end_date - p.start_date + 1 AS days, p.countries && o.countries AS near, x.spent
	FROM trips o JOIN trips p ON p.id <> o.id AND p.deleted_at IS NULL AND p.end_date < $3::text::date
	JOIN LATERAL (SELECT sum(s.base_minor_jpy)::bigint AS spent FROM ledger_transactions t JOIN ledger_splits s ON s.transaction_id = t.id
		WHERE t.trip_id = p.id AND ` + spending("t", 1) + `) x ON x.spent IS NOT NULL
	WHERE o.id = $2::uuid
), chosen AS (SELECT * FROM past WHERE near OR NOT EXISTS (SELECT 1 FROM past WHERE near))
`

func scanPast(row pgx.CollectableRow) (app.PastTrip, error) {
	var value app.PastTrip
	err := row.Scan(&value.TripID, &value.Days, &value.SpentJPY)
	return value, err
}

const pastRowsSQL = "SELECT id, days, spent FROM chosen ORDER BY start_date DESC, id DESC"

// TripFigures는 여행 지출의 합계를 한 번의 왕복으로 읽는다. 오늘보다 뒤의 지출은 미리 쓴 돈이므로 SpentBeforeJPY에 넣는다.
func (r Repository) TripFigures(ctx context.Context, userSub string, tripID domain.ID, today domain.Date) (app.TripFigures, error) {
	var figures app.TripFigures
	var reserved []reservedAmount
	batch := &pgx.Batch{}
	batch.Queue("SELECT start_date::text, end_date::text FROM trips WHERE id = $1 AND deleted_at IS NULL", tripID).
		QueryRow(func(row pgx.Row) error { return row.Scan(&figures.StartDate, &figures.EndDate) })
	batch.Queue(tripTotalsSQL, userSub, tripID, string(today)).QueryRow(func(row pgx.Row) error {
		return row.Scan(&figures.SpentJPY, &figures.SpentBeforeJPY, &figures.SpentTodayJPY)
	})
	collectInto(batch, &figures.Spent, scanMoney, tripCurrenciesSQL, userSub, tripID)
	collectInto(batch, &figures.Categories, scanCategory, categoriesSQL("b.kind = 'trip' AND b.trip_id = $2::uuid", inTrip, "true"), userSub, tripID)
	collectInto(batch, &figures.Days, scanDay, daysSQL(inTrip), userSub, tripID)
	collectInto(batch, &figures.People, scanPerson, peopleSQL(inTrip), userSub, tripID)
	collectInto(batch, &figures.Past, scanPast, "WITH "+pastTripsSQL+pastRowsSQL, userSub, tripID, string(today))
	queueReserved(batch, &reserved, unpaid+" AND k.trip_id = $3::uuid", userSub, string(today), tripID)
	if err := r.send(ctx, batch); err != nil {
		return app.TripFigures{}, err
	}
	var err error
	figures.ReservedJPY, err = reservedJPY(reserved)
	return figures, err
}

// TripDraftFigures는 예산 초안의 근거를 한 번의 왕복으로 읽는다.
// 예산은 이미 결제한 예약도 덮어야 하므로 예약 금액에 결제한 예약을 포함한다. 여행 전에 낸 돈은 하루 지출에 넣지 않는다.
func (r Repository) TripDraftFigures(ctx context.Context, userSub string, tripID domain.ID) (app.TripDraftFigures, error) {
	today := string(app.HouseholdToday())
	type categoryDay struct {
		category domain.ID
		spent    int64
	}
	figures := app.TripDraftFigures{Past: []domain.ID{}, Daily: map[domain.ID][]int64{}}
	var past []app.PastTrip
	var days []categoryDay
	var reserved []reservedAmount
	batch := &pgx.Batch{}
	batch.Queue("SELECT end_date - start_date + 1 FROM trips WHERE id = $1 AND deleted_at IS NULL", tripID).
		QueryRow(func(row pgx.Row) error { return row.Scan(&figures.Days) })
	collectInto(batch, &past, scanPast, "WITH "+pastTripsSQL+pastRowsSQL, userSub, tripID, today)
	collectInto(batch, &days, func(row pgx.CollectableRow) (categoryDay, error) {
		var value categoryDay
		err := row.Scan(&value.category, &value.spent)
		return value, err
	}, "WITH "+pastTripsSQL+`SELECT s.category_id, sum(s.base_minor_jpy)::bigint FROM chosen p
		JOIN ledger_transactions t ON t.trip_id = p.id AND t.booked_on BETWEEN p.start_date AND p.end_date
		JOIN ledger_splits s ON s.transaction_id = t.id
		WHERE `+spending("t", 1)+` GROUP BY s.category_id, p.id, t.booked_on`, userSub, tripID, today)
	queueReserved(batch, &reserved, "k.trip_id = $3::uuid AND ("+booked+` OR k.deleted_at IS NULL AND k.cost_amount > 0
		AND k.status NOT IN ('candidate', 'skipped') AND k.cost_state = 'paid')`, userSub, today, tripID)
	if err := r.send(ctx, batch); err != nil {
		return app.TripDraftFigures{}, err
	}
	total := 0
	for _, trip := range past {
		figures.Past = append(figures.Past, trip.TripID)
		total += trip.Days
	}
	for _, day := range days {
		figures.Daily[day.category] = append(figures.Daily[day.category], day.spent)
	}
	for category, spent := range figures.Daily {
		figures.Daily[category] = append(spent, make([]int64, total-len(spent))...)
	}
	var err error
	figures.ReservedJPY, err = reservedJPY(reserved)
	return figures, err
}
