// 할부의 SQL.

package ledger

import (
	"context"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

func (r Repository) InstallmentPlan(ctx context.Context, purchaseID domain.ID) (*app.InstallmentPlan, error) {
	db := r.DB(ctx)
	rows, err := db.Query(ctx, `SELECT q.id,q.purchase_transaction_id,q.account_id,q.total_minor,q.fee_minor,q.count,q.first_due::text
		FROM installment_plans q WHERE q.purchase_transaction_id=$1`, purchaseID)
	plans, err := collect(rows, err, func(row pgx.Row) (app.InstallmentPlan, error) {
		var v app.InstallmentPlan
		err := row.Scan(&v.ID, &v.PurchaseID, &v.AccountID, &v.TotalMinor, &v.FeeMinor, &v.Count, &v.FirstDue)
		return v, err
	})
	if err != nil || len(plans) == 0 {
		return nil, err
	}
	plan := plans[0]
	rows, err = db.Query(ctx, `SELECT h.seq,h.due_on::text,h.principal_minor,h.fee_minor,
			coalesce((SELECT s.state='paid' FROM card_statements s WHERE s.id=h.statement_id),false),h.fee_transaction_id
		FROM installment_charges h WHERE h.plan_id=$1 ORDER BY h.seq`, plan.ID)
	plan.Charges, err = collect(rows, err, func(row pgx.Row) (app.InstallmentCharge, error) {
		var v app.InstallmentCharge
		err := row.Scan(&v.Seq, &v.DueOn, &v.PrincipalMinor, &v.FeeMinor, &v.Paid, &v.FeeTransactionID)
		return v, err
	})
	return &plan, err
}

// SaveInstallmentPlan은 출금일이 바뀐 회차의 연결을 끊는다. 다음 작업이 맞는 카드 대금에 다시 연결한다.
func (r Repository) SaveInstallmentPlan(ctx context.Context, v app.InstallmentPlan) error {
	size := len(v.Charges)
	seqs, dues, principals, fees := make([]int32, size), make([]string, size), make([]int64, size), make([]int64, size)
	for i, charge := range v.Charges {
		seqs[i], dues[i], principals[i], fees[i] = int32(charge.Seq), string(charge.DueOn), charge.PrincipalMinor, charge.FeeMinor
	}
	batch := new(pgx.Batch)
	batch.Queue(`INSERT INTO installment_plans (id,purchase_transaction_id,account_id,total_minor,fee_minor,count,first_due)
		VALUES ($1,$2,$3,$4,$5,$6,$7::text::date) ON CONFLICT (id) DO UPDATE SET account_id=excluded.account_id,total_minor=excluded.total_minor,
			fee_minor=excluded.fee_minor,count=excluded.count,first_due=excluded.first_due`,
		v.ID, v.PurchaseID, v.AccountID, v.TotalMinor, v.FeeMinor, v.Count, string(v.FirstDue))
	// 없어지거나 옮긴 회차가 있던 카드 대금은 다음 작업이 찾을 수 없으므로 지금 변경을 알린다.
	batch.Queue(`UPDATE card_statements s SET version=version+1 WHERE s.id IN (SELECT h.statement_id FROM installment_charges h
		LEFT JOIN unnest($2::int[],$3::text[]::date[]) AS x(seq,due_on) ON x.seq=h.seq WHERE h.plan_id=$1 AND x.due_on IS DISTINCT FROM h.due_on)`, v.ID, seqs, dues)
	batch.Queue("DELETE FROM installment_charges WHERE plan_id=$1 AND seq>$2", v.ID, size)
	batch.Queue(`INSERT INTO installment_charges AS h (plan_id,seq,due_on,principal_minor,fee_minor)
		SELECT $1::uuid,x.seq,x.due_on,x.principal,x.fee FROM unnest($2::int[],$3::text[]::date[],$4::bigint[],$5::bigint[]) AS x(seq,due_on,principal,fee)
		ON CONFLICT (plan_id,seq) DO UPDATE SET due_on=excluded.due_on,principal_minor=excluded.principal_minor,fee_minor=excluded.fee_minor,
			statement_id=CASE WHEN h.due_on=excluded.due_on THEN h.statement_id END`, v.ID, seqs, dues, principals, fees)
	return runBatch(ctx, r.DB(ctx), batch, nil)
}

func (r Repository) DeleteInstallmentPlan(ctx context.Context, planID domain.ID) error {
	batch := new(pgx.Batch)
	batch.Queue("UPDATE card_statements s SET version=version+1 WHERE s.id IN (SELECT h.statement_id FROM installment_charges h WHERE h.plan_id=$1)", planID)
	batch.Queue("DELETE FROM installment_plans WHERE id=$1", planID)
	return runBatch(ctx, r.DB(ctx), batch, nil)
}

func (r Repository) DropInstallmentFees(ctx context.Context) error {
	_, err := r.DB(ctx).Exec(ctx, `UPDATE installment_charges h SET fee_minor=0,fee_transaction_id=NULL FROM ledger_transactions t
		WHERE t.id=h.fee_transaction_id AND t.deleted_at IS NOT NULL`)
	return kit.DatabaseError(err)
}

func (r Repository) DueInstallmentFees(ctx context.Context, today domain.Date) ([]app.InstallmentFee, error) {
	rows, err := r.DB(ctx).Query(ctx, `SELECT t.id,h.seq,t.created_by FROM installment_charges h INNER JOIN installment_plans q ON q.id=h.plan_id
			INNER JOIN ledger_transactions t ON t.id=q.purchase_transaction_id
		WHERE h.due_on<=$1::text::date AND h.fee_minor>0 AND h.fee_transaction_id IS NULL AND t.deleted_at IS NULL AND t.status='posted'
		ORDER BY h.due_on,h.plan_id,h.seq`, string(today))
	return collect(rows, err, func(row pgx.Row) (app.InstallmentFee, error) {
		var v app.InstallmentFee
		err := row.Scan(&v.PurchaseID, &v.Seq, &v.UserSub)
		return v, err
	})
}

func (r Repository) RecordInstallmentFee(ctx context.Context, planID domain.ID, seq int, transactionID domain.ID) error {
	batch := new(pgx.Batch)
	batch.Queue("UPDATE installment_charges SET fee_transaction_id=$3 WHERE plan_id=$1 AND seq=$2", planID, seq, transactionID)
	batch.Queue(`UPDATE ledger_entries e SET statement_id=h.statement_id FROM installment_charges h
		WHERE h.plan_id=$1 AND h.seq=$2 AND e.transaction_id=$3`, planID, seq, transactionID)
	return runBatch(ctx, r.DB(ctx), batch, nil)
}
