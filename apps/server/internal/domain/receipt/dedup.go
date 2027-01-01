package receipt

import (
	"math/bits"
	"regexp"
	"slices"
	"strings"
)

// Duplicate는 두 영수증이 같다고 본 근거이다. 비어 있으면 중복이 아니다.
type Duplicate string

const (
	NotDuplicate    Duplicate = ""
	DuplicateFile   Duplicate = "file"   // 파일의 SHA-256이 같음
	DuplicateNumber Duplicate = "number" // 승인 번호나 영수증 번호가 같음
	DuplicateRecord Duplicate = "record" // 가게, 날짜, 합계가 같고 시각이 가까움
	DuplicateImage  Duplicate = "image"  // 다시 찍은 사진
)

// Certain은 사람에게 묻지 않고 중복으로 저장할 수 있는지를 뜻한다. 거짓이면 확인함에서 두 영수증을 비교한다.
func (d Duplicate) Certain() bool {
	return d == DuplicateFile || d == DuplicateNumber
}

const (
	sameMinuteLimit  = 2
	sameImageMaxBits = 6
)

// Fingerprint는 중복 판정에 쓰는 값이다. 모르는 값은 비워 두며, 비어 있는 값끼리는 같다고 보지 않는다.
type Fingerprint struct {
	ScanID     string // 같은 스캔의 영수증은 한 장에 찍힌 서로 다른 영수증이다
	Kind       Kind
	SHA256     []string // 쪽마다 하나
	DHash      []uint64 // 쪽마다 하나
	ApprovalNo string
	ReceiptNo  string
	RegNo      string // NormalizeRegNo의 값
	Merchant   string // ledger.NormalizeMerchant의 값
	IssuedOn   string // YYYY-MM-DD
	Minute     *int   // 0시부터 지난 분
	TotalMinor *int64
	Currency   string
}

// CompareReceipts는 확실한 근거부터 차례로 확인한다.
// 환불 영수증에는 원래 거래의 승인 번호와 금액이 그대로 인쇄되므로 종류가 다르면 중복으로 보지 않는다.
func CompareReceipts(a, b Fingerprint) Duplicate {
	if a.ScanID != "" && a.ScanID == b.ScanID {
		return NotDuplicate
	}
	if slices.ContainsFunc(a.SHA256, func(sum string) bool { return sum != "" && slices.Contains(b.SHA256, sum) }) {
		return DuplicateFile
	}
	if a.Kind != b.Kind {
		return NotDuplicate
	}

	sameTotal := a.TotalMinor != nil && b.TotalMinor != nil && *a.TotalMinor == *b.TotalMinor && same(a.Currency, b.Currency)
	sameDate := same(a.IssuedOn, b.IssuedOn)
	sameMerchant := same(a.Merchant, b.Merchant)
	if same(a.ApprovalNo, b.ApprovalNo) && sameTotal || same(a.ReceiptNo, b.ReceiptNo) && sameMerchant && sameDate {
		return DuplicateNumber
	}
	if (same(a.RegNo, b.RegNo) || sameMerchant) && sameDate && sameTotal && a.Minute != nil && b.Minute != nil &&
		max(*a.Minute-*b.Minute, *b.Minute-*a.Minute) <= sameMinuteLimit {
		return DuplicateRecord
	}
	if sameTotal && slices.ContainsFunc(a.DHash, func(left uint64) bool {
		return slices.ContainsFunc(b.DHash, func(right uint64) bool { return DHashDistance(left, right) <= sameImageMaxBits })
	}) {
		return DuplicateImage
	}
	return NotDuplicate
}

func same(a, b string) bool {
	return a != "" && a == b
}

// DHashDistance는 두 이미지 해시에서 서로 다른 비트의 수이다.
func DHashDistance(a, b uint64) int {
	return bits.OnesCount64(a ^ b)
}

const (
	autoConfirmTrial    = 100 // 처음에 모두 사람이 확인하는 영수증 수
	autoConfirmMaxWrong = 1
	autoConfirmMaxJPY   = 30_000
	autoConfirmMaxKRW   = 300_000
)

// AutoConfirmEnabled는 자동 확정을 켤 수 있는지 판정한다. 틀린 영수증은 합계, 날짜, 통화 가운데 하나를 고친 영수증이다.
// reviewed는 지금까지 사람이 확인한 수, trialWrong은 처음 100장에서 틀린 수, recentWrong은 최근 200장에서 틀린 수이다.
func AutoConfirmEnabled(reviewed, trialWrong, recentWrong int) bool {
	return reviewed >= autoConfirmTrial && trialWrong <= autoConfirmMaxWrong && recentWrong <= autoConfirmMaxWrong
}

// AutoConfirmInput은 자동 확정 조건이다. Report와 DateIssues는 RunChecks와 CheckDate의 결과이다.
type AutoConfirmInput struct {
	Enabled    bool // AutoConfirmEnabled의 값
	Receipt    ParsedReceipt
	Report     CheckReport
	DateIssues []DateIssue
	Duplicate  Duplicate
}

var receiptPath = regexp.MustCompile(`^receipts\[[0-9]+\]\.`)

// ShouldAutoConfirm은 사람이 확인하지 않고 거래로 저장해도 되는지 판정한다.
func ShouldAutoConfirm(in AutoConfirmInput) bool {
	receipt := in.Receipt
	if !in.Enabled || receipt.Handwritten || receipt.CutOff || len(in.DateIssues) > 0 || in.Duplicate != NotDuplicate {
		return false
	}
	if !in.Report.Passed(CheckIncluded) && !in.Report.Passed(CheckExcluded) || in.Report.Failed(CheckRates) {
		return false
	}
	for _, path := range receipt.Unsure {
		switch receiptPath.ReplaceAllString(strings.TrimSpace(path), "") {
		case "total", "issued_date", "currency":
			return false
		}
	}
	return underAutoConfirmLimit(receipt)
}

// underAutoConfirmLimit은 엔과 원의 한도만 정해져 있으므로 다른 통화는 거짓이다.
func underAutoConfirmLimit(receipt ParsedReceipt) bool {
	if receipt.Total == nil || receipt.Currency == nil {
		return false
	}
	var limit int64
	switch *receipt.Currency {
	case "JPY":
		limit = autoConfirmMaxJPY
	case "KRW":
		limit = autoConfirmMaxKRW
	default:
		return false
	}
	total, err := MinorUnits(*receipt.Total, 0)
	if err != nil {
		return false
	}
	if receipt.Kind.reversed() {
		total = max(total, -total)
	}
	return total > 0 && total <= limit
}
