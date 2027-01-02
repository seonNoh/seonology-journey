package household

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	household "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/household"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
)

// UseCases는 HTTP가 쓰는 가계 현황이다. month는 YYYY-MM이다. *Service가 구현한다.
type UseCases interface {
	// GetOverview는 아직 시작하지 않은 달이면 domain.ErrValidation이다.
	GetOverview(ctx context.Context, userSub, month string) (Overview, error)
	GetReport(ctx context.Context, userSub, month string) (Report, error)
	// GetWeek는 on이 들어 있는 주이다.
	GetWeek(ctx context.Context, userSub string, on domain.Date) (Week, error)
	// GetBenchmarks는 저장한 통계만 읽는다. 키가 없거나 아직 받지 못했으면 ledger.ErrNotReady이다.
	GetBenchmarks(ctx context.Context, userSub string, source Source, month string) ([]Benchmark, error)
}

// Service의 Ledger에는 ledger.PlannedService를 넣는다. *ledger.Service를 넣으면 월말 보고의 요약에 정기 지출이 빠진다.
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
	return map[string]func(context.Context, domain.OutboxJob) error{
		BenchmarkJob: func(ctx context.Context, _ domain.OutboxJob) error { return s.FetchBenchmarks(ctx) },
	}
}

// homeLocation은 가구의 오늘을 정하는 시간대이다.
var homeLocation = time.FixedZone("Asia/Tokyo", 9*60*60)

func (s *Service) today() domain.Date {
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	return dateOf(now().In(homeLocation))
}

func (s *Service) log() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.Default()
}

func invalid(field string) error { return fmt.Errorf("%w: %s", domain.ErrValidation, field) }

// calculated는 계산 범위를 벗어난 금액을 400으로 답할 오류로 바꾼다.
func calculated(err error) error {
	if errors.Is(err, household.ErrOverflow) || errors.Is(err, money.ErrOverflow) || errors.Is(err, money.ErrValidation) || errors.Is(err, money.ErrCurrencyMismatch) {
		return fmt.Errorf("%w: %w", domain.ErrValidation, err)
	}
	return err
}

func timeOf(date domain.Date) time.Time {
	value, _ := time.Parse(time.DateOnly, string(date))
	return value
}

func dateOf(value time.Time) domain.Date { return domain.Date(value.Format(time.DateOnly)) }

func addDays(date domain.Date, days int) domain.Date { return dateOf(timeOf(date).AddDate(0, 0, days)) }

// addMonths는 28일까지의 날짜에만 쓴다.
func addMonths(date domain.Date, months int) domain.Date {
	return dateOf(timeOf(date).AddDate(0, months, 0))
}

func daysFrom(from, to domain.Date) int { return int(timeOf(to).Sub(timeOf(from)).Hours() / 24) }

func monthName(date domain.Date) string { return string(date)[:7] }

// firstOf는 YYYY-MM의 1일이다.
func firstOf(month string) (domain.Date, error) {
	first, err := time.Parse("2006-01", month)
	if err != nil {
		return "", invalid("월")
	}
	return dateOf(first), nil
}
