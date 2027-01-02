package household

import (
	"context"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	household "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/household"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
)

// TrendMonths는 추이에 넣는 달 수이다. 조회하는 달을 포함한다. 저장소는 작년 같은 달까지 한 달을 더 읽는다.
const TrendMonths = 12

// CashKinds는 현금성 잔액에 넣는 계정이다.
var CashKinds = []ledger.AccountKind{ledger.AccountCash, ledger.AccountBank, ledger.AccountDebitCard, ledger.AccountTransitCard, ledger.AccountEMoney}

// Repo는 가계 현황의 저장소이다. postgres/household의 Repository가 구현한다.
// 모든 합계는 userSub가 볼 수 있는 거래와 계정만 더한다. month는 그 달의 1일이며 월 시작일은 저장소가 적용한다.
type Repo interface {
	// Figures는 한 번의 왕복으로 읽는다.
	Figures(ctx context.Context, userSub string, month, today domain.Date) (Figures, error)
	// WeekFigures의 PreviousJPY는 previousFrom부터 from 전날까지의 지출이다.
	WeekFigures(ctx context.Context, userSub string, from, to, previousFrom domain.Date) (ledger.MonthFigures, error)
	ReportFigures(ctx context.Context, userSub string, month domain.Date) (ReportFigures, error)
	// LatestAverages는 통계표마다 period나 그 전의 가장 최근 기간이다.
	LatestAverages(ctx context.Context, source Source, period string) ([]Average, error)
	SaveAverages(ctx context.Context, averages []Average) error
	// Comparable은 통계의 비목 코드로 묶은 우리 집 지출이다. 기간은 달력의 날짜이다.
	Comparable(ctx context.Context, userSub string, source Source, from, to domain.Date) (Comparable, error)
}

// Figures는 가계 현황을 계산할 자료이다.
type Figures struct {
	MonthStartDay int
	IncomeGross   bool // 세금과 사회보험료를 따로 기록한다
	Balances      []Balance
	Rates         []MonthRate
	Flows         map[domain.Date]household.Flow // 달의 1일. 거래가 없는 달은 없다
	Paid          []ledger.DayAmount             // 현금성 계정에서 나간 거래마다의 변동 지출. 지난 3개월과 이번 달
	LeavingRules  map[domain.ID]bool             // 현금성 계정 밖으로 옮기는 정기 이체
	HiddenCount   int
}

// Balance는 순자산에 넣는 계정 하나의 월말 잔액이다. 아직 끝나지 않은 달은 지금의 잔액이며 계정 화면과 같다.
type Balance struct {
	AccountID domain.ID
	Month     domain.Date
	Kind      ledger.AccountKind
	Amount    money.Money // 투자 계정에 평가액이 있으면 평가액
	PointRate *string
	Known     bool // 그 달 말까지 기록이 하나라도 있는지
}

// MonthRate는 그 달 말이나, 아직 끝나지 않은 달이면 오늘의 환율이다.
type MonthRate struct {
	Month domain.Date
	Rate  ledger.DatedRate
}

// ReportFigures는 월말 보고에만 쓰는 자료이다.
type ReportFigures struct {
	Categories []CategoryMonth
	Budgets    map[domain.ID]int64 // 다음 달의 공동 분류 예산. 없으면 이 달의 예산
}

type CategoryMonth struct {
	Month      domain.Date
	CategoryID domain.ID
	ParentID   *domain.ID
	SpentJPY   int64
}

// Comparable의 Rate는 비교할 통화의 환율이며 엔이면 nil이다.
type Comparable struct {
	SpentJPY map[string]int64
	Rate     *ledger.DatedRate
}
