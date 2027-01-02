package ledger

import (
	"context"
	"log/slog"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/secret"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// CaptureMatchJob은 결제 한 건을 거래와 연결한다. 등록할 때, 24시간 뒤, 금액이 같은 거래가 생겼을 때 실행한다.
const CaptureMatchJob = "capture.match"

// Captures는 결제 수집과 교통카드이다.
type Captures struct {
	Ledger   *Service // 거래는 Writer의 함수로만 바꾼다
	Repo     CaptureRepo
	Jobs     kit.JobQueue
	Cipher   secret.Cipher
	Hasher   secret.Hasher
	Notifier Notifier // nil이면 자동 확정을 알리지 않는다
	Log      *slog.Logger
	Now      func() time.Time // 시험에서만 바꾼다. nil이면 time.Now이다
}

// CaptureRepo는 Captures의 저장소이다. postgres/ledger의 Repository가 구현한다.
type CaptureRepo interface{}

var (
	_ CaptureUseCases  = (*Captures)(nil)
	_ CaptureSink      = (*Captures)(nil)
	_ CapturePreviewer = (*Captures)(nil)
	_ CaptureMatcher   = (*Captures)(nil)
)

// JobHandlers는 작업 종류별 처리 함수이다. 완성한 작업만 넣는다.
func (c *Captures) JobHandlers() map[string]func(context.Context, domain.OutboxJob) error {
	return map[string]func(context.Context, domain.OutboxJob) error{}
}

func (c *Captures) ListCaptures(context.Context, string, CaptureQuery) (ports.Page[Capture], error) {
	return ports.Page[Capture]{}, ErrNotReady
}

func (c *Captures) GetCapture(context.Context, string, domain.ID) (Capture, error) {
	return Capture{}, ErrNotReady
}

func (c *Captures) CreateCaptures(context.Context, string, []CaptureInput) (CaptureBatch, error) {
	return CaptureBatch{}, ErrNotReady
}

func (c *Captures) ResolveCapture(context.Context, string, domain.ID, CaptureResolution) (Capture, error) {
	return Capture{}, ErrNotReady
}

func (c *Captures) ListCaptureRules(context.Context, string) ([]CaptureRule, error) {
	return nil, ErrNotReady
}

func (c *Captures) SaveCaptures(context.Context, string, []NewCapture) (CaptureBatch, error) {
	return CaptureBatch{}, ErrNotReady
}
