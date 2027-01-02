// 적립 목표의 SQL.

package ledger

import (
	"context"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

func (r Repository) SavingsGoals(ctx context.Context, userSub string, query app.GoalQuery) (ports.Page[app.SavingsGoal], error) {
	c := conditions{args: []any{nil, userSub}, parts: []string{"true"}}
	if !query.IncludeClosed {
		c.parts = append(c.parts, "r.closed_at IS NULL")
	}
	return planList(ctx, r, GoalSync, c, query.PageRequest, "r.due_on", func(v app.SavingsGoal) kit.DateCursor { return planCursor(v.DueOn, v.ID) })
}

// LockSavingsGoal은 잠근 뒤에 새 문장으로 읽는다. 기다리는 동안 저장한 적립 기록도 합계에 들어간다.
func (r Repository) LockSavingsGoal(ctx context.Context, userSub string, id domain.ID) (app.SavingsGoal, error) {
	db := r.DB(ctx)
	var locked domain.ID
	if err := db.QueryRow(ctx, "SELECT r.id FROM savings_goals r WHERE r.id=$1 FOR UPDATE", id).Scan(&locked); err != nil {
		return app.SavingsGoal{}, kit.DatabaseError(err)
	}
	return ScanGoal(db.QueryRow(ctx, "SELECT "+goalColumns+" FROM savings_goals r WHERE r.id=$1", id, userSub))
}

func (r Repository) SaveSavingsGoal(ctx context.Context, userSub string, v app.SavingsGoal, expected int) (app.SavingsGoal, error) {
	db := r.DB(ctx)
	args := []any{v.ID, userSub, v.Name, v.Target.Minor, v.Target.Currency, (*string)(v.DueOn), v.TripID, v.AccountID, v.MonthlyMinor}
	if expected == 0 {
		return ScanGoal(db.QueryRow(ctx, `INSERT INTO savings_goals AS r (id,name,target_minor,currency,due_on,trip_id,account_id,monthly_minor)
			VALUES ($1,$3,$4,$5,$6::text::date,$7,$8,$9) RETURNING `+goalColumns, args...))
	}
	return kit.UpdateVersion(ctx, db, ScanGoal, `UPDATE savings_goals r SET name=$3,target_minor=$4,currency=$5,due_on=$6::text::date,trip_id=$7,
		account_id=CASE WHEN $8::uuid IS NULL AND EXISTS (SELECT 1 FROM ledger_accounts p
			WHERE p.id=r.account_id AND NOT `+kit.VisibleClause("p", viewerParam)+`) THEN r.account_id ELSE $8::uuid END,
		monthly_minor=$9,closed_at=$10,version=version+1,updated_at=now() WHERE r.id=$1 AND r.version=$11 RETURNING `+goalColumns,
		"SELECT version FROM savings_goals WHERE id=$1", append(args, v.ClosedAt, expected)...)
}

func (r Repository) AddGoalEntry(ctx context.Context, userSub string, goalID domain.ID, v app.GoalEntryInput) (bool, error) {
	db := r.DB(ctx)
	tag, err := db.Exec(ctx, `INSERT INTO goal_entries (id,goal_id,amount_minor,added_on,added_by) VALUES ($1,$2,$3,$4::text::date,$5) ON CONFLICT (id) DO NOTHING`,
		v.ID, goalID, v.AmountMinor, string(v.AddedOn), userSub)
	if err != nil || tag.RowsAffected() == 1 {
		return err == nil, kit.DatabaseError(err)
	}
	var same bool
	if err := db.QueryRow(ctx, "SELECT n.goal_id=$2 FROM goal_entries n WHERE n.id=$1", v.ID, goalID).Scan(&same); err != nil {
		return false, kit.DatabaseError(err)
	}
	if !same {
		return false, domain.ErrAlreadyExists
	}
	return false, nil
}
