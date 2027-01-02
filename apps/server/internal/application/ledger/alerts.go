package ledger

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math/big"
	"slices"
	"strconv"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/notices"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const (
	// BudgetCheckJob은 예산, 정기 지출, 카드 대금, 보증 기간의 알림을 만든다. 매일 09:00에 실행한다.
	BudgetCheckJob = "ledger.budget_check"
	// WeeklyJob은 확인할 결제와 주간 요약의 알림을 만든다. 일요일 19:00에 실행한다.
	WeeklyJob = "ledger.weekly"
	// MonthlyJob은 월말 보고의 알림을 만든다. 매월 1일 08:00에 실행한다.
	MonthlyJob = "ledger.monthly"
	// TripSpendJob은 현지 21시인 여행의 지출 알림을 만든다. 매시 실행한다.
	TripSpendJob = "ledger.trip_spend"
)

const (
	forecastFromDay    = 10  // 월말 예상을 확인하기 시작하는 날
	forecastPercent    = 105 // 예산에 대한 월말 예상의 비율
	recurringDays      = 1
	recurringShortDays = 3 // 출금 계정의 잔액이 모자랄 때
	cardDays           = 5
	cardShortDays      = 31 // 잔액이 모자라면 확인한 날 알린다. 다음 결제일까지만 본다
	warrantyDays       = 30
	reviewMinimum      = 5
	tripHour           = 21
	tripPercent        = 120 // 하루 권장액에 대한 오늘 지출의 비율
	tripDelay          = 2 * time.Hour
)

// Alerts는 가계 알림을 계산한다. 두 사람의 알림은 각자 볼 수 있는 자료로 따로 계산한다.
// 횟수는 알림의 DedupKey로 제한하므로 작업을 다시 실행해도 알림이 늘지 않는다.
type Alerts struct {
	Ledger *Service
	// Summary는 월 요약이다. 남은 정기 지출까지 예상에 넣은 구현을 넣는다. nil이면 Ledger를 쓴다.
	Summary  SummaryReader
	Repo     AlertRepo
	Upcoming UpcomingReader
	Notifier Notifier
	Log      *slog.Logger
	Now      func() time.Time // 시험에서만 바꾼다. nil이면 time.Now이다
}

// SummaryReader는 UseCases 가운데 월 요약이다.
type SummaryReader interface {
	GetSummary(ctx context.Context, userSub, month string) (LedgerSummary, error)
}

// AlertRepo는 Alerts의 저장소이다. postgres/ledger의 Repository가 구현한다.
type AlertRepo interface {
	// RecordForecast는 오늘의 월말 예상을 저장하고 같은 달의 어제 예상을 반환한다. 어제 기록이 없으면 nil이다.
	RecordForecast(ctx context.Context, userSub string, forecast Forecast) (*Forecast, error)
	// Warranties는 from부터 to까지 보증 기간이 끝나는 거래이다.
	Warranties(ctx context.Context, userSub string, from, to domain.Date) ([]Warranty, error)
	// TripsAround는 on의 앞뒤 하루 안에 여행 기간이 걸치는 여행이다. 현지 날짜는 호출자가 확인한다.
	TripsAround(ctx context.Context, on domain.Date) ([]AlertTrip, error)
}

// Forecast는 하루에 한 번 기록하는 월말 예상이다.
type Forecast struct {
	On          domain.Date
	Month       domain.Date // 그 달의 1일
	ForecastJPY int64
	BudgetJPY   int64
}

func (f Forecast) over() bool { return ratio(f.ForecastJPY, f.BudgetJPY, forecastPercent) > 0 }

// Warranty는 보증 기간이 있는 거래이다. 가게를 모르면 Merchant가 비어 있다.
type Warranty struct {
	TransactionID domain.ID
	Merchant      string
	Until         domain.Date
}

type AlertTrip struct {
	ID        domain.ID
	Title     string
	StartDate domain.Date
	EndDate   domain.Date
	Timezone  string
}

func (Forecast) LogValue() slog.Value { return masked }
func (Warranty) LogValue() slog.Value { return masked }

// JobHandlers는 작업 종류별 처리 함수이다.
func (a *Alerts) JobHandlers() map[string]func(context.Context, domain.OutboxJob) error {
	return map[string]func(context.Context, domain.OutboxJob) error{
		BudgetCheckJob: a.budgetCheck,
		WeeklyJob:      a.weekly,
		MonthlyJob:     a.monthly,
		TripSpendJob:   a.tripSpend,
	}
}

// AutoConfirmedNotice는 사람의 확인 없이 저장한 거래의 알림이다. 거래를 저장한 트랜잭션의 마지막에 Notifier로 보낸다.
// 영수증과 결제가 같은 거래를 확정해도 한 번만 저장되고, 10분 안의 여러 건은 notices.Service가 하나로 묶는다.
func AutoConfirmedNotice(userSub string, tx Transaction) notices.Notice {
	notice := newNotice(userSub, notices.KindAutoConfirmed, tx.ID.String(), "/ledger/"+tx.ID.String())
	setAmount(notice.Params, tx.Total)
	if tx.MerchantName != nil {
		notice.Params["merchant"] = *tx.MerchantName
	}
	return notice
}

func newNotice(userSub string, kind notices.Kind, key, link string) notices.Notice {
	return notices.Notice{UserSub: userSub, Kind: kind, DedupKey: string(kind) + ":" + key, Link: link, Params: map[string]string{}}
}

func setAmount(params map[string]string, amount money.Money) {
	params["amount_minor"], params["currency"] = minor(amount.Minor), amount.Currency
}

func minor(value int64) string { return strconv.FormatInt(value, 10) }

// ratio는 value를 base의 percent%와 비교한다. 크면 1, 같으면 0, 작으면 -1이다.
func ratio(value, base, percent int64) int {
	left := new(big.Int).Mul(big.NewInt(value), big.NewInt(100))
	return left.Cmp(new(big.Int).Mul(big.NewInt(base), big.NewInt(percent)))
}

func (a *Alerts) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

func (a *Alerts) log() *slog.Logger {
	if a.Log != nil {
		return a.Log
	}
	return slog.Default()
}

func (a *Alerts) summary(ctx context.Context, userSub, month string) (LedgerSummary, error) {
	if a.Summary != nil {
		return a.Summary.GetSummary(ctx, userSub, month)
	}
	return a.Ledger.GetSummary(ctx, userSub, month)
}

func (a *Alerts) notify(ctx context.Context, notice notices.Notice) error {
	_, err := a.Notifier.Notify(ctx, notice)
	return err
}

// scheduledAt은 예약된 시각이다. 늦게 실행되거나 다시 시도해도 알림의 주와 달이 바뀌지 않는다.
func (a *Alerts) scheduledAt(job domain.OutboxJob) time.Time {
	var payload struct {
		At time.Time `json:"scheduled_at"`
	}
	now := a.now()
	if json.Unmarshal(job.Payload, &payload) != nil || payload.At.IsZero() || payload.At.After(now) {
		return now
	}
	return payload.At
}

func homeDate(at time.Time) domain.Date { return dateOf(at.In(homeLocation)) }

// eachMember는 한 사람이나 한 종류의 계산이 실패해도 나머지를 마친 뒤 오류를 모아 반환한다. 다시 실행하면 빠진 알림만 저장된다.
func (a *Alerts) eachMember(ctx context.Context, checks ...func(ctx context.Context, userSub string) error) error {
	members, err := a.Ledger.Settings.Members(ctx, "")
	if err != nil {
		return err
	}
	var failed []error
	for _, member := range members {
		for _, check := range checks {
			if err := ctx.Err(); err != nil {
				return errors.Join(append(failed, err)...)
			}
			if err := check(ctx, member); err != nil {
				failed = append(failed, err)
			}
		}
	}
	return errors.Join(failed...)
}

// monthOf는 on이 들어 있는 달이다. 월 시작일이 25일이면 1월 1일은 12월에 들어 있다.
func (a *Alerts) monthOf(ctx context.Context, on domain.Date) (domain.Date, error) {
	settings, err := a.Ledger.Settings.Settings(ctx, "")
	if err != nil {
		return "", err
	}
	return addDays(on, 1-settings.MonthStartDay)[:len("2006-01")] + "-01", nil
}

func monthName(month domain.Date) string { return string(month[:len("2006-01")]) }

func weekKey(on domain.Date) string {
	year, week := dateTime(on).ISOWeek()
	return fmt.Sprintf("%d-W%02d", year, week)
}

func (a *Alerts) budgetCheck(ctx context.Context, _ domain.OutboxJob) error {
	today := homeDate(a.now())
	month, err := a.monthOf(ctx, today)
	if err != nil {
		return err
	}
	return a.eachMember(ctx,
		func(ctx context.Context, sub string) error { return a.budgets(ctx, sub, today, month) },
		func(ctx context.Context, sub string) error { return a.payments(ctx, sub, today) },
		func(ctx context.Context, sub string) error { return a.warranties(ctx, sub, today) },
	)
}

// budgets는 분류별 예산의 사용과 월말 예상을 확인한다.
// 80%와 100%에 함께 도달했으면 100%만 알린다.
func (a *Alerts) budgets(ctx context.Context, userSub string, today, month domain.Date) error {
	summary, err := a.summary(ctx, userSub, monthName(month))
	if err != nil {
		return err
	}
	for _, category := range summary.Categories {
		if category.BudgetJPY == nil || category.SpentJPY <= 0 {
			continue
		}
		level := "100"
		if ratio(category.SpentJPY, *category.BudgetJPY, 100) < 0 {
			if level = "80"; ratio(category.SpentJPY, *category.BudgetJPY, 80) < 0 {
				continue
			}
		}
		notice := newNotice(userSub, notices.KindBudgetThreshold, monthName(month)+":"+category.CategoryID.String()+":"+level, "/ledger/budgets")
		setAmount(notice.Params, yen(category.SpentJPY))
		notice.Params["month"], notice.Params["category_id"] = monthName(month), category.CategoryID.String()
		notice.Params["percent"], notice.Params["budget_minor"] = level, minor(*category.BudgetJPY)
		if err := a.notify(ctx, notice); err != nil {
			return err
		}
	}
	if summary.BudgetJPY == nil || daysBetween(summary.From, today)+1 < forecastFromDay {
		return nil
	}
	forecast := Forecast{On: today, Month: month, ForecastJPY: summary.ForecastJPY, BudgetJPY: *summary.BudgetJPY}
	yesterday, err := a.Repo.RecordForecast(ctx, userSub, forecast)
	if err != nil || yesterday == nil || !yesterday.over() || !forecast.over() {
		return err
	}
	notice := newNotice(userSub, notices.KindBudgetForecast, weekKey(today), "/ledger/budgets")
	setAmount(notice.Params, yen(forecast.ForecastJPY))
	notice.Params["month"], notice.Params["budget_minor"] = monthName(month), minor(forecast.BudgetJPY)
	return a.notify(ctx, notice)
}

// payments는 정기 지출과 카드 대금을 확인한다. 정기 수입은 잔액을 계산할 때만 쓴다.
func (a *Alerts) payments(ctx context.Context, userSub string, today domain.Date) error {
	items, err := a.Upcoming.Upcoming(ctx, userSub, today, addDays(today, cardShortDays))
	if err != nil || len(items) == 0 {
		return err
	}
	short, err := a.shortages(ctx, userSub, items)
	if err != nil {
		return err
	}
	for i, item := range items {
		kind, link, days := notices.KindRecurringDue, "/ledger/recurring", recurringDays
		switch {
		case item.Kind == "card":
			kind, link, days = notices.KindCardStatementDue, "/ledger/cards", cardDays
			if short[i] {
				days = cardShortDays
			}
		case item.Kind != "recurring" || item.Type == TypeIncome:
			continue // 할부 회차는 카드 대금으로 알린다
		case short[i]:
			days = recurringShortDays
		}
		if item.Amount.Minor <= 0 || daysBetween(today, item.DueOn) > days {
			continue
		}
		notice := newNotice(userSub, kind, item.RefID.String()+":"+string(item.DueOn), link)
		setAmount(notice.Params, item.Amount)
		notice.Params["name"], notice.Params["due_on"] = item.Name, string(item.DueOn)
		notice.Params["short"], notice.Params["estimated"] = strconv.FormatBool(short[i]), strconv.FormatBool(item.Estimated)
		if err := a.notify(ctx, notice); err != nil {
			return err
		}
	}
	return nil
}

// shortages는 예정일의 순서대로 잔액에서 빼며 모자라는 항목을 찾는다. 결과의 순서는 items와 같다.
// 카드 대금과 체크카드의 지출은 출금 계정에서 나간다. 출금 계정을 모르거나 통화가 다르거나 신용카드로 내는 항목은 판정하지 않는다.
func (a *Alerts) shortages(ctx context.Context, userSub string, items []UpcomingItem) ([]bool, error) {
	ids := make([]domain.ID, len(items))
	for i, item := range items {
		ids[i] = item.AccountID
	}
	accounts, err := a.Ledger.Accounts.AccountsByID(ctx, userSub, ids)
	if err != nil {
		return nil, err
	}
	var settle []domain.ID
	for _, account := range accounts {
		if account.SettleAccountID != nil {
			settle = append(settle, *account.SettleAccountID)
		}
	}
	if len(settle) > 0 {
		more, err := a.Ledger.Accounts.AccountsByID(ctx, userSub, settle)
		if err != nil {
			return nil, err
		}
		maps.Copy(accounts, more)
	}
	order := make([]int, len(items))
	for i := range order {
		order[i] = i
	}
	// 같은 날에는 들어오는 돈을 먼저 더한다.
	slices.SortStableFunc(order, func(x, y int) int {
		income := func(i int) int {
			if items[i].Type == TypeIncome {
				return 0
			}
			return 1
		}
		return cmp.Or(cmp.Compare(items[x].DueOn, items[y].DueOn), cmp.Compare(income(x), income(y)))
	})
	short := make([]bool, len(items))
	for _, i := range order {
		item := items[i]
		id := item.AccountID
		if card := accounts[id]; card.SettleAccountID != nil && (item.Kind == "card" || card.Kind == AccountDebitCard) {
			id = *card.SettleAccountID
		}
		account, ok := accounts[id]
		if !ok || item.Kind == "installment" || account.Currency != item.Amount.Currency ||
			!slices.Contains([]AccountKind{AccountBank, AccountCash, AccountDebitCard, AccountEMoney, AccountTransitCard}, account.Kind) {
			continue
		}
		if item.TransactionID == nil || id != item.AccountID { // 이미 만든 거래는 그 계정의 잔액에 들어 있다
			balance := money.Money{Minor: account.BalanceMinor, Currency: account.Currency}
			if item.Type == TypeIncome {
				balance, err = balance.Add(item.Amount)
			} else {
				balance, err = balance.Sub(item.Amount)
			}
			if err != nil {
				return nil, moneyError(err)
			}
			account.BalanceMinor = balance.Minor
			accounts[id] = account
		}
		short[i] = item.Type != TypeIncome && account.BalanceMinor < 0
	}
	return short, nil
}

func (a *Alerts) warranties(ctx context.Context, userSub string, today domain.Date) error {
	items, err := a.Repo.Warranties(ctx, userSub, today, addDays(today, warrantyDays))
	if err != nil {
		return err
	}
	for _, item := range items {
		id := item.TransactionID.String()
		notice := newNotice(userSub, notices.KindWarrantyExpiring, id+":"+string(item.Until), "/ledger/warranties")
		notice.Params["transaction_id"], notice.Params["due_on"] = id, string(item.Until)
		if item.Merchant != "" {
			notice.Params["merchant"] = item.Merchant
		}
		if err := a.notify(ctx, notice); err != nil {
			return err
		}
	}
	return nil
}

// weekly는 월요일부터 일요일까지의 요약과 쌓인 확인할 결제를 알린다.
func (a *Alerts) weekly(ctx context.Context, job domain.OutboxJob) error {
	on := homeDate(a.scheduledAt(job))
	from := addDays(on, -(int(dateTime(on).Weekday())+6)%7)
	to := addDays(from, 6)
	month, err := a.monthOf(ctx, on)
	if err != nil {
		return err
	}
	return a.eachMember(ctx, func(ctx context.Context, sub string) error {
		// 확인할 결제의 수는 월 요약과 같고 달과 관계없다.
		summary, err := a.summary(ctx, sub, monthName(month))
		if err != nil || summary.ReviewCount < reviewMinimum {
			return err
		}
		notice := newNotice(sub, notices.KindReviewCaptures, weekKey(on), "/review")
		notice.Params["count"] = strconv.Itoa(summary.ReviewCount)
		return a.notify(ctx, notice)
	}, func(ctx context.Context, sub string) error {
		limit := 1 // 합계만 쓴다
		page, err := a.Ledger.Transactions.Transactions(ctx, sub, TransactionQuery{PageRequest: ports.PageRequest{Limit: &limit}, From: &from, To: &to})
		if err != nil {
			return err
		}
		notice := newNotice(sub, notices.KindWeeklySummary, weekKey(on), "/household?tab=week")
		setAmount(notice.Params, yen(page.Totals.ExpenseJPY))
		notice.Params["from"], notice.Params["to"] = string(from), string(to)
		notice.Params["income_minor"], notice.Params["count"] = minor(page.Totals.IncomeJPY), strconv.Itoa(page.Totals.Count)
		return a.notify(ctx, notice)
	})
}

// monthly는 마지막으로 끝난 달의 보고를 알린다.
func (a *Alerts) monthly(ctx context.Context, job domain.OutboxJob) error {
	current, err := a.monthOf(ctx, homeDate(a.scheduledAt(job)))
	if err != nil {
		return err
	}
	month := monthName(addMonths(current, -1))
	return a.eachMember(ctx, func(ctx context.Context, sub string) error {
		summary, err := a.summary(ctx, sub, month)
		if err != nil {
			return err
		}
		notice := newNotice(sub, notices.KindMonthlyReport, month, "/household?tab=report&month="+month)
		setAmount(notice.Params, yen(summary.ExpenseJPY))
		notice.Params["month"], notice.Params["income_minor"] = month, minor(summary.IncomeJPY)
		return a.notify(ctx, notice)
	})
}

// tripSpend는 현지 21시인 여행에서 오늘 쓴 돈이 하루 권장액의 120%를 넘었는지 확인한다.
func (a *Alerts) tripSpend(ctx context.Context, job domain.OutboxJob) error {
	at := a.scheduledAt(job)
	if now := a.now(); now.Sub(at) > tripDelay {
		at = now // 오래 멈췄다가 실행된 작업으로 지난 날의 알림을 보내지 않는다
	}
	trips, err := a.Repo.TripsAround(ctx, domain.Date(at.UTC().Format(time.DateOnly)))
	if err != nil {
		return err
	}
	var failed []error
	for _, trip := range trips {
		zone, err := time.LoadLocation(trip.Timezone)
		if err != nil {
			a.log().WarnContext(ctx, "여행의 시간대를 읽지 못함", "trip_id", trip.ID)
			continue
		}
		local := at.In(zone)
		if today := dateOf(local); local.Hour() == tripHour && trip.StartDate <= today && today <= trip.EndDate {
			failed = append(failed, a.eachMember(ctx, func(ctx context.Context, sub string) error { return a.tripDay(ctx, sub, trip, today) }))
		}
	}
	return errors.Join(failed...)
}

func (a *Alerts) tripDay(ctx context.Context, userSub string, trip AlertTrip, today domain.Date) error {
	// 여행 요약은 가구의 오늘로 계산하므로, 현지 날짜가 오늘인 서비스로 바꿔 부른다.
	ledger := *a.Ledger
	ledger.Now = func() time.Time { return dateTime(today) }
	summary, err := ledger.GetTripLedger(ctx, userSub, trip.ID)
	if errors.Is(err, domain.ErrNotFound) { // 그사이에 휴지통으로 옮긴 여행
		return nil
	}
	if err != nil || summary.AllowanceTodayJPY == nil {
		return err
	}
	spent := int64(0)
	for _, day := range summary.Days {
		if day.Date == today {
			spent = day.SpentJPY
		}
	}
	// AllowanceTodayJPY는 오늘 쓴 돈을 뺀 나머지이다. 예산을 이미 넘겼으면 권장액은 0이다.
	allowance := max(0, *summary.AllowanceTodayJPY+spent)
	if spent <= 0 || ratio(spent, allowance, tripPercent) <= 0 {
		return nil
	}
	notice := newNotice(userSub, notices.KindTripDailySpend, trip.ID.String()+":"+string(today), "/trips/"+trip.ID.String()+"/ledger")
	setAmount(notice.Params, yen(spent))
	notice.Params["trip_id"], notice.Params["trip"] = trip.ID.String(), trip.Title
	notice.Params["date"], notice.Params["allowance_minor"] = string(today), minor(allowance)
	return a.notify(ctx, notice)
}
