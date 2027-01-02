package ledger_test

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres"
	pgledger "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/ledger"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
	"git.seonology.com/seonology/seonology-journey/apps/server/migrations"
)

// 이 시험은 JOURNEY_LEDGER_TEST_DSN이 가리키는 빈 시험용 DB에서만 실행한다. 가계부 자료를 모두 지우고 시작한다.
const (
	subA = "sub-seon"
	subB = "sub-kkogu"
)

type txFixture struct {
	*testing.T
	ctx     context.Context
	store   *postgres.Store
	repo    pgledger.Repository
	service *app.Service
}

func openTx(t *testing.T) txFixture {
	dsn := os.Getenv("JOURNEY_LEDGER_TEST_DSN")
	if dsn == "" {
		t.Skip("JOURNEY_LEDGER_TEST_DSN 없음")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	store, err := postgres.Open(ctx, dsn, migrations.Files)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	repo := pgledger.Repository{Source: store}
	f := txFixture{T: t, ctx: ctx, store: store, repo: repo, service: &app.Service{Tx: store, Settings: repo, Accounts: repo, Categories: repo,
		Merchants: repo, Rules: repo, Transactions: repo, Rates: repo, History: repo}}
	for _, sql := range []string{
		"DELETE FROM ledger_captures", "DELETE FROM ledger_imports", "DELETE FROM card_statements", "DELETE FROM savings_goals",
		"DELETE FROM receipt_scans", "DELETE FROM balance_snapshots", "DELETE FROM category_rules",
		"UPDATE ledger_transactions SET refund_of=NULL", "DELETE FROM ledger_transactions",
		"DELETE FROM recurring_dismissals", "DELETE FROM recurring_rules", "DELETE FROM merchants",
		"UPDATE ledger_accounts SET settle_account_id=NULL", "DELETE FROM ledger_accounts", "DELETE FROM fx_rates",
		"DELETE FROM ledger_categories WHERE sort_order>540",
		"UPDATE household_settings SET share_mode='equal',share_bps='{}',updated_by=NULL,month_start_day=1,home_geom=NULL", "DELETE FROM trips", "DELETE FROM notifications", "DELETE FROM users",
		"INSERT INTO users (sub,username,display_name) VALUES ('" + subA + "','seon','A'),('" + subB + "','kkogu','B')",
	} {
		f.exec(sql)
	}
	return f
}

func (f txFixture) exec(sql string, args ...any) {
	f.Helper()
	if _, err := f.store.DB(f.ctx).Exec(f.ctx, sql, args...); err != nil {
		f.Fatalf("%s: %v", sql, err)
	}
}

func (f txFixture) number(sql string, args ...any) int64 {
	f.Helper()
	var value int64
	if err := f.store.DB(f.ctx).QueryRow(f.ctx, sql, args...).Scan(&value); err != nil {
		f.Fatalf("%s: %v", sql, err)
	}
	return value
}

func check[T any](t testing.TB, value T, err error) T {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func wantErr(t testing.TB, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("오류 %v, 기대 %v", err, want)
	}
}

func freshID(t testing.TB) domain.ID { return domain.ID(check(t, uuid.Must(uuid.NewV7()), nil)) }
func of[T any](value T) *T           { return &value }
func put[T any](value T) ports.PatchField[T] {
	return ports.PatchField[T]{Set: true, Value: &value}
}

func (f txFixture) account(user string, in app.AccountInput) app.Account {
	f.Helper()
	in.ID = freshID(f)
	if in.Currency == "" {
		in.Currency = "JPY"
	}
	value, err := f.service.CreateAccount(f.ctx, user, in)
	return check(f, value, err)
}

func (f txFixture) category(code string) domain.ID {
	f.Helper()
	values, err := f.repo.CategoriesByCode(f.ctx, subA, []string{code})
	return check(f, values, err)[code].ID
}

func txInput(t testing.TB, kind app.TransactionType, minor int64, currency string) app.TransactionInput {
	return app.TransactionInput{ID: freshID(t), Type: kind, OccurredAt: time.Date(2026, 5, 10, 3, 0, 0, 0, time.UTC), OccurredTZ: "Asia/Tokyo",
		Total: money.Money{Minor: minor, Currency: currency}}
}

func (f txFixture) create(user string, in app.TransactionInput) app.Transaction {
	f.Helper()
	value, err := f.service.Create(f.ctx, user, in)
	return check(f, value, err)
}

func (f txFixture) patch(user string, tx app.Transaction, in app.TransactionPatch) app.Transaction {
	f.Helper()
	in.Version = tx.Version
	value, err := f.service.Patch(f.ctx, user, tx.ID, in)
	return check(f, value, err)
}

func (f txFixture) balance(user string, id domain.ID) int64 {
	f.Helper()
	values, err := f.repo.AccountsByID(f.ctx, user, []domain.ID{id})
	value, ok := check(f, values, err)[id]
	if !ok {
		f.Fatal("계정이 보이지 않음")
	}
	return value.BalanceMinor
}

func (f txFixture) list(user string, query app.TransactionQuery) app.TransactionPage {
	f.Helper()
	page, err := f.service.ListTransactions(f.ctx, user, query)
	return check(f, page, err)
}

func (f txFixture) balanced() {
	f.Helper()
	if n := f.number(`SELECT count(*) FROM ledger_transactions t WHERE t.type<>'opening' AND
		(SELECT coalesce(sum(base_minor_jpy),0) FROM ledger_entries WHERE transaction_id=t.id)
		+(SELECT coalesce(sum(base_minor_jpy),0) FROM ledger_splits WHERE transaction_id=t.id)<>0`); n != 0 {
		f.Fatalf("균형이 맞지 않는 거래 %d건", n)
	}
	if n := f.number(`SELECT count(*) FROM ledger_transactions t WHERE t.type<>'opening' AND t.scope='shared'
		AND coalesce((SELECT sum(share_bps) FROM ledger_shares WHERE transaction_id=t.id),0)<>10000`); n != 0 {
		f.Fatalf("분담이 없는 공동 거래 %d건", n)
	}
}

func TestSettings(t *testing.T) {
	f := openTx(t)
	settings, err := f.service.GetSettings(f.ctx, subA)
	check(t, settings, err)
	if settings.ShareBps[subA] != 5000 || settings.ShareBps[subB] != 5000 || settings.Home != nil {
		t.Fatalf("기본 분담 %v", settings.ShareBps)
	}
	home := domain.Point{Lat: 10.5, Lng: 20.25}
	saved, err := f.service.PatchSettings(f.ctx, subA, app.HouseholdSettingsPatch{Version: settings.Version, ShareMode: of(money.ShareCustom),
		ShareBps: of(map[string]int{subA: 7000, subB: 3000}), MonthStartDay: of(25), Home: put(home)})
	check(t, saved, err)
	if saved.ShareBps[subA] != 7000 || saved.MonthStartDay != 25 || saved.Home == nil || *saved.Home != home || saved.Version != settings.Version+1 {
		t.Fatalf("저장한 설정 %+v", saved)
	}
	_, err = f.service.PatchSettings(f.ctx, subA, app.HouseholdSettingsPatch{Version: settings.Version})
	var conflict domain.VersionConflictError
	if !errors.As(err, &conflict) || conflict.CurrentVersion != saved.Version {
		t.Fatalf("충돌 %v", err)
	}
	_, err = f.service.PatchSettings(f.ctx, subA, app.HouseholdSettingsPatch{Version: saved.Version, ShareBps: of(map[string]int{subA: 7000})})
	wantErr(t, err, domain.ErrValidation)

	// 소득 비례는 두 사람이 볼 수 있는 수입만 쓴다.
	f.service.Now = func() time.Time { return time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC) }
	mine := f.account(subA, app.AccountInput{Name: "월급 통장", Kind: app.AccountBank, OwnerSub: of(subA)})
	yours := f.account(subB, app.AccountInput{Name: "월급 통장", Kind: app.AccountBank, OwnerSub: of(subB)})
	for _, item := range []struct {
		user    string
		account domain.ID
		minor   int64
		private bool
	}{{subA, mine.ID, 300000, false}, {subB, yours.ID, 100000, false}, {subB, yours.ID, 900000, true}} {
		in := txInput(t, app.TypeIncome, item.minor, "JPY")
		in.AccountID, in.CategoryID = &item.account, of(f.category("in.salary"))
		if item.private {
			in.Visibility = of(app.VisibilityPrivate)
		}
		f.create(item.user, in)
	}
	saved, err = f.service.PatchSettings(f.ctx, subA, app.HouseholdSettingsPatch{Version: saved.Version, ShareMode: of(money.ShareIncome)})
	check(t, saved, err)
	if saved.ShareBps[subA] != 7500 || saved.ShareBps[subB] != 2500 {
		t.Fatalf("소득 비례 %v", saved.ShareBps)
	}
}

func TestAccounts(t *testing.T) {
	f := openTx(t)
	joint := f.account(subA, app.AccountInput{Name: "생활비", Kind: app.AccountBank, OpeningMinor: of(int64(100000)), OpeningOn: of(domain.Date("2026-01-01"))})
	hidden := f.account(subA, app.AccountInput{Name: "비상금", Kind: app.AccountBank, Visibility: of(app.VisibilityPrivate), OpeningMinor: of(int64(500))})
	partial := f.account(subA, app.AccountInput{Name: "내 카드", Kind: app.AccountCreditCard, Visibility: of(app.VisibilityBalanceOnly), Issuer: of("발급사"),
		Mask: of("1234"), PaymentDay: of(27), FXFeeBps: of(363), SettleAccountID: &hidden.ID, OpeningMinor: of(int64(-3000))})
	if joint.BalanceMinor != 100000 || hidden.BalanceMinor != 500 || partial.BalanceMinor != -3000 || *partial.SettleAccountID != hidden.ID {
		t.Fatalf("잔액 %d %d %d", joint.BalanceMinor, hidden.BalanceMinor, partial.BalanceMinor)
	}
	page, err := f.service.ListAccounts(f.ctx, subB, app.AccountQuery{})
	check(t, page, err)
	if len(page.Items) != 2 {
		t.Fatalf("상대에게 보이는 계정 %d개", len(page.Items))
	}
	for _, account := range page.Items {
		if account.ID == partial.ID && (account.Name != "내 카드" || account.BalanceMinor != -3000 || account.Issuer != nil || account.Mask != nil ||
			account.PaymentDay != nil || account.FXFeeBps != 0 || account.SettleAccountID != nil) {
			t.Fatalf("잔액만 공개한 계정 %+v", account)
		}
	}
	// 잔액만 공개한 계정의 시작 잔액은 개인 거래이다.
	if got := f.list(subB, app.TransactionQuery{}); len(got.Items) != 1 || got.Totals.HiddenCount != 2 {
		t.Fatalf("시작 잔액 %d건, 제외 %d건", len(got.Items), got.Totals.HiddenCount)
	}
	_, err = f.service.PatchAccount(f.ctx, subB, hidden.ID, app.AccountPatch{Version: 1})
	wantErr(t, err, domain.ErrNotFound)
	_, err = f.service.PatchAccount(f.ctx, subB, partial.ID, app.AccountPatch{Version: 1})
	wantErr(t, err, domain.ErrForbidden)
	_, err = f.service.AdjustBalance(f.ctx, subB, partial.ID, app.BalanceInput{OnDate: "2026-05-10", BalanceMinor: 1})
	wantErr(t, err, domain.ErrForbidden)

	limit := 1
	first, err := f.service.ListAccounts(f.ctx, subA, app.AccountQuery{PageRequest: ports.PageRequest{Limit: &limit}})
	check(t, first, err)
	second, err := f.service.ListAccounts(f.ctx, subA, app.AccountQuery{PageRequest: ports.PageRequest{Limit: &limit, Cursor: first.NextCursor}})
	check(t, second, err)
	if len(second.Items) != 1 || second.Items[0].ID == first.Items[0].ID {
		t.Fatal("계정의 다음 쪽")
	}

	adjusted, err := f.service.AdjustBalance(f.ctx, subB, joint.ID, app.BalanceInput{OnDate: "2026-05-10", BalanceMinor: 99500})
	check(t, adjusted, err)
	again, err := f.service.AdjustBalance(f.ctx, subB, joint.ID, app.BalanceInput{OnDate: "2026-05-10", BalanceMinor: 99500, MarketValueMinor: of(int64(5))})
	check(t, again, err)
	if adjusted.BalanceMinor != 99500 || again.BalanceMinor != 99500 || f.number("SELECT count(*) FROM ledger_transactions WHERE type='adjustment'") != 1 ||
		f.number("SELECT market_value_minor FROM balance_snapshots WHERE source='user'") != 5 {
		t.Fatalf("맞춘 잔액 %d", adjusted.BalanceMinor)
	}
	points := f.account(subA, app.AccountInput{Name: "포인트", Kind: app.AccountPoints, PointRate: of("0.5"), OpeningMinor: of(int64(1000))})
	points, err = f.service.AdjustBalance(f.ctx, subA, points.ID, app.BalanceInput{OnDate: "2027-05-10", BalanceMinor: 800})
	check(t, points, err)
	if points.BalanceMinor != 800 || f.number("SELECT base_minor_jpy FROM ledger_transactions WHERE type='adjustment' ORDER BY booked_on DESC LIMIT 1") != 100 {
		t.Fatalf("포인트 잔액 %d", points.BalanceMinor)
	}
	closed, err := f.service.PatchAccount(f.ctx, subA, joint.ID, app.AccountPatch{Version: joint.Version, ClosedAt: put(domain.Date("2026-06-01")), Name: of("옛 생활비")})
	check(t, closed, err)
	if *closed.ClosedAt != "2026-06-01" || closed.Version != joint.Version+1 {
		t.Fatalf("닫은 계정 %+v", closed)
	}
	f.balanced()
}

func TestVisibility(t *testing.T) {
	f := openTx(t)
	joint := f.account(subA, app.AccountInput{Name: "공동 카드", Kind: app.AccountCreditCard})
	open := txInput(t, app.TypeExpense, 1001, "JPY")
	open.AccountID, open.CategoryID, open.MerchantName = &joint.ID, of(f.category("food.grocery")), of("株式会社 はなまる")
	shared := f.create(subA, open)
	secret := txInput(t, app.TypeExpense, 7000, "JPY")
	secret.AccountID, secret.CategoryID, secret.MerchantName = &joint.ID, of(f.category("social")), of("비밀 선물 가게")
	secret.Visibility, secret.Note = of(app.VisibilityPrivate), of("깜짝 선물")
	private := f.create(subA, secret)

	if private.Scope != app.ScopePersonal || private.MerchantID != nil || *private.MerchantName != "비밀 선물 가게" || shared.MerchantID == nil {
		t.Fatalf("거래 %+v", private)
	}
	if shared.Shares[0].OwedJPY+shared.Shares[1].OwedJPY != 1001 {
		t.Fatalf("분담 %+v", shared.Shares)
	}
	// D1: 두 사람에게 같은 잔액이 보인다.
	if f.balance(subA, joint.ID) != -8001 || f.balance(subB, joint.ID) != -8001 {
		t.Fatal("공동 계정 잔액")
	}
	for name, query := range map[string]app.TransactionQuery{
		"전체": {}, "검색": {Q: "선물"}, "계정": {AccountID: &joint.ID}, "분류": {CategoryID: of(f.category("social"))}, "금액": {MinJPY: of(int64(5000))},
		"기간": {From: of(domain.Date("2026-05-10")), To: of(domain.Date("2026-05-10"))},
	} {
		got := f.list(subB, query)
		if slices.ContainsFunc(got.Items, func(tx app.Transaction) bool { return tx.ID == private.ID }) || got.Totals.HiddenCount != 1 || got.Totals.ExpenseJPY > 1001 {
			t.Fatalf("%s: %d건 %+v", name, len(got.Items), got.Totals)
		}
		if mine := f.list(subA, query); mine.Totals.HiddenCount != 0 || !slices.ContainsFunc(mine.Items, func(tx app.Transaction) bool { return tx.ID == private.ID }) {
			t.Fatalf("%s: 내 거래 %+v", name, mine.Totals)
		}
	}
	if got := f.list(subB, app.TransactionQuery{Deleted: true}); len(got.Items) != 0 || got.Totals.HiddenCount != 0 {
		t.Fatalf("휴지통 %+v", got.Totals)
	}
	_, err := f.service.GetTransaction(f.ctx, subB, private.ID)
	wantErr(t, err, domain.ErrNotFound)
	_, err = f.service.Patch(f.ctx, subB, private.ID, app.TransactionPatch{Version: private.Version})
	wantErr(t, err, domain.ErrNotFound)
	wantErr(t, f.service.Delete(f.ctx, subB, private.ID), domain.ErrNotFound)
	result, err := f.service.BatchTransactions(f.ctx, subB, app.BatchRequest{Action: app.BatchDelete, Items: []app.VersionedID{{ID: private.ID, Version: 1}}})
	check(t, result, err)
	if len(result.Missing) != 1 {
		t.Fatalf("일괄 처리 %+v", result)
	}
	merchants, err := f.service.ListMerchants(f.ctx, subB, app.MerchantQuery{Q: "선물"})
	if check(t, merchants, err); len(merchants.Items) != 0 {
		t.Fatal("개인 거래의 가게가 보임")
	}
	refund := txInput(t, app.TypeRefund, 10, "JPY")
	refund.AccountID, refund.RefundOf = &joint.ID, &private.ID
	_, err = f.service.Create(f.ctx, subB, refund)
	wantErr(t, err, domain.ErrValidation)

	// D4: 개인 거래에서는 규칙을 만들지 않는다.
	private = f.patch(subA, private, app.TransactionPatch{CategoryID: of(f.category("leisure")), Learn: true})
	if f.number("SELECT count(*) FROM category_rules") != 0 || f.number("SELECT count(*) FROM merchants") != 1 {
		t.Fatal("개인 거래가 규칙이나 가게를 만듦")
	}
	// D2, D3
	gift := txInput(t, app.TypeExpense, 3000, "JPY")
	gift.AccountID, gift.BeneficiarySub, gift.Visibility = &joint.ID, of(subB), of(app.VisibilityPrivate)
	_, err = f.service.Create(f.ctx, subA, gift)
	wantErr(t, err, domain.ErrValidation)
	_, err = f.service.Patch(f.ctx, subB, shared.ID, app.TransactionPatch{Version: shared.Version, Visibility: of(app.VisibilityPrivate)})
	wantErr(t, err, domain.ErrForbidden)

	// 공동에서 개인으로 바꾸면 영수증과 스캔도 가려지고 상대에게는 삭제가 기록된다.
	scan, receipt, capture := freshID(t), freshID(t), freshID(t)
	f.exec("INSERT INTO receipt_scans (id,source,owner_sub) VALUES ($1,'web',$2)", scan, subA)
	f.exec("INSERT INTO receipts (id,scan_id,seq,transaction_id,owner_sub) VALUES ($1,$2,1,$3,$4)", receipt, scan, shared.ID, subA)
	f.exec("INSERT INTO ledger_captures (id,source,dedup_key,owner_sub,transaction_id) VALUES ($1,'csv',$2,$3,$4)", capture, capture[:], subA, shared.ID)
	seen, err := f.service.GetTransaction(f.ctx, subB, shared.ID)
	if check(t, seen, err); len(seen.ReceiptIDs) != 1 || len(seen.CaptureIDs) != 0 {
		t.Fatalf("상대가 보는 연결 %v %v", seen.ReceiptIDs, seen.CaptureIDs)
	}
	before := f.number("SELECT last_seq FROM sync_head")
	shared = f.patch(subA, shared, app.TransactionPatch{Visibility: of(app.VisibilityPrivate)})
	if shared.Scope != app.ScopePersonal || len(shared.Shares) != 0 ||
		f.number("SELECT count(*) FROM receipts WHERE visibility='private'") != 1 || f.number("SELECT count(*) FROM receipt_scans WHERE visibility='private'") != 1 {
		t.Fatalf("개인으로 바꾼 거래 %+v", shared)
	}
	if n := f.number("SELECT count(*) FROM sync_changes WHERE seq>$1 AND entity IN ('transaction','receipt','receipt_scan') AND (visible_to IS NULL OR visible_to=$2) AND op<>'delete'", before, subB); n != 0 {
		t.Fatalf("상대의 변경 목록에 개인 자료 %d건", n)
	}
	if n := f.number("SELECT count(*) FROM sync_changes WHERE seq>$1 AND op='delete' AND visible_to=$2", before, subB); n != 3 {
		t.Fatalf("상대의 삭제 기록 %d건", n)
	}
	shared = f.patch(subA, shared, app.TransactionPatch{Scope: of(app.ScopeShared)})
	if shared.Visibility != app.VisibilityShared || len(shared.Shares) != 2 || f.number("SELECT count(*) FROM receipt_scans WHERE visibility='private'") != 0 {
		t.Fatalf("공동으로 되돌린 거래 %+v", shared)
	}
	f.exec("DELETE FROM ledger_captures")
	f.balanced()
}

func TestMoney(t *testing.T) {
	f := openTx(t)
	f.exec(`INSERT INTO fx_rates (rate_date,base,quote,source,rate) VALUES ('2026-05-08','JPY','KRW','ecb',8.2386993), ('2026-05-08','JPY','USD','ecb',0.0064)`)
	card := f.account(subA, app.AccountInput{Name: "카드", Kind: app.AccountCreditCard, OwnerSub: of(subA), FXFeeBps: of(363)})
	bank := f.account(subA, app.AccountInput{Name: "은행", Kind: app.AccountBank})
	cash := f.account(subA, app.AccountInput{Name: "현금", Kind: app.AccountCash})
	won := f.account(subA, app.AccountInput{Name: "원화 지갑", Kind: app.AccountCash, Currency: "KRW"})
	points := f.account(subA, app.AccountInput{Name: "포인트", Kind: app.AccountPoints, PointRate: of("1")})
	eat := f.category("food.eatout")

	in := txInput(t, app.TypeExpense, 48000, "KRW")
	in.AccountID, in.CategoryID = &card.ID, &eat
	tx := f.create(subA, in)
	entry := tx.Entries[0]
	if entry.AmountMinor != -6038 || entry.AmountState != app.AmountEstimated || *entry.Original != (money.Money{Minor: -48000, Currency: "KRW"}) ||
		*entry.FXDate != "2026-05-08" || tx.BaseJPY != 6038 || tx.Splits[0].Amount.Minor != 48000 || tx.Splits[0].BaseJPY != 6038 {
		t.Fatalf("해외 결제 %+v %+v", entry, tx.Splits)
	}
	// 청구액으로 확정하면 분류와 분담도 함께 바뀐다.
	tx = f.patch(subA, tx, app.TransactionPatch{Entries: &[]app.EntryInput{{AccountID: card.ID, AmountMinor: -6100, Original: &money.Money{Minor: -48000, Currency: "KRW"}}}})
	if tx.Entries[0].ID != entry.ID || tx.Entries[0].AmountState != app.AmountFinal || tx.BaseJPY != 6100 || tx.Shares[0].OwedJPY+tx.Shares[1].OwedJPY != 6100 {
		t.Fatalf("확정 금액 %+v", tx)
	}
	note := f.patch(subA, tx, app.TransactionPatch{Note: put("메모"), Total: &tx.Total, AccountID: &card.ID})
	if note.Entries[0].AmountMinor != -6100 || note.Version != tx.Version+1 {
		t.Fatalf("메모만 고친 거래 %+v", note.Entries)
	}

	in = txInput(t, app.TypeExpense, 1000, "JPY")
	in.Entries = []app.EntryInput{{AccountID: card.ID, AmountMinor: -900}, {AccountID: points.ID, AmountMinor: -100}}
	in.Splits = []app.SplitInput{{CategoryID: eat, AmountMinor: 700}, {CategoryID: f.category("food.alcohol"), AmountMinor: 300, Memo: of("맥주")}}
	tx = f.create(subA, in)
	if len(tx.Entries) != 2 || tx.Splits[1].BaseJPY != 300 || *tx.Splits[1].Memo != "맥주" {
		t.Fatalf("나눈 거래 %+v", tx)
	}
	_, err := f.service.Patch(f.ctx, subA, tx.ID, app.TransactionPatch{Version: tx.Version, Total: &money.Money{Minor: 1200, Currency: "JPY"}})
	wantErr(t, err, domain.ErrValidation)
	tx = f.patch(subA, tx, app.TransactionPatch{CategoryID: &eat})
	if len(tx.Splits) != 1 || tx.Splits[0].Amount.Minor != 1000 {
		t.Fatalf("합친 분류 %+v", tx.Splits)
	}

	in = txInput(t, app.TypeTransfer, 10000, "JPY")
	in.Entries = []app.EntryInput{{AccountID: bank.ID, AmountMinor: -10110}, {AccountID: cash.ID, AmountMinor: 10000}}
	in.Splits = []app.SplitInput{{CategoryID: f.category("fee"), AmountMinor: 110}}
	if tx = f.create(subA, in); tx.BaseJPY != 10000 || tx.Splits[0].BaseJPY != 110 {
		t.Fatalf("수수료가 있는 인출 %+v", tx)
	}
	in = txInput(t, app.TypeTransfer, 10000, "JPY")
	in.Entries = []app.EntryInput{{AccountID: cash.ID, AmountMinor: -10000}, {AccountID: won.ID, AmountMinor: 81000}}
	tx = f.create(subA, in)
	exchanged := tx.Entries[slices.IndexFunc(tx.Entries, func(e app.TransactionEntry) bool { return e.AccountID == won.ID })]
	if exchanged.BaseJPY != 10000 || *exchanged.FXSource != "exchange" || *exchanged.FXRate != "0.1234567901" {
		t.Fatalf("환전 %+v", exchanged)
	}
	in = txInput(t, app.TypeRefund, 1000, "JPY")
	in.AccountID, in.CategoryID = &card.ID, &eat
	if tx = f.create(subA, in); tx.Entries[0].AmountMinor != 1000 || tx.Splits[0].Amount.Minor != -1000 {
		t.Fatalf("환불 %+v", tx)
	}
	// 환율이 없는 통화는 엔 금액을 함께 받는다.
	in = txInput(t, app.TypeExpense, 50000, "TWD")
	in.AccountID, in.CategoryID = &card.ID, &eat
	_, err = f.service.Create(f.ctx, subA, in)
	wantErr(t, err, app.ErrRateMissing)
	in.AccountID, in.Entries = nil, []app.EntryInput{{AccountID: card.ID, AmountMinor: -2350, Original: &money.Money{Minor: -50000, Currency: "TWD"}}}
	if tx = f.create(subA, in); tx.BaseJPY != 2350 {
		t.Fatalf("엔 금액을 넣은 거래 %+v", tx)
	}
	page := f.list(subB, app.TransactionQuery{Type: of(app.TypeExpense)})
	if page.Totals.ExpenseJPY != 6100+1000+2350 || page.Totals.Count != 3 {
		t.Fatalf("합계 %+v", page.Totals)
	}
	if page = f.list(subB, app.TransactionQuery{PayerSub: of("shared")}); page.Totals.Count != 3 {
		t.Fatalf("공동 계정에서 낸 거래 %+v", page.Totals)
	}
	limit := 2
	first := f.list(subA, app.TransactionQuery{PageRequest: ports.PageRequest{Limit: &limit}})
	next := f.list(subA, app.TransactionQuery{PageRequest: ports.PageRequest{Limit: &limit, Cursor: first.NextCursor}})
	if len(next.Items) != 2 || next.Items[0].ID == first.Items[1].ID || next.Totals != first.Totals {
		t.Fatalf("다음 쪽 %+v", next.Totals)
	}
	f.balanced()
}

func TestTrashAndBatch(t *testing.T) {
	f := openTx(t)
	account := f.account(subA, app.AccountInput{Name: "카드", Kind: app.AccountCreditCard})
	var items []app.VersionedID
	for range 3 {
		in := txInput(t, app.TypeExpense, 1000, "JPY")
		in.AccountID = &account.ID
		tx := f.create(subA, in)
		if tx.ReviewState != app.ReviewNeeded {
			t.Fatalf("분류를 모르는 거래의 상태 %s", tx.ReviewState)
		}
		items = append(items, app.VersionedID{ID: tx.ID, Version: tx.Version})
	}
	before := f.number("SELECT last_seq FROM sync_head")
	if err := f.service.Delete(f.ctx, subB, items[0].ID); err != nil {
		t.Fatal(err)
	}
	if f.balance(subA, account.ID) != -2000 || f.number("SELECT count(*) FROM sync_changes WHERE seq>$1 AND entity='account' AND version=$2", before, account.Version) != 1 {
		t.Fatal("삭제 뒤의 잔액")
	}
	batch := func(action app.BatchAction, in app.BatchRequest) app.BatchResult {
		t.Helper()
		in.Action = action
		result, err := f.service.BatchTransactions(f.ctx, subA, in)
		return check(t, result, err)
	}
	result := batch(app.BatchSetCategory, app.BatchRequest{Items: items, CategoryID: of(f.category("clothing"))})
	if len(result.Succeeded) != 2 || len(result.Missing) != 1 {
		t.Fatalf("분류 변경 %+v", result)
	}
	result = batch(app.BatchSetScope, app.BatchRequest{Items: items[1:], Scope: of(app.ScopePersonal)})
	if len(result.Conflicts) != 2 || result.Conflicts[0].Version != 2 {
		t.Fatalf("버전 충돌 %+v", result)
	}
	result = batch(app.BatchSetScope, app.BatchRequest{Items: result.Conflicts, Scope: of(app.ScopePersonal)})
	if len(result.Succeeded) != 2 {
		t.Fatalf("범위 변경 %+v", result)
	}
	result = batch(app.BatchRestore, app.BatchRequest{Items: []app.VersionedID{{ID: items[0].ID, Version: 2}}})
	if len(result.Succeeded) != 1 || f.balance(subA, account.ID) != -3000 {
		t.Fatalf("되살리기 %+v", result)
	}
	trip := freshID(t)
	f.exec("INSERT INTO trips (id,title,start_date,end_date,status,created_by,updated_by) VALUES ($1,'시험','2026-05-10','2026-05-11','planning',$2,$2)", trip, subA)
	result = batch(app.BatchSetTrip, app.BatchRequest{Items: []app.VersionedID{{ID: items[0].ID, Version: 3}}, TripID: put(trip)})
	if len(result.Succeeded) != 1 || len(f.list(subA, app.TransactionQuery{TripID: &trip}).Items) != 1 {
		t.Fatalf("여행 연결 %+v", result)
	}
	f.balanced()
}

func TestCatalog(t *testing.T) {
	f := openTx(t)
	account := f.account(subA, app.AccountInput{Name: "카드", Kind: app.AccountCreditCard})
	spend := func(name string) app.Transaction {
		in := txInput(t, app.TypeExpense, 500, "JPY")
		in.AccountID, in.MerchantName = &account.ID, &name
		return f.create(subA, in)
	}
	first, second := spend("スーパー あおぞら"), spend("㈱ スーパーあおぞら")
	if *first.MerchantID != *second.MerchantID {
		t.Fatal("같은 가게를 두 번 만듦")
	}
	learned := f.patch(subA, first, app.TransactionPatch{CategoryID: of(f.category("food.grocery")), Learn: true})
	if learned.Splits[0].CategoryID != f.category("food.grocery") || f.number("SELECT count(*) FROM category_rules WHERE source='learned'") != 1 {
		t.Fatal("배운 규칙")
	}
	if third := spend("スーパーあおぞら"); third.Splits[0].CategoryID != f.category("food.grocery") || third.ReviewState != app.ReviewConfirmed {
		t.Fatalf("규칙으로 정한 분류 %+v", third)
	}
	f.patch(subA, second, app.TransactionPatch{CategoryID: of(f.category("living")), Learn: true})
	if f.number("SELECT count(*) FROM category_rules WHERE source='learned' AND hits=2") != 1 {
		t.Fatal("다시 배운 규칙")
	}
	// 사람이 만드는 규칙은 배운 규칙을 대신하고 지난 거래에도 적용된다.
	rule, err := f.service.CreateRule(f.ctx, subB, app.CategoryRuleInput{ID: freshID(t), Field: app.RuleMerchant, Operator: app.RuleEquals,
		Value: "スーパーあおぞら", CategoryID: f.category("health"), ApplyToPast: true})
	check(t, rule, err)
	if f.number("SELECT count(*) FROM category_rules") != 1 || f.number("SELECT count(*) FROM ledger_splits WHERE category_id=$1", f.category("health")) != 3 {
		t.Fatal("지난 거래에 적용한 규칙")
	}
	_, err = f.service.CreateRule(f.ctx, subB, app.CategoryRuleInput{ID: freshID(t), Field: app.RuleMerchant, Operator: app.RuleEquals,
		Value: "スーパーあおぞら", CategoryID: f.category("health")})
	wantErr(t, err, domain.ErrAlreadyExists)
	for _, field := range []app.RuleField{app.RuleItem, app.RuleRegNo} {
		value, err := f.service.CreateRule(f.ctx, subA, app.CategoryRuleInput{ID: freshID(t), Field: field, Operator: app.RuleContains,
			Value: "T123", CategoryID: f.category("misc"), ApplyToPast: true})
		check(t, value, err)
	}
	patched, err := f.service.PatchRule(f.ctx, subA, rule.ID, app.CategoryRulePatch{Version: rule.Version, Enabled: of(false)})
	check(t, patched, err)
	rules, err := f.service.ListRules(f.ctx, subA, ports.PageRequest{Limit: of(1)})
	check(t, rules, err)
	rules, err = f.service.ListRules(f.ctx, subA, ports.PageRequest{Cursor: rules.NextCursor})
	if check(t, rules, err); len(rules.Items) != 2 {
		t.Fatalf("규칙의 다음 쪽 %d건", len(rules.Items))
	}
	if err := f.service.DeleteRule(f.ctx, subA, rule.ID); err != nil {
		t.Fatal(err)
	}
	wantErr(t, f.service.DeleteRule(f.ctx, subA, rule.ID), domain.ErrNotFound)

	other := spend("전혀 다른 가게")
	merchant, err := f.repo.Merchant(f.ctx, subA, *other.MerchantID)
	check(t, merchant, err)
	merchant, err = f.service.PatchMerchant(f.ctx, subA, merchant.ID, app.MerchantPatch{Version: merchant.Version, Name: of("새 이름"), DefaultCategoryID: put(f.category("beauty"))})
	check(t, merchant, err)
	if !slices.Contains(merchant.Aliases, "전혀다른가게") {
		t.Fatalf("옛 이름 %v", merchant.Aliases)
	}
	if again := spend("전혀 다른 가게"); *again.MerchantID != merchant.ID || again.Splits[0].CategoryID != f.category("beauty") || *again.MerchantName != "새 이름" {
		t.Fatalf("별칭으로 찾은 가게 %+v", again)
	}
	merged, err := f.service.PatchMerchant(f.ctx, subA, merchant.ID, app.MerchantPatch{Version: merchant.Version, MergeInto: first.MerchantID})
	check(t, merged, err)
	if merged.ID != *first.MerchantID || len(merged.Aliases) != 2 || f.number("SELECT count(*) FROM ledger_transactions WHERE merchant_id=$1", merged.ID) != 5 {
		t.Fatalf("합친 가게 %+v", merged)
	}
	found, err := f.service.ListMerchants(f.ctx, subA, app.MerchantQuery{Q: "새 이름"})
	if check(t, found, err); len(found.Items) != 1 {
		t.Fatal("별칭 검색")
	}

	category, err := f.service.CreateCategory(f.ctx, subA, app.CategoryInput{ID: freshID(t), ParentID: of(f.category("food")), Code: "food.test", NameKo: "시험", NameJa: "試験", Flow: app.FlowExpense, Icon: "utensils"})
	check(t, category, err)
	category, err = f.service.PatchCategory(f.ctx, subA, category.ID, app.CategoryPatch{Version: 1, Archived: of(true)})
	check(t, category, err)
	if category.SortOrder != 550 || category.ArchivedAt == nil {
		t.Fatalf("분류 %+v", category)
	}
	if page := f.list(subA, app.TransactionQuery{Q: "새 이름", CategoryID: of(f.category("beauty"))}); len(page.Items) != 1 {
		t.Fatalf("이름과 분류 검색 %d건", len(page.Items))
	}
	f.balanced()
}

// 하위 줄만 바뀐 거래도 version이 오르고, 정산한 금액과 카드 대금 연결은 지워지지 않는다.
func TestKeepsLinks(t *testing.T) {
	f := openTx(t)
	account := f.account(subA, app.AccountInput{Name: "카드", Kind: app.AccountCreditCard, OwnerSub: of(subA)})
	in := txInput(t, app.TypeExpense, 1000, "JPY")
	in.AccountID = &account.ID
	tx := f.create(subA, in)
	statement := freshID(t)
	f.exec("INSERT INTO card_statements (id,account_id,period_end,due_on) VALUES ($1,$2,'2026-05-31','2026-06-27')", statement, account.ID)
	f.exec("UPDATE ledger_entries SET statement_id=$1", statement)
	f.exec("UPDATE ledger_shares SET settled_minor_jpy=500 WHERE user_sub=$1", subB)
	tx = f.patch(subA, tx, app.TransactionPatch{Shares: &[]app.ShareInput{{UserSub: subA, ShareBps: 10000}}, Total: &money.Money{Minor: 2000, Currency: "JPY"}})
	if tx.Version != 2 || tx.Shares[0].SettledJPY+tx.Shares[1].SettledJPY != 500 || f.number("SELECT count(*) FROM ledger_entries WHERE statement_id=$1", statement) != 1 {
		t.Fatalf("유지할 연결 %+v", tx.Shares)
	}
	tx = f.patch(subA, tx, app.TransactionPatch{Scope: of(app.ScopePersonal)})
	if len(tx.Shares) != 2 || tx.Shares[1].OwedJPY != 2000 {
		t.Fatalf("정산한 개인 거래의 분담 %+v", tx.Shares)
	}
	_, err := f.repo.LockTransactions(f.ctx, subA, []domain.ID{tx.ID})
	check(t, 0, err)
	if _, err := f.repo.Transaction(f.ctx, subA, freshID(t)); !errors.Is(err, domain.ErrNotFound) || errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("없는 거래 %v", err)
	}
	f.exec("DELETE FROM card_statements")
	f.balanced()
}
