package postgres

import (
	"context"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type Expenses struct{ *Store }

var _ ports.ExpenseRepository = Expenses{}

const expensesColumns = `id, trip_id, day_id, card_id, receipt_media_id, category, merchant_name, amount::text, currency, payment_method, spent_at, notes, created_by, version`

func scanExpense(row scanner) (domain.Expense, error) {
	var value domain.Expense
	var amount string

	if err := row.Scan(&value.ID, &value.TripID, &value.DayID, &value.CardID, &value.ReceiptMediaID, &value.Category, &value.MerchantName, &amount, &value.Currency, &value.PaymentMethod, &value.SpentAt, &value.Notes, &value.CreatedBy, &value.Version); err != nil {
		return value, databaseError(err)
	}
	if err := value.Amount.UnmarshalJSON([]byte(amount)); err != nil {
		return value, err
	}
	return value, nil
}

func (r Expenses) Get(ctx context.Context, id domain.ID) (domain.Expense, error) {
	return scanExpense(r.db(ctx).QueryRow(ctx, `SELECT `+expensesColumns+` FROM expenses WHERE id=$1`, id))
}

func (r Expenses) Create(ctx context.Context, value domain.Expense) error {

	return execute(ctx, r.db(ctx), `INSERT INTO expenses (id, trip_id, day_id, card_id, receipt_media_id, category, merchant_name, amount, currency, payment_method, spent_at, notes, created_by, version)
 VALUES ($1, $2, $3, $4, $5, $6, $7, $8::text::numeric, $9, $10, $11, $12, $13, $14)`, value.ID, value.TripID, value.DayID, value.CardID, value.ReceiptMediaID, value.Category, value.MerchantName, amountText(&value.Amount), value.Currency, value.PaymentMethod, value.SpentAt, value.Notes, value.CreatedBy, initialVersion(value.Version))
}

func (r Expenses) Update(ctx context.Context, value domain.Expense) error {
	_, err := r.update(ctx, value, value.Version)
	return err
}
func (r Expenses) update(ctx context.Context, value domain.Expense, expectedVersion int) (domain.Expense, error) {

	return updateVersion(ctx, r.db(ctx), scanExpense, `UPDATE expenses SET
 day_id=$2, card_id=$3, receipt_media_id=$4, category=$5, merchant_name=$6, amount=$7::text::numeric, currency=$8, payment_method=$9, spent_at=$10, notes=$11, version=version+1
 WHERE id=$1 AND version=$12 RETURNING `+expensesColumns,
		`SELECT version FROM expenses WHERE id=$1`, value.ID, value.DayID, value.CardID, value.ReceiptMediaID, value.Category, value.MerchantName, amountText(&value.Amount), value.Currency, value.PaymentMethod, value.SpentAt, value.Notes, expectedVersion)
}
func (r Expenses) Delete(ctx context.Context, id domain.ID) error {
	return deleteRow(ctx, r.db(ctx), "DELETE FROM expenses WHERE id=$1", id)
}

func (r Expenses) List(ctx context.Context, tripID domain.ID, page ports.PageRequest) (ports.Page[domain.Expense], error) {
	limit, cursor, err := pageParams(page)
	if err != nil {
		return ports.Page[domain.Expense]{}, err
	}
	values, err := collect(ctx, r.db(ctx), scanExpense, `SELECT `+expensesColumns+` FROM expenses WHERE trip_id=$1
		AND ($2::uuid IS NULL OR (spent_at,id)<(SELECT spent_at,id FROM expenses WHERE id=$2 AND trip_id=$1))
		ORDER BY spent_at DESC,id DESC LIMIT $3`, tripID, cursor, limit+1)
	return makePage(values, limit, func(value domain.Expense) domain.ID { return value.ID }), err
}

func (r Expenses) Totals(ctx context.Context, tripID domain.ID) (ports.ExpenseTotals, error) {
	var totals ports.ExpenseTotals
	var jpy, krw string
	err := r.db(ctx).QueryRow(ctx, `SELECT coalesce(sum(amount) FILTER(WHERE currency='JPY'),0)::text,
		coalesce(sum(amount) FILTER(WHERE currency='KRW'),0)::text FROM expenses WHERE trip_id=$1`, tripID).Scan(&jpy, &krw)
	if err != nil {
		return totals, databaseError(err)
	}
	if err := totals.JPY.UnmarshalJSON([]byte(jpy)); err != nil {
		return totals, err
	}
	err = totals.KRW.UnmarshalJSON([]byte(krw))
	return totals, err
}
