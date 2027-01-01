package places

import (
	"strings"
	"testing"

	pgkit "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
)

// 상대의 비공개 영수증과 거래가 방문으로 드러나지 않도록 visible_to가 있는 표마다 조건이 있어야 한다.
func TestReceiptSQLFiltersRows(t *testing.T) {
	for name, sql := range map[string]string{"LockReceiptSource": sigLockReceiptSQL, "ClusterSources": sigDayReceiptSQL} {
		for _, alias := range []string{"r", "t"} {
			if !strings.Contains(sql, pgkit.VisibleClause(alias, 1)) {
				t.Errorf("%s: %s is read without the visibility condition", name, alias)
			}
		}
	}
	for _, condition := range []string{"r.visibility = 'shared'", "t.visibility = 'shared'", "r.kind = 'sale'", "r.deleted_at IS NULL"} {
		if !strings.Contains(sigDayReceiptSQL, condition) {
			t.Errorf("visit.cluster reads receipts without %s", condition)
		}
	}
}
