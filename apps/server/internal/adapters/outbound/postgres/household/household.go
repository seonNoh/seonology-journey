// Package household는 가계 현황의 조회 SQL과 공공 통계의 저장이다.
package household

import (
	"context"

	"github.com/jackc/pgx/v5"

	pgkit "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	pgledger "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/ledger"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/household"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	household "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/household"
)

type Repository struct{ pgkit.Source }

var _ app.Repo = Repository{}

// 모든 SQL의 $1은 조회하는 사람, $2는 조회하는 달의 1일이다.

// bucket은 월 시작일을 적용한 거래의 달이다. 시작일이 25일이면 1월 24일의 거래는 12월이다.
const bucket = "date_trunc('month', (t.booked_on - (h.month_start_day - 1))::timestamp)::date"

// within은 before달 전부터 조회하는 달까지의 거래이다.
func within(before string) string {
	return "t.booked_on >= ($2::text::date - interval '" + before + " months')::date + (h.month_start_day - 1)" +
		" AND t.booked_on < ($2::text::date + interval '1 month')::date + (h.month_start_day - 1)"
}

// monthsSQL은 작년 같은 달부터 조회하는 달까지의 마지막 날이다. 마지막 날이 오늘이거나 뒤이면 지금의 잔액을 보려고 until을 infinity로 둔다.
//
// 설정은 id로 읽고 달은 정수로 센다. DB가 1행과 13행으로 정확히 추정해야 한다. 날짜로 세면 1,000행으로 추정하고,
// 통계가 없는 설정 표는 수백 행으로 추정해서 비용이 jit_above_cost를 넘는다. 그러면 몇 행을 읽는 데 JIT 컴파일만 몇 초가 걸린다.
const monthsSQL = `SELECT m.month, e.last, CASE WHEN e.last >= $3::text::date THEN 'infinity'::date ELSE e.last END AS until
	FROM generate_series(0, 12) AS n CROSS JOIN LATERAL (SELECT ($2::text::date - n * interval '1 month')::date AS month) m
	CROSS JOIN LATERAL (SELECT (m.month + interval '1 month')::date + (h.month_start_day - 2) AS last FROM household_settings h WHERE h.id = 1) e`

// ownAccount가 거짓이면 잔액만 공개한 상대의 계정이다. 계정 화면처럼 평가액과 포인트의 가치를 읽지 않는다.
const ownAccount = "(a.visibility <> 'balance_only' OR a.owner_sub = $1)"

// balancesSQL은 계정마다, 달마다 한 행이다. 잔액에는 계정 화면처럼 상대의 비공개 거래도 넣는다.
// 투자 계정은 그때까지의 마지막 평가액에 그 뒤에 넣고 뺀 돈을 더한다.
var balancesSQL = `SELECT a.id, m.month::text, a.kind, a.currency, CASE WHEN ` + ownAccount + ` THEN trim_scale(a.point_rate)::text END,
		coalesce(v.market_value_minor + v.moved, b.balance)::bigint, b.entries > 0 OR v.market_value_minor IS NOT NULL
	FROM ledger_accounts a CROSS JOIN (` + monthsSQL + `) m
	CROSS JOIN LATERAL (SELECT coalesce(sum(e.amount_minor), 0) AS balance, count(*) AS entries
		FROM ledger_entries e JOIN ledger_transactions t ON t.id = e.transaction_id
		WHERE e.account_id = a.id AND t.deleted_at IS NULL AND t.status <> 'voided' AND t.booked_on <= m.until) b
	LEFT JOIN LATERAL (SELECT s.market_value_minor, (SELECT coalesce(sum(e.amount_minor), 0)
			FROM ledger_entries e JOIN ledger_transactions t ON t.id = e.transaction_id
			WHERE e.account_id = a.id AND t.deleted_at IS NULL AND t.status <> 'voided' AND t.booked_on > s.on_date AND t.booked_on <= m.until) AS moved
		FROM balance_snapshots s WHERE s.account_id = a.id AND s.market_value_minor IS NOT NULL AND s.on_date <= m.until
		ORDER BY s.on_date DESC LIMIT 1) v ON a.kind = 'investment' AND ` + ownAccount + `
	WHERE a.in_net_worth AND ` + pgkit.VisibleClause("a", 1)

// ratesSQL은 외화 계정이 있는 통화의 월말 환율이다.
var ratesSQL = `SELECT m.month::text, c.currency, f.rate_date::text, f.source, trim_scale(f.rate)::text
	FROM (SELECT DISTINCT a.currency FROM ledger_accounts a WHERE a.currency <> 'JPY' AND a.in_net_worth AND ` + pgkit.VisibleClause("a", 1) + `) c
	CROSS JOIN (` + monthsSQL + `) m
	CROSS JOIN LATERAL (` + pgledger.RateSQL("c.currency", "least(m.last, $3::text::date)") + `) f`

// flowsSQL의 분류는 하위 분류이면 상위 분류의 코드로 판단한다.
var flowsSQL = `WITH lines AS (
		SELECT ` + bucket + ` AS month, s.base_minor_jpy AS amount, c.flow, c.cost_type, t.trip_id IS NOT NULL AS trip,
			c.code = 'food.eatout' OR p.code = 'food.eatout' AS eatout,
			split_part(coalesce(p.code, c.code), '.', 1) AS top, coalesce(p.code, c.code) IN ('nc.tax', 'nc.social') AND h.income_gross AS deducted
		FROM household_settings h CROSS JOIN ledger_transactions t JOIN ledger_splits s ON s.transaction_id = t.id
		JOIN ledger_categories c ON c.id = s.category_id LEFT JOIN ledger_categories p ON p.id = c.parent_id
		WHERE t.type IN ('expense', 'refund', 'income') AND ` + pgledger.Counted("t", 1) + ` AND ` + within("12") + `
	)
	SELECT month::text, coalesce(-sum(amount) FILTER (WHERE flow = 'income'), 0)::bigint,
		coalesce(sum(amount) FILTER (WHERE flow = 'expense'), 0)::bigint,
		coalesce(sum(amount) FILTER (WHERE flow = 'non_consumption'), 0)::bigint,
		coalesce(sum(amount) FILTER (WHERE deducted), 0)::bigint,
		coalesce(sum(amount) FILTER (WHERE flow <> 'income' AND cost_type = 'fixed' AND NOT deducted), 0)::bigint,
		coalesce(sum(amount) FILTER (WHERE flow = 'expense' AND top = 'food'), 0)::bigint,
		coalesce(sum(amount) FILTER (WHERE flow = 'expense' AND eatout), 0)::bigint,
		coalesce(sum(amount) FILTER (WHERE flow = 'expense' AND trip), 0)::bigint,
		coalesce(sum(amount) FILTER (WHERE flow = 'expense' AND NOT trip AND top IN ('food', 'transport')), 0)::bigint
	FROM lines GROUP BY month`

// paidSQL은 현금성 계정에서 나간 변동 지출이며 거래마다 한 행이다. 여러 계정으로 나눠 낸 거래는 현금성 계정에서 나간 금액까지만 센다.
var paidSQL = `SELECT t.booked_on::text, least(v.spent, e.paid)::bigint
	FROM household_settings h CROSS JOIN ledger_transactions t
	CROSS JOIN LATERAL (SELECT sum(s.base_minor_jpy) AS spent FROM ledger_splits s JOIN ledger_categories c ON c.id = s.category_id
		WHERE s.transaction_id = t.id AND c.cost_type = 'variable') v
	CROSS JOIN LATERAL (SELECT -sum(e.base_minor_jpy) AS paid FROM ledger_entries e JOIN ledger_accounts a ON a.id = e.account_id
		WHERE e.transaction_id = t.id AND a.kind = ANY($4::text[]) AND a.in_net_worth AND ` + pgkit.VisibleClause("a", 1) + `) e
	WHERE ` + pgledger.Spending("t", 1) + ` AND ` + pgledger.PacedClause + ` AND ` + within("3") + ` AND t.booked_on <= $3::text::date
		AND v.spent IS NOT NULL AND e.paid IS NOT NULL`

// leavingSQL은 현금성 잔액을 줄이는 정기 이체이다. 카드 대금은 따로 세므로 신용카드로 보내는 이체는 뺀다.
// 받는 계정을 볼 수 없으면 내가 보는 잔액에서는 빠져나간 돈이다.
var leavingSQL = `SELECT r.id FROM recurring_rules r LEFT JOIN ledger_accounts a ON a.id = r.to_account_id AND ` + pgkit.VisibleClause("a", 1) + `
	WHERE r.type = 'transfer' AND ` + pgkit.VisibleClause("r", 1) + `
		AND (a.id IS NULL OR a.kind <> 'credit_card' AND (NOT a.in_net_worth OR a.kind <> ALL($2::text[])))`

// hiddenSQL은 상대가 비공개로 둔 계정의 수만 센다. 이름과 금액은 읽지 않는다.
const hiddenSQL = `SELECT count(*) FROM ledger_accounts a WHERE a.visible_to IS NOT NULL AND a.visible_to <> $1 AND a.closed_at IS NULL`

func collect[T any](batch *pgx.Batch, target *[]T, scan pgx.RowToFunc[T], sql string, args ...any) {
	batch.Queue(sql, args...).Query(func(rows pgx.Rows) error {
		var err error
		*target, err = pgx.CollectRows(rows, scan)
		return err
	})
}

func (r Repository) send(ctx context.Context, batch *pgx.Batch) error {
	return pgkit.DatabaseError(r.DB(ctx).SendBatch(ctx, batch).Close())
}

func (r Repository) Figures(ctx context.Context, userSub string, month, today domain.Date) (app.Figures, error) {
	type monthFlow struct {
		month domain.Date
		flow  household.Flow
	}
	var figures app.Figures
	var flows []monthFlow
	var leaving []domain.ID
	first, now := string(month), string(today)
	batch := &pgx.Batch{}
	batch.Queue("SELECT month_start_day, income_gross FROM household_settings").QueryRow(func(row pgx.Row) error {
		return row.Scan(&figures.MonthStartDay, &figures.IncomeGross)
	})
	collect(batch, &figures.Balances, func(row pgx.CollectableRow) (app.Balance, error) {
		var value app.Balance
		err := row.Scan(&value.AccountID, &value.Month, &value.Kind, &value.Amount.Currency, &value.PointRate, &value.Amount.Minor, &value.Known)
		return value, err
	}, balancesSQL, userSub, first, now)
	collect(batch, &figures.Rates, func(row pgx.CollectableRow) (app.MonthRate, error) {
		var value app.MonthRate
		err := row.Scan(&value.Month, &value.Rate.Currency, &value.Rate.Date, &value.Rate.Source, &value.Rate.PerJPY)
		return value, err
	}, ratesSQL, userSub, first, now)
	collect(batch, &flows, func(row pgx.CollectableRow) (monthFlow, error) {
		var value monthFlow
		f := &value.flow
		err := row.Scan(&value.month, &f.Income, &f.Consumption, &f.NonConsumption, &f.Deducted, &f.Fixed, &f.Food, &f.EatOut, &f.Travel, &f.Everyday)
		return value, err
	}, flowsSQL, userSub, first)
	collect(batch, &figures.Paid, func(row pgx.CollectableRow) (ledger.DayAmount, error) {
		var value ledger.DayAmount
		err := row.Scan(&value.Date, &value.SpentJPY)
		return value, err
	}, paidSQL, userSub, first, now, app.CashKinds)
	collect(batch, &leaving, pgx.RowTo[domain.ID], leavingSQL, userSub, app.CashKinds)
	batch.Queue(hiddenSQL, userSub).QueryRow(func(row pgx.Row) error { return row.Scan(&figures.HiddenCount) })
	if err := r.send(ctx, batch); err != nil {
		return app.Figures{}, err
	}
	figures.Flows = make(map[domain.Date]household.Flow, len(flows))
	for _, value := range flows {
		figures.Flows[value.month] = value.flow
	}
	figures.LeavingRules = make(map[domain.ID]bool, len(leaving))
	for _, id := range leaving {
		figures.LeavingRules[id] = true
	}
	return figures, nil
}

func (r Repository) WeekFigures(ctx context.Context, userSub string, from, to, previousFrom domain.Date) (ledger.MonthFigures, error) {
	return pgledger.Repository{Source: r.Source}.WeekFigures(ctx, userSub, from, to, previousFrom)
}

var categoryMonthsSQL = `SELECT ` + bucket + `::text, c.id, c.parent_id, sum(s.base_minor_jpy)::bigint
	FROM household_settings h CROSS JOIN ledger_transactions t JOIN ledger_splits s ON s.transaction_id = t.id JOIN ledger_categories c ON c.id = s.category_id
	WHERE ` + pgledger.Spending("t", 1) + ` AND ` + within("12") + ` GROUP BY 1, c.id, c.parent_id ORDER BY 1, c.id`

const nextBudgetsSQL = `SELECT DISTINCT ON (b.category_id) b.category_id, b.amount_minor FROM budgets b
	WHERE b.kind = 'monthly' AND b.owner_sub IS NULL AND b.category_id IS NOT NULL
		AND b.month IN ($1::text::date, ($1::text::date + interval '1 month')::date)
	ORDER BY b.category_id, b.month DESC`

func (r Repository) ReportFigures(ctx context.Context, userSub string, month domain.Date) (app.ReportFigures, error) {
	type budget struct {
		category domain.ID
		amount   int64
	}
	var figures app.ReportFigures
	var budgets []budget
	batch := &pgx.Batch{}
	collect(batch, &figures.Categories, func(row pgx.CollectableRow) (app.CategoryMonth, error) {
		var value app.CategoryMonth
		err := row.Scan(&value.Month, &value.CategoryID, &value.ParentID, &value.SpentJPY)
		return value, err
	}, categoryMonthsSQL, userSub, string(month))
	collect(batch, &budgets, func(row pgx.CollectableRow) (budget, error) {
		var value budget
		err := row.Scan(&value.category, &value.amount)
		return value, err
	}, nextBudgetsSQL, string(month))
	if err := r.send(ctx, batch); err != nil {
		return app.ReportFigures{}, err
	}
	figures.Budgets = make(map[domain.ID]int64, len(budgets))
	for _, value := range budgets {
		figures.Budgets[value.category] = value.amount
	}
	return figures, nil
}
