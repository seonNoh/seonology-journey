package ledger

import (
	"context"
	"errors"
	"testing"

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
		plan.Charges[i].Paid, plan.Charges[i].FeeTransactionID = old.Charges[i].Paid, old.Charges[i].FeeTransactionID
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
func (m *planMemory) DropInstallmentFees(context.Context) error { return nil }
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
