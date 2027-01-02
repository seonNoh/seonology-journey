package ledger

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

func (m *planMemory) LockCardStatement(_ context.Context, _ string, id domain.ID) (CardStatement, bool, error) {
	statement, ok := m.statements[id]
	if !ok {
		return statement, false, domain.ErrNotFound
	}
	return statement, m.hidden, m.locked()
}
func (m *planMemory) SaveCardStatement(_ context.Context, _ string, statement CardStatement, setPayment bool, expected int) (CardStatement, error) {
	statement.Version = expected + 1
	m.statements[statement.ID], m.setPayment = statement, setPayment
	return statement, nil
}
func (m *planMemory) StatementCards(context.Context) ([]StatementCard, error) { return m.cards, nil }
func (m *planMemory) LockStatementPeriods(_ context.Context, id domain.ID) ([]StatementPeriod, error) {
	return slices.Clone(m.periods[id]), m.locked()
}
func (m *planMemory) AddStatementPeriod(_ context.Context, id domain.ID, period StatementPeriod) error {
	m.periods[id] = append(m.periods[id], period)
	return nil
}
func (m *planMemory) DropStatementPeriod(_ context.Context, id domain.ID) error {
	for account, periods := range m.periods {
		m.periods[account] = slices.DeleteFunc(periods, func(period StatementPeriod) bool { return period.ID == id })
	}
	return nil
}
func (m *planMemory) LinkStatements(_ context.Context, _ domain.ID, periods []StatementPeriod, _ time.Time) error {
	m.linked = append(m.linked, periods)
	return nil
}

func TestStatementPeriods(t *testing.T) {
	w := newPlanWorld(t)
	w.repo.cards = []StatementCard{{AccountID: w.card, ClosingDay: 15, PaymentDay: 10, MonthOffset: 1}}
	got := func() []string {
		var list []string
		for _, period := range w.repo.linked[len(w.repo.linked)-1] {
			list = append(list, string(period.From)+"~"+string(period.End)+" "+string(period.DueOn))
		}
		return list
	}
	step := func(name, on string, stored int, want ...string) {
		t.Helper()
		w.on(on)
		for range 2 { // 다시 실행해도 늘지 않는다.
			if err := w.run(StatementsJob); err != nil {
				t.Fatal(err)
			}
			if list := got(); !slices.Equal(list, want) || len(w.repo.periods[w.card]) != stored {
				t.Fatalf("%s: %v, 저장 %d건", name, list, len(w.repo.periods[w.card]))
			}
		}
	}
	// 마감했지만 아직 출금하지 않은 기간과 지금 기간을 만든다.
	step("처음", "2027-01-05", 2, "2026-11-16~2026-12-15 2027-01-10", "2026-12-16~2027-01-15 2027-02-10")
	step("마감일", "2027-01-15", 2, "2026-11-16~2026-12-15 2027-01-10", "2026-12-16~2027-01-15 2027-02-10")
	step("다음 날", "2027-01-16", 3, "2026-11-16~2026-12-15 2027-01-10", "2026-12-16~2027-01-15 2027-02-10", "2027-01-16~2027-02-15 2027-03-10")
	// 마감일을 말일로 바꾸면 쓰지 않게 된 기간을 지우고 겹치지 않게 잇는다.
	w.repo.cards[0].ClosingDay, w.repo.cards[0].PaymentDay = 31, 27
	step("마감일 변경", "2027-01-20", 4, "2026-11-16~2026-12-15 2027-01-10", "2026-12-16~2026-12-31 2027-01-27", "2027-01-01~2027-01-15 2027-02-10", "2027-01-16~2027-01-31 2027-02-27")
	// 금액을 확정한 기간은 지우지 않는다.
	for i := range w.repo.periods[w.card] {
		w.repo.periods[w.card][i].Fixed = w.repo.periods[w.card][i].End == "2027-01-31"
	}
	w.repo.cards[0].ClosingDay = 25
	step("확정한 기간", "2027-01-20", 6, "2026-11-16~2026-12-15 2027-01-10", "2026-12-16~2026-12-25 2027-01-27", "2026-12-26~2026-12-31 2027-01-27",
		"2027-01-01~2027-01-15 2027-02-10", "2027-01-16~2027-01-25 2027-02-27", "2027-01-26~2027-01-31 2027-02-27")
}

func TestPatchStatement(t *testing.T) {
	w := newPlanWorld(t)
	id := txID(t)
	w.repo.statements[id] = CardStatement{ID: id, AccountID: w.card, PeriodEnd: "2026-04-30", DueOn: "2026-05-27", State: StatementOpen, Version: 1}
	patch := func(in CardStatementPatch) (CardStatement, error) {
		in.Version = w.repo.statements[id].Version
		return w.plans.PatchStatement(t.Context(), userA, id, in)
	}
	transfer := func(from, to domain.ID) Transaction {
		in := w.input(TypeTransfer, 50000)
		in.AccountID, in.CategoryID = nil, nil
		in.Entries = []EntryInput{{AccountID: from, AmountMinor: -50000}, {AccountID: to, AmountMinor: 50000}}
		return w.create(userA, in)
	}
	paid, second := transfer(w.bank, w.card), transfer(w.bank, w.card)
	expect := func(name string, want StatementState, setPayment bool, in CardStatementPatch) {
		t.Helper()
		if got, err := patch(in); err != nil || got.State != want || w.repo.setPayment != setPayment {
			t.Fatalf("%s: %s %v", name, got.State, err)
		}
	}
	expect("확정", StatementBilled, false, CardStatementPatch{BilledMinor: change(int64(50000))})
	expect("출금일", StatementBilled, false, CardStatementPatch{DueOn: pointer(domain.Date("2026-05-28"))})
	expect("지불", StatementPaid, true, CardStatementPatch{PaymentTransactionID: change(paid.ID)})
	if linked := w.transactions[paid.ID].StatementID; linked == nil || *linked != id {
		t.Error("낸 거래에 카드 대금이 없다")
	}
	expect("낸 거래를 바꿈", StatementPaid, true, CardStatementPatch{PaymentTransactionID: change(second.ID)})
	if w.transactions[paid.ID].StatementID != nil || w.transactions[second.ID].StatementID == nil {
		t.Error("바꾼 거래의 연결이 남아 있다")
	}
	expect("지불 취소", StatementBilled, true, CardStatementPatch{PaymentTransactionID: ports.PatchField[domain.ID]{Set: true}})
	expect("확정 취소", StatementOpen, false, CardStatementPatch{BilledMinor: ports.PatchField[int64]{Set: true}})
	if w.transactions[second.ID].StatementID != nil {
		t.Error("취소한 연결이 남아 있다")
	}

	out := transfer(w.card, w.bank)
	other := w.transactions[second.ID]
	other.StatementID = pointer(txID(t))
	w.transactions[second.ID] = other
	for name, sample := range map[string]struct {
		in   CardStatementPatch
		want error
	}{
		"지출":         {CardStatementPatch{PaymentTransactionID: change(w.create(userA, w.input(TypeExpense, 50000)).ID)}, domain.ErrValidation},
		"카드에서 나간 이체": {CardStatementPatch{PaymentTransactionID: change(out.ID)}, domain.ErrValidation},
		"없는 거래":      {CardStatementPatch{PaymentTransactionID: change(txID(t))}, domain.ErrValidation},
		"다른 카드 대금":   {CardStatementPatch{PaymentTransactionID: change(second.ID)}, domain.ErrConflict},
		"마감일 전 출금일":  {CardStatementPatch{DueOn: pointer(domain.Date("2026-04-01"))}, domain.ErrValidation},
		"큰 금액":       {CardStatementPatch{BilledMinor: change(maxMinor + 1)}, domain.ErrValidation},
	} {
		if _, err := patch(sample.in); !errors.Is(err, sample.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// 상대의 개인 거래로 낸 카드 대금은 연결을 바꿀 수 없지만 확정액은 고칠 수 있다.
	w.repo.hidden = true
	if _, err := patch(CardStatementPatch{PaymentTransactionID: change(paid.ID)}); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("가려진 거래: %v", err)
	}
	expect("가려진 거래의 확정액", StatementPaid, false, CardStatementPatch{BilledMinor: change(int64(40000))})
}
