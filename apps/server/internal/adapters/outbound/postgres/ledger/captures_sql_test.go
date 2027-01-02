package ledger

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/secret"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
)

// 결제의 조회는 공개 범위를 확인하고, 상대의 행을 보는 문장은 아래의 예외뿐이다.
func TestCaptureReadsCheckVisibility(t *testing.T) {
	db := &recorder{}
	repo := Repository{db}
	ctx, id, me := t.Context(), sqlID(), "me"
	yen := money.Money{Minor: 100, Currency: "JPY"}
	stored := app.StoredCapture{Capture: app.Capture{ID: id, Source: app.CaptureCSV, Amount: &yen, OccurredAt: at(time.Now())}}
	_, _ = repo.Captures(ctx, me, app.CaptureQuery{})
	_, _ = repo.StoredCapture(ctx, me, id)
	_, _ = repo.LockCapture(ctx, me, id)
	_, _ = repo.KnownKeys(ctx, me, [][]byte{{1}})
	_, _ = repo.InsertCaptures(ctx, me, []app.CaptureRow{{NewCapture: app.NewCapture{ID: id, DedupKeys: [][]byte{{1}}}, Sealed: &secret.Sealed{}}})
	_, _ = repo.CapturesByKeys(ctx, me, [][]byte{{1}})
	_, _ = repo.SaveMatch(ctx, me, stored, at(time.Now()))
	_ = repo.LockAmounts(ctx, []money.Money{yen})
	_, _ = repo.PaymentTargets(ctx, me, []app.TargetQuery{{Amount: &yen}})
	_, _ = repo.RepeatTimes(ctx, me, stored)
	_, _, _ = repo.LinkedSources(ctx, id)
	_, _ = repo.WaitingFor(ctx, app.Transaction{ID: id, Visibility: app.VisibilityPrivate, CreatedBy: me})
	_, _ = repo.TripsOn(ctx, me, "2026-05-10")
	_, _ = repo.CaptureRules(ctx, me)
	_, _ = repo.TransitStations(ctx, me)
	_ = repo.SaveTransitStation(ctx, me, app.TransitStation{Name: at("역")})

	exceptions := []struct{ contains, alias string }{
		{"c.dedup_key=ANY($1", "c"},           // 중복인지만 확인한다
		{"c.source=q.source", "c"},            // 같은 경로의 결제가 붙었는지만 확인한다
		{"array_agg(DISTINCT c.source)", "c"}, // 경로의 이름만 읽는다
		{"SELECT c.id,c.owner_sub", "c"},      // 주인의 작업만 등록한다
		{"WITH locked AS", "c"},               // 역 이름은 두 사람이 함께 쓴다
		{"UPDATE mail_messages m SET", "c"},   // 남은 결제가 있는지만 확인한다
	}
	checked := 0
	for _, sent := range db.sent {
		used := map[string]bool{}
		for _, match := range placeholder.FindAllStringSubmatch(sent.sql, -1) {
			used[match[1]] = true
		}
		for number := range len(sent.args) {
			if !used[strconv.Itoa(number+1)] {
				t.Errorf("쓰지 않는 $%d: %s", number+1, sent.sql)
			}
		}
		if len(used) != len(sent.args) || strings.Count(sent.sql, "(") != strings.Count(sent.sql, ")") {
			t.Errorf("자리 %d개, 인자 %d개: %s", len(used), len(sent.args), sent.sql)
		}
		for _, hidden := range []string{"raw_enc", "dedup_key"} {
			if strings.HasPrefix(sent.sql, "SELECT r.") && strings.Contains(strings.Split(sent.sql, " FROM ledger_captures r")[0], hidden) {
				t.Errorf("응답에 %s를 읽음", hidden)
			}
		}
		for _, match := range readsPrivate.FindAllStringSubmatch(sent.sql, -1) {
			alias := match[2]
			if slices.ContainsFunc(exceptions, func(e struct{ contains, alias string }) bool {
				return e.alias == alias && strings.Contains(sent.sql, e.contains)
			}) {
				continue
			}
			checked++
			if !slices.ContainsFunc([]int{1, 2}, func(n int) bool {
				return len(sent.args) >= n && sent.args[n-1] == me && strings.Contains(sent.sql, kit.VisibleClause(alias, n))
			}) {
				t.Errorf("%s %q의 공개 범위를 확인하지 않음: %s", match[1], alias, sent.sql)
			}
		}
	}
	if len(db.sent) < 18 || checked < 15 {
		t.Fatalf("문장 %d개, 확인한 조회 %d개", len(db.sent), checked)
	}
	if _, err := repo.PaymentTargets(ctx, me, nil); err != nil {
		t.Fatal(err)
	}
}
