package ledger

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

var _ app.FXRepo = Repository{}

// rateSQL은 on이나 그 전의 가장 가까운 고시 환율이다. 주말과 휴일은 직전 고시일의 값이다.
func rateSQL(currency, on string) string {
	return `SELECT x.rate_date, x.source, x.rate FROM fx_rates x
		WHERE x.base = 'JPY' AND x.quote = ` + currency + ` AND x.rate_date <= ` + on + ` AND x.rate > 0
		ORDER BY x.rate_date DESC, x.source LIMIT 1`
}

func (r Repository) RatesOn(ctx context.Context, on domain.Date, currencies []string) (map[string]app.DatedRate, error) {
	rates := make(map[string]app.DatedRate, len(currencies))
	rows, err := r.DB(ctx).Query(ctx, `SELECT c.code, f.rate_date::text, f.source, trim_scale(f.rate)::text
		FROM unnest($1::text[]) AS c(code) CROSS JOIN LATERAL (`+rateSQL("c.code", "$2::text::date")+`) f`, currencies, string(on))
	if err != nil {
		return nil, kit.DatabaseError(err)
	}
	var rate app.DatedRate
	_, err = pgx.ForEachRow(rows, []any{&rate.Currency, &rate.Date, &rate.Source, &rate.PerJPY}, func() error {
		rates[rate.Currency] = rate
		return nil
	})
	return rates, kit.DatabaseError(err)
}

// SaveRates는 같은 날짜의 환율이 있으면 새 값으로 바꾼다. 매일 실행하는 fx.fetch와 같은 방식이다.
func (r Repository) SaveRates(ctx context.Context, rates []app.FXRate) error {
	dates := make([]time.Time, len(rates))
	bases, quotes, sources, values := make([]string, len(rates)), make([]string, len(rates)), make([]string, len(rates)), make([]string, len(rates))
	for i, rate := range rates {
		dates[i], bases[i], quotes[i], sources[i], values[i] = rate.Date, rate.Base, rate.Quote, rate.Source, rate.Rate
	}
	_, err := r.DB(ctx).Exec(ctx, `INSERT INTO fx_rates (rate_date, base, quote, source, rate)
		SELECT DISTINCT ON (d, b, q, s) d, b, q, s, v::numeric FROM unnest($1::date[], $2::text[], $3::text[], $4::text[], $5::text[]) AS t(d, b, q, s, v)
		ON CONFLICT (base, quote, source, rate_date) DO UPDATE SET rate = excluded.rate, fetched_at = now()`, dates, bases, quotes, sources, values)
	return kit.DatabaseError(err)
}
