package ledger

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// Expenses는 기존 /expenses의 요청을 새 가계부로 처리한다.
//
// 거래일의 환율이 없는 원화 지출은 Legacy(expenses 표)에 저장하고 목록에 합쳐 보여 준다. fx.fetch가 환율을 받은 뒤 옮긴다.
// 옮긴 지출의 식별자는 legacy_expense_id이므로 옮기기 전후에 같은 식별자로 조회된다.
type Expenses struct {
	Repository
	Ledger *app.Service
	Legacy ports.ExpenseRepository
}

var _ application.ExpenseLedger = Expenses{}

const (
	legacyIssuer = "journey-v3" // journey_backfill_expenses가 만든 계정
	legacyLock   = int64(0x4a4c4547414359)
	rateMaxAge   = 7 * 24 * time.Hour
	otherExpense = "etc"
	otherCode    = "misc"
	cardMethod   = "card"
)

// 0013_backfill.sql의 CASE와 같은 대응이다.
var (
	expenseCodes = map[string]string{"meal": "food.eatout", "transport": "travel.transport", "lodging": "travel.lodging", "shopping": "souvenir"}
	expenseKinds = map[string]app.AccountKind{"cash": app.AccountCash, "ic": app.AccountTransitCard}
	accountNames = map[app.AccountKind]string{app.AccountCash: "옛 현금", app.AccountTransitCard: "옛 교통카드", app.AccountCreditCard: "옛 카드"}
)

func expenseCode(category string) string {
	if code, ok := expenseCodes[category]; ok {
		return code
	}
	return otherCode
}

func expenseCategory(code string) string {
	for category, known := range expenseCodes {
		if known == code {
			return category
		}
	}
	return otherExpense
}

func expenseKind(method string) app.AccountKind {
	if kind, ok := expenseKinds[method]; ok {
		return kind
	}
	return app.AccountCreditCard
}

func expenseMethod(kind app.AccountKind) string {
	for method, known := range expenseKinds {
		if known == kind {
			return method
		}
	}
	return cardMethod
}

// domain.Amount는 통화와 관계없이 항상 100배이고 money.Money는 통화의 최소 단위이다.
// 두 형식은 아래 두 함수에서만 바꾼다. /expenses의 통화는 소수가 없는 엔과 원뿐이다.

func expenseAmount(value money.Money) domain.Amount { return domain.Amount(value.Minor * 100) }

// expenseMoney는 소수를 반올림한다. PostgreSQL의 round처럼 0에서 먼 쪽으로 올린다.
func expenseMoney(amount domain.Amount, currency domain.Currency) money.Money {
	half := domain.Amount(50)
	if amount < 0 {
		half = -half
	}
	return money.Money{Minor: int64((amount + half) / 100), Currency: string(currency)}
}

// expenseRow는 보여 줄 지출과 고칠 때 필요한 거래의 상태이다. tx가 nil이면 아직 expenses에 있는 지출이다.
type expenseRow struct {
	domain.Expense
	shown     money.Money
	tx        *domain.ID
	media     []domain.ID
	splits    int
	legacy    bool // 가장 많이 낸 계정이 옛 지출용 계정이다
	converted bool // 엔과 원이 아닌 통화라서 엔 환산액을 보여 준다
	refund    bool
}

func scanExpense(row pgx.Row) (expenseRow, error) {
	var v expenseRow
	var category, method string
	err := row.Scan(&v.tx, &v.ID, &v.TripID, &v.DayID, &v.CardID, &v.media, &category, &v.splits, &method, &v.legacy, &v.MerchantName,
		&v.shown.Minor, &v.shown.Currency, &v.converted, &v.refund, &v.SpentAt, &v.Notes, &v.CreatedBy, &v.Version)
	if err != nil {
		return v, kit.DatabaseError(err)
	}
	v.Category, v.PaymentMethod = category, method
	if v.tx != nil {
		v.Category, v.PaymentMethod = expenseCategory(category), expenseMethod(app.AccountKind(method))
	}
	if len(v.media) > 0 {
		v.ReceiptMediaID = &v.media[0]
	}
	v.Amount, v.Currency = expenseAmount(v.shown), domain.Currency(v.shown.Currency)
	return v, nil
}

// expenseSQL은 두 표의 지출을 같은 열로 읽는다. $1은 조회하는 사람이다.
// 옮긴 지출은 거래가 비공개이거나 휴지통에 있어도 expenses 쪽에서 다시 나오지 않아야 하므로, 옮겼는지는 공개 범위와 관계없이 확인한다.
func expenseSQL(ledgerWhere, legacyWhere string) string {
	return `SELECT r.id AS tx,coalesce(r.legacy_expense_id,r.id) AS id,r.trip_id,r.day_id,r.card_id,
		ARRAY(SELECT x.media_id FROM ledger_attachments x INNER JOIN media_items i ON i.id=x.media_id
			WHERE x.transaction_id=r.id AND i.deleted_at IS NULL ORDER BY x.media_id) AS media,
		coalesce((SELECT g.code FROM ledger_splits s INNER JOIN ledger_categories g ON g.id=s.category_id
			WHERE s.transaction_id=r.id ORDER BY abs(s.base_minor_jpy) DESC,s.sort_order,s.id LIMIT 1),'') AS category,
		(SELECT count(*) FROM ledger_splits s WHERE s.transaction_id=r.id) AS splits,
		coalesce(p.kind,'') AS method,coalesce(p.issuer='` + legacyIssuer + `',false) AS legacy,
		coalesce((SELECT m.name FROM merchants m WHERE m.id=r.merchant_id),r.merchant_text,'') AS merchant,
		CASE WHEN r.type='refund' THEN -1 ELSE 1 END * CASE WHEN r.currency IN ('JPY','KRW') THEN r.total_minor ELSE r.base_minor_jpy END AS minor,
		CASE WHEN r.currency='KRW' THEN 'KRW' ELSE 'JPY' END AS currency,r.currency NOT IN ('JPY','KRW') AS converted,r.type='refund' AS refund,
		r.occurred_at AS spent_at,r.note AS notes,r.created_by,r.version
	FROM ledger_transactions r LEFT JOIN LATERAL (SELECT a.kind,a.issuer FROM ledger_entries e
			INNER JOIN ledger_accounts a ON a.id=e.account_id AND ` + kit.VisibleClause("a", 1) + `
			WHERE e.transaction_id=r.id ORDER BY abs(e.base_minor_jpy) DESC,e.id LIMIT 1) p ON true
	WHERE ` + ledgerWhere + ` AND r.deleted_at IS NULL AND r.status<>'voided' AND r.type IN ('expense','refund') AND ` + kit.VisibleClause("r", 1) + `
		AND EXISTS (SELECT 1 FROM trips v WHERE v.id=r.trip_id AND v.deleted_at IS NULL)
	UNION ALL
	SELECT NULL::uuid,o.id,o.trip_id,o.day_id,o.card_id,array_remove(ARRAY[o.receipt_media_id],NULL),o.category,1,o.payment_method,false,o.merchant_name,
		round(o.amount)::bigint,o.currency,false,false,o.spent_at,o.notes,o.created_by,o.version
	FROM expenses o
	WHERE ` + legacyWhere + ` AND EXISTS (SELECT 1 FROM trips v WHERE v.id=o.trip_id AND v.deleted_at IS NULL)
		AND NOT EXISTS (SELECT 1 FROM ledger_transactions moved WHERE moved.legacy_expense_id=o.id)`
}

var (
	expenseOneSQL    = expenseSQL("(r.legacy_expense_id=$2 OR r.id=$2)", "o.id=$2")
	expenseTripSQL   = expenseSQL("r.trip_id=$2", "o.trip_id=$2")
	expenseTotalsSQL = `SELECT coalesce(sum(w.minor) FILTER (WHERE w.currency='JPY'),0)::bigint,
		coalesce(sum(w.minor) FILTER (WHERE w.currency='KRW'),0)::bigint FROM (` + expenseTripSQL + `) w`
	expensePageSQL = `SELECT w.* FROM (` + expenseTripSQL + `) w
		WHERE $4::uuid IS NULL OR (w.spent_at,w.id)<($3::timestamptz,$4::uuid) ORDER BY w.spent_at DESC,w.id DESC LIMIT $5`
)

func (r Expenses) List(ctx context.Context, userSub string, tripID domain.ID, page ports.PageRequest) (ports.Page[domain.Expense], ports.ExpenseTotals, error) {
	var totals ports.ExpenseTotals
	limit, cursor, err := kit.CursorParams[kit.TimeCursor](page)
	if err != nil {
		return ports.Page[domain.Expense]{}, totals, err
	}
	args := []any{userSub, tripID, nil, nil, limit + 1}
	if cursor != nil {
		args[2], args[3] = cursor.Time(), cursor.ID
	}
	batch := new(pgx.Batch)
	batch.Queue(expenseTotalsSQL, userSub, tripID)
	batch.Queue(expensePageSQL, args...)
	results := r.DB(ctx).SendBatch(ctx, batch)
	defer func() { _ = results.Close() }()
	jpy, krw := money.Money{Currency: "JPY"}, money.Money{Currency: "KRW"}
	if err := results.QueryRow().Scan(&jpy.Minor, &krw.Minor); err != nil {
		return ports.Page[domain.Expense]{}, totals, kit.DatabaseError(err)
	}
	totals.JPY, totals.KRW = expenseAmount(jpy), expenseAmount(krw)
	rows, err := results.Query()
	items, err := collect(rows, err, func(row pgx.Row) (domain.Expense, error) {
		value, err := scanExpense(row)
		return value.Expense, err
	})
	if err != nil {
		return ports.Page[domain.Expense]{}, totals, err
	}
	result, err := kit.MakeCursorPage(items, limit, func(value domain.Expense) kit.TimeCursor { return kit.NewTimeCursor(value.SpentAt, value.ID) })
	return result, totals, err
}

func (r Expenses) find(ctx context.Context, userSub string, id domain.ID) (expenseRow, error) {
	return scanExpense(r.DB(ctx).QueryRow(ctx, expenseOneSQL, userSub, id))
}

func (r Expenses) Get(ctx context.Context, userSub string, id domain.ID) (domain.Expense, error) {
	value, err := r.find(ctx, userSub, id)
	return value.Expense, err
}

func (r Expenses) Create(ctx context.Context, userSub string, value domain.Expense, timezone string) (domain.Expense, error) {
	total := expenseMoney(value.Amount, value.Currency)
	value.Amount = expenseAmount(total)
	ready, err := r.hasRate(ctx, value, timezone)
	if err != nil {
		return value, err
	}
	if !ready {
		return value, r.Legacy.Create(ctx, value)
	}
	shared, scope, review := app.VisibilityShared, app.ScopeShared, app.ReviewConfirmed
	if value.Category == "shopping" { // 옛 분류의 「쇼핑」은 기념품이 아닐 수 있다.
		review = app.ReviewNeeded
	}
	in := app.TransactionInput{ID: value.ID, Type: app.TypeExpense, ReviewState: &review, OccurredAt: value.SpentAt, OccurredTZ: timezone, Total: total,
		MerchantName: &value.MerchantName, TripID: &value.TripID, DayID: value.DayID, CardID: value.CardID, Scope: &scope, Visibility: &shared, Note: value.Notes}
	if value.ReceiptMediaID != nil {
		in.MediaIDs = []domain.ID{*value.ReceiptMediaID}
	}
	var saved domain.Expense
	err = r.Ledger.Tx.WithinTx(ctx, func(ctx context.Context) error {
		account, err := r.legacyAccount(ctx, expenseKind(value.PaymentMethod), total.Currency)
		if err != nil {
			return err
		}
		category, err := r.category(ctx, userSub, value.Category)
		if err != nil {
			return err
		}
		in.AccountID, in.CategoryID = &account, &category
		if _, err := r.Ledger.Create(ctx, userSub, in); err != nil {
			return err
		}
		saved, err = r.Get(ctx, userSub, value.ID)
		return err
	})
	return saved, err
}

// hasRate는 거래일 이전 7일 안의 환율이 있는지 확인한다. 더 오래된 환율로 저장하면 나중에 바로잡히지 않으므로 없는 것으로 본다.
// 열린 트랜잭션이 없을 때만 외부에서 환율을 받는다.
func (r Expenses) hasRate(ctx context.Context, value domain.Expense, timezone string) (bool, error) {
	if value.Currency == domain.CurrencyJPY {
		return true, nil
	}
	location, err := time.LoadLocation(timezone)
	if err != nil {
		return false, fmt.Errorf("%w: 시간대", domain.ErrValidation)
	}
	on, currency := domain.Date(value.SpentAt.In(location).Format(time.DateOnly)), string(value.Currency)
	if !on.Valid() {
		return false, fmt.Errorf("%w: 날짜", domain.ErrValidation)
	}
	if !r.inTx(ctx) {
		if err := r.Ledger.PrepareRates(ctx, on, currency); err != nil {
			return false, err
		}
	}
	rates, err := r.RatesOn(ctx, on, []string{currency})
	if err != nil {
		return false, err
	}
	rate, ok := rates[currency]
	if !ok {
		return false, nil
	}
	quoted, err := time.Parse(time.DateOnly, string(rate.Date))
	if err != nil {
		return false, err
	}
	day := value.SpentAt
	if now := time.Now(); day.After(now) { // 미래의 지출은 지금 아는 가장 새 환율을 쓴다.
		day = now
	}
	day, err = time.Parse(time.DateOnly, day.In(location).Format(time.DateOnly))
	return day.Sub(quoted) <= rateMaxAge, err
}

func (r Expenses) inTx(ctx context.Context) bool {
	_, ok := r.DB(ctx).(pgx.Tx)
	return ok
}

// legacyAccount는 옛 지출의 결제 수단에 해당하는 공동 계정이다. 없으면 이관할 때와 같은 이름으로 만든다.
func (r Expenses) legacyAccount(ctx context.Context, kind app.AccountKind, currency string) (domain.ID, error) {
	db := r.DB(ctx)
	find := func() (domain.ID, error) {
		var id domain.ID
		err := db.QueryRow(ctx, `SELECT a.id FROM ledger_accounts a WHERE a.issuer=$1 AND a.kind=$2 AND a.currency=$3 AND a.visible_to IS NULL
			ORDER BY a.id LIMIT 1`, legacyIssuer, kind, currency).Scan(&id)
		return id, kit.DatabaseError(err)
	}
	id, err := find()
	if !errors.Is(err, domain.ErrNotFound) {
		return id, err
	}
	// 두 요청이 함께 만들지 않도록 잠근 뒤 다시 찾는다.
	if _, err := db.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", legacyLock); err != nil {
		return id, kit.DatabaseError(err)
	}
	if id, err = find(); !errors.Is(err, domain.ErrNotFound) {
		return id, err
	}
	err = db.QueryRow(ctx, `INSERT INTO ledger_accounts (id,name,kind,currency,in_net_worth,issuer,sort_order)
		VALUES (journey_uuidv7(),$1,$2,$3,false,$4,9000) RETURNING id`, accountNames[kind]+" ("+currency+")", kind, currency, legacyIssuer).Scan(&id)
	return id, kit.DatabaseError(err)
}

func (r Expenses) category(ctx context.Context, userSub, category string) (domain.ID, error) {
	code := expenseCode(category)
	found, err := r.CategoriesByCode(ctx, userSub, []string{code})
	if err != nil {
		return domain.ID{}, err
	}
	value, ok := found[code]
	if !ok {
		return domain.ID{}, fmt.Errorf("분류 %s가 없습니다", code)
	}
	return value.ID, nil
}

// Update는 보여 준 값과 달라진 칸만 거래에 반영한다. 기존 클라이언트는 고치지 않은 칸도 함께 보내므로,
// 그대로 저장하면 기존 형식으로 나타낼 수 없는 분류, 계정, 통화가 사라진다.
func (r Expenses) Update(ctx context.Context, userSub string, id domain.ID, in ports.ExpensePatchInput) (domain.Expense, error) {
	var saved domain.Expense
	current, err := r.find(ctx, userSub, id)
	if err != nil {
		return saved, err
	}
	patch, err := current.patch(in)
	if err != nil {
		return saved, err
	}
	if current.tx != nil && !r.inTx(ctx) {
		if err := r.Ledger.PreparePatch(ctx, userSub, *current.tx, patch); err != nil {
			return saved, err
		}
	}
	err = r.Ledger.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if current.tx == nil {
			if err := r.Legacy.Update(ctx, current.merged(in)); err != nil {
				return err
			}
		} else {
			if in.Category != nil && expenseCode(*in.Category) != expenseCode(current.Category) {
				category, err := r.category(ctx, userSub, *in.Category)
				if err != nil {
					return err
				}
				patch.CategoryID = &category
			}
			kind, currency := expenseKind(current.PaymentMethod), current.shown.Currency
			moved := in.PaymentMethod != nil && expenseKind(*in.PaymentMethod) != kind
			if moved {
				kind = expenseKind(*in.PaymentMethod)
			}
			if patch.Total != nil {
				moved = moved || current.legacy && patch.Total.Currency != currency
				currency = patch.Total.Currency
			}
			if moved {
				account, err := r.legacyAccount(ctx, kind, currency)
				if err != nil {
					return err
				}
				patch.AccountID = &account
			}
			if _, err := r.Ledger.Patch(ctx, userSub, *current.tx, patch); err != nil {
				return err
			}
		}
		var err error
		saved, err = r.Get(ctx, userSub, id)
		return err
	})
	return saved, err
}

// patch는 달라진 칸을 거래의 수정으로 바꾸고, 기존 형식으로 고칠 수 없는 요청을 거절한다. 분류와 계정의 식별자는 Update가 채운다.
func (v expenseRow) patch(in ports.ExpensePatchInput) (app.TransactionPatch, error) {
	patch := app.TransactionPatch{Version: in.Version, DayID: in.DayID, CardID: in.CardID, Note: in.Notes}
	total := v.shown
	if in.Currency != nil {
		total.Currency = string(*in.Currency)
	}
	if in.Amount != nil {
		total.Minor = expenseMoney(*in.Amount, domain.Currency(total.Currency)).Minor
	}
	if total.Minor < 0 && !v.refund {
		return patch, fmt.Errorf("%w: 금액", domain.ErrValidation)
	}
	if total != v.shown {
		switch {
		case v.converted:
			return patch, fmt.Errorf("%w: 다른 통화로 낸 거래의 금액", domain.ErrValidation)
		case v.splits > 1:
			return patch, fmt.Errorf("%w: 품목별로 나눈 거래의 금액", domain.ErrValidation)
		case v.refund && total.Minor > 0:
			return patch, fmt.Errorf("%w: 환불 금액", domain.ErrValidation)
		}
		patch.Total = &money.Money{Minor: max(total.Minor, -total.Minor), Currency: total.Currency}
	}
	if in.Category != nil && expenseCode(*in.Category) != expenseCode(v.Category) && v.splits > 1 {
		return patch, fmt.Errorf("%w: 품목별로 나눈 거래의 분류", domain.ErrValidation)
	}
	if in.MerchantName != nil && *in.MerchantName != v.MerchantName {
		patch.MerchantName = ports.PatchField[string]{Set: true, Value: in.MerchantName}
	}
	if in.SpentAt != nil && !in.SpentAt.Equal(v.SpentAt) {
		patch.OccurredAt = in.SpentAt
	}
	if in.ReceiptMediaID.Set {
		// 기존 화면은 사진 한 장만 다루므로 보여 준 사진만 바꾸고 나머지는 남긴다.
		media := slices.Clone(v.media)
		if len(media) > 0 {
			media = media[1:]
		}
		if in.ReceiptMediaID.Value != nil {
			media = append([]domain.ID{*in.ReceiptMediaID.Value}, media...)
		}
		patch.MediaIDs = &media
	}
	return patch, nil
}

// merged는 아직 옮기지 않은 지출에 수정을 반영한 값이다.
func (v expenseRow) merged(in ports.ExpensePatchInput) domain.Expense {
	value := v.Expense
	value.Version = in.Version
	for _, field := range []struct {
		target **domain.ID
		patch  ports.PatchField[domain.ID]
	}{{&value.DayID, in.DayID}, {&value.CardID, in.CardID}, {&value.ReceiptMediaID, in.ReceiptMediaID}} {
		if field.patch.Set {
			*field.target = field.patch.Value
		}
	}
	if in.Notes.Set {
		value.Notes = in.Notes.Value
	}
	assign(&value.Category, in.Category)
	assign(&value.MerchantName, in.MerchantName)
	assign(&value.Currency, in.Currency)
	assign(&value.PaymentMethod, in.PaymentMethod)
	assign(&value.SpentAt, in.SpentAt)
	assign(&value.Amount, in.Amount)
	value.Amount = expenseAmount(expenseMoney(value.Amount, value.Currency))
	return value
}

func assign[T any](target *T, value *T) {
	if value != nil {
		*target = *value
	}
}

// Delete는 거래를 휴지통으로 옮긴다. 아직 옮기지 않은 지출은 휴지통이 없어 바로 지운다.
func (r Expenses) Delete(ctx context.Context, userSub string, id domain.ID) error {
	current, err := r.find(ctx, userSub, id)
	if err != nil {
		return err
	}
	if current.tx == nil {
		return r.Legacy.Delete(ctx, id)
	}
	return r.Ledger.Delete(ctx, userSub, *current.tx)
}

// SyncTripBudgets는 여행의 두 예산 칸을 budgets에 반영한다. 여행을 저장하는 트랜잭션에서 부른다.
func (r Expenses) SyncTripBudgets(ctx context.Context, tripID domain.ID, budgetJPY, budgetKRW *int64) error {
	return SyncTripBudgetsFromTrip(ctx, r.DB(ctx), tripID, budgetJPY, budgetKRW)
}
