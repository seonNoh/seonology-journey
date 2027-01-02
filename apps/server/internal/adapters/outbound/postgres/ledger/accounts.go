package ledger

import (
	"context"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/notices"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

var _ app.AccountRepo = Repository{}

func (r Repository) Accounts(ctx context.Context, userSub string, query app.AccountQuery) (ports.Page[app.Account], error) {
	limit, cursor, err := kit.CursorParams[kit.OrderCursor](query.PageRequest)
	if err != nil {
		return ports.Page[app.Account]{}, err
	}
	c := conditions{args: []any{limit + 1, userSub}, parts: []string{kit.VisibleClause("r", viewerParam)}}
	if !query.IncludeClosed {
		c.parts = append(c.parts, "r.closed_at IS NULL")
	}
	if cursor != nil {
		c.after("r.sort_order,r.id", cursor.Order, cursor.ID)
	}
	rows, err := r.DB(ctx).Query(ctx, "SELECT "+accountColumns+" FROM ledger_accounts r"+c.where()+" ORDER BY r.sort_order,r.id LIMIT $1", c.args...)
	items, err := collect(rows, err, ScanAccount)
	if err != nil {
		return ports.Page[app.Account]{}, err
	}
	return kit.MakeCursorPage(items, limit, func(v app.Account) kit.OrderCursor { return kit.OrderCursor{Order: int64(v.SortOrder), ID: v.ID} })
}

func (r Repository) AccountsByID(ctx context.Context, userSub string, ids []domain.ID) (map[domain.ID]app.Account, error) {
	rows, err := r.DB(ctx).Query(ctx, "SELECT "+accountColumns+" FROM ledger_accounts r WHERE r.id=ANY($1::uuid[]) AND "+kit.VisibleClause("r", viewerParam), ids, userSub)
	values, err := collect(rows, err, ScanAccount)
	return byID(values, func(v app.Account) domain.ID { return v.ID }), err
}

// SaveAccount의 UPDATE는 조회할 때 가린 출금 계정(상대의 비공개 계정)을 지우지 않는다.
func (r Repository) SaveAccount(ctx context.Context, userSub string, v app.Account, expected int) (app.Account, error) {
	db := r.DB(ctx)
	args := []any{v.ID, userSub, v.Name, v.Visibility, v.InNetWorth, v.Issuer, v.Mask, v.ClosingDay, v.PaymentDay, v.PaymentMonthOffset,
		v.SettleAccountID, v.FXFeeBps, v.PointRate, v.SortOrder, (*string)(v.ClosedAt)}
	if expected == 0 {
		return ScanAccount(db.QueryRow(ctx, `INSERT INTO ledger_accounts AS r (id,name,visibility,in_net_worth,issuer,mask,closing_day,payment_day,
			payment_month_offset,settle_account_id,fx_fee_bps,point_rate,sort_order,closed_at,kind,currency,owner_sub)
			VALUES ($1,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13::text::numeric,$14,$15::text::date,$16,$17,$18)
			RETURNING `+accountColumns, append(args, v.Kind, v.Currency, v.OwnerSub)...))
	}
	return kit.UpdateVersion(ctx, db, ScanAccount, `UPDATE ledger_accounts r SET name=$3,visibility=$4,in_net_worth=$5,issuer=$6,mask=$7,closing_day=$8,
		payment_day=$9,payment_month_offset=$10,settle_account_id=CASE WHEN $11::uuid IS NULL AND EXISTS (SELECT 1 FROM ledger_accounts p
			WHERE p.id=r.settle_account_id AND NOT `+kit.VisibleClause("p", viewerParam)+`) THEN r.settle_account_id ELSE $11::uuid END,
		fx_fee_bps=$12,point_rate=$13::text::numeric,sort_order=$14,closed_at=$15::text::date,version=version+1,updated_at=now()
		WHERE r.id=$1 AND r.version=$16 AND `+kit.VisibleClause("r", viewerParam)+` RETURNING `+accountColumns,
		"SELECT version FROM ledger_accounts WHERE id=$1", append(args, expected)...)
}

// TouchAccounts는 FOR NO KEY UPDATE로 잠근다. ledger_entries를 넣을 때 외래키가 거는 잠금과 충돌하지 않는다.
func (r Repository) TouchAccounts(ctx context.Context, _ string, ids []domain.ID) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := r.DB(ctx).Exec(ctx, `WITH locked AS MATERIALIZED (
			SELECT id FROM ledger_accounts WHERE id=ANY($1::uuid[]) ORDER BY id FOR NO KEY UPDATE)
		UPDATE ledger_accounts r SET updated_at=now() FROM (SELECT id FROM locked ORDER BY id) l WHERE r.id=l.id`, ids)
	return kit.DatabaseError(err)
}

// AccountAudienceChanged의 알림은 중복 키에 들어 있는 정기 지출과 카드 대금의 ID로 찾는다. 알림에는 계정을 가리키는 열이 없다.
// 공개 범위가 바뀐 계정의 정기 지출과 카드 대금의 version은 journey_account_visibility 트리거가 올린다.
func (r Repository) AccountAudienceChanged(ctx context.Context, _ string, v app.Account) error {
	batch := new(pgx.Batch)
	if v.Visibility != app.VisibilityShared {
		batch.Queue("UPDATE recurring_rules SET scope='personal',version=version+1,updated_at=now() WHERE account_id=$1 AND scope<>'personal'", v.ID)
		batch.Queue(`DELETE FROM notifications n USING (
				SELECT $3::text||':'||u.id||':' AS prefix FROM recurring_rules u WHERE u.account_id=$1
				UNION ALL SELECT $4::text||':'||s.id||':' FROM card_statements s WHERE s.account_id=$1) x
			WHERE n.user_sub<>$2 AND n.kind IN ($3,$4) AND starts_with(n.dedup_key,x.prefix)`,
			v.ID, v.OwnerSub, string(notices.KindRecurringDue), string(notices.KindCardStatementDue))
	}
	batch.Queue("UPDATE savings_goals SET version=version+1,updated_at=now() WHERE account_id=$1", v.ID)
	batch.Queue("UPDATE recurring_rules SET version=version+1,updated_at=now() WHERE to_account_id=$1 AND account_id<>$1", v.ID)
	// 거래를 고치는 쪽은 거래, 계정 순서로 잠근다. 잠긴 거래는 그쪽이 version을 올리므로 건너뛰어야 교착되지 않는다.
	batch.Queue(`UPDATE ledger_transactions r SET version=version+1,updated_at=now() WHERE r.id IN (SELECT t.id FROM ledger_transactions t
		INNER JOIN installment_plans q ON q.purchase_transaction_id=t.id WHERE q.account_id=$1 ORDER BY t.id FOR UPDATE OF t SKIP LOCKED)`, v.ID)
	return runBatch(ctx, r.DB(ctx), batch, nil)
}

func (r Repository) BalanceOn(ctx context.Context, userSub string, id domain.ID, on domain.Date) (int64, error) {
	var balance int64
	err := r.DB(ctx).QueryRow(ctx, `SELECT coalesce((SELECT sum(e.amount_minor) FROM ledger_entries e
			INNER JOIN ledger_transactions t ON t.id=e.transaction_id
			WHERE e.account_id=r.id AND t.deleted_at IS NULL AND t.status<>'voided' AND t.booked_on<=$3::text::date),0)::bigint
		FROM ledger_accounts r WHERE r.id=$1 AND `+kit.VisibleClause("r", viewerParam), id, userSub, string(on)).Scan(&balance)
	return balance, kit.DatabaseError(err)
}

func (r Repository) SaveSnapshot(ctx context.Context, userSub string, v app.Snapshot) error {
	tag, err := r.DB(ctx).Exec(ctx, `INSERT INTO balance_snapshots (account_id,on_date,balance_minor,market_value_minor,base_minor_jpy,source)
		SELECT r.id,$3::text::date,$4::bigint,$5::bigint,$6::bigint,'user' FROM ledger_accounts r WHERE r.id=$1 AND `+kit.VisibleClause("r", viewerParam)+`
		ON CONFLICT (account_id,on_date) DO UPDATE SET balance_minor=excluded.balance_minor,market_value_minor=excluded.market_value_minor,
			base_minor_jpy=excluded.base_minor_jpy,source=excluded.source`,
		v.AccountID, userSub, string(v.On), v.BalanceMinor, v.MarketValueMinor, v.BaseJPY)
	if err == nil && tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return kit.DatabaseError(err)
}
