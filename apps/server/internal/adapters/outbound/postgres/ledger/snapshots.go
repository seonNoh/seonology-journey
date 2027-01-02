// 하루 잔액 기록의 SQL.

package ledger

import (
	"context"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// snapSQL은 계정마다 다시 계산할 첫날부터 $1까지의 잔액을 저장한다.
//
// 첫날은 마지막 기록의 다음 날이다. 마지막 기록을 만든 날부터 거래가 바뀐 계정은 가장 이른 거래나 기록의 날짜이다.
// 거래를 저장하거나 지우면 계정의 updated_at이 바뀐다. 거래의 updated_at으로 찾으면 날짜나 계정을 옮기기 전의 날을 놓친다.
// 환율이 없는 통화는 거래를 저장할 때의 엔 금액을 더한다. rateSQL이 x를 쓰므로 여기에서는 y를 쓴다.
var snapSQL = `WITH scope AS (
		SELECT a.id,a.currency,a.point_rate,c.exponent,least($1::text::date,CASE
			WHEN m.last_on IS NULL OR a.updated_at>=m.last_on::timestamp AT TIME ZONE 'Asia/Tokyo' THEN least(m.first_on,(SELECT min(t.booked_on)
				FROM ledger_entries e INNER JOIN ledger_transactions t ON t.id=e.transaction_id
				WHERE e.account_id=a.id AND t.deleted_at IS NULL AND t.status<>'voided'))
			ELSE m.last_on+1 END) AS from_on
		FROM ledger_accounts a INNER JOIN currencies c ON c.code=a.currency
			LEFT JOIN LATERAL (SELECT min(b.on_date) AS first_on,max(b.on_date) AS last_on FROM balance_snapshots b
				WHERE b.account_id=a.id AND b.source='computed') m ON true
		WHERE a.closed_at IS NULL OR a.closed_at>=$1::text::date),
	moves AS (
		SELECT s.id,greatest(t.booked_on,s.from_on) AS on_date,sum(e.amount_minor) AS amount,sum(e.base_minor_jpy) AS base
		FROM scope s INNER JOIN ledger_entries e ON e.account_id=s.id INNER JOIN ledger_transactions t ON t.id=e.transaction_id
		WHERE t.deleted_at IS NULL AND t.status<>'voided' AND t.booked_on<=$1::text::date GROUP BY 1,2),
	balances AS (
		SELECT s.id,s.currency,s.point_rate,s.exponent,d.day::date AS on_date,
			sum(coalesce(v.amount,0)) OVER (PARTITION BY s.id ORDER BY d.day) AS balance,
			sum(coalesce(v.base,0)) OVER (PARTITION BY s.id ORDER BY d.day) AS booked
		FROM scope s CROSS JOIN LATERAL generate_series(s.from_on::timestamp,$1::text::timestamp,interval '1 day') AS d(day)
			LEFT JOIN moves v ON v.id=s.id AND v.on_date=d.day::date)
	INSERT INTO balance_snapshots AS b (account_id,on_date,balance_minor,base_minor_jpy,source)
	SELECT y.id,y.on_date,y.balance::bigint,(CASE WHEN y.point_rate IS NOT NULL THEN round(y.balance*y.point_rate) WHEN y.currency='JPY' THEN y.balance
			ELSE coalesce(round(y.balance/power(10::numeric,y.exponent::numeric)/f.rate),y.booked) END)::bigint,'computed'
	FROM balances y LEFT JOIN LATERAL (` + rateSQL("y.currency", "y.on_date") + `) f ON y.currency<>'JPY'
	ON CONFLICT (account_id,on_date) DO UPDATE SET balance_minor=excluded.balance_minor,base_minor_jpy=excluded.base_minor_jpy
		WHERE b.source='computed' AND (b.balance_minor,b.base_minor_jpy) IS DISTINCT FROM (excluded.balance_minor,excluded.base_minor_jpy)`

func (r Repository) SaveSnapshots(ctx context.Context, today domain.Date) error {
	_, err := r.DB(ctx).Exec(ctx, snapSQL, string(today))
	return kit.DatabaseError(err)
}
