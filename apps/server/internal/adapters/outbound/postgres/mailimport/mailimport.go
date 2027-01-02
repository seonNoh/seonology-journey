// Package mailimport는 처리한 메일의 저장이다.
package mailimport

import (
	pgkit "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/mailimport"
)

type Store struct{ pgkit.Source }

var _ app.Repo = Store{}
