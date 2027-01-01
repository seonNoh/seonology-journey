package ledger_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres"
	pgledger "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/ledger"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

var spentAt = time.Date(2026, 5, 10, 3, 0, 0, 0, time.UTC)

type expenseFixture struct {
	*reportFixture
	expenses pgledger.Expenses
	trip     domain.ID
}

func newExpenseFixture(t *testing.T) expenseFixture {
	f := newReportFixture(t)
	return expenseFixture{f, pgledger.Expenses{Repository: f.repo, Ledger: f.service, Legacy: postgres.Expenses{Store: f.store}}, f.trip("JP", "2026-05-09", "2026-05-12")}
}

func (f expenseFixture) add(edit func(*domain.Expense)) domain.Expense {
	f.Helper()
	value := domain.Expense{ID: reportID(), TripID: f.trip, Category: "meal", MerchantName: "식당", Amount: 120000, Currency: domain.CurrencyJPY,
		PaymentMethod: "card", SpentAt: spentAt, CreatedBy: viewer, Version: 1}
	if edit != nil {
		edit(&value)
	}
	saved, err := f.expenses.Create(f.Context(), value.CreatedBy, value, "Asia/Tokyo")
	f.must(err)
	return saved
}

func (f expenseFixture) list(user string) ([]domain.Expense, ports.ExpenseTotals) {
	f.Helper()
	page, totals, err := f.expenses.List(f.Context(), user, f.trip, ports.PageRequest{})
	f.must(err)
	return page.Items, totals
}

func (f expenseFixture) update(value domain.Expense, in ports.ExpensePatchInput) domain.Expense {
	f.Helper()
	in.Version = value.Version
	saved, err := f.expenses.Update(f.Context(), viewer, value.ID, in)
	f.must(err)
	return saved
}

func (f expenseFixture) rate() {
	f.exec("INSERT INTO fx_rates (rate_date,base,quote,source,rate) VALUES ('2026-05-08','JPY','KRW','ecb',8),('2026-05-08','JPY','USD','ecb',0.01)")
}

func (f expenseFixture) categoryID(code string) domain.ID {
	f.Helper()
	found, err := f.repo.CategoriesByCode(f.Context(), viewer, []string{code})
	f.must(err)
	return found[code].ID
}

func TestExpenseLedgerRoundTrip(t *testing.T) {
	f := newExpenseFixture(t)
	f.rate()
	for _, sample := range []struct{ category, method, wantCategory, wantMethod string }{
		{"meal", "card", "meal", "card"}, {"transport", "ic", "transport", "ic"}, {"lodging", "cash", "lodging", "cash"},
		{"shopping", "card", "shopping", "card"}, {"기타 분류", "suica", "etc", "card"},
	} {
		saved := f.add(func(v *domain.Expense) { v.Category, v.PaymentMethod, v.Amount = sample.category, sample.method, 35099 })
		if saved.Category != sample.wantCategory || saved.PaymentMethod != sample.wantMethod || saved.Amount != 35100 || saved.Version != 1 || saved.MerchantName != "식당" {
			t.Errorf("저장한 값 %+v", saved)
		}
	}
	if f.value("SELECT count(*) FROM expenses") != 0 || f.value("SELECT count(*) FROM ledger_accounts WHERE issuer='journey-v3'") != 3 {
		t.Fatal("새 지출은 가계부에만 저장하고 결제 수단마다 계정 하나를 써야 한다")
	}
	won := f.add(func(v *domain.Expense) { v.Amount, v.Currency = 800000, domain.CurrencyKRW })
	if won.Amount != 800000 || won.Currency != domain.CurrencyKRW || f.value("SELECT base_minor_jpy FROM ledger_transactions WHERE id=$1", won.ID) != 1000 {
		t.Fatalf("원화 지출 %+v", won)
	}
	items, totals := f.list(other)
	if len(items) != 6 || totals.JPY != 5*35100 || totals.KRW != 800000 {
		t.Fatalf("목록 %d건, 합계 %+v", len(items), totals)
	}

	// 쪽을 나눠도 빠지거나 겹치지 않는다.
	var seen []domain.ID
	page := ports.PageRequest{Limit: some(4)}
	for {
		got, _, err := f.expenses.List(f.Context(), viewer, f.trip, page)
		f.must(err)
		for _, item := range got.Items {
			seen = append(seen, item.ID)
		}
		if page.Cursor = got.NextCursor; page.Cursor == nil {
			break
		}
	}
	if len(seen) != 6 || !slices.EqualFunc(seen, items, func(id domain.ID, item domain.Expense) bool { return id == item.ID }) {
		t.Fatalf("쪽을 나눈 목록 %v", seen)
	}

	changed := f.update(won, ports.ExpensePatchInput{Amount: some(domain.Amount(50000)), Currency: some(domain.CurrencyJPY), PaymentMethod: some("cash"),
		Category: some("lodging"), MerchantName: some("호텔"), Notes: ports.PatchField[string]{Set: true, Value: some("메모")}})
	if changed.Amount != 50000 || changed.Currency != domain.CurrencyJPY || changed.PaymentMethod != "cash" || changed.Category != "lodging" ||
		changed.MerchantName != "호텔" || *changed.Notes != "메모" || changed.Version != 2 {
		t.Fatalf("고친 값 %+v", changed)
	}
	if f.value("SELECT count(*) FROM ledger_entries e JOIN ledger_accounts a ON a.id=e.account_id WHERE e.transaction_id=$1 AND a.currency='JPY' AND a.kind='cash'", won.ID) != 1 {
		t.Fatal("통화와 결제 수단에 맞는 계정으로 옮겨야 한다")
	}
	if _, err := f.expenses.Update(f.Context(), viewer, won.ID, ports.ExpensePatchInput{Version: 1, Amount: some(domain.Amount(100))}); !errors.Is(err, domain.ErrVersionConflict) {
		t.Fatalf("지난 버전: %v", err)
	}
	f.must(f.expenses.Delete(f.Context(), viewer, won.ID))
	if _, err := f.expenses.Get(f.Context(), viewer, won.ID); !errors.Is(err, domain.ErrNotFound) ||
		f.value("SELECT count(*) FROM ledger_transactions WHERE id=$1 AND deleted_at IS NOT NULL", won.ID) != 1 {
		t.Fatalf("지운 지출: %v", err)
	}
}

func TestExpenseLedgerOtherTransactions(t *testing.T) {
	f := newExpenseFixture(t)
	f.rate()
	card := f.account(nil)
	create := func(user string, in app.TransactionInput) app.Transaction {
		t.Helper()
		in.ID, in.OccurredAt, in.OccurredTZ, in.TripID, in.AccountID = reportID(), spentAt, "Asia/Tokyo", &f.trip, &card
		tx, err := f.service.Create(f.Context(), user, in)
		f.must(err)
		return tx
	}
	grocery, misc := f.categoryID("food.eatout"), f.categoryID("misc")
	dollar := create(viewer, app.TransactionInput{Type: app.TypeExpense, Total: money.Money{Minor: 1234, Currency: "USD"}, CategoryID: &misc})
	refund := create(viewer, app.TransactionInput{Type: app.TypeRefund, Total: jpy(300), CategoryID: &grocery})
	split := create(viewer, app.TransactionInput{Type: app.TypeExpense, Total: jpy(1000), Splits: []app.SplitInput{{CategoryID: grocery, AmountMinor: 700}, {CategoryID: misc, AmountMinor: 300}}})
	private := create(other, app.TransactionInput{Type: app.TypeExpense, Total: jpy(9000), CategoryID: &misc, Visibility: some(app.VisibilityPrivate)})
	f.exec("INSERT INTO expenses (id,trip_id,category,merchant_name,amount,currency,spent_at,created_by) VALUES ($1,$2,'meal','비공개로 바꾼 지출',500,'JPY',$3,$4)",
		reportID(), f.trip, spentAt, other)
	f.exec("SELECT journey_backfill_expenses()")
	f.exec("UPDATE ledger_transactions SET visibility='private' WHERE legacy_expense_id IS NOT NULL")

	items, totals := f.list(viewer)
	amounts := map[domain.ID]domain.Amount{}
	for _, item := range items {
		amounts[item.ID] = item.Amount
		if item.Currency != domain.CurrencyJPY {
			t.Errorf("통화 %s", item.Currency)
		}
	}
	if len(items) != 3 || amounts[dollar.ID] != 123400 || amounts[refund.ID] != -30000 || amounts[split.ID] != 100000 || totals.JPY != 193400 {
		t.Fatalf("목록 %v, 합계 %+v", amounts, totals)
	}
	if theirs, sums := f.list(other); len(theirs) != 5 || sums.JPY != 193400+900000+50000 {
		t.Fatalf("만든 사람의 목록 %d건, 합계 %+v", len(theirs), sums)
	}
	_, getErr := f.expenses.Get(f.Context(), viewer, private.ID)
	_, patchErr := f.expenses.Update(f.Context(), viewer, private.ID, ports.ExpensePatchInput{Version: 1})
	for _, err := range []error{getErr, patchErr, f.expenses.Delete(f.Context(), viewer, private.ID)} {
		if !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("상대의 비공개 거래: %v", err)
		}
	}

	for _, in := range []ports.ExpensePatchInput{{Amount: some(domain.Amount(200000))}, {Category: some("lodging")}} {
		in.Version = 1
		if _, err := f.expenses.Update(f.Context(), viewer, split.ID, in); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("나눈 거래의 수정: %v", err)
		}
	}
	shown, err := f.expenses.Get(f.Context(), viewer, split.ID)
	f.must(err)
	kept := f.update(shown, ports.ExpensePatchInput{Amount: &shown.Amount, Category: &shown.Category, Currency: &shown.Currency, PaymentMethod: &shown.PaymentMethod,
		Notes: ports.PatchField[string]{Set: true, Value: some("메모만")}})
	if *kept.Notes != "메모만" || f.value("SELECT count(*) FROM ledger_splits WHERE transaction_id=$1", split.ID) != 2 ||
		f.value("SELECT count(*) FROM ledger_entries WHERE transaction_id=$1 AND account_id=$2", split.ID, card) != 1 {
		t.Fatal("메모를 고쳐도 분할과 계정은 그대로여야 한다")
	}
}

func TestExpenseWithoutRate(t *testing.T) {
	f := newExpenseFixture(t)
	pending := f.add(func(v *domain.Expense) { v.Amount, v.Currency = 800025, domain.CurrencyKRW })
	f.add(nil)
	if pending.Amount != 800000 || f.value("SELECT count(*) FROM expenses WHERE id=$1", pending.ID) != 1 || f.value("SELECT count(*) FROM ledger_transactions") != 1 {
		t.Fatalf("환율이 없는 지출 %+v", pending)
	}
	if items, totals := f.list(other); len(items) != 2 || totals.KRW != 800000 || totals.JPY != 120000 {
		t.Fatalf("합친 목록 %d건, 합계 %+v", len(items), totals)
	}
	pending = f.update(pending, ports.ExpensePatchInput{Amount: some(domain.Amount(1600000)), Notes: ports.PatchField[string]{Set: true, Value: some("메모")}})
	if pending.Version != 2 || pending.Amount != 1600000 {
		t.Fatalf("고친 값 %+v", pending)
	}

	f.exec("INSERT INTO fx_rates (rate_date,base,quote,source,rate) VALUES ('2026-04-01','JPY','KRW','ecb',4)")
	old := f.add(func(v *domain.Expense) { v.Amount, v.Currency = 800000, domain.CurrencyKRW })
	if f.value("SELECT count(*) FROM expenses WHERE id=$1", old.ID) != 1 {
		t.Fatal("7일보다 오래된 환율로 저장했다")
	}
	f.must(f.expenses.Delete(f.Context(), viewer, old.ID))

	f.rate()
	system := postgres.System{Store: f.store}
	if moved, err := system.BackfillExpenses(f.Context()); err != nil || moved != 1 {
		t.Fatalf("이관 %d건, %v", moved, err)
	}
	items, _ := f.list(viewer)
	if len(items) != 2 || !slices.ContainsFunc(items, func(v domain.Expense) bool { return v.ID == pending.ID && v.Amount == 1600000 && *v.Notes == "메모" }) {
		t.Fatalf("이관한 뒤의 목록 %+v", items)
	}
	if f.value("SELECT base_minor_jpy FROM ledger_transactions WHERE legacy_expense_id=$1", pending.ID) != 2000 {
		t.Fatal("거래일의 환율로 옮겨야 한다")
	}
}

// 이관한 거래를 완전히 지운 뒤에는 fx.fetch가 다시 만들지 않는다.
func TestPurgedExpenseStaysGone(t *testing.T) {
	f := newExpenseFixture(t)
	system := postgres.System{Store: f.store}
	legacy := func(name string) domain.ID {
		id := reportID()
		f.exec("INSERT INTO expenses (id,trip_id,category,merchant_name,amount,currency,spent_at,created_by) VALUES ($1,$2,'meal',$3,500,'JPY',$4,$5)", id, f.trip, name, spentAt, viewer)
		return id
	}
	gone, recent, settled := legacy("지난 지출"), legacy("최근에 지운 지출"), legacy("정산한 지출")
	if moved, err := system.BackfillExpenses(f.Context()); err != nil || moved != 3 {
		t.Fatalf("이관 %d건, %v", moved, err)
	}
	original := domain.ID{}
	f.must(f.conn.QueryRow(f.Context(), "SELECT id FROM ledger_transactions WHERE legacy_expense_id=$1", gone).Scan(&original))
	card, meal := f.account(nil), f.categoryID("food.eatout")
	refund, err := f.service.Create(f.Context(), viewer, app.TransactionInput{ID: reportID(), Type: app.TypeRefund, OccurredAt: spentAt, OccurredTZ: "Asia/Tokyo", Total: jpy(100),
		AccountID: &card, CategoryID: &meal, RefundOf: &original})
	f.must(err)
	for _, id := range []domain.ID{gone, recent, settled} {
		f.must(f.expenses.Delete(f.Context(), viewer, id))
	}
	f.exec("UPDATE ledger_transactions SET deleted_at=now()-interval '31 days' WHERE legacy_expense_id=ANY($1)", []domain.ID{gone, settled})
	f.exec("UPDATE ledger_transactions SET deleted_at=now()-interval '29 days' WHERE legacy_expense_id=$1", recent)
	f.exec(`INSERT INTO ledger_shares (transaction_id,user_sub,share_bps,owed_minor_jpy,settled_minor_jpy)
		SELECT t.id,u.sub,5000,250,CASE u.sub WHEN $2 THEN 250 ELSE -250 END FROM ledger_transactions t CROSS JOIN users u WHERE t.legacy_expense_id=$1`, settled, viewer)

	removed, err := system.PurgeRows(f.Context(), time.Now())
	f.must(err)
	if removed["ledger_transactions"] != 1 || f.value("SELECT count(*) FROM expenses WHERE id=$1", gone) != 0 || f.value("SELECT count(*) FROM expenses") != 2 {
		t.Fatalf("지운 수 %v", removed)
	}
	if moved, err := system.BackfillExpenses(f.Context()); err != nil || moved != 0 {
		t.Fatalf("되살아난 거래 %d건, %v", moved, err)
	}
	if f.value("SELECT count(*) FROM ledger_transactions WHERE id=$1 AND refund_of IS NULL AND version=$2", refund.ID, refund.Version+1) != 1 {
		t.Fatal("환불은 연결만 끊고 남겨야 한다")
	}
	f.exec("UPDATE ledger_shares SET settled_minor_jpy=0")
	if removed, err = system.PurgeRows(f.Context(), time.Now()); err != nil || removed["ledger_transactions"] != 1 {
		t.Fatalf("차액을 정산한 거래 %v, %v", removed, err)
	}
}

func TestPurgeReceiptScans(t *testing.T) {
	f := newExpenseFixture(t)
	scan := func(name, state, created string, deleted *string) domain.ID {
		id := reportID()
		f.exec(`INSERT INTO receipt_scans (id,source,owner_sub,state,created_at,deleted_at) VALUES ($1,'web',$2,$3,now()-$4::text::interval,now()-$5::text::interval)`, id, viewer, state, created, deleted)
		f.exec("INSERT INTO receipt_files (id,scan_id,page,r2_key,mime_type,byte_size,sha256_hex) VALUES ($1,$2,1,$3,'image/jpeg',1,repeat('a',64))", reportID(), id, name)
		return id
	}
	receipt := func(scan domain.ID, deleted *string) {
		f.exec("INSERT INTO receipts (id,scan_id,seq,owner_sub,deleted_at) VALUES ($1,$2,(SELECT count(*) FROM receipts),$3,now()-$4::text::interval)", reportID(), scan, viewer, deleted)
	}
	receipt(scan("trashed", "done", "40 days", some("31 days")), some("31 days"))
	scan("abandoned", "uploading", "4 days", nil)
	scan("uploading", "uploading", "2 days", nil)
	scan("recent", "done", "40 days", some("29 days"))
	kept := scan("kept", "done", "40 days", nil)
	receipt(kept, nil)
	receipt(kept, some("31 days"))

	system := postgres.System{Store: f.store}
	var keys []string
	var rows int
	f.must(f.store.WithinTx(f.Context(), func(ctx context.Context) error {
		var err error
		rows, keys, err = system.TakeExpiredFiles(ctx, time.Now(), 100)
		return err
	}))
	if rows != 2 || !slices.Equal(keys, []string{"abandoned", "trashed"}) || f.value("SELECT count(*) FROM receipt_scans") != 3 {
		t.Fatalf("지운 스캔 %d건, %v", rows, keys)
	}
	if removed, err := system.PurgeRows(f.Context(), time.Now()); err != nil || removed["receipts"] != 1 || f.value("SELECT count(*) FROM receipts") != 1 {
		t.Fatalf("지운 영수증 %v, %v", removed, err)
	}
}

func TestExpenseLedgerTripBudgets(t *testing.T) {
	f := newExpenseFixture(t)
	sync := func(jpy, krw *int64) {
		t.Helper()
		f.must(f.store.WithinTx(f.Context(), func(ctx context.Context) error { return f.expenses.SyncTripBudgets(ctx, f.trip, jpy, krw) }))
	}
	sync(some(int64(100000)), some(int64(500000)))
	if f.value("SELECT sum(amount_minor)::bigint FROM budgets WHERE trip_id=$1 AND category_id IS NULL", f.trip) != 600000 {
		t.Fatal("두 통화의 예산이 없다")
	}
	trips := postgres.Trips{Store: f.store}
	before := f.value("SELECT last_seq FROM sync_head")
	f.must(trips.Delete(f.Context(), f.trip))
	if f.value("SELECT count(*) FROM budgets WHERE trip_id=$1 AND version=2", f.trip) != 2 || f.value("SELECT count(*) FROM sync_changes WHERE seq>$1 AND entity='budget'", before) != 2 {
		t.Fatal("여행을 지운 사실이 예산으로 전달되지 않았다")
	}
	_, err := trips.Restore(f.Context(), f.trip, viewer, time.Now().Add(-time.Hour))
	f.must(err)
	sync(nil, some(int64(0)))
	if f.value("SELECT count(*) FROM budgets WHERE trip_id=$1", f.trip) != 0 {
		t.Fatal("NULL과 0은 예산을 지워야 한다")
	}
}
