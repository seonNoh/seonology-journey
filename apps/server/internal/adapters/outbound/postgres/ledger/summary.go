package ledger

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
)

var _ app.SummaryRepo = Repository{}

// counted는 합계에 넣는 거래이다. 여행이 휴지통에 있어도 지출은 그대로 세므로 trips를 보지 않는다.
func counted(alias string, param int) string {
	return alias + ".status <> 'voided' AND " + alias + ".deleted_at IS NULL AND " + kit.VisibleClause(alias, param)
}

// spending은 지출로 세는 거래이다. 환불의 분류 쪽 금액은 음수라 그대로 더하면 빠진다. 이체와 잔액 조정은 지출이 아니다.
func spending(alias string, param int) string {
	return alias + ".type IN ('expense', 'refund') AND " + counted(alias, param)
}

// 가계 현황의 저장소가 같은 조건으로 더하도록 공개한다.
var (
	Counted  = counted
	Spending = spending
	RateSQL  = rateSQL
)

// collectInto는 묶음의 결과를 target에 모은다.
func collectInto[T any](batch *pgx.Batch, target *[]T, scan pgx.RowToFunc[T], sql string, args ...any) {
	batch.Queue(sql, args...).Query(func(rows pgx.Rows) error {
		var err error
		*target, err = pgx.CollectRows(rows, scan)
		return err
	})
}

func (r Repository) send(ctx context.Context, batch *pgx.Batch) error {
	return kit.DatabaseError(r.DB(ctx).SendBatch(ctx, batch).Close())
}

func scanDay(row pgx.CollectableRow) (app.DayAmount, error) {
	var value app.DayAmount
	err := row.Scan(&value.Date, &value.SpentJPY)
	return value, err
}

func scanPerson(row pgx.CollectableRow) (app.PersonAmount, error) {
	var value app.PersonAmount
	err := row.Scan(&value.UserSub, &value.PaidJPY)
	return value, err
}

func scanCategory(row pgx.CollectableRow) (app.CategoryAmount, error) {
	var value app.CategoryAmount
	err := row.Scan(&value.CategoryID, &value.SpentJPY, &value.PreviousJPY, &value.Count)
	return value, err
}

func scanMoney(row pgx.CollectableRow) (money.Money, error) {
	var value money.Money
	err := row.Scan(&value.Minor, &value.Currency)
	return value, err
}

// daysSQL은 지출이 있는 날만 반환한다.
func daysSQL(where string) string {
	return `SELECT t.booked_on::text, sum(s.base_minor_jpy)::bigint FROM ledger_transactions t JOIN ledger_splits s ON s.transaction_id = t.id
		WHERE ` + spending("t", 1) + ` AND ` + where + ` GROUP BY t.booked_on ORDER BY t.booked_on`
}

// peopleSQL은 계정의 주인마다 낸 금액이다. 공개 거래에 쓴 상대의 비공개 계정에서는 주인만 읽는다.
func peopleSQL(where string) string {
	return `SELECT a.owner_sub, (-sum(e.base_minor_jpy))::bigint
		FROM ledger_transactions t JOIN ledger_entries e ON e.transaction_id = t.id JOIN ledger_accounts a ON a.id = e.account_id
		WHERE ` + spending("t", 1) + ` AND ` + where + ` GROUP BY a.owner_sub ORDER BY a.owner_sub NULLS FIRST`
}

// categoriesSQL은 분류별 지출이다. 공동 예산이 있는 분류는 하위 분류의 지출을 포함한다. 하위 분류의 행도 그대로 있다.
// budget은 예산을 고르는 조건, where는 거래를 고르는 조건, current는 그 가운데 이번 기간의 거래이다.
func categoriesSQL(budget, where, current string) string {
	return `WITH budgeted AS (
			SELECT DISTINCT b.category_id FROM budgets b WHERE b.owner_sub IS NULL AND b.category_id IS NOT NULL AND ` + budget + `
		), member AS (
			SELECT id AS category_id, id AS target FROM ledger_categories
			UNION ALL SELECT c.id, c.parent_id FROM ledger_categories c JOIN budgeted b ON b.category_id = c.parent_id
		)
		SELECT m.target, coalesce(sum(s.base_minor_jpy) FILTER (WHERE ` + current + `), 0)::bigint,
			coalesce(sum(s.base_minor_jpy) FILTER (WHERE NOT (` + current + `)), 0)::bigint,
			count(DISTINCT t.id) FILTER (WHERE ` + current + `)
		FROM ledger_transactions t JOIN ledger_splits s ON s.transaction_id = t.id JOIN member m ON m.category_id = s.category_id
		WHERE ` + spending("t", 1) + ` AND ` + where + ` GROUP BY m.target`
}

const inMonth = "t.booked_on BETWEEN $2::text::date AND $3::text::date"

var monthTotalsSQL = `SELECT coalesce(-sum(s.base_minor_jpy) FILTER (WHERE t.type = 'income'), 0)::bigint,
		coalesce(sum(s.base_minor_jpy) FILTER (WHERE t.type <> 'income'), 0)::bigint,
		coalesce(sum(s.base_minor_jpy) FILTER (WHERE t.type <> 'income' AND c.cost_type = 'fixed'), 0)::bigint,
		coalesce(sum(s.base_minor_jpy) FILTER (WHERE t.type <> 'income' AND c.cost_type = 'variable'), 0)::bigint,
		coalesce(sum(s.base_minor_jpy) FILTER (WHERE t.type <> 'income' AND t.booked_on = $4::text::date), 0)::bigint
	FROM ledger_transactions t JOIN ledger_splits s ON s.transaction_id = t.id JOIN ledger_categories c ON c.id = s.category_id
	WHERE t.type IN ('expense', 'refund', 'income') AND ` + counted("t", 1) + ` AND ` + inMonth

// PacedClause는 지출 속도에 넣는 거래이다. 일회성 지출, 여행 지출, 정기 지출은 뺀다. 정기 지출은 예정액으로 따로 더한다.
const PacedClause = "NOT t.one_off AND t.trip_id IS NULL AND t.recurring_id IS NULL"

// everyday는 지출 속도에 넣는 변동 지출이다.
var everyday = spending("t", 1) + ` AND ` + PacedClause + ` AND c.cost_type = 'variable'`

// paceSQL은 거래마다 한 행이다. 평소의 10배가 넘는 거래를 빼려면 거래별 금액이 필요하다. 오늘보다 뒤의 거래는 속도에 넣지 않는다.
var paceSQL = `SELECT sum(s.base_minor_jpy)::bigint
	FROM ledger_transactions t JOIN ledger_splits s ON s.transaction_id = t.id JOIN ledger_categories c ON c.id = s.category_id
	WHERE ` + everyday + ` AND ` + inMonth + ` AND t.booked_on <= $4::text::date GROUP BY t.id`

// historySQL은 지난 3개월의 하루 변동 지출과 자료가 쌓인 달 수이다. 첫 지출 전의 날은 넣지 않고, 지출이 없는 날은 0이다.
// $2는 3개월 전, $3은 2개월 전, $4는 1개월 전, $5는 이번 달의 시작일이다.
var historySQL = `WITH daily AS (
		SELECT t.booked_on AS day, sum(s.base_minor_jpy) AS spent
		FROM ledger_transactions t JOIN ledger_splits s ON s.transaction_id = t.id JOIN ledger_categories c ON c.id = s.category_id
		WHERE ` + everyday + ` AND t.booked_on >= $2::text::date AND t.booked_on < $5::text::date GROUP BY t.booked_on
	), first AS (
		SELECT CASE WHEN EXISTS (SELECT 1 FROM ledger_transactions t JOIN ledger_splits s ON s.transaction_id = t.id JOIN ledger_categories c ON c.id = s.category_id
			WHERE ` + everyday + ` AND t.booked_on < $2::text::date) THEN $2::text::date ELSE (SELECT min(day) FROM daily) END AS day
	), span AS (
		SELECT day,
			CASE WHEN day <= $2::text::date THEN 3 WHEN day <= $3::text::date THEN 2 WHEN day <= $4::text::date THEN 1 ELSE 0 END AS months
		FROM first WHERE day IS NOT NULL
	)
	SELECT span.months, coalesce(d.spent, 0)::bigint
	FROM span CROSS JOIN LATERAL generate_series(0, $5::text::date - span.day - 1) AS n LEFT JOIN daily d ON d.day = span.day + n`

// hiddenSQL은 상대가 개인으로 둔 거래의 수만 센다. 금액이나 ID는 읽지 않는다.
const hiddenSQL = `SELECT count(*) FROM ledger_transactions t WHERE t.visible_to IS NOT NULL AND t.visible_to <> $1
	AND t.status <> 'voided' AND t.deleted_at IS NULL AND ` + inMonth

// reviewSQL은 확인할 영수증, 실패한 인식, 확인할 결제와 거래의 수이다. 한 거래에 붙은 항목은 한 번만 센다. 조건은 /review와 같다.
// 가계부의 건수이므로 예약, 방문, 일정의 장소는 세지 않는다.
var reviewSQL = `SELECT
	(SELECT count(*) FROM receipts r WHERE r.review_state IN ('needs_review', 'total_only') AND r.deleted_at IS NULL AND ` + kit.VisibleClause("r", 1) + `)
	+ (SELECT count(*) FROM receipt_scans s WHERE (s.state = 'failed' OR s.state IN ('queued', 'reading') AND s.updated_at < now() - interval '10 minutes')
		AND s.deleted_at IS NULL AND ` + kit.VisibleClause("s", 1) + `)
	+ (SELECT count(*) FROM ledger_captures c WHERE c.state = 'waiting' AND c.review_at IS NOT NULL AND ` + kit.VisibleClause("c", 1) + `
		AND NOT EXISTS (SELECT 1 FROM receipts r WHERE r.transaction_id = c.transaction_id AND r.deleted_at IS NULL
			AND r.review_state IN ('needs_review', 'total_only') AND ` + kit.VisibleClause("r", 1) + `))
	+ (SELECT count(*) FROM ledger_transactions t WHERE t.review_state = 'needs_review' AND ` + counted("t", 1) + `
		AND NOT EXISTS (SELECT 1 FROM receipts r WHERE r.transaction_id = t.id AND r.deleted_at IS NULL
			AND r.review_state IN ('needs_review', 'total_only') AND ` + kit.VisibleClause("r", 1) + `)
		AND NOT EXISTS (SELECT 1 FROM ledger_captures c WHERE c.transaction_id = t.id AND c.state = 'waiting' AND c.review_at IS NOT NULL
			AND ` + kit.VisibleClause("c", 1) + `))`

// booked는 비용을 확정한 예약이다. cost_state를 정하지 않은 기존 카드는 확정했거나 예약 번호가 있으면 예약으로 본다.
const booked = `k.deleted_at IS NULL AND k.cost_amount > 0 AND k.status NOT IN ('candidate', 'skipped')
	AND (k.cost_state = 'reserved' OR k.cost_state = 'estimated' AND (k.status = 'confirmed' OR coalesce(k.booking_ref, '') <> ''))`

// unpaid는 아직 거래로 바뀌지 않은 예약이다. 상대의 비공개 거래로 결제했는지는 알려 주지 않는다.
var unpaid = booked + ` AND NOT EXISTS (SELECT 1 FROM ledger_transactions t WHERE t.card_id = k.id AND ` + counted("t", 1) + `)`

// reservedAmount는 통화 하나의 예약 금액과 그날의 환율이다.
type reservedAmount struct {
	money.Money
	rate *app.DatedRate
}

// queueReserved는 예약 금액을 통화마다 더하고 환율을 함께 읽는다. $1은 조회하는 사람, $2는 환율의 기준일이다.
func queueReserved(batch *pgx.Batch, target *[]reservedAmount, where string, args ...any) {
	collectInto(batch, target, func(row pgx.CollectableRow) (reservedAmount, error) {
		var value reservedAmount
		var date *domain.Date
		var source, rate *string
		err := row.Scan(&value.Minor, &value.Currency, &date, &source, &rate)
		if err == nil && date != nil && source != nil && rate != nil {
			value.rate = &app.DatedRate{Currency: value.Currency, Date: *date, Source: *source, PerJPY: *rate}
		}
		return value, err
	}, `SELECT p.minor, p.currency, f.rate_date::text, f.source, trim_scale(f.rate)::text FROM (
			SELECT round(sum(k.cost_amount) * power(10::numeric, u.exponent))::bigint AS minor, u.code AS currency
			FROM plan_cards k JOIN trips tr ON tr.id = k.trip_id AND tr.deleted_at IS NULL
			JOIN currencies u ON u.code = coalesce(k.cost_currency, 'JPY') LEFT JOIN trip_days d ON d.id = k.day_id
			WHERE $1::text IS NOT NULL AND `+where+` GROUP BY u.code, u.exponent
		) p LEFT JOIN LATERAL (`+rateSQL("p.currency", "$2::text::date")+`) f ON true`, args...)
}

// reservedJPY는 통화마다 엔으로 바꿔 더한다. 환율을 고시하지 않는 통화의 예약은 계산할 수 없어 뺀다.
func reservedJPY(amounts []reservedAmount) (int64, error) {
	total := money.Money{Currency: money.BaseCurrency}
	for _, amount := range amounts {
		value := amount.Money
		if value.Currency != money.BaseCurrency {
			if amount.rate == nil {
				continue
			}
			price, err := amount.rate.Price()
			if err != nil {
				return 0, fmt.Errorf("예약 금액의 환율: %w", err)
			}
			if value, err = value.ToJPY(price, 0); err != nil {
				return 0, errors.Join(domain.ErrValidation, err)
			}
		}
		var err error
		if total, err = total.Add(value); err != nil {
			return 0, errors.Join(domain.ErrValidation, err)
		}
	}
	return total.Minor, nil
}

// MonthFigures는 월 요약의 합계를 한 번의 왕복으로 읽는다.
func (r Repository) MonthFigures(ctx context.Context, userSub string, period app.MonthRange) (app.MonthFigures, error) {
	from, to, today := string(period.From), string(period.To), string(period.Today)
	var figures app.MonthFigures
	var pace []int64
	var reserved []reservedAmount
	type historyDay struct {
		months int
		spent  int64
	}
	var history []historyDay
	batch := &pgx.Batch{}
	batch.Queue(monthTotalsSQL, userSub, from, to, today).QueryRow(func(row pgx.Row) error {
		return row.Scan(&figures.IncomeJPY, &figures.ExpenseJPY, &figures.FixedJPY, &figures.VariableJPY, &figures.SpentTodayJPY)
	})
	collectInto(batch, &pace, pgx.RowTo[int64], paceSQL, userSub, from, to, today)
	collectInto(batch, &history, func(row pgx.CollectableRow) (historyDay, error) {
		var value historyDay
		err := row.Scan(&value.months, &value.spent)
		return value, err
	}, historySQL, userSub, string(period.HistoryFrom), string(period.TwoMonthsAgo()), string(period.PreviousFrom), from)
	collectInto(batch, &figures.Categories, scanCategory, categoriesSQL(
		`b.kind = 'monthly' AND b.month = date_trunc('month', $2::text::date::timestamp)::date`,
		`t.booked_on BETWEEN $4::text::date AND $3::text::date`, `t.booked_on >= $2::text::date`), userSub, from, to, string(period.PreviousFrom))
	collectInto(batch, &figures.Days, scanDay, daysSQL(inMonth), userSub, from, to)
	collectInto(batch, &figures.People, scanPerson, peopleSQL(inMonth), userSub, from, to)
	batch.Queue(hiddenSQL, userSub, from, to).QueryRow(func(row pgx.Row) error { return row.Scan(&figures.HiddenCount) })
	batch.Queue(reviewSQL, userSub).QueryRow(func(row pgx.Row) error { return row.Scan(&figures.ReviewCount) })
	queueReserved(batch, &reserved, unpaid+` AND coalesce(d.travel_date, (k.start_at AT TIME ZONE k.timezone)::date, tr.start_date)
		BETWEEN $3::text::date AND $4::text::date`, userSub, today, from, to)
	if err := r.send(ctx, batch); err != nil {
		return app.MonthFigures{}, err
	}
	for _, day := range history {
		figures.HistoryMonths = day.months
		figures.DailyVariable = append(figures.DailyVariable, day.spent)
	}
	var err error
	if figures.PaceVariableJPY, err = everydayTotal(pace, figures.DailyVariable); err != nil {
		return app.MonthFigures{}, err
	}
	figures.ReservedJPY, err = reservedJPY(reserved)
	return figures, err
}

// WeekFigures는 7일의 합계를 한 번의 왕복으로 읽는다. PreviousJPY는 바로 앞 7일이고, 분류에 상위 분류의 합계를 넣지 않는다.
func (r Repository) WeekFigures(ctx context.Context, userSub string, from, to, previousFrom domain.Date) (app.MonthFigures, error) {
	var figures app.MonthFigures
	batch := &pgx.Batch{}
	collectInto(batch, &figures.Categories, scanCategory, categoriesSQL("false", `t.booked_on BETWEEN $4::text::date AND $3::text::date`,
		`t.booked_on >= $2::text::date`), userSub, string(from), string(to), string(previousFrom))
	collectInto(batch, &figures.Days, scanDay, daysSQL(inMonth), userSub, string(from), string(to))
	batch.Queue(hiddenSQL, userSub, string(from), string(to)).QueryRow(func(row pgx.Row) error { return row.Scan(&figures.HiddenCount) })
	batch.Queue(reviewSQL, userSub).QueryRow(func(row pgx.Row) error { return row.Scan(&figures.ReviewCount) })
	return figures, r.send(ctx, batch)
}

// everydayTotal은 평소 하루 변동 지출 중앙값의 10배가 넘는 거래를 빼고 더한다.
func everydayTotal(amounts, daily []int64) (int64, error) {
	median := money.Median(daily)
	total := money.Money{Currency: money.BaseCurrency}
	for _, amount := range amounts {
		if money.IsOneOff(amount, median) {
			continue
		}
		var err error
		if total, err = total.Add(money.Money{Minor: amount, Currency: money.BaseCurrency}); err != nil {
			return 0, errors.Join(domain.ErrValidation, err)
		}
	}
	return total.Minor, nil
}
