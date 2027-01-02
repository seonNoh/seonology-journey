// Package household는 가계 현황의 조회 SQL과 공공 통계의 저장이다.
package household

import (
	pgkit "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/household"
)

type Repository struct{ pgkit.Source }

var _ app.Repo = Repository{}
