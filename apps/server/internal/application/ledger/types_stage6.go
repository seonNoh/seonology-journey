package ledger

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/secret"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// MaxImportBytes는 명세서 파일의 최대 크기이다.
const MaxImportBytes = 5 << 20

var (
	// ErrTooLarge는 파일이 MaxImportBytes나 줄 수의 한도보다 큰 경우이다. HTTP에서는 413이다.
	ErrTooLarge = errors.New("파일이 너무 큽니다")
	// ErrNotReady는 암호화 키나 외부 서비스의 설정이 없는 경우이다. HTTP에서는 503이다.
	ErrNotReady = fmt.Errorf("%w: 설정 없음", domain.ErrProviderUnavailable)
)

// Installment는 거래에 딸린 할부이다. FeeMinor는 모든 회차의 수수료 합계이고 통화는 카드 계정의 통화이다.
type Installment struct {
	Count    int // 2~60
	FeeMinor int64
	FirstDue domain.Date // 첫 출금일
}

type HolidayShift string

const (
	ShiftNone     HolidayShift = "none"
	ShiftNext     HolidayShift = "next"
	ShiftPrevious HolidayShift = "previous"
)

// RecurringRule은 정기 지출, 정기 수입, 정기 이체이다. 계정이 공동이 아니면 계정의 주인만 볼 수 있다.
type RecurringRule struct {
	ID           domain.ID
	Name         string
	Type         TransactionType // expense, income, transfer
	RRule        string          // RFC 5545. 매주, 매월, 매년과 INTERVAL만 쓴다
	Timezone     string
	AccountID    domain.ID
	ToAccountID  *domain.ID
	CategoryID   *domain.ID
	MerchantID   *domain.ID
	Amount       money.Money
	LastAmount   *money.Money // 조회하는 사람이 볼 수 있는 가장 최근 거래의 금액
	ToleranceBps int
	HolidayShift HolidayShift
	Scope        Scope
	AutoPost     bool
	NextOn       *domain.Date
	EndedOn      *domain.Date
	CreatedBy    string
	Version      int
}

type RecurringRuleInput struct {
	ID               domain.ID
	Name             string
	Type             TransactionType
	RRule            string
	Timezone         *string
	AccountID        domain.ID
	ToAccountID      *domain.ID
	CategoryID       *domain.ID
	MerchantID       *domain.ID
	Amount           money.Money
	ToleranceBps     *int
	HolidayShift     *HolidayShift
	Scope            *Scope
	AutoPost         *bool
	LinkTransactions []domain.ID // 이 규칙으로 묶을 지난 거래
}

type RecurringRulePatch struct {
	Version      int
	Name         *string
	RRule        *string
	AccountID    *domain.ID
	ToAccountID  ports.PatchField[domain.ID]
	CategoryID   ports.PatchField[domain.ID]
	Amount       *money.Money
	ToleranceBps *int
	HolidayShift *HolidayShift
	Scope        *Scope
	AutoPost     *bool
	EndedOn      ports.PatchField[domain.Date]
}

type RecurringQuery struct {
	ports.PageRequest
	IncludeClosed bool
}

// RecurringSuggestion은 지난 거래에서 찾은 정기 지출의 후보이다.
type RecurringSuggestion struct {
	MerchantID     domain.ID
	Name           string
	Amount         money.Money
	RRule          string
	TransactionIDs []domain.ID
}

type OccurrenceAction string

const (
	OccurrenceConfirm OccurrenceAction = "confirm"
	OccurrenceSkip    OccurrenceAction = "skip"
)

// OccurrenceInput의 Version은 규칙의 version이다.
type OccurrenceInput struct {
	Version int
	Action  OccurrenceAction
	DueOn   domain.Date
	Amount  *money.Money
	PaidOn  *domain.Date
}

// Occurrence의 Transaction은 건너뛴 회차이면 nil이다.
type Occurrence struct {
	Rule        RecurringRule
	Transaction *Transaction
}

type StatementState string

const (
	StatementOpen   StatementState = "open"
	StatementBilled StatementState = "billed"
	StatementPaid   StatementState = "paid"
)

// CardStatement의 금액은 카드 계정의 통화이다.
type CardStatement struct {
	ID                   domain.ID
	AccountID            domain.ID
	PeriodEnd            domain.Date
	DueOn                domain.Date
	ExpectedMinor        int64  // 이용액에서 환불을 빼고 할부 회차를 더한 금액. 저장하지 않는다
	BilledMinor          *int64 // 사람이나 명세서가 확정한 금액
	State                StatementState
	PaymentTransactionID *domain.ID
	Version              int
}

// StatementQuery의 From과 To는 출금일이며 둘 다 포함한다.
type StatementQuery struct {
	ports.PageRequest
	AccountID *domain.ID
	From      *domain.Date
	To        *domain.Date
}

type CardStatementPatch struct {
	Version              int
	DueOn                *domain.Date
	BilledMinor          ports.PatchField[int64]
	PaymentTransactionID ports.PatchField[domain.ID]
}

// SavingsGoal은 두 사람이 함께 보는 적립 목표이다. 연결한 계정이 나중에 비공개가 되면 상대에게는 AccountID가 비어 있다.
type SavingsGoal struct {
	ID                 domain.ID
	Name               string
	Target             money.Money
	DueOn              *domain.Date
	TripID             *domain.ID
	AccountID          *domain.ID
	MonthlyMinor       *int64
	SavedMinor         int64
	NeededMonthlyMinor *int64 // 기한까지 매달 넣어야 하는 금액. 기한이 없거나 지났거나 목표를 닫았으면 nil
	ClosedAt           *time.Time
	Version            int
}

type SavingsGoalInput struct {
	ID           domain.ID
	Name         string
	Target       money.Money
	DueOn        *domain.Date
	TripID       *domain.ID
	AccountID    *domain.ID
	MonthlyMinor *int64
}

type SavingsGoalPatch struct {
	Version      int
	Name         *string
	Target       *money.Money
	DueOn        ports.PatchField[domain.Date]
	TripID       ports.PatchField[domain.ID]
	AccountID    ports.PatchField[domain.ID]
	MonthlyMinor ports.PatchField[int64]
	Closed       *bool
}

type GoalQuery struct {
	ports.PageRequest
	IncludeClosed bool
}

// GoalEntryInput의 AmountMinor는 목표의 통화이고 꺼낼 때는 음수이다.
type GoalEntryInput struct {
	ID          domain.ID
	AmountMinor int64
	AddedOn     domain.Date
}

// UpcomingItem은 아직 나가지 않은 정기 지출, 카드 대금, 할부 회차이다.
type UpcomingItem struct {
	UpcomingPayment
	AccountID     domain.ID
	Type          TransactionType // 정기 수입은 income, 계정 사이의 정기 이체는 transfer
	Scope         Scope
	TransactionID *domain.ID // 이미 만든 pending 거래. 있으면 지출 합계에 들어 있으므로 다시 더하지 않는다
}

type CaptureSource string

const (
	CaptureNotification CaptureSource = "notification"
	CaptureEmail        CaptureSource = "email"
	CaptureCSV          CaptureSource = "csv"
	CaptureNFC          CaptureSource = "nfc"
)

type CaptureKind string

const (
	CapturePayment    CaptureKind = "payment"
	CaptureRefund     CaptureKind = "refund"
	CaptureCharge     CaptureKind = "charge" // 교통카드와 전자화폐의 충전
	CaptureTransfer   CaptureKind = "transfer"
	CaptureCancel     CaptureKind = "cancel"
	CaptureCorrection CaptureKind = "correction"
)

type CaptureState string

const (
	CaptureNew       CaptureState = "new"
	CaptureWaiting   CaptureState = "waiting" // review_at이 있을 때만 확인함에 나온다
	CaptureMatched   CaptureState = "matched"
	CaptureAccepted  CaptureState = "accepted"
	CaptureDismissed CaptureState = "dismissed"
)

// Capture는 수집한 결제이다. 수집한 사람만 볼 수 있다. 원문, 중복 키, 카드 번호는 넣지 않는다.
type Capture struct {
	ID            domain.ID
	Source        CaptureSource
	Kind          CaptureKind
	State         CaptureState
	OwnerSub      string
	AccountID     *domain.ID
	Amount        *money.Money
	MerchantText  *string
	OccurredAt    *time.Time
	OccurredOn    *domain.Date // 시각을 모르는 결제의 현지 날짜
	OccurredTZ    string
	CardLast4     *string
	FromStation   *TransitStation
	ToStation     *TransitStation
	TransactionID *domain.ID
	Candidates    []MatchCandidate // GetCapture만 채운다
	CreatedAt     time.Time
	Version       int
}

// MatchCandidate는 확인함에 보여 줄 연결 후보이다.
type MatchCandidate struct {
	TransactionID domain.ID
	Score         int
	BookedOn      domain.Date
	Total         money.Money
	MerchantName  *string
}

type CaptureQuery struct {
	ports.PageRequest
	State *CaptureState // nil이면 처리한 결제까지 모두
}

// CaptureInput은 휴대폰이 보낸 결제이다. 서버는 DedupKey에 소유자와 경로를 더해 다시 계산한다.
type CaptureInput struct {
	ID           domain.ID
	Source       CaptureSource
	Kind         *CaptureKind
	AccountID    *domain.ID
	Amount       *money.Money
	MerchantText *string
	OccurredAt   *time.Time
	OccurredOn   *domain.Date
	OccurredTZ   *string
	CardLast4    *string
	DedupKey     string       // SHA-256의 소문자 16진수
	MaskedText   *secret.Text // 숫자를 가린 알림 문구. 있으면 암호화 키가 필요하다
	Parsed       json.RawMessage
	Transit      *TransitUse
}

// TransitUse는 교통카드에 남은 기록 한 줄이다. CardID는 중복 키를 계산한 뒤 버린다.
type TransitUse struct {
	CardID       secret.Text // IDm
	Serial       int
	BalanceMinor int64
	Process      int
	From         *TransitCode
	To           *TransitCode
}

type TransitCode struct {
	Region  int `json:"region"`
	Line    int `json:"line"`
	Station int `json:"station"`
}

// TransitStation의 Name은 아직 이름을 적지 않은 역이면 nil이다.
type TransitStation struct {
	TransitCode
	Name *string
}

// NewCapture는 CaptureSink에 넘기는 결제 한 건이다. 휴대폰, 명세서, 메일이 모두 이 타입으로 저장한다.
type NewCapture struct {
	ID           domain.ID
	Source       CaptureSource
	Kind         CaptureKind
	AccountID    *domain.ID
	Amount       *money.Money // 0 이상. 방향은 Kind가 정한다
	MerchantText *string
	OccurredAt   *time.Time
	OccurredOn   *domain.Date
	OccurredTZ   string
	CardLast4    *string
	// DedupKeys의 첫 값을 저장한다. 나머지는 암호화 키를 바꾸기 전에 저장한 중복을 찾는 값이다.
	// 교통카드가 아니면 secret.Digest(소유자, 경로, 출처가 정한 값) 하나이다.
	DedupKeys [][]byte
	Detail    CaptureDetail
	Raw       *secret.Text // 숫자를 가린 원문. SaveCaptures가 암호화한다
	ImportID  *domain.ID
	MailID    *domain.ID
}

// CaptureDetail은 ledger_captures.parsed에 저장하는 값이다. 여기에 없는 값은 저장하지 않는다. 카드 번호와 원문을 넣지 않는다.
type CaptureDetail struct {
	From         *TransitCode `json:"from,omitempty"`
	To           *TransitCode `json:"to,omitempty"`
	Process      *int         `json:"process,omitempty"`
	BalanceMinor *int64       `json:"balance_minor,omitempty"`

	Line         *int    `json:"line,omitempty"` // 명세서의 줄 번호
	ExternalID   string  `json:"external_id,omitempty"`
	Category     string  `json:"category,omitempty"` // 다른 가계부에서 쓴 분류의 이름
	Subcategory  string  `json:"subcategory,omitempty"`
	Installment  string  `json:"installment,omitempty"` // 명세서에 적힌 지불 방법
	FeeMinor     *int64  `json:"fee_minor,omitempty"`
	LocalMinor   *int64  `json:"local_minor,omitempty"` // 현지 통화로 낸 금액
	LocalCode    string  `json:"local_currency,omitempty"`
	Rate         string  `json:"rate,omitempty"`
	Counterparty *string `json:"counterparty,omitempty"` // 이체의 상대 계정 이름
}

// CaptureBatch의 Duplicates에는 상대가 먼저 저장한 교통카드 기록도 들어간다. 그 기록은 Captures에 넣지 않는다.
type CaptureBatch struct {
	Captures   []Capture
	Duplicates int
}

type PreviewStatus string

const (
	PreviewNew       PreviewStatus = "new"
	PreviewDuplicate PreviewStatus = "duplicate"
	PreviewMatched   PreviewStatus = "matched"
)

// CapturePreview는 저장하지 않고 판정한 결과이다. TransactionID는 볼 수 있는 거래일 때만 있다.
type CapturePreview struct {
	Status        PreviewStatus
	TransactionID *domain.ID
}

type CaptureAction string

const (
	CaptureAccept  CaptureAction = "accept"
	CaptureLink    CaptureAction = "link"
	CaptureDismiss CaptureAction = "dismiss"
)

type CaptureResolution struct {
	Version       int
	Action        CaptureAction
	TransactionID *domain.ID // link에서만 쓴다
	AccountID     *domain.ID
	CategoryID    *domain.ID
	Scope         *Scope
	TripID        ports.PatchField[domain.ID]
	Visibility    *Visibility // 서버만 정한다. HTTP로 받지 않는다
}

// CaptureRule은 휴대폰이 알림을 읽는 규칙이다.
type CaptureRule struct {
	ID          domain.ID
	PackageName string
	Issuer      string
	Spec        json.RawMessage
	Enabled     bool
	Version     int
}

// ImportProfile의 Spec은 인코딩, 열의 역할, 날짜 형식이다.
type ImportProfile struct {
	ID      domain.ID
	Name    string
	Builtin bool
	Spec    json.RawMessage
}

// ImportFile은 미리 볼 명세서이다. ProfileID와 Spec은 하나만 쓰며, 둘 다 없으면 형식을 찾는다.
type ImportFile struct {
	AccountID domain.ID
	ProfileID *domain.ID
	Spec      json.RawMessage
	Data      []byte
}

type ImportStatus string

const (
	ImportNew       ImportStatus = "new"
	ImportDuplicate ImportStatus = "duplicate"
	ImportMatched   ImportStatus = "matched"
	ImportSkipped   ImportStatus = "skipped"
	ImportError     ImportStatus = "error"
)

type ImportRow struct {
	Line          int
	Status        ImportStatus
	OccurredOn    *domain.Date
	Amount        *money.Money
	MerchantText  *string
	TransactionID *domain.ID
	Message       *string
}

// ImportPreview의 형식을 찾지 못했으면 ProfileID가 nil이고 Rows가 비어 있다. 화면은 Columns와 Sample로 열을 고른다.
type ImportPreview struct {
	ID         domain.ID
	ProfileID  *domain.ID
	Encoding   string
	Columns    []string
	Sample     [][]string
	Rows       []ImportRow
	New        int
	Duplicates int
	Matched    int
	Skipped    int
	Errors     int
}

type ImportCommit struct {
	ImportID     domain.ID
	ExcludeLines []int
	SaveProfile  json.RawMessage // 이름을 넣어 저장할 형식
}

// LogValue는 금액, 가게, 역, 원문이 로그에 남지 않게 한다.
func (Installment) LogValue() slog.Value         { return masked }
func (RecurringRule) LogValue() slog.Value       { return masked }
func (RecurringRuleInput) LogValue() slog.Value  { return masked }
func (RecurringRulePatch) LogValue() slog.Value  { return masked }
func (RecurringSuggestion) LogValue() slog.Value { return masked }
func (OccurrenceInput) LogValue() slog.Value     { return masked }
func (Occurrence) LogValue() slog.Value          { return masked }
func (CardStatement) LogValue() slog.Value       { return masked }
func (CardStatementPatch) LogValue() slog.Value  { return masked }
func (SavingsGoal) LogValue() slog.Value         { return masked }
func (SavingsGoalInput) LogValue() slog.Value    { return masked }
func (SavingsGoalPatch) LogValue() slog.Value    { return masked }
func (GoalEntryInput) LogValue() slog.Value      { return masked }
func (UpcomingItem) LogValue() slog.Value        { return masked }
func (Capture) LogValue() slog.Value             { return masked }
func (MatchCandidate) LogValue() slog.Value      { return masked }
func (CaptureInput) LogValue() slog.Value        { return masked }
func (TransitUse) LogValue() slog.Value          { return masked }
func (TransitStation) LogValue() slog.Value      { return masked }
func (NewCapture) LogValue() slog.Value          { return masked }
func (CaptureDetail) LogValue() slog.Value       { return masked }
func (CaptureBatch) LogValue() slog.Value        { return masked }
func (ImportFile) LogValue() slog.Value          { return masked }
func (ImportRow) LogValue() slog.Value           { return masked }
func (ImportPreview) LogValue() slog.Value       { return masked }
