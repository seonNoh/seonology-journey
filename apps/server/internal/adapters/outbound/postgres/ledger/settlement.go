package ledger

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

var _ app.SettlementRepo = Repository{}

const settlementLock int64 = 0x4a5345545445 // 두 사람이 동시에 정산하지 못하게 한다.

// 정산의 모든 SQL은 visible_to IS NULL만 쓴다. 내 비공개 거래까지 넣는 kit.VisibleClause를 쓰면
// 두 사람에게 서로 다른 정산 금액이 보인다.
const (
	liveExpense = `t.type IN ('expense', 'refund') AND t.status <> 'voided' AND t.deleted_at IS NULL`
	inPeriod    = `t.booked_on BETWEEN $1::text::date AND $2::text::date`

	// 고른 기간의 정산할 지출과, 정산한 뒤에 고치거나 지운 모든 기간의 거래이다.
	// OR로 묶으면 모든 거래를 하나씩 검사하므로 두 집합을 따로 구해 합친다.
	settling = `t.visible_to IS NULL AND t.id IN (
		SELECT t.id FROM ledger_transactions t
		WHERE ` + liveExpense + ` AND ` + inPeriod + ` AND (t.scope = 'shared' OR t.beneficiary_sub IS NOT NULL)
		UNION SELECT t.id FROM settlements st JOIN ledger_shares h ON h.settlement_id = st.id JOIN ledger_transactions t ON t.id = h.transaction_id
		WHERE h.settled_minor_jpy <> 0 AND (t.updated_at > st.created_at OR t.deleted_at IS NOT NULL))`
)

func settlementRowsSQL(inRange, where string) string {
	return `SELECT t.id, ` + inRange + `, ` + liveExpense + `, t.scope, t.beneficiary_sub,
			coalesce(e.estimated, false), coalesce(e.owners, '{}'), coalesce(e.paid, '{}'),
			coalesce(h.users, '{}'), coalesce(h.bps, '{}'), coalesce(h.owed, '{}'), coalesce(h.settled, '{}')
		FROM ledger_transactions t
		LEFT JOIN LATERAL (
			SELECT array_agg(o.owner_sub ORDER BY o.owner_sub) AS owners, array_agg(o.paid ORDER BY o.owner_sub) AS paid,
				bool_or(o.estimated) FILTER (WHERE o.owner_sub IS NOT NULL) AS estimated
			FROM (SELECT a.owner_sub, (-sum(x.base_minor_jpy))::bigint AS paid, bool_or(x.amount_state = 'estimated') AS estimated
				FROM ledger_entries x JOIN ledger_accounts a ON a.id = x.account_id WHERE x.transaction_id = t.id GROUP BY a.owner_sub) o
		) e ON true
		LEFT JOIN LATERAL (
			SELECT array_agg(s.user_sub ORDER BY s.user_sub) AS users, array_agg(s.share_bps ORDER BY s.user_sub) AS bps,
				array_agg(s.owed_minor_jpy ORDER BY s.user_sub) AS owed, array_agg(s.settled_minor_jpy ORDER BY s.user_sub) AS settled
			FROM ledger_shares s WHERE s.transaction_id = t.id
		) h ON true
		WHERE ` + where + ` ORDER BY t.id`
}

func scanSettlementRow(row pgx.CollectableRow) (app.SettlementRow, error) {
	var value app.SettlementRow
	var owners []*string
	var users []string
	var paid, owed, settled []int64
	var bps []int
	err := row.Scan(&value.ID, &value.InRange, &value.Live, &value.Scope, &value.BeneficiarySub, &value.Estimated,
		&owners, &paid, &users, &bps, &owed, &settled)
	for i, owner := range owners {
		value.Paid = append(value.Paid, app.PersonAmount{UserSub: owner, PaidJPY: paid[i]})
	}
	for i, user := range users {
		value.Shares = append(value.Shares, app.TransactionShare{UserSub: user, ShareBps: bps[i], OwedJPY: owed[i], SettledJPY: settled[i]})
	}
	return value, err
}

// SettlementFigures는 트랜잭션 안에서 부르면 읽을 거래를 잠근다. 정산을 저장할 때까지 다른 요청이 금액을 바꾸지 못한다.
func (r Repository) SettlementFigures(ctx context.Context, _ string, from, to domain.Date) (app.SettlementFigures, error) {
	batch := &pgx.Batch{}
	if _, ok := r.DB(ctx).(pgx.Tx); ok {
		batch.Queue("SELECT pg_advisory_xact_lock($1)", settlementLock)
		batch.Queue("SELECT t.id FROM ledger_transactions t WHERE "+settling+" ORDER BY t.id FOR UPDATE", string(from), string(to))
	}
	var rows []app.SettlementRow
	collectInto(batch, &rows, scanSettlementRow, settlementRowsSQL(inPeriod, settling), string(from), string(to))
	if err := r.send(ctx, batch); err != nil {
		return app.SettlementFigures{}, err
	}
	return app.NewSettlementFigures(rows)
}

const settlementColumns = `id, period_from::text, period_to::text, from_sub, to_sub, amount_minor_jpy, transaction_id, created_by, created_at`

func scanSettlement(row pgx.CollectableRow) (app.Settlement, error) {
	var value app.Settlement
	err := row.Scan(&value.ID, &value.From, &value.To, &value.FromSub, &value.ToSub, &value.AmountJPY, &value.TransactionID, &value.CreatedBy, &value.CreatedAt)
	return value, err
}

// Settlements는 두 사람이 함께 보는 기록이라 공개 범위가 없다.
func (r Repository) Settlements(ctx context.Context, _ string, page ports.PageRequest) (ports.Page[app.Settlement], error) {
	limit, cursor, err := kit.CursorParams[kit.TimeCursor](page)
	if err != nil {
		return ports.Page[app.Settlement]{}, err
	}
	args := []any{nil, nil, limit + 1}
	if cursor != nil {
		args[0], args[1] = cursor.Time(), cursor.ID
	}
	rows, err := r.DB(ctx).Query(ctx, `SELECT `+settlementColumns+` FROM settlements
		WHERE $1::timestamptz IS NULL OR (created_at, id) < ($1, $2::uuid) ORDER BY created_at DESC, id DESC LIMIT $3`, args...)
	if err != nil {
		return ports.Page[app.Settlement]{}, kit.DatabaseError(err)
	}
	items, err := pgx.CollectRows(rows, scanSettlement)
	if err != nil {
		return ports.Page[app.Settlement]{}, kit.DatabaseError(err)
	}
	return kit.MakeCursorPage(items, limit, func(value app.Settlement) kit.TimeCursor { return kit.NewTimeCursor(value.CreatedAt, value.ID) })
}

// SaveSettlement는 SettlementFigures와 같은 트랜잭션에서 부른다. 거래마다 지금의 차액을 settled_minor_jpy에 기록한다.
// 정산과 거래의 시각이 같은 now()이므로, 나중에 고친 거래만 updated_at이 정산 시각보다 늦다.
func (r Repository) SaveSettlement(ctx context.Context, _ string, settlement app.Settlement, transactionIDs []domain.ID) (app.Settlement, error) {
	if _, ok := r.DB(ctx).(pgx.Tx); !ok {
		return app.Settlement{}, errors.New("settlement requires a transaction")
	}
	var rows []app.SettlementRow
	batch := &pgx.Batch{}
	collectInto(batch, &rows, scanSettlementRow, settlementRowsSQL("true", "t.visible_to IS NULL AND t.id = ANY($1::uuid[])"), transactionIDs)
	if err := r.send(ctx, batch); err != nil {
		return app.Settlement{}, err
	}
	if len(rows) != len(transactionIDs) {
		return app.Settlement{}, domain.ErrNotFound
	}
	var ids []domain.ID
	var users []string
	var bps []int
	var owed, settled []int64
	for _, row := range rows {
		shares, err := row.SettledShares()
		if err != nil {
			return app.Settlement{}, err
		}
		for _, share := range shares {
			ids, users, bps = append(ids, row.ID), append(users, share.UserSub), append(bps, share.ShareBps)
			owed, settled = append(owed, share.OwedJPY), append(settled, share.SettledJPY)
		}
	}
	var saved []app.Settlement
	batch = &pgx.Batch{}
	collectInto(batch, &saved, scanSettlement, `INSERT INTO settlements (id, period_from, period_to, from_sub, to_sub, amount_minor_jpy, transaction_id, created_by)
		VALUES ($1, $2::text::date, $3::text::date, $4, $5, $6, $7, $8) RETURNING `+settlementColumns,
		settlement.ID, string(settlement.From), string(settlement.To), settlement.FromSub, settlement.ToSub, settlement.AmountJPY, settlement.TransactionID, settlement.CreatedBy)
	batch.Queue(`INSERT INTO ledger_shares (transaction_id, user_sub, share_bps, owed_minor_jpy, settled_minor_jpy, settlement_id)
		SELECT i.*, $6::uuid FROM unnest($1::uuid[], $2::text[], $3::int[], $4::bigint[], $5::bigint[]) AS i
		ON CONFLICT (transaction_id, user_sub) DO UPDATE SET settled_minor_jpy = excluded.settled_minor_jpy, settlement_id = excluded.settlement_id`,
		ids, users, bps, owed, settled, settlement.ID)
	batch.Queue("UPDATE ledger_transactions SET version = version + 1, updated_at = now() WHERE id = ANY($1::uuid[])", transactionIDs)
	if err := r.send(ctx, batch); err != nil {
		return app.Settlement{}, err
	}
	return saved[0], nil
}
