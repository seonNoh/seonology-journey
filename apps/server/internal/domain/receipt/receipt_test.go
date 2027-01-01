package receipt

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"math/big"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func ptr[T any](value T) *T { return &value }

func num(value string) *json.Number { return ptr(json.Number(value)) }

func item(qty, unit, amount string) ParsedItem {
	return ParsedItem{Raw: "item", Qty: num(qty), UnitPrice: num(unit), Amount: num(amount)}
}

func taxLine(rate, base, tax string, included bool) ParsedTax {
	return ParsedTax{Rate: json.Number(rate), Base: num(base), Tax: num(tax), BaseIncludesTax: &included}
}

// jpReceipt는 모든 검사를 통과하는 내세 영수증이다.
func jpReceipt() ParsedReceipt {
	discounted := item("1", "500", "500")
	discounted.Discount = num("50")
	return ParsedReceipt{
		Lang: "ja", Kind: KindSale, Currency: ptr("JPY"), IssuedDate: ptr("2027-01-01"),
		Items:     []ParsedItem{item("2", "300", "600"), discounted},
		Discounts: []ParsedDiscount{{Raw: "クーポン", Amount: "70"}},
		Subtotal:  num("1050"), Total: num("980"), TaxMode: TaxUnknown,
		Taxes:    []ParsedTax{taxLine("8", "540", "40", true), taxLine("10", "440", "40", true)},
		Payments: []ParsedPayment{{Method: PaymentCash, Amount: num("1000")}},
	}
}

func krReceipt() ParsedReceipt {
	service := item("1", "1000", "1000")
	service.Raw = "봉사료"
	return ParsedReceipt{
		Lang: "ko", Kind: KindSale, Currency: ptr("KRW"),
		Items: []ParsedItem{item("1", "11000", "11000"), item("1", "3005", "3005"), service},
		Total: num("15005"), TaxTotal: num("1000"), TaxMode: TaxUnknown,
		Taxes: []ParsedTax{
			{Rate: "10", Base: num("10000"), Tax: num("1000")},
			{Rate: "0", Base: num("3005")},
		},
		Payments: []ParsedPayment{{Method: PaymentCash, Amount: num("15000")}},
	}
}

func run(t *testing.T, receipt ParsedReceipt, exponent int) CheckReport {
	t.Helper()
	report, err := RunChecks(receipt, exponent)
	if err != nil {
		t.Fatal(err)
	}
	return report
}

func failedCodes(checks []Check) []CheckCode {
	var codes []CheckCode
	for _, check := range checks {
		codes = append(codes, check.Code)
	}
	return codes
}

func TestVectors(t *testing.T) {
	data, err := os.ReadFile("../testdata/ledger.json")
	if err != nil {
		t.Fatal(err)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	type number struct {
		No string `json:"no"`
		OK bool   `json:"ok"`
	}
	var vectors struct {
		Tax []struct {
			Base     int64 `json:"base"`
			Tax      int64 `json:"tax"`
			Rate     int64 `json:"rate"`
			Included bool  `json:"included"`
			OK       bool  `json:"ok"`
		} `json:"tax"`
		JP []number `json:"jp_corporate_no"`
		KR []number `json:"kr_business_no"`
	}
	if err := decoder.Decode(&vectors); err != nil {
		t.Fatal(err)
	}
	if len(vectors.Tax) != 13 || len(vectors.JP) != 4 || len(vectors.KR) != 4 {
		t.Fatalf("예시 수 = %d, %d, %d", len(vectors.Tax), len(vectors.JP), len(vectors.KR))
	}
	for _, vector := range vectors.Tax {
		if got := TaxOK(vector.Base, vector.Tax, vector.Rate, vector.Included); got != vector.OK {
			t.Errorf("TaxOK(%+v) = %t", vector, got)
		}
		if got := TaxOK(-vector.Base, -vector.Tax, vector.Rate, vector.Included); got != vector.OK {
			t.Errorf("환불 TaxOK(%+v) = %t", vector, got)
		}
	}
	for _, vector := range vectors.JP {
		if VerifyJPCorporateNo(vector.No) != vector.OK || VerifyJPCorporateNo("T"+vector.No) != vector.OK {
			t.Errorf("일본 %s, 기대 %t", vector.No, vector.OK)
		}
	}
	for _, vector := range vectors.KR {
		if VerifyKRBusinessNo(vector.No) != vector.OK {
			t.Errorf("한국 %s, 기대 %t", vector.No, vector.OK)
		}
	}
}

func TestTaxOKEdges(t *testing.T) {
	if TaxOK(100, -10, 10, false) || TaxOK(100, 10, -10, false) {
		t.Error("부호가 다른 세액과 음수 세율은 틀린 값이다")
	}
	if !TaxOK(math.MaxInt64, math.MaxInt64/10, 10, false) {
		t.Error("큰 금액의 곱셈이 넘치면 안 된다")
	}
	if !taxMatches(ratInt(1000), ratInt(89), big.NewRat(71, 8), false) {
		t.Error("8.875% 세율")
	}
}

func TestChecksPass(t *testing.T) {
	report := run(t, jpReceipt(), 0)
	for _, code := range []CheckCode{CheckItems, CheckSubtotal, CheckIncluded, CheckRates, CheckRateTotal, CheckPayments} {
		if !report.Passed(code) {
			t.Errorf("일본 %s 실패", code)
		}
	}
	if report.TaxMode != TaxIncluded || len(report.Failures()) != 0 || report.RetryNote(0) != "" {
		t.Errorf("일본: %s, %v", report.TaxMode, failedCodes(report.Failures()))
	}
	if !report.Failed(CheckExcluded) || report.Passed(CheckKorea) || report.Failed(CheckKorea) {
		t.Error("내세 영수증은 외세 식이 틀리고 한국 식을 건너뛴다")
	}

	report = run(t, krReceipt(), 0)
	for _, code := range []CheckCode{CheckItems, CheckIncluded, CheckRates, CheckKorea, CheckPayments} {
		if !report.Passed(code) {
			t.Errorf("한국 %s 실패", code)
		}
	}
	if report.TaxMode != TaxIncluded || len(report.Failures()) != 0 || report.Failed(CheckRateTotal) {
		t.Errorf("한국: %s, %v", report.TaxMode, failedCodes(report.Failures()))
	}

	excluded := jpReceipt()
	excluded.Subtotal, excluded.Discounts, excluded.Total = nil, nil, num("1139")
	excluded.Taxes = []ParsedTax{taxLine("8", "800", "64", false), taxLine("10", "250", "25", false)}
	excluded.Payments = []ParsedPayment{{Method: PaymentCredit, Amount: num("1139")}}
	report = run(t, excluded, 0)
	if report.TaxMode != TaxExcluded || !report.Passed(CheckExcluded) || len(report.Failures()) != 0 {
		t.Errorf("외세: %s, %v", report.TaxMode, failedCodes(report.Failures()))
	}
}

func TestChecksFail(t *testing.T) {
	tests := []struct {
		name   string
		change func(*ParsedReceipt)
		want   []CheckCode
	}{
		{"items", func(r *ParsedReceipt) { r.Items[0].Qty = num("3") }, []CheckCode{CheckItems}},
		{"subtotal", func(r *ParsedReceipt) { r.Subtotal = num("1051") }, []CheckCode{CheckSubtotal}},
		{"합계", func(r *ParsedReceipt) { r.Total = num("981") }, []CheckCode{CheckIncluded, CheckExcluded, CheckRateTotal}},
		{"rates", func(r *ParsedReceipt) { r.Taxes[1].Tax = num("42") }, []CheckCode{CheckRates}},
		{"rate_total", func(r *ParsedReceipt) { r.Taxes[1].Base = num("445") }, []CheckCode{CheckRateTotal}},
		{"payments", func(r *ParsedReceipt) { r.Payments[0].Amount = num("979") }, []CheckCode{CheckPayments}},
		{"카드는 거스름돈이 없음", func(r *ParsedReceipt) { r.Payments[0].Method = PaymentCredit }, []CheckCode{CheckPayments}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			receipt := jpReceipt()
			test.change(&receipt)
			if got := failedCodes(run(t, receipt, 0).Failures()); !slices.Equal(got, test.want) {
				t.Fatalf("실패 %v, 기대 %v", got, test.want)
			}
		})
	}

	korea := krReceipt()
	korea.Taxes[0].Base = num("10004") // 세액은 맞고 합계만 다르다
	if got := failedCodes(run(t, korea, 0).Failures()); !slices.Equal(got, []CheckCode{CheckKorea}) {
		t.Errorf("korea: %v", got)
	}
}

func TestChecksSkipMissingValues(t *testing.T) {
	receipt := ParsedReceipt{Kind: KindSale, Currency: ptr("JPY"), Total: num("1200"), TaxMode: TaxNone, Handwritten: true,
		Items: []ParsedItem{{Raw: "お食事代"}}, Payments: []ParsedPayment{{Method: PaymentCredit, ForeignAmount: num("8.10")}},
		Taxes: []ParsedTax{{Rate: "10", Tax: num("109")}}}
	if report := run(t, receipt, 0); len(report.Checks) != 0 || report.TaxMode != TaxNone {
		t.Errorf("실행한 검사 %v, %s", failedCodes(report.Checks), report.TaxMode)
	}

	receipt = jpReceipt()
	receipt.Taxes, receipt.TaxMode = nil, TaxNone
	report := run(t, receipt, 0)
	if report.TaxMode != TaxNone || len(report.Failures()) != 0 || report.Passed(CheckRates) || report.Failed(CheckExcluded) {
		t.Errorf("세금이 없는 영수증: %s, %v", report.TaxMode, failedCodes(report.Checks))
	}

	receipt.TaxMode = TaxUnknown
	if report := run(t, receipt, 0); report.TaxMode != TaxIncluded {
		t.Errorf("included가 맞으면 내세: %s", report.TaxMode)
	}

	receipt = jpReceipt()
	receipt.Items[1].Amount = nil
	report = run(t, receipt, 0)
	for _, code := range []CheckCode{CheckSubtotal, CheckIncluded, CheckExcluded} {
		if report.Passed(code) || report.Failed(code) {
			t.Errorf("품목 금액을 모르면 %s를 건너뛴다", code)
		}
	}
}

func TestChecksOnePercentTax(t *testing.T) {
	for _, tax := range []string{"0", "1"} { // 88 × 1 ÷ 101 = 0.87
		receipt := ParsedReceipt{Kind: KindSale, Currency: ptr("JPY"), Items: []ParsedItem{item("1", "88", "88")},
			Total: num("88"), Taxes: []ParsedTax{taxLine("1", "88", tax, true)}}
		if report := run(t, receipt, 0); !report.Passed(CheckRates) || len(report.Failures()) != 0 {
			t.Errorf("1%% 세액 %s: %v", tax, failedCodes(report.Failures()))
		}
	}
}

func TestChecksItemRules(t *testing.T) {
	weighed := []ParsedItem{
		{Raw: "豚バラ", Qty: num("0.352"), UnitPrice: num("1980"), Amount: num("600")},
		{Raw: "豚バラ 100g当り", Qty: num("352"), UnitPrice: num("198"), Amount: num("697")},
		{Raw: "りんご １００ｇ", Qty: num("300"), UnitPrice: num("50"), Amount: num("150")},
	}
	if report := run(t, ParsedReceipt{Items: weighed}, 0); report.Failed(CheckItems) {
		t.Error("무게로 파는 품목은 검사하지 않는다")
	}
	for amount, want := range map[string]bool{"199": true, "201": true, "202": false} {
		if got := run(t, ParsedReceipt{Items: []ParsedItem{item("2", "100", amount)}}, 0).Passed(CheckItems); got != want {
			t.Errorf("2 × 100 = %s: %t", amount, got)
		}
	}

	report := run(t, ParsedReceipt{Items: []ParsedItem{item("1", "10", "10"), item("2", "10", "10"), item("3", "10", "10")}}, 0)
	if note := report.RetryNote(0); strings.Count(note, "\n") != 2 || !strings.Contains(note, "items[1]") || !strings.Contains(note, "items[2]") {
		t.Errorf("틀린 품목을 모두 알려야 한다: %q", note)
	}
}

func TestChecksMixedTax(t *testing.T) {
	receipt := ParsedReceipt{
		Kind: KindSale, Currency: ptr("JPY"), TaxMode: TaxUnknown,
		Items: []ParsedItem{item("1", "1000", "1000"), item("1", "540", "540")}, Subtotal: num("1541"), Total: num("1640"),
		Taxes: []ParsedTax{taxLine("10", "1000", "100", false), taxLine("8", "540", "40", true)},
	}
	report := run(t, receipt, 0)
	if report.TaxMode != TaxMixed || !report.Passed(CheckRateTotal) || len(report.Failures()) != 0 {
		t.Errorf("mixed: %s, %v", report.TaxMode, failedCodes(report.Failures()))
	}
	receipt.Total = num("1650")
	if got := failedCodes(run(t, receipt, 0).Failures()); !slices.Equal(got, []CheckCode{CheckRateTotal}) {
		t.Errorf("mixed는 rate_total만 본다: %v", got)
	}

	receipt.Taxes = nil
	if report := run(t, receipt, 0); report.TaxMode != TaxUnknown {
		t.Errorf("근거가 없으면 unknown: %s", report.TaxMode)
	}
}

func TestChecksUntaxedItems(t *testing.T) {
	room, lodgingTax := item("1", "11000", "11000"), item("1", "200", "200")
	room.Rate, lodgingTax.Rate = num("10"), num("0")
	receipt := ParsedReceipt{
		Kind: KindSale, Currency: ptr("JPY"), Items: []ParsedItem{room, lodgingTax}, Total: num("11200"),
		Taxes: []ParsedTax{taxLine("10", "11000", "1000", true)},
	}
	if report := run(t, receipt, 0); !report.Passed(CheckRateTotal) || len(report.Failures()) != 0 {
		t.Errorf("숙박세 품목: %v", failedCodes(report.Failures()))
	}
	receipt.Taxes = append(receipt.Taxes, ParsedTax{Rate: "0", Base: num("200")})
	if report := run(t, receipt, 0); !report.Passed(CheckRateTotal) {
		t.Error("비과세 줄이 있으면 품목을 다시 더하지 않는다")
	}
}

func TestChecksPayments(t *testing.T) {
	pay := func(method PaymentMethod, amount string) ParsedPayment {
		return ParsedPayment{Method: method, Amount: num(amount)}
	}
	tests := []struct {
		name            string
		currency, total string
		points          *json.Number
		payments        []ParsedPayment
		want            bool
	}{
		{"거스름돈", "JPY", "980", nil, []ParsedPayment{pay(PaymentCash, "10000")}, true},
		{"현금보다 많은 초과분", "JPY", "980", nil, []ParsedPayment{pay(PaymentCredit, "980"), pay(PaymentCash, "10")}, false},
		{"카드와 현금", "JPY", "980", nil, []ParsedPayment{pay(PaymentCredit, "500"), pay(PaymentCash, "500")}, true},
		{"포인트 칸만 인쇄", "JPY", "980", num("80"), []ParsedPayment{pay(PaymentCredit, "900")}, true},
		{"포인트를 결제로도 인쇄", "JPY", "980", num("80"), []ParsedPayment{pay(PaymentCredit, "900"), pay(PaymentPoints, "80")}, true},
		{"일본 현금 5엔 부족", "JPY", "985", nil, []ParsedPayment{pay(PaymentCash, "980")}, false},
		{"한국 현금 9원 절사", "KRW", "12349", nil, []ParsedPayment{pay(PaymentCash, "12340")}, true},
		{"한국 현금 10원 부족", "KRW", "12350", nil, []ParsedPayment{pay(PaymentCash, "12340")}, false},
		{"한국 카드 5원 부족", "KRW", "12345", nil, []ParsedPayment{pay(PaymentCredit, "12340")}, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			report := run(t, ParsedReceipt{Currency: &test.currency, Total: num(test.total), PointsUsed: test.points, Payments: test.payments}, 0)
			if report.Passed(CheckPayments) != test.want || report.Failed(CheckPayments) == test.want {
				t.Fatalf("통과 %t, 기대 %t", report.Passed(CheckPayments), test.want)
			}
		})
	}
}

func TestChecksRefundSigns(t *testing.T) {
	positive := ParsedReceipt{
		Kind: KindRefund, Currency: ptr("JPY"), Items: []ParsedItem{item("1", "1100", "1100")}, Total: num("1100"),
		Taxes: []ParsedTax{taxLine("10", "1100", "100", true)}, Payments: []ParsedPayment{{Method: PaymentCredit, Amount: num("1100")}},
	}
	negative := positive
	negative.Items, negative.Total = []ParsedItem{item("1", "1100", "-1100")}, num("-1100")
	negative.Taxes = []ParsedTax{taxLine("10", "-1100", "-100", true)}
	for name, receipt := range map[string]ParsedReceipt{"양수 인쇄": positive, "음수 인쇄": negative} {
		if report := run(t, receipt, 0); report.TaxMode != TaxIncluded || len(report.Failures()) != 0 {
			t.Errorf("%s: %s, %v", name, report.TaxMode, failedCodes(report.Failures()))
		}
	}
	negative.Kind = KindSale
	if !run(t, negative, 0).Failed(CheckItems) {
		t.Error("판매 영수증의 부호가 다르면 실패이다")
	}
}

func TestRetryNote(t *testing.T) {
	receipt := jpReceipt()
	receipt.Items[0].Qty = num("3")
	want := "items items[0]: 수량 × 단가 = 금액. 계산한 값 900, 인쇄된 값 600, 차이 -300\n"
	if got := run(t, receipt, 0).RetryNote(0); got != want {
		t.Errorf("%q, 기대 %q", got, want)
	}

	dollars := ParsedReceipt{Currency: ptr("USD"), Items: []ParsedItem{item("1", "12.50", "12.50")}, Subtotal: num("12.55")}
	want = "subtotal: 품목 금액의 합 - 품목 할인 = 소계. 계산한 값 12.50, 인쇄된 값 12.55, 차이 0.05\n"
	if got := run(t, dollars, 2).RetryNote(2); got != want {
		t.Errorf("%q, 기대 %q", got, want)
	}

	encoded, err := json.Marshal(run(t, dollars, 2).Checks[1])
	if err != nil || string(encoded) != `{"code":"subtotal","passed":false,"expected_minor":1250,"actual_minor":1255}` {
		t.Errorf("%s, %v", encoded, err)
	}
}

func TestChecksRejectBadNumbers(t *testing.T) {
	for _, value := range []string{"1e9", "1e999999999", "", "12a", "1234567890123456", "0.12345678901", "+1", "1/2"} {
		if _, err := RunChecks(ParsedReceipt{Total: num(value)}, 0); !errors.Is(err, ErrInvalid) {
			t.Errorf("합계 %q = %v", value, err)
		}
		if _, err := RunChecks(ParsedReceipt{Items: []ParsedItem{{Rate: num(value)}}}, 0); !errors.Is(err, ErrInvalid) {
			t.Errorf("품목 세율 %q = %v", value, err)
		}
	}
	if _, err := RunChecks(jpReceipt(), 4); !errors.Is(err, ErrInvalid) {
		t.Errorf("소수 자리 4 = %v", err)
	}
	huge := "999999999999999"
	report := run(t, ParsedReceipt{Items: []ParsedItem{item(huge, huge, "1")}}, 0)
	if !report.Failed(CheckItems) || *report.Checks[0].ExpectedMinor != math.MaxInt64 {
		t.Errorf("범위를 벗어난 곱: %+v", report.Checks)
	}
}

func TestMinorUnits(t *testing.T) {
	for _, test := range []struct {
		value    string
		exponent int
		want     int64
		ok       bool
	}{
		{"1234", 0, 1234, true}, {"1234.00", 0, 1234, true}, {"12.34", 2, 1234, true}, {"-0.05", 2, -5, true},
		{"12.345", 2, 0, false}, {"0.5", 0, 0, false},
	} {
		got, err := MinorUnits(json.Number(test.value), test.exponent)
		if got != test.want || (err == nil) != test.ok {
			t.Errorf("MinorUnits(%s, %d) = %d, %v", test.value, test.exponent, got, err)
		}
	}
}

// 구조체의 칸이 모델에 보내는 스키마의 필수 칸과 같은지 확인한다.
func TestTypesMatchSchema(t *testing.T) {
	data, err := os.ReadFile("../../application/receipts/prompt/schema.json")
	if err != nil {
		t.Fatal(err)
	}
	type schema struct {
		Required   []string                   `json:"required"`
		Properties map[string]json.RawMessage `json:"properties"`
		Items      json.RawMessage            `json:"items"`
	}
	parse := func(raw json.RawMessage) schema {
		t.Helper()
		var parsed schema
		if err := json.Unmarshal(raw, &parsed); err != nil {
			t.Fatal(err)
		}
		return parsed
	}
	compare := func(object schema, value any) {
		t.Helper()
		var fields []string
		kind := reflect.TypeOf(value)
		for i := range kind.NumField() {
			fields = append(fields, kind.Field(i).Tag.Get("json"))
		}
		if !slices.Equal(fields, object.Required) || len(object.Properties) != len(fields) {
			t.Errorf("%s: %v, 스키마 %v", kind.Name(), fields, object.Required)
		}
	}
	document := parse(data)
	receipt := parse(parse(document.Properties["receipts"]).Items)
	compare(document, ParsedDocument{})
	compare(receipt, ParsedReceipt{})
	compare(parse(parse(receipt.Properties["items"]).Items), ParsedItem{})
	compare(parse(parse(receipt.Properties["discounts"]).Items), ParsedDiscount{})
	compare(parse(parse(receipt.Properties["taxes"]).Items), ParsedTax{})
	compare(parse(parse(receipt.Properties["payments"]).Items), ParsedPayment{})
}

func TestDecodeDocument(t *testing.T) {
	valid := `{"doc_type":"receipt","receipts":[{"pages":[1],"lang":"ja","kind":"sale","total":12.340,"tax_mode":"none",
		"payments":[{"method":"credit","last4":"**** **** **** 1234"},{"method":"cash","last4":"12"}]}]}`
	document, err := DecodeDocument([]byte(valid))
	if err != nil {
		t.Fatal(err)
	}
	receipt := document.Receipts[0]
	if receipt.Total.String() != "12.340" || *receipt.Payments[0].Last4 != "1234" || receipt.Payments[1].Last4 != nil {
		t.Errorf("합계 %s, 카드 %v", receipt.Total, receipt.Payments)
	}
	full, err := DecodeDocument([]byte(strings.Replace(valid, "**** **** **** 1234", "4111-1111-1111-1234", 1)))
	if err != nil || *full.Receipts[0].Payments[0].Last4 != "1234" {
		t.Errorf("전체 카드 번호를 남기면 안 된다: %v", err)
	}
	for name, invalid := range map[string]string{
		"잘린 응답":   valid[:len(valid)-3],
		"뒤에 붙은 값": valid + "{}",
		"모르는 칸":   strings.Replace(valid, `"lang"`, `"confidence":1,"lang"`, 1),
		"문서 종류":   strings.Replace(valid, `"receipt"`, `"memo"`, 1),
		"거래 종류":   strings.Replace(valid, `"sale"`, `"gift"`, 1),
		"세금 방식":   strings.Replace(valid, `"none"`, `"both"`, 1),
		"결제 수단":   strings.Replace(valid, `"cash"`, `"check"`, 1),
	} {
		if _, err := DecodeDocument([]byte(invalid)); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s = %v", name, err)
		}
	}
}

func TestLogsHideReceipt(t *testing.T) {
	var out bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&out, nil))
	receipt := ParsedReceipt{Merchant: ptr("SECRET"), Items: []ParsedItem{{Raw: "SECRET"}}}
	for _, value := range []any{
		ParsedDocument{Receipts: []ParsedReceipt{receipt}}, receipt, receipt.Items[0], ParsedDiscount{Raw: "SECRET"},
		ParsedTax{Rate: "SECRET"}, ParsedPayment{Brand: ptr("SECRET")},
	} {
		logger.Info("parsed", "value", value)
	}
	if text := out.String(); strings.Contains(text, "SECRET") || strings.Count(text, `"***"`) != 6 {
		t.Fatalf("로그 = %s", text)
	}
}

func TestNormalizeRegNo(t *testing.T) {
	for _, test := range []struct{ in, want, country string }{
		{"T8700110005901", "T8700110005901", "JP"},
		{"登録番号 Ｔ８７００-１１０００-５９０１", "T8700110005901", "JP"},
		{"t 8700110005901", "T8700110005901", "JP"},
		{"8700110005901", "T8700110005901", "JP"},
		{"124-81-00998", "1248100998", "KR"},
		{"124 81 00998", "1248100998", "KR"},
		{"T870011000590", "T870011000590", ""},
		{"T87001100059012", "T87001100059012", ""},
		{"", "", ""},
	} {
		if got, country := NormalizeRegNo(test.in); got != test.want || country != test.country {
			t.Errorf("NormalizeRegNo(%q) = %q, %q", test.in, got, country)
		}
	}
}

func TestCheckDate(t *testing.T) {
	tokyo := time.FixedZone("JST", 9*60*60)
	now := time.Date(2027, 4, 10, 12, 0, 0, 0, tokyo)
	tests := []struct {
		name       string
		date, time *string
		context    DateContext
		want       []DateIssue
	}{
		{"오늘", ptr("2027-04-10"), ptr("11:59"), DateContext{}, nil},
		{"날짜 없음", nil, nil, DateContext{}, []DateIssue{DateMissing}},
		{"없는 날짜", ptr("2027-02-30"), nil, DateContext{}, []DateIssue{DateInvalid}},
		{"없는 시각", ptr("2027-04-10"), ptr("25:00"), DateContext{}, []DateIssue{DateInvalid}},
		{"정확히 24시간 뒤", ptr("2027-04-11"), ptr("12:00"), DateContext{}, nil},
		{"24시간 1분 뒤", ptr("2027-04-11"), ptr("12:01"), DateContext{}, []DateIssue{DateFuture}},
		{"90일 전", ptr("2027-01-10"), nil, DateContext{}, nil},
		{"91일 전", ptr("2027-01-09"), nil, DateContext{}, []DateIssue{DateOld}},
		{"촬영한 날 기준", ptr("2027-01-09"), nil, DateContext{CapturedAt: now.AddDate(0, 0, -30)}, nil},
		{"여행 이틀 전", ptr("2027-04-03"), nil, DateContext{TripStart: "2027-04-05", TripEnd: "2027-04-07"}, nil},
		{"여행 사흘 전", ptr("2027-04-02"), nil, DateContext{TripStart: "2027-04-05", TripEnd: "2027-04-07"}, []DateIssue{DateOutsideTrip}},
		{"여행 이틀 뒤", ptr("2027-04-09"), nil, DateContext{TripStart: "2027-04-05", TripEnd: "2027-04-07"}, nil},
		{"여행 사흘 뒤", ptr("2027-04-10"), nil, DateContext{TripStart: "2027-04-05", TripEnd: "2027-04-07"}, []DateIssue{DateOutsideTrip}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			test.context.Now, test.context.Location = now, tokyo
			got, err := CheckDate(test.date, test.time, test.context)
			if err != nil || !slices.Equal(got, test.want) {
				t.Fatalf("%v, %v, 기대 %v", got, err, test.want)
			}
		})
	}
	for name, context := range map[string]DateContext{
		"시간대 없음":     {Now: now},
		"끝이 빠른 여행":   {Now: now, Location: tokyo, TripStart: "2027-04-07", TripEnd: "2027-04-05"},
		"끝 날짜 없는 여행": {Now: now, Location: tokyo, TripStart: "2027-04-07"},
	} {
		if _, err := CheckDate(ptr("2027-04-10"), nil, context); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s = %v", name, err)
		}
	}
}

func TestDHashDistance(t *testing.T) {
	for _, test := range []struct {
		a, b uint64
		want int
	}{{0, 0, 0}, {0, math.MaxUint64, 64}, {0b1011, 0b0010, 2}} {
		if got := DHashDistance(test.a, test.b); got != test.want {
			t.Errorf("DHashDistance(%x, %x) = %d", test.a, test.b, got)
		}
	}
}

func TestCompareReceipts(t *testing.T) {
	base := func() (Fingerprint, Fingerprint) {
		a := Fingerprint{
			ScanID: "1", Kind: KindSale, SHA256: []string{"aa"}, DHash: []uint64{0}, ApprovalNo: "100", ReceiptNo: "7",
			RegNo: "T8700110005901", Merchant: "ローソン", IssuedOn: "2027-01-01", Minute: ptr(600), TotalMinor: ptr(int64(980)), Currency: "JPY",
		}
		b := a
		b.ScanID, b.SHA256, b.DHash, b.ApprovalNo, b.ReceiptNo = "2", []string{"bb"}, []uint64{math.MaxUint64}, "200", "8"
		b.Minute = ptr(700)
		return a, b
	}
	tests := []struct {
		name   string
		change func(a, b *Fingerprint)
		want   Duplicate
	}{
		{"다른 영수증", func(_, _ *Fingerprint) {}, NotDuplicate},
		{"같은 파일", func(_, b *Fingerprint) { b.SHA256 = []string{"cc", "aa"} }, DuplicateFile},
		{"승인 번호와 금액", func(_, b *Fingerprint) { b.ApprovalNo, b.IssuedOn = "100", "2027-01-02" }, DuplicateNumber},
		{"승인 번호만 같음", func(_, b *Fingerprint) { b.ApprovalNo, b.TotalMinor = "100", ptr(int64(1)) }, NotDuplicate},
		{"통화가 다름", func(_, b *Fingerprint) { b.ApprovalNo, b.Currency = "100", "KRW" }, NotDuplicate},
		{"영수증 번호, 가게, 날짜", func(_, b *Fingerprint) { b.ReceiptNo, b.TotalMinor = "7", nil }, DuplicateNumber},
		{"영수증 번호와 다른 날짜", func(_, b *Fingerprint) { b.ReceiptNo, b.IssuedOn = "7", "2027-01-02" }, NotDuplicate},
		{"2분 차이", func(_, b *Fingerprint) { b.Minute = ptr(602) }, DuplicateRecord},
		{"3분 차이", func(_, b *Fingerprint) { b.Minute = ptr(603) }, NotDuplicate},
		{"등록번호만 같은 가게", func(_, b *Fingerprint) { b.Merchant, b.Minute = "lawson", ptr(598) }, DuplicateRecord},
		{"시각을 모름", func(_, b *Fingerprint) { b.Minute = nil }, NotDuplicate},
		{"이미지 차이 6", func(_, b *Fingerprint) { b.DHash = []uint64{0b111111} }, DuplicateImage},
		{"이미지 차이 7", func(_, b *Fingerprint) { b.DHash = []uint64{0b1111111} }, NotDuplicate},
		{"이미지는 같고 합계가 다름", func(_, b *Fingerprint) { b.DHash, b.TotalMinor = []uint64{0}, ptr(int64(1)) }, NotDuplicate},
		{"원래 거래의 승인 번호가 있는 환불", func(_, b *Fingerprint) { b.ApprovalNo, b.Kind = "100", KindRefund }, NotDuplicate},
		{"한 장에 찍힌 두 영수증", func(a, b *Fingerprint) { *b = *a }, NotDuplicate},
		{"빈 값끼리는 다름", func(a, b *Fingerprint) { *a, *b = Fingerprint{}, Fingerprint{} }, NotDuplicate},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			a, b := base()
			test.change(&a, &b)
			if got, reverse := CompareReceipts(a, b), CompareReceipts(b, a); got != test.want || reverse != test.want {
				t.Fatalf("%q, 반대로 %q, 기대 %q", got, reverse, test.want)
			}
		})
	}
	if !DuplicateFile.Certain() || !DuplicateNumber.Certain() || DuplicateRecord.Certain() || DuplicateImage.Certain() {
		t.Error("파일과 번호가 같을 때만 바로 중복으로 저장한다")
	}
}

func TestAutoConfirmEnabled(t *testing.T) {
	for _, test := range []struct {
		reviewed, trial, recent int
		want                    bool
	}{{99, 0, 0, false}, {100, 0, 0, true}, {100, 1, 1, true}, {100, 2, 2, false}, {400, 1, 1, true}, {400, 0, 2, false}} {
		if got := AutoConfirmEnabled(test.reviewed, test.trial, test.recent); got != test.want {
			t.Errorf("%+v = %t", test, got)
		}
	}
}

func TestShouldAutoConfirm(t *testing.T) {
	total := func(receipt *ParsedReceipt, currency, value string) {
		*receipt = ParsedReceipt{Kind: KindSale, Currency: &currency, Total: num(value), Items: []ParsedItem{item("1", value, value)}}
	}
	tests := []struct {
		name   string
		change func(*AutoConfirmInput)
		want   bool
	}{
		{"모두 만족", func(*AutoConfirmInput) {}, true},
		{"꺼짐", func(in *AutoConfirmInput) { in.Enabled = false }, false},
		{"합계 불일치", func(in *AutoConfirmInput) { in.Receipt.Total = num("981") }, false},
		{"품목 없음", func(in *AutoConfirmInput) { in.Receipt.Items = nil }, false},
		{"세액 불일치", func(in *AutoConfirmInput) { in.Receipt.Taxes[0].Tax = num("45") }, false},
		{"날짜 이상", func(in *AutoConfirmInput) { in.DateIssues = []DateIssue{DateFuture} }, false},
		{"중복 의심", func(in *AutoConfirmInput) { in.Duplicate = DuplicateImage }, false},
		{"합계가 흐림", func(in *AutoConfirmInput) { in.Receipt.Unsure = []string{"total"} }, false},
		{"날짜가 흐림", func(in *AutoConfirmInput) { in.Receipt.Unsure = []string{"receipts[0].issued_date"} }, false},
		{"통화가 흐림", func(in *AutoConfirmInput) { in.Receipt.Unsure = []string{" currency "} }, false},
		{"다른 칸이 흐림", func(in *AutoConfirmInput) { in.Receipt.Unsure = []string{"subtotal", "tax_total", "items[0].raw"} }, true},
		{"손글씨", func(in *AutoConfirmInput) { in.Receipt.Handwritten = true }, false},
		{"잘림", func(in *AutoConfirmInput) { in.Receipt.CutOff = true }, false},
		{"30,000엔", func(in *AutoConfirmInput) { total(&in.Receipt, "JPY", "30000") }, true},
		{"30,001엔", func(in *AutoConfirmInput) { total(&in.Receipt, "JPY", "30001") }, false},
		{"300,000원", func(in *AutoConfirmInput) { total(&in.Receipt, "KRW", "300000") }, true},
		{"300,001원", func(in *AutoConfirmInput) { total(&in.Receipt, "KRW", "300001") }, false},
		{"달러", func(in *AutoConfirmInput) { total(&in.Receipt, "USD", "1") }, false},
		{"0엔", func(in *AutoConfirmInput) { total(&in.Receipt, "JPY", "0") }, false},
		{"통화를 모름", func(in *AutoConfirmInput) { in.Receipt.Currency = nil }, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			in := AutoConfirmInput{Enabled: true, Receipt: jpReceipt()}
			test.change(&in)
			in.Report = run(t, in.Receipt, 0)
			if got := ShouldAutoConfirm(in); got != test.want {
				t.Fatalf("%t, 기대 %t", got, test.want)
			}
		})
	}
}
