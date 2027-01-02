package receipts

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"math/big"
	"regexp"
	"slices"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/receipt"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// 이름이 Minor로 끝나는 값은 영수증 통화의 최소 단위 정수이다. 수량, 세율, 용량, 적립 포인트는 십진 문자열이다.

type Source string

const (
	SourceCamera  Source = "camera"
	SourceGallery Source = "gallery"
	SourceShare   Source = "share"
	SourceEmail   Source = "email"
	SourceWeb     Source = "web"
)

type ScanState string

const (
	ScanUploading ScanState = "uploading"
	ScanQueued    ScanState = "queued"
	ScanReading   ScanState = "reading"
	ScanDone      ScanState = "done"
	ScanFailed    ScanState = "failed"
)

type ReviewState string

const (
	ReviewNeeded        ReviewState = "needs_review"
	ReviewAutoConfirmed ReviewState = "auto_confirmed"
	ReviewTotalOnly     ReviewState = "total_only"
	ReviewConfirmed     ReviewState = "confirmed"
	ReviewDuplicate     ReviewState = "duplicate"
	ReviewRejected      ReviewState = "rejected"
)

// Scan은 한 번에 올린 파일 묶음이다. Location은 가게와 방문을 찾을 때만 쓰고 모델과 로그에는 보내지 않는다.
type Scan struct {
	ID            domain.ID
	Source        Source
	OwnerSub      string
	Visibility    ledger.Visibility // shared, private
	TripID        *domain.ID
	CapturedAt    *time.Time
	CapturedTZ    *string
	Location      *domain.Point
	State         ScanState
	DocType       *receipt.DocType
	DeviceDraft   json.RawMessage
	Model         *string
	PromptVersion *string
	Attempts      int
	Usage         UsageLog
	RawResult     json.RawMessage // 모델의 답. 예약표이면 카드 초안도 여기에 저장한다
	FailureCode   *string
	MailID        *domain.ID           // 전달받은 메일에서 만든 스캔
	Booking       *domain.VoucherDraft // 예약 초안. 원본을 여행 사진으로 저장하지 않았으면 MediaID가 비어 있다
	BookingAction *BookingAction       // create, update, cancel. 초안이 없으면 nil
	BookingState  *BookingState        // 초안이 없으면 nil
	BookingCardID *domain.ID           // 바꾸거나 취소할 카드. 처리한 뒤에는 결과 카드
	// BookingTarget과 SuggestedTripID는 처리하지 않은 초안을 읽을 때 저장소가 지금 값으로 채운다. 저장하지 않는다.
	BookingTarget   *BookingCard
	SuggestedTripID *domain.ID
	Files           []ScanFile
	ReceiptIDs      []domain.ID // 조회하는 사람이 볼 수 있는 영수증만
	Version         int
	CreatedAt       time.Time
	UpdatedAt       time.Time
	DeletedAt       *time.Time
}

type ScanFile struct {
	ID        domain.ID
	Page      int // 1~20
	R2Key     string
	MIMEType  string
	ByteSize  int64
	SHA256Hex string
	DHash     *uint64
	WidthPX   *int
	HeightPX  *int
}

type ScanFileInput struct {
	Page      int
	MIMEType  string
	ByteSize  int64
	SHA256Hex string
	WidthPX   *int
	HeightPX  *int
}

type ScanInput struct {
	ID          domain.ID
	Source      Source
	Visibility  *ledger.Visibility // nil이면 shared
	TripID      *domain.ID
	CapturedAt  *time.Time
	CapturedTZ  *string
	Location    *domain.Point
	DeviceDraft json.RawMessage
	Files       []ScanFileInput
	MailID      *domain.ID // 메일의 첨부 파일이면 그 메일. HTTP로는 받지 않는다
}

// PageUpload의 Target은 만료되는 서명 주소이므로 응답을 멱등 키에 저장하지 않는다.
type PageUpload struct {
	Page   int
	Target ports.SignedURL
}

type ScanCreated struct {
	Scan                Scan
	Uploads             []PageUpload
	DuplicateReceiptIDs []domain.ID // 같은 파일로 만든 영수증. 상대의 비공개 영수증은 넣지 않는다
}

// Usage는 모델 호출 한 번의 사용량이다. CostUSD는 응답 헤더의 십진 문자열이고 모르면 비어 있다.
type Usage struct {
	Model            string `json:"model"`
	PromptTokens     int64  `json:"prompt_tokens"`
	CompletionTokens int64  `json:"completion_tokens"`
	CostUSD          string `json:"cost_usd"`
	ElapsedMS        int64  `json:"elapsed_ms"`
}

// UsageLog는 receipt_scans.usage이다. 다시 인식하거나 호출이 실패해도 앞의 기록을 지우지 않고 더한다.
type UsageLog struct {
	Calls   []Usage `json:"calls"`
	CostUSD string  `json:"cost_usd"` // 비용을 아는 호출의 합. SQL의 numeric으로 읽을 수 있다
}

// costPattern은 "0.00123"과 "1.2e-05"를 받는다. 지수 자릿수를 제한해 큰 수를 만들지 않는다.
var costPattern = regexp.MustCompile(`^[0-9]{1,18}(\.[0-9]{1,40})?([eE][+-]?[0-9]{1,2})?$`)

// Add는 호출을 더한 새 기록을 반환한다. 비용은 반올림하지 않고 더한다.
func (l UsageLog) Add(calls ...Usage) (UsageLog, error) {
	all := slices.Concat(l.Calls, calls)
	total := new(big.Rat)
	for _, call := range all {
		if call.CostUSD == "" {
			continue
		}
		cost, ok := new(big.Rat), costPattern.MatchString(call.CostUSD)
		if ok {
			_, ok = cost.SetString(call.CostUSD)
		}
		if !ok {
			return l, fmt.Errorf("%w: 모델 비용", domain.ErrValidation)
		}
		total.Add(total, cost)
	}
	digits, _ := total.FloatPrec() // 십진수의 합이므로 항상 유한한 자리로 끝난다
	return UsageLog{Calls: all, CostUSD: total.FloatString(digits)}, nil
}

// Receipt는 영수증 한 장이다. 스캔 하나에 여러 장이 있을 수 있다.
type Receipt struct {
	ID              domain.ID
	ScanID          domain.ID
	Seq             int
	Pages           []int
	TransactionID   *domain.ID // 조회하는 사람이 볼 수 없는 거래이면 nil
	Kind            receipt.Kind
	Lang            *string
	MerchantID      *domain.ID
	MerchantName    *string
	MerchantKo      *string
	Branch          *string
	Phone           *string // phone_norm
	Address         *string
	RegNo           *string // receipt.NormalizeRegNo의 값
	IssuedAt        *time.Time
	IssuedTZ        *string
	IssuedOn        *domain.Date
	TimeKnown       bool
	Currency        *string
	SubtotalMinor   *int64
	TaxMinor        *int64
	TotalMinor      *int64
	TaxMode         *receipt.TaxMode
	Taxes           []ReceiptTax
	Discounts       []ReceiptDiscount
	Payments        []ReceiptPayment
	PointsUsedMinor *int64
	PointsEarned    *string
	ReceiptNo       *string
	ApprovalNo      *string // 중복 판정에만 쓰고 API로 보내지 않는다
	People          *int
	Handwritten     bool
	CutOff          bool
	Unsure          []string
	Checks          []receipt.Check // checks 열에 배열로 저장한다. 열의 기본값 {}는 빈 목록으로 읽는다
	Items           []ReceiptItem
	Images          []PageImage
	ReviewState     ReviewState
	DuplicateOf     *domain.ID // 조회하는 사람이 볼 수 없는 영수증이면 nil
	Suggested       Suggestion
	Visibility      ledger.Visibility // shared, private
	OwnerSub        string
	ConfirmedBy     *string
	ConfirmedAt     *time.Time
	Version         int
	CreatedAt       time.Time
	UpdatedAt       time.Time
	DeletedAt       *time.Time
}

// ReceiptItem의 AmountMinor는 할인 전 금액이다.
type ReceiptItem struct {
	ID             domain.ID
	Line           int
	NameRaw        string
	NameNorm       string
	NameKo         *string
	Quantity       *string
	UnitPriceMinor *int64
	AmountMinor    int64
	DiscountMinor  int64
	TaxRate        *string
	SizeValue      *string
	SizeUnit       *string // g, ml, ea
	CategoryID     *domain.ID
	CategorySource *ledger.ClassificationSource
	LastPrice      *PricePoint
}

// ReceiptTax, ReceiptDiscount, ReceiptPayment는 receipts의 jsonb 열에 이 이름으로 저장한다.
type ReceiptTax struct {
	Rate      string `json:"rate"`
	BaseMinor *int64 `json:"base_minor"`
	TaxMinor  *int64 `json:"tax_minor"`
	Included  *bool  `json:"included"`
}

type ReceiptDiscount struct {
	Name        string `json:"name"`
	AmountMinor int64  `json:"amount_minor"`
}

type ReceiptPayment struct {
	Method      receipt.PaymentMethod `json:"method"`
	Brand       *string               `json:"brand"`
	Last4       *string               `json:"last4"`
	AmountMinor *int64                `json:"amount_minor"`
	Foreign     *money.Money          `json:"foreign,omitempty"` // 현지 통화로 인쇄된 금액
	AccountID   *domain.ID            `json:"account_id"`
}

// PageImage의 URL은 만료되는 서명 주소이다. 저장하지 않고 응답할 때마다 만든다.
type PageImage struct {
	Page     int
	URL      string
	WidthPX  *int
	HeightPX *int
}

// Suggestion은 확인 화면에 미리 채울 값이다.
type Suggestion struct {
	CategoryID *domain.ID
	AccountID  *domain.ID
	Scope      ledger.Scope
	TripID     *domain.ID
	PlaceID    *domain.ID
	VisitID    *domain.ID
	CardID     *domain.ID
	Matches    []TransactionMatch
}

// TransactionMatch는 이 영수증과 같은 결제로 보이는 거래이다.
type TransactionMatch struct {
	TransactionID domain.ID
	Score         int
	MerchantName  *string
	BookedOn      domain.Date
	Total         money.Money
}

// ReceiptQuery의 From과 To는 issued_on이며 둘 다 포함한다.
type ReceiptQuery struct {
	ports.PageRequest
	State  *ReviewState
	TripID *domain.ID
	From   *domain.Date
	To     *domain.Date
}

type ReceiptItemInput struct {
	ID             *domain.ID // 이미 있는 품목. nil이면 새 품목
	NameRaw        string
	NameKo         *string
	Quantity       *string
	UnitPriceMinor *int64
	AmountMinor    int64
	DiscountMinor  int64
	TaxRate        *string
	CategoryID     *domain.ID
}

type ReceiptPatch struct {
	Version         int
	Kind            *receipt.Kind
	MerchantName    ports.PatchField[string]
	Branch          ports.PatchField[string]
	MerchantID      ports.PatchField[domain.ID]
	Phone           ports.PatchField[string]
	IssuedAt        ports.PatchField[time.Time]
	IssuedTZ        *string
	IssuedOn        *domain.Date
	Currency        *string
	TotalMinor      *int64
	TaxMode         *receipt.TaxMode
	PointsUsedMinor ports.PatchField[int64]
	People          ports.PatchField[int]
	Items           *[]ReceiptItemInput
	Visibility      *ledger.Visibility // 소유자만 바꿀 수 있다
}

// ConfirmInput은 영수증을 거래로 저장하는 값이다. nil인 칸은 Suggestion의 값을 쓴다.
type ConfirmInput struct {
	Version int
	// TransactionID가 있으면 그 거래에 영수증을 붙인다. nil이면 새 거래를 만든다.
	// 이미 거래에 연결된 영수증에 nil을 보내면 연결을 끊고 새 거래로 나눈다.
	TransactionID *domain.ID
	Scope         *ledger.Scope
	AccountID     *domain.ID
	CategoryID    *domain.ID
	SplitByItem   bool // 품목 분류별로 금액을 나눈다. money.SplitByCategory
	// OurShareMinor는 나눠 낸 금액 가운데 우리 부담이다. 거래 금액에만 쓰고 영수증 합계는 그대로 둔다.
	OurShareMinor *int64
	TripID        ports.PatchField[domain.ID]
	PlaceID       ports.PatchField[domain.ID]
	VisitID       ports.PatchField[domain.ID]
	CardID        ports.PatchField[domain.ID]
}

type ConfirmResult struct {
	Receipt     Receipt
	Transaction ledger.Transaction
}

// Correction은 사람이 고친 칸의 앞뒤 값이다. 인식 정확도와 자동 확정 조건을 계산한다.
type Correction struct {
	Field  string
	Before *string
	After  *string
}

// ReviewStats는 receipt.AutoConfirmEnabled에 넣는 값이다. 두 사람의 공동 영수증으로 계산한다.
type ReviewStats struct {
	Reviewed    int
	TrialWrong  int
	RecentWrong int
}

type PriceQuery struct {
	ports.PageRequest
	Q string
}

type PricePoint struct {
	BoughtOn     domain.Date
	MerchantName *string
	UnitPrice    money.Money
	PerUnit      *string // 100g이나 100ml당 가격. 용량을 모르면 nil
	ReceiptID    domain.ID
}

// PriceHistory는 같은 품목의 구매 기록이다. 비공개 영수증은 내 것도 넣지 않는다.
type PriceHistory struct {
	Name   string
	Points []PricePoint
	Lowest *PricePoint
}

// DuplicateCandidate의 Fingerprint는 receipt.CompareReceipts에 넣는 값이다.
type DuplicateCandidate struct {
	ReceiptID     domain.ID
	TransactionID *domain.ID
	Fingerprint   receipt.Fingerprint
}

// MatchQuery는 금액과 통화가 같은 거래를 찾는 조건이다. From과 To는 booked_on이며 둘 다 포함한다.
type MatchQuery struct {
	Total money.Money
	From  domain.Date
	To    domain.Date
}

// MatchTarget은 점수를 구할 거래이다. Last4가 영수증과 다르면 money.MatchScore를 부르기 전에 뺀다.
type MatchTarget struct {
	TransactionID domain.ID
	Version       int
	OccurredAt    time.Time
	BookedOn      domain.Date
	Total         money.Money
	MerchantName  *string
	Last4         *string // 낸 계정의 mask가 네 자리일 때만
	ReceiptIDs    []domain.ID
}

type ReviewKind string

const (
	ReviewReceipt       ReviewKind = "receipt"
	ReviewReceiptFailed ReviewKind = "receipt_failed"
	ReviewBooking       ReviewKind = "booking"
	ReviewCapture       ReviewKind = "capture"
	ReviewTransaction   ReviewKind = "transaction"
	ReviewVisit         ReviewKind = "visit"
	ReviewCardPlace     ReviewKind = "card_place" // 좌표를 확실하게 찾지 못한 일정 카드
)

type ReviewQuery struct {
	ports.PageRequest
	Kind *ReviewKind
	Mine bool // 참이면 내가 확인할 항목만
}

type ReviewItem struct {
	Kind        ReviewKind
	ID          domain.ID
	Title       string
	Subtitle    *string
	Amount      *money.Money
	OccurredAt  *time.Time
	ImageKey    *string // R2 키. API로 보내지 않는다
	ImageURL    *string // 서명 주소. 서비스가 ImageKey로 만든다
	CategoryIDs []domain.ID
	ReviewerSub *string
	Version     int
	CreatedAt   time.Time
}

// ReviewPage의 Counts는 쪽과 Kind 조건을 적용하기 전의 종류별 건수이다. 상대의 비공개 자료는 세지 않는다.
type ReviewPage struct {
	Items      []ReviewItem
	NextCursor *string
	Counts     map[ReviewKind]int
}

var masked = slog.StringValue("***")

// LogValue는 금액, 가게, 품목, 위치가 로그에 남지 않도록 가린 값을 반환한다. 로그에는 ID와 결과만 따로 남긴다.
func (Scan) LogValue() slog.Value               { return masked }
func (ScanFile) LogValue() slog.Value           { return masked }
func (ScanInput) LogValue() slog.Value          { return masked }
func (PageUpload) LogValue() slog.Value         { return masked }
func (ScanCreated) LogValue() slog.Value        { return masked }
func (Receipt) LogValue() slog.Value            { return masked }
func (ReceiptItem) LogValue() slog.Value        { return masked }
func (ReceiptTax) LogValue() slog.Value         { return masked }
func (ReceiptDiscount) LogValue() slog.Value    { return masked }
func (ReceiptPayment) LogValue() slog.Value     { return masked }
func (PageImage) LogValue() slog.Value          { return masked }
func (Suggestion) LogValue() slog.Value         { return masked }
func (TransactionMatch) LogValue() slog.Value   { return masked }
func (ReceiptItemInput) LogValue() slog.Value   { return masked }
func (ReceiptPatch) LogValue() slog.Value       { return masked }
func (ConfirmInput) LogValue() slog.Value       { return masked }
func (ConfirmResult) LogValue() slog.Value      { return masked }
func (Correction) LogValue() slog.Value         { return masked }
func (PriceQuery) LogValue() slog.Value         { return masked }
func (PricePoint) LogValue() slog.Value         { return masked }
func (PriceHistory) LogValue() slog.Value       { return masked }
func (DuplicateCandidate) LogValue() slog.Value { return masked }
func (MatchQuery) LogValue() slog.Value         { return masked }
func (MatchTarget) LogValue() slog.Value        { return masked }
func (ReviewItem) LogValue() slog.Value         { return masked }
func (ReviewPage) LogValue() slog.Value         { return masked }
