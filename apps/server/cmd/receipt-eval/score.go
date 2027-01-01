package main

import (
	"encoding/json"
	"math/big"
	"slices"
	"strconv"
	"time"

	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/receipt"
)

var (
	merchantSimilarity = big.NewRat(9, 10)
	itemSimilarity     = big.NewRat(8, 10)
)

// 틀린 유형. 인식 실패는 receipt_scans.failure_code의 값을 그대로 쓴다.
const (
	wrongTotal      = "total"
	wrongCurrency   = "currency"
	wrongDate       = "issued_date"
	wrongYear       = "issued_date_year" // 월과 일은 맞음
	wrongMerchant   = "merchant"
	wrongRegNo      = "reg_no"
	wrongItemName   = "item_name"   // 금액은 맞고 이름이 다름
	wrongItemAmount = "item_amount" // 이름은 맞고 금액이 다름
	wrongItemLost   = "item_missing"
	wrongItemExtra  = "item_extra"
	wrongCount      = "receipt_count" // 한 장을 여러 장으로 읽음
	wrongChecks     = "checks"        // 계산 검사 실패
)

// score는 표본 하나의 채점 결과이다. nil인 칸은 채점하지 않았다.
type score struct {
	ID            string   `json:"id"`
	Dataset       string   `json:"dataset"`
	Failure       string   `json:"failure,omitempty"`
	Total         bool     `json:"total_ok"`
	Currency      bool     `json:"currency_ok"`
	Date          *bool    `json:"date_ok"`
	DateExclusion string   `json:"date_exclusion,omitempty"`
	Merchant      *bool    `json:"merchant_ok"`
	RegNo         *bool    `json:"reg_no_ok"`
	Items         matches  `json:"items"`        // 이름 유사도와 금액
	ItemAmounts   matches  `json:"item_amounts"` // 금액만
	SkippedItems  int      `json:"skipped_items"`
	AutoConfirmed *bool    `json:"auto_confirmed"`
	ElapsedMS     int64    `json:"elapsed_ms"`
	Calls         int      `json:"calls"`
	UnpricedCalls int      `json:"unpriced_calls"`
	CostUSD       string   `json:"cost_usd"`
	Errors        []string `json:"errors"`
	// Details는 공개 자료에만 넣는다. 직접 찍은 영수증의 내용은 결과 파일에 남기지 않는다.
	Details []detail `json:"details,omitempty"`
}

type detail struct {
	Type     string `json:"type"`
	Expected string `json:"expected"`
	Actual   string `json:"actual"`
}

// correct는 합계, 통화, 날짜가 모두 맞는지 확인한다. 날짜를 채점하지 않는 표본은 합계와 통화만 본다.
func (s score) correct() bool { return s.Total && s.Currency && (s.Date == nil || *s.Date) }

func (s *score) wrong(kind, expected, actual string) {
	if !slices.Contains(s.Errors, kind) {
		s.Errors = append(s.Errors, kind)
	}
	if s.Dataset != datasetCustom {
		s.Details = append(s.Details, detail{kind, expected, actual})
	}
}

// matches는 품목의 맞은 수, 잘못 읽은 수, 빠뜨린 수이다.
type matches struct {
	Matched int `json:"matched"`
	Extra   int `json:"extra"`
	Missing int `json:"missing"`
}

func (m *matches) add(other matches) {
	m.Matched += other.Matched
	m.Extra += other.Extra
	m.Missing += other.Missing
}

// newScore는 첫 영수증만 채점한다. 표본은 모두 사진마다 영수증이 한 장이다.
func newScore(item sample, result outcome) score {
	scored := score{ID: item.ID, Dataset: item.Dataset, Failure: result.failure, DateExclusion: item.dateExclusion(),
		ElapsedMS: result.elapsed.Milliseconds(), Calls: len(result.usage.Calls), CostUSD: result.usage.CostUSD, Errors: []string{}}
	for _, call := range result.usage.Calls {
		if call.CostUSD == "" {
			scored.UnpricedCalls++
		}
	}
	var parsed receipt.ParsedReceipt
	if result.failure != "" {
		scored.wrong(result.failure, "", "")
	} else {
		parsed = result.document.Receipts[0]
		if count := len(result.document.Receipts); count > 1 {
			scored.wrong(wrongCount, "1", strconv.Itoa(count))
		}
	}
	// 인식에 실패하면 칸마다 오류로 세지 않고 실패 하나로 센다.
	wrong := scored.wrong
	if result.failure != "" {
		wrong = func(string, string, string) {}
	}

	total := minorOf(parsed.Total, item.exponent)
	if scored.Total = total != nil && *total == item.total; !scored.Total {
		wrong(wrongTotal, item.Truth.Total.String(), numberText(parsed.Total))
	}
	if scored.Currency = text(parsed.Currency) == *item.Truth.Currency; !scored.Currency {
		wrong(wrongCurrency, *item.Truth.Currency, text(parsed.Currency))
	}
	if scored.DateExclusion == "" {
		expected, actual := *item.Truth.IssuedDate, text(parsed.IssuedDate)
		ok := expected == actual
		scored.Date = &ok
		if !ok {
			kind := wrongDate
			if len(actual) == len(expected) && actual[4:] == expected[4:] {
				kind = wrongYear
			}
			wrong(kind, expected, actual)
		}
	}
	if item.Truth.Merchant != nil {
		ok := sameMerchant(*item.Truth.Merchant, parsed)
		scored.Merchant = &ok
		if !ok {
			wrong(wrongMerchant, *item.Truth.Merchant, text(parsed.Merchant)+" / "+text(parsed.Branch))
		}
	}
	if item.Truth.RegNo != nil {
		expected, _ := receipt.NormalizeRegNo(*item.Truth.RegNo)
		actual, _ := receipt.NormalizeRegNo(text(parsed.RegNo))
		ok := expected == actual
		scored.RegNo = &ok
		if !ok {
			wrong(wrongRegNo, expected, actual)
		}
	}
	scored.scoreItems(item, parsed, wrong)
	if result.failure == "" {
		report, err := receipt.RunChecks(parsed, parsedExponent(parsed, item.exponent))
		if err != nil || len(report.Failures()) > 0 {
			for _, failure := range report.Failures() {
				wrong(wrongChecks, string(failure.Code), failure.Path)
			}
			if err != nil {
				wrong(wrongChecks, "", "숫자 형식")
			}
		}
		if scored.Date != nil {
			auto := err == nil && autoConfirmed(item, parsed, report)
			scored.AutoConfirmed = &auto
		}
	} else if scored.Date != nil {
		scored.AutoConfirmed = new(bool)
	}
	return scored
}

// autoConfirmed는 영수증을 받은 날에 찍었다고 보고 운영의 자동 확정 조건을 판정한다. 처음 100장의 조건은 통과한 것으로 본다.
func autoConfirmed(item sample, parsed receipt.ParsedReceipt, report receipt.CheckReport) bool {
	location := time.FixedZone("UTC+9", 9*60*60) // 일본과 한국
	day, err := time.ParseInLocation(time.DateOnly, *item.Truth.IssuedDate, location)
	if err != nil {
		return false
	}
	issues, err := receipt.CheckDate(parsed.IssuedDate, parsed.IssuedTime, receipt.DateContext{Now: day.Add(24*time.Hour - time.Second), Location: location})
	return err == nil && receipt.ShouldAutoConfirm(receipt.AutoConfirmInput{Enabled: true, Receipt: parsed, Report: report, DateIssues: issues})
}

// sameMerchant는 정답에 지점명이 붙어 있을 수도 있으므로 가게 이름만, 그리고 지점명을 붙인 이름을 모두 비교한다.
func sameMerchant(expected string, parsed receipt.ParsedReceipt) bool {
	if parsed.Merchant == nil {
		return false
	}
	names := []string{*parsed.Merchant}
	if parsed.Branch != nil {
		names = append(names, *parsed.Merchant+" "+*parsed.Branch)
	}
	return slices.ContainsFunc(names, func(name string) bool {
		return money.NormalizeMerchant(name) == money.NormalizeMerchant(expected) || money.Similarity(name, expected).Cmp(merchantSimilarity) >= 0
	})
}

type line struct {
	raw   string
	minor *int64
}

// scoreItems는 금액을 모르는 정답 품목과 할인 줄을 채점하지 않는다. 응답 스키마는 할인을 품목이 아니라 할인 칸에 넣는다.
func (s *score) scoreItems(item sample, parsed receipt.ParsedReceipt, wrong func(kind, expected, actual string)) {
	var expected, skipped, actual []line
	for _, label := range item.Truth.Items {
		if label.minor == nil || *label.minor < 0 && item.total > 0 {
			skipped = append(skipped, line{label.Raw, label.minor})
		} else {
			expected = append(expected, line{label.Raw, label.minor})
		}
	}
	for _, read := range parsed.Items {
		actual = append(actual, line{read.Raw, minorOf(read.Amount, item.exponent)})
	}
	s.SkippedItems = len(skipped)

	named := func(a, b line) bool { return money.Similarity(a.raw, b.raw).Cmp(itemSimilarity) >= 0 }
	priced := func(a, b line) bool { return a.minor != nil && b.minor != nil && *a.minor == *b.minor }
	matched, lost, extra := pair(expected, actual, func(a, b line) bool { return priced(a, b) && named(a, b) })
	// 채점하지 않는 정답을 옮긴 줄은 잘못 읽은 품목이 아니다.
	_, _, extra = pair(skipped, extra, named)
	s.Items = matches{Matched: matched, Extra: len(extra), Missing: len(lost)}
	samePrice, lostPrice, extraPrice := pair(lost, extra, priced)
	s.ItemAmounts = matches{Matched: matched + samePrice, Extra: len(extraPrice), Missing: len(lostPrice)}

	s.explainItems(lost, extra, named, priced, wrong)
}

func (s *score) explainItems(lost, extra []line, named, priced func(a, b line) bool, wrong func(kind, expected, actual string)) {
	for _, reason := range []struct {
		kind string
		same func(a, b line) bool
	}{{wrongItemAmount, named}, {wrongItemName, priced}} {
		var rest []line
		for _, label := range lost {
			at := slices.IndexFunc(extra, func(read line) bool { return reason.same(label, read) })
			if at < 0 {
				rest = append(rest, label)
				continue
			}
			wrong(reason.kind, label.String(), extra[at].String())
			extra = slices.Delete(slices.Clone(extra), at, at+1)
		}
		lost = rest
	}
	for _, label := range lost {
		wrong(wrongItemLost, label.String(), "")
	}
	for _, read := range extra {
		wrong(wrongItemExtra, "", read.String())
	}
}

func (l line) String() string {
	if l.minor == nil {
		return l.raw + " | -"
	}
	return l.raw + " | " + strconv.FormatInt(*l.minor, 10)
}

// pair는 조건에 맞는 짝이 가장 많아지도록 일대일로 잇고, 짝의 수와 양쪽에 남은 줄을 반환한다.
func pair(left, right []line, same func(a, b line) bool) (matched int, restLeft, restRight []line) {
	owner := make([]int, len(right)) // 짝이 된 왼쪽 번호 + 1
	var assign func(at int, tried []bool) bool
	assign = func(at int, tried []bool) bool {
		for i := range right {
			if tried[i] || !same(left[at], right[i]) {
				continue
			}
			tried[i] = true
			if owner[i] == 0 || assign(owner[i]-1, tried) {
				owner[i] = at + 1
				return true
			}
		}
		return false
	}
	for i := range left {
		if assign(i, make([]bool, len(right))) {
			matched++ // 한 번 짝이 된 왼쪽 줄은 상대가 바뀌어도 짝이 남는다
		} else {
			restLeft = append(restLeft, left[i])
		}
	}
	for i, at := range owner {
		if at == 0 {
			restRight = append(restRight, right[i])
		}
	}
	return matched, restLeft, restRight
}

func parsedExponent(parsed receipt.ParsedReceipt, fallback int) int {
	if exponent, err := money.CurrencyExponent(text(parsed.Currency)); err == nil {
		return exponent
	}
	return fallback
}

func minorOf(number *json.Number, exponent int) *int64 {
	if number == nil {
		return nil
	}
	minor, err := receipt.MinorUnits(*number, exponent)
	if err != nil {
		return nil
	}
	return &minor
}

func text(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func numberText(value *json.Number) string {
	if value == nil {
		return ""
	}
	return value.String()
}
