// Package receipts는 영수증의 등록, 인식, 확인, 거래 연결을 처리한다.
//
// 모델은 인쇄된 내용을 옮기기만 한다. 합계 검사, 중복 판정, 연결은 domain/receipt와 domain/ledger가,
// 거래 저장은 ledger.Writer가 맡는다. application이 이 패키지를 가져오므로 이 패키지는 application을 가져오지 않는다.
package receipts

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const (
	ParseJob = "receipt.parse"
	MatchJob = "receipt.match"
)

// PDFRetryDelay는 PDF 인식이 실패했을 때 기본 모델로 다시 시도하기까지의 시간이다.
// 작업의 재시도 간격은 바꿀 수 없으므로 RunAt을 넣은 새 작업으로 등록한다.
const PDFRetryDelay = 10 * time.Minute

// ParsePayload는 receipt.parse 작업의 내용이다. Version이 스캔의 현재 버전과 다르면 지난 작업이므로 바로 끝낸다.
type ParsePayload struct {
	ScanID  domain.ID `json:"scan_id"`
	Version int       `json:"version"`
}

// MatchPayload는 receipt.match 작업의 내용이다.
type MatchPayload struct {
	ReceiptID domain.ID `json:"receipt_id"`
	Version   int       `json:"version"`
}

// ParseKey는 receipt.parse의 중복 방지 키이다. 끝난 작업의 키가 7일 동안 남으므로 버전을 넣는다.
func ParseKey(scanID domain.ID, version int) string {
	return ParseJob + ":" + scanID.String() + ":" + strconv.Itoa(version)
}

// MatchKey는 receipt.match의 중복 방지 키이다.
func MatchKey(receiptID domain.ID, version int) string {
	return MatchJob + ":" + receiptID.String() + ":" + strconv.Itoa(version)
}

var (
	// ErrTruncated는 답이 길어서 잘린 경우이다. 쪽을 반으로 나눠 다시 요청한다.
	ErrTruncated = errors.New("모델의 답이 잘렸습니다")
	// ErrFormat은 답이 약속한 형식이 아닌 경우이다.
	ErrFormat = errors.New("모델의 답 형식이 올바르지 않습니다")
	// ErrRefused는 모델이나 콘텐츠 필터가 답을 거절한 경우이다.
	ErrRefused = errors.New("모델이 답을 거절했습니다")
)

type Model string

const (
	ModelPrimary  Model = "primary"
	ModelFallback Model = "fallback"
)

const (
	EffortLow    = "low"    // 첫 인식
	EffortMedium = "medium" // 계산 검사에 실패해 다시 인식할 때
)

// Page는 모델에 보내는 파일 하나이다. Data는 그대로 전송되므로 EXIF의 위치를 먼저 지운다.
type Page struct {
	MIMEType string
	Data     []byte
}

// RecognizeInput에는 위치 좌표와 사용자 이름을 넣지 않는다.
type RecognizeInput struct {
	Model    Model
	Effort   string // EffortLow, EffortMedium
	Pages    []Page // 순서가 쪽 번호. 한 번에 10개까지
	Captured *time.Time
	Country  string // ISO 3166-1 alpha-2
	Feedback string // receipt.CheckReport.RetryNote의 값. 첫 인식이면 비운다
}

// Recognition의 Raw는 receipt.DecodeDocument로 읽는다.
type Recognition struct {
	Raw   json.RawMessage
	Usage Usage
}

// Recognizer는 모델을 부른다. 재시도와 예비 모델 전환은 receipt.parse 작업이 정한다.
type Recognizer interface {
	// Recognize는 모델을 한 번 호출한다. 오류가 있어도 비용이 들므로 Usage를 함께 반환하며, 호출자는 항상 AddUsage로 저장한다.
	// 답을 받았지만 쓸 수 없으면 ErrTruncated, ErrFormat, ErrRefused 가운데 하나를 감싼 오류이다.
	Recognize(ctx context.Context, in RecognizeInput) (Recognition, error)
	// ReceiptHasPDF는 쪽 가운데 PDF가 있는지 확인한다. PDF는 예비 모델에 보내지 않는다.
	ReceiptHasPDF(pages []Page) bool
	// ShouldFallback은 예비 모델로 넘길 오류인지 확인한다. 5xx와 시간 초과만 해당한다.
	ShouldFallback(err error, hasPDF bool) bool
}

// BookingParser는 예약표에서 일정 카드 초안을 만든다. application.Service가 구현한다.
// tripID가 빈 값이면 원본을 여행 사진으로 저장하지 않고 초안만 반환한다.
type BookingParser interface {
	ParseBooking(ctx context.Context, userSub string, tripID domain.ID, file ports.Document) (domain.VoucherDraft, error)
}

// UseCases는 HTTP가 쓰는 영수증 기능이다. *Service가 구현한다. userSub는 요청한 사람이다.
type UseCases interface {
	CreateScan(ctx context.Context, userSub string, in ScanInput) (ScanCreated, error)
	GetScan(ctx context.Context, userSub string, id domain.ID) (Scan, error)
	SubmitScan(ctx context.Context, userSub string, id domain.ID) (Scan, error)
	RetryScan(ctx context.Context, userSub string, id domain.ID) (Scan, error)
	DeleteScan(ctx context.Context, userSub string, id domain.ID) error
	ListReceipts(ctx context.Context, userSub string, query ReceiptQuery) (ports.Page[Receipt], error)
	GetReceipt(ctx context.Context, userSub string, id domain.ID) (Receipt, error)
	PatchReceipt(ctx context.Context, userSub string, id domain.ID, in ReceiptPatch) (Receipt, error)
	ConfirmReceipt(ctx context.Context, userSub string, id domain.ID, in ConfirmInput) (ConfirmResult, error)
	RejectReceipt(ctx context.Context, userSub string, id domain.ID, version int) (Receipt, error)
	SearchItems(ctx context.Context, userSub string, query PriceQuery) (ports.Page[PriceHistory], error)
}

// ReviewUseCases는 확인함이다. application/review의 *Service가 구현한다.
type ReviewUseCases interface {
	ListReview(ctx context.Context, userSub string, query ReviewQuery) (ReviewPage, error)
}

// 저장소의 규칙은 ledger/ports.go와 같다. userSub는 항상 두 번째 인자이고, visible_to가 있는 표를 읽는
// 모든 SQL에 pgkit.VisibleClause를 넣는다. 작업에서는 스캔의 소유자를 userSub로 넘긴다.

// Repository는 등록, 인식, 확인이 쓰는 저장소이다.
type Repository interface {
	ScanRepo
	ReceiptRepo
	PriceRepo
	BookingRepo
}

// BookingRepo는 예약 초안이 쓰는 저장소이다.
type BookingRepo interface {
	// BookingCards는 예약 번호가 같은 일정 카드이다. 영문자와 숫자만 비교한다. 휴지통의 카드와 여행은 뺀다.
	BookingCards(ctx context.Context, userSub string, reference string) ([]domain.ID, error)
	// HasMailBooking은 같은 메일의 다른 스캔에 같은 예약의 초안이 있는지 확인한다. 본문과 첨부에 같은 예약이 적힌 메일이 많다.
	HasMailBooking(ctx context.Context, userSub string, scan Scan, draft domain.VoucherDraft) (bool, error)
	// BookingDay는 그 시각이 들어 있는 여행의 일차이다. 없으면 nil이다.
	BookingDay(ctx context.Context, tripID domain.ID, at time.Time) (*domain.ID, error)
}

type ScanRepo interface {
	CreateScan(ctx context.Context, userSub string, scan Scan) (Scan, error)
	// Scan은 파일과 영수증 ID를 함께 읽는다. 휴지통에 있으면 domain.ErrNotFound이다.
	Scan(ctx context.Context, userSub string, id domain.ID) (Scan, error)
	// LockScan은 트랜잭션 안에서 행을 잠그고 읽는다.
	LockScan(ctx context.Context, userSub string, id domain.ID) (Scan, error)
	// SaveScan은 Usage를 뺀 칸을 저장하고 version을 올린다. Files가 바뀌어도 version을 올린다.
	SaveScan(ctx context.Context, userSub string, scan Scan, expected int) (Scan, error)
	// AddUsage는 스캔을 잠그고 UsageLog.Add의 결과를 저장한다. 인식 결과의 저장이 취소되어도 비용이 남도록 별도의 트랜잭션에서 부른다.
	AddUsage(ctx context.Context, userSub string, scanID domain.ID, calls ...Usage) error
	// DeleteScan은 스캔과 그 영수증을 휴지통으로 옮긴다. 연결된 거래는 그대로 둔다.
	DeleteScan(ctx context.Context, userSub string, id domain.ID) error
	// SetScanVisibility는 스캔과 그 영수증의 공개 범위를 함께 바꾼다. 소유자가 아니면 domain.ErrForbidden이다.
	// 거래에 연결된 영수증이 있으면 같은 트랜잭션에서 ledger.Writer.Patch로 거래의 공개 범위도 바꾼다.
	SetScanVisibility(ctx context.Context, userSub string, scanID domain.ID, visibility ledger.Visibility) error
}

type ReceiptRepo interface {
	Receipts(ctx context.Context, userSub string, query ReceiptQuery) (ports.Page[Receipt], error)
	Receipt(ctx context.Context, userSub string, id domain.ID) (Receipt, error)
	LockReceipt(ctx context.Context, userSub string, id domain.ID) (Receipt, error)
	// ReplaceReceipts는 인식 결과로 스캔의 영수증을 바꾼다. 사람이 확정했거나 고친 영수증은 덮어쓰지 않는다.
	ReplaceReceipts(ctx context.Context, userSub string, scanID domain.ID, receipts []Receipt) ([]Receipt, error)
	// SaveReceipt는 품목까지 저장하고 version을 올린다. receipt_items에는 변경 순번 트리거가 없다.
	SaveReceipt(ctx context.Context, userSub string, receipt Receipt, expected int) (Receipt, error)
	AddCorrections(ctx context.Context, userSub string, receiptID domain.ID, corrections []Correction) error
	ReviewStats(ctx context.Context, userSub string) (ReviewStats, error)
	// ReceiptsByFile은 같은 SHA-256의 파일로 만든 영수증이다.
	ReceiptsByFile(ctx context.Context, userSub string, sha256Hex []string) ([]domain.ID, error)
	// DuplicateCandidates는 파일, 승인 번호, 영수증 번호, 날짜와 합계 가운데 하나라도 같은 영수증이다.
	DuplicateCandidates(ctx context.Context, userSub string, fingerprint DuplicateCandidate) ([]DuplicateCandidate, error)
}

type PriceRepo interface {
	// Prices는 두 사람에게 모두 공개된 영수증만 읽는다. 조건은 visible_to IS NULL로 VisibleClause보다 좁다.
	Prices(ctx context.Context, userSub string, query PriceQuery) (ports.Page[PriceHistory], error)
}

// MatchRepo는 receipt.match가 쓰는 저장소이다.
type MatchRepo interface {
	// MatchTargets는 금액과 통화가 같은 거래이다. 휴지통에 있거나 취소된 거래는 뺀다.
	MatchTargets(ctx context.Context, userSub string, query MatchQuery) ([]MatchTarget, error)
}

// ReviewRepo는 확인함이 쓰는 저장소이다.
type ReviewRepo interface {
	// ReviewItems는 10분 넘게 queued나 reading에 머문 스캔도 receipt_failed로 반환한다.
	ReviewItems(ctx context.Context, userSub string, query ReviewQuery) (ReviewPage, error)
}

// CostRepo는 지표 journey_model_cost_month_usd가 읽는 저장소이다. 합계 하나만 반환하므로 userSub를 받지 않는다.
type CostRepo interface {
	// ModelCostSince는 since 뒤에 만든 스캔의 cost_usd를 numeric으로 더한 십진 문자열이다. 휴지통에 있는 스캔도 더한다.
	ModelCostSince(ctx context.Context, since time.Time) (string, error)
}
