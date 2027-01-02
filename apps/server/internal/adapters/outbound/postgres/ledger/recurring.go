// 정기 지출과 후보의 SQL.

package ledger

import (
	"context"
	"strconv"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

var _ app.PlanRepo = Repository{}

// planNoDate는 날짜가 없는 항목을 목록의 끝에 두는 값이다.
const planNoDate = "9999-12-31"

// planList는 날짜가 이른 순서의 목록이다. date는 비어 있을 수 있는 날짜 열이다.
func planList[T any](ctx context.Context, r Repository, source SyncSource[T], c conditions, page ports.PageRequest, date string, position func(T) kit.DateCursor) (ports.Page[T], error) {
	limit, cursor, err := kit.CursorParams[kit.DateCursor](page)
	if err != nil {
		return ports.Page[T]{}, err
	}
	c.args[0] = limit + 1
	order := "coalesce(" + date + ",'" + planNoDate + "'::date)"
	if cursor != nil {
		c.args = append(c.args, string(cursor.On))
		at := len(c.args)
		c.add("("+order+",r.id)>($"+strconv.Itoa(at)+"::text::date,?)", cursor.ID)
	}
	rows, err := r.DB(ctx).Query(ctx, "SELECT "+source.Columns+" FROM "+source.From+c.where()+" ORDER BY "+order+",r.id LIMIT $1", c.args...)
	items, err := collect(rows, err, source.Scan)
	if err != nil {
		return ports.Page[T]{}, err
	}
	return kit.MakeCursorPage(items, limit, position)
}

func planCursor(on *domain.Date, id domain.ID) kit.DateCursor {
	if on == nil {
		return kit.DateCursor{On: planNoDate, ID: id}
	}
	return kit.DateCursor{On: *on, ID: id}
}

func (r Repository) RecurringRules(ctx context.Context, userSub string, query app.RecurringQuery) (ports.Page[app.RecurringRule], error) {
	c := conditions{args: []any{nil, userSub}, parts: []string{kit.VisibleClause("r", viewerParam)}}
	if !query.IncludeClosed {
		c.parts = append(c.parts, "r.next_on IS NOT NULL")
	}
	return planList(ctx, r, RecurringSync, c, query.PageRequest, "r.next_on", func(v app.RecurringRule) kit.DateCursor { return planCursor(v.NextOn, v.ID) })
}

func (r Repository) RecurringRule(ctx context.Context, userSub string, id domain.ID) (app.RecurringRule, error) {
	return ScanRecurring(r.DB(ctx).QueryRow(ctx, "SELECT "+recurringColumns+" FROM recurring_rules r WHERE r.id=$1 AND "+kit.VisibleClause("r", viewerParam), id, userSub))
}

// LockRecurringRule은 잠근 뒤에 새 문장으로 읽는다. 한 문장으로 하면 기다리는 동안 저장한 거래의 금액이 옛 값으로 읽힌다.
func (r Repository) LockRecurringRule(ctx context.Context, userSub string, id domain.ID) (app.RecurringRule, error) {
	var locked domain.ID
	if err := r.DB(ctx).QueryRow(ctx, "SELECT r.id FROM recurring_rules r WHERE r.id=$1 AND "+kit.VisibleClause("r", viewerParam)+" FOR UPDATE", id, userSub).Scan(&locked); err != nil {
		return app.RecurringRule{}, kit.DatabaseError(err)
	}
	return r.RecurringRule(ctx, userSub, id)
}

func (r Repository) SaveRecurringRule(ctx context.Context, userSub string, v app.RecurringRule, expected int) (app.RecurringRule, error) {
	db := r.DB(ctx)
	args := []any{v.ID, userSub, v.Name, v.RRule, v.AccountID, v.ToAccountID, v.CategoryID, v.Amount.Minor, v.Amount.Currency, v.ToleranceBps,
		v.HolidayShift, v.Scope, v.AutoPost, (*string)(v.NextOn), (*string)(v.EndedOn)}
	if expected == 0 {
		return ScanRecurring(db.QueryRow(ctx, `INSERT INTO recurring_rules AS r (id,created_by,name,rrule,account_id,to_account_id,category_id,amount_minor,currency,
			tolerance_bps,holiday_shift,scope,auto_post,next_on,ended_on,type,timezone,merchant_id)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14::text::date,$15::text::date,$16,$17,$18) RETURNING `+recurringColumns,
			append(args, v.Type, v.Timezone, v.MerchantID)...))
	}
	return kit.UpdateVersion(ctx, db, ScanRecurring, `UPDATE recurring_rules r SET name=$3,rrule=$4,account_id=$5,
		to_account_id=CASE WHEN $6::uuid IS NULL AND EXISTS (SELECT 1 FROM ledger_accounts p
			WHERE p.id=r.to_account_id AND NOT `+kit.VisibleClause("p", viewerParam)+`) THEN r.to_account_id ELSE $6::uuid END,
		category_id=$7,amount_minor=$8,currency=$9,tolerance_bps=$10,holiday_shift=$11,scope=$12,auto_post=$13,next_on=$14::text::date,ended_on=$15::text::date,
		version=version+1,updated_at=now() WHERE r.id=$1 AND r.version=$16 AND `+kit.VisibleClause("r", viewerParam)+` RETURNING `+recurringColumns,
		"SELECT version FROM recurring_rules WHERE id=$1", append(args, expected)...)
}

// DueRecurringRules는 계정의 주인을, 공동 계정이면 만든 사람을 함께 반환한다. 작업에만 쓰며 내용은 읽지 않는다.
func (r Repository) DueRecurringRules(ctx context.Context, today domain.Date) ([]app.PlanTarget, error) {
	rows, err := r.DB(ctx).Query(ctx, `SELECT r.id,coalesce(r.visible_to,r.created_by) FROM recurring_rules r
		WHERE r.next_on<=$1::text::date ORDER BY r.next_on,r.id`, string(today))
	return collect(rows, err, func(row pgx.Row) (app.PlanTarget, error) {
		var v app.PlanTarget
		err := row.Scan(&v.ID, &v.UserSub)
		return v, err
	})
}

// RecurringOccurrence는 휴지통과 상대의 비공개 거래도 있는 회차로 센다. 같은 회차를 다시 만들면 고유 조건에 걸린다.
func (r Repository) RecurringOccurrence(ctx context.Context, userSub string, id domain.ID, on domain.Date) (app.RecurringOccurrence, error) {
	rows, err := r.DB(ctx).Query(ctx, `SELECT CASE WHEN t.deleted_at IS NULL AND `+kit.VisibleClause("t", viewerParam)+` THEN t.id END
		FROM ledger_transactions t WHERE t.recurring_id=$1 AND t.recurring_on=$3::text::date`, id, userSub, string(on))
	found, err := collect(rows, err, func(row pgx.Row) (*domain.ID, error) {
		var id *domain.ID
		err := row.Scan(&id)
		return id, err
	})
	if err != nil || len(found) == 0 {
		return app.RecurringOccurrence{}, err
	}
	return app.RecurringOccurrence{Exists: true, TransactionID: found[0]}, nil
}

func (r Repository) LastRecurringOn(ctx context.Context, id domain.ID) (*domain.Date, error) {
	var last *domain.Date
	err := r.DB(ctx).QueryRow(ctx, "SELECT max(t.recurring_on)::text FROM ledger_transactions t WHERE t.recurring_id=$1", id).Scan(&last)
	return last, kit.DatabaseError(err)
}

func (r Repository) RecurringHistory(ctx context.Context, userSub string, since domain.Date) ([]app.RecurringHistory, error) {
	rows, err := r.DB(ctx).Query(ctx, `SELECT t.id,t.merchant_id,m.name,t.total_minor,t.currency,t.booked_on::text
		FROM ledger_transactions t INNER JOIN merchants m ON m.id=t.merchant_id
		WHERE t.type='expense' AND t.status='posted' AND t.deleted_at IS NULL AND t.recurring_id IS NULL AND t.booked_on>=$1::text::date AND `+kit.VisibleClause("t", viewerParam)+`
			AND NOT EXISTS (SELECT 1 FROM recurring_dismissals d WHERE d.merchant_id=t.merchant_id)
			AND NOT EXISTS (SELECT 1 FROM recurring_rules r WHERE r.merchant_id=t.merchant_id AND r.next_on IS NOT NULL AND `+kit.VisibleClause("r", viewerParam)+`)
		ORDER BY t.merchant_id,t.currency,t.booked_on DESC,t.id DESC`, string(since), userSub)
	return collect(rows, err, func(row pgx.Row) (app.RecurringHistory, error) {
		var v app.RecurringHistory
		err := row.Scan(&v.TransactionID, &v.MerchantID, &v.Name, &v.Amount.Minor, &v.Amount.Currency, &v.BookedOn)
		return v, err
	})
}

func (r Repository) DismissRecurring(ctx context.Context, userSub string, merchantID domain.ID) error {
	_, err := r.DB(ctx).Exec(ctx, "INSERT INTO recurring_dismissals (merchant_id,dismissed_by) VALUES ($1,$2) ON CONFLICT (merchant_id) DO NOTHING", merchantID, userSub)
	return kit.DatabaseError(err)
}

// 나갈 금액의 열 순서는 scanUpcoming과 같다. 모두 $1은 시작일, $2는 조회하는 사람, $3은 마지막 날이다.
var (
	// 작업이 만들어 둔 거래이다. 규칙의 계정을 볼 수 없으면 공동 거래여도 뺀다.
	upcomingPending = `SELECT 'recurring',r.id,r.name,t.recurring_on::text,t.total_minor,t.currency,t.base_minor_jpy,true,r.account_id,t.type,t.scope,t.id
		FROM ledger_transactions t INNER JOIN recurring_rules r ON r.id=t.recurring_id
		WHERE t.status='pending' AND t.deleted_at IS NULL AND t.recurring_on BETWEEN $1::text::date AND $3::text::date
			AND ` + kit.VisibleClause("t", viewerParam) + ` AND ` + kit.VisibleClause("r", viewerParam)
	upcomingStatements = `SELECT 'card',r.id,a.name,r.due_on::text,coalesce(r.billed_minor,` + statementExpected + `),a.currency,0::bigint,r.billed_minor IS NULL,
			r.account_id,'transfer',CASE WHEN a.owner_sub IS NULL THEN 'shared' ELSE 'personal' END,NULL::uuid
		FROM card_statements r INNER JOIN ledger_accounts a ON a.id=r.account_id
		WHERE r.state<>'paid' AND r.due_on BETWEEN $1::text::date AND $3::text::date
			AND ` + kit.VisibleClause("r", viewerParam) + ` AND ` + kit.VisibleClause("a", viewerParam)
	// 카드 대금에 넣은 회차는 카드 대금으로만 나온다.
	upcomingInstallments = `SELECT 'installment',t.id,coalesce((SELECT m.name FROM merchants m WHERE m.id=t.merchant_id),t.merchant_text,a.name),h.due_on::text,
			h.principal_minor+CASE WHEN h.fee_transaction_id IS NULL THEN h.fee_minor ELSE 0 END,a.currency,0::bigint,false,q.account_id,'expense',t.scope,NULL::uuid
		FROM installment_charges h INNER JOIN installment_plans q ON q.id=h.plan_id INNER JOIN ledger_transactions t ON t.id=q.purchase_transaction_id
			INNER JOIN ledger_accounts a ON a.id=q.account_id
		WHERE h.statement_id IS NULL AND h.due_on BETWEEN $1::text::date AND $3::text::date AND t.deleted_at IS NULL AND t.status<>'voided'
			AND ` + kit.VisibleClause("t", viewerParam) + ` AND ` + kit.VisibleClause("a", viewerParam) + ` AND (a.visibility<>'balance_only' OR a.owner_sub=$2)`
	upcomingRules = "SELECT " + recurringColumns + " FROM recurring_rules r WHERE r.next_on<=$1::text::date AND " + kit.VisibleClause("r", viewerParam)
)

func scanUpcoming(row pgx.Row) (app.UpcomingItem, error) {
	var v app.UpcomingItem
	err := row.Scan(&v.Kind, &v.RefID, &v.Name, &v.DueOn, &v.Amount.Minor, &v.Amount.Currency, &v.BaseJPY, &v.Estimated, &v.AccountID, &v.Type, &v.Scope, &v.TransactionID)
	return v, kit.DatabaseError(err)
}

// UpcomingFigures는 네 조회를 한 번에 보낸다.
func (r Repository) UpcomingFigures(ctx context.Context, userSub string, from, to domain.Date) (app.UpcomingFigures, error) {
	batch := new(pgx.Batch)
	for _, sql := range []string{upcomingPending, upcomingStatements, upcomingInstallments} {
		batch.Queue(sql, string(from), userSub, string(to))
	}
	batch.Queue(upcomingRules, string(to), userSub)
	results := r.DB(ctx).SendBatch(ctx, batch)
	defer func() { _ = results.Close() }()
	var figures app.UpcomingFigures
	for range 3 {
		rows, err := results.Query()
		items, err := collect(rows, err, scanUpcoming)
		if err != nil {
			return app.UpcomingFigures{}, err
		}
		figures.Items = append(figures.Items, items...)
	}
	rows, err := results.Query()
	figures.Rules, err = collect(rows, err, ScanRecurring)
	return figures, err
}
