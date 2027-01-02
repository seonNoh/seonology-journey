package ledger

import (
	"encoding/json"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
)

// 6단계 자료의 읽기 정의이다. 목록과 동기화가 함께 쓴다. 공개 범위가 있는 표의 행 조건은 호출자가 넣는다.
//
// LastAmount, ExpectedMinor, SavedMinor처럼 다른 표에서 계산한 열은 그 표가 바뀌어도 변경 순번이 생기지 않는다.
// 값을 바꾼 쪽이 이 표의 version이나 updated_at을 함께 바꿔야 다른 기기가 새 값을 받는다.
var (
	RecurringSync = SyncSource[app.RecurringRule]{From: "recurring_rules r", Alive: "true", Key: "r.id", KeyType: "uuid", Scoped: true,
		Columns: recurringColumns, Scan: ScanRecurring}
	StatementSync = SyncSource[app.CardStatement]{From: "card_statements r", Alive: "true", Key: "r.id", KeyType: "uuid", Scoped: true,
		Columns: statementColumns, Scan: ScanStatement}
	CaptureSync = SyncSource[app.Capture]{From: "ledger_captures r", Alive: "true", Key: "r.id", KeyType: "uuid", Scoped: true,
		Columns: captureColumns, Scan: ScanCapture}
	CaptureRuleSync = SyncSource[app.CaptureRule]{From: "capture_rules r", Alive: "true", Key: "r.id", KeyType: "uuid",
		Columns: captureRuleColumns, Scan: ScanCaptureRule}
	GoalSync = SyncSource[app.SavingsGoal]{From: "savings_goals r", Alive: "true", Key: "r.id", KeyType: "uuid", Scoped: true,
		Columns: goalColumns, Scan: ScanGoal}
)

var recurringColumns = `r.id,r.name,r.type,r.rrule,r.timezone,r.account_id,
	(SELECT p.id FROM ledger_accounts p WHERE p.id=r.to_account_id AND ` + kit.VisibleClause("p", viewerParam) + `),
	r.category_id,r.merchant_id,r.amount_minor,r.currency,
	(SELECT jsonb_build_object('minor',t.total_minor,'currency',t.currency) FROM ledger_transactions t
		WHERE t.recurring_id=r.id AND t.status='posted' AND t.deleted_at IS NULL AND ` + kit.VisibleClause("t", viewerParam) + `
		ORDER BY t.booked_on DESC,t.id DESC LIMIT 1),
	r.tolerance_bps,r.holiday_shift,r.scope,r.auto_post,r.next_on::text,r.ended_on::text,r.created_by,r.version`

type moneyJSON struct {
	Minor    int64  `json:"minor"`
	Currency string `json:"currency"`
}

func ScanRecurring(row pgx.Row) (app.RecurringRule, error) {
	var v app.RecurringRule
	var last []byte
	if err := row.Scan(&v.ID, &v.Name, &v.Type, &v.RRule, &v.Timezone, &v.AccountID, &v.ToAccountID, &v.CategoryID, &v.MerchantID,
		&v.Amount.Minor, &v.Amount.Currency, &last, &v.ToleranceBps, &v.HolidayShift, &v.Scope, &v.AutoPost, &v.NextOn, &v.EndedOn,
		&v.CreatedBy, &v.Version); err != nil || last == nil {
		return v, kit.DatabaseError(err)
	}
	var amount *moneyJSON
	if err := json.Unmarshal(last, &amount); err != nil || amount == nil {
		return v, err
	}
	v.LastAmount = &money.Money{Minor: amount.Minor, Currency: amount.Currency}
	return v, nil
}

// statementExpected는 연결된 카드 줄에서 할부로 산 거래를 빼고 이번에 나갈 할부 회차를 더한 금액이다.
// 수수료 거래를 이미 만든 회차의 수수료는 카드 줄에 들어 있다. 계정의 잔액처럼 상대의 비공개 거래도 더한다.
const statementExpected = `((SELECT coalesce(-sum(e.amount_minor),0) FROM ledger_entries e INNER JOIN ledger_transactions t ON t.id=e.transaction_id
		WHERE e.statement_id=r.id AND t.deleted_at IS NULL AND t.status<>'voided'
			AND NOT EXISTS (SELECT 1 FROM installment_plans q WHERE q.purchase_transaction_id=t.id))
	+(SELECT coalesce(sum(h.principal_minor+CASE WHEN h.fee_transaction_id IS NULL THEN h.fee_minor ELSE 0 END),0)
		FROM installment_charges h INNER JOIN installment_plans q ON q.id=h.plan_id INNER JOIN ledger_transactions t ON t.id=q.purchase_transaction_id
		WHERE h.statement_id=r.id AND t.deleted_at IS NULL AND t.status<>'voided'))::bigint`

var statementColumns = `r.id,r.account_id,r.period_end::text,r.due_on::text,` + statementExpected + `,r.billed_minor,r.state,
	(SELECT p.id FROM ledger_transactions p WHERE p.id=r.payment_transaction_id AND p.deleted_at IS NULL AND ` + kit.VisibleClause("p", viewerParam) + `),
	r.version`

func ScanStatement(row pgx.Row) (app.CardStatement, error) {
	var v app.CardStatement
	err := row.Scan(&v.ID, &v.AccountID, &v.PeriodEnd, &v.DueOn, &v.ExpectedMinor, &v.BilledMinor, &v.State, &v.PaymentTransactionID, &v.Version)
	return v, kit.DatabaseError(err)
}

// stationColumn은 parsed에서 역의 번호만 꺼내고 이름을 붙인다. parsed의 나머지 값은 보내지 않는다.
func stationColumn(key string) string {
	code := "r.parsed->'" + key + "'"
	return `CASE WHEN jsonb_typeof(` + code + `)='object' THEN jsonb_build_object('region',` + code + `->'region','line',` + code + `->'line','station',` + code + `->'station',
		'name',(SELECT s.name FROM transit_station_codes s WHERE s.region=(` + code + `->>'region')::int AND s.line=(` + code + `->>'line')::int
			AND s.station=(` + code + `->>'station')::int)) END`
}

// captureColumns에는 raw_enc, raw_key_id, raw_expires_at, dedup_key, parsed를 넣지 않는다.
var captureColumns = `r.id,r.source,r.kind,r.state,r.owner_sub,
	(SELECT p.id FROM ledger_accounts p WHERE p.id=r.account_id AND ` + kit.VisibleClause("p", viewerParam) + `),
	r.amount_minor,r.currency,r.merchant_text,r.occurred_at,r.occurred_on::text,r.occurred_tz,r.card_last4,
	` + stationColumn("from") + `,` + stationColumn("to") + `,
	(SELECT t.id FROM ledger_transactions t WHERE t.id=r.transaction_id AND t.deleted_at IS NULL AND ` + kit.VisibleClause("t", viewerParam) + `),
	r.created_at,r.version`

type stationJSON struct {
	app.TransitCode
	Name *string `json:"name"`
}

func scanStation(raw []byte) (*app.TransitStation, error) {
	var station *stationJSON
	if raw == nil {
		return nil, nil
	}
	if err := json.Unmarshal(raw, &station); err != nil || station == nil {
		return nil, err
	}
	return &app.TransitStation{TransitCode: station.TransitCode, Name: station.Name}, nil
}

func ScanCapture(row pgx.Row) (app.Capture, error) {
	var v app.Capture
	var minor *int64
	var currency *string
	var from, to []byte
	if err := row.Scan(&v.ID, &v.Source, &v.Kind, &v.State, &v.OwnerSub, &v.AccountID, &minor, &currency, &v.MerchantText, &v.OccurredAt,
		&v.OccurredOn, &v.OccurredTZ, &v.CardLast4, &from, &to, &v.TransactionID, &v.CreatedAt, &v.Version); err != nil {
		return v, kit.DatabaseError(err)
	}
	if minor != nil && currency != nil {
		v.Amount = &money.Money{Minor: *minor, Currency: *currency}
	}
	var err error
	if v.FromStation, err = scanStation(from); err != nil {
		return v, err
	}
	v.ToStation, err = scanStation(to)
	return v, err
}

const captureRuleColumns = "r.id,r.package_name,r.issuer,r.spec,r.enabled,r.version"

func ScanCaptureRule(row pgx.Row) (app.CaptureRule, error) {
	var v app.CaptureRule
	err := row.Scan(&v.ID, &v.PackageName, &v.Issuer, &v.Spec, &v.Enabled, &v.Version)
	return v, kit.DatabaseError(err)
}

const goalSaved = "(SELECT coalesce(sum(n.amount_minor),0)::bigint FROM goal_entries n WHERE n.goal_id=r.id)"

// goalNeeded는 남은 금액을 기한이 있는 달까지의 달 수로 나누고 올린 값이다. 이번 달이 기한이면 남은 금액 전부이다.
const goalNeeded = `CASE WHEN r.closed_at IS NULL AND r.due_on>=(now() AT TIME ZONE 'Asia/Tokyo')::date THEN
		ceil(greatest(r.target_minor-` + goalSaved + `,0)::numeric/greatest(1,
			(extract(year FROM r.due_on)-extract(year FROM now() AT TIME ZONE 'Asia/Tokyo'))*12
			+extract(month FROM r.due_on)-extract(month FROM now() AT TIME ZONE 'Asia/Tokyo')))::bigint END`

var goalColumns = `r.id,r.name,r.target_minor,r.currency,r.due_on::text,r.trip_id,
	(SELECT p.id FROM ledger_accounts p WHERE p.id=r.account_id AND ` + kit.VisibleClause("p", viewerParam) + `),
	r.monthly_minor,` + goalSaved + `,` + goalNeeded + `,r.closed_at,r.version`

func ScanGoal(row pgx.Row) (app.SavingsGoal, error) {
	var v app.SavingsGoal
	err := row.Scan(&v.ID, &v.Name, &v.Target.Minor, &v.Target.Currency, &v.DueOn, &v.TripID, &v.AccountID, &v.MonthlyMinor, &v.SavedMinor,
		&v.NeededMonthlyMinor, &v.ClosedAt, &v.Version)
	return v, kit.DatabaseError(err)
}
