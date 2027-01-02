// 수집한 결제와 알림 규칙의 SQL.

package ledger

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

var _ app.CaptureRepo = Repository{}

func (r Repository) Captures(ctx context.Context, userSub string, query app.CaptureQuery) (ports.Page[app.Capture], error) {
	limit, cursor, err := kit.CursorParams[kit.TimeCursor](query.PageRequest)
	if err != nil {
		return ports.Page[app.Capture]{}, err
	}
	var at *time.Time
	var id *domain.ID
	if cursor != nil {
		at, id = capturePtr(cursor.Time()), &cursor.ID
	}
	rows, err := r.DB(ctx).Query(ctx, "SELECT "+captureColumns+" FROM ledger_captures r WHERE "+kit.VisibleClause("r", viewerParam)+`
		AND ($3::text IS NULL OR r.state=$3) AND ($4::timestamptz IS NULL OR (r.created_at,r.id)<($4,$5::uuid))
		ORDER BY r.created_at DESC,r.id DESC LIMIT $1`, limit+1, userSub, query.State, at, id)
	items, err := collect(rows, err, ScanCapture)
	if err != nil {
		return ports.Page[app.Capture]{}, err
	}
	return kit.MakeCursorPage(items, limit, func(v app.Capture) kit.TimeCursor { return kit.NewTimeCursor(v.CreatedAt, v.ID) })
}

func capturePtr[T any](value T) *T { return &value }

// storedColumns는 응답에 넣지 않는 칸이다. 원문과 중복 키는 여기에서도 읽지 않는다.
var storedColumns = captureColumns + ",r.parsed,r.transaction_id,r.match_score,r.review_at"

// withMore는 ScanCapture가 읽는 열 뒤에 다른 열을 더 읽는다.
type withMore struct {
	pgx.Row
	more []any
}

func (w withMore) Scan(targets ...any) error { return w.Row.Scan(append(targets, w.more...)...) }

func scanStored(row pgx.Row) (app.StoredCapture, error) {
	var v app.StoredCapture
	var detail []byte
	var err error
	if v.Capture, err = ScanCapture(withMore{row, []any{&detail, &v.LinkedID, &v.MatchScore, &v.ReviewAt}}); err != nil {
		return v, err
	}
	return v, json.Unmarshal(detail, &v.Detail)
}

func (r Repository) StoredCapture(ctx context.Context, userSub string, id domain.ID) (app.StoredCapture, error) {
	return scanStored(r.DB(ctx).QueryRow(ctx, "SELECT "+storedColumns+" FROM ledger_captures r WHERE r.id=$1 AND "+kit.VisibleClause("r", viewerParam), id, userSub))
}

// LockCapture는 잠근 뒤에 새 문장으로 읽는다. 한 문장으로 하면 기다리는 동안 바뀐 거래의 값이 옛 값으로 읽힌다.
func (r Repository) LockCapture(ctx context.Context, userSub string, id domain.ID) (app.StoredCapture, error) {
	var locked domain.ID
	if err := r.DB(ctx).QueryRow(ctx, "SELECT r.id FROM ledger_captures r WHERE r.id=$1 AND "+kit.VisibleClause("r", viewerParam)+" FOR UPDATE", id, userSub).
		Scan(&locked); err != nil {
		return app.StoredCapture{}, kit.DatabaseError(err)
	}
	return r.StoredCapture(ctx, userSub, id)
}

func (r Repository) KnownKeys(ctx context.Context, userSub string, keys [][]byte) (map[string]*domain.ID, error) {
	known := make(map[string]*domain.ID)
	if len(keys) == 0 {
		return known, nil
	}
	// 중복 키는 상대가 저장한 것도 찾는다. 교통카드의 기록은 두 사람이 읽어도 하나이다.
	rows, err := r.DB(ctx).Query(ctx, `SELECT c.dedup_key,(SELECT t.id FROM ledger_transactions t WHERE t.id=c.transaction_id AND t.deleted_at IS NULL
			AND `+kit.VisibleClause("t", 2)+`) FROM ledger_captures c WHERE c.dedup_key=ANY($1::bytea[])`, keys, userSub)
	if err != nil {
		return nil, kit.DatabaseError(err)
	}
	var key []byte
	var id *domain.ID
	_, err = pgx.ForEachRow(rows, []any{&key, &id}, func() error {
		known[string(key)] = id
		id = nil
		return nil
	})
	return known, kit.DatabaseError(err)
}

func (r Repository) InsertCaptures(ctx context.Context, userSub string, captures []app.CaptureRow) ([]domain.ID, error) {
	batch := new(pgx.Batch)
	var inserted []domain.ID
	for _, v := range captures {
		detail, err := json.Marshal(v.Detail)
		if err != nil {
			return nil, err
		}
		var minor *int64
		var currency, keyID *string
		var sealed []byte
		if v.Amount != nil {
			minor, currency = &v.Amount.Minor, &v.Amount.Currency
		}
		if v.Sealed != nil {
			sealed, keyID = v.Sealed.Data, &v.Sealed.KeyID
		}
		batch.Queue(`INSERT INTO ledger_captures (id,source,kind,dedup_key,owner_sub,account_id,amount_minor,currency,merchant_text,
			occurred_at,occurred_on,occurred_tz,card_last4,parsed,raw_enc,raw_key_id,raw_expires_at,import_id,mail_id)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11::text::date,$12,$13,$14::text::jsonb,$15,$16,$17,$18,$19) ON CONFLICT DO NOTHING RETURNING id`,
			v.ID, v.Source, v.Kind, v.DedupKeys[0], userSub, v.AccountID, minor, currency, v.MerchantText,
			v.OccurredAt, (*string)(v.OccurredOn), v.OccurredTZ, v.CardLast4, string(detail), sealed, keyID, v.Until, v.ImportID, v.MailID).
			Query(func(rows pgx.Rows) error {
				ids, err := pgx.CollectRows(rows, pgx.RowTo[domain.ID])
				inserted = append(inserted, ids...)
				return err
			})
	}
	return inserted, r.send(ctx, batch)
}

func (r Repository) CapturesByKeys(ctx context.Context, userSub string, keys [][]byte) ([]app.Capture, error) {
	rows, err := r.DB(ctx).Query(ctx, "SELECT "+captureColumns+" FROM ledger_captures r WHERE r.dedup_key=ANY($1::bytea[]) AND "+
		kit.VisibleClause("r", viewerParam)+" ORDER BY r.id", keys, userSub)
	return collect(rows, err, ScanCapture)
}

func (r Repository) SaveMatch(ctx context.Context, userSub string, v app.StoredCapture, rawUntil *time.Time) (app.StoredCapture, error) {
	db := r.DB(ctx)
	var mail *domain.ID
	err := db.QueryRow(ctx, `UPDATE ledger_captures r SET state=$3,transaction_id=$4,match_score=$5,review_at=$6,account_id=$7,
		raw_expires_at=CASE WHEN r.raw_expires_at IS NULL OR $8::timestamptz IS NULL THEN r.raw_expires_at ELSE least(r.raw_expires_at,$8) END,
		version=version+1,updated_at=now() WHERE r.id=$1 AND `+kit.VisibleClause("r", viewerParam)+` RETURNING r.mail_id`,
		v.ID, userSub, v.State, v.LinkedID, v.MatchScore, v.ReviewAt, v.AccountID, rawUntil).Scan(&mail)
	if err != nil {
		return app.StoredCapture{}, kit.DatabaseError(err)
	}
	// 메일 한 통에 결제가 여러 건 있으면 모두 처리한 뒤에 원문의 기한을 줄인다.
	if mail != nil && rawUntil != nil {
		if _, err := db.Exec(ctx, `UPDATE mail_messages m SET raw_expires_at=least(m.raw_expires_at,$2),updated_at=now() WHERE m.id=$1 AND m.raw_expires_at>$2
			AND NOT EXISTS (SELECT 1 FROM ledger_captures c WHERE c.mail_id=m.id AND c.state IN ('new','waiting'))`, mail, rawUntil); err != nil {
			return app.StoredCapture{}, kit.DatabaseError(err)
		}
	}
	return r.StoredCapture(ctx, userSub, v.ID)
}

func (r Repository) LockAmounts(ctx context.Context, amounts []money.Money) error {
	keys := make([]string, len(amounts))
	for i, amount := range amounts {
		keys[i] = "capture.match:" + amount.Currency + ":" + strconv.FormatInt(amount.Minor, 10)
	}
	slices.Sort(keys)
	db := r.DB(ctx)
	for _, key := range slices.Compact(keys) {
		if _, err := db.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,0))", key); err != nil {
			return kit.DatabaseError(err)
		}
	}
	return nil
}

// CardBills는 은행에서 나간 금액과 같은 카드 대금의 카드이다. 청구액을 모르면 예상 금액과 비교한다.
// 출금 계정을 정하지 않은 카드도 찾고, 다른 계정에서 나가는 카드는 뺀다.
func (r Repository) CardBills(ctx context.Context, userSub string, bank domain.ID, amount money.Money, from, to domain.Date) ([]domain.ID, error) {
	rows, err := r.DB(ctx).Query(ctx, `SELECT DISTINCT r.account_id FROM card_statements r INNER JOIN ledger_accounts a ON a.id=r.account_id
		WHERE `+kit.VisibleClause("r", viewerParam)+` AND `+kit.VisibleClause("a", viewerParam)+` AND a.kind='credit_card' AND a.currency=$3
			AND (a.settle_account_id=$1 OR a.settle_account_id IS NULL) AND r.due_on BETWEEN $5::text::date AND $6::text::date
			AND coalesce(r.billed_minor,`+statementExpected+`)=$4 ORDER BY r.account_id`, bank, userSub, amount.Currency, amount.Minor, string(from), string(to))
	if err != nil {
		return nil, kit.DatabaseError(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[domain.ID])
	return ids, kit.DatabaseError(err)
}

// targetRow는 TargetQuery를 SQL에 넘기는 형식이다. 명세서는 줄이 많으므로 조건을 모아 한 번에 찾는다.
type targetRow struct {
	Index         int         `json:"idx"`
	Type          string      `json:"type"`
	Minor         *int64      `json:"minor"`
	Currency      *string     `json:"currency"`
	LocalMinor    *int64      `json:"local_minor"`
	LocalCurrency *string     `json:"local_currency"`
	Account       *domain.ID  `json:"account"`
	Sign          int         `json:"sign"`
	From          domain.Date `json:"from_on"`
	To            domain.Date `json:"to_on"`
	Estimates     bool        `json:"estimates"`
	Source        *string     `json:"source"`
	Exclude       *domain.ID  `json:"exclude"`
	Hidden        bool        `json:"hidden"`
}

const maxCaptureTargets = 200

// usableAccount는 점수에 쓸 수 있는 계정이다. 공동 거래에 쓴 비공개 계정은 상대의 후보와 달라지지 않도록 내 계정이어도 쓰지 않는다.
// 잔액만 공개한 상대의 계정은 끝자리를 알려 주지 않는다.
var usableAccount = kit.VisibleClause("a", 1) + ` AND (a.visibility<>'balance_only' OR a.owner_sub=$1) AND (t.visible_to IS NOT NULL OR a.visibility='shared')`

// targetsSQL의 $1은 조회하는 사람이고 $2는 targetRow의 배열이다.
//
//   - 외화는 현지 금액이 같거나, 현지 금액을 모르면 추정한 청구액이 5% 이내인 거래이다.
//   - 정기 지출의 예정 거래는 규칙의 허용 오차 안이면 후보이다. 금액이 달라도 늘거나 줄어든 방향이 같으면 같은 계정으로 본다.
//   - 같은 경로의 결제가 붙은 거래는 다른 결제이므로 뺀다. 상대의 결제가 붙었는지도 확인하지만 결과에는 넣지 않는다.
var targetsSQL = `WITH q AS (SELECT * FROM jsonb_to_recordset($2::text::jsonb) AS x(idx int,type text,minor bigint,currency text,local_minor bigint,
	local_currency text,account uuid,sign int,from_on date,to_on date,estimates boolean,source text,exclude uuid,hidden boolean))
SELECT q.idx,f.id,f.occurred_at,f.timed,f.booked_on,f.total_minor,f.currency,f.merchant,f.name_ko,f.last4,f.same_account,f.estimated
FROM q CROSS JOIN LATERAL (
	SELECT t.id,t.occurred_at,t.booked_on::text AS booked_on,t.total_minor,t.currency,coalesce(m.name,t.merchant_text) AS merchant,m.name_ko,
		NOT EXISTS (SELECT 1 FROM ledger_captures c WHERE c.transaction_id=t.id AND c.occurred_at IS NULL
			AND substring(uuid_send(c.id) FROM 1 FOR 15)=substring(uuid_send(t.id) FROM 1 FOR 15))
			OR EXISTS (SELECT 1 FROM ledger_captures c WHERE c.transaction_id=t.id AND c.occurred_at IS NOT NULL) AS timed,
		(SELECT a.mask FROM ledger_entries e INNER JOIN ledger_accounts a ON a.id=e.account_id
			WHERE e.transaction_id=t.id AND a.mask ~ '^[0-9]{4}$' AND ` + usableAccount + ` ORDER BY e.amount_minor,e.id LIMIT 1) AS last4,
		EXISTS (SELECT 1 FROM ledger_entries e INNER JOIN ledger_accounts a ON a.id=e.account_id
			WHERE e.transaction_id=t.id AND a.id=q.account AND ` + usableAccount + `
				AND (q.sign=0 OR e.amount_minor=q.sign*q.minor OR t.status='pending' AND sign(e.amount_minor)=q.sign)) AS same_account,
		q.minor IS NOT NULL AND NOT (t.total_minor=q.minor AND t.currency=q.currency) AS estimated
	FROM ledger_transactions t LEFT JOIN merchants m ON m.id=t.merchant_id
	WHERE ` + kit.VisibleClause("t", 1) + ` AND t.deleted_at IS NULL AND t.status<>'voided' AND t.type=q.type
		AND t.booked_on BETWEEN q.from_on AND q.to_on AND t.id IS DISTINCT FROM q.exclude AND (NOT q.hidden OR t.visible_to IS NOT NULL)
		AND (q.minor IS NULL
			OR t.total_minor=q.minor AND t.currency=q.currency
			OR t.total_minor=q.local_minor AND t.currency=q.local_currency
			OR q.estimates AND q.local_minor IS NULL AND t.currency<>q.currency AND EXISTS (SELECT 1 FROM ledger_entries e INNER JOIN ledger_accounts a ON a.id=e.account_id
				WHERE e.transaction_id=t.id AND e.amount_state='estimated' AND a.currency=q.currency AND ` + usableAccount + `
					AND abs(q.minor-abs(e.amount_minor))*100<=abs(e.amount_minor)*5)
			OR t.status='pending' AND t.currency=q.currency AND EXISTS (SELECT 1 FROM recurring_rules u WHERE u.id=t.recurring_id
				AND ` + kit.VisibleClause("u", 1) + ` AND abs(q.minor-t.total_minor)::numeric*10000<=t.total_minor::numeric*u.tolerance_bps))
		AND (q.source IS NULL OR NOT EXISTS (SELECT 1 FROM ledger_captures c WHERE c.transaction_id=t.id AND c.source=q.source))
	ORDER BY t.booked_on DESC,t.id DESC LIMIT ` + strconv.Itoa(maxCaptureTargets) + `) f
ORDER BY q.idx,f.booked_on DESC,f.id DESC`

func (r Repository) PaymentTargets(ctx context.Context, userSub string, queries []app.TargetQuery) ([][]app.PaymentTarget, error) {
	found := make([][]app.PaymentTarget, len(queries))
	if len(queries) == 0 {
		return found, nil
	}
	input := make([]targetRow, len(queries))
	for i, query := range queries {
		row := targetRow{Index: i, Type: string(query.Type), Account: query.AccountID, Sign: query.Sign, From: query.From, To: query.To,
			Estimates: query.Estimates, Exclude: query.Exclude, Hidden: query.Hidden}
		if query.Amount != nil {
			row.Minor, row.Currency = &query.Amount.Minor, &query.Amount.Currency
		}
		if query.Local != nil {
			row.LocalMinor, row.LocalCurrency = &query.Local.Minor, &query.Local.Currency
		}
		if query.Source != "" {
			row.Source = capturePtr(string(query.Source))
		}
		input[i] = row
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	rows, err := r.DB(ctx).Query(ctx, targetsSQL, userSub, string(raw))
	if err != nil {
		return nil, kit.DatabaseError(err)
	}
	defer rows.Close()
	for rows.Next() {
		var index int
		var v app.PaymentTarget
		if err := rows.Scan(&index, &v.TransactionID, &v.OccurredAt, &v.Timed, &v.BookedOn, &v.Total.Minor, &v.Total.Currency, &v.MerchantName,
			&v.MerchantKo, &v.Last4, &v.Account, &v.Estimated); err != nil {
			return nil, kit.DatabaseError(err)
		}
		if index < 0 || index >= len(found) {
			return nil, fmt.Errorf("후보의 번호 %d", index)
		}
		found[index] = append(found[index], v)
	}
	return found, kit.DatabaseError(rows.Err())
}

func (r Repository) RepeatTimes(ctx context.Context, userSub string, v app.StoredCapture) ([]time.Time, error) {
	if v.Amount == nil || v.OccurredAt == nil {
		return nil, nil
	}
	rows, err := r.DB(ctx).Query(ctx, `SELECT c.occurred_at FROM ledger_captures c WHERE `+kit.VisibleClause("c", 1)+` AND c.id<>$2 AND c.source=$3 AND c.kind=$4
		AND c.currency=$5 AND c.amount_minor=$6 AND c.occurred_at BETWEEN $7::timestamptz-interval '10 minutes' AND $7::timestamptz+interval '10 minutes'
		AND c.state<>'dismissed' AND (c.account_id=$8 OR c.card_last4=$9 OR c.account_id IS NULL AND c.card_last4 IS NULL) ORDER BY c.occurred_at`,
		userSub, v.ID, v.Source, v.Kind, v.Amount.Currency, v.Amount.Minor, v.OccurredAt, v.AccountID, v.CardLast4)
	if err != nil {
		return nil, kit.DatabaseError(err)
	}
	times, err := pgx.CollectRows(rows, pgx.RowTo[time.Time])
	return times, kit.DatabaseError(err)
}

// LinkedSources는 가게와 시각의 우선순위를 정할 때만 쓴다. 경로는 상대의 결제도 세지만 응답에는 나오지 않는다.
func (r Repository) LinkedSources(ctx context.Context, transactionID domain.ID) ([]app.CaptureSource, bool, error) {
	var sources []string
	var timed bool
	if err := r.DB(ctx).QueryRow(ctx, `SELECT coalesce(array_agg(DISTINCT c.source),'{}'),coalesce(bool_or(c.occurred_at IS NOT NULL),false)
		FROM ledger_captures c WHERE c.transaction_id=$1`, transactionID).Scan(&sources, &timed); err != nil {
		return nil, false, kit.DatabaseError(err)
	}
	result := make([]app.CaptureSource, len(sources))
	for i, source := range sources {
		result[i] = app.CaptureSource(source)
	}
	return result, timed, nil
}

// WaitingFor는 비공개 거래이면 만든 사람의 결제만, 공동 거래이면 두 사람의 결제를 찾는다. 찾은 결제는 각자의 이름으로 처리한다.
func (r Repository) WaitingFor(ctx context.Context, v app.Transaction) ([]app.CaptureOwner, error) {
	var only *string
	if v.Visibility == app.VisibilityPrivate {
		only = &v.CreatedBy
	}
	rows, err := r.DB(ctx).Query(ctx, `SELECT c.id,c.owner_sub FROM ledger_captures c WHERE c.state IN ('new','waiting') AND ($2::text IS NULL OR c.owner_sub=$2)
		AND (c.transaction_id=$1 OR c.transaction_id IS NULL AND $3::boolean
			AND (c.currency=$4 AND c.amount_minor=$5 OR c.parsed->>'local_currency'=$4 AND (c.parsed->>'local_minor')::bigint=$5)
			AND coalesce((c.occurred_at AT TIME ZONE c.occurred_tz)::date,c.occurred_on) BETWEEN $6::text::date-8 AND $6::text::date+8)
		ORDER BY c.id LIMIT 50`, v.ID, only, v.Status != app.StatusVoided, v.Total.Currency, v.Total.Minor, string(v.BookedOn))
	return collect(rows, err, func(row pgx.Row) (app.CaptureOwner, error) {
		var owner app.CaptureOwner
		return owner, row.Scan(&owner.ID, &owner.OwnerSub)
	})
}

// TripsOn은 하나인지만 확인하므로 두 건까지만 읽는다. 여행은 두 사람이 함께 본다.
func (r Repository) TripsOn(ctx context.Context, _ string, on domain.Date) ([]domain.ID, error) {
	rows, err := r.DB(ctx).Query(ctx, `SELECT t.id FROM trips t WHERE t.deleted_at IS NULL AND $1::text::date BETWEEN t.start_date AND t.end_date
		ORDER BY t.id LIMIT 2`, string(on))
	if err != nil {
		return nil, kit.DatabaseError(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[domain.ID])
	return ids, kit.DatabaseError(err)
}

// CaptureRules에는 사람의 정보가 없다.
func (r Repository) CaptureRules(ctx context.Context, _ string) ([]app.CaptureRule, error) {
	rows, err := r.DB(ctx).Query(ctx, "SELECT "+captureRuleColumns+" FROM capture_rules r ORDER BY r.issuer,r.id")
	return collect(rows, err, ScanCaptureRule)
}
