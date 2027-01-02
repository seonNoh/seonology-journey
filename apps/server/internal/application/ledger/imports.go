package ledger

import (
	"context"
	"log/slog"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/secret"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// ImportJob은 확정한 명세서의 줄을 CaptureSink에 저장한다.
const ImportJob = "ledger.import"

// Imports는 명세서이다. 줄의 저장과 판정은 Sink와 Previewer에 맡긴다.
type Imports struct {
	Ledger    *Service
	Repo      ImportRepo
	Jobs      kit.JobQueue
	Cipher    secret.Cipher
	Sink      CaptureSink
	Previewer CapturePreviewer
	Log       *slog.Logger
	Now       func() time.Time // 시험에서만 바꾼다. nil이면 time.Now이다
}

// ImportRepo는 Imports의 저장소이다. postgres/ledger의 Repository가 구현한다.
type ImportRepo interface{}

var _ ImportUseCases = (*Imports)(nil)

// JobHandlers는 작업 종류별 처리 함수이다. 완성한 작업만 넣는다.
func (i *Imports) JobHandlers() map[string]func(context.Context, domain.OutboxJob) error {
	return map[string]func(context.Context, domain.OutboxJob) error{}
}

func (i *Imports) ListProfiles(context.Context, string) ([]ImportProfile, error) {
	return nil, ErrNotReady
}

func (i *Imports) Preview(context.Context, string, ImportFile) (ImportPreview, error) {
	return ImportPreview{}, ErrNotReady
}

func (i *Imports) Commit(context.Context, string, ImportCommit) (BatchResult, error) {
	return BatchResult{}, ErrNotReady
}
