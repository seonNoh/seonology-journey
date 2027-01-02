package ledger

import (
	"strings"
	"testing"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
)

func TestAlertSQL(t *testing.T) {
	db := &recorder{}
	repo, ctx := Repository{db}, t.Context()
	if _, err := repo.RecordForecast(ctx, "me", app.Forecast{On: "2027-01-10", Month: "2027-01-01", ForecastJPY: 2, BudgetJPY: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Warranties(ctx, "me", "2027-01-10", "2027-02-09"); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.TripsAround(ctx, "2027-01-10"); err != nil {
		t.Fatal(err)
	}
	forecast, warranty, trips := db.sent[0], db.sent[1], db.sent[2]
	// 하루에 한 행만 저장하고, 같은 사람의 같은 달 어제 기록만 읽는다.
	for _, part := range []string{"ON CONFLICT (user_sub, on_date) DO UPDATE", "f.user_sub = $1", "f.on_date = $2::text::date - 1", "f.month = $3::text::date"} {
		if !strings.Contains(forecast.sql, part) {
			t.Errorf("월말 예상에 %q가 없음", part)
		}
	}
	// 상대의 비공개 거래, 지운 거래, 취소한 거래의 보증 기간은 읽지 않는다.
	if !strings.Contains(warranty.sql, kit.VisibleClause("t", 1)) || !strings.Contains(warranty.sql, "t.deleted_at IS NULL") || !strings.Contains(warranty.sql, "'voided'") || warranty.args[0] != "me" {
		t.Errorf("보증 기간 %s %v", warranty.sql, warranty.args)
	}
	if !strings.Contains(trips.sql, "t.deleted_at IS NULL") {
		t.Errorf("여행 %s", trips.sql)
	}
	for _, sent := range db.sent {
		used := map[string]bool{}
		for _, match := range placeholder.FindAllStringSubmatch(sent.sql, -1) {
			used[match[1]] = true
		}
		if len(used) != len(sent.args) {
			t.Errorf("자리 %d개, 인자 %d개: %s", len(used), len(sent.args), sent.sql)
		}
	}
}
