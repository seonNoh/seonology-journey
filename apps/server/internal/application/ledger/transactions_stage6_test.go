package ledger

import (
	"context"
	"errors"
	"slices"
	"testing"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// planned는 할부를 저장할 때 받은 값을 기록한다.
type planned struct {
	calls   []*Installment
	changes [][2]TransactionStatus
	err     error
}

func (p *planned) SaveInstallment(_ context.Context, _ string, _ Transaction, in *Installment) (*Installment, error) {
	p.calls = append(p.calls, in)
	return in, p.err
}

func (p *planned) SplitAgain(_ context.Context, _ string, saved Transaction) error {
	p.calls = append(p.calls, saved.Installment)
	return p.err
}

func (p *planned) PurchaseChanged(_ context.Context, _ string, before, after Transaction) ([]domain.ID, error) {
	if before.Status != after.Status {
		p.changes = append(p.changes, [2]TransactionStatus{before.Status, after.Status})
	}
	return nil, p.err
}

func TestRecurringFields(t *testing.T) {
	w := newWorld(t)
	rule, statement := txID(t), txID(t)
	in := w.input(TypeExpense, 1000)
	in.RecurringID, in.RecurringOn, in.StatementID = &rule, pointer(domain.Date("2026-05-10")), &statement
	tx := w.create(userA, in)
	if *tx.RecurringID != rule || *tx.RecurringOn != "2026-05-10" || *tx.StatementID != statement {
		t.Fatal("규칙, 예정일, 카드 대금을 저장하지 않았다")
	}
	// 다른 칸을 고쳐도 남는다.
	tx, err := w.patch(userA, tx, TransactionPatch{Total: &money.Money{Minor: 1200, Currency: "JPY"}})
	if err != nil || tx.RecurringID == nil || tx.RecurringOn == nil || tx.StatementID == nil {
		t.Fatalf("수정한 뒤: %v", err)
	}
	// 규칙을 떼면 예정일도 지운다.
	tx, err = w.patch(userA, tx, TransactionPatch{RecurringID: ports.PatchField[domain.ID]{Set: true}})
	if err != nil || tx.RecurringID != nil || tx.RecurringOn != nil || tx.StatementID == nil {
		t.Fatalf("규칙을 뗀 뒤: %v", err)
	}
	for name, edit := range map[string]func(*TransactionInput){
		"규칙 없는 예정일": func(in *TransactionInput) { in.RecurringOn = pointer(domain.Date("2026-05-10")) },
		"잘못된 예정일":   func(in *TransactionInput) { in.RecurringID, in.RecurringOn = &rule, pointer(domain.Date("2026-02-30")) },
	} {
		in := w.input(TypeExpense, 1000)
		edit(&in)
		if _, err := w.service.Create(t.Context(), userA, in); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestInstallmentCalls(t *testing.T) {
	w := newWorld(t)
	plan := Installment{Count: 3, FeeMinor: 300, FirstDue: "2026-06-26"}
	in := w.input(TypeExpense, 10000)
	in.Installment = &plan
	if _, err := w.service.Create(t.Context(), userA, in); !errors.Is(err, domain.ErrProviderUnavailable) {
		t.Fatalf("할부를 저장할 수 없을 때: %v", err)
	}
	plans := &planned{}
	w.service.Installments = plans
	tx := w.create(userA, in)
	if len(plans.calls) != 1 || tx.Installment == nil || *tx.Installment != plan {
		t.Fatalf("저장 %d번", len(plans.calls))
	}
	w.transactions[tx.ID] = tx
	step := func(name string, want int, left bool, in TransactionPatch) {
		t.Helper()
		saved, err := w.patch(userA, tx, in)
		if err != nil || len(plans.calls) != want || (saved.Installment != nil) != left {
			t.Fatalf("%s: 저장 %d번, 할부 %v, %v", name, len(plans.calls), saved.Installment != nil, err)
		}
		tx = saved
		w.transactions[tx.ID] = tx
	}
	step("메모", 1, true, TransactionPatch{Note: change("메모")})
	step("금액", 2, true, TransactionPatch{Total: &money.Money{Minor: 12000, Currency: "JPY"}})
	step("취소", 3, true, TransactionPatch{Status: pointer(StatusVoided)})
	step("횟수", 4, true, TransactionPatch{Installment: change(Installment{Count: 6, FirstDue: "2026-06-26"})})
	step("해제", 5, false, TransactionPatch{Installment: ports.PatchField[Installment]{Set: true}})
	if plans.calls[4] != nil {
		t.Error("해제할 때 할부를 넘겼다")
	}
	if !slices.Equal(plans.changes, [][2]TransactionStatus{{StatusPosted, StatusVoided}}) {
		t.Errorf("알린 상태 %v", plans.changes)
	}
	step("할부가 없는 거래의 해제", 5, false, TransactionPatch{Installment: ports.PatchField[Installment]{Set: true}})
	step("할부가 없는 거래의 금액", 5, false, TransactionPatch{Total: &money.Money{Minor: 9000, Currency: "JPY"}})

	plans.err = domain.ErrValidation
	if _, err := w.patch(userA, tx, TransactionPatch{Installment: change(plan)}); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("할부의 오류: %v", err)
	}
}

func TestTransactionSavedHook(t *testing.T) {
	w := newWorld(t)
	var saved []Transaction
	w.service.TransactionSaved = func(_ context.Context, user string, tx Transaction) error {
		if user != userA || w.depth == 0 {
			t.Errorf("트랜잭션 밖이거나 다른 사람: %s", user)
		}
		saved = append(saved, tx)
		return nil
	}
	first, second := w.create(userA, w.input(TypeExpense, 1000)), w.create(userA, w.input(TypeExpense, 2000))
	if _, err := w.patch(userA, first, TransactionPatch{Note: change("메모")}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.service.BatchTransactions(t.Context(), userA, BatchRequest{Action: BatchConfirm, Items: []VersionedID{{first.ID, 2}, {second.ID, 1}}}); err != nil {
		t.Fatal(err)
	}
	if err := w.service.Delete(t.Context(), userA, second.ID); err != nil {
		t.Fatal(err)
	}
	var got []VersionedID
	for _, tx := range saved {
		got = append(got, VersionedID{tx.ID, tx.Version})
	}
	if want := []VersionedID{{first.ID, 1}, {second.ID, 1}, {first.ID, 2}, {first.ID, 3}, {second.ID, 2}}; !slices.Equal(got, want) {
		t.Errorf("부른 거래 %v, want %v", got, want)
	}
	w.service.TransactionSaved = func(context.Context, string, Transaction) error { return domain.ErrConflict }
	if _, err := w.service.Create(t.Context(), userA, w.input(TypeExpense, 1000)); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("훅의 오류: %v", err)
	}
}
