package ledger

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// planStatements는 사람이 부르는 문장과 작업만 부르는 문장을 나누어 기록한다.
func planStatements(t testing.TB) (people, jobs []statement) {
	t.Helper()
	ctx, id, me := t.Context(), sqlID(), "me"
	cursor, err := kit.EncodeCursor(kit.DateCursor{On: "2027-01-10", ID: id})
	if err != nil {
		t.Fatal(err)
	}
	page := ports.PageRequest{Cursor: &cursor}
	db := &recorder{}
	repo := Repository{db}
	_, _ = repo.RecurringRules(ctx, me, app.RecurringQuery{})
	_, _ = repo.RecurringRules(ctx, me, app.RecurringQuery{PageRequest: page, IncludeClosed: true})
	_, _ = repo.LockRecurringRule(ctx, me, id)
	_, _ = repo.SaveRecurringRule(ctx, me, app.RecurringRule{ID: id}, 0)
	_, _ = repo.SaveRecurringRule(ctx, me, app.RecurringRule{ID: id}, 3)
	_, _ = repo.RecurringOccurrence(ctx, me, id, "2027-01-10")
	_, _ = repo.RecurringHistory(ctx, me, "2026-01-01")
	_ = repo.DismissRecurring(ctx, me, id)
	_, _ = repo.UpcomingFigures(ctx, me, "2027-01-01", "2027-01-31")
	_, _ = repo.CardStatements(ctx, me, app.StatementQuery{})
	_, _ = repo.CardStatements(ctx, me, app.StatementQuery{PageRequest: page, AccountID: &id, From: at(domain.Date("2027-01-01")), To: at(domain.Date("2027-12-31"))})
	_, _, _ = repo.LockCardStatement(ctx, me, id)
	_, _ = repo.SaveCardStatement(ctx, me, app.CardStatement{ID: id}, true, 2)
	_, _ = repo.SavingsGoals(ctx, me, app.GoalQuery{})
	_, _ = repo.SavingsGoals(ctx, me, app.GoalQuery{PageRequest: page, IncludeClosed: true})
	_, _ = repo.LockSavingsGoal(ctx, me, id)
	_, _ = repo.SaveSavingsGoal(ctx, me, app.SavingsGoal{ID: id}, 0)
	_, _ = repo.SaveSavingsGoal(ctx, me, app.SavingsGoal{ID: id}, 2)
	_, _ = repo.AddGoalEntry(ctx, me, id, app.GoalEntryInput{ID: id})
	people, db.sent = db.sent, nil

	_, _ = repo.DueRecurringRules(ctx, "2027-01-10")
	_, _ = repo.LastRecurringOn(ctx, id)
	_, _ = repo.StatementCards(ctx)
	_, _ = repo.LockStatementPeriods(ctx, id)
	_ = repo.AddStatementPeriod(ctx, id, app.StatementPeriod{ID: id})
	_ = repo.DropStatementPeriod(ctx, id)
	_ = repo.LinkStatements(ctx, id, []app.StatementPeriod{{ID: id}}, time.Now())
	_, _ = repo.InstallmentPlan(ctx, id)
	_, _ = repo.DueInstallmentFees(ctx, "2027-01-10")
	_ = repo.SaveInstallmentPlan(ctx, app.InstallmentPlan{ID: id, Charges: []app.InstallmentCharge{{Seq: 1}}})
	_ = repo.DeleteInstallmentPlan(ctx, id)
	_ = repo.DropInstallmentFees(ctx)
	_ = repo.RecordInstallmentFee(ctx, id, 1, id)
	_ = repo.SaveSnapshots(ctx, "2027-01-10")
	return people, db.sent
}

// 사람이 부르는 문장은 공개 범위를 확인한다. 작업의 문장은 계정의 잔액처럼 모든 사람의 자료를 다루고 내용을 반환하지 않는다.
func TestPlanSQL(t *testing.T) {
	people, jobs := planStatements(t)
	if len(people) < 24 || len(jobs) < 18 {
		t.Fatalf("기록한 문장 %d개, %d개", len(people), len(jobs))
	}
	for _, sent := range append(append([]statement{}, people...), jobs...) {
		used := map[int]bool{}
		for _, match := range placeholder.FindAllStringSubmatch(sent.sql, -1) {
			number, _ := strconv.Atoi(match[1])
			used[number] = true
		}
		for number := range len(sent.args) {
			if !used[number+1] {
				t.Errorf("쓰지 않는 $%d: %s", number+1, sent.sql)
			}
		}
		if len(used) != len(sent.args) {
			t.Errorf("자리 %d개, 인자 %d개: %s", len(used), len(sent.args), sent.sql)
		}
	}
	checked := 0
	for _, sent := range people {
		// 카드 대금의 예정액은 잔액과 같은 이유로 비공개 거래도 더한다. UpdateVersion의 현재 버전은 잠근 행의 값이다.
		sql := strings.ReplaceAll(sent.sql, statementExpected, "0")
		if strings.HasPrefix(sql, "SELECT version FROM") {
			continue
		}
		for _, match := range readsPrivate.FindAllStringSubmatch(sql, -1) {
			if checked++; !strings.Contains(sql, kit.VisibleClause(match[2], viewerParam)) || sent.args[viewerParam-1] != "me" {
				t.Errorf("%s %q의 공개 범위를 확인하지 않음: %s", match[1], match[2], sql)
			}
		}
	}
	if checked < 25 {
		t.Fatalf("확인한 조회 %d개", checked)
	}
}

// 카드로 들어온 대금 이체와 할부로 산 거래를 카드 대금에 넣으면 예정액이 틀린다.
func TestStatementLines(t *testing.T) {
	for _, want := range []string{"t.type='transfer' AND e.amount_minor>0", "q.purchase_transaction_id=t.id) THEN NULL", "f.state<>'open'", "version=version+1"} {
		if !strings.Contains(stmtLines, want) {
			t.Errorf("%q가 없다", want)
		}
	}
	if strings.Contains(stmtLines+stmtCharges+stmtUnpaid, "updated_at=now()") {
		t.Error("card_statements에는 updated_at이 없다")
	}
	if !strings.Contains(snapSQL, "WHERE b.source='computed' AND") || strings.Contains(snapSQL, "market_value_minor") {
		t.Error("사람이 입력한 잔액과 평가액을 바꾼다")
	}
}
