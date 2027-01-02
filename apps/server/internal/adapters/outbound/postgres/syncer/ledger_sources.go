package syncer

import (
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	pgledger "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/syncer"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
)

// householdID는 한 행뿐인 가구 설정의 ID이다.
const householdID = "1"

// ledgerSource는 가계부 목록과 같은 열과 조건으로 읽는다. 하위 조회의 공개 범위 조건도 그 열에 들어 있다.
func ledgerSource[T any](s pgledger.SyncSource[T], identify func(T) (id string, version int)) source {
	return source{from: s.From, alive: s.Alive, key: s.Key, keyType: s.KeyType, scoped: s.Scoped, columns: s.Columns, scan: scanWith(s.Scan, identify)}
}

func scanWith[T any](scan func(pgx.Row) (T, error), identify func(T) (id string, version int)) func(pgx.Row) (string, app.Item, error) {
	return func(row pgx.Row) (string, app.Item, error) {
		value, err := scan(row)
		if err != nil {
			return "", app.Item{}, err
		}
		id, version := identify(value)
		return id, app.Item{Version: version, Data: value}, nil
	}
}

// goalSource의 적립 목표는 두 사람이 함께 보므로 표에 visible_to가 없다. 연결한 계정을 볼 수 있는지 확인하는 열에 조회하는 사람이
// 필요해서, 모두에게 보이는 빈 visible_to를 붙여 공개 범위가 있는 표와 같은 방법으로 읽는다.
var goalSource = func() source {
	s := ledgerSource(pgledger.GoalSync, func(v ledger.SavingsGoal) (string, int) { return v.ID.String(), v.Version })
	s.from = "(SELECT g.*,NULL::text AS visible_to FROM savings_goals g) r"
	return s
}()

// budgetColumns의 마지막 두 열은 이월을 계산할 최근 12개월의 같은 예산과 지출이다. 이월하지 않는 예산이면 NULL이다.
// 지출로 세는 조건은 예산 목록(postgres/ledger/budgets.go)과 같고, $2는 조회하는 사람이다.
var budgetColumns = prefixed("id,kind,month::text,trip_id,category_id,owner_sub,amount_minor,currency,rollover,version") + `,
	CASE WHEN r.kind='monthly' AND r.rollover<>'none' THEN
		(SELECT jsonb_agg(jsonb_build_object('month',h.month,'minor',h.amount_minor,'currency',h.currency,'rollover',h.rollover))
			FROM budgets h WHERE h.kind='monthly' AND h.category_id IS NOT DISTINCT FROM r.category_id AND h.owner_sub IS NOT DISTINCT FROM r.owner_sub
				AND h.month<r.month AND h.month>=r.month-interval '12 months' AND ` + kit.VisibleClause("h", 2) + `) END,
	CASE WHEN r.kind='monthly' AND r.rollover<>'none' THEN
		(WITH spent AS MATERIALIZED (` + monthlySpending + `)
		SELECT jsonb_agg(jsonb_build_object('month',m.month,'minor',m.minor)) FROM (
			SELECT s.month,sum(s.minor)::bigint AS minor FROM spent s
			WHERE s.month<r.month AND s.month>=r.month-interval '12 months' AND (r.category_id IS NULL OR r.category_id IN (s.category_id,s.parent_id))
				AND (r.owner_sub IS NULL OR s.owner=r.owner_sub)
			GROUP BY s.month) m) END`

// monthlySpending은 달, 분류, 개인 지출의 주인별 지출이다. 예산의 열을 쓰지 않으므로 예산이 많아도 한 번만 계산한다.
// 예산의 달은 월 시작일부터 시작한다.
var monthlySpending = `SELECT date_trunc('month',(x.booked_on-d.shift)::timestamp)::date AS month,p.category_id,c.parent_id,
		CASE WHEN x.scope='personal' THEN coalesce(x.beneficiary_sub,x.created_by) END AS owner,sum(p.base_minor_jpy) AS minor
	FROM (SELECT (SELECT month_start_day-1 FROM household_settings) AS shift,(min(b.month)-interval '12 months')::date AS first,max(b.month) AS last
		FROM budgets b WHERE b.kind='monthly' AND b.rollover<>'none' AND ` + kit.VisibleClause("b", 2) + `) d
	INNER JOIN ledger_transactions x ON x.booked_on>=d.first+d.shift AND x.booked_on<d.last+d.shift
	INNER JOIN ledger_splits p ON p.transaction_id=x.id INNER JOIN ledger_categories c ON c.id=p.category_id
	WHERE x.type IN ('expense','refund') AND x.status<>'voided' AND x.deleted_at IS NULL AND ` + kit.VisibleClause("x", 2) + `
	GROUP BY 1,2,3,4`

// pastBudgetJSON과 pastSpendingJSON은 budgetColumns의 마지막 두 열이다.
type pastBudgetJSON struct {
	Month    domain.Date     `json:"month"`
	Minor    int64           `json:"minor"`
	Currency string          `json:"currency"`
	Rollover ledger.Rollover `json:"rollover"`
}

type pastSpendingJSON struct {
	Month domain.Date `json:"month"`
	Minor int64       `json:"minor"`
}

// scanBudget은 저장된 열이 아닌 이월 금액을 예산 목록과 같은 함수로 계산한다.
func scanBudget(row pgx.Row) (string, app.Item, error) {
	var v ledger.Budget
	var budgets, spending []byte
	if err := row.Scan(&v.ID, &v.Kind, &v.Month, &v.TripID, &v.CategoryID, &v.OwnerSub, &v.Amount.Minor, &v.Amount.Currency, &v.Rollover, &v.Version,
		&budgets, &spending); err != nil {
		return "", app.Item{}, err
	}
	var err error
	v.CarriedMinor, err = carried(v, budgets, spending)
	return v.ID.String(), app.Item{Version: v.Version, Data: v}, err
}

func carried(budget ledger.Budget, budgets, spending []byte) (int64, error) {
	if budgets == nil {
		return 0, nil
	}
	var pastBudgets []pastBudgetJSON
	if err := json.Unmarshal(budgets, &pastBudgets); err != nil {
		return 0, fmt.Errorf("past budgets: %w", err)
	}
	var pastSpending []pastSpendingJSON
	if spending != nil {
		if err := json.Unmarshal(spending, &pastSpending); err != nil {
			return 0, fmt.Errorf("past spending: %w", err)
		}
	}
	history := make([]ledger.Budget, len(pastBudgets))
	for i, past := range pastBudgets {
		history[i] = ledger.Budget{Kind: budget.Kind, Month: &past.Month, CategoryID: budget.CategoryID, OwnerSub: budget.OwnerSub,
			Amount: money.Money{Minor: past.Minor, Currency: past.Currency}, Rollover: past.Rollover}
	}
	// 지출은 SQL에서 이 예산의 분류와 주인으로 걸러 더했으므로 예산과 같은 분류, 같은 주인으로 넘긴다.
	spent := make([]ledger.BudgetSpending, len(pastSpending))
	for i, past := range pastSpending {
		spent[i] = ledger.BudgetSpending{Month: past.Month, SpentJPY: past.Minor}
		if budget.CategoryID != nil {
			spent[i].CategoryID = *budget.CategoryID
		}
		if budget.OwnerSub != nil {
			spent[i].PersonalSub = *budget.OwnerSub
		}
	}
	values := []ledger.Budget{budget}
	err := ledger.FillCarried(values, history, spent)
	return values[0].CarriedMinor, err
}
