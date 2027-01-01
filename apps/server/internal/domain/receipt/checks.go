package receipt

import (
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"regexp"
	"strings"
	"time"
)

type CheckCode string

const (
	CheckItems     CheckCode = "items"
	CheckSubtotal  CheckCode = "subtotal"
	CheckIncluded  CheckCode = "included"
	CheckExcluded  CheckCode = "excluded"
	CheckRates     CheckCode = "rates"
	CheckRateTotal CheckCode = "rate_total"
	CheckPayments  CheckCode = "payments"
	CheckKorea     CheckCode = "korea"
)

var checkFormulas = map[CheckCode]string{
	CheckItems:     "수량 × 단가 = 금액",
	CheckSubtotal:  "품목 금액의 합 - 품목 할인 = 소계",
	CheckIncluded:  "품목 금액의 합 - 품목 할인 - 전체 할인 = 합계",
	CheckExcluded:  "품목 금액의 합 - 품목 할인 - 전체 할인 + 세액 = 합계",
	CheckRates:     "세율별 대상 금액에서 계산한 세액 = 인쇄된 세액",
	CheckRateTotal: "세율별 금액의 합 + 비과세 = 합계",
	CheckPayments:  "결제 금액의 합 - 거스름돈 = 합계",
	CheckKorea:     "공급가액 + 부가세 + 봉사료 + 면세 = 합계",
}

// Check는 계산 검사 하나의 결과이다. 인쇄되지 않은 값이 있어 건너뛴 검사는 결과를 만들지 않는다.
// ExpectedMinor는 식의 왼쪽을 계산한 값이고, ActualMinor는 인쇄된 값이다.
type Check struct {
	Code          CheckCode `json:"code"`
	Passed        bool      `json:"passed"`
	ExpectedMinor *int64    `json:"expected_minor"`
	ActualMinor   *int64    `json:"actual_minor"`
	Path          string    `json:"path,omitempty"` // 틀린 줄. 예: items[2]
}

// CheckReport에는 실행한 검사와 계산으로 정한 세금 표시 방식이 들어 있다.
// items와 rates는 틀린 줄마다 결과가 하나씩 있고, 모두 맞으면 하나만 있다.
type CheckReport struct {
	Checks  []Check
	TaxMode TaxMode
}

// Passed는 검사를 실행했고 모두 맞았는지 확인한다.
func (r CheckReport) Passed(code CheckCode) bool {
	ran := false
	for _, check := range r.Checks {
		if check.Code == code {
			if !check.Passed {
				return false
			}
			ran = true
		}
	}
	return ran
}

// Failed는 검사를 실행했고 틀린 곳이 있는지 확인한다. 건너뛴 검사는 거짓이다.
func (r CheckReport) Failed(code CheckCode) bool {
	for _, check := range r.Checks {
		if check.Code == code && !check.Passed {
			return true
		}
	}
	return false
}

// Failures는 다시 인식해야 하는 실패이다. included와 excluded는 하나만 맞으면 된다.
// 내세와 외세가 섞인 영수증은 세율별 합계만 본다.
func (r CheckReport) Failures() []Check {
	totalMatched := r.Passed(CheckIncluded) || r.Passed(CheckExcluded)
	var failures []Check
	for _, check := range r.Checks {
		alternative := check.Code == CheckIncluded || check.Code == CheckExcluded
		byRate := check.Code == CheckRateTotal || check.Code == CheckKorea
		if check.Passed || alternative && totalMatched || r.TaxMode == TaxMixed && !byRate {
			continue
		}
		failures = append(failures, check)
	}
	return failures
}

// RetryNote는 다시 인식할 때 지시문에 붙이는 문장이다. 실패가 없으면 비어 있다.
func (r CheckReport) RetryNote(exponent int) string {
	var note strings.Builder
	for _, failure := range r.Failures() {
		note.WriteString(string(failure.Code))
		if failure.Path != "" {
			note.WriteString(" " + failure.Path)
		}
		difference := new(big.Int).Sub(big.NewInt(*failure.ActualMinor), big.NewInt(*failure.ExpectedMinor))
		fmt.Fprintf(&note, ": %s. 계산한 값 %s, 인쇄된 값 %s, 차이 %s\n", checkFormulas[failure.Code],
			formatMinor(big.NewInt(*failure.ExpectedMinor), exponent),
			formatMinor(big.NewInt(*failure.ActualMinor), exponent),
			formatMinor(difference, exponent))
	}
	return note.String()
}

func formatMinor(value *big.Int, exponent int) string {
	digits := new(big.Int).Abs(value).String()
	if exponent > 0 {
		digits = strings.Repeat("0", max(0, exponent+1-len(digits))) + digits
		digits = digits[:len(digits)-exponent] + "." + digits[len(digits)-exponent:]
	}
	if value.Sign() < 0 {
		return "-" + digits
	}
	return digits
}

// TaxOK는 인쇄된 세액이 대상 금액과 세율에 맞는지 확인한다.
// 세액은 세율마다 한 번만 정수로 만든다. 가게마다 버림, 올림, 반올림이 다르므로 모두 허용한다.
// included는 base가 세금을 포함한 금액인지를 뜻한다.
func TaxOK(base, tax, rate int64, included bool) bool {
	return taxMatches(ratInt(base), ratInt(tax), ratInt(rate), included)
}

func taxMatches(base, tax, rate *big.Rat, included bool) bool {
	if base.Sign() < 0 { // 환불 영수증
		base, tax = new(big.Rat).Neg(base), new(big.Rat).Neg(tax)
	}
	if rate.Sign() < 0 || !tax.IsInt() {
		return false
	}
	exact := exactTax(base, rate, included)
	return tax.Num().Cmp(floorRat(exact)) == 0 || tax.Num().Cmp(ceilRat(exact)) == 0 || tax.Num().Cmp(roundHalfUp(exact)) == 0
}

func exactTax(base, rate *big.Rat, included bool) *big.Rat {
	divisor := ratInt(100)
	if included {
		divisor.Add(divisor, rate)
	}
	exact := new(big.Rat).Mul(base, rate)
	return exact.Quo(exact, divisor)
}

// weighed는 100g당 가격이나 kg당 가격으로 파는 품목의 표기이다.
var weighed = regexp.MustCompile(`(?i)(?:100|１００)\s*[gｇ]|[kｋ]\s*[gｇ]|㎏`)

// amounts는 최소 단위로 바꾼 영수증 금액이다. 인쇄되지 않은 값은 nil이다.
type amounts struct {
	items         []itemAmounts
	taxes         []taxAmounts
	payments      []*big.Rat
	net           *big.Rat // 품목 금액의 합 - 품목 할인. 금액이 없는 품목이 있으면 nil
	discount      *big.Rat // 전체 할인
	tax           *big.Rat // 인쇄된 세액의 합
	subtotal      *big.Rat
	total         *big.Rat
	pointsUsed    *big.Rat
	serviceCharge *big.Rat // 한국 영수증의 봉사료 품목
	untaxedItems  *big.Rat // 세율 0 품목의 합
	taxed         bool     // 0보다 큰 세율이나 세액이 인쇄됨
}

type itemAmounts struct {
	quantity, unitPrice, amount *big.Rat
	weighed                     bool
}

type taxAmounts struct {
	rate, base, tax *big.Rat
	included        *bool
}

// amountReader는 처음 만난 형식 오류를 기억한다.
type amountReader struct {
	scale *big.Rat
	err   error
}

func (r *amountReader) number(number *json.Number) *big.Rat {
	if number == nil {
		return nil
	}
	value, err := parseNumber(*number)
	if err != nil {
		r.err = err
		return new(big.Rat)
	}
	return value
}

func (r *amountReader) minor(number *json.Number) *big.Rat {
	value := r.number(number)
	if value != nil {
		value.Mul(value, r.scale)
	}
	return value
}

func readAmounts(receipt ParsedReceipt, exponent int) (amounts, error) {
	scale, err := minorScale(exponent)
	if err != nil {
		return amounts{}, err
	}
	reader := amountReader{scale: scale}
	result := amounts{
		subtotal:      reader.minor(receipt.Subtotal),
		total:         reader.minor(receipt.Total),
		tax:           reader.minor(receipt.TaxTotal),
		pointsUsed:    reader.minor(receipt.PointsUsed),
		discount:      new(big.Rat),
		serviceCharge: new(big.Rat),
		untaxedItems:  new(big.Rat),
	}

	complete := len(receipt.Items) > 0
	net := new(big.Rat)
	for _, item := range receipt.Items {
		line := itemAmounts{
			quantity:  reader.number(item.Qty),
			unitPrice: reader.minor(item.UnitPrice),
			amount:    reader.minor(item.Amount),
		}
		line.weighed = line.quantity != nil && !line.quantity.IsInt() || weighed.MatchString(item.Raw)
		result.items = append(result.items, line)

		discount, rate := reader.minor(item.Discount), reader.number(item.Rate)
		result.taxed = result.taxed || rate != nil && rate.Sign() > 0
		if line.amount == nil {
			complete = false
			continue
		}
		paid := new(big.Rat).Set(line.amount)
		if discount != nil {
			paid.Sub(paid, discount)
		}
		net.Add(net, paid)
		if strings.Contains(item.Raw, "봉사료") {
			result.serviceCharge.Add(result.serviceCharge, paid)
		} else if rate != nil && rate.Sign() == 0 {
			result.untaxedItems.Add(result.untaxedItems, paid)
		}
	}
	if complete {
		result.net = net
	}
	for _, discount := range receipt.Discounts {
		result.discount.Add(result.discount, reader.minor(&discount.Amount))
	}

	taxSum := new(big.Rat)
	for _, tax := range receipt.Taxes {
		line := taxAmounts{
			rate:     reader.number(&tax.Rate),
			base:     reader.minor(tax.Base),
			tax:      reader.minor(tax.Tax),
			included: tax.BaseIncludesTax,
		}
		if line.tax == nil && line.rate.Sign() == 0 {
			line.tax = new(big.Rat)
		}
		if line.included == nil && receipt.isKorean() {
			line.included = new(bool) // 한국은 부가세를 뺀 공급가액을 인쇄한다
		}
		result.taxes = append(result.taxes, line)
		result.taxed = result.taxed || line.rate.Sign() > 0
		if line.tax == nil {
			taxSum = nil
		} else if taxSum != nil {
			taxSum.Add(taxSum, line.tax)
		}
	}
	if result.tax == nil && len(result.taxes) > 0 {
		result.tax = taxSum
	}
	result.taxed = result.taxed || result.tax != nil && result.tax.Sign() != 0
	for _, payment := range receipt.Payments {
		result.payments = append(result.payments, reader.minor(payment.Amount))
	}
	return result, reader.err
}

// RunChecks는 인쇄된 값으로 할 수 있는 계산 검사를 모두 실행한다. exponent는 통화의 소수 자리 수이다.
func RunChecks(receipt ParsedReceipt, exponent int) (CheckReport, error) {
	values, err := readAmounts(receipt, exponent)
	if err != nil {
		return CheckReport{}, err
	}
	report := CheckReport{TaxMode: receipt.TaxMode}

	report.checkItems(values, receipt.Kind)
	if values.net != nil && values.subtotal != nil {
		report.addEqual(CheckSubtotal, values.net, values.subtotal)
	}
	if values.net != nil && values.total != nil {
		included := new(big.Rat).Sub(values.net, values.discount)
		report.addEqual(CheckIncluded, included, values.total)
		if values.tax != nil {
			report.addEqual(CheckExcluded, new(big.Rat).Add(included, values.tax), values.total)
		}
	}
	report.TaxMode = decideTaxMode(receipt, values, report)

	report.checkRates(values)
	if receipt.isKorean() {
		report.checkByRate(CheckKorea, values)
	} else {
		report.checkByRate(CheckRateTotal, values)
	}
	report.checkPayments(receipt, values)
	return report, nil
}

func (r ParsedReceipt) isKorean() bool {
	if r.Currency == nil {
		return r.Lang == "ko"
	}
	return *r.Currency == "KRW"
}

func (r *CheckReport) add(code CheckCode, passed bool, expected, actual *big.Rat, path string) {
	expectedMinor, actualMinor := displayMinor(expected), displayMinor(actual)
	r.Checks = append(r.Checks, Check{
		Code: code, Passed: passed, ExpectedMinor: &expectedMinor, ActualMinor: &actualMinor, Path: path,
	})
}

// displayMinor는 결과에 표시할 값이다. 비교는 유리수로 끝냈으므로, 잘못 읽어 범위를 벗어난 값은 한도로 바꾼다.
func displayMinor(value *big.Rat) int64 {
	rounded := roundHalfUp(value)
	switch {
	case rounded.IsInt64():
		return rounded.Int64()
	case rounded.Sign() < 0:
		return math.MinInt64
	default:
		return math.MaxInt64
	}
}

func (r *CheckReport) addEqual(code CheckCode, expected, actual *big.Rat) {
	r.add(code, expected.Cmp(actual) == 0, expected, actual, "")
}

func (r *CheckReport) checkItems(values amounts, kind Kind) {
	ran := false
	for i, item := range values.items {
		if item.quantity == nil || item.unitPrice == nil || item.amount == nil {
			continue
		}
		expected, actual := new(big.Rat).Mul(item.quantity, item.unitPrice), item.amount
		if kind.reversed() {
			expected, actual = new(big.Rat).Abs(expected), new(big.Rat).Abs(actual)
		}
		difference := new(big.Rat).Sub(expected, actual)
		if difference.Abs(difference).Cmp(ratInt(1)) <= 0 {
			ran = true
		} else if !item.weighed {
			r.add(CheckItems, false, expected, actual, fmt.Sprintf("items[%d]", i))
		}
	}
	if ran && !r.Failed(CheckItems) {
		r.Checks = append(r.Checks, Check{Code: CheckItems, Passed: true})
	}
}

// decideTaxMode는 맞는 식으로 내세와 외세를 정한다. 식을 계산할 수 없으면 모델이 옮긴 값을 그대로 둔다.
func decideTaxMode(receipt ParsedReceipt, values amounts, report CheckReport) TaxMode {
	switch {
	case report.Passed(CheckIncluded):
		if receipt.TaxMode == TaxNone && !values.taxed {
			return TaxNone
		}
		return TaxIncluded
	case report.Passed(CheckExcluded):
		return TaxExcluded
	}

	var included, excluded bool
	for _, tax := range values.taxes {
		if tax.included != nil && tax.rate.Sign() > 0 {
			included = included || *tax.included
			excluded = excluded || !*tax.included
		}
	}
	if receipt.TaxMode == TaxMixed || included && excluded {
		return TaxMixed
	}
	if report.Failed(CheckIncluded) {
		return TaxUnknown
	}
	return receipt.TaxMode
}

// checkRates는 세율 0을 뺀 모든 세율의 세액을 확인한다.
func (r *CheckReport) checkRates(values amounts) {
	ran := false
	for i, tax := range values.taxes {
		if tax.rate.Sign() == 0 || tax.base == nil || tax.tax == nil {
			continue
		}
		included, known := r.baseIncludesTax(tax)
		passed := taxMatches(tax.base, tax.tax, tax.rate, included)
		if !known {
			passed = passed || taxMatches(tax.base, tax.tax, tax.rate, !included)
		}
		if passed {
			ran = true
		} else {
			r.add(CheckRates, false, exactTax(tax.base, tax.rate, included), tax.tax, fmt.Sprintf("taxes[%d]", i))
		}
	}
	if ran && !r.Failed(CheckRates) {
		r.Checks = append(r.Checks, Check{Code: CheckRates, Passed: true})
	}
}

// baseIncludesTax는 대상 금액에 세금이 들어 있는지와 그 값이 확실한지를 돌려준다.
func (r *CheckReport) baseIncludesTax(tax taxAmounts) (included, known bool) {
	if tax.included != nil {
		return *tax.included, true
	}
	return r.TaxMode != TaxExcluded, r.TaxMode == TaxIncluded || r.TaxMode == TaxExcluded
}

// checkByRate는 세율별 금액을 세금을 포함한 금액으로 더해 합계와 비교한다. 빠진 값이 있으면 건너뛴다.
// 비과세 금액이 세율표에 없으면 세율 0 품목의 합을 쓴다.
func (r *CheckReport) checkByRate(code CheckCode, values amounts) {
	if len(values.taxes) == 0 || values.total == nil {
		return
	}
	sum := new(big.Rat).Set(values.untaxedItems)
	for _, tax := range values.taxes {
		if tax.rate.Sign() == 0 {
			sum.SetInt64(0)
		}
	}
	for _, tax := range values.taxes {
		if tax.base == nil {
			return
		}
		sum.Add(sum, tax.base)
		if tax.rate.Sign() == 0 {
			continue
		}
		included, known := r.baseIncludesTax(tax)
		if !known || !included && tax.tax == nil {
			return
		}
		if !included {
			sum.Add(sum, tax.tax)
		}
	}
	if code == CheckKorea {
		sum.Add(sum, values.serviceCharge)
	}
	r.addEqual(code, sum, values.total)
}

// checkPayments는 결제 금액의 합을 확인한다.
// 스키마에 거스름돈 칸이 없으므로, 합계보다 많이 낸 금액이 현금보다 작으면 거스름돈으로 본다.
func (r *CheckReport) checkPayments(receipt ParsedReceipt, values amounts) {
	if len(values.payments) == 0 || values.total == nil {
		return
	}
	sum, cash := new(big.Rat), new(big.Rat)
	hasPoints := false
	for i, amount := range values.payments {
		if amount == nil {
			return
		}
		sum.Add(sum, amount)
		switch receipt.Payments[i].Method {
		case PaymentCash:
			cash.Add(cash, amount)
		case PaymentPoints:
			hasPoints = true
		}
	}
	if !hasPoints && values.pointsUsed != nil {
		sum.Add(sum, values.pointsUsed)
	}
	total := values.total
	if receipt.Kind.reversed() {
		sum, cash, total = sum.Abs(sum), cash.Abs(cash), new(big.Rat).Abs(total)
	}

	over := new(big.Rat).Sub(sum, total)
	change := over.Sign() > 0 && over.Cmp(cash) < 0
	// 한국은 현금을 받을 때 10원 미만을 받지 않는다.
	dropped := over.Sign() < 0 && receipt.isKorean() && cash.Sign() > 0 && over.Cmp(ratInt(-10)) > 0
	r.add(CheckPayments, over.Sign() == 0 || change || dropped, sum, total, "")
}

type DateIssue string

const (
	DateMissing     DateIssue = "missing"
	DateInvalid     DateIssue = "invalid"
	DateFuture      DateIssue = "future"
	DateOld         DateIssue = "old"
	DateOutsideTrip DateIssue = "outside_trip"
)

const (
	futureLimit   = 24 * time.Hour
	oldLimitDays  = 90
	tripSlackDays = 2
)

// DateContext의 CapturedAt이 비어 있으면 Now를 쓴다. 여행과 연결되지 않았으면 여행 기간을 비운다.
type DateContext struct {
	Now        time.Time
	CapturedAt time.Time
	Location   *time.Location // 가게의 시간대
	TripStart  string         // YYYY-MM-DD
	TripEnd    string
}

// CheckDate는 확인이 필요한 날짜인지 검사한다. 정상이면 비어 있다.
func CheckDate(issuedDate, issuedTime *string, context DateContext) ([]DateIssue, error) {
	if issuedDate == nil {
		return []DateIssue{DateMissing}, nil
	}
	location := context.Location
	if location == nil {
		return nil, fmt.Errorf("%w: 시간대", ErrInvalid)
	}
	day, err := time.Parse(time.DateOnly, *issuedDate)
	if err != nil {
		return []DateIssue{DateInvalid}, nil
	}
	// 시각을 모르면 그날의 시작으로 본다.
	issuedAt := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, location)
	if issuedTime != nil {
		clock, err := time.Parse("15:04", *issuedTime)
		if err != nil {
			return []DateIssue{DateInvalid}, nil
		}
		issuedAt = time.Date(day.Year(), day.Month(), day.Day(), clock.Hour(), clock.Minute(), 0, 0, location)
	}

	var issues []DateIssue
	if issuedAt.Sub(context.Now) > futureLimit {
		issues = append(issues, DateFuture)
	}
	captured := context.CapturedAt
	if captured.IsZero() {
		captured = context.Now
	}
	year, month, date := captured.In(location).Date()
	if day.AddDate(0, 0, oldLimitDays).Before(time.Date(year, month, date, 0, 0, 0, 0, time.UTC)) {
		issues = append(issues, DateOld)
	}
	if context.TripStart != "" || context.TripEnd != "" {
		start, startErr := time.Parse(time.DateOnly, context.TripStart)
		end, endErr := time.Parse(time.DateOnly, context.TripEnd)
		if startErr != nil || endErr != nil || end.Before(start) {
			return nil, fmt.Errorf("%w: 여행 기간", ErrInvalid)
		}
		if day.Before(start.AddDate(0, 0, -tripSlackDays)) || day.After(end.AddDate(0, 0, tripSlackDays)) {
			issues = append(issues, DateOutsideTrip)
		}
	}
	return issues, nil
}

func ratInt(value int64) *big.Rat {
	return new(big.Rat).SetInt64(value)
}

// floorRat은 음수도 작은 쪽으로 내린다. big.Int.Div는 나누는 수가 양수이면 내림과 같다.
func floorRat(value *big.Rat) *big.Int {
	return new(big.Int).Div(value.Num(), value.Denom())
}

func ceilRat(value *big.Rat) *big.Int {
	floor := floorRat(new(big.Rat).Neg(value))
	return floor.Neg(floor)
}

func roundHalfUp(value *big.Rat) *big.Int {
	return floorRat(new(big.Rat).Add(value, big.NewRat(1, 2)))
}
