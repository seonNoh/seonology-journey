package main

import (
	"cmp"
	"fmt"
	"io"
	"maps"
	"math/big"
	"slices"
	"strings"
)

const (
	topErrors     = 10
	errorExamples = 3
	targetP95MS   = 12_000
)

type report struct {
	Model    string           `json:"model"`
	Selected int              `json:"selected"`
	Groups   map[string]group `json:"groups"` // 데이터셋 이름과 all
	Passed   map[string]*bool `json:"passed"` // 전체 기준. 표본이 없으면 null
	Errors   []errorCount     `json:"errors"`
	Samples  []score          `json:"samples"`
}

// fraction은 반올림하지 않은 비율이다.
type fraction struct {
	Count int `json:"count"`
	Of    int `json:"of"`
}

func (f *fraction) add(ok bool) {
	f.Of++
	if ok {
		f.Count++
	}
}

func (f fraction) rate() *big.Rat { return big.NewRat(int64(f.Count), int64(f.Of)) }

func (f fraction) String() string {
	if f.Of == 0 {
		return "-"
	}
	return fmt.Sprintf("%s%% (%d/%d)", new(big.Rat).Mul(f.rate(), big.NewRat(100, 1)).FloatString(1), f.Count, f.Of)
}

// f1은 2×맞음 / (2×맞음 + 잘못 읽음 + 빠뜨림)이다.
func (m matches) f1() fraction { return fraction{2 * m.Matched, 2*m.Matched + m.Extra + m.Missing} }

func (m matches) String() string {
	if m.f1().Of == 0 {
		return "-"
	}
	return m.f1().rate().FloatString(3)
}

type group struct {
	Samples       int      `json:"samples"`
	Failed        int      `json:"failed"`
	TotalAndDate  fraction `json:"total_and_date"`
	Total         fraction `json:"total"`
	Currency      fraction `json:"currency"`
	Date          fraction `json:"date"`
	Merchant      fraction `json:"merchant"`
	RegNo         fraction `json:"reg_no"`
	Items         matches  `json:"items"`
	ItemAmounts   matches  `json:"item_amounts"`
	SkippedItems  int      `json:"skipped_items"`
	AutoErrors    fraction `json:"auto_errors"`
	AutoConfirmed fraction `json:"auto_confirmed"`
	P50MS         int64    `json:"p50_ms"`
	P95MS         int64    `json:"p95_ms"`
	Calls         int      `json:"calls"`
	UnpricedCalls int      `json:"unpriced_calls"`
	CostUSD       string   `json:"cost_usd"`
}

// newGroup은 점수를 더한다. skipMerchant가 참인 점수는 가게 이름에서 뺀다.
func newGroup(scores []score, skipMerchant func(score) bool) group {
	var sum group
	cost := new(big.Rat)
	elapsed := make([]int64, 0, len(scores))
	for _, one := range scores {
		sum.Samples++
		if one.Failure != "" {
			sum.Failed++
		}
		sum.TotalAndDate.add(one.correct())
		sum.Total.add(one.Total)
		sum.Currency.add(one.Currency)
		if one.Date != nil {
			sum.Date.add(*one.Date)
		}
		if one.Merchant != nil && !skipMerchant(one) {
			sum.Merchant.add(*one.Merchant)
		}
		if one.RegNo != nil {
			sum.RegNo.add(*one.RegNo)
		}
		sum.Items.add(one.Items)
		sum.ItemAmounts.add(one.ItemAmounts)
		sum.SkippedItems += one.SkippedItems
		if one.AutoConfirmed != nil {
			sum.AutoConfirmed.add(*one.AutoConfirmed)
			if *one.AutoConfirmed {
				sum.AutoErrors.add(!one.correct())
			}
		}
		sum.Calls += one.Calls
		sum.UnpricedCalls += one.UnpricedCalls
		if value, ok := new(big.Rat).SetString(one.CostUSD); ok {
			cost.Add(cost, value)
		}
		elapsed = append(elapsed, one.ElapsedMS)
	}
	slices.Sort(elapsed)
	sum.P50MS, sum.P95MS = percentile(elapsed, 50), percentile(elapsed, 95)
	sum.CostUSD = cost.FloatString(6)
	return sum
}

// percentile은 정렬한 값에서 순위가 ⌈n × percent / 100⌉인 값이다.
func percentile(sorted []int64, percent int) int64 {
	if len(sorted) == 0 {
		return 0
	}
	return sorted[(len(sorted)*percent+99)/100-1]
}

type errorCount struct {
	Type    string   `json:"type"`
	Samples int      `json:"samples"`
	IDs     []string `json:"ids"`
}

func countErrors(scores []score) []errorCount {
	found := map[string][]string{}
	for _, one := range scores {
		for _, kind := range one.Errors {
			found[kind] = append(found[kind], one.ID)
		}
	}
	counts := make([]errorCount, 0, len(found))
	for _, kind := range slices.Sorted(maps.Keys(found)) {
		counts = append(counts, errorCount{kind, len(found[kind]), found[kind]})
	}
	slices.SortStableFunc(counts, func(a, b errorCount) int { return cmp.Compare(b.Samples, a.Samples) })
	return counts
}

const allGroup = "all"

func newReport(model string, selected int, scores []score) report {
	groups := map[string]group{}
	for _, dataset := range []string{datasetJa, datasetKo, datasetCustom} {
		var own []score
		for _, one := range scores {
			if one.Dataset == dataset {
				own = append(own, one)
			}
		}
		groups[dataset] = newGroup(own, func(score) bool { return false })
	}
	// KORIE의 상호는 전사 오류와 띄어쓰기 차이가 있어 참고치로만 쓴다.
	groups[allGroup] = newGroup(scores, func(one score) bool { return one.Dataset == datasetKo })
	result := report{Model: model, Selected: selected, Groups: groups, Passed: map[string]*bool{}, Errors: countErrors(scores), Samples: scores}
	for _, row := range rows {
		if row.passed != nil {
			result.Passed[row.key] = row.passed(groups[allGroup])
		}
	}
	return result
}

type row struct {
	key, name, target string
	value             func(group) string
	passed            func(group) *bool // nil이면 목표가 없다
}

func atLeast(value func(group) fraction, numerator, denominator int64) func(group) *bool {
	return func(g group) *bool {
		return judge(value(g), func(rate *big.Rat) bool { return rate.Cmp(big.NewRat(numerator, denominator)) >= 0 })
	}
}

func judge(value fraction, passes func(*big.Rat) bool) *bool {
	if value.Of == 0 {
		return nil
	}
	passed := passes(value.rate())
	return &passed
}

var rows = []row{
	{"total_and_date", "합계, 날짜", "98% 이상", func(g group) string { return g.TotalAndDate.String() },
		atLeast(func(g group) fraction { return g.TotalAndDate }, 98, 100)},
	{"total", "- 합계", "", func(g group) string { return g.Total.String() }, nil},
	{"currency", "- 통화", "", func(g group) string { return g.Currency.String() }, nil},
	{"date", "- 날짜", "", func(g group) string { return g.Date.String() }, nil},
	{"merchant", "가게 이름", "90% 이상", func(g group) string { return g.Merchant.String() },
		atLeast(func(g group) fraction { return g.Merchant }, 90, 100)},
	{"reg_no", "등록번호", "97% 이상", func(g group) string { return g.RegNo.String() },
		atLeast(func(g group) fraction { return g.RegNo }, 97, 100)},
	{"item_f1", "품목 F1", "0.90 이상", func(g group) string { return g.Items.String() },
		atLeast(func(g group) fraction { return g.Items.f1() }, 90, 100)},
	{"item_amount_f1", "- 금액만 비교", "", func(g group) string { return g.ItemAmounts.String() }, nil},
	{"auto_error", "자동 확정 오류", "0.5% 이하", func(g group) string { return g.AutoErrors.String() }, func(g group) *bool {
		return judge(g.AutoErrors, func(rate *big.Rat) bool { return rate.Cmp(big.NewRat(5, 1000)) <= 0 })
	}},
	{"auto_confirmed", "자동 확정 비율", "70% 이상", func(g group) string { return g.AutoConfirmed.String() },
		atLeast(func(g group) fraction { return g.AutoConfirmed }, 70, 100)},
	{"p50", "처리 시간 p50", "", func(g group) string { return seconds(g, g.P50MS) }, nil},
	{"p95", "처리 시간 p95", "12초 이하", func(g group) string { return seconds(g, g.P95MS) }, func(g group) *bool {
		if g.Samples == 0 {
			return nil
		}
		passed := g.P95MS <= targetP95MS
		return &passed
	}},
	{"cost", "비용 (USD)", "", func(g group) string {
		if g.Samples == 0 {
			return "-"
		}
		return g.CostUSD
	}, nil},
}

func seconds(g group, ms int64) string {
	if g.Samples == 0 {
		return "-"
	}
	return fmt.Sprintf("%d.%03d초", ms/1000, ms%1000)
}

func verdict(passed *bool) string {
	switch {
	case passed == nil:
		return "표본 없음"
	case *passed:
		return "충족"
	default:
		return "미달"
	}
}

var errorNames = map[string]string{
	wrongTotal: "합계", wrongCurrency: "통화", wrongDate: "날짜", wrongYear: "날짜의 연도", wrongMerchant: "가게 이름", wrongRegNo: "등록번호",
	wrongItemName: "품목 이름", wrongItemAmount: "품목 금액", wrongItemLost: "품목 누락", wrongItemExtra: "없는 품목",
	wrongCount: "영수증 수", wrongChecks: "계산 검사",
}

func (r report) write(out io.Writer) error {
	all := r.Groups[allGroup]
	var text strings.Builder
	fmt.Fprintf(&text, "## 인식 평가: %s\n\n", r.Model)
	fmt.Fprintf(&text, "표본 %d/%d장, 인식 실패 %d장, 모델 호출 %d회, 비용을 모르는 호출 %d회\n\n", all.Samples, r.Selected, all.Failed, all.Calls, all.UnpricedCalls)

	names := []string{datasetJa, datasetKo, datasetCustom, allGroup}
	text.WriteString("| 지표 | 목표 | JaWildText | KORIE | 직접 촬영 | 전체 | 판정 |\n|---|---|---:|---:|---:|---:|---|\n")
	fmt.Fprint(&text, "| 표본 |  |")
	for _, name := range names {
		fmt.Fprintf(&text, " %d |", r.Groups[name].Samples)
	}
	text.WriteString("  |\n")
	for _, row := range rows {
		fmt.Fprintf(&text, "| %s | %s |", row.name, row.target)
		for _, name := range names {
			fmt.Fprintf(&text, " %s |", row.value(r.Groups[name]))
		}
		if row.passed == nil {
			text.WriteString("  |\n")
		} else {
			fmt.Fprintf(&text, " %s |\n", verdict(r.Passed[row.key]))
		}
	}

	text.WriteString("\n| 결과 | 다음 작업 |\n|---|---|\n")
	recognized, items := r.Passed["total_and_date"], r.Passed["item_f1"]
	switch {
	case all.Samples < r.Selected || recognized == nil || items == nil:
		text.WriteString("| 평가 미완료 | 남은 표본을 평가한 뒤 판정 |\n")
	case *recognized && *items:
		text.WriteString("| 합계와 날짜 98%, 품목 F1 0.90 이상 | 배포 |\n")
	default:
		text.WriteString("| 목표보다 낮음 | 틀린 유형이 많은 순서로 지시문 수정(두 번까지). 두 번 고친 뒤이면 자동 확정을 끄고 배포 |\n")
	}

	text.WriteString("\n| 틀린 유형 | 영수증 | 예 |\n|---|---:|---|\n")
	for _, count := range r.Errors[:min(topErrors, len(r.Errors))] {
		name := errorNames[count.Type]
		if name == "" {
			name = "인식 실패 " + count.Type
		}
		fmt.Fprintf(&text, "| %s | %d | %s |\n", name, count.Samples, strings.Join(count.IDs[:min(errorExamples, len(count.IDs))], ", "))
	}

	text.WriteString("\n채점 기준\n\n")
	for _, one := range r.Samples {
		if one.DateExclusion != "" {
			fmt.Fprintf(&text, "- %s: 날짜와 자동 확정 채점에서 제외. %s\n", one.ID, one.DateExclusion)
		}
	}
	text.WriteString("- 등록번호: 정답에 번호가 있는 표본만 채점\n")
	text.WriteString("- 가게 이름: KORIE는 참고치이며 전체에서 제외\n")
	fmt.Fprintf(&text, "- 품목: 정답에 금액이 없는 줄과 할인 줄 %d개 제외\n", all.SkippedItems)
	text.WriteString("- 자동 확정: 발행일에 촬영한 것으로 계산. 처음 100장의 확인 조건과 중복 검사는 적용하지 않음\n")
	_, err := io.WriteString(out, text.String())
	return err
}
