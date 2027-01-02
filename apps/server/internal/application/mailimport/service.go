package mailimport

import (
	"context"
	"log/slog"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/secret"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const (
	// PollJob은 새 메일의 목록만 확인하고 메일마다 ImportJob을 등록한다. 1분마다 실행하며 처음에는 꺼져 있다.
	PollJob = "mail.poll"
	// ImportJob은 메일 한 통을 처리한다.
	ImportJob = "mail.import"
)

type Kind string

const (
	KindPayment Kind = "payment"
	KindBooking Kind = "booking"
	KindReceipt Kind = "receipt"
	KindOther   Kind = "other"
)

type State string

const (
	StateQueued State = "queued"
	StateDone   State = "done"
	StateFailed State = "failed"
)

// Message는 처리한 메일이다. 본문, 수신 주소, Message-ID는 넣지 않는다.
type Message struct {
	ID          domain.ID
	ReceivedAt  time.Time
	Subject     *string // 보관 기간이 지나면 nil
	Kind        *Kind
	State       State
	FailureCode *string
	ScanIDs     []domain.ID
	CaptureIDs  []domain.ID
}

// LogValue는 제목이 로그에 남지 않게 한다.
func (m Message) LogValue() slog.Value { return slog.StringValue(m.ID.String()) }

// UseCases는 HTTP가 쓰는 메일 목록이다. *Service가 구현한다.
type UseCases interface {
	// ListMessages는 내가 전달한 메일을 새것부터 반환한다.
	ListMessages(ctx context.Context, userSub string, page ports.PageRequest) (ports.Page[Message], error)
}

// Repo는 메일의 저장소이다. postgres/mailimport의 Store가 구현한다.
type Repo interface{}

type Service struct {
	Config   Config
	Tx       ports.TxManager
	Repo     Repo
	Jobs     kit.JobQueue
	Cipher   secret.Cipher
	Hasher   secret.Hasher
	Captures ledger.CaptureSink
	Log      *slog.Logger
	Now      func() time.Time // 시험에서만 바꾼다. nil이면 time.Now이다
}

var _ UseCases = (*Service)(nil)

// JobHandlers는 작업 종류별 처리 함수이다. 완성한 작업만 넣는다.
func (s *Service) JobHandlers() map[string]func(context.Context, domain.OutboxJob) error {
	return map[string]func(context.Context, domain.OutboxJob) error{}
}

func (s *Service) ListMessages(context.Context, string, ports.PageRequest) (ports.Page[Message], error) {
	return ports.Page[Message]{}, ledger.ErrNotReady
}
