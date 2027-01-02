package ledger

import (
	"context"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/notices"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// 6단계 기능은 *Service에 더하지 않고 Plans, Captures, Imports, Alerts가 나누어 맡는다.
// 서로의 구현을 부르지 않고 아래의 포트만 쓴다. 거래는 Writer로만 바꾼다.
// 작업은 사람이 없으므로 자료의 주인(visible_to, 없으면 만든 사람)을 userSub로 넘긴다.

// PlanUseCases는 정기 지출, 카드 대금, 적립 목표이다. *Plans가 구현한다.
type PlanUseCases interface {
	ListRecurring(ctx context.Context, userSub string, query RecurringQuery) (ports.Page[RecurringRule], error)
	// CreateRecurring은 LinkTransactions의 거래에 규칙과 예정일을 적는다. 볼 수 없는 거래가 있으면 domain.ErrValidation이다.
	CreateRecurring(ctx context.Context, userSub string, in RecurringRuleInput) (RecurringRule, error)
	PatchRecurring(ctx context.Context, userSub string, id domain.ID, in RecurringRulePatch) (RecurringRule, error)
	// ResolveOccurrence는 한 회차를 확정하거나 건너뛴다. 이미 처리한 회차이면 domain.ErrConflict이다.
	ResolveOccurrence(ctx context.Context, userSub string, id domain.ID, in OccurrenceInput) (Occurrence, error)
	ListSuggestions(ctx context.Context, userSub string) ([]RecurringSuggestion, error)
	// DismissSuggestion은 여러 번 불러도 결과가 같다.
	DismissSuggestion(ctx context.Context, userSub string, merchantID domain.ID) error
	// ListStatements는 지불을 마친 카드 대금도 반환한다.
	ListStatements(ctx context.Context, userSub string, query StatementQuery) (ports.Page[CardStatement], error)
	PatchStatement(ctx context.Context, userSub string, id domain.ID, in CardStatementPatch) (CardStatement, error)
	GoalReader
	CreateGoal(ctx context.Context, userSub string, in SavingsGoalInput) (SavingsGoal, error)
	PatchGoal(ctx context.Context, userSub string, id domain.ID, in SavingsGoalPatch) (SavingsGoal, error)
	// AddGoalEntry는 적립을 기록하고 목표의 version을 올린다. 같은 ID의 기록이 있으면 더하지 않는다.
	AddGoalEntry(ctx context.Context, userSub string, id domain.ID, in GoalEntryInput) (SavingsGoal, error)
}

// CaptureUseCases는 결제 수집과 교통카드이다. *Captures가 구현한다.
type CaptureUseCases interface {
	ListCaptures(ctx context.Context, userSub string, query CaptureQuery) (ports.Page[Capture], error)
	GetCapture(ctx context.Context, userSub string, id domain.ID) (Capture, error)
	// CreateCaptures는 가린 문구나 교통카드가 있는데 키가 없으면 하나도 저장하지 않고 ErrNotReady이다.
	CreateCaptures(ctx context.Context, userSub string, in []CaptureInput) (CaptureBatch, error)
	ResolveCapture(ctx context.Context, userSub string, id domain.ID, in CaptureResolution) (Capture, error)
	// ListCaptureRules는 끈 규칙도 반환한다.
	ListCaptureRules(ctx context.Context, userSub string) ([]CaptureRule, error)
	// ListStations는 이름을 적은 역과, 내 기록에 있지만 이름이 없는 역이다.
	ListStations(ctx context.Context, userSub string) ([]TransitStation, error)
	PutStation(ctx context.Context, userSub string, code TransitCode, name string) (TransitStation, error)
}

// ImportUseCases는 명세서이다. *Imports가 구현한다.
type ImportUseCases interface {
	ListProfiles(ctx context.Context, userSub string) ([]ImportProfile, error)
	// Preview는 원문을 암호화해 저장하므로 키가 없으면 ErrNotReady이다. 거래와 결제는 바꾸지 않는다.
	Preview(ctx context.Context, userSub string, in ImportFile) (ImportPreview, error)
	// Commit은 파일을 다시 읽어 중복과 권한을 검사하고 저장할 작업을 등록한다. 제외한 줄이 다른 두 번째 확정은 domain.ErrConflict이다.
	Commit(ctx context.Context, userSub string, in ImportCommit) (BatchResult, error)
}

// InstallmentWriter는 할부를 저장한다. *Plans가 구현하고 Service.Installments에 넣는다.
type InstallmentWriter interface {
	// SaveInstallment는 거래를 저장한 트랜잭션에서 부르며 거래의 행이 잠겨 있다. in이 nil이면 할부를 지운다.
	// 지출이 아니거나, 신용카드 한 장으로 내지 않았거나, 횟수와 금액이 범위를 벗어나면 domain.ErrValidation이다.
	// 이미 낸 회차와 사람이 수수료를 지운 회차는 바꾸지 않는다.
	SaveInstallment(ctx context.Context, userSub string, saved Transaction, in *Installment) (*Installment, error)
	// SplitAgain은 금액이나 날짜가 바뀐 거래의 회차를 저장된 조건으로 다시 계산한다. 할부가 없으면 아무것도 하지 않는다.
	SplitAgain(ctx context.Context, userSub string, saved Transaction) error
	// PurchaseChanged는 구매의 취소, 삭제, 되살리기를 이미 만든 수수료 거래에도 적용한다. 잔액을 다시 알려야 하는 계정을 반환하고
	// TouchAccounts는 부르지 않는다. 사람이 따로 취소하거나 지운 수수료는 구매를 되돌려도 그대로 둔다.
	PurchaseChanged(ctx context.Context, userSub string, before, after Transaction) ([]domain.ID, error)
}

// CaptureSink는 결제를 저장하는 유일한 입구이다. 휴대폰, 명세서, 메일이 함께 쓴다. *Captures가 구현한다.
type CaptureSink interface {
	// SaveCaptures는 중복 키가 있는 결제를 건너뛰고 나머지를 저장한 뒤 capture.match 작업을 등록한다.
	// 바깥에 트랜잭션이 있으면 이어 쓴다. 키가 없는데 Raw가 있으면 하나도 저장하지 않고 ErrNotReady이다.
	SaveCaptures(ctx context.Context, userSub string, captures []NewCapture) (CaptureBatch, error)
}

// CapturePreviewer는 저장하지 않고 명세서의 줄을 판정한다. 결과의 순서와 수는 captures와 같다. *Captures가 구현한다.
type CapturePreviewer interface {
	PreviewCaptures(ctx context.Context, userSub string, captures []NewCapture) ([]CapturePreview, error)
}

// CaptureMatcher는 결제 한 건을 거래와 연결한다. 이미 처리한 결제이면 아무것도 하지 않는다. *Captures가 구현한다.
type CaptureMatcher interface {
	MatchCapture(ctx context.Context, userSub string, id domain.ID) error
}

// UpcomingReader는 from부터 to까지 나갈 정기 지출, 카드 대금, 할부 회차이며 둘 다 포함한다. *Plans가 구현한다.
// 볼 수 없는 계정의 항목은 빼고 DueOn, RefID 순서로 반환한다. 이미 낸 항목과 건너뛴 회차는 넣지 않는다.
// 카드 대금에 넣은 할부 회차는 카드 대금으로만 나온다.
type UpcomingReader interface {
	Upcoming(ctx context.Context, userSub string, from, to domain.Date) ([]UpcomingItem, error)
}

// GoalReader는 적립 목표를 기한이 가까운 순서로 반환한다. *Plans가 구현한다.
type GoalReader interface {
	ListGoals(ctx context.Context, userSub string, query GoalQuery) (ports.Page[SavingsGoal], error)
}

// Notifier는 알림을 저장하고 보낼 작업을 등록한다. *notices.Service가 구현한다.
// 같은 DedupKey는 한 번만 저장한다. 트랜잭션 안에서 불러도 되며 외부 서비스를 부르지 않는다.
// 트랜잭션 안에서는 다른 행을 모두 저장한 뒤 마지막에 부른다. 묶어 보내는 알림은 여러 거래가 같은 작업 키를 쓰므로
// 먼저 부르고 나서 행을 잠그면 교착될 수 있다.
type Notifier interface {
	Notify(ctx context.Context, notice notices.Notice) (bool, error)
}

var _ Notifier = (*notices.Service)(nil)
