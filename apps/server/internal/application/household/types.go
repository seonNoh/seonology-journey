// Package household는 가계 현황, 월말 보고, 주간 요약, 공공 통계와의 비교이다. 조회만 하고 거래를 바꾸지 않는다.
package household

import (
	"log/slog"
	"math/big"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// 이름이 JPY로 끝나는 값은 엔 정수이다. 비율은 분모가 0 이하이면 nil이다.

type Overview struct {
	Month              string // YYYY-MM
	NetWorthJPY        int64
	NetWorthChangeJPY  int64
	DisposableJPY      int64
	FXEffectJPY        int64
	TravelEffectJPY    *int64 // 비교할 지난달 자료나 그 달의 여행이 없으면 nil
	SavingsRate        *big.Rat
	EngelRatio         *big.Rat
	EngelHomeRatio     *big.Rat // 외식을 뺀 값
	FixedRatio         *big.Rat
	MonthEnd           MonthEnd
	Assets             []AccountGroup
	Debts              []AccountGroup
	CardDue            []ledger.UpcomingPayment
	Goals              []ledger.SavingsGoal
	Trend              []MonthPoint
	HiddenAccountCount int // 상대의 비공개 계정 수. 이름과 금액은 알려 주지 않는다
}

// MonthEnd는 월말 잔액의 구성이다. 모두 0 이상의 금액이고 현금성 잔액만 음수일 수 있다.
type MonthEnd struct {
	CashJPY      int64
	IncomeJPY    int64
	RecurringJPY int64
	CardJPY      int64
	VariableJPY  int64
}

// Total은 월말의 예상 잔액이다.
func (m MonthEnd) Total() int64 {
	return m.CashJPY + m.IncomeJPY - m.RecurringJPY - m.CardJPY - m.VariableJPY
}

// AccountGroup의 금액은 빚이면 갚을 돈이 양수이다.
type AccountGroup struct {
	Kind        ledger.AccountKind
	AmountJPY   int64
	PreviousJPY int64
}

type MonthPoint struct {
	Month             string
	IncomeJPY         int64
	ConsumptionJPY    int64
	NonConsumptionJPY int64
	TravelJPY         int64
	NetWorthJPY       *int64 // 잔액 기록이 없는 달은 nil
}

type Report struct {
	Month      string
	Overview   Overview
	Summary    ledger.LedgerSummary
	Highlights []Highlight
	Proposals  []Proposal
}

// Highlight는 화면이 문장을 만들 코드와 값이다. 금액은 엔 정수이고 비율은 소수 네 자리이다.
//   - savings_rate: current, previous. 지난달의 비율이 없으면 previous가 없다
//   - net_worth: current, change
//   - category_up, category_down: category_id, current, previous, last_year. 작년 자료가 없으면 last_year가 없다
type Highlight struct {
	Code   string
	Params map[string]string
}

// Proposal의 Reason은 median_above(최근 3개월의 중앙값이 예산보다 큼)나 median_below이다.
type Proposal struct {
	CategoryID  domain.ID
	CurrentJPY  int64
	ProposedJPY int64
	Reason      string
}

// Week는 월요일부터 일요일까지이다.
type Week struct {
	From        domain.Date
	To          domain.Date
	ExpenseJPY  int64
	PreviousJPY int64
	Categories  []ledger.CategoryAmount
	Days        []ledger.DayAmount
	Upcoming    []ledger.UpcomingPayment
	ReviewCount int
	HiddenCount int
}

type Source string

const (
	SourceEStat Source = "estat"
	SourceKosis Source = "kosis"
)

// Average는 benchmark_values의 한 행이다.
type Average struct {
	Source       Source
	TableID      string // 통계표의 번호
	Period       string // e-Stat은 2026-10, KOSIS는 2026-Q3
	Household    string // two_person, two_or_more_<연령대>
	Code         string
	AverageMinor int64
	Currency     string
}

type Benchmark struct {
	Source    Source
	Period    string
	Household string
	Credit    string
	Items     []BenchmarkItem
}

type BenchmarkItem struct {
	Code         string
	NameKo       string
	NameJa       string
	AverageMinor int64
	OursMinor    int64
	Currency     string
}

var masked = slog.StringValue("***")

// LogValue는 금액이 로그에 남지 않게 한다.
func (Overview) LogValue() slog.Value   { return masked }
func (Report) LogValue() slog.Value     { return masked }
func (Week) LogValue() slog.Value       { return masked }
func (Benchmark) LogValue() slog.Value  { return masked }
func (MonthEnd) LogValue() slog.Value   { return masked }
func (MonthPoint) LogValue() slog.Value { return masked }
