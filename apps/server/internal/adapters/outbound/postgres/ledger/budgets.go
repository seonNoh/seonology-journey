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

var _ app.BudgetRepo = Repository{}

const budgetColumns = `b.id, b.kind, b.month::text, b.trip_id, b.category_id, b.owner_sub, b.amount_minor, b.currency, b.rollover, b.version`

func scanBudget(row pgx.CollectableRow) (app.Budget, error) {
	var value app.Budget
	err := row.Scan(&value.ID, &value.Kind, &value.Month, &value.TripID, &value.CategoryID, &value.OwnerSub,
		&value.Amount.Minor, &value.Amount.Currency, &value.Rollover, &value.Version)
	return value, err
}

// 전체 예산을 먼저, 그다음은 분류의 순서로 놓는다. $1은 조회하는 사람이다.
var budgetPageSQL = `WITH page AS (
	SELECT b.*, coalesce(c.sort_order, -1)::bigint AS position
	FROM budgets b LEFT JOIN ledger_categories c ON c.id = b.category_id
	WHERE ` + kit.VisibleClause("b", 1) + `
		AND ($2::text IS NULL OR b.month = $2::text::date) AND ($3::uuid IS NULL OR b.trip_id = $3)
		AND ($4::bigint IS NULL OR (coalesce(c.sort_order, -1)::bigint, b.id) > ($4, $5::uuid))
	ORDER BY position, b.id LIMIT $6
), carrying AS (SELECT * FROM page WHERE kind = 'monthly' AND rollover <> 'none')
`

// 이월을 계산할 예산과 지출이다. 이월하는 예산이 없으면 한 행도 읽지 않는다.
var budgetHistorySQL = budgetPageSQL + `SELECT ` + budgetColumns + ` FROM budgets b
	WHERE b.kind = 'monthly' AND ` + kit.VisibleClause("b", 1) + ` AND EXISTS (SELECT 1 FROM carrying p
		WHERE p.category_id IS NOT DISTINCT FROM b.category_id AND p.owner_sub IS NOT DISTINCT FROM b.owner_sub
			AND b.month < p.month AND b.month >= p.month - interval '12 months')`

// 개인 지출의 주인은 쓴 사람이고, 따로 정하지 않았으면 거래를 만든 사람이다.
var budgetSpendingSQL = budgetPageSQL + `, span AS (
	SELECT (min(month) - interval '12 months')::date AS first, max(month) AS last, (SELECT month_start_day - 1 FROM household_settings) AS shift
	FROM carrying
)
SELECT date_trunc('month', (t.booked_on - span.shift)::timestamp)::date::text, s.category_id, c.parent_id,
	CASE WHEN t.scope = 'personal' THEN coalesce(t.beneficiary_sub, t.created_by) ELSE '' END, sum(s.base_minor_jpy)::bigint
FROM span JOIN ledger_transactions t ON t.booked_on >= span.first + span.shift AND t.booked_on < span.last + span.shift
JOIN ledger_splits s ON s.transaction_id = t.id JOIN ledger_categories c ON c.id = s.category_id
WHERE ` + spending("t", 1) + `
GROUP BY 1, 2, 3, 4`

// Budgets는 예산과 이월을 한 번의 왕복으로 읽는다.
func (r Repository) Budgets(ctx context.Context, userSub string, query app.BudgetQuery) (ports.Page[app.Budget], error) {
	limit, cursor, err := kit.CursorParams[kit.OrderCursor](query.PageRequest)
	if err != nil {
		return ports.Page[app.Budget]{}, err
	}
	args := []any{userSub, (*string)(query.Month), query.TripID, nil, nil, limit + 1}
	if cursor != nil {
		args[3], args[4] = cursor.Order, cursor.ID
	}
	type positioned struct {
		app.Budget
		order int64
	}
	var rows []positioned
	var history []app.Budget
	var spent []app.BudgetSpending
	batch := &pgx.Batch{}
	collectInto(batch, &rows, func(row pgx.CollectableRow) (positioned, error) {
		var value positioned
		err := row.Scan(&value.ID, &value.Kind, &value.Month, &value.TripID, &value.CategoryID, &value.OwnerSub,
			&value.Amount.Minor, &value.Amount.Currency, &value.Rollover, &value.Version, &value.order)
		return value, err
	}, budgetPageSQL+`SELECT `+budgetColumns+`, b.position FROM page b ORDER BY b.position, b.id`, args...)
	collectInto(batch, &history, scanBudget, budgetHistorySQL, args...)
	collectInto(batch, &spent, func(row pgx.CollectableRow) (app.BudgetSpending, error) {
		var value app.BudgetSpending
		err := row.Scan(&value.Month, &value.CategoryID, &value.ParentID, &value.PersonalSub, &value.SpentJPY)
		return value, err
	}, budgetSpendingSQL, args...)
	if err := r.send(ctx, batch); err != nil {
		return ports.Page[app.Budget]{}, err
	}
	page, err := kit.MakeCursorPage(rows, limit, func(row positioned) kit.OrderCursor {
		return kit.OrderCursor{Order: row.order, ID: row.ID}
	})
	if err != nil {
		return ports.Page[app.Budget]{}, err
	}
	budgets := make([]app.Budget, len(page.Items))
	for i, row := range page.Items {
		budgets[i] = row.Budget
	}
	return ports.Page[app.Budget]{Items: budgets, NextCursor: page.NextCursor}, app.FillCarried(budgets, history, spent)
}

// saveBudgetsSQL은 예산을 넣거나 고친다. 값이 같으면 version을 올리지 않아 다른 기기에 다시 보내지 않는다.
// $1은 종류, $2는 달, $3은 여행이고 나머지는 예산마다 한 칸인 배열이다.
const saveBudgetsSQL = `INSERT INTO budgets AS b (id, kind, month, trip_id, category_id, owner_sub, amount_minor, currency, rollover)
	SELECT journey_uuidv7(), $1, m.month::date, $3::uuid, i.category_id, i.owner_sub, i.amount, i.currency, i.rollover
	FROM unnest($2::text[]) AS m(month)
	CROSS JOIN unnest($4::uuid[], $5::text[], $6::bigint[], $7::text[], $8::text[]) AS i(category_id, owner_sub, amount, currency, rollover)
	ON CONFLICT (kind, month, trip_id, category_id, owner_sub, currency) DO UPDATE
		SET amount_minor = excluded.amount_minor, rollover = excluded.rollover, version = b.version + 1, updated_at = now()
		WHERE (b.amount_minor, b.rollover) IS DISTINCT FROM (excluded.amount_minor, excluded.rollover)`

type budgetRows struct {
	categories []*domain.ID
	owners     []*string
	amounts    []int64
	currencies []string
	rollovers  []string
}

func (r *budgetRows) add(category *domain.ID, owner *string, amount int64, currency string, rollover app.Rollover) {
	r.categories, r.owners = append(r.categories, category), append(r.owners, owner)
	r.amounts, r.currencies, r.rollovers = append(r.amounts, amount), append(r.currencies, currency), append(r.rollovers, string(rollover))
}

// ReplaceBudgets는 볼 수 있는 예산 가운데 보내지 않은 것을 지우고 나머지를 저장한다. 트랜잭션 안에서 부른다.
// 여행 예산이면 trips의 두 칸도 바꾼다. 휴지통에 있는 여행이면 ErrNotFound이다.
func (r Repository) ReplaceBudgets(ctx context.Context, userSub string, in app.BudgetReplace) error {
	if _, ok := r.DB(ctx).(pgx.Tx); !ok {
		return errors.New("budget replacement requires a transaction")
	}
	kind, months := app.BudgetTrip, []*string{nil}
	if in.TripID == nil {
		kind, months = app.BudgetMonthly, nil
		for _, month := range in.Months() {
			months = append(months, (*string)(&month))
		}
	}
	var rows budgetRows
	totals := map[string]*int64{}
	for _, budget := range in.Budgets {
		rollover := app.RolloverNone
		if budget.Rollover != nil {
			rollover = *budget.Rollover
		}
		rows.add(budget.CategoryID, budget.OwnerSub, budget.Amount.Minor, budget.Amount.Currency, rollover)
		if budget.CategoryID == nil && budget.OwnerSub == nil {
			totals[budget.Amount.Currency] = &budget.Amount.Minor
		}
	}
	batch := &pgx.Batch{}
	var trip domain.ID
	if in.TripID != nil {
		// 여행을 먼저 잠가 여행 수정과 순서를 맞춘다.
		batch.Queue("SELECT id FROM trips WHERE id = $1 AND deleted_at IS NULL FOR UPDATE", in.TripID).
			QueryRow(func(row pgx.Row) error { return row.Scan(&trip) })
	}
	batch.Queue(`DELETE FROM budgets b WHERE b.kind = $2 AND b.trip_id IS NOT DISTINCT FROM $4::uuid
			AND ($4::uuid IS NOT NULL OR b.month = ANY($3::text[]::date[])) AND `+kit.VisibleClause("b", 1)+`
			AND NOT EXISTS (SELECT 1 FROM unnest($5::uuid[], $6::text[], $7::text[]) AS i(category_id, owner_sub, currency)
				WHERE i.category_id IS NOT DISTINCT FROM b.category_id AND i.owner_sub IS NOT DISTINCT FROM b.owner_sub AND i.currency = b.currency)`,
		userSub, string(kind), months, in.TripID, rows.categories, rows.owners, rows.currencies)
	batch.Queue(saveBudgetsSQL, string(kind), months, in.TripID, rows.categories, rows.owners, rows.amounts, rows.currencies, rows.rollovers)
	if in.TripID != nil {
		batch.Queue(`UPDATE trips SET budget_jpy = $2, budget_krw = $3, updated_by = $4, updated_at = now(), version = version + 1
			WHERE id = $1 AND (budget_jpy, budget_krw) IS DISTINCT FROM ($2::bigint, $3::bigint)`, in.TripID, totals["JPY"], totals["KRW"], userSub)
	}
	return r.send(ctx, batch)
}

func (r Repository) SetTripTotals(ctx context.Context, _ string, tripID domain.ID, budgetJPY, budgetKRW *int64) error {
	return SyncTripBudgetsFromTrip(ctx, r.DB(ctx), tripID, budgetJPY, budgetKRW)
}

// SyncTripBudgetsFromTrip은 여행의 두 예산 칸을 budgets의 전체 예산에 반영한다. nil이나 0이면 그 통화의 전체 예산을 지운다.
// 여행을 만들거나 고치는 트랜잭션에서 부른다. 분류별 예산, 개인 예산, 다른 통화의 전체 예산은 그대로 둔다.
func SyncTripBudgetsFromTrip(ctx context.Context, db kit.Queryer, tripID domain.ID, budgetJPY, budgetKRW *int64) error {
	var rows budgetRows
	for _, total := range []struct {
		currency string
		minor    *int64
	}{{"JPY", budgetJPY}, {"KRW", budgetKRW}} {
		if total.minor != nil && *total.minor != 0 {
			rows.add(nil, nil, *total.minor, total.currency, app.RolloverNone)
		}
	}
	batch := &pgx.Batch{}
	batch.Queue(`DELETE FROM budgets WHERE kind = 'trip' AND trip_id = $1 AND category_id IS NULL AND owner_sub IS NULL
		AND currency IN ('JPY', 'KRW') AND NOT (currency = ANY($2::text[]))`, tripID, append([]string{}, rows.currencies...))
	batch.Queue(saveBudgetsSQL, string(app.BudgetTrip), []*string{nil}, tripID, rows.categories, rows.owners, rows.amounts, rows.currencies, rows.rollovers)
	return kit.DatabaseError(db.SendBatch(ctx, batch).Close())
}
