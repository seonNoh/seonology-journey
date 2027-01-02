package main

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres"
	pgledger "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/ledger"
	pgmail "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/mailimport"
	pgnotices "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/notices"
	pgreview "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/review"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/mailimport"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/notices"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/receipts"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// stage6는 0018의 표를 쓰는 저장소의 시험이다. 두 저장소는 두 파드를 뜻한다.
type stage6 struct {
	*testing.T
	ctx    context.Context
	conn   *pgx.Conn
	stores []*postgres.Store
	repo   pgledger.Repository
	books  *ledger.Service
	food   domain.ID
}

func (f stage6) exec(sql string, args ...any) {
	f.Helper()
	_, err := f.conn.Exec(f.ctx, sql, args...)
	must(f.T, err)
}

func (f stage6) count(sql string, args ...any) int {
	f.Helper()
	var count int
	must(f.T, f.conn.QueryRow(f.ctx, sql, args...).Scan(&count))
	return count
}

func (f stage6) account(sub, name string, visibility ledger.Visibility) domain.ID {
	f.Helper()
	id := kitID(f.T)
	_, err := f.books.CreateAccount(f.ctx, sub, ledger.AccountInput{ID: id, Name: name, Kind: ledger.AccountCreditCard, Currency: "JPY",
		OwnerSub: &sub, Visibility: &visibility})
	must(f.T, err)
	return id
}

func (f stage6) spend(sub string, account domain.ID, kind ledger.TransactionType, minor int64, edit func(*ledger.TransactionInput)) ledger.Transaction {
	f.Helper()
	in := ledger.TransactionInput{ID: kitID(f.T), Type: kind, OccurredAt: time.Now(), OccurredTZ: "Asia/Tokyo",
		Total: money.Money{Minor: minor, Currency: "JPY"}, AccountID: &account, CategoryID: &f.food}
	if edit != nil {
		edit(&in)
	}
	tx, err := f.books.Create(f.ctx, sub, in)
	must(f.T, err)
	return tx
}

// readSource는 동기화와 같은 방법으로 한 행을 읽는다.
func readSource[T any](f stage6, source pgledger.SyncSource[T], sub string, id domain.ID) T {
	f.Helper()
	args := []any{id}
	if source.Scoped {
		args = append(args, sub)
	}
	value, err := source.Scan(f.conn.QueryRow(f.ctx, "SELECT "+source.Columns+" FROM "+source.From+" WHERE "+source.Key+"=$1 AND "+source.Alive, args...))
	must(f.T, err)
	return value
}

func checkStage6Stores(t *testing.T, ctx context.Context, conn *pgx.Conn, stores []*postgres.Store) {
	repo := pgledger.Repository{Source: stores[0]}
	f := stage6{T: t, ctx: ctx, conn: conn, stores: stores, repo: repo, books: &ledger.Service{Tx: stores[0], Settings: repo, Accounts: repo,
		Categories: repo, Merchants: repo, Rules: repo, Transactions: repo, History: repo, Budgets: repo, Rates: repo, Summaries: repo}}
	must(t, postgres.Users{Store: stores[0]}.Upsert(ctx, domain.User{Sub: "admin-2", Username: domain.UserKkogu, DisplayName: "K", Role: domain.RoleJourneyAdmin,
		HomeTZ: "Asia/Tokyo", CreatedAt: time.Now()}))
	must(t, conn.QueryRow(ctx, "SELECT id FROM ledger_categories WHERE code='food.grocery'").Scan(&f.food))
	for name, c := range map[string]struct {
		sql  string
		want int
	}{
		"예약":      {"SELECT count(*) FROM schedules", 15},
		"켜진 예약":   {"SELECT count(*) FROM schedules WHERE enabled", 14},
		"알림 규칙":   {"SELECT count(*) FROM capture_rules", 1},
		"켜진 규칙":   {"SELECT count(*) FROM capture_rules WHERE enabled", 0},
		"명세서 형식":  {"SELECT count(*) FROM import_profiles WHERE builtin", 6},
		"모든 명세서형": {"SELECT count(*) FROM import_profiles", 6},
	} {
		if got := f.count(c.sql); got != c.want {
			t.Errorf("%s %d개, want %d", name, got, c.want)
		}
	}
	for name, run := range map[string]func(stage6){"Notices": checkNoticeStore, "Transactions": checkStage6Transactions, "Sources": checkStage6Sources,
		"Review": checkStage6Review, "Cleanup": checkStage6Cleanup, "Owners": checkStage6Owners} {
		t.Run(name, func(t *testing.T) { f := f; f.T = t; run(f) })
	}
}

// 메일의 중복 키는 사람마다 따로 확인하고, 사람을 지우면 그 사람이 뺀 정기 지출 후보도 지운다.
func checkStage6Owners(f stage6) {
	mails := pgmail.Store{Source: f.stores[0]}
	receive := func(owner string, keys ...string) bool {
		f.Helper()
		message := mailimport.NewMessage{ID: kitID(f.T), OwnerSub: owner, ReceivedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour)}
		for _, key := range keys {
			message.Keys = append(message.Keys, []byte(key))
		}
		created, err := mails.Create(f.ctx, message)
		must(f.T, err)
		f.Cleanup(func() { f.exec("DELETE FROM mail_messages WHERE id=$1", message.ID) })
		return created
	}
	if !receive("admin-1", "새 키", "옛 키") || !receive("admin-2", "새 키", "옛 키") {
		f.Error("상대가 받은 메일을 내 메일의 중복으로 봄")
	}
	if receive("admin-1", "새 키") || receive("admin-2", "다른 키", "새 키") {
		f.Error("같은 사람이 다시 받은 메일을 저장함")
	}

	// 사용자 이름은 두 사람만 쓸 수 있으므로 되돌릴 트랜잭션에서 제약을 풀고 세 번째 사람을 만든다.
	f.exec("BEGIN")
	defer f.exec("ROLLBACK")
	merchant := kitID(f.T)
	f.exec("ALTER TABLE users DROP CONSTRAINT users_username_check")
	f.exec("INSERT INTO users (sub,username,display_name) VALUES ('leaving','leaving','L')")
	f.exec("INSERT INTO merchants (id,name,name_norm) VALUES ($1,'시험 구독','시험구독')", merchant)
	f.exec("INSERT INTO recurring_dismissals (merchant_id,dismissed_by) VALUES ($1,'leaving')", merchant)
	f.exec("DELETE FROM users WHERE sub='leaving'")
	if n := f.count("SELECT count(*) FROM recurring_dismissals WHERE merchant_id=$1", merchant); n != 0 {
		f.Error("지운 사람의 기록이 남음")
	}
}

func checkNoticeStore(f stage6) {
	now := time.Now().UTC().Truncate(time.Microsecond)
	notice := func(sub, key string, kind notices.Kind, at time.Time) notices.Saved {
		return notices.Saved{ID: kitID(f.T), CreatedAt: at, Notice: notices.Notice{UserSub: sub, Kind: kind, DedupKey: key, Link: "/ledger",
			Params: map[string]string{"month": "2027-01"}}}
	}
	// 두 파드가 같은 알림을 동시에 저장하거나 보내도 한 번이다.
	both := func(run func(pgnotices.Store) int) int {
		results := make([]int, 20)
		var wg sync.WaitGroup
		for i := range results {
			wg.Go(func() { results[i] = run(pgnotices.Store{Source: f.stores[i%2]}) })
		}
		wg.Wait()
		total := 0
		for _, result := range results {
			total += result
		}
		return total
	}
	if added := both(func(store pgnotices.Store) int {
		added, err := store.Insert(f.ctx, notice("admin-1", "weekly:1", notices.KindWeeklySummary, now))
		if err != nil {
			f.Error(err)
		}
		if added {
			return 1
		}
		return 0
	}); added != 1 {
		f.Errorf("%d번 저장", added)
	}
	store := pgnotices.Store{Source: f.stores[0]}
	insert := func(saved notices.Saved) domain.ID {
		f.Helper()
		if added, err := store.Insert(f.ctx, saved); err != nil || !added {
			f.Fatal(added, err)
		}
		return saved.ID
	}
	second := insert(notice("admin-1", "auto:1", notices.KindAutoConfirmed, now.Add(time.Second)))
	insert(notice("admin-1", "auto:late", notices.KindAutoConfirmed, now.Add(time.Minute)))
	read := insert(notice("admin-1", "auto:read", notices.KindAutoConfirmed, now))
	f.exec("UPDATE notifications SET read_at=now() WHERE id=$1", read)
	insert(notice("admin-2", "weekly:1", notices.KindWeeklySummary, now))

	window := notices.Selection{From: now, Until: now.Add(time.Minute)}
	if claimed := both(func(store pgnotices.Store) int {
		items, err := store.Claim(f.ctx, "admin-1", window, now)
		if err != nil {
			f.Error(err)
		}
		return len(items)
	}); claimed != 2 {
		f.Errorf("묶음에서 %d건을 보냄", claimed)
	}
	must(f.T, store.Release(f.ctx, "admin-1", []domain.ID{second}))
	must(f.T, store.Release(f.ctx, "admin-2", []domain.ID{second}))
	for name, c := range map[string]struct {
		user      string
		selection notices.Selection
		want      int
	}{
		"다른 종류":  {"admin-1", notices.Selection{Kind: notices.KindWeeklySummary, From: window.From, Until: window.Until}, 0},
		"끈 종류":   {"admin-1", notices.Selection{From: window.From, Until: window.Until, Muted: []notices.Kind{notices.KindAutoConfirmed}}, 0},
		"상대의 알림": {"admin-2", notices.Selection{ID: &second}, 0},
	} {
		if items, err := store.Claim(f.ctx, c.user, c.selection, now); err != nil || len(items) != c.want {
			f.Errorf("%s: %d건, %v", name, len(items), err)
		}
	}
	items, err := store.Claim(f.ctx, "admin-1", notices.Selection{ID: &second}, now)
	must(f.T, err)
	if len(items) != 1 || items[0].ID != second || items[0].Params["month"] != "2027-01" || items[0].Link != "/ledger" || items[0].Kind != notices.KindAutoConfirmed {
		f.Errorf("읽은 알림 %d건", len(items))
	}
}

func checkStage6Transactions(f stage6) {
	card := f.account("admin-1", "카드", ledger.VisibilityShared)
	rule := kitID(f.T)
	f.exec("INSERT INTO recurring_rules (id,name,rrule,account_id,amount_minor,currency,created_by) VALUES ($1,'월세','FREQ=MONTHLY',$2,80000,'JPY','admin-1')", rule, card)
	due := domain.Date("2027-01-27")
	recurring := func(in *ledger.TransactionInput) { in.RecurringID, in.RecurringOn = &rule, &due }
	tx := f.spend("admin-1", card, ledger.TypeExpense, 80000, recurring)
	if tx.RecurringID == nil || *tx.RecurringID != rule || tx.RecurringOn == nil || *tx.RecurringOn != due {
		f.Fatal("정기 지출과 예정일을 읽지 못함")
	}
	// 거래 날짜를 고쳐도 예정일은 남고, 같은 회차는 두 번 저장되지 않는다.
	moved := time.Now().AddDate(0, 0, -3)
	tx, err := f.books.Patch(f.ctx, "admin-2", tx.ID, ledger.TransactionPatch{Version: tx.Version, OccurredAt: &moved})
	must(f.T, err)
	if tx.RecurringOn == nil || *tx.RecurringOn != due {
		f.Error("수정한 뒤 예정일이 바뀜")
	}
	again := ledger.TransactionInput{ID: kitID(f.T), Type: ledger.TypeExpense, OccurredAt: time.Now(), OccurredTZ: "Asia/Tokyo",
		Total: tx.Total, AccountID: &card, CategoryID: &f.food}
	recurring(&again)
	if _, err := f.books.Create(f.ctx, "admin-1", again); !errors.Is(err, domain.ErrAlreadyExists) {
		f.Errorf("같은 회차: %v", err)
	}

	// 보증 기간이 남은 거래만 만료일 순서로 나누어 읽는다.
	var want []domain.ID
	for _, days := range []int{0, 30, 30, 400} {
		until := domain.Date(time.Now().In(tokyo).AddDate(0, 0, days).Format(time.DateOnly))
		want = append(want, f.spend("admin-1", card, ledger.TypeExpense, 1000, func(in *ledger.TransactionInput) { in.WarrantyUntil = &until }).ID)
	}
	expired := domain.Date(time.Now().In(tokyo).AddDate(0, 0, -1).Format(time.DateOnly))
	f.spend("admin-1", card, ledger.TypeExpense, 1000, func(in *ledger.TransactionInput) { in.WarrantyUntil = &expired })
	private := ledger.VisibilityPrivate
	later := domain.Date("2099-01-01")
	f.spend("admin-2", card, ledger.TypeExpense, 1000, func(in *ledger.TransactionInput) { in.WarrantyUntil, in.Visibility = &later, &private })
	var got []domain.ID
	limit := 3
	query := ledger.TransactionQuery{HasWarranty: true, PageRequest: ports.PageRequest{Limit: &limit}}
	for {
		page, err := f.books.ListTransactions(f.ctx, "admin-1", query)
		must(f.T, err)
		if page.Totals.Count != len(want) {
			f.Errorf("보증 거래 %d건", page.Totals.Count)
		}
		for _, item := range page.Items {
			got = append(got, item.ID)
		}
		if page.NextCursor == nil {
			break
		}
		query.Cursor = page.NextCursor
	}
	if !slices.Equal(got, want) {
		f.Errorf("보증 기간 순서 %v, want %v", got, want)
	}
}

var tokyo = time.FixedZone("Asia/Tokyo", 9*60*60)

func checkStage6Sources(f stage6) {
	card := f.account("admin-1", "공동 카드", ledger.VisibilityShared)
	hidden := f.account("admin-1", "비공개 카드", ledger.VisibilityPrivate)
	balance := f.account("admin-1", "잔액만", ledger.VisibilityBalanceOnly)

	// 잔액만 공개한 계정의 정기 지출과 카드 대금은 주인만 본다.
	rule, statement := kitID(f.T), kitID(f.T)
	f.exec(`INSERT INTO recurring_rules (id,name,type,rrule,account_id,to_account_id,amount_minor,currency,created_by)
		VALUES ($1,'이체','transfer','FREQ=MONTHLY',$2,$3,5000,'JPY','admin-1'),($4,'구독','expense','FREQ=MONTHLY',$5,NULL,900,'JPY','admin-1')`,
		rule, card, hidden, kitID(f.T), balance)
	f.exec("INSERT INTO card_statements (id,account_id,period_end,due_on) VALUES ($1,$2,'2027-01-10','2027-01-27'),($3,$4,'2027-01-10','2027-01-27')",
		statement, card, kitID(f.T), balance)
	for _, table := range []string{"recurring_rules", "card_statements"} {
		if got := f.count("SELECT count(*) FROM "+table+" WHERE account_id=$1 AND visible_to='admin-1'", balance); got != 1 {
			f.Errorf("%s: 잔액만 공개한 계정의 행 %d개가 가려짐", table, got)
		}
	}
	posted := f.spend("admin-1", card, ledger.TypeExpense, 4800, func(in *ledger.TransactionInput) { in.RecurringID = &rule })
	private := ledger.VisibilityPrivate
	f.spend("admin-1", card, ledger.TypeExpense, 7000, func(in *ledger.TransactionInput) { in.RecurringID, in.Visibility = &rule, &private })
	mine, theirs := readSource(f, pgledger.RecurringSync, "admin-1", rule), readSource(f, pgledger.RecurringSync, "admin-2", rule)
	if mine.ToAccountID == nil || *mine.ToAccountID != hidden || mine.LastAmount == nil || mine.LastAmount.Minor != 7000 || mine.Amount.Minor != 5000 ||
		mine.Type != ledger.TypeTransfer || mine.HolidayShift != ledger.ShiftNone {
		f.Errorf("내 정기 지출이 다름")
	}
	if theirs.ToAccountID != nil || theirs.LastAmount == nil || *theirs.LastAmount != posted.Total {
		f.Errorf("상대에게 비공개 계정이나 거래의 금액을 보냄")
	}

	// 예정액 = 이용액 - 환불 + 할부 회차 + 아직 거래가 없는 수수료. 할부로 산 금액 전체는 넣지 않는다.
	lines := []ledger.Transaction{f.spend("admin-1", card, ledger.TypeExpense, 1200, nil), f.spend("admin-2", card, ledger.TypeRefund, 200, nil),
		f.spend("admin-1", card, ledger.TypeExpense, 500, nil)}
	bought := f.spend("admin-1", card, ledger.TypeExpense, 10000, nil)
	for _, tx := range append(slices.Clone(lines), bought) {
		f.exec("UPDATE ledger_entries SET statement_id=$2 WHERE transaction_id=$1", tx.ID, statement)
	}
	must(f.T, f.books.Delete(f.ctx, "admin-1", lines[2].ID))
	plan := kitID(f.T)
	f.exec("INSERT INTO installment_plans (id,purchase_transaction_id,account_id,total_minor,fee_minor,count,first_due) VALUES ($1,$2,$3,10000,150,3,'2027-01-27')", plan, bought.ID, card)
	f.exec(`INSERT INTO installment_charges (plan_id,seq,due_on,principal_minor,fee_minor,statement_id)
		VALUES ($1,1,'2027-01-27',3334,50,$2),($1,2,'2027-02-26',3333,50,NULL),($1,3,'2027-03-26',3333,50,NULL)`, plan, statement)
	expect := func(name string, want int64) {
		f.Helper()
		for _, sub := range []string{"admin-1", "admin-2"} {
			if got := readSource(f, pgledger.StatementSync, sub, statement); got.ExpectedMinor != want {
				f.Errorf("%s: %s의 예정액 %d, want %d", name, sub, got.ExpectedMinor, want)
			}
		}
	}
	expect("수수료 거래 전", 1200-200+3334+50)
	f.exec("UPDATE installment_charges SET fee_transaction_id=$2 WHERE plan_id=$1 AND seq=1", plan, posted.ID)
	expect("수수료 거래 뒤", 1200-200+3334)
	loaded, err := f.books.GetTransaction(f.ctx, "admin-2", bought.ID)
	must(f.T, err)
	if loaded.Installment == nil || *loaded.Installment != (ledger.Installment{Count: 3, FeeMinor: 150, FirstDue: "2027-01-27"}) {
		f.Errorf("거래의 할부 %+v", loaded.Installment)
	}
	payment := f.spend("admin-1", card, ledger.TypeExpense, 1, func(in *ledger.TransactionInput) { in.Visibility = &private })
	f.exec("UPDATE card_statements SET payment_transaction_id=$2,billed_minor=4300,state='paid' WHERE id=$1", statement, payment.ID)
	if got := readSource(f, pgledger.StatementSync, "admin-1", statement); got.PaymentTransactionID == nil || got.State != ledger.StatementPaid || *got.BilledMinor != 4300 {
		f.Error("카드 대금의 지불을 읽지 못함")
	}
	if got := readSource(f, pgledger.StatementSync, "admin-2", statement); got.PaymentTransactionID != nil {
		f.Error("상대에게 비공개 거래의 ID를 보냄")
	}

	goal := kitID(f.T)
	f.exec(`INSERT INTO savings_goals (id,name,target_minor,currency,due_on,account_id)
		VALUES ($1,'여행',100000,'JPY',(date_trunc('month',now() AT TIME ZONE 'Asia/Tokyo')+interval '3 months 14 days')::date,$2)`, goal, hidden)
	f.exec("INSERT INTO goal_entries (id,goal_id,amount_minor,added_on,added_by) VALUES ($1,$3,10000,'2027-01-01','admin-1'),($2,$3,-1000,'2027-01-02','admin-2')",
		kitID(f.T), kitID(f.T), goal)
	if got := readSource(f, pgledger.GoalSync, "admin-1", goal); got.SavedMinor != 9000 || got.NeededMonthlyMinor == nil || *got.NeededMonthlyMinor != 30334 || got.AccountID == nil {
		f.Errorf("적립 %d, 달마다 %v", got.SavedMinor, got.NeededMonthlyMinor)
	}
	if got := readSource(f, pgledger.GoalSync, "admin-2", goal); got.AccountID != nil || got.SavedMinor != 9000 {
		f.Error("상대에게 비공개 계정의 ID를 보냄")
	}
	for _, sql := range []string{"UPDATE savings_goals SET due_on='2026-01-01' WHERE id=$1", "UPDATE savings_goals SET due_on='2099-01-01',closed_at=now() WHERE id=$1",
		"UPDATE savings_goals SET due_on=NULL,closed_at=NULL WHERE id=$1"} {
		f.exec(sql, goal)
		if got := readSource(f, pgledger.GoalSync, "admin-1", goal); got.NeededMonthlyMinor != nil {
			f.Errorf("%s: 달마다 %d", sql, *got.NeededMonthlyMinor)
		}
	}

	f.exec("INSERT INTO transit_station_codes (region,line,station,name) VALUES (0,3,5,'시험역')")
	capture := kitID(f.T)
	f.exec(`INSERT INTO ledger_captures (id,source,dedup_key,owner_sub,account_id,amount_minor,currency,occurred_on,parsed)
		VALUES ($1,'nfc','stage6-sources','admin-1',$2,210,'JPY','2027-01-02',
			'{"from":{"region":0,"line":3,"station":5},"to":{"region":0,"line":3,"station":6},"balance_minor":1000}')`, capture, hidden)
	got := readSource(f, pgledger.CaptureSync, "admin-1", capture)
	if got.FromStation == nil || got.FromStation.Name == nil || *got.FromStation.Name != "시험역" || got.ToStation == nil || got.ToStation.Name != nil ||
		got.ToStation.Station != 6 || got.Amount == nil || got.Amount.Minor != 210 || got.OccurredOn == nil || got.Kind != ledger.CapturePayment || got.AccountID == nil {
		f.Errorf("교통카드의 결제가 다름")
	}
	f.exec("UPDATE ledger_captures SET parsed='{}' WHERE id=$1", capture)
	if got := readSource(f, pgledger.CaptureSync, "admin-1", capture); got.FromStation != nil || got.ToStation != nil {
		f.Error("역이 없는 결제에 역이 있다")
	}
	var ruleID domain.ID
	must(f.T, f.conn.QueryRow(f.ctx, "SELECT id FROM capture_rules").Scan(&ruleID))
	if got := readSource(f, pgledger.CaptureRuleSync, "admin-1", ruleID); got.Enabled || got.PackageName == "" || len(got.Spec) == 0 {
		f.Error("알림 규칙이 다름")
	}
}

// 한 거래에 붙은 영수증, 결제, 거래는 확인함과 월 요약에서 모두 한 번만 센다.
func checkStage6Review(f stage6) {
	card := f.account("admin-1", "확인 카드", ledger.VisibilityShared)
	review := pgreview.Repository{Source: f.stores[0]}
	day := domain.Date(time.Now().In(tokyo).Format(time.DateOnly))
	summary := func(sub string) int {
		f.Helper()
		figures, err := f.repo.MonthFigures(f.ctx, sub, ledger.MonthRange{From: day, To: day, PreviousFrom: "2026-01-01", PreviousTo: "2026-01-02", HistoryFrom: "2026-01-01", Today: day})
		must(f.T, err)
		return figures.ReviewCount
	}
	before := map[string]int{"admin-1": summary("admin-1"), "admin-2": summary("admin-2")}
	check := func(name, sub string, want map[receipts.ReviewKind]int, added int) receipts.ReviewPage {
		f.Helper()
		page, err := review.ReviewItems(f.ctx, sub, receipts.ReviewQuery{})
		must(f.T, err)
		for _, kind := range []receipts.ReviewKind{receipts.ReviewBooking, receipts.ReviewCapture, receipts.ReviewTransaction, receipts.ReviewReceipt} {
			if got, ok := page.Counts[kind]; !ok || got != want[kind] {
				f.Errorf("%s: %s의 %s %d건, want %d", name, sub, kind, got, want[kind])
			}
		}
		if got := summary(sub) - before[sub]; got != added {
			f.Errorf("%s: %s의 월 요약 %d건, want %d", name, sub, got, added)
		}
		return page
	}
	tx := f.spend("admin-1", card, ledger.TypeExpense, 1500, func(in *ledger.TransactionInput) {
		needed := ledger.ReviewNeeded
		in.ReviewState = &needed
	})
	capture := kitID(f.T)
	f.exec(`INSERT INTO ledger_captures (id,source,dedup_key,owner_sub,amount_minor,currency,merchant_text,occurred_on,state,transaction_id)
		VALUES ($1,'csv','stage6-review','admin-1',1500,'JPY','시험 상점','2027-01-02','waiting',$2)`, capture, tx.ID)
	check("연결을 기다리는 결제", "admin-1", map[receipts.ReviewKind]int{receipts.ReviewTransaction: 1}, 1)
	f.exec("UPDATE ledger_captures SET review_at=now() WHERE id=$1", capture)
	page := check("확인할 결제", "admin-1", map[receipts.ReviewKind]int{receipts.ReviewCapture: 1}, 1)
	for _, item := range page.Items {
		if item.ID == capture && (item.Title != "시험 상점" || item.Amount == nil || item.Amount.Minor != 1500 || item.OccurredAt == nil ||
			!item.OccurredAt.Equal(time.Date(2027, 1, 2, 0, 0, 0, 0, tokyo))) {
			f.Errorf("결제 항목이 다름")
		}
	}
	check("상대의 결제", "admin-2", map[receipts.ReviewKind]int{receipts.ReviewTransaction: 1}, 1)

	scan := kitID(f.T)
	f.exec(`INSERT INTO receipt_scans (id,source,owner_sub,visibility,state,raw_result,booking_action,booking_state)
		VALUES ($1,'email','admin-1','shared','done','{"booking":{"title":"시험 호텔","place_name":"시험 장소","start_at":"2027-02-01T06:00:00Z"}}','create','open')`, scan)
	f.exec(`INSERT INTO receipts (id,scan_id,seq,owner_sub,visibility,transaction_id,merchant_name,total_minor,currency,issued_on,review_state)
		VALUES ($1,$2,1,'admin-1','shared',$3,'가게',1500,'JPY','2027-01-02','needs_review')`, kitID(f.T), scan, tx.ID)
	for _, sub := range []string{"admin-1", "admin-2"} {
		page = check("영수증과 예약", sub, map[receipts.ReviewKind]int{receipts.ReviewBooking: 1, receipts.ReviewReceipt: 1}, 1)
		found := false
		for _, item := range page.Items {
			if item.Kind == receipts.ReviewBooking {
				found = item.ID == scan && item.Title == "시험 호텔" && item.Subtitle != nil && *item.Subtitle == "시험 장소" && item.OccurredAt != nil && item.Amount == nil
			}
		}
		if !found {
			f.Errorf("%s: 예약 항목이 다름", sub)
		}
	}
	f.exec("UPDATE receipt_scans SET booking_state='dismissed' WHERE id=$1", scan)
	f.exec("UPDATE receipts SET review_state='confirmed' WHERE scan_id=$1", scan)
	f.exec("UPDATE ledger_captures SET state='accepted' WHERE id=$1", capture)
	f.exec("UPDATE ledger_transactions SET review_state='confirmed' WHERE id=$1", tx.ID)
	check("모두 처리한 뒤", "admin-1", nil, 0)
}

// 보관 기간이 지난 원문만 비우고 읽은 결과는 남긴다.
func checkStage6Cleanup(f stage6) {
	card := f.account("admin-1", "정리 카드", ledger.VisibilityShared)
	for _, days := range []int{-1, 1} {
		f.exec(`INSERT INTO ledger_captures (id,source,dedup_key,owner_sub,raw_enc,raw_key_id,raw_expires_at) VALUES ($1,'csv',$2,'admin-1','x','k',now()+make_interval(days=>$3))`,
			kitID(f.T), []byte{6, byte(days + 1)}, days)
		f.exec(`INSERT INTO mail_messages (id,message_key,owner_sub,subject_enc,raw_enc,raw_key_id,raw_expires_at,received_at)
			VALUES ($1,$2,'admin-1','s','x','k',now()+make_interval(days=>$3),now())`, kitID(f.T), []byte{6, byte(days + 1)}, days)
		for _, state := range []string{"previewed", "done"} {
			f.exec(`INSERT INTO ledger_imports (id,owner_sub,account_id,encoding,sha256,raw_enc,raw_key_id,raw_expires_at,state)
				VALUES ($1,'admin-1',$2,'utf-8','h','x','k',now()+make_interval(days=>$3),$4)`, kitID(f.T), card, days, state)
		}
	}
	f.exec(`INSERT INTO budget_forecasts (user_sub,on_date,month,forecast_minor_jpy,budget_minor_jpy)
		SELECT 'admin-1',current_date-d,'2027-01-01',1,1 FROM unnest(ARRAY[1,62]) AS d`)
	removed, err := postgres.System{Store: f.stores[0]}.PurgeRows(f.ctx, time.Now())
	must(f.T, err)
	for table, want := range map[string]int64{"ledger_captures.raw_enc": 1, "mail_messages.raw_enc": 1, "ledger_imports.raw_enc": 1, "ledger_imports": 1, "budget_forecasts": 1} {
		if removed[table] != want {
			f.Errorf("%s %d건 정리, want %d", table, removed[table], want)
		}
	}
	for name, c := range map[string]struct {
		sql  string
		want int
	}{
		"남은 메일":        {"SELECT count(*) FROM mail_messages", 2},
		"원문과 제목이 빈 메일": {"SELECT count(*) FROM mail_messages WHERE raw_enc IS NULL AND raw_key_id IS NULL AND subject_enc IS NULL", 1},
		"남은 명세서":       {"SELECT count(*) FROM ledger_imports", 3},
		"원문이 있는 명세서":   {"SELECT count(*) FROM ledger_imports WHERE raw_enc IS NOT NULL", 2},
		"남은 예상":        {"SELECT count(*) FROM budget_forecasts", 1},
	} {
		if got := f.count(c.sql); got != c.want {
			f.Errorf("%s %d건, want %d", name, got, c.want)
		}
	}
}
