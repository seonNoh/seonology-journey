package ledger

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
)

var _ app.TransactionRepo = Repository{}

func (r Repository) Transaction(ctx context.Context, userSub string, id domain.ID) (app.Transaction, error) {
	return ScanTransaction(r.DB(ctx).QueryRow(ctx, "SELECT "+transactionColumns+" FROM ledger_transactions r WHERE r.id=$1 AND r.deleted_at IS NULL AND "+
		kit.VisibleClause("r", viewerParam), id, userSub))
}

// period는 기간, 여행, 휴지통 조건이다. 제외 건수에는 이 조건만 쓴다.
// 검색어나 분류로 제외 건수를 거르면 건수의 변화로 상대의 개인 거래를 짐작할 수 있다.
func (c *conditions) period(query app.TransactionQuery) {
	if query.Deleted {
		c.parts = append(c.parts, "r.deleted_at IS NOT NULL")
	} else {
		c.parts = append(c.parts, "r.deleted_at IS NULL")
	}
	if query.From != nil {
		c.add("r.booked_on>=?::text::date", string(*query.From))
	}
	if query.To != nil {
		c.add("r.booked_on<=?::text::date", string(*query.To))
	}
	if query.TripID != nil {
		c.add("r.trip_id=?", *query.TripID)
	}
}

// inCategory는 상위 분류를 고르면 하위 분류도 찾는다.
const inCategory = "s.category_id IN (SELECT g.id FROM ledger_categories g WHERE g.id=? OR g.parent_id=?)"

// jointPayer는 공동 계정에서 낸 거래를 찾는 payer의 값이다.
const jointPayer = "shared"

// filter는 볼 수 있는 거래에 적용하는 나머지 조건이다. viewer는 조회하는 사람의 자리이다.
func (c *conditions) filter(query app.TransactionQuery, viewer int) {
	c.parts = append(c.parts, kit.VisibleClause("r", viewer))
	c.period(query)
	if query.Type != nil {
		c.add("r.type=?", *query.Type)
	}
	if query.CategoryID != nil {
		c.add("EXISTS (SELECT 1 FROM ledger_splits s WHERE s.transaction_id=r.id AND "+inCategory+")", *query.CategoryID)
	}
	if query.AccountID != nil {
		c.add("EXISTS (SELECT 1 FROM ledger_entries e WHERE e.transaction_id=r.id AND e.account_id=?)", *query.AccountID)
	}
	if query.PlaceID != nil {
		c.add("r.place_id=?", *query.PlaceID)
	}
	if query.PayerSub != nil && *query.PayerSub != "" {
		c.add("EXISTS (SELECT 1 FROM ledger_entries e INNER JOIN ledger_accounts a ON a.id=e.account_id WHERE e.transaction_id=r.id AND coalesce(a.owner_sub,'"+
			jointPayer+"')=?)", *query.PayerSub)
	}
	if query.ReviewState != nil {
		c.add("r.review_state=?", *query.ReviewState)
	}
	if query.MinJPY != nil {
		c.add("r.base_minor_jpy>=?", *query.MinJPY)
	}
	if query.HasWarranty {
		c.parts = append(c.parts, "r.warranty_until>=(now() AT TIME ZONE 'Asia/Tokyo')::date", "r.status<>'voided'")
	}
	if query.Q == "" {
		return
	}
	norm := money.NormalizeMerchant(query.Q)
	if norm == "" {
		norm = query.Q
	}
	c.args = append(c.args, likePattern(query.Q), likePattern(norm))
	raw, clean := len(c.args)-1, len(c.args)
	c.parts = append(c.parts, fmt.Sprintf(`((coalesce(r.merchant_text,'') || ' ' || coalesce(r.note,'')) ILIKE $%[1]d
		OR EXISTS (SELECT 1 FROM unnest(r.tags) AS tag WHERE tag ILIKE $%[1]d)
		OR EXISTS (SELECT 1 FROM merchants m WHERE m.id=r.merchant_id AND (m.name ILIKE $%[1]d OR m.name_ko ILIKE $%[1]d OR m.name_norm LIKE $%[2]d
			OR EXISTS (SELECT 1 FROM merchant_aliases a WHERE a.merchant_id=m.id AND a.alias_norm LIKE $%[2]d)))
		OR EXISTS (SELECT 1 FROM receipts p INNER JOIN receipt_items i ON i.receipt_id=p.id
			WHERE p.transaction_id=r.id AND p.deleted_at IS NULL AND %[3]s
				AND ((i.name_norm || ' ' || coalesce(i.name_ko,'')) ILIKE $%[1]d OR i.name_norm LIKE $%[2]d)))`, raw, clean, kit.VisibleClause("p", viewer)))
}

// totalsSQL은 쪽을 나누기 전의 합계이다. 분류로 거르면 그 분류에 해당하는 금액만 더한다. $1이 조회하는 사람이다.
func totalsSQL(userSub string, query app.TransactionQuery) (string, []any) {
	c := conditions{args: []any{userSub}}
	c.filter(query, 1)
	split := ""
	if query.CategoryID != nil {
		one := conditions{args: c.args}
		one.add(" AND "+inCategory, *query.CategoryID)
		split, c.args = one.parts[0], one.args
	}
	return `SELECT count(*),
		coalesce(sum(v.jpy) FILTER (WHERE r.type IN ('expense','refund') AND r.status<>'voided'),0)::bigint,
		coalesce(-sum(v.jpy) FILTER (WHERE r.type='income' AND r.status<>'voided'),0)::bigint
		FROM ledger_transactions r CROSS JOIN LATERAL
			(SELECT sum(s.base_minor_jpy) AS jpy FROM ledger_splits s WHERE s.transaction_id=r.id` + split + `) v` + c.where(), c.args
}

// hiddenCountSQL은 상대가 개인으로 둔 거래의 수이다. 이 SQL만 볼 수 없는 거래를 세며 다른 값은 읽지 않는다.
func hiddenCountSQL(userSub string, query app.TransactionQuery) (string, []any) {
	c := conditions{args: []any{userSub}, parts: []string{"NOT " + kit.VisibleClause("r", 1), "r.status<>'voided'"}}
	c.period(query)
	return "SELECT count(*) FROM ledger_transactions r" + c.where(), c.args
}

func listSQL(userSub string, query app.TransactionQuery, limit int, cursor *kit.DateCursor) (string, []any) {
	c := conditions{args: []any{limit + 1, userSub}}
	c.filter(query, viewerParam)
	after, order := "(r.booked_on,r.id)<", "r.booked_on DESC,r.id DESC"
	if query.HasWarranty {
		after, order = "(r.warranty_until,r.id)>", "r.warranty_until,r.id"
	}
	if cursor != nil {
		c.args = append(c.args, string(cursor.On), cursor.ID)
		c.parts = append(c.parts, fmt.Sprintf("%s($%d::text::date,$%d)", after, len(c.args)-1, len(c.args)))
	}
	return "SELECT " + transactionColumns + " FROM ledger_transactions r" + c.where() + " ORDER BY " + order + " LIMIT $1", c.args
}

// Transactions는 목록, 합계, 제외 건수를 한 번에 보낸다.
func (r Repository) Transactions(ctx context.Context, userSub string, query app.TransactionQuery) (app.TransactionPage, error) {
	limit, cursor, err := kit.CursorParams[kit.DateCursor](query.PageRequest)
	if err != nil {
		return app.TransactionPage{}, err
	}
	batch := new(pgx.Batch)
	for _, build := range []func(string, app.TransactionQuery) (string, []any){totalsSQL, hiddenCountSQL} {
		sql, args := build(userSub, query)
		batch.Queue(sql, args...)
	}
	sql, args := listSQL(userSub, query, limit, cursor)
	batch.Queue(sql, args...)

	var page app.TransactionPage
	results := r.DB(ctx).SendBatch(ctx, batch)
	defer func() { _ = results.Close() }()
	totals := &page.Totals
	if err := results.QueryRow().Scan(&totals.Count, &totals.ExpenseJPY, &totals.IncomeJPY); err != nil {
		return app.TransactionPage{}, kit.DatabaseError(err)
	}
	if err := results.QueryRow().Scan(&totals.HiddenCount); err != nil {
		return app.TransactionPage{}, kit.DatabaseError(err)
	}
	rows, err := results.Query()
	items, err := collect(rows, err, ScanTransaction)
	if err != nil {
		return app.TransactionPage{}, err
	}
	cut, err := kit.MakeCursorPage(items, limit, func(v app.Transaction) kit.DateCursor {
		if query.HasWarranty && v.WarrantyUntil != nil {
			return kit.DateCursor{On: *v.WarrantyUntil, ID: v.ID}
		}
		return kit.DateCursor{On: v.BookedOn, ID: v.ID}
	})
	page.Items, page.NextCursor = cut.Items, cut.NextCursor
	return page, err
}

// LockTransactions는 잠근 뒤에 새 문장으로 읽는다. 한 문장으로 하면 기다리는 동안 바뀐 줄과 분담이 옛 값으로 읽힌다.
func (r Repository) LockTransactions(ctx context.Context, userSub string, ids []domain.ID) ([]app.Transaction, error) {
	batch := new(pgx.Batch)
	batch.Queue("SELECT r.id FROM ledger_transactions r WHERE r.id=ANY($1::uuid[]) AND "+kit.VisibleClause("r", viewerParam)+" ORDER BY r.id FOR UPDATE", ids, userSub)
	batch.Queue("SELECT "+transactionColumns+" FROM ledger_transactions r WHERE r.id=ANY($1::uuid[]) AND "+kit.VisibleClause("r", viewerParam)+" ORDER BY r.id", ids, userSub)
	var items []app.Transaction
	err := runBatch(ctx, r.DB(ctx), batch, func(results pgx.BatchResults) error {
		rows, err := results.Query()
		items, err = collect(rows, err, ScanTransaction)
		return err
	})
	return items, err
}

// SaveTransaction은 거래를 먼저 저장해 버전을 확인한 뒤 줄, 분담, 첨부를 바꾼다.
// 줄은 지우고 다시 넣지 않는다. 카드 대금과의 연결과 정산한 금액이 남아 있어야 한다.
func (r Repository) SaveTransaction(ctx context.Context, userSub string, v app.Transaction, expected int) (app.Transaction, error) {
	db := r.DB(ctx)
	if err := r.saveHeader(ctx, db, userSub, v, expected); err != nil {
		return app.Transaction{}, err
	}
	batch := new(pgx.Batch)
	entries, splits, members := make([]domain.ID, len(v.Entries)), make([]domain.ID, len(v.Splits)), make([]string, len(v.Shares))
	for i, entry := range v.Entries {
		entries[i] = entry.ID
	}
	for i, split := range v.Splits {
		splits[i] = split.ID
	}
	for i, share := range v.Shares {
		members[i] = share.UserSub
	}
	media := v.MediaIDs
	if media == nil {
		media = []domain.ID{}
	}
	batch.Queue("DELETE FROM ledger_entries WHERE transaction_id=$1 AND id<>ALL($2::uuid[])", v.ID, entries)
	batch.Queue("DELETE FROM ledger_splits WHERE transaction_id=$1 AND id<>ALL($2::uuid[])", v.ID, splits)
	batch.Queue("DELETE FROM ledger_shares WHERE transaction_id=$1 AND user_sub<>ALL($2::text[])", v.ID, members)
	// 휴지통에 있는 사진은 조회 결과에 없으므로 연결을 지우지 않는다. 되살리면 다시 나온다.
	batch.Queue(`DELETE FROM ledger_attachments x USING media_items i WHERE x.transaction_id=$1 AND i.id=x.media_id AND i.deleted_at IS NULL
		AND x.media_id<>ALL($2::uuid[])`, v.ID, media)
	for _, entry := range v.Entries {
		var original *int64
		var currency *string
		if entry.Original != nil {
			original, currency = &entry.Original.Minor, &entry.Original.Currency
		}
		batch.Queue(`INSERT INTO ledger_entries AS e (id,transaction_id,account_id,amount_minor,original_minor,original_currency,base_minor_jpy,
			fx_rate,fx_date,fx_source,amount_state) VALUES ($1,$2,$3,$4,$5,$6,$7,$8::text::numeric,$9::text::date,$10,$11)
			ON CONFLICT (id) DO UPDATE SET account_id=excluded.account_id,amount_minor=excluded.amount_minor,original_minor=excluded.original_minor,
				original_currency=excluded.original_currency,base_minor_jpy=excluded.base_minor_jpy,fx_rate=excluded.fx_rate,fx_date=excluded.fx_date,
				fx_source=excluded.fx_source,amount_state=excluded.amount_state WHERE e.transaction_id=excluded.transaction_id`,
			entry.ID, v.ID, entry.AccountID, entry.AmountMinor, original, currency, entry.BaseJPY, entry.FXRate, (*string)(entry.FXDate), entry.FXSource, entry.AmountState)
	}
	for i, split := range v.Splits {
		batch.Queue(`INSERT INTO ledger_splits AS s (id,transaction_id,category_id,amount_minor,currency,base_minor_jpy,receipt_item_id,memo,sort_order)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
			ON CONFLICT (id) DO UPDATE SET category_id=excluded.category_id,amount_minor=excluded.amount_minor,currency=excluded.currency,
				base_minor_jpy=excluded.base_minor_jpy,receipt_item_id=excluded.receipt_item_id,memo=excluded.memo,sort_order=excluded.sort_order
				WHERE s.transaction_id=excluded.transaction_id`,
			split.ID, v.ID, split.CategoryID, split.Amount.Minor, split.Amount.Currency, split.BaseJPY, split.ReceiptItemID, split.Memo, i)
	}
	for _, share := range v.Shares {
		batch.Queue(`INSERT INTO ledger_shares (transaction_id,user_sub,share_bps,owed_minor_jpy) VALUES ($1,$2,$3,$4)
			ON CONFLICT (transaction_id,user_sub) DO UPDATE SET share_bps=excluded.share_bps,owed_minor_jpy=excluded.owed_minor_jpy`,
			v.ID, share.UserSub, share.ShareBps, share.OwedJPY)
	}
	if len(media) > 0 {
		batch.Queue("INSERT INTO ledger_attachments (transaction_id,media_id) SELECT $1::uuid,unnest($2::uuid[]) ON CONFLICT DO NOTHING", v.ID, media)
	}
	batch.Queue("SELECT "+transactionColumns+" FROM ledger_transactions r WHERE r.id=$1 AND "+kit.VisibleClause("r", viewerParam), v.ID, userSub)
	var saved app.Transaction
	err := runBatch(ctx, db, batch, func(results pgx.BatchResults) error {
		var err error
		saved, err = ScanTransaction(results.QueryRow())
		return err
	})
	return saved, err
}

func (r Repository) saveHeader(ctx context.Context, db kit.Queryer, userSub string, v app.Transaction, expected int) error {
	if v.DayID != nil || v.CardID != nil {
		var ok bool
		if err := db.QueryRow(ctx, `SELECT ($2::uuid IS NULL OR EXISTS (SELECT 1 FROM trip_days WHERE id=$2 AND trip_id=$1))
			AND ($3::uuid IS NULL OR EXISTS (SELECT 1 FROM plan_cards WHERE id=$3 AND trip_id=$1))`, v.TripID, v.DayID, v.CardID).Scan(&ok); err != nil {
			return kit.DatabaseError(err)
		}
		if !ok {
			return fmt.Errorf("%w: 여행의 날짜 또는 카드", domain.ErrValidation)
		}
	}
	tags := v.Tags
	if tags == nil {
		tags = []string{}
	}
	args := []any{v.ID, userSub, v.Type, v.Status, v.ReviewState, v.ReviewerSub, v.OccurredAt, v.OccurredTZ, string(v.BookedOn),
		v.Total.Minor, v.Total.Currency, v.BaseJPY, v.MerchantID, v.MerchantName, v.TripID, v.DayID, v.CardID, v.PlaceID, v.VisitID,
		v.Scope, v.BeneficiarySub, v.Visibility, v.OneOff, v.RefundOf, tags, v.Note, (*string)(v.WarrantyUntil),
		v.RecurringID, (*string)(v.RecurringOn), v.StatementID}
	if expected == 0 {
		_, err := db.Exec(ctx, `INSERT INTO ledger_transactions (id,created_by,type,status,review_state,reviewer_sub,occurred_at,occurred_tz,booked_on,
			total_minor,currency,base_minor_jpy,merchant_id,merchant_text,trip_id,day_id,card_id,place_id,visit_id,scope,beneficiary_sub,visibility,
			one_off,refund_of,tags,note,warranty_until,recurring_id,recurring_on,statement_id)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9::text::date,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27::text::date,$28,$29::text::date,$30)`, args...)
		return kit.DatabaseError(err)
	}
	// 가게가 그대로이면 처음 입력한 이름을, 원래 거래를 볼 수 없으면 환불의 연결을 유지한다.
	_, err := kit.UpdateVersion(ctx, db, func(row pgx.Row) (int, error) {
		var version int
		return version, row.Scan(&version)
	}, `UPDATE ledger_transactions r SET type=$3,status=$4,review_state=$5,reviewer_sub=$6,occurred_at=$7,occurred_tz=$8,booked_on=$9::text::date,
		total_minor=$10,currency=$11,base_minor_jpy=$12,merchant_id=$13,
		merchant_text=CASE WHEN $13::uuid IS NOT NULL AND r.merchant_id=$13 THEN coalesce(r.merchant_text,$14) ELSE $14 END,
		trip_id=$15,day_id=$16,card_id=$17,place_id=$18,visit_id=$19,scope=$20,beneficiary_sub=$21,visibility=$22,one_off=$23,
		refund_of=CASE WHEN $24::uuid IS NULL AND $3='refund' AND EXISTS (SELECT 1 FROM ledger_transactions o
			WHERE o.id=r.refund_of AND NOT `+kit.VisibleClause("o", viewerParam)+`) THEN r.refund_of ELSE $24::uuid END,
		tags=$25,note=$26,warranty_until=$27::text::date,recurring_id=$28,recurring_on=$29::text::date,statement_id=$30,
		version=version+1,updated_at=now()
		WHERE r.id=$1 AND r.version=$31 AND r.deleted_at IS NULL AND `+kit.VisibleClause("r", viewerParam)+` RETURNING r.version`,
		"SELECT version FROM ledger_transactions WHERE id=$1 AND deleted_at IS NULL", append(args, expected)...)
	return err
}

// DeleteTransaction은 휴지통으로 옮긴다. 줄은 남겨 두고 잔액과 합계는 deleted_at으로 뺀다.
func (r Repository) DeleteTransaction(ctx context.Context, userSub string, id domain.ID) error {
	tag, err := r.DB(ctx).Exec(ctx, `UPDATE ledger_transactions r SET deleted_at=now(),version=version+1,updated_at=now()
		WHERE r.id=$1 AND r.deleted_at IS NULL AND `+kit.VisibleClause("r", viewerParam), id, userSub)
	if err == nil && tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return kit.DatabaseError(err)
}

func (r Repository) RestoreTransaction(ctx context.Context, userSub string, id domain.ID, expected int) (app.Transaction, error) {
	return kit.UpdateVersion(ctx, r.DB(ctx), ScanTransaction, `UPDATE ledger_transactions r SET deleted_at=NULL,version=version+1,updated_at=now()
		WHERE r.id=$1 AND r.version=$3 AND r.deleted_at IS NOT NULL AND `+kit.VisibleClause("r", viewerParam)+` RETURNING `+transactionColumns,
		"SELECT version FROM ledger_transactions WHERE id=$1 AND deleted_at IS NOT NULL", id, userSub, expected)
}

// SetReceiptVisibility는 값이 같은 행의 version을 올리지 않는다.
// 한 스캔에 다른 영수증도 있으면 비공개로 바꿀 때는 스캔까지 가리고, 공개할 때는 비공개 영수증이 남아 있는 동안 스캔을 가려 둔다.
func (r Repository) SetReceiptVisibility(ctx context.Context, userSub string, transactionID domain.ID, visibility app.Visibility) error {
	if visibility != app.VisibilityShared && visibility != app.VisibilityPrivate {
		return domain.ErrValidation
	}
	db := r.DB(ctx)
	var others bool
	if err := db.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM receipts r WHERE r.transaction_id=$1 AND r.owner_sub<>$2)", transactionID, userSub).Scan(&others); err != nil {
		return kit.DatabaseError(err)
	}
	if others && visibility == app.VisibilityPrivate {
		return domain.ErrForbidden
	}
	batch := new(pgx.Batch)
	batch.Queue(`UPDATE receipts r SET visibility=$3,version=version+1,updated_at=now()
		WHERE r.transaction_id=$1 AND r.owner_sub=$2 AND r.visibility<>$3`, transactionID, userSub, visibility)
	batch.Queue(`UPDATE receipt_scans n SET visibility=$3,version=version+1,updated_at=now()
		WHERE n.owner_sub=$2 AND n.visibility<>$3 AND n.id IN (SELECT r.scan_id FROM receipts r WHERE r.transaction_id=$1)
			AND ($3='private' OR NOT EXISTS (SELECT 1 FROM receipts o WHERE o.scan_id=n.id AND o.visibility='private' AND o.deleted_at IS NULL))`,
		transactionID, userSub, visibility)
	return runBatch(ctx, db, batch, nil)
}
