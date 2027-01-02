package household

import (
	"context"
	"log/slog"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// BenchmarkJob은 공공 통계를 받아 저장한다. 매월 10일 04:00에 실행한다. 키가 없는 통계는 건너뛰고 성공으로 끝낸다.
const BenchmarkJob = "household.benchmark"

// UseCases는 HTTP가 쓰는 가계 현황이다. month는 YYYY-MM이다. *Service가 구현한다.
type UseCases interface {
	GetOverview(ctx context.Context, userSub, month string) (Overview, error)
	GetReport(ctx context.Context, userSub, month string) (Report, error)
	// GetWeek는 on이 들어 있는 주이다.
	GetWeek(ctx context.Context, userSub string, on domain.Date) (Week, error)
	// GetBenchmarks는 저장한 통계만 읽는다. 키가 없거나 아직 받지 못했으면 ledger.ErrNotReady이다.
	GetBenchmarks(ctx context.Context, userSub string, source Source, month string) ([]Benchmark, error)
}

// Provider는 통계 하나를 받는다. 키가 주소에 들어가므로 오류에 주소를 넣지 않는다. outbound/statistics가 구현한다.
type Provider interface {
	Averages(ctx context.Context, period string) ([]Average, error)
}

// Repo는 가계 현황의 저장소이다. postgres/household의 Repository가 구현한다.
type Repo interface{}

type Service struct {
	Ledger    ledger.ReportUseCases
	Repo      Repo
	Upcoming  ledger.UpcomingReader
	Goals     ledger.GoalReader
	Providers map[Source]Provider // 키가 있는 통계만 넣는다
	Log       *slog.Logger
	Now       func() time.Time // 시험에서만 바꾼다. nil이면 time.Now이다
}

var _ UseCases = (*Service)(nil)

// JobHandlers는 작업 종류별 처리 함수이다. 완성한 작업만 넣는다. 예약이 켜져 있어 넣는 즉시 실행된다.
func (s *Service) JobHandlers() map[string]func(context.Context, domain.OutboxJob) error {
	return map[string]func(context.Context, domain.OutboxJob) error{}
}

func (s *Service) GetOverview(context.Context, string, string) (Overview, error) {
	return Overview{}, ledger.ErrNotReady
}

func (s *Service) GetReport(context.Context, string, string) (Report, error) {
	return Report{}, ledger.ErrNotReady
}

func (s *Service) GetWeek(context.Context, string, domain.Date) (Week, error) {
	return Week{}, ledger.ErrNotReady
}

func (s *Service) GetBenchmarks(context.Context, string, Source, string) ([]Benchmark, error) {
	return nil, ledger.ErrNotReady
}
