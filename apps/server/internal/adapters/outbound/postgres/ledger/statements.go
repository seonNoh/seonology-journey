// 카드 대금의 SQL.

package ledger

import (
	"context"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

func (r Repository) CardStatements(ctx context.Context, userSub string, query app.StatementQuery) (ports.Page[app.CardStatement], error) {
	limit, cursor, err := kit.CursorParams[kit.DateCursor](query.PageRequest)
	if err != nil {
		return ports.Page[app.CardStatement]{}, err
	}
	c := conditions{args: []any{limit + 1, userSub}, parts: []string{kit.VisibleClause("r", viewerParam)}}
	if query.AccountID != nil {
		c.add("r.account_id=?", *query.AccountID)
	}
	if query.From != nil {
		c.add("r.due_on>=?::text::date", string(*query.From))
	}
	if query.To != nil {
		c.add("r.due_on<=?::text::date", string(*query.To))
	}
	if cursor != nil {
		c.add("r.due_on<=?::text::date", string(cursor.On))
		c.add("(r.due_on,r.id)<($"+strconv.Itoa(len(c.args))+"::text::date,?)", cursor.ID)
	}
	rows, err := r.DB(ctx).Query(ctx, "SELECT "+statementColumns+" FROM card_statements r"+c.where()+" ORDER BY r.due_on DESC,r.id DESC LIMIT $1", c.args...)
	items, err := collect(rows, err, ScanStatement)
	if err != nil {
		return ports.Page[app.CardStatement]{}, err
	}
	return kit.MakeCursorPage(items, limit, func(v app.CardStatement) kit.DateCursor { return kit.DateCursor{On: v.DueOn, ID: v.ID} })
}

func (r Repository) LockCardStatement(ctx context.Context, userSub string, id domain.ID) (app.CardStatement, bool, error) {
	db := r.DB(ctx)
	var hidden bool
	if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM ledger_transactions p WHERE p.id=r.payment_transaction_id AND p.deleted_at IS NULL AND NOT `+
		kit.VisibleClause("p", viewerParam)+`) FROM card_statements r WHERE r.id=$1 AND `+kit.VisibleClause("r", viewerParam)+` FOR UPDATE OF r`, id, userSub).Scan(&hidden); err != nil {
		return app.CardStatement{}, false, kit.DatabaseError(err)
	}
	statement, err := ScanStatement(db.QueryRow(ctx, "SELECT "+statementColumns+" FROM card_statements r WHERE r.id=$1 AND "+kit.VisibleClause("r", viewerParam), id, userSub))
	return statement, hidden, err
}

func (r Repository) SaveCardStatement(ctx context.Context, userSub string, v app.CardStatement, setPayment bool, expected int) (app.CardStatement, error) {
	return kit.UpdateVersion(ctx, r.DB(ctx), ScanStatement, `UPDATE card_statements r SET due_on=$3::text::date,billed_minor=$4,state=$5,
		payment_transaction_id=CASE WHEN $6::boolean THEN $7::uuid ELSE r.payment_transaction_id END,version=version+1
		WHERE r.id=$1 AND r.version=$8 AND `+kit.VisibleClause("r", viewerParam)+` RETURNING `+statementColumns,
		"SELECT version FROM card_statements WHERE id=$1", v.ID, userSub, string(v.DueOn), v.BilledMinor, v.State, setPayment, v.PaymentTransactionID, expected)
}

// 아래는 작업만 쓴다. 계정의 잔액처럼 상대의 비공개 거래도 카드 대금에 넣으므로 공개 범위를 확인하지 않는다.

func (r Repository) StatementCards(ctx context.Context) ([]app.StatementCard, error) {
	rows, err := r.DB(ctx).Query(ctx, `SELECT a.id,a.closing_day,a.payment_day,a.payment_month_offset FROM ledger_accounts a
		WHERE a.kind='credit_card' AND a.closed_at IS NULL AND a.closing_day IS NOT NULL AND a.payment_day IS NOT NULL ORDER BY a.id`)
	return collect(rows, err, func(row pgx.Row) (app.StatementCard, error) {
		var v app.StatementCard
		err := row.Scan(&v.AccountID, &v.ClosingDay, &v.PaymentDay, &v.MonthOffset)
		return v, err
	})
}

func (r Repository) LockStatementPeriods(ctx context.Context, accountID domain.ID) ([]app.StatementPeriod, error) {
	rows, err := r.DB(ctx).Query(ctx, `SELECT s.id,s.period_end::text,s.due_on::text,s.state<>'open' OR s.billed_minor IS NOT NULL FROM card_statements s
		WHERE s.account_id=$1 ORDER BY s.period_end FOR UPDATE`, accountID)
	return collect(rows, err, func(row pgx.Row) (app.StatementPeriod, error) {
		var v app.StatementPeriod
		err := row.Scan(&v.ID, &v.End, &v.DueOn, &v.Fixed)
		return v, err
	})
}

func (r Repository) AddStatementPeriod(ctx context.Context, accountID domain.ID, v app.StatementPeriod) error {
	_, err := r.DB(ctx).Exec(ctx, `INSERT INTO card_statements (id,account_id,period_end,due_on) VALUES ($1,$2,$3::text::date,$4::text::date)
		ON CONFLICT (account_id,period_end) DO NOTHING`, v.ID, accountID, string(v.End), string(v.DueOn))
	return kit.DatabaseError(err)
}

func (r Repository) DropStatementPeriod(ctx context.Context, id domain.ID) error {
	_, err := r.DB(ctx).Exec(ctx, "DELETE FROM card_statements WHERE id=$1 AND state='open' AND billed_minor IS NULL", id)
	return kit.DatabaseError(err)
}

const (
	// stmtUnpaid는 낸 거래를 지우거나 취소한 카드 대금을 지불하지 않은 상태로 되돌린다.
	stmtUnpaid = `UPDATE card_statements s SET payment_transaction_id=NULL,state=CASE WHEN s.billed_minor IS NULL THEN 'open' ELSE 'billed' END,version=version+1
		WHERE s.account_id=$1 AND s.payment_transaction_id IS NOT NULL
			AND EXISTS (SELECT 1 FROM ledger_transactions p WHERE p.id=s.payment_transaction_id AND (p.deleted_at IS NOT NULL OR p.status='voided'))`

	// stmtCharges는 할부 회차를 출금일이 10일 안에서 가장 가까운 카드 대금에 연결한다. 주말 때문에 출금일을 고쳐도 연결이 남는다.
	stmtCharges = `WITH target AS (
			SELECT h.plan_id,h.seq,h.statement_id AS old_id,(SELECT s.id FROM card_statements s WHERE s.account_id=$1 AND s.due_on BETWEEN h.due_on-10 AND h.due_on+10
				ORDER BY abs(s.due_on-h.due_on),s.due_on LIMIT 1) AS new_id
			FROM installment_charges h INNER JOIN installment_plans q ON q.id=h.plan_id
			WHERE q.account_id=$1 AND NOT EXISTS (SELECT 1 FROM card_statements f WHERE f.id=h.statement_id AND f.account_id=$1 AND f.state<>'open')),
		changed AS (UPDATE installment_charges h SET statement_id=x.new_id FROM target x
			WHERE h.plan_id=x.plan_id AND h.seq=x.seq AND x.old_id IS DISTINCT FROM x.new_id RETURNING x.old_id,x.new_id)
		UPDATE card_statements s SET version=version+1 WHERE s.id IN (SELECT c.old_id FROM changed c UNION SELECT c.new_id FROM changed c)`

	// stmtLines의 $2부터 $4는 카드 대금과 이용 기간이다. 수수료 거래는 날짜와 관계없이 그 회차의 카드 대금에 넣는다.
	stmtLines = `WITH periods AS (SELECT x.id,x.from_on,x.to_on FROM unnest($2::uuid[],$3::text[]::date[],$4::text[]::date[]) AS x(id,from_on,to_on)),
		target AS (
			SELECT e.id,e.statement_id AS old_id,CASE
				WHEN fee.plan_id IS NOT NULL THEN fee.statement_id
				WHEN t.type='opening' OR t.type='transfer' AND e.amount_minor>0
					OR EXISTS (SELECT 1 FROM installment_plans q WHERE q.purchase_transaction_id=t.id) THEN NULL
				ELSE (SELECT x.id FROM periods x WHERE t.booked_on BETWEEN x.from_on AND x.to_on LIMIT 1) END AS new_id
			FROM ledger_entries e INNER JOIN ledger_transactions t ON t.id=e.transaction_id
				LEFT JOIN LATERAL (SELECT h.plan_id,h.statement_id FROM installment_charges h WHERE h.fee_transaction_id=t.id LIMIT 1) fee ON true
			WHERE e.account_id=$1 AND t.deleted_at IS NULL AND t.status<>'voided'
				AND (e.statement_id IS NOT NULL OR fee.plan_id IS NOT NULL OR t.booked_on>=(SELECT min(x.from_on) FROM periods x))
				AND NOT EXISTS (SELECT 1 FROM card_statements f WHERE f.id=e.statement_id AND f.account_id=$1 AND f.state<>'open')),
		changed AS (UPDATE ledger_entries e SET statement_id=x.new_id FROM target x WHERE e.id=x.id AND x.old_id IS DISTINCT FROM x.new_id
			RETURNING x.old_id,x.new_id)
		UPDATE card_statements s SET version=version+1 WHERE s.account_id=$1 AND (
			s.id IN (SELECT c.old_id FROM changed c UNION SELECT c.new_id FROM changed c)
			OR EXISTS (SELECT 1 FROM ledger_entries e INNER JOIN ledger_transactions t ON t.id=e.transaction_id WHERE e.statement_id=s.id AND t.updated_at>=$5)
			OR EXISTS (SELECT 1 FROM installment_charges h INNER JOIN installment_plans q ON q.id=h.plan_id
				INNER JOIN ledger_transactions t ON t.id=q.purchase_transaction_id WHERE h.statement_id=s.id AND t.updated_at>=$5))`
)

// LinkStatements는 할부 회차를 먼저 연결한다. 수수료 거래가 그 회차의 카드 대금을 따르기 때문이다.
func (r Repository) LinkStatements(ctx context.Context, accountID domain.ID, periods []app.StatementPeriod, changedSince time.Time) error {
	ids, from, to := make([]domain.ID, len(periods)), make([]string, len(periods)), make([]string, len(periods))
	for i, period := range periods {
		ids[i], from[i], to[i] = period.ID, string(period.From), string(period.End)
	}
	batch := new(pgx.Batch)
	batch.Queue(stmtUnpaid, accountID)
	batch.Queue(stmtCharges, accountID)
	batch.Queue(stmtLines, accountID, ids, from, to, changedSince)
	return runBatch(ctx, r.DB(ctx), batch, nil)
}
