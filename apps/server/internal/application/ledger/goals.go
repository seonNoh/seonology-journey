package ledger

import (
	"context"
	"fmt"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// GoalRepo의 목표는 두 사람이 함께 본다. 연결한 계정만 공개 범위에 따라 가린다.
type GoalRepo interface {
	SavingsGoals(ctx context.Context, userSub string, query GoalQuery) (ports.Page[SavingsGoal], error)
	LockSavingsGoal(ctx context.Context, userSub string, id domain.ID) (SavingsGoal, error)
	// SaveSavingsGoal은 조회할 때 가린 계정(상대의 비공개 계정)을 지우지 않는다.
	SaveSavingsGoal(ctx context.Context, userSub string, goal SavingsGoal, expected int) (SavingsGoal, error)
	// AddGoalEntry는 같은 목표에 같은 식별자의 기록이 있으면 거짓을 반환하고 저장하지 않는다.
	AddGoalEntry(ctx context.Context, userSub string, goalID domain.ID, entry GoalEntryInput) (bool, error)
}

func (p *Plans) ListGoals(ctx context.Context, userSub string, query GoalQuery) (ports.Page[SavingsGoal], error) {
	return p.Repo.SavingsGoals(ctx, userSub, query)
}

func (p *Plans) CreateGoal(ctx context.Context, userSub string, in SavingsGoalInput) (SavingsGoal, error) {
	goal := SavingsGoal{ID: in.ID, Name: in.Name, Target: in.Target, DueOn: in.DueOn, TripID: in.TripID, AccountID: in.AccountID, MonthlyMinor: in.MonthlyMinor}
	if !in.ID.Valid() {
		return SavingsGoal{}, invalid("적립 목표 식별자")
	}
	var saved SavingsGoal
	err := p.Ledger.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := p.goalCheck(ctx, userSub, &goal, goal.AccountID); err != nil {
			return err
		}
		var err error
		saved, err = p.Repo.SaveSavingsGoal(ctx, userSub, goal, 0)
		return err
	})
	return saved, err
}

func (p *Plans) PatchGoal(ctx context.Context, userSub string, id domain.ID, in SavingsGoalPatch) (SavingsGoal, error) {
	var saved SavingsGoal
	err := p.Ledger.Tx.WithinTx(ctx, func(ctx context.Context) error {
		goal, err := p.Repo.LockSavingsGoal(ctx, userSub, id)
		if err != nil {
			return err
		}
		if err := kit.CheckVersion(goal.Version, in.Version); err != nil {
			return err
		}
		if in.Target != nil && in.Target.Currency != goal.Target.Currency && goal.SavedMinor != 0 {
			return invalid("적립한 목표의 통화")
		}
		setValue(&goal.Name, in.Name)
		setValue(&goal.Target, in.Target)
		setPatch(&goal.DueOn, in.DueOn)
		setPatch(&goal.TripID, in.TripID)
		setPatch(&goal.AccountID, in.AccountID)
		setPatch(&goal.MonthlyMinor, in.MonthlyMinor)
		if in.Closed != nil && *in.Closed != (goal.ClosedAt != nil) {
			goal.ClosedAt = nil
			if *in.Closed {
				now := p.now()
				goal.ClosedAt = &now
			}
		}
		// 계정을 그대로 두면 나중에 비공개가 된 계정이어도 다른 칸을 고칠 수 있다.
		if err := p.goalCheck(ctx, userSub, &goal, in.AccountID.Value); err != nil {
			return err
		}
		saved, err = p.Repo.SaveSavingsGoal(ctx, userSub, goal, in.Version)
		return err
	})
	return saved, err
}

// goalCheck는 목표를 확인한다. linked는 새로 연결하는 계정이며 두 사람이 모두 볼 수 있어야 한다.
func (p *Plans) goalCheck(ctx context.Context, userSub string, goal *SavingsGoal, linked *domain.ID) error {
	var err error
	if goal.Name, err = text(goal.Name, "적립 목표 이름", planNameLimit); err != nil {
		return err
	}
	if _, err := money.CurrencyExponent(goal.Target.Currency); err != nil {
		return moneyError(err)
	}
	switch {
	case goal.Target.Minor <= 0 || goal.Target.Minor > maxMinor:
		return invalid("목표 금액")
	case goal.MonthlyMinor != nil && (*goal.MonthlyMinor < 0 || *goal.MonthlyMinor > maxMinor):
		return invalid("매달 적립할 금액")
	case goal.DueOn != nil && !goal.DueOn.Valid():
		return invalid("목표 날짜")
	}
	if linked == nil {
		return nil
	}
	accounts, err := p.Ledger.Accounts.AccountsByID(ctx, userSub, []domain.ID{*linked})
	if err != nil {
		return err
	}
	if account, ok := accounts[*linked]; !ok || account.Visibility != VisibilityShared {
		return invalid("적립할 계정")
	}
	return nil
}

// AddGoalEntry는 적립 기록과 목표의 version을 함께 바꾼다. 적립 기록에는 변경 순번이 없어 목표로 알린다.
func (p *Plans) AddGoalEntry(ctx context.Context, userSub string, id domain.ID, in GoalEntryInput) (SavingsGoal, error) {
	if !in.ID.Valid() || !in.AddedOn.Valid() {
		return SavingsGoal{}, invalid("적립 기록")
	}
	if _, err := absMinor(in.AmountMinor); err != nil {
		return SavingsGoal{}, err
	}
	var saved SavingsGoal
	err := p.Ledger.Tx.WithinTx(ctx, func(ctx context.Context) error {
		goal, err := p.Repo.LockSavingsGoal(ctx, userSub, id)
		if err != nil {
			return err
		}
		added, err := p.Repo.AddGoalEntry(ctx, userSub, id, in)
		if err != nil {
			return err
		}
		if !added { // 오프라인에서 다시 보낸 기록이다.
			saved = goal
			return nil
		}
		if goal.ClosedAt != nil {
			return fmt.Errorf("%w: 닫은 적립 목표", domain.ErrValidation)
		}
		if _, err := money.AddToGoal(goal.SavedMinor, in.AmountMinor); err != nil {
			return moneyError(err)
		}
		saved, err = p.Repo.SaveSavingsGoal(ctx, userSub, goal, goal.Version)
		return err
	})
	return saved, err
}
