package household

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	pgkit "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	pgledger "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/ledger"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/household"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// latestSQL은 2인 가구(two_person)가 연령대(two_or_more_)보다 먼저 나온다. 통계는 공개된 자료라 조회하는 사람을 가리지 않는다.
const latestSQL = `SELECT b.source, b.table_id, b.period, b.household, b.item_code, b.amount_minor, b.currency FROM benchmark_values b
	WHERE b.source = $1 AND b.period = (SELECT p.period FROM benchmark_values p
		WHERE p.source = b.source AND p.table_id = b.table_id AND p.period COLLATE "C" <= $2 ORDER BY p.period COLLATE "C" DESC LIMIT 1)
	ORDER BY b.household <> 'two_person', b.household COLLATE "C", b.item_code COLLATE "C"`

func (r Repository) LatestAverages(ctx context.Context, source app.Source, period string) ([]app.Average, error) {
	rows, err := r.DB(ctx).Query(ctx, latestSQL, string(source), period)
	if err != nil {
		return nil, pgkit.DatabaseError(err)
	}
	values, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (app.Average, error) {
		var value app.Average
		err := row.Scan(&value.Source, &value.TableID, &value.Period, &value.Household, &value.Code, &value.AverageMinor, &value.Currency)
		return value, err
	})
	return values, pgkit.DatabaseError(err)
}

// SaveAverages는 한 문장이므로 일부만 저장되지 않는다. 이미 받은 기간은 고친 값으로 바꾼다.
func (r Repository) SaveAverages(ctx context.Context, averages []app.Average) error {
	columns := make([][]string, 6)
	amounts := make([]int64, len(averages))
	for i, value := range averages {
		for j, text := range []string{string(value.Source), value.TableID, value.Period, value.Household, value.Code, value.Currency} {
			columns[j] = append(columns[j], text)
		}
		amounts[i] = value.AverageMinor
	}
	_, err := r.DB(ctx).Exec(ctx, `INSERT INTO benchmark_values (source, table_id, period, household, item_code, currency, amount_minor)
		SELECT * FROM unnest($1::text[], $2::text[], $3::text[], $4::text[], $5::text[], $6::text[], $7::bigint[])
		ON CONFLICT (source, table_id, period, household, item_code) DO UPDATE SET amount_minor = excluded.amount_minor, currency = excluded.currency`,
		columns[0], columns[1], columns[2], columns[3], columns[4], columns[5], amounts)
	return pgkit.DatabaseError(err)
}

// comparableSQL은 통계의 코드가 없는 하위 분류이면 상위 분류의 코드를 쓴다. 코드가 없는 보험료와 여행은 비교하지 않는다.
func comparableSQL(column string) string {
	return `SELECT coalesce(c.` + column + `, p.` + column + `), sum(s.base_minor_jpy)::bigint
		FROM ledger_transactions t JOIN ledger_splits s ON s.transaction_id = t.id
		JOIN ledger_categories c ON c.id = s.category_id LEFT JOIN ledger_categories p ON p.id = c.parent_id
		WHERE ` + pgledger.Spending("t", 1) + ` AND c.flow = 'expense' AND t.booked_on BETWEEN $2::text::date AND $3::text::date
			AND coalesce(c.` + column + `, p.` + column + `) IS NOT NULL
		GROUP BY 1`
}

func (r Repository) Comparable(ctx context.Context, userSub string, source app.Source, from, to domain.Date) (app.Comparable, error) {
	var column string
	switch source {
	case app.SourceEStat:
		column = "jp_code"
	case app.SourceKosis:
		column = "kr_code"
	default:
		return app.Comparable{}, fmt.Errorf("%w: 통계", domain.ErrValidation)
	}
	type amount struct {
		code  string
		spent int64
	}
	var amounts []amount
	var rates []ledger.DatedRate
	batch := &pgx.Batch{}
	collect(batch, &amounts, func(row pgx.CollectableRow) (amount, error) {
		var value amount
		err := row.Scan(&value.code, &value.spent)
		return value, err
	}, comparableSQL(column), userSub, string(from), string(to))
	if source == app.SourceKosis {
		collect(batch, &rates, func(row pgx.CollectableRow) (ledger.DatedRate, error) {
			value := ledger.DatedRate{Currency: "KRW"}
			err := row.Scan(&value.Date, &value.Source, &value.PerJPY)
			return value, err
		}, `SELECT f.rate_date::text, f.source, trim_scale(f.rate)::text FROM (`+pgledger.RateSQL("'KRW'", "$1::text::date")+`) f`, string(to))
	}
	if err := r.send(ctx, batch); err != nil {
		return app.Comparable{}, err
	}
	figures := app.Comparable{SpentJPY: make(map[string]int64, len(amounts))}
	for _, value := range amounts {
		figures.SpentJPY[value.code] = value.spent
	}
	if len(rates) > 0 {
		figures.Rate = &rates[0]
	}
	return figures, nil
}
