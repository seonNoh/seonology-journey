// Package receipt는 인식한 영수증의 계산 검사, 등록번호, 중복, 자동 확정을 판정한다.
//
// 모델은 인쇄된 내용을 옮기기만 하고 맞는지는 이 패키지가 판정한다.
// 금액은 통화의 최소 단위로 바꾼 유리수로 비교하고, 저장할 값만 정수로 만든다.
package receipt

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"regexp"
	"slices"
	"strings"
)

// ErrInvalid의 문구에는 영수증에 적힌 값을 넣지 않는다. 서버 로그에 그대로 남기 때문이다.
var ErrInvalid = errors.New("영수증 인식 결과가 올바르지 않습니다")

type DocType string

const (
	DocReceipt           DocType = "receipt"
	DocCardSlip          DocType = "card_slip"
	DocInvoice           DocType = "invoice"
	DocOrderConfirmation DocType = "order_confirmation"
	DocBooking           DocType = "booking"
	DocStatement         DocType = "statement"
	DocNotReceipt        DocType = "not_receipt"
)

type Kind string

const (
	KindSale    Kind = "sale"
	KindRefund  Kind = "refund"
	KindVoid    Kind = "void"
	KindDeposit Kind = "deposit"
)

// reversed는 돈을 돌려받는 영수증이다. 가게마다 금액을 양수로도 음수로도 인쇄한다.
func (k Kind) reversed() bool {
	return k == KindRefund || k == KindVoid
}

type TaxMode string

const (
	TaxIncluded TaxMode = "included"
	TaxExcluded TaxMode = "excluded"
	TaxMixed    TaxMode = "mixed"
	TaxNone     TaxMode = "none"
	TaxUnknown  TaxMode = "unknown"
)

type PaymentMethod string

const (
	PaymentCash      PaymentMethod = "cash"
	PaymentCredit    PaymentMethod = "credit"
	PaymentDebit     PaymentMethod = "debit"
	PaymentEMoney    PaymentMethod = "e_money"
	PaymentQR        PaymentMethod = "qr"
	PaymentTransitIC PaymentMethod = "transit_ic"
	PaymentGift      PaymentMethod = "gift"
	PaymentPoints    PaymentMethod = "points"
	PaymentOther     PaymentMethod = "other"
)

// ParsedDocument는 application/receipts/prompt/schema.json의 응답이다. 인쇄되지 않은 값은 nil이다.
type ParsedDocument struct {
	DocType  DocType         `json:"doc_type"`
	Receipts []ParsedReceipt `json:"receipts"`
}

type ParsedReceipt struct {
	Pages        []int            `json:"pages"`
	Lang         string           `json:"lang"`
	Kind         Kind             `json:"kind"`
	Merchant     *string          `json:"merchant"`
	Branch       *string          `json:"branch"`
	MerchantKo   *string          `json:"merchant_ko"`
	Tel          *string          `json:"tel"`
	Address      *string          `json:"address"`
	RegNo        *string          `json:"reg_no"`
	IssuedDate   *string          `json:"issued_date"` // YYYY-MM-DD
	IssuedTime   *string          `json:"issued_time"` // HH:MM, 현지 시각
	Currency     *string          `json:"currency"`
	Items        []ParsedItem     `json:"items"`
	Discounts    []ParsedDiscount `json:"discounts"`
	Subtotal     *json.Number     `json:"subtotal"`
	Taxes        []ParsedTax      `json:"taxes"`
	TaxTotal     *json.Number     `json:"tax_total"`
	Total        *json.Number     `json:"total"`
	TaxMode      TaxMode          `json:"tax_mode"`
	Payments     []ParsedPayment  `json:"payments"`
	PointsUsed   *json.Number     `json:"points_used"`
	PointsEarned *json.Number     `json:"points_earned"`
	ReceiptNo    *string          `json:"receipt_no"`
	ApprovalNo   *string          `json:"approval_no"`
	People       *int             `json:"people"`
	Handwritten  bool             `json:"handwritten"`
	CutOff       bool             `json:"cut_off"`
	Unsure       []string         `json:"unsure"`
	Category     string           `json:"category"`
}

type ParsedItem struct {
	Raw       string       `json:"raw"`
	Ko        *string      `json:"ko"`
	Qty       *json.Number `json:"qty"`
	UnitPrice *json.Number `json:"unit_price"`
	Amount    *json.Number `json:"amount"`   // 할인 전 금액
	Discount  *json.Number `json:"discount"` // 양수
	Rate      *json.Number `json:"rate"`
	Category  string       `json:"category"` // same이면 영수증의 분류
}

// ParsedDiscount는 영수증 전체 할인이다. Amount는 양수이다.
type ParsedDiscount struct {
	Raw    string      `json:"raw"`
	Amount json.Number `json:"amount"`
}

type ParsedTax struct {
	Rate            json.Number  `json:"rate"`
	Base            *json.Number `json:"base"`
	Tax             *json.Number `json:"tax"`
	BaseIncludesTax *bool        `json:"base_includes_tax"`
}

type ParsedPayment struct {
	Method          PaymentMethod `json:"method"`
	Brand           *string       `json:"brand"`
	Last4           *string       `json:"last4"`
	Amount          *json.Number  `json:"amount"`
	ForeignAmount   *json.Number  `json:"foreign_amount"`
	ForeignCurrency *string       `json:"foreign_currency"`
}

// LogValue는 서버 로그에 영수증 내용이 남지 않도록 가린 값을 돌려준다.
func (ParsedDocument) LogValue() slog.Value { return masked }
func (ParsedReceipt) LogValue() slog.Value  { return masked }
func (ParsedItem) LogValue() slog.Value     { return masked }
func (ParsedDiscount) LogValue() slog.Value { return masked }
func (ParsedTax) LogValue() slog.Value      { return masked }
func (ParsedPayment) LogValue() slog.Value  { return masked }

var masked = slog.StringValue("***")

// DecodeDocument는 모델의 응답을 읽는다. 스키마에 없는 칸이나 값이 있으면 거부한다.
// 모델이 카드 번호를 네 자리보다 길게 옮겼으면 마지막 네 자리만 남긴다.
func DecodeDocument(data []byte) (ParsedDocument, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var document ParsedDocument
	if err := decoder.Decode(&document); err != nil {
		return ParsedDocument{}, fmt.Errorf("%w: JSON 형식", ErrInvalid)
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return ParsedDocument{}, fmt.Errorf("%w: JSON 형식", ErrInvalid)
	}
	if !slices.Contains([]DocType{
		DocReceipt, DocCardSlip, DocInvoice, DocOrderConfirmation, DocBooking, DocStatement, DocNotReceipt,
	}, document.DocType) {
		return ParsedDocument{}, fmt.Errorf("%w: doc_type", ErrInvalid)
	}
	for _, receipt := range document.Receipts {
		if !slices.Contains([]Kind{KindSale, KindRefund, KindVoid, KindDeposit}, receipt.Kind) {
			return ParsedDocument{}, fmt.Errorf("%w: kind", ErrInvalid)
		}
		if !slices.Contains([]TaxMode{TaxIncluded, TaxExcluded, TaxMixed, TaxNone, TaxUnknown}, receipt.TaxMode) {
			return ParsedDocument{}, fmt.Errorf("%w: tax_mode", ErrInvalid)
		}
		for i, payment := range receipt.Payments {
			if !slices.Contains([]PaymentMethod{
				PaymentCash, PaymentCredit, PaymentDebit, PaymentEMoney, PaymentQR,
				PaymentTransitIC, PaymentGift, PaymentPoints, PaymentOther,
			}, payment.Method) {
				return ParsedDocument{}, fmt.Errorf("%w: payments.method", ErrInvalid)
			}
			receipt.Payments[i].Last4 = lastFour(payment.Last4)
		}
	}
	return document, nil
}

func lastFour(printed *string) *string {
	if printed == nil {
		return nil
	}
	digits := strings.Map(func(char rune) rune {
		if char < '0' || char > '9' {
			return -1
		}
		return char
	}, *printed)
	if len(digits) < 4 {
		return nil
	}
	digits = digits[len(digits)-4:]
	return &digits
}

// numberPattern은 지수 표기와 지나치게 긴 값을 막는다. big.Rat은 이런 값에 메모리를 크게 쓴다.
var numberPattern = regexp.MustCompile(`^-?[0-9]{1,15}(\.[0-9]{1,10})?$`)

func parseNumber(number json.Number) (*big.Rat, error) {
	if !numberPattern.MatchString(number.String()) {
		return nil, fmt.Errorf("%w: 숫자 형식", ErrInvalid)
	}
	value, ok := new(big.Rat).SetString(number.String())
	if !ok {
		return nil, fmt.Errorf("%w: 숫자 형식", ErrInvalid)
	}
	return value, nil
}

// MinorUnits는 인쇄된 금액을 통화의 최소 단위 정수로 바꾼다. exponent는 통화의 소수 자리 수이다.
// 통화보다 소수 자리가 많은 금액은 반올림하지 않고 거부한다.
func MinorUnits(number json.Number, exponent int) (int64, error) {
	scale, err := minorScale(exponent)
	if err != nil {
		return 0, err
	}
	value, err := parseNumber(number)
	if err != nil {
		return 0, err
	}
	value.Mul(value, scale)
	if !value.IsInt() || !value.Num().IsInt64() {
		return 0, fmt.Errorf("%w: 금액의 소수 자리", ErrInvalid)
	}
	return value.Num().Int64(), nil
}

func minorScale(exponent int) (*big.Rat, error) {
	scales := []int64{1, 10, 100, 1000}
	if exponent < 0 || exponent >= len(scales) {
		return nil, fmt.Errorf("%w: 통화의 소수 자리", ErrInvalid)
	}
	return new(big.Rat).SetInt64(scales[exponent]), nil
}
