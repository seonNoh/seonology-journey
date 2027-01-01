package receipts

import (
	"strings"
	"testing"

	pgkit "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
)

// 상대의 비공개 자료가 후보나 하위 조회로 나오지 않도록 visible_to가 있는 표마다 조건이 있어야 한다.
// 실제 결과는 postgres/review의 통합 시험이 확인한다.
func TestMatchSQLFiltersRows(t *testing.T) {
	for name, test := range map[string]struct {
		sql     string
		aliases []string
	}{
		"DuplicateCandidates": {duplicateSQL, []string{"r", "t"}},
		"MatchTargets":        {targetSQL, []string{"t", "r", "a"}},
	} {
		for _, alias := range test.aliases {
			if !strings.Contains(test.sql, pgkit.VisibleClause(alias, 1)) {
				t.Errorf("%s: %s is read without the visibility condition", name, alias)
			}
		}
	}
}
