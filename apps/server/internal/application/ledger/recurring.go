package ledger

import (
	"context"
	"log/slog"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const (
	// RecurringJob은 예정일이 된 정기 지출을 거래로 만든다. 매일 05:00에 실행한다.
	RecurringJob = "ledger.recurring"
	// StatementsJob은 카드 대금을 만들고 카드 줄과 할부 회차를 연결한다. 매일 05:20에 실행한다.
	StatementsJob = "ledger.statements"
	// SnapshotJob은 계정마다 잔액을 기록한다. 매일 05:40에 실행한다.
	SnapshotJob = "ledger.snapshot"
)

// Plans는 정기 지출, 카드 대금, 할부, 적립 목표, 잔액 기록이다.
type Plans struct {
	Ledger *Service // 거래는 Writer의 함수로만 바꾼다
	Repo   PlanRepo
	Jobs   kit.JobQueue
	Log    *slog.Logger
	Now    func() time.Time // 시험에서만 바꾼다. nil이면 time.Now이다
}

// PlanRepo는 Plans의 저장소이다. postgres/ledger의 Repository가 구현한다.
type PlanRepo interface{}

var (
	_ PlanUseCases      = (*Plans)(nil)
	_ InstallmentWriter = (*Plans)(nil)
	_ UpcomingReader    = (*Plans)(nil)
)

// JobHandlers는 작업 종류별 처리 함수이다. 완성한 작업만 넣는다. 예약이 켜져 있어 넣는 즉시 실행된다.
func (p *Plans) JobHandlers() map[string]func(context.Context, domain.OutboxJob) error {
	return map[string]func(context.Context, domain.OutboxJob) error{}
}

func (p *Plans) ListRecurring(context.Context, string, RecurringQuery) (ports.Page[RecurringRule], error) {
	return ports.Page[RecurringRule]{}, ErrNotReady
}

func (p *Plans) CreateRecurring(context.Context, string, RecurringRuleInput) (RecurringRule, error) {
	return RecurringRule{}, ErrNotReady
}

func (p *Plans) PatchRecurring(context.Context, string, domain.ID, RecurringRulePatch) (RecurringRule, error) {
	return RecurringRule{}, ErrNotReady
}

func (p *Plans) ResolveOccurrence(context.Context, string, domain.ID, OccurrenceInput) (Occurrence, error) {
	return Occurrence{}, ErrNotReady
}

func (p *Plans) ListSuggestions(context.Context, string) ([]RecurringSuggestion, error) {
	return nil, ErrNotReady
}

func (p *Plans) DismissSuggestion(context.Context, string, domain.ID) error { return ErrNotReady }

func (p *Plans) Upcoming(context.Context, string, domain.Date, domain.Date) ([]UpcomingItem, error) {
	return nil, ErrNotReady
}
