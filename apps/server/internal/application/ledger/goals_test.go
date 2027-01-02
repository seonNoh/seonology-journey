package ledger

import (
	"context"
	"errors"
	"testing"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
)

func (m *planMemory) LockSavingsGoal(_ context.Context, _ string, id domain.ID) (SavingsGoal, error) {
	goal, ok := m.goals[id]
	if !ok {
		return goal, domain.ErrNotFound
	}
	return goal, m.locked()
}
func (m *planMemory) SaveSavingsGoal(_ context.Context, _ string, goal SavingsGoal, expected int) (SavingsGoal, error) {
	goal.Version, goal.SavedMinor = expected+1, m.goals[goal.ID].SavedMinor
	m.goals[goal.ID] = goal
	return goal, nil
}
func (m *planMemory) AddGoalEntry(_ context.Context, _ string, id domain.ID, in GoalEntryInput) (bool, error) {
	if goal, ok := m.entries[in.ID]; ok {
		if goal != id {
			return false, domain.ErrAlreadyExists
		}
		return false, nil
	}
	m.entries[in.ID] = id
	goal := m.goals[id]
	goal.SavedMinor += in.AmountMinor
	m.goals[id] = goal
	return true, nil
}

func TestSavingsGoals(t *testing.T) {
	w := newPlanWorld(t)
	input := func() SavingsGoalInput {
		return SavingsGoalInput{ID: txID(t), Name: "여행 자금", Target: money.Money{Minor: 300000, Currency: "JPY"}, AccountID: &w.bank}
	}
	goal, err := w.plans.CreateGoal(t.Context(), userA, input())
	if err != nil || goal.Version != 1 {
		t.Fatal(err)
	}
	for name, edit := range map[string]func(*SavingsGoalInput){
		"이름":       func(in *SavingsGoalInput) { in.Name = "" },
		"0엔":       func(in *SavingsGoalInput) { in.Target.Minor = 0 },
		"통화":       func(in *SavingsGoalInput) { in.Target.Currency = "XXX" },
		"음수 월 적립액": func(in *SavingsGoalInput) { in.MonthlyMinor = pointer(int64(-1)) },
		"날짜":       func(in *SavingsGoalInput) { in.DueOn = pointer(domain.Date("2027-02-30")) },
		"비공개 계정":   func(in *SavingsGoalInput) { in.AccountID = &w.secret },
		"잔액 공개 계정": func(in *SavingsGoalInput) { in.AccountID = &w.partial },
		"없는 계정":    func(in *SavingsGoalInput) { in.AccountID = pointer(txID(t)) },
		"잘못된 식별자":  func(in *SavingsGoalInput) { in.ID = domain.ID{} },
	} {
		in := input()
		edit(&in)
		if _, err := w.plans.CreateGoal(t.Context(), userA, in); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}

	// 적립하면 목표의 version이 올라가고, 같은 기록을 다시 보내면 더하지 않는다.
	entry := GoalEntryInput{ID: txID(t), AmountMinor: 50000, AddedOn: "2026-05-10"}
	for range 2 {
		if goal, err = w.plans.AddGoalEntry(t.Context(), userB, goal.ID, entry); err != nil || goal.Version != 2 || goal.SavedMinor != 50000 {
			t.Fatalf("적립 %+v %v", goal, err)
		}
	}
	for name, in := range map[string]GoalEntryInput{
		"모은 금액보다 많이 꺼냄": {ID: txID(t), AmountMinor: -50001, AddedOn: "2026-05-10"},
		"0엔":            {ID: txID(t), AddedOn: "2026-05-10"},
		"날짜":            {ID: txID(t), AmountMinor: 1, AddedOn: "2026-05-32"},
		"큰 금액":          {ID: txID(t), AmountMinor: maxMinor + 1, AddedOn: "2026-05-10"},
	} {
		before := w.repo.goals[goal.ID]
		if _, err := w.plans.AddGoalEntry(t.Context(), userA, goal.ID, in); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
		w.repo.goals[goal.ID] = before // 시험용 저장소는 되돌리지 않는다.
	}

	// 연결한 계정이 비공개가 된 뒤에도 다른 칸을 고칠 수 있다.
	owner := userA
	bank := w.accounts[w.bank]
	bank.Visibility, bank.OwnerSub = VisibilityPrivate, &owner
	w.accounts[w.bank] = bank
	if goal, err = w.plans.PatchGoal(t.Context(), userB, goal.ID, SavingsGoalPatch{Version: 2, Name: pointer("겨울 여행"), Closed: pointer(true)}); err != nil || goal.ClosedAt == nil || goal.Name != "겨울 여행" {
		t.Fatalf("수정 %+v %v", goal, err)
	}
	if _, err := w.plans.AddGoalEntry(t.Context(), userA, goal.ID, entry); err != nil {
		t.Errorf("닫은 뒤 다시 보낸 기록: %v", err)
	}
	if _, err := w.plans.AddGoalEntry(t.Context(), userA, goal.ID, GoalEntryInput{ID: txID(t), AmountMinor: 1, AddedOn: "2026-05-10"}); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("닫은 목표의 적립: %v", err)
	}
	if _, err := w.plans.PatchGoal(t.Context(), userA, goal.ID, SavingsGoalPatch{Version: 3, Target: &money.Money{Minor: 1, Currency: "KRW"}}); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("적립한 목표의 통화: %v", err)
	}
	if goal, err = w.plans.PatchGoal(t.Context(), userA, goal.ID, SavingsGoalPatch{Version: 3, Closed: pointer(false)}); err != nil || goal.ClosedAt != nil {
		t.Errorf("다시 연 목표: %v", err)
	}
}
