package ledger

import (
	"slices"
	"strings"
	"testing"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
)

// 계산한 열이 읽는 거래와 계정도 공개 범위를 확인한다. 카드 대금의 예정액만 계정의 잔액처럼 비공개 거래를 더한다.
func TestStage6ColumnsCheckVisibility(t *testing.T) {
	for name, columns := range map[string]string{"recurring_rule": RecurringSync.Columns, "card_statement": StatementSync.Columns,
		"capture": CaptureSync.Columns, "savings_goal": GoalSync.Columns} {
		columns = strings.ReplaceAll(columns, statementExpected, "")
		reads := readsPrivate.FindAllStringSubmatch(columns, -1)
		if len(reads) == 0 {
			t.Errorf("%s: 확인할 조회가 없다", name)
		}
		for _, read := range reads {
			if !strings.Contains(columns, kit.VisibleClause(read[2], viewerParam)) {
				t.Errorf("%s: %s %q의 공개 범위를 확인하지 않음", name, read[1], read[2])
			}
		}
	}
}

// 원문, 키의 식별값, 중복 키는 어느 기기에도 보내지 않는다.
func TestCaptureColumnsHideRaw(t *testing.T) {
	for _, column := range []string{"raw_enc", "raw_key_id", "raw_expires_at", "dedup_key", "r.parsed,", "import_id", "mail_id"} {
		if strings.Contains(CaptureSync.Columns, column) {
			t.Errorf("%s을 읽는다", column)
		}
	}
}

func TestWarrantyPaging(t *testing.T) {
	cursor := kit.DateCursor{On: "2027-03-01", ID: sqlID()}
	sql, args := listSQL("me", app.TransactionQuery{HasWarranty: true}, 50, &cursor)
	if !strings.Contains(sql, "(r.warranty_until,r.id)>($3::text::date,$4)") || !strings.HasSuffix(sql, "ORDER BY r.warranty_until,r.id LIMIT $1") ||
		!strings.Contains(sql, "r.warranty_until>=(now() AT TIME ZONE 'Asia/Tokyo')::date") || !slices.Equal(args, []any{51, "me", "2027-03-01", cursor.ID}) {
		t.Fatalf("%s %v", sql, args)
	}
	if hidden, _ := hiddenCountSQL("me", app.TransactionQuery{HasWarranty: true}); strings.Contains(hidden, "warranty") {
		t.Error("제외 건수가 보증 기간으로 달라진다")
	}
}
