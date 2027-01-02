package ledger

import (
	"context"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

func (p *Plans) ListGoals(context.Context, string, GoalQuery) (ports.Page[SavingsGoal], error) {
	return ports.Page[SavingsGoal]{}, ErrNotReady
}

func (p *Plans) CreateGoal(context.Context, string, SavingsGoalInput) (SavingsGoal, error) {
	return SavingsGoal{}, ErrNotReady
}

func (p *Plans) PatchGoal(context.Context, string, domain.ID, SavingsGoalPatch) (SavingsGoal, error) {
	return SavingsGoal{}, ErrNotReady
}

func (p *Plans) AddGoalEntry(context.Context, string, domain.ID, GoalEntryInput) (SavingsGoal, error) {
	return SavingsGoal{}, ErrNotReady
}
