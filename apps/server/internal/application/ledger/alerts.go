package ledger

import (
	"context"
	"log/slog"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

const (
	// BudgetCheckJob은 예산, 정기 지출, 카드 대금, 보증 기간의 알림을 만든다. 매일 09:00에 실행한다.
	BudgetCheckJob = "ledger.budget_check"
	// WeeklyJob은 확인할 결제와 주간 요약의 알림을 만든다. 일요일 19:00에 실행한다.
	WeeklyJob = "ledger.weekly"
	// MonthlyJob은 월말 보고의 알림을 만든다. 매월 1일 08:00에 실행한다.
	MonthlyJob = "ledger.monthly"
	// TripSpendJob은 현지 21시인 여행의 지출 알림을 만든다. 매시 실행한다.
	TripSpendJob = "ledger.trip_spend"
)

// Alerts는 가계 알림을 계산한다. 두 사람의 알림은 각자 볼 수 있는 자료로 따로 계산한다.
type Alerts struct {
	Ledger   *Service
	Repo     AlertRepo
	Upcoming UpcomingReader
	Notifier Notifier
	Log      *slog.Logger
	Now      func() time.Time // 시험에서만 바꾼다. nil이면 time.Now이다
}

// AlertRepo는 Alerts의 저장소이다. postgres/ledger의 Repository가 구현한다.
type AlertRepo interface{}

// JobHandlers는 작업 종류별 처리 함수이다. 완성한 작업만 넣는다. 예약이 켜져 있어 넣는 즉시 실행된다.
func (a *Alerts) JobHandlers() map[string]func(context.Context, domain.OutboxJob) error {
	return map[string]func(context.Context, domain.OutboxJob) error{}
}
