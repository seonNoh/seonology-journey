package ledger

import (
	"context"
	"fmt"
	"log/slog"
	"math/big"
	"regexp"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// 이름이 Minor로 끝나는 값은 통화의 최소 단위 정수이고, JPY로 끝나는 값은 엔 정수이다.
// 환율, 포인트 비율은 DB의 numeric을 그대로 옮긴 십진 문자열이다.

// ErrRateMissing은 환산할 환율이 없는 경우이다. HTTP에서는 400이고, /expenses는 이 오류를 받으면 옛 표에 저장한다.
var ErrRateMissing = fmt.Errorf("%w: 환율 없음", domain.ErrValidation)

type Visibility string

const (
	VisibilityShared      Visibility = "shared"
	VisibilityBalanceOnly Visibility = "balance_only" // 계정에만 쓴다
	VisibilityPrivate     Visibility = "private"
)

// Scope는 공동 지출인지 개인 지출인지를 뜻한다. 상대에게 보이는지는 Visibility가 정한다.
type Scope string

const (
	ScopeShared   Scope = "shared"
	ScopePersonal Scope = "personal"
)

// HouseholdSettings는 가구 설정이다. 한 행뿐이며 동기화 ID는 "1"이다.
type HouseholdSettings struct {
	BaseCurrency  string
	MonthStartDay int
	ShareMode     money.ShareMode
	ShareBps      map[string]int // 사용자별 비율. 합은 10000
	IncomeGross   bool
	Home          *domain.Point
	UpdatedBy     *string
	Version       int
}

type HouseholdSettingsPatch struct {
	Version       int
	BaseCurrency  *string
	MonthStartDay *int
	ShareMode     *money.ShareMode
	ShareBps      *map[string]int
	IncomeGross   *bool
	Home          ports.PatchField[domain.Point]
}

type AccountKind string

const (
	AccountCash        AccountKind = "cash"
	AccountBank        AccountKind = "bank"
	AccountCreditCard  AccountKind = "credit_card"
	AccountDebitCard   AccountKind = "debit_card"
	AccountTransitCard AccountKind = "transit_card"
	AccountEMoney      AccountKind = "e_money"
	AccountPoints      AccountKind = "points"
	AccountInvestment  AccountKind = "investment"
	AccountLoan        AccountKind = "loan"
	AccountReceivable  AccountKind = "receivable"
)

// Account는 계정과 현재 잔액이다. balance_only 계정을 상대가 조회하면 이름과 잔액만 채우고
// Issuer, Mask, 결제일, 수수료처럼 나머지 선택 칸은 비운다.
type Account struct {
	ID                 domain.ID
	Name               string
	Kind               AccountKind
	Currency           string
	OwnerSub           *string // nil이면 공동
	Visibility         Visibility
	InNetWorth         bool
	Issuer             *string
	Mask               *string
	ClosingDay         *int
	PaymentDay         *int
	PaymentMonthOffset int
	SettleAccountID    *domain.ID
	FXFeeBps           int
	PointRate          *string // 포인트 1개의 엔 가치
	SortOrder          int
	ClosedAt           *domain.Date
	BalanceMinor       int64
	BalanceOn          domain.Date
	Version            int
}

type AccountInput struct {
	ID                 domain.ID
	Name               string
	Kind               AccountKind
	Currency           string
	OwnerSub           *string
	Visibility         *Visibility
	InNetWorth         *bool
	Issuer             *string
	Mask               *string
	ClosingDay         *int
	PaymentDay         *int
	PaymentMonthOffset *int
	SettleAccountID    *domain.ID
	FXFeeBps           *int
	PointRate          *string
	// OpeningMinor가 있으면 시작 잔액 거래(opening)를 함께 만든다.
	OpeningMinor *int64
	OpeningOn    *domain.Date
}

type AccountPatch struct {
	Version            int
	Name               *string
	Visibility         *Visibility
	InNetWorth         *bool
	Issuer             ports.PatchField[string]
	Mask               ports.PatchField[string]
	ClosingDay         ports.PatchField[int]
	PaymentDay         ports.PatchField[int]
	PaymentMonthOffset *int
	SettleAccountID    ports.PatchField[domain.ID]
	FXFeeBps           *int
	PointRate          ports.PatchField[string]
	SortOrder          *int
	ClosedAt           ports.PatchField[domain.Date]
}

type AccountQuery struct {
	ports.PageRequest
	IncludeClosed bool
}

// BalanceInput은 실제 잔액이다. 계산한 잔액과의 차이를 조정 거래(adjustment)로 저장한다.
type BalanceInput struct {
	OnDate           domain.Date
	BalanceMinor     int64
	MarketValueMinor *int64
}

type Flow string

const (
	FlowExpense        Flow = "expense"
	FlowIncome         Flow = "income"
	FlowNonConsumption Flow = "non_consumption"
)

type CostType string

const (
	CostFixed    CostType = "fixed"
	CostVariable CostType = "variable"
)

type Category struct {
	ID         domain.ID
	ParentID   *domain.ID
	Code       string
	NameKo     string
	NameJa     string
	Flow       Flow
	CostType   CostType
	Icon       string
	SortOrder  int
	ArchivedAt *time.Time
	Version    int
}

type CategoryInput struct {
	ID       domain.ID
	ParentID *domain.ID
	Code     string
	NameKo   string
	NameJa   string
	Flow     Flow
	CostType *CostType
	Icon     string
}

type CategoryPatch struct {
	Version   int
	NameKo    *string
	NameJa    *string
	CostType  *CostType
	Icon      *string
	SortOrder *int
	Archived  *bool
}

// Merchant는 두 사람이 함께 쓰는 가게이다. merchants에는 visible_to가 없으므로 비공개 거래의 새 가게는 저장하지 않는다.
type Merchant struct {
	ID                domain.ID
	Name              string
	NameNorm          string // money.NormalizeMerchant의 값
	NameKo            *string
	RegNo             *string
	PhoneNorm         *string
	CountryCode       string // JP, KR, OTHER
	PlaceID           *domain.ID
	DefaultCategoryID *domain.ID
	DefaultScope      *Scope
	Aliases           []string
	Version           int
}

type MerchantPatch struct {
	Version           int
	Name              *string
	NameKo            ports.PatchField[string]
	PlaceID           ports.PatchField[domain.ID]
	DefaultCategoryID ports.PatchField[domain.ID]
	DefaultScope      ports.PatchField[Scope]
	MergeInto         *domain.ID
}

type MerchantQuery struct {
	ports.PageRequest
	Q string
}

// MerchantLookup은 가게를 찾는 값이다. 등록번호, 전화번호, 별칭, 이름 유사도 순서로 찾으며 모르는 값은 비운다.
type MerchantLookup struct {
	RegNo     string
	PhoneNorm string
	NameNorm  string
}

type AliasSource string

const (
	AliasReceipt   AliasSource = "receipt"
	AliasNotice    AliasSource = "notice"
	AliasStatement AliasSource = "statement"
	AliasUser      AliasSource = "user"
)

type RuleField string

const (
	RuleMerchant RuleField = "merchant"
	RuleItem     RuleField = "item"
	RuleRegNo    RuleField = "reg_no"
)

type RuleOperator string

const (
	RuleEquals   RuleOperator = "equals"
	RulePrefix   RuleOperator = "prefix"
	RuleContains RuleOperator = "contains"
)

type RuleSource string

const (
	RuleByUser  RuleSource = "user"
	RuleLearned RuleSource = "learned"
)

// CategoryRule의 Value는 정규화한 값(value_norm)이다.
// category_rules에도 visible_to가 없으므로 비공개 거래에서는 규칙을 만들지 않는다.
type CategoryRule struct {
	ID         domain.ID
	Field      RuleField
	Operator   RuleOperator
	Value      string
	CategoryID domain.ID
	Scope      *Scope
	Priority   int
	Source     RuleSource
	Hits       int
	Enabled    bool
	Version    int
}

type CategoryRuleInput struct {
	ID          domain.ID
	Field       RuleField
	Operator    RuleOperator
	Value       string
	CategoryID  domain.ID
	Scope       *Scope
	ApplyToPast bool
}

type CategoryRulePatch struct {
	Version    int
	Operator   *RuleOperator
	Value      *string
	CategoryID *domain.ID
	Scope      ports.PatchField[Scope]
	Priority   *int
	Enabled    *bool
}

// ClassifyInput은 분류를 정할 근거이다. 모르는 값은 비운다.
type ClassifyInput struct {
	MerchantID   *domain.ID
	MerchantName string
	RegNo        string
	ItemName     string
	ModelCode    string // 모델이 고른 분류의 코드
}

// ClassificationSource는 receipt_items.category_source의 값이다.
type ClassificationSource string

const (
	ClassifiedByUser     ClassificationSource = "user"
	ClassifiedByRule     ClassificationSource = "rule"
	ClassifiedByMerchant ClassificationSource = "merchant"
	ClassifiedByModel    ClassificationSource = "model"
)

// Classification은 정한 분류이다. 근거가 없으면 기타(misc)이고 Source가 비어 있으며, 호출자는 확인 대상으로 저장한다.
type Classification struct {
	CategoryID domain.ID
	Source     ClassificationSource
	Scope      *Scope
}

type TransactionType string

const (
	TypeExpense    TransactionType = "expense"
	TypeIncome     TransactionType = "income"
	TypeTransfer   TransactionType = "transfer"
	TypeRefund     TransactionType = "refund"
	TypeAdjustment TransactionType = "adjustment"
	TypeOpening    TransactionType = "opening"
)

type TransactionStatus string

const (
	StatusPending TransactionStatus = "pending"
	StatusPosted  TransactionStatus = "posted"
	StatusVoided  TransactionStatus = "voided"
)

type ReviewState string

const (
	ReviewAuto      ReviewState = "auto"
	ReviewNeeded    ReviewState = "needs_review"
	ReviewConfirmed ReviewState = "confirmed"
)

type AmountState string

const (
	AmountEstimated AmountState = "estimated"
	AmountFinal     AmountState = "final"
)

// Transaction은 저장된 거래이다. Entries의 BaseJPY와 Splits의 BaseJPY를 모두 더하면 0이다.
// 시작 잔액(opening)만 분류 줄이 없어 예외이다.
type Transaction struct {
	ID             domain.ID
	Type           TransactionType
	Status         TransactionStatus
	ReviewState    ReviewState
	ReviewerSub    *string
	OccurredAt     time.Time
	OccurredTZ     string
	BookedOn       domain.Date // OccurredTZ의 현지 날짜. 모든 집계의 기준
	Total          money.Money // 0 이상
	BaseJPY        int64       // 0 이상
	MerchantID     *domain.ID
	MerchantName   *string // merchants.name. 연결된 가게가 없으면 merchant_text
	MerchantNameKo *string
	TripID         *domain.ID
	DayID          *domain.ID
	CardID         *domain.ID
	PlaceID        *domain.ID
	VisitID        *domain.ID
	Scope          Scope
	BeneficiarySub *string
	Visibility     Visibility
	OneOff         bool
	RefundOf       *domain.ID
	RecurringID    *domain.ID
	RecurringOn    *domain.Date // 정기 지출의 예정일. 거래 날짜를 고쳐도 바뀌지 않는다
	StatementID    *domain.ID   // 이 거래로 낸 카드 대금
	Installment    *Installment
	Tags           []string
	Note           *string
	WarrantyUntil  *domain.Date
	Entries        []TransactionEntry
	Splits         []TransactionSplit
	Shares         []TransactionShare
	ReceiptIDs     []domain.ID // 조회하는 사람이 볼 수 있는 영수증만
	MediaIDs       []domain.ID
	CaptureIDs     []domain.ID // 조회하는 사람이 볼 수 있는 결제만
	CreatedBy      string
	Version        int
	CreatedAt      time.Time
	UpdatedAt      time.Time
	DeletedAt      *time.Time
	// HiddenInstallment는 상대가 공개하지 않은 카드로 낸 할부가 있는지를 뜻한다. 조건은 Installment에 없고 응답에도 넣지 않는다.
	HiddenInstallment bool
}

// TransactionEntry는 계정 쪽 금액이다. 나가면 음수이고 AmountMinor는 계정 통화이다.
// Original은 현지 통화로 낸 금액이며 부호는 AmountMinor와 같다.
type TransactionEntry struct {
	ID          domain.ID
	AccountID   domain.ID
	AmountMinor int64
	Original    *money.Money
	BaseJPY     int64
	FXRate      *string // 1단위의 엔 가격
	FXDate      *domain.Date
	FXSource    *string
	AmountState AmountState
}

// TransactionSplit은 분류 쪽 금액이다. 지출은 양수, 환불과 수입은 음수이다.
type TransactionSplit struct {
	ID            domain.ID
	CategoryID    domain.ID
	Amount        money.Money
	BaseJPY       int64
	ReceiptItemID *domain.ID
	Memo          *string
}

// TransactionShare는 저장할 때 정한 분담이다. 가구 설정을 바꿔도 바뀌지 않는다.
// 한 거래의 ShareBps 합은 10000이고 OwedJPY 합은 분류 쪽 합과 같다.
type TransactionShare struct {
	UserSub      string
	ShareBps     int
	OwedJPY      int64
	SettledJPY   int64 // 지난 정산에 반영한 금액
	SettlementID *domain.ID
}

// EntryInput의 AmountMinor는 계정 통화이고 나가면 음수이다. 엔 환산은 Writer가 계산한다.
// 환율이 없는 통화(TWD, VND)는 엔 계정의 AmountMinor에 엔 금액을, Original에 현지 금액을 넣는다.
type EntryInput struct {
	AccountID   domain.ID
	AmountMinor int64
	Original    *money.Money
}

// SplitInput의 AmountMinor는 거래 통화이다.
type SplitInput struct {
	CategoryID    domain.ID
	AmountMinor   int64
	ReceiptItemID *domain.ID
	Memo          *string
}

type ShareInput struct {
	UserSub  string
	ShareBps int
}

// TransactionInput은 새 거래이다. nil인 칸은 Writer가 기본값을 정한다.
// AccountID와 CategoryID만 있으면 한 줄짜리 Entries와 Splits를 만들고, Entries나 Splits가 있으면 그 값을 쓴다.
type TransactionInput struct {
	ID             domain.ID
	Type           TransactionType
	Status         *TransactionStatus // nil이면 posted
	ReviewState    *ReviewState       // nil이면 confirmed. 영수증의 자동 확정은 auto
	OccurredAt     time.Time
	OccurredTZ     string
	Total          money.Money
	MerchantName   *string
	MerchantID     *domain.ID
	TripID         *domain.ID
	DayID          *domain.ID
	CardID         *domain.ID
	PlaceID        *domain.ID
	VisitID        *domain.ID
	Scope          *Scope
	BeneficiarySub *string
	Visibility     *Visibility // nil이면 shared. balance_only나 private 계정으로 냈으면 private
	OneOff         *bool
	RefundOf       *domain.ID
	RecurringID    *domain.ID   // 서버만 정한다. HTTP로 받지 않는다
	RecurringOn    *domain.Date // RecurringID와 함께 쓴다. 같은 규칙과 예정일은 한 번만 저장된다
	StatementID    *domain.ID   // 서버만 정한다. HTTP로 받지 않는다
	Installment    *Installment
	Tags           []string
	Note           *string
	WarrantyUntil  *domain.Date
	AccountID      *domain.ID
	CategoryID     *domain.ID
	Entries        []EntryInput
	Splits         []SplitInput
	Shares         []ShareInput // 비우면 가구 설정의 분담 방식
	MediaIDs       []domain.ID
}

// TransactionPatch는 고칠 칸만 담는다. Version만 있으면 버전만 올린다.
// 영수증 연결처럼 하위 자료만 바뀐 거래를 다른 기기에 알릴 때 쓴다.
type TransactionPatch struct {
	Version        int
	Type           *TransactionType
	Status         *TransactionStatus
	ReviewState    *ReviewState
	ReviewerSub    ports.PatchField[string]
	OccurredAt     *time.Time
	OccurredTZ     *string
	Total          *money.Money
	MerchantName   ports.PatchField[string]
	MerchantID     ports.PatchField[domain.ID]
	TripID         ports.PatchField[domain.ID]
	DayID          ports.PatchField[domain.ID]
	CardID         ports.PatchField[domain.ID]
	PlaceID        ports.PatchField[domain.ID]
	VisitID        ports.PatchField[domain.ID]
	Scope          *Scope
	BeneficiarySub ports.PatchField[string]
	Visibility     *Visibility
	OneOff         *bool
	RefundOf       ports.PatchField[domain.ID]
	RecurringID    ports.PatchField[domain.ID]
	RecurringOn    ports.PatchField[domain.Date]
	StatementID    ports.PatchField[domain.ID]
	Installment    ports.PatchField[Installment]
	Tags           *[]string
	Note           ports.PatchField[string]
	WarrantyUntil  ports.PatchField[domain.Date]
	AccountID      *domain.ID
	CategoryID     *domain.ID
	Entries        *[]EntryInput
	Splits         *[]SplitInput
	Shares         *[]ShareInput
	MediaIDs       *[]domain.ID
	Learn          bool // 고친 분류를 규칙으로 저장. 비공개 거래이면 무시
}

// TransactionQuery는 거래 목록의 조건이다. From과 To는 booked_on이며 둘 다 포함한다.
type TransactionQuery struct {
	ports.PageRequest
	From        *domain.Date
	To          *domain.Date
	Type        *TransactionType
	CategoryID  *domain.ID
	AccountID   *domain.ID
	TripID      *domain.ID
	PlaceID     *domain.ID
	PayerSub    *string
	ReviewState *ReviewState
	Q           string
	MinJPY      *int64
	Deleted     bool // 참이면 휴지통에 있는 거래만
	HasWarranty bool // 참이면 보증 기간이 남은 거래만 만료일이 가까운 순서로
}

type TransactionPage struct {
	Items      []Transaction
	NextCursor *string
	Totals     TransactionTotals
}

// TransactionTotals는 쪽을 나누기 전 조건 전체의 합계이다. 금액과 Count에는 상대의 비공개 거래를 넣지 않는다.
type TransactionTotals struct {
	ExpenseJPY  int64
	IncomeJPY   int64
	Count       int
	HiddenCount int // 상대가 개인으로 둔 거래 수. 금액이나 ID는 알려 주지 않는다
}

type BatchAction string

const (
	BatchConfirm     BatchAction = "confirm"
	BatchDelete      BatchAction = "delete"
	BatchRestore     BatchAction = "restore"
	BatchSetCategory BatchAction = "set_category"
	BatchSetTrip     BatchAction = "set_trip"
	BatchSetScope    BatchAction = "set_scope"
)

type VersionedID struct {
	ID      domain.ID
	Version int
}

type BatchRequest struct {
	Action     BatchAction
	Items      []VersionedID
	CategoryID *domain.ID
	TripID     ports.PatchField[domain.ID] // set_trip에서 null이면 여행 연결을 끊는다
	Scope      *Scope
}

// BatchResult의 Conflicts에는 현재 버전이 들어 있다. 상대의 비공개 거래는 없는 거래와 똑같이 Missing이다.
type BatchResult struct {
	Succeeded []domain.ID
	Conflicts []VersionedID
	Missing   []domain.ID
}

type BudgetKind string

const (
	BudgetMonthly BudgetKind = "monthly"
	BudgetTrip    BudgetKind = "trip"
)

type Rollover string

const (
	RolloverNone    Rollover = "none"
	RolloverSurplus Rollover = "surplus"
	RolloverBoth    Rollover = "both"
)

type Budget struct {
	ID           domain.ID
	Kind         BudgetKind
	Month        *domain.Date // 그 달의 1일
	TripID       *domain.ID
	CategoryID   *domain.ID // nil이면 전체
	OwnerSub     *string    // nil이면 공동
	Amount       money.Money
	Rollover     Rollover
	CarriedMinor int64 // 지난달에서 넘어온 금액. 저장하지 않고 조회할 때 계산
	Version      int
}

// BudgetInput은 예산 한 줄이다. 기간 계산에 쓰는 money.BudgetInput과 다르다.
type BudgetInput struct {
	CategoryID *domain.ID
	OwnerSub   *string
	Amount     money.Money
	Rollover   *Rollover
}

// BudgetQuery와 BudgetReplace는 Month와 TripID 중 하나만 쓴다.
type BudgetQuery struct {
	ports.PageRequest
	Month  *domain.Date
	TripID *domain.ID
}

type BudgetReplace struct {
	Month           *domain.Date
	TripID          *domain.ID
	Budgets         []BudgetInput
	CopyToFollowing bool
}

type CategoryAmount struct {
	CategoryID  domain.ID
	SpentJPY    int64
	BudgetJPY   *int64
	PreviousJPY int64
	Count       int
}

type DayAmount struct {
	Date     domain.Date
	SpentJPY int64
}

// PersonAmount의 UserSub가 nil이면 공동 계정에서 낸 금액이다.
type PersonAmount struct {
	UserSub *string
	PaidJPY int64
}

type UpcomingPayment struct {
	Kind      string // recurring, card, installment
	RefID     domain.ID
	Name      string
	DueOn     domain.Date
	Amount    money.Money
	BaseJPY   int64
	Estimated bool
}

type LedgerSummary struct {
	Month             string // YYYY-MM
	From              domain.Date
	To                domain.Date
	IncomeJPY         int64
	ExpenseJPY        int64
	FixedJPY          int64
	VariableJPY       int64
	BudgetJPY         *int64
	RemainingJPY      *int64
	DailyAllowanceJPY *int64
	SpentTodayJPY     int64
	ForecastJPY       int64
	OverOn            *domain.Date
	Categories        []CategoryAmount
	Days              []DayAmount
	People            []PersonAmount
	Upcoming          []UpcomingPayment
	ReviewCount       int
	HiddenCount       int
}

type TripLedgerSummary struct {
	TripID            domain.ID
	Budgets           []money.Money
	Spent             []money.Money // 통화별 합계
	SpentJPY          int64
	BudgetJPY         *int64
	ReservedJPY       int64
	AllowanceTodayJPY *int64
	DaysLeft          int
	Categories        []CategoryAmount
	Days              []DayAmount
	People            []PersonAmount
	PerDayJPY         int64
	PastPerDayJPY     *int64
	PastTripCount     int
	HouseholdNetJPY   *int64
}

type BudgetDraft struct {
	TripID      domain.ID
	ReservedJPY int64
	Daily       []CategoryAmount
	TotalJPY    int64
	BasedOn     []domain.ID // 근거로 쓴 지난 여행
}

// MonthRange는 월 시작일을 적용한 기간이다. 모든 날짜를 포함한다.
type MonthRange struct {
	From         domain.Date
	To           domain.Date
	PreviousFrom domain.Date
	PreviousTo   domain.Date
	HistoryFrom  domain.Date // 최근 3개월의 시작
	Today        domain.Date
}

// MonthFigures는 월 요약을 계산할 합계이다. 상대의 비공개 거래는 HiddenCount에만 들어간다.
type MonthFigures struct {
	IncomeJPY       int64
	ExpenseJPY      int64
	FixedJPY        int64
	VariableJPY     int64
	PaceVariableJPY int64 // 변동 지출에서 일회성 지출과 여행 지출을 뺀 금액
	SpentTodayJPY   int64
	ReservedJPY     int64 // 결제 전 예약금
	Categories      []CategoryAmount
	Days            []DayAmount
	People          []PersonAmount
	DailyVariable   []int64 // 최근 3개월의 하루 변동 지출. 지출이 없는 날은 0
	HistoryMonths   int     // 자료가 쌓인 달 수
	ReviewCount     int
	HiddenCount     int
}

// TripFigures는 여행 지출 요약을 계산할 합계이다.
type TripFigures struct {
	StartDate      domain.Date
	EndDate        domain.Date
	Spent          []money.Money
	SpentJPY       int64
	SpentBeforeJPY int64 // 어제까지 쓴 금액. 오늘 쓴 금액은 SpentTodayJPY에만 넣는다
	SpentTodayJPY  int64
	ReservedJPY    int64
	Categories     []CategoryAmount
	Days           []DayAmount
	People         []PersonAmount
	Past           []PastTrip
}

type PastTrip struct {
	TripID   domain.ID
	Days     int
	SpentJPY int64
}

// TripDraftFigures는 여행 예산 초안의 근거이다. Past는 같은 나라의 지난 여행이고, 없으면 모든 지난 여행이다.
type TripDraftFigures struct {
	Days        int
	ReservedJPY int64
	Past        []domain.ID
	Daily       map[domain.ID][]int64 // 분류마다 지난 여행의 하루 지출. 지출이 없는 날은 0
}

type SettlementPerson struct {
	UserSub     string
	PaidJPY     int64
	OwedJPY     int64
	AdjustedJPY int64
}

// SettlementPreview의 FromSub가 ToSub에게 AmountJPY를 보낸다. 보낼 돈이 없으면 둘 다 nil이다.
type SettlementPreview struct {
	From           domain.Date
	To             domain.Date
	FromSub        *string
	ToSub          *string
	AmountJPY      int64
	People         []SettlementPerson
	EstimatedCount int // 엔 금액이 추정인 거래 수
}

// SettlementFigures는 money.ComputeSettlement에 넣을 값이다.
type SettlementFigures struct {
	Shared         []money.SharedExpense
	Personal       []money.PersonalExpense
	Transfers      []money.SettlementTransfer
	EstimatedCount int
	TransactionIDs []domain.ID // 정산에 넣은 거래. 정산을 완료하면 정산한 금액을 기록한다
}

type SettlementInput struct {
	ID            domain.ID
	From          domain.Date
	To            domain.Date
	FromAccountID *domain.ID // 두 계정이 모두 있으면 이체 거래를 함께 만든다
	ToAccountID   *domain.ID
}

type Settlement struct {
	ID            domain.ID
	From          domain.Date
	To            domain.Date
	FromSub       string
	ToSub         string
	AmountJPY     int64
	TransactionID *domain.ID
	CreatedBy     string
	CreatedAt     time.Time
}

type FXQuery struct {
	Date   domain.Date
	Base   string
	Quotes []string
}

type FXRates struct {
	Date   domain.Date // 실제 고시일
	Base   string
	Rates  map[string]string
	Source string
}

// FXRate는 고시 환율 한 건이다. 칸이 application.FXRate와 같다.
type FXRate struct {
	Date   time.Time
	Base   string
	Quote  string
	Source string
	Rate   string
}

type fxProviderFunc func(ctx context.Context, from time.Time) ([]FXRate, error)

func (f fxProviderFunc) Rates(ctx context.Context, from time.Time) ([]FXRate, error) {
	return f(ctx, from)
}

// NewFXProvider는 application.FXProvider의 Rates를 이 패키지의 FXProvider로 바꾼다. 사용법은 NewFXProvider(provider.Rates)이다.
// application이 이 패키지를 가져오므로 application.FXRate를 직접 쓰면 순환 참조가 된다.
func NewFXProvider[R ~struct {
	Date   time.Time
	Base   string
	Quote  string
	Source string
	Rate   string
}](rates func(ctx context.Context, from time.Time) ([]R, error)) FXProvider {
	return fxProviderFunc(func(ctx context.Context, from time.Time) ([]FXRate, error) {
		values, err := rates(ctx, from)
		if err != nil {
			return nil, err
		}
		result := make([]FXRate, len(values))
		for i, value := range values {
			result[i] = FXRate(value)
		}
		return result, nil
	})
}

// DatedRate는 기준일이 있는 환율이다. PerJPY는 fx_rates.rate의 값, 곧 1엔의 외화 가격이다.
type DatedRate struct {
	Currency string
	Date     domain.Date
	Source   string
	PerJPY   string
}

var perJPYPattern = regexp.MustCompile(`^[0-9]{1,10}(\.[0-9]{1,10})?$`)

const priceDigits = 18 // money.ConvertToJPY가 받는 가장 긴 소수 자리

// Price는 외화 1단위의 엔 가격이다. money.ConvertToJPY와 ledger_entries.fx_rate에 넣는 값이다.
// 나누어떨어지지 않으면 마지막 자리를 올린다. 내리면 정확히 0.5엔인 금액이 1엔 낮게 환산된다.
func (r DatedRate) Price() (string, error) {
	if !perJPYPattern.MatchString(r.PerJPY) {
		return "", fmt.Errorf("%w: 환율", domain.ErrValidation)
	}
	rate, ok := new(big.Rat).SetString(r.PerJPY)
	if !ok || rate.Sign() == 0 {
		return "", fmt.Errorf("%w: 환율", domain.ErrValidation)
	}
	scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(priceDigits), nil)
	price, rest := new(big.Int).QuoRem(new(big.Int).Mul(rate.Denom(), scale), rate.Num(), new(big.Int))
	if rest.Sign() != 0 {
		price.Add(price, big.NewInt(1))
	}
	return new(big.Rat).SetFrac(price, scale).FloatString(priceDigits), nil
}

var masked = slog.StringValue("***")

// LogValue는 금액, 가게 이름, 집 위치가 로그에 남지 않도록 가린 값을 반환한다.
// Money의 LogValue는 다른 구조체 안에 있으면 실행되지 않는다. 로그에는 ID와 결과만 따로 남긴다.
func (HouseholdSettings) LogValue() slog.Value      { return masked }
func (HouseholdSettingsPatch) LogValue() slog.Value { return masked }
func (Account) LogValue() slog.Value                { return masked }
func (AccountInput) LogValue() slog.Value           { return masked }
func (AccountPatch) LogValue() slog.Value           { return masked }
func (BalanceInput) LogValue() slog.Value           { return masked }
func (Merchant) LogValue() slog.Value               { return masked }
func (MerchantLookup) LogValue() slog.Value         { return masked }
func (CategoryRule) LogValue() slog.Value           { return masked }
func (ClassifyInput) LogValue() slog.Value          { return masked }
func (Transaction) LogValue() slog.Value            { return masked }
func (TransactionEntry) LogValue() slog.Value       { return masked }
func (TransactionSplit) LogValue() slog.Value       { return masked }
func (TransactionShare) LogValue() slog.Value       { return masked }
func (TransactionInput) LogValue() slog.Value       { return masked }
func (TransactionPatch) LogValue() slog.Value       { return masked }
func (TransactionQuery) LogValue() slog.Value       { return masked }
func (TransactionPage) LogValue() slog.Value        { return masked }
func (TransactionTotals) LogValue() slog.Value      { return masked }
func (Budget) LogValue() slog.Value                 { return masked }
func (BudgetInput) LogValue() slog.Value            { return masked }
func (BudgetReplace) LogValue() slog.Value          { return masked }
func (LedgerSummary) LogValue() slog.Value          { return masked }
func (TripLedgerSummary) LogValue() slog.Value      { return masked }
func (BudgetDraft) LogValue() slog.Value            { return masked }
func (MonthFigures) LogValue() slog.Value           { return masked }
func (TripFigures) LogValue() slog.Value            { return masked }
func (TripDraftFigures) LogValue() slog.Value       { return masked }
func (SettlementPreview) LogValue() slog.Value      { return masked }
func (SettlementFigures) LogValue() slog.Value      { return masked }
func (Settlement) LogValue() slog.Value             { return masked }
