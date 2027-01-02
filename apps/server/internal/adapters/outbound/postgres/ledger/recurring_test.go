package ledger_test

import (
	"slices"
	"testing"
	"time"

	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
)

type planFixture struct {
	txFixture
	plans *app.Plans
}

// openPlans는 JOURNEY_LEDGER_TEST_DSN이 없으면 건너뛴다.
func openPlans(t *testing.T) *planFixture {
	f := &planFixture{txFixture: openTx(t)}
	for _, sql := range []string{"DELETE FROM card_statements", "DELETE FROM recurring_dismissals", "DELETE FROM savings_goals", "DELETE FROM recurring_rules"} {
		f.exec(sql)
	}
	t.Cleanup(func() { // 다음 시험의 openTx가 계정과 사람을 지울 수 있게 한다.
		for _, sql := range []string{"DELETE FROM ledger_transactions", "DELETE FROM card_statements", "DELETE FROM recurring_dismissals", "DELETE FROM savings_goals", "DELETE FROM recurring_rules"} {
			f.exec(sql)
		}
	})
	f.plans = &app.Plans{Ledger: f.service, Repo: f.repo}
	f.service.Installments = f.plans
	f.on("2027-01-10")
	return f
}

func (f *planFixture) on(date string) {
	at := check(f, must(time.Parse(time.DateOnly, date)), nil)
	f.plans.Now = func() time.Time { return at }
}

func must[T any](value T, err error) T {
	if err != nil {
		panic(err)
	}
	return value
}

func (f *planFixture) run(job string) {
	f.Helper()
	check(f, 0, f.plans.JobHandlers()[job](f.ctx, domain.OutboxJob{}))
}

func (f *planFixture) spend(user string, account domain.ID, minor int64, on string, edit func(*app.TransactionInput)) app.Transaction {
	f.Helper()
	in := txInput(f, app.TypeExpense, minor, "JPY")
	in.OccurredAt, in.AccountID, in.CategoryID = must(time.Parse(time.DateOnly, on)).Add(3*time.Hour), &account, of(f.category("misc"))
	if edit != nil {
		edit(&in)
	}
	return f.create(user, in)
}

func (f *planFixture) card() app.Account {
	return f.account(subA, app.AccountInput{Name: "카드", Kind: app.AccountCreditCard, ClosingDay: of(15), PaymentDay: of(10)})
}

func TestRecurringStore(t *testing.T) {
	f := openPlans(t)
	card := f.card()
	merchant := func(in *app.TransactionInput) { in.MerchantName = of("Netflix") }
	var linked []domain.ID
	for _, on := range []string{"2026-10-27", "2026-11-27", "2026-12-28"} {
		linked = append(linked, f.spend(subA, card.ID, 1490, on, merchant).ID)
	}
	found, err := f.plans.ListSuggestions(f.ctx, subA)
	if check(f, found, err); len(found) != 1 || !slices.Equal(found[0].TransactionIDs, linked) || found[0].RRule != "FREQ=MONTHLY;BYMONTHDAY=27" {
		t.Fatalf("후보 %+v", found)
	}
	rule, err := f.plans.CreateRecurring(f.ctx, subA, app.RecurringRuleInput{ID: freshID(t), Name: "Netflix", Type: app.TypeExpense, RRule: found[0].RRule,
		AccountID: card.ID, MerchantID: &found[0].MerchantID, Amount: found[0].Amount, LinkTransactions: linked})
	if check(f, rule, err); *rule.NextOn != "2027-01-27" || rule.LastAmount == nil || rule.LastAmount.Minor != 1490 {
		t.Fatalf("규칙 %+v", rule)
	}
	if found, err := f.plans.ListSuggestions(f.ctx, subA); err != nil || len(found) != 0 {
		t.Fatalf("이미 있는 정기 지출의 후보 %+v %v", found, err)
	}
	f.on("2027-02-27")
	f.run(app.RecurringJob)
	f.run(app.RecurringJob)
	if count := f.number("SELECT count(*) FROM ledger_transactions WHERE recurring_id=$1 AND status='pending'", rule.ID); count != 2 {
		t.Fatalf("만든 회차 %d건", count)
	}
	items, err := f.plans.Upcoming(f.ctx, subA, "2027-02-01", "2027-04-30")
	if check(f, items, err); len(items) != 3 || items[0].TransactionID == nil || items[1].DueOn != "2027-03-27" {
		t.Fatalf("예정 %+v", items)
	}
	rule = check(f, must(f.repo.RecurringRule(f.ctx, subA, rule.ID)), nil)
	done, err := f.plans.ResolveOccurrence(f.ctx, subB, rule.ID, app.OccurrenceInput{Version: rule.Version, Action: app.OccurrenceConfirm, DueOn: "2027-01-27", Amount: &money.Money{Minor: 1590, Currency: "JPY"}})
	if check(f, done, err); done.Rule.LastAmount.Minor != 1590 || done.Rule.Version != rule.Version+1 {
		t.Fatalf("확정 %+v", done.Rule)
	}
	page, err := f.plans.ListRecurring(f.ctx, subB, app.RecurringQuery{})
	if check(f, page, err); len(page.Items) != 1 {
		t.Fatalf("목록 %d건", len(page.Items))
	}
	// 계정을 비공개로 바꾸면 상대에게는 규칙과 예정이 모두 없다.
	f.exec("UPDATE ledger_accounts SET owner_sub=$2,visibility='private' WHERE id=$1", card.ID, subA)
	if page, err := f.plans.ListRecurring(f.ctx, subB, app.RecurringQuery{IncludeClosed: true}); err != nil || len(page.Items) != 0 {
		t.Fatalf("비공개 규칙 %d건 %v", len(page.Items), err)
	}
	if items, err := f.plans.Upcoming(f.ctx, subB, "2027-02-01", "2027-04-30"); err != nil || len(items) != 0 {
		t.Fatalf("비공개 예정 %+v %v", items, err)
	}
	check(f, 0, f.plans.DismissSuggestion(f.ctx, subA, found[0].MerchantID))
	check(f, 0, f.plans.DismissSuggestion(f.ctx, subB, found[0].MerchantID))
}

func TestStatementStore(t *testing.T) {
	f := openPlans(t)
	f.on("2026-01-10") // 변경을 찾는 기준이 DB의 시각이므로 지난 날짜로 시험한다.
	card, bank := f.card(), f.account(subA, app.AccountInput{Name: "은행", Kind: app.AccountBank})
	f.spend(subA, card.ID, 3000, "2025-12-15", nil)
	f.spend(subA, card.ID, 5000, "2025-12-16", nil)
	f.spend(subB, card.ID, 700, "2025-12-20", func(in *app.TransactionInput) { in.Visibility = of(app.VisibilityPrivate) })
	refund := f.spend(subA, card.ID, 1000, "2026-01-05", func(in *app.TransactionInput) { in.Type = app.TypeRefund })
	pay := txInput(t, app.TypeTransfer, 3000, "JPY")
	pay.OccurredAt = must(time.Parse(time.DateOnly, "2026-01-10"))
	pay.Entries = []app.EntryInput{{AccountID: bank.ID, AmountMinor: -3000}, {AccountID: card.ID, AmountMinor: 3000}}
	payment := f.create(subA, pay)
	// 10,000엔을 3회로 나누고 수수료는 300엔이다.
	f.spend(subA, card.ID, 10000, "2025-12-20", func(in *app.TransactionInput) {
		in.Installment = &app.Installment{Count: 3, FeeMinor: 300, FirstDue: "2026-02-10"}
	})
	if sum := f.number("SELECT sum(principal_minor) FROM installment_charges"); sum != 10000 {
		t.Fatalf("원금의 합 %d", sum)
	}
	statements := func() []app.CardStatement {
		page, err := f.plans.ListStatements(f.ctx, subA, app.StatementQuery{})
		return check(f, page, err).Items
	}
	f.run(app.StatementsJob)
	f.run(app.StatementsJob)
	list := statements()
	if len(list) != 2 || list[0].PeriodEnd != "2026-01-15" || list[0].DueOn != "2026-02-10" || list[0].ExpectedMinor != 5000+700-1000+3334+100 || list[1].ExpectedMinor != 3000 {
		t.Fatalf("카드 대금 %+v", list)
	}
	if count := f.number("SELECT count(*) FROM ledger_entries WHERE transaction_id=$1 AND statement_id IS NOT NULL", payment.ID); count != 0 {
		t.Fatal("대금 이체를 카드 대금에 넣었다")
	}
	// 금액이 바뀌면 version이 올라간다.
	f.patch(subA, refund, app.TransactionPatch{Total: &money.Money{Minor: 2000, Currency: "JPY"}})
	f.run(app.StatementsJob)
	if next := statements(); next[0].ExpectedMinor != list[0].ExpectedMinor-1000 || next[0].Version <= list[0].Version {
		t.Fatalf("바뀐 카드 대금 %+v", next[0])
	}
	items, err := f.plans.Upcoming(f.ctx, subA, "2026-02-01", "2026-03-31")
	if check(f, items, err); len(items) != 2 || items[0].Kind != "card" || items[1].Kind != "installment" || items[1].Amount.Minor != 3433 {
		t.Fatalf("예정 %+v", items)
	}
	// 수수료를 거래로 만들어도 예정액은 그대로이고 그 회차의 카드 대금에 남는다.
	f.on("2026-02-10")
	f.run(app.StatementsJob)
	f.run(app.StatementsJob)
	if next := statements(); next[1].PeriodEnd != "2026-01-15" || next[1].ExpectedMinor != 5000+700-2000+3334+100 || f.number("SELECT count(*) FROM installment_charges WHERE fee_transaction_id IS NOT NULL") != 1 {
		t.Fatalf("수수료를 만든 뒤 %+v", next)
	}

	old := statements()[2]
	paid, err := f.plans.PatchStatement(f.ctx, subA, old.ID, app.CardStatementPatch{Version: old.Version, BilledMinor: put(int64(3000)), PaymentTransactionID: put(payment.ID)})
	if check(f, paid, err); paid.State != app.StatementPaid || *paid.PaymentTransactionID != payment.ID {
		t.Fatalf("지불 %+v", paid)
	}
	check(f, 0, f.service.Delete(f.ctx, subA, payment.ID))
	f.run(app.StatementsJob)
	if next := statements()[2]; next.State != app.StatementBilled || next.PaymentTransactionID != nil {
		t.Fatalf("낸 거래를 지운 뒤 %+v", next)
	}
}

func TestGoalStore(t *testing.T) {
	f := openPlans(t)
	bank := f.account(subA, app.AccountInput{Name: "은행", Kind: app.AccountBank, OwnerSub: of(subA)})
	goal, err := f.plans.CreateGoal(f.ctx, subA, app.SavingsGoalInput{ID: freshID(t), Name: "여행", Target: money.Money{Minor: 300000, Currency: "JPY"}, AccountID: &bank.ID})
	check(f, goal, err)
	dated, err := f.plans.CreateGoal(f.ctx, subA, app.SavingsGoalInput{ID: freshID(t), Name: "가전", Target: money.Money{Minor: 1000, Currency: "JPY"}, DueOn: of(domain.Date("2099-01-01"))})
	check(f, dated, err)
	entry := app.GoalEntryInput{ID: freshID(t), AmountMinor: 5000, AddedOn: "2027-01-10"}
	for range 2 {
		if goal, err = f.plans.AddGoalEntry(f.ctx, subB, goal.ID, entry); err != nil || goal.SavedMinor != 5000 || goal.Version != 2 {
			t.Fatalf("적립 %+v %v", goal, err)
		}
	}
	f.exec("UPDATE ledger_accounts SET visibility='private' WHERE id=$1", bank.ID)
	goal, err = f.plans.PatchGoal(f.ctx, subB, goal.ID, app.SavingsGoalPatch{Version: 2, Name: of("겨울 여행")})
	if check(f, goal, err); goal.AccountID != nil {
		t.Fatal("비공개 계정의 식별자를 상대에게 보냈다")
	}
	var cursor *string
	var names []string
	for range 2 {
		query := app.GoalQuery{}
		query.Limit, query.Cursor = of(1), cursor
		page, err := f.plans.ListGoals(f.ctx, subA, query)
		check(f, page, err)
		names, cursor = append(names, page.Items[0].Name), page.NextCursor
		if page.Items[0].ID == goal.ID && (page.Items[0].AccountID == nil || *page.Items[0].AccountID != bank.ID) {
			t.Fatal("연결한 계정이 지워졌다")
		}
	}
	if !slices.Equal(names, []string{"가전", "겨울 여행"}) || cursor != nil {
		t.Fatalf("목록 %v", names)
	}
}

func TestSnapshotStore(t *testing.T) {
	f := openPlans(t)
	f.on("2026-01-10")
	bank := f.account(subA, app.AccountInput{Name: "은행", Kind: app.AccountBank})
	old := f.spend(subA, bank.ID, 1000, "2026-01-05", nil)
	f.exec("INSERT INTO balance_snapshots (account_id,on_date,balance_minor,market_value_minor,base_minor_jpy,source) VALUES ($1,'2026-01-08',-777,12345,12345,'user')", bank.ID)
	balance := func(on string) int64 {
		return f.number("SELECT balance_minor FROM balance_snapshots WHERE account_id=$1 AND on_date=$2::text::date", bank.ID, on)
	}
	rows := func() int64 { return f.number("SELECT count(*) FROM balance_snapshots") }
	f.run(app.SnapshotJob)
	first := rows()
	f.run(app.SnapshotJob)
	if rows() != first || first != 6 || balance("2026-01-05") != -1000 || balance("2026-01-10") != -1000 || balance("2026-01-08") != -777 ||
		f.number("SELECT market_value_minor FROM balance_snapshots WHERE source='user'") != 12345 {
		t.Fatalf("기록 %d건, %d엔", rows(), balance("2026-01-10"))
	}
	// 거래를 늦은 날짜로 옮기면 그 사이의 기록도 고친다.
	f.patch(subA, old, app.TransactionPatch{OccurredAt: of(must(time.Parse(time.DateOnly, "2026-01-09")))})
	f.run(app.SnapshotJob)
	if rows() != first || balance("2026-01-05") != 0 || balance("2026-01-09") != -1000 {
		t.Fatalf("옮긴 뒤 %d건, %d엔, %d엔", rows(), balance("2026-01-05"), balance("2026-01-09"))
	}
}
