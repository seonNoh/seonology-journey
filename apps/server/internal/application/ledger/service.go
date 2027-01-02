package ledger

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// Service는 UseCases와 Classifier를 구현한다. 저장소는 모두 같은 DB를 가리켜야 한 트랜잭션으로 묶인다.
type Service struct {
	Tx           ports.TxManager
	Settings     SettingsRepo
	Accounts     AccountRepo
	Categories   CategoryRepo
	Merchants    MerchantRepo
	Rules        RuleRepo
	Transactions TransactionRepo
	Budgets      BudgetRepo
	Summaries    SummaryRepo
	Settlements  SettlementRepo
	Rates        FXRepo
	History      HistoryRepo
	// Provider는 저장된 환율이 없는 날짜를 채울 때 쓴다. nil이면 저장된 환율만 쓴다.
	Provider FXProvider
	// Now는 시험에서만 바꾼다. nil이면 time.Now이다.
	Now func() time.Time
	// AudienceChanged는 공개 범위를 바꾼 트랜잭션에서 부른다. 연결된 영수증의 공개 범위도 바뀌었으므로 영수증의 방문을 다시 본다.
	// nil이면 부르지 않는다.
	AudienceChanged func(ctx context.Context, userSub string, saved Transaction) error
	// Installments는 할부 회차를 저장한다. nil이면 할부가 있는 저장을 ErrNotReady로 거절한다.
	Installments InstallmentWriter
	// TransactionSaved는 거래를 만들거나 고친 트랜잭션에서 저장한 뒤에 부른다. 지우거나 되살릴 때는 부르지 않는다.
	// 작업만 등록하고 다른 행을 잠그지 않는다. 작업의 중복 키에는 거래 ID를 넣는다. 여러 거래가 같은 키를 쓰면
	// 계정의 잠금과 순서가 엇갈려 교착될 수 있다. nil이면 부르지 않는다.
	TransactionSaved func(ctx context.Context, userSub string, saved Transaction) error
}

// HistoryRepo는 가구 설정과 잔액 맞추기에 쓰는 지난 자료의 합계이다.
type HistoryRepo interface {
	// BalanceOn은 그 날짜까지의 계정 잔액이다. AccountRepo의 잔액처럼 상대의 비공개 거래도 포함한다.
	BalanceOn(ctx context.Context, userSub string, accountID domain.ID, on domain.Date) (int64, error)
	SaveSnapshot(ctx context.Context, userSub string, snapshot Snapshot) error
	// SharedIncome은 from부터 to까지 사람마다 받은 수입이다. 두 사람이 모두 볼 수 있는 거래만 더한다.
	// 비공개 수입을 더하면 분담 비율로 상대의 수입을 짐작할 수 있다.
	SharedIncome(ctx context.Context, userSub string, from, to domain.Date) (map[string]int64, error)
}

// Snapshot은 사람이 확인한 잔액이다. BaseJPY는 평가액이 있으면 평가액, 없으면 잔액의 엔 환산액이다.
type Snapshot struct {
	AccountID        domain.ID
	On               domain.Date
	BalanceMinor     int64
	MarketValueMinor *int64
	BaseJPY          int64
}

var (
	_ Writer              = (*Service)(nil)
	_ Classifier          = (*Service)(nil)
	_ SettingsUseCases    = (*Service)(nil)
	_ AccountUseCases     = (*Service)(nil)
	_ CatalogUseCases     = (*Service)(nil)
	_ TransactionUseCases = (*Service)(nil)
)

// homeZone은 계정 잔액과 시작 잔액의 기준 시간대이다.
const homeZone = "Asia/Tokyo"

var homeLocation = time.FixedZone(homeZone, 9*60*60)

func (s *Service) today() domain.Date {
	return domain.Date(s.now().In(homeLocation).Format(time.DateOnly))
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func newID() (domain.ID, error) {
	id, err := uuid.NewV7()
	return domain.ID(id), err
}

func invalid(field string) error { return fmt.Errorf("%w: %s", domain.ErrValidation, field) }

// moneyError는 domain/ledger의 오류를 400으로 답할 오류로 바꾼다.
func moneyError(err error) error {
	switch {
	case err == nil, errors.Is(err, domain.ErrValidation):
		return err
	case errors.Is(err, money.ErrValidation), errors.Is(err, money.ErrCurrencyMismatch),
		errors.Is(err, money.ErrOverflow), errors.Is(err, money.ErrUnbalanced):
		return fmt.Errorf("%w: %w", domain.ErrValidation, err)
	}
	return err
}

// text는 앞뒤 공백을 떼고 길이를 확인한다.
func text(value, field string, limit int) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" || utf8.RuneCountInString(value) > limit || strings.ContainsRune(value, 0) {
		return "", invalid(field)
	}
	return value, nil
}

// optionalText는 빈 글을 nil로 바꾼다.
func optionalText(value *string, field string, limit int) (*string, error) {
	if value == nil || strings.TrimSpace(*value) == "" {
		return nil, nil
	}
	result, err := text(*value, field, limit)
	return &result, err
}

func patchText(target **string, patch ports.PatchField[string], field string, limit int) error {
	if !patch.Set {
		return nil
	}
	value, err := optionalText(patch.Value, field, limit)
	if err == nil {
		*target = value
	}
	return err
}

func setPatch[T any](target **T, patch ports.PatchField[T]) {
	if patch.Set {
		*target = patch.Value
	}
}

func setValue[T any](target *T, value *T) {
	if value != nil {
		*target = *value
	}
}

func valueOr[T any](value *T, fallback T) T {
	if value == nil {
		return fallback
	}
	return *value
}

func sameValue[T comparable](a, b *T) bool {
	return a == b || a != nil && b != nil && *a == *b
}
