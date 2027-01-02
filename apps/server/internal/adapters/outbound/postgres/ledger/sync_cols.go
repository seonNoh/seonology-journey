package ledger

import (
	"encoding/json"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
)

// SyncSource는 목록과 동기화가 함께 쓰는 읽기 정의이다. 행의 별칭은 항상 r이다.
// Scoped인 종류는 열 안의 하위 조회도 사람을 확인하므로, 조회하는 사람의 식별자를 반드시 $2로 넘긴다.
type SyncSource[T any] struct {
	From    string
	Alive   string
	Key     string
	KeyType string
	Scoped  bool
	Columns string
	Scan    func(pgx.Row) (T, error)
}

var (
	SettingsSync = SyncSource[app.HouseholdSettings]{From: "household_settings r", Alive: "true", Key: "r.id", KeyType: "smallint",
		Columns: settingsColumns, Scan: ScanSettings}
	AccountSync = SyncSource[app.Account]{From: "ledger_accounts r", Alive: "true", Key: "r.id", KeyType: "uuid", Scoped: true,
		Columns: accountColumns, Scan: ScanAccount}
	CategorySync = SyncSource[app.Category]{From: "ledger_categories r", Alive: "true", Key: "r.id", KeyType: "uuid",
		Columns: categoryColumns, Scan: ScanCategory}
	MerchantSync = SyncSource[app.Merchant]{From: "merchants r", Alive: "true", Key: "r.id", KeyType: "uuid",
		Columns: merchantColumns, Scan: ScanMerchant}
	RuleSync = SyncSource[app.CategoryRule]{From: "category_rules r", Alive: "true", Key: "r.id", KeyType: "uuid",
		Columns: ruleColumns, Scan: ScanRule}
	TransactionSync = SyncSource[app.Transaction]{From: "ledger_transactions r", Alive: "r.deleted_at IS NULL", Key: "r.id", KeyType: "uuid", Scoped: true,
		Columns: transactionColumns, Scan: ScanTransaction}
)

// viewerParam은 열 안에서 조회하는 사람을 확인하는 자리이다.
const viewerParam = 2

// settingsColumns의 반반 분담은 사람 수로 계산한다. 설정을 저장하기 전에도 화면이 두 사람의 식별자를 알 수 있다.
const settingsColumns = `r.base_currency,r.month_start_day,r.share_mode,
	CASE WHEN r.share_mode='equal' OR r.share_bps='{}'::jsonb
		THEN (SELECT coalesce(jsonb_object_agg(u.sub, 10000/(SELECT count(*) FROM users)),'{}'::jsonb) FROM users u)
		ELSE r.share_bps END,
	r.income_gross,
	CASE WHEN r.home_geom IS NOT NULL THEN jsonb_build_object('lat',ST_Y(r.home_geom::geometry),'lng',ST_X(r.home_geom::geometry)) END,
	r.updated_by,r.version`

func ScanSettings(row pgx.Row) (app.HouseholdSettings, error) {
	var v app.HouseholdSettings
	var bps, home []byte
	if err := row.Scan(&v.BaseCurrency, &v.MonthStartDay, &v.ShareMode, &bps, &v.IncomeGross, &home, &v.UpdatedBy, &v.Version); err != nil {
		return v, kit.DatabaseError(err)
	}
	if err := json.Unmarshal(bps, &v.ShareBps); err != nil || home == nil {
		return v, err
	}
	return v, json.Unmarshal(home, &v.Home)
}

// accountBalance는 상대의 비공개 거래도 더한다. 빼면 두 사람에게 다른 잔액이 보인다. 휴지통과 취소된 거래는 뺀다.
const accountBalance = `(SELECT coalesce(sum(e.amount_minor),0)::bigint FROM ledger_entries e
	INNER JOIN ledger_transactions t ON t.id=e.transaction_id
	WHERE e.account_id=r.id AND t.deleted_at IS NULL AND t.status<>'voided')`

// ownAccount가 거짓이면 잔액만 공개한 상대의 계정이다. 이름, 종류, 통화, 잔액만 보여 준다.
const ownAccount = "(r.visibility<>'balance_only' OR r.owner_sub=$2)"

var accountColumns = `r.id,r.name,r.kind,r.currency,r.owner_sub,r.visibility,r.in_net_worth,
	CASE WHEN ` + ownAccount + ` THEN r.issuer END,
	CASE WHEN ` + ownAccount + ` THEN r.mask END,
	CASE WHEN ` + ownAccount + ` THEN r.closing_day END,
	CASE WHEN ` + ownAccount + ` THEN r.payment_day END,
	CASE WHEN ` + ownAccount + ` THEN r.payment_month_offset ELSE 1 END,
	(SELECT p.id FROM ledger_accounts p WHERE p.id=r.settle_account_id AND ` + ownAccount + ` AND ` + kit.VisibleClause("p", viewerParam) + `),
	CASE WHEN ` + ownAccount + ` THEN r.fx_fee_bps ELSE 0 END,
	CASE WHEN ` + ownAccount + ` THEN trim_scale(r.point_rate)::text END,
	r.sort_order,r.closed_at::text,` + accountBalance + `,(now() AT TIME ZONE 'Asia/Tokyo')::date::text,r.version`

func ScanAccount(row pgx.Row) (app.Account, error) {
	var v app.Account
	err := row.Scan(&v.ID, &v.Name, &v.Kind, &v.Currency, &v.OwnerSub, &v.Visibility, &v.InNetWorth, &v.Issuer, &v.Mask,
		&v.ClosingDay, &v.PaymentDay, &v.PaymentMonthOffset, &v.SettleAccountID, &v.FXFeeBps, &v.PointRate, &v.SortOrder, &v.ClosedAt,
		&v.BalanceMinor, &v.BalanceOn, &v.Version)
	return v, kit.DatabaseError(err)
}

const categoryColumns = "r.id,r.parent_id,r.code,r.name_ko,r.name_ja,r.flow,r.cost_type,r.icon,r.sort_order,r.archived_at,r.version"

func ScanCategory(row pgx.Row) (app.Category, error) {
	var v app.Category
	err := row.Scan(&v.ID, &v.ParentID, &v.Code, &v.NameKo, &v.NameJa, &v.Flow, &v.CostType, &v.Icon, &v.SortOrder, &v.ArchivedAt, &v.Version)
	return v, kit.DatabaseError(err)
}

const merchantColumns = `r.id,r.name,r.name_norm,r.name_ko,r.reg_no,r.phone_norm,r.country_code,r.place_id,r.default_category_id,r.default_scope,
	ARRAY(SELECT a.alias_norm FROM merchant_aliases a WHERE a.merchant_id=r.id ORDER BY a.alias_norm),r.version`

func ScanMerchant(row pgx.Row) (app.Merchant, error) {
	var v app.Merchant
	err := row.Scan(&v.ID, &v.Name, &v.NameNorm, &v.NameKo, &v.RegNo, &v.PhoneNorm, &v.CountryCode, &v.PlaceID, &v.DefaultCategoryID,
		&v.DefaultScope, &v.Aliases, &v.Version)
	return v, kit.DatabaseError(err)
}

const ruleColumns = "r.id,r.field,r.operator,r.value_norm,r.category_id,r.scope,r.priority,r.source,r.hits,r.enabled,r.version"

func ScanRule(row pgx.Row) (app.CategoryRule, error) {
	var v app.CategoryRule
	err := row.Scan(&v.ID, &v.Field, &v.Operator, &v.Value, &v.CategoryID, &v.Scope, &v.Priority, &v.Source, &v.Hits, &v.Enabled, &v.Version)
	return v, kit.DatabaseError(err)
}

// transactionColumns는 줄, 분담, 첨부를 하위 조회로 읽는다. 원래 거래, 영수증, 수집한 결제는 볼 수 있는 것만 넣는다.
// 상대가 공개하지 않은 카드의 할부는 있다는 것만 알리고 조건은 읽지 않는다.
var transactionColumns = `r.id,r.type,r.status,r.review_state,r.reviewer_sub,r.occurred_at,r.occurred_tz,r.booked_on::text,
	r.total_minor,r.currency,r.base_minor_jpy,r.merchant_id,
	coalesce((SELECT m.name FROM merchants m WHERE m.id=r.merchant_id),r.merchant_text),
	(SELECT m.name_ko FROM merchants m WHERE m.id=r.merchant_id),
	r.trip_id,r.day_id,r.card_id,r.place_id,r.visit_id,r.scope,r.beneficiary_sub,r.visibility,r.one_off,
	(SELECT o.id FROM ledger_transactions o WHERE o.id=r.refund_of AND ` + kit.VisibleClause("o", viewerParam) + `),
	r.recurring_id,r.recurring_on::text,r.statement_id,
	(SELECT CASE WHEN EXISTS (SELECT 1 FROM ledger_accounts p WHERE p.id=q.account_id AND ` + kit.VisibleClause("p", viewerParam) + `
			AND (p.visibility<>'balance_only' OR p.owner_sub=$2))
		THEN jsonb_build_object('count',q.count,'fee',q.fee_minor,'due',q.first_due) ELSE '{}'::jsonb END
		FROM installment_plans q WHERE q.purchase_transaction_id=r.id),
	r.tags,r.note,r.warranty_until::text,
	(SELECT coalesce(jsonb_agg(jsonb_build_object('id',e.id,'account',e.account_id,'minor',e.amount_minor,
		'original',e.original_minor,'original_currency',e.original_currency,'jpy',e.base_minor_jpy,
		'rate',trim_scale(e.fx_rate)::text,'date',e.fx_date,'source',e.fx_source,'state',e.amount_state) ORDER BY e.id),'[]'::jsonb)
		FROM ledger_entries e WHERE e.transaction_id=r.id),
	(SELECT coalesce(jsonb_agg(jsonb_build_object('id',s.id,'category',s.category_id,'minor',s.amount_minor,'currency',s.currency,
		'jpy',s.base_minor_jpy,'item',s.receipt_item_id,'memo',s.memo) ORDER BY s.sort_order,s.id),'[]'::jsonb)
		FROM ledger_splits s WHERE s.transaction_id=r.id),
	(SELECT coalesce(jsonb_agg(jsonb_build_object('user',h.user_sub,'bps',h.share_bps,'owed',h.owed_minor_jpy,
		'settled',h.settled_minor_jpy,'settlement',h.settlement_id) ORDER BY h.user_sub),'[]'::jsonb)
		FROM ledger_shares h WHERE h.transaction_id=r.id),
	ARRAY(SELECT c.id FROM receipts c WHERE c.transaction_id=r.id AND c.deleted_at IS NULL AND ` + kit.VisibleClause("c", viewerParam) + ` ORDER BY c.id),
	ARRAY(SELECT x.media_id FROM ledger_attachments x INNER JOIN media_items i ON i.id=x.media_id
		WHERE x.transaction_id=r.id AND i.deleted_at IS NULL ORDER BY x.media_id),
	ARRAY(SELECT c.id FROM ledger_captures c WHERE c.transaction_id=r.id AND ` + kit.VisibleClause("c", viewerParam) + ` ORDER BY c.id),
	r.created_by,r.version,r.created_at,r.updated_at,r.deleted_at`

type entryJSON struct {
	ID               domain.ID       `json:"id"`
	Account          domain.ID       `json:"account"`
	Minor            int64           `json:"minor"`
	Original         *int64          `json:"original"`
	OriginalCurrency *string         `json:"original_currency"`
	JPY              int64           `json:"jpy"`
	Rate             *string         `json:"rate"`
	Date             *domain.Date    `json:"date"`
	Source           *string         `json:"source"`
	State            app.AmountState `json:"state"`
}

type splitJSON struct {
	ID       domain.ID  `json:"id"`
	Category domain.ID  `json:"category"`
	Minor    int64      `json:"minor"`
	Currency string     `json:"currency"`
	JPY      int64      `json:"jpy"`
	Item     *domain.ID `json:"item"`
	Memo     *string    `json:"memo"`
}

type shareJSON struct {
	User       string     `json:"user"`
	Bps        int        `json:"bps"`
	Owed       int64      `json:"owed"`
	Settled    int64      `json:"settled"`
	Settlement *domain.ID `json:"settlement"`
}

type installmentJSON struct {
	Count int         `json:"count"`
	Fee   int64       `json:"fee"`
	Due   domain.Date `json:"due"`
}

func ScanTransaction(row pgx.Row) (app.Transaction, error) {
	var v app.Transaction
	var installment, entries, splits, shares []byte
	if err := row.Scan(&v.ID, &v.Type, &v.Status, &v.ReviewState, &v.ReviewerSub, &v.OccurredAt, &v.OccurredTZ, &v.BookedOn,
		&v.Total.Minor, &v.Total.Currency, &v.BaseJPY, &v.MerchantID, &v.MerchantName, &v.MerchantNameKo,
		&v.TripID, &v.DayID, &v.CardID, &v.PlaceID, &v.VisitID, &v.Scope, &v.BeneficiarySub, &v.Visibility, &v.OneOff,
		&v.RefundOf, &v.RecurringID, &v.RecurringOn, &v.StatementID, &installment, &v.Tags, &v.Note, &v.WarrantyUntil, &entries, &splits, &shares,
		&v.ReceiptIDs, &v.MediaIDs, &v.CaptureIDs, &v.CreatedBy, &v.Version, &v.CreatedAt, &v.UpdatedAt, &v.DeletedAt); err != nil {
		return v, kit.DatabaseError(err)
	}
	var err error
	if installment != nil {
		var plan *installmentJSON
		if err := json.Unmarshal(installment, &plan); err != nil {
			return v, err
		}
		switch {
		case plan == nil:
		case plan.Count == 0:
			v.HiddenInstallment = true
		default:
			v.Installment = &app.Installment{Count: plan.Count, FeeMinor: plan.Fee, FirstDue: plan.Due}
		}
	}
	if v.Entries, err = decodeRows(entries, func(e entryJSON) app.TransactionEntry {
		entry := app.TransactionEntry{ID: e.ID, AccountID: e.Account, AmountMinor: e.Minor, BaseJPY: e.JPY, FXRate: e.Rate, FXDate: e.Date,
			FXSource: e.Source, AmountState: e.State}
		if e.Original != nil && e.OriginalCurrency != nil {
			entry.Original = &money.Money{Minor: *e.Original, Currency: *e.OriginalCurrency}
		}
		return entry
	}); err != nil {
		return v, err
	}
	if v.Splits, err = decodeRows(splits, func(s splitJSON) app.TransactionSplit {
		return app.TransactionSplit{ID: s.ID, CategoryID: s.Category, Amount: money.Money{Minor: s.Minor, Currency: s.Currency}, BaseJPY: s.JPY,
			ReceiptItemID: s.Item, Memo: s.Memo}
	}); err != nil {
		return v, err
	}
	v.Shares, err = decodeRows(shares, func(s shareJSON) app.TransactionShare {
		return app.TransactionShare{UserSub: s.User, ShareBps: s.Bps, OwedJPY: s.Owed, SettledJPY: s.Settled, SettlementID: s.Settlement}
	})
	return v, err
}

func decodeRows[R, T any](raw []byte, convert func(R) T) ([]T, error) {
	var rows []R
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, err
	}
	values := make([]T, len(rows))
	for i, row := range rows {
		values[i] = convert(row)
	}
	return values, nil
}
