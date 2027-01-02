// Package ledger는 가구 설정, 계정, 분류, 거래, 예산, 정산을 처리한다.
//
// 금액 계산은 domain/ledger가 맡고 이 패키지는 저장 순서와 규칙을 정한다.
// application이 이 패키지를 가져오므로 이 패키지는 application을 가져오지 않는다.
package ledger

import (
	"context"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// Writer는 거래를 저장하는 유일한 입구이다. 영수증, /expenses, 확인함, 정산도 이 인터페이스로만 거래를 바꾼다.
//
// 구현은 다음을 한 트랜잭션에서 처리한다. 바깥에 트랜잭션이 있으면 이어 쓴다.
//   - 환산: 계정 통화와 거래 통화를 엔으로 바꾼다. 여러 분류로 나눈 외화 거래의 엔 금액은 money.Allocate로 나눈다.
//     환율이 없으면 ErrRateMissing이다. 외부 환율은 트랜잭션을 열기 전에 받는다.
//   - 균형: 저장하기 전에 money.CheckBalance를 부르고 domain/ledger의 오류를 domain.ErrValidation으로 바꾼다.
//     DB의 검사는 커밋할 때 실행되어 500이 된다. 시작 잔액(opening)은 검사하지 않는다.
//   - 줄: 시작 잔액이 아닌데 계정 줄과 분류 줄이 모두 없는 거래, 줄 합계와 다른 Total, 거래 종류와 맞지 않는 분류를 거절한다.
//   - 분담: 공동 거래에는 항상 TransactionShare를 저장한다.
//   - 버전: 줄, 분담, 첨부만 바뀌어도 거래의 version을 올린다. 하위 표에는 변경 순번 트리거가 없다.
//   - 계정: 고치기 전과 뒤의 계정을 AccountRepo.TouchAccounts에 한 번에 넘긴다.
//   - 공개 범위: 아래의 규칙을 적용한다. 볼 수 없는 거래는 domain.ErrNotFound이다.
//
// 공개 범위 규칙은 다음과 같다.
//   - BeneficiarySub가 상대이면 비공개로 저장할 수 없다. domain.ErrValidation이다.
//   - 비공개로 바꾸는 것은 거래를 만든 사람만 할 수 있다. domain.ErrForbidden이다.
//   - 연결된 영수증과 스캔의 공개 범위도 TransactionRepo.SetReceiptVisibility로 함께 바꾼다.
//   - 비공개 거래의 새 가게 이름은 merchant_text에만 저장하고, Learn이 참이어도 분류 규칙을 만들지 않는다.
type Writer interface {
	Create(ctx context.Context, userSub string, in TransactionInput) (Transaction, error)
	// CreateTransaction은 같은 금액의 결제 연결이 끝나기를 기다린 뒤에 Create를 실행한다. 직접 입력, 영수증, 정기 지출이 쓴다.
	// 잠금의 순서가 엇갈리지 않도록 거래나 계정의 행을 잠그기 전에 부른다.
	CreateTransaction(ctx context.Context, userSub string, in TransactionInput) (Transaction, error)
	Patch(ctx context.Context, userSub string, id domain.ID, in TransactionPatch) (Transaction, error)
	// Delete는 거래를 휴지통으로 옮긴다. 연결된 영수증은 지우지 않는다.
	Delete(ctx context.Context, userSub string, id domain.ID) error
}

// Classifier는 분류를 사람이 만든 규칙, 배운 규칙, 가게의 기본 분류, 모델의 분류 순서로 정한다.
type Classifier interface {
	Classify(ctx context.Context, userSub string, in ClassifyInput) (Classification, error)
}

// UseCases는 HTTP가 쓰는 가계부 기능이다. *Service가 구현한다. userSub는 요청한 사람이다.
type UseCases interface {
	Writer
	SettingsUseCases
	AccountUseCases
	CatalogUseCases
	TransactionUseCases
	ReportUseCases
}

type SettingsUseCases interface {
	GetSettings(ctx context.Context, userSub string) (HouseholdSettings, error)
	PatchSettings(ctx context.Context, userSub string, in HouseholdSettingsPatch) (HouseholdSettings, error)
}

type AccountUseCases interface {
	ListAccounts(ctx context.Context, userSub string, query AccountQuery) (ports.Page[Account], error)
	CreateAccount(ctx context.Context, userSub string, in AccountInput) (Account, error)
	PatchAccount(ctx context.Context, userSub string, id domain.ID, in AccountPatch) (Account, error)
	AdjustBalance(ctx context.Context, userSub string, id domain.ID, in BalanceInput) (Account, error)
}

// CatalogUseCases는 분류, 가게, 분류 규칙이다.
type CatalogUseCases interface {
	ListCategories(ctx context.Context, userSub string, page ports.PageRequest) (ports.Page[Category], error)
	CreateCategory(ctx context.Context, userSub string, in CategoryInput) (Category, error)
	PatchCategory(ctx context.Context, userSub string, id domain.ID, in CategoryPatch) (Category, error)
	ListMerchants(ctx context.Context, userSub string, query MerchantQuery) (ports.Page[Merchant], error)
	// PatchMerchant에 MergeInto가 있으면 두 가게를 합치고 남은 가게를 반환한다.
	PatchMerchant(ctx context.Context, userSub string, id domain.ID, in MerchantPatch) (Merchant, error)
	ListRules(ctx context.Context, userSub string, page ports.PageRequest) (ports.Page[CategoryRule], error)
	CreateRule(ctx context.Context, userSub string, in CategoryRuleInput) (CategoryRule, error)
	PatchRule(ctx context.Context, userSub string, id domain.ID, in CategoryRulePatch) (CategoryRule, error)
	DeleteRule(ctx context.Context, userSub string, id domain.ID) error
}

type TransactionUseCases interface {
	ListTransactions(ctx context.Context, userSub string, query TransactionQuery) (TransactionPage, error)
	GetTransaction(ctx context.Context, userSub string, id domain.ID) (Transaction, error)
	BatchTransactions(ctx context.Context, userSub string, in BatchRequest) (BatchResult, error)
}

// ReportUseCases는 예산, 월 요약, 여행 지출, 정산, 환율이다. month는 YYYY-MM이다.
type ReportUseCases interface {
	ListBudgets(ctx context.Context, userSub string, query BudgetQuery) (ports.Page[Budget], error)
	ReplaceBudgets(ctx context.Context, userSub string, in BudgetReplace) (ports.Page[Budget], error)
	GetSummary(ctx context.Context, userSub, month string) (LedgerSummary, error)
	GetTripLedger(ctx context.Context, userSub string, tripID domain.ID) (TripLedgerSummary, error)
	GetBudgetDraft(ctx context.Context, userSub string, tripID domain.ID) (BudgetDraft, error)
	PreviewSettlement(ctx context.Context, userSub string, from, to domain.Date) (SettlementPreview, error)
	ListSettlements(ctx context.Context, userSub string, page ports.PageRequest) (ports.Page[Settlement], error)
	CreateSettlement(ctx context.Context, userSub string, in SettlementInput) (Settlement, error)
	GetFXRates(ctx context.Context, userSub string, query FXQuery) (FXRates, error)
}

// 저장소의 공통 규칙은 다음과 같다.
//
//   - userSub는 항상 두 번째 인자이고 조회하는 사람이다. visible_to가 있는 표를 읽는 모든 SQL에
//     pgkit.VisibleClause를 넣는다. 하위 조회로 붙이는 영수증과 수집한 결제에도 넣는다.
//   - 볼 수 없는 행은 없는 행과 구분하지 않고 domain.ErrNotFound로 답한다.
//   - Save 함수의 expected는 읽어 온 버전이다. 0이면 새 행을 넣고, 다르면 domain.VersionConflictError이다.
//   - Lock 함수는 트랜잭션 안에서 부르며 행을 ID 오름차순으로 잠근다.

type SettingsRepo interface {
	Settings(ctx context.Context, userSub string) (HouseholdSettings, error)
	SaveSettings(ctx context.Context, userSub string, settings HouseholdSettings, expected int) (HouseholdSettings, error)
	// Members는 분담할 사람의 식별자를 오름차순으로 반환한다.
	Members(ctx context.Context, userSub string) ([]string, error)
}

// AccountRepo의 잔액에는 상대의 비공개 거래도 포함한다. 두 사람에게 다른 잔액이 보이지 않게 하는 유일한 예외이다.
// 휴지통에 있거나 취소된 거래는 뺀다.
type AccountRepo interface {
	Accounts(ctx context.Context, userSub string, query AccountQuery) (ports.Page[Account], error)
	// AccountsByID는 닫은 계정도 반환하고, 볼 수 없는 계정은 결과에서 뺀다.
	AccountsByID(ctx context.Context, userSub string, ids []domain.ID) (map[domain.ID]Account, error)
	SaveAccount(ctx context.Context, userSub string, account Account, expected int) (Account, error)
	// TouchAccounts는 계정의 updated_at만 바꿔 새 잔액을 다른 기기에 알린다. version은 올리지 않는다.
	// 교착을 막기 위해 중복을 없애고 ID 오름차순으로 잠근 뒤 갱신한다. 공동 거래에 쓴 상대의 비공개 계정도 갱신한다.
	TouchAccounts(ctx context.Context, userSub string, ids []domain.ID) error
	// AccountAudienceChanged는 계정의 공개 범위를 바꾼 트랜잭션에서 SaveAccount 뒤에 부른다.
	//
	//   - 공유가 아닌 계정이 되면 그 계정의 정기 지출을 개인 지출로 바꾸고, 상대에게 이미 보낸 정기 지출과 카드 대금 알림을 지운다.
	//   - 상대에게 계정 ID나 할부를 가리는 행(적립 목표, 이체할 계정으로 쓴 정기 지출, 할부 구매)의 version을 올려 기기에 남은 값을 바꾸게 한다.
	AccountAudienceChanged(ctx context.Context, userSub string, account Account) error
}

type CategoryRepo interface {
	Categories(ctx context.Context, userSub string, page ports.PageRequest) (ports.Page[Category], error)
	Category(ctx context.Context, userSub string, id domain.ID) (Category, error)
	CategoriesByID(ctx context.Context, userSub string, ids []domain.ID) (map[domain.ID]Category, error)
	CategoriesByCode(ctx context.Context, userSub string, codes []string) (map[string]Category, error)
	SaveCategory(ctx context.Context, userSub string, category Category, expected int) (Category, error)
}

type MerchantRepo interface {
	Merchants(ctx context.Context, userSub string, query MerchantQuery) (ports.Page[Merchant], error)
	Merchant(ctx context.Context, userSub string, id domain.ID) (Merchant, error)
	// FindMerchants는 등록번호, 전화번호, 별칭, 비슷한 이름 순서로 후보를 반환한다. 이름의 유사도는 money.Similarity로 다시 판정한다.
	FindMerchants(ctx context.Context, userSub string, lookup MerchantLookup) ([]Merchant, error)
	SaveMerchant(ctx context.Context, userSub string, merchant Merchant, expected int) (Merchant, error)
	// AddAlias는 별칭을 저장하고 가게의 version을 올린다. 이미 있는 별칭이면 횟수만 더한다.
	AddAlias(ctx context.Context, userSub string, merchantID domain.ID, aliasNorm string, source AliasSource) error
	// MergeMerchant는 거래, 영수증, 별칭을 into로 옮기고 from을 지운다. 상대의 비공개 거래도 옮기되 내용은 반환하지 않는다.
	MergeMerchant(ctx context.Context, userSub string, from, into domain.ID, expected int) (Merchant, error)
}

type RuleRepo interface {
	Rules(ctx context.Context, userSub string, page ports.PageRequest) (ports.Page[CategoryRule], error)
	Rule(ctx context.Context, userSub string, id domain.ID) (CategoryRule, error)
	// MatchRules는 조건에 맞는 켜진 규칙을 사용자 규칙, 배운 규칙, priority 순서로 반환한다.
	MatchRules(ctx context.Context, userSub string, in ClassifyInput) ([]CategoryRule, error)
	SaveRule(ctx context.Context, userSub string, rule CategoryRule, expected int) (CategoryRule, error)
	DeleteRule(ctx context.Context, userSub string, id domain.ID) error
	// RuleTargets는 규칙을 적용할 지난 거래이다. 분류는 Writer로 바꾼다.
	RuleTargets(ctx context.Context, userSub string, rule CategoryRule) ([]VersionedID, error)
}

type TransactionRepo interface {
	// Transaction은 휴지통에 있는 거래를 반환하지 않는다.
	Transaction(ctx context.Context, userSub string, id domain.ID) (Transaction, error)
	Transactions(ctx context.Context, userSub string, query TransactionQuery) (TransactionPage, error)
	// LockAmounts는 같은 통화와 금액의 결제 연결과 거래 생성을 한 번에 하나만 실행하게 한다. 트랜잭션이 끝나면 풀린다.
	// 중복을 없애고 항상 같은 순서로 잠그며, 거래의 행보다 먼저 잠근다.
	LockAmounts(ctx context.Context, amounts []money.Money) error
	// LockTransactions는 휴지통에 있는 거래도 반환하고, 없거나 볼 수 없는 거래는 결과에서 뺀다.
	LockTransactions(ctx context.Context, userSub string, ids []domain.ID) ([]Transaction, error)
	// SaveTransaction은 거래와 줄, 분담, 첨부를 함께 저장하고 version을 올린다. Writer만 부른다.
	SaveTransaction(ctx context.Context, userSub string, tx Transaction, expected int) (Transaction, error)
	DeleteTransaction(ctx context.Context, userSub string, id domain.ID) error
	RestoreTransaction(ctx context.Context, userSub string, id domain.ID, expected int) (Transaction, error)
	// SetReceiptVisibility는 거래에 연결된 영수증과 그 스캔의 공개 범위를 바꾼다.
	// 비공개로 바꿀 때 다른 사람의 영수증이 연결되어 있으면 domain.ErrForbidden이다.
	SetReceiptVisibility(ctx context.Context, userSub string, transactionID domain.ID, visibility Visibility) error
}

// BudgetRepo는 공동 예산과 내 개인 예산만 읽고 쓴다.
type BudgetRepo interface {
	Budgets(ctx context.Context, userSub string, query BudgetQuery) (ports.Page[Budget], error)
	// ReplaceBudgets는 한 달이나 한 여행의 예산을 바꾼다. 상대의 개인 예산은 그대로 둔다.
	// 여행 예산이면 trips의 budget_jpy, budget_krw와 version도 같은 트랜잭션에서 바꾼다.
	ReplaceBudgets(ctx context.Context, userSub string, in BudgetReplace) error
	// SetTripTotals는 여행의 두 예산 칸을 전체 예산에 반영한다. nil이나 0이면 그 통화의 전체 예산을 지운다.
	SetTripTotals(ctx context.Context, userSub string, tripID domain.ID, budgetJPY, budgetKRW *int64) error
}

// SummaryRepo의 합계는 취소된 거래와 휴지통에 있는 거래를 빼고 이체를 지출로 세지 않는다. 휴지통에 있는 여행의 지출은 포함한다.
type SummaryRepo interface {
	MonthFigures(ctx context.Context, userSub string, period MonthRange) (MonthFigures, error)
	TripFigures(ctx context.Context, userSub string, tripID domain.ID, today domain.Date) (TripFigures, error)
	TripDraftFigures(ctx context.Context, userSub string, tripID domain.ID) (TripDraftFigures, error)
}

type SettlementRepo interface {
	// SettlementFigures는 두 사람이 모두 볼 수 있는 거래만 더한다. 내 비공개 거래를 넣으면 두 사람의 정산 금액이 달라진다.
	// 공동 계정에서 나간 거래는 뺀다.
	SettlementFigures(ctx context.Context, userSub string, from, to domain.Date) (SettlementFigures, error)
	Settlements(ctx context.Context, userSub string, page ports.PageRequest) (ports.Page[Settlement], error)
	// SaveSettlement는 정산을 저장하고 거래마다 정산한 금액을 기록한 뒤 거래의 version을 올린다.
	SaveSettlement(ctx context.Context, userSub string, settlement Settlement, transactionIDs []domain.ID) (Settlement, error)
}

// FXRepo의 자료는 공개된 고시 환율이고 사람과 관련이 없어 userSub를 받지 않는다.
type FXRepo interface {
	// RatesOn은 통화마다 on이나 그 전의 가장 가까운 환율을 반환한다. 없는 통화는 결과에서 뺀다.
	RatesOn(ctx context.Context, on domain.Date, currencies []string) (map[string]DatedRate, error)
	SaveRates(ctx context.Context, rates []FXRate) error
}

// FXProvider는 외부에서 엔 기준 환율을 받는다. application.FXProvider는 NewFXProvider로 바꿔 넣는다.
type FXProvider interface {
	// Rates는 from부터 오늘까지의 환율을 반환한다. from이 휴일이면 직전 고시일의 값도 들어 있다.
	Rates(ctx context.Context, from time.Time) ([]FXRate, error)
}
