package ledger

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

func (m *planMemory) InstallmentPlan(_ context.Context, purchaseID domain.ID) (*InstallmentPlan, error) {
	if plan, ok := m.plans[purchaseID]; ok {
		return &plan, nil
	}
	return nil, nil
}
func (m *planMemory) SaveInstallmentPlan(_ context.Context, plan InstallmentPlan) error {
	old := m.plans[plan.PurchaseID]
	for i := range min(len(old.Charges), len(plan.Charges)) {
		plan.Charges[i].Paid, plan.Charges[i].FeeTransactionID, plan.Charges[i].FeeState = old.Charges[i].Paid, old.Charges[i].FeeTransactionID, old.Charges[i].FeeState
	}
	m.plans[plan.PurchaseID] = plan
	m.attach(plan.PurchaseID, &Installment{Count: plan.Count, FeeMinor: plan.FeeMinor, FirstDue: plan.FirstDue})
	return nil
}
func (m *planMemory) DeleteInstallmentPlan(_ context.Context, id domain.ID) error {
	for purchase, plan := range m.plans {
		if plan.ID == id {
			delete(m.plans, purchase)
			m.attach(purchase, nil)
		}
	}
	return nil
}
func (m *planMemory) attach(id domain.ID, plan *Installment) {
	tx := m.world.transactions[id]
	tx.Installment = plan
	m.world.transactions[id] = tx
}

// DropInstallmentFees는 PG의 문장과 같은 일을 한다. 구매와 함께 지운 수수료는 그대로 둔다.
func (m *planMemory) DropInstallmentFees(context.Context) error {
	for purchase, plan := range m.plans {
		for i, charge := range plan.Charges {
			if charge.FeeTransactionID == nil {
				continue
			}
			fee, bought := m.world.transactions[*charge.FeeTransactionID], m.world.transactions[purchase]
			if fee.DeletedAt == nil || bought.DeletedAt != nil && bought.DeletedAt.Equal(*fee.DeletedAt) {
				continue
			}
			plan.FeeMinor -= charge.FeeMinor
			plan.Charges[i].FeeMinor, plan.Charges[i].FeeTransactionID, plan.Charges[i].FeeState = 0, nil, FeeDropped
		}
		m.plans[purchase] = plan
		m.attach(purchase, &Installment{Count: plan.Count, FeeMinor: plan.FeeMinor, FirstDue: plan.FirstDue})
	}
	return nil
}
func (m *planMemory) SetInstallmentFeeState(_ context.Context, planID domain.ID, seqs []int, state FeeState) error {
	for _, plan := range m.plans {
		for _, seq := range seqs {
			if plan.ID == planID {
				plan.Charges[seq-1].FeeState = state
			}
		}
	}
	return nil
}
func (m *planMemory) DueInstallmentFees(_ context.Context, today domain.Date) ([]InstallmentFee, error) {
	var due []InstallmentFee
	for purchase, plan := range m.plans {
		for _, charge := range plan.Charges {
			if charge.DueOn <= today && charge.FeeMinor > 0 && charge.FeeTransactionID == nil {
				due = append(due, InstallmentFee{purchase, charge.Seq, m.world.transactions[purchase].CreatedBy})
			}
		}
	}
	return due, nil
}
func (m *planMemory) RecordInstallmentFee(_ context.Context, planID domain.ID, seq int, id domain.ID) error {
	for _, plan := range m.plans {
		if plan.ID == planID {
			plan.Charges[seq-1].FeeTransactionID = &id
		}
	}
	return nil
}

func installmentWorld(t *testing.T) (*planWorld, func(Installment) Transaction) {
	w := newPlanWorld(t)
	w.service.Installments = w.plans
	fee := txID(t)
	w.categories[fee] = Category{ID: fee, Code: codeFee, Flow: FlowExpense}
	return w, func(plan Installment) Transaction {
		t.Helper()
		in := w.input(TypeExpense, 10000)
		in.Installment = &plan
		return w.create(userA, in)
	}
}

func TestSaveInstallment(t *testing.T) {
	w, buy := installmentWorld(t)
	tx := buy(Installment{Count: 3, FeeMinor: 300, FirstDue: "2026-06-27"})
	sum := func() (principal, fee int64) {
		for _, charge := range w.repo.plans[tx.ID].Charges {
			principal, fee = principal+charge.PrincipalMinor, fee+charge.FeeMinor
		}
		return principal, fee
	}
	if principal, fee := sum(); principal != 10000 || fee != 300 || tx.Installment == nil || len(w.repo.plans[tx.ID].Charges) != 3 {
		t.Fatalf("원금 %d, 수수료 %d", principal, fee)
	}
	// 금액이 바뀌면 원금의 합도 다시 맞춘다.
	tx, err := w.patch(userA, tx, TransactionPatch{Total: &money.Money{Minor: 12345, Currency: "JPY"}})
	if principal, _ := sum(); err != nil || principal != 12345 {
		t.Fatalf("바꾼 원금 %d, %v", principal, err)
	}
	for name, plan := range map[string]Installment{
		"1회":         {Count: 1, FirstDue: "2026-06-27"},
		"61회":        {Count: 61, FirstDue: "2026-06-27"},
		"음수 수수료":     {Count: 3, FeeMinor: -1, FirstDue: "2026-06-27"},
		"산 날 전의 출금일": {Count: 3, FirstDue: "2026-05-01"},
		"잘못된 날짜":     {Count: 3, FirstDue: "2026-06-31"},
	} {
		if _, err := w.patch(userA, w.transactions[tx.ID], TransactionPatch{Installment: change(plan)}); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
	tx = w.transactions[tx.ID]
	if _, err := w.patch(userA, tx, TransactionPatch{Installment: ports.PatchField[Installment]{Set: true}}); err != nil || len(w.repo.plans) != 0 {
		t.Fatalf("할부 해제: %v", err)
	}
	// 신용카드 한 장으로 낸 지출만 나눌 수 있다.
	plan := Installment{Count: 3, FirstDue: "2026-06-27"}
	in := w.input(TypeExpense, 10000)
	in.Installment, in.AccountID = &plan, &w.bank
	if _, err := w.service.Create(t.Context(), userA, in); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("은행 계정: %v", err)
	}
	in = w.input(TypeExpense, 10000)
	in.Installment, in.AccountID, in.Entries = &plan, nil, []EntryInput{{AccountID: w.card, AmountMinor: -5000}, {AccountID: w.joint, AmountMinor: -5000}}
	if _, err := w.service.Create(t.Context(), userA, in); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("카드 두 장: %v", err)
	}
	in = w.input(TypeRefund, 10000)
	in.Installment = &plan
	if _, err := w.service.Create(t.Context(), userA, in); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("환불: %v", err)
	}
}

func TestInstallmentFees(t *testing.T) {
	w, buy := installmentWorld(t)
	tx := buy(Installment{Count: 3, FeeMinor: 305, FirstDue: "2026-06-27"})
	count := func() (fees int, minor int64) {
		for _, other := range w.transactions {
			if other.ID != tx.ID && other.DeletedAt == nil {
				fees, minor = fees+1, minor+other.Total.Minor
				if other.Type != TypeExpense || w.categories[other.Splits[0].CategoryID].Code != codeFee || other.Scope != tx.Scope || other.Entries[0].AccountID != w.card {
					t.Errorf("수수료 거래 %+v", other)
				}
			}
		}
		return fees, minor
	}
	for _, step := range []struct {
		on    string
		fees  int
		minor int64
	}{{"2026-06-26", 0, 0}, {"2026-06-27", 1, 103}, {"2026-06-28", 1, 103}, {"2026-09-01", 3, 305}} {
		w.on(step.on)
		if err := w.run(StatementsJob); err != nil {
			t.Fatal(err)
		}
		if fees, minor := count(); fees != step.fees || minor != step.minor {
			t.Fatalf("%s: 수수료 %d건 %d", step.on, fees, minor)
		}
	}
	// 낸 회차가 있으면 회차를 줄일 수 없다. 할부를 없애면 수수료 거래도 지운다.
	if _, err := w.patch(userA, w.transactions[tx.ID], TransactionPatch{Installment: change(Installment{Count: 2, FeeMinor: 305, FirstDue: "2026-06-27"})}); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("낸 회차보다 적은 횟수: %v", err)
	}
	if _, err := w.patch(userA, w.transactions[tx.ID], TransactionPatch{Installment: ports.PatchField[Installment]{Set: true}}); err != nil {
		t.Fatal(err)
	}
	if fees, _ := count(); fees != 0 {
		t.Errorf("남은 수수료 %d건", fees)
	}
}

func TestInstallmentKeepsPaidCharges(t *testing.T) {
	w, buy := installmentWorld(t)
	tx := buy(Installment{Count: 3, FirstDue: "2026-06-27"})
	w.repo.plans[tx.ID].Charges[0].Paid = true
	if _, err := w.patch(userA, tx, TransactionPatch{Total: &money.Money{Minor: 12000, Currency: "JPY"}}); err != nil {
		t.Fatal(err)
	}
	charges := w.repo.plans[tx.ID].Charges
	if charges[0].PrincipalMinor != 3334 || charges[1].PrincipalMinor != 4333 || charges[2].PrincipalMinor != 4333 {
		t.Fatalf("%+v", charges)
	}
}

// 상대의 비공개 카드로 낸 공동 거래는 날짜만 고칠 수 있고 할부의 조건은 바꿀 수 없다.
func TestInstallmentOnHiddenCard(t *testing.T) {
	for name, card := range map[string]func(*planWorld) domain.ID{"비공개": func(w *planWorld) domain.ID { return w.secret }, "잔액 공개": func(w *planWorld) domain.ID { return w.partial }} {
		t.Run(name, func(t *testing.T) { testHiddenCard(t, card) })
	}
}

func testHiddenCard(t *testing.T, card func(*planWorld) domain.ID) {
	w, _ := installmentWorld(t)
	terms := Installment{Count: 3, FeeMinor: 300, FirstDue: "2026-06-27"}
	in := w.input(TypeExpense, 10000)
	in.AccountID, in.Scope, in.Installment = pointer(card(w)), pointer(ScopeShared), &terms
	tx := w.create(userA, in)
	for name, patch := range map[string]ports.PatchField[Installment]{
		"횟수":  change(Installment{Count: 6, FeeMinor: 300, FirstDue: "2026-06-27"}),
		"수수료": change(Installment{Count: 3, FeeMinor: 9000, FirstDue: "2026-06-27"}),
		"해제":  {Set: true},
	} {
		if _, err := w.patch(userB, w.transactions[tx.ID], TransactionPatch{Installment: patch}); !errors.Is(err, domain.ErrForbidden) {
			t.Errorf("%s: %v", name, err)
		}
	}
	at := tx.OccurredAt.AddDate(0, 0, 1)
	if _, err := w.patch(userB, w.transactions[tx.ID], TransactionPatch{OccurredAt: &at}); err != nil {
		t.Errorf("날짜: %v", err)
	}
}

func TestInstallmentAudience(t *testing.T) {
	w, buy := installmentWorld(t)
	w.service.AudienceChanged = w.plans.InstallmentAudienceChanged
	tx := buy(Installment{Count: 3, FeeMinor: 300, FirstDue: "2026-06-27"})
	w.on("2026-07-27")
	if err := w.run(StatementsJob); err != nil {
		t.Fatal(err)
	}
	for _, want := range []Visibility{VisibilityPrivate, VisibilityShared} {
		if _, err := w.patch(userA, w.transactions[tx.ID], TransactionPatch{Visibility: &want}); err != nil {
			t.Fatal(err)
		}
		if len(w.transactions) != 3 {
			t.Fatalf("거래 %d건", len(w.transactions))
		}
		for _, other := range w.transactions {
			if other.Visibility != want {
				t.Errorf("%s로 바꾼 뒤 수수료는 %s", want, other.Visibility)
			}
		}
	}
}

// fees는 구매가 아닌 거래 가운데 지출로 세는 수수료이다.
func (w *planWorld) fees(purchase domain.ID) (count int, minor int64) {
	for _, other := range w.transactions {
		if other.ID != purchase && other.DeletedAt == nil && other.Status != StatusVoided {
			count, minor = count+1, minor+other.Total.Minor
		}
	}
	return count, minor
}

// 구매를 취소하거나 지우면 이미 만든 수수료도 지출에서 빼고, 되돌리면 함께 되돌린다.
func TestInstallmentFeesFollowPurchase(t *testing.T) {
	status := func(to TransactionStatus) func(*planWorld, Transaction) error {
		return func(w *planWorld, tx Transaction) error {
			_, err := w.patch(userA, tx, TransactionPatch{Status: &to})
			return err
		}
	}
	batch := func(action BatchAction) func(*planWorld, Transaction) error {
		return func(w *planWorld, tx Transaction) error {
			// 수수료도 함께 고른 경우이다. 구매를 먼저 처리해도 수수료의 버전이 어긋나지 않아야 한다.
			items := []VersionedID{{tx.ID, tx.Version}}
			for _, other := range w.transactions {
				if other.ID != tx.ID {
					items = append(items, VersionedID{other.ID, other.Version})
				}
			}
			result, err := w.service.BatchTransactions(w.Context(), userA, BatchRequest{Action: action, Items: items})
			if err == nil && len(result.Succeeded) != len(items) {
				w.Errorf("처리한 거래 %d건, 고른 거래 %d건", len(result.Succeeded), len(items))
			}
			return err
		}
	}
	restore := func(w *planWorld, tx Transaction) error {
		_, err := w.service.BatchTransactions(w.Context(), userA, BatchRequest{Action: BatchRestore, Items: []VersionedID{{tx.ID, tx.Version}}})
		return err
	}
	remove := func(w *planWorld, tx Transaction) error { return w.service.Delete(w.Context(), userA, tx.ID) }
	for name, step := range map[string]struct {
		out, back func(*planWorld, Transaction) error
	}{
		"취소":    {status(StatusVoided), status(StatusPosted)},
		"삭제":    {remove, restore},
		"묶음 삭제": {batch(BatchDelete), batch(BatchRestore)},
	} {
		t.Run(name, func(t *testing.T) {
			w, buy := installmentWorld(t)
			tx := buy(Installment{Count: 3, FeeMinor: 300, FirstDue: "2026-06-27"})
			w.on("2026-07-27")
			if err := w.run(StatementsJob); err != nil {
				t.Fatal(err)
			}
			w.touched = nil
			if err := step.out(w, w.transactions[tx.ID]); err != nil {
				t.Fatal(err)
			}
			if count, _ := w.fees(tx.ID); count != 0 {
				t.Fatalf("남은 수수료 %d건", count)
			}
			if len(w.touched) != 1 || !slices.Contains(w.touched[0], w.card) {
				t.Errorf("잔액을 알린 계정 %v", w.touched)
			}
			if err := w.run(StatementsJob); err != nil { // 없앤 구매의 수수료를 다시 만들지 않는다
				t.Fatal(err)
			}
			if count, _ := w.fees(tx.ID); count != 0 {
				t.Fatalf("다시 만든 수수료 %d건", count)
			}
			if err := step.back(w, w.transactions[tx.ID]); err != nil {
				t.Fatal(err)
			}
			if count, minor := w.fees(tx.ID); count != 2 || minor != 200 || len(w.transactions) != 3 {
				t.Fatalf("되돌린 수수료 %d건 %d, 거래 %d건", count, minor, len(w.transactions))
			}
		})
	}
	t.Run("사람이 따로 취소한 수수료", func(t *testing.T) {
		w, buy := installmentWorld(t)
		tx := buy(Installment{Count: 3, FeeMinor: 300, FirstDue: "2026-06-27"})
		w.on("2026-07-27")
		if err := w.run(StatementsJob); err != nil {
			t.Fatal(err)
		}
		own := w.transactions[*w.repo.plans[tx.ID].Charges[0].FeeTransactionID]
		if err := status(StatusVoided)(w, own); err != nil {
			t.Fatal(err)
		}
		for _, to := range []TransactionStatus{StatusVoided, StatusPosted} {
			if err := status(to)(w, w.transactions[tx.ID]); err != nil {
				t.Fatal(err)
			}
		}
		if count, minor := w.fees(tx.ID); count != 1 || minor != 100 || w.transactions[own.ID].Status != StatusVoided {
			t.Fatalf("되돌린 수수료 %d건 %d", count, minor)
		}
	})
}

// 사람이 지운 수수료는 구매를 고쳐 회차를 다시 계산해도 다시 만들지 않는다.
func TestDroppedFeeStaysDropped(t *testing.T) {
	w, buy := installmentWorld(t)
	tx := buy(Installment{Count: 3, FeeMinor: 300, FirstDue: "2026-06-27"})
	w.on("2026-06-27")
	if err := w.run(StatementsJob); err != nil {
		t.Fatal(err)
	}
	if err := w.service.Delete(t.Context(), userA, *w.repo.plans[tx.ID].Charges[0].FeeTransactionID); err != nil {
		t.Fatal(err)
	}
	check := func(step string, count int, minor int64) {
		t.Helper()
		if err := w.run(StatementsJob); err != nil {
			t.Fatal(err)
		}
		if gotCount, gotMinor := w.fees(tx.ID); gotCount != count || gotMinor != minor {
			t.Fatalf("%s: 수수료 %d건 %d", step, gotCount, gotMinor)
		}
	}
	check("지운 뒤", 0, 0)
	if plan := w.repo.plans[tx.ID]; plan.FeeMinor != 200 || w.transactions[tx.ID].Installment.FeeMinor != 200 {
		t.Fatalf("할부의 수수료 %d", plan.FeeMinor)
	}
	at := w.transactions[tx.ID].OccurredAt.Add(-24 * time.Hour)
	if _, err := w.patch(userA, w.transactions[tx.ID], TransactionPatch{OccurredAt: &at}); err != nil {
		t.Fatal(err)
	}
	check("구매 날짜를 고친 뒤", 0, 0)
	if _, err := w.patch(userA, w.transactions[tx.ID], TransactionPatch{Total: &money.Money{Minor: 12000, Currency: "JPY"}}); err != nil {
		t.Fatal(err)
	}
	charges := w.repo.plans[tx.ID].Charges
	if charges[0].PrincipalMinor != 3334 || charges[0].FeeMinor != 0 || charges[1].FeeMinor != 100 || charges[2].FeeMinor != 100 {
		t.Fatalf("회차 %+v", charges)
	}
	w.on("2026-08-27")
	check("남은 회차", 2, 200)
}

// 상대가 공개하지 않은 카드의 할부는 조건을 받지 못해도 회차를 다시 계산하고, 바꾸거나 없앨 수 없다.
func TestHiddenInstallment(t *testing.T) {
	w, _ := installmentWorld(t)
	in := w.input(TypeExpense, 10000)
	in.AccountID, in.Scope, in.Visibility = &w.secret, pointer(ScopeShared), pointer(VisibilityShared)
	in.Installment = &Installment{Count: 3, FeeMinor: 300, FirstDue: "2026-06-27"}
	tx := w.create(userA, in)
	w.on("2026-06-27")
	if err := w.run(StatementsJob); err != nil {
		t.Fatal(err)
	}
	hide := func() Transaction { // 상대가 읽은 거래이다
		seen := w.transactions[tx.ID]
		seen.Installment, seen.HiddenInstallment = nil, true
		w.transactions[tx.ID] = seen
		return seen
	}
	for name, patch := range map[string]ports.PatchField[Installment]{"바꿈": change(*in.Installment), "해제": {Set: true}} {
		if _, err := w.patch(userB, hide(), TransactionPatch{Installment: patch}); !errors.Is(err, domain.ErrForbidden) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// 계정을 자기 카드로 바꾸면 가려 둔 조건이 자기 할부로 옮겨져 보인다
	own := Account{ID: txID(t), OwnerSub: pointer(userB), Kind: AccountCreditCard, Name: "상대 카드", Currency: "JPY", Visibility: VisibilityShared, Version: 1}
	w.accounts[own.ID] = own
	if moved, err := w.patch(userB, hide(), TransactionPatch{AccountID: &own.ID}); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("계정을 바꿈: %v, 응답의 할부 %v", err, moved.Installment)
	}
	saved, err := w.patch(userB, hide(), TransactionPatch{Status: pointer(StatusVoided)})
	if err != nil || saved.Installment != nil {
		t.Fatalf("취소: %v, 응답의 할부 %v", err, saved.Installment)
	}
	if count, _ := w.fees(tx.ID); count != 0 {
		t.Errorf("남은 수수료 %d건", count)
	}
}
