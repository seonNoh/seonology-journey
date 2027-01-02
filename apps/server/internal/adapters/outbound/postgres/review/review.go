// Package review는 확인함의 조회 SQL이다.
package review

import (
	"context"

	"github.com/jackc/pgx/v5"

	pgkit "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/receipts"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
)

// Repository는 확인함의 저장소이다.
type Repository struct{ pgkit.Source }

var _ app.ReviewRepo = Repository{}

// openSQL은 확인할 항목 전체이다. $1은 조회하는 사람, $2는 내가 확인할 항목만 볼지이다.
//
//   - 한 거래에 붙은 항목은 영수증, 결제, 거래 순서로 하나만 보여 준다. 앞의 항목을 볼 수 있을 때만 해당한다.
//   - 서버가 아직 거래와의 연결을 기다리는 결제는 review_at이 비어 있으므로 나오지 않는다.
//   - 예약은 메일이나 사진에서 읽은 카드 초안이다. id와 version은 스캔의 값이다.
//   - 실패한 작업은 여행의 실패 목록에 나오지 않는 것만 넣는다. 등록한 사람이 있으면 그 사람에게만,
//     없으면 서버 전체의 작업이므로 두 사람에게 보여 준다. 오류는 코드만 저장되어 있다.
//   - 인식 작업이 실패해도 스캔이 남아 있으면 다시 읽을 수 있는 스캔 쪽만 보여 준다.
//   - 방문과 일정은 두 사람이 함께 본다. 일정은 장소를 찾아봤지만 확실한 곳이 없어 좌표를 비워 둔 카드이다.
//   - 좌표가 없는 교통 카드는 장소를 찾는 대상이 아니므로 뺀다.
//   - 확인할 사람을 정하지 않은 항목은 올리거나 만든 사람의 것이다.
var openSQL = `WITH open AS (
	SELECT 'receipt' AS kind, r.id, coalesce(r.merchant_name, '') AS title, r.merchant_ko AS subtitle,
		r.total_minor AS amount_minor, r.currency, r.issued_at AS occurred_at, r.scan_id, r.pages,
		NULL::text AS reviewer_sub, r.owner_sub AS assignee, r.version, r.created_at
	FROM receipts r
	WHERE r.review_state IN ('needs_review', 'total_only') AND r.deleted_at IS NULL AND ` + pgkit.VisibleClause("r", 1) + `
	UNION ALL
	SELECT 'receipt_failed', s.id, '', s.failure_code, NULL, NULL, s.captured_at, s.id, NULL, NULL, s.owner_sub, s.version, s.created_at
	FROM receipt_scans s
	WHERE (s.state = 'failed' OR s.state IN ('queued', 'reading') AND s.updated_at < now() - interval '10 minutes')
		AND s.deleted_at IS NULL AND ` + pgkit.VisibleClause("s", 1) + `
	UNION ALL
	SELECT 'receipt_failed', j.id, j.job_type, j.last_error, NULL, NULL, j.updated_at, NULL, NULL, NULL, j.owner_sub, 1, j.created_at
	FROM outbox_jobs j
	WHERE j.status = 'dead' AND j.trip_id IS NULL AND (j.owner_sub IS NULL OR j.owner_sub = $1)
		AND NOT EXISTS (SELECT 1 FROM media_items m
			WHERE j.job_type IN ('media.extract_exif', 'media.process', 'media.verify', 'media.analyze', 'media.group', 'share.copy') AND to_jsonb(m.id) = j.payload AND m.trip_id IS NOT NULL)
		AND NOT EXISTS (SELECT 1 FROM receipt_scans s WHERE j.job_type = 'receipt.parse' AND s.id::text = j.payload->>'scan_id')
	UNION ALL
	SELECT 'booking', s.id, coalesce(s.raw_result->'booking'->>'title', ''), s.raw_result->'booking'->>'place_name', NULL, NULL,
		(s.raw_result->'booking'->>'start_at')::timestamptz, s.id, NULL, NULL, s.owner_sub, s.version, s.created_at
	FROM receipt_scans s
	WHERE s.booking_state = 'open' AND s.deleted_at IS NULL AND ` + pgkit.VisibleClause("s", 1) + `
	UNION ALL
	SELECT 'capture', c.id, coalesce(c.merchant_text, ''), NULL, c.amount_minor, c.currency,
		coalesce(c.occurred_at, c.occurred_on::timestamp AT TIME ZONE c.occurred_tz), NULL, NULL, NULL, c.owner_sub, c.version, c.created_at
	FROM ledger_captures c
	WHERE c.state = 'waiting' AND c.review_at IS NOT NULL AND ` + pgkit.VisibleClause("c", 1) + `
		AND NOT EXISTS (SELECT 1 FROM receipts r WHERE r.transaction_id = c.transaction_id AND r.deleted_at IS NULL
			AND r.review_state IN ('needs_review', 'total_only') AND ` + pgkit.VisibleClause("r", 1) + `)
	UNION ALL
	SELECT 'transaction', t.id, coalesce(m.name, t.merchant_text, t.note, ''), m.name_ko, t.total_minor, t.currency, t.occurred_at,
		NULL, NULL, t.reviewer_sub, coalesce(t.reviewer_sub, t.created_by), t.version, t.created_at
	FROM ledger_transactions t LEFT JOIN merchants m ON m.id = t.merchant_id
	WHERE t.review_state = 'needs_review' AND t.status <> 'voided' AND t.deleted_at IS NULL AND ` + pgkit.VisibleClause("t", 1) + `
		AND NOT EXISTS (SELECT 1 FROM receipts r WHERE r.transaction_id = t.id AND r.deleted_at IS NULL
			AND r.review_state IN ('needs_review', 'total_only') AND ` + pgkit.VisibleClause("r", 1) + `)
		AND NOT EXISTS (SELECT 1 FROM ledger_captures c WHERE c.transaction_id = t.id AND c.state = 'waiting' AND c.review_at IS NOT NULL
			AND ` + pgkit.VisibleClause("c", 1) + `)
	UNION ALL
	SELECT 'visit', v.id, v.place_name, NULL, NULL, NULL, v.arrived_at, NULL, NULL, NULL, v.created_by, v.version, v.created_at
	FROM place_visits v WHERE v.state = 'suggested' AND v.deleted_at IS NULL
	UNION ALL
	SELECT 'card_place', c.id, c.title, c.place_name, NULL, NULL, c.start_at, NULL, NULL, NULL, c.created_by, c.version, c.created_at
	FROM plan_cards c JOIN trips t ON t.id = c.trip_id AND t.deleted_at IS NULL
	WHERE c.geom IS NULL AND c.coord_fetched_at IS NOT NULL AND c.category <> 'transit' AND c.deleted_at IS NULL
), mine AS (SELECT * FROM open WHERE NOT $2::boolean OR assignee = $1)
`

var countSQL = openSQL + `SELECT kind, count(*) FROM mine GROUP BY kind`

// 사진과 분류는 한 쪽을 고른 뒤에 읽는다.
// 같은 스캔에 상대의 개인 영수증이 있을 수 있으므로 영수증의 사진은 그 영수증이 있는 쪽에서만 고른다.
var pageSQL = openSQL + `, page AS (
	SELECT * FROM mine WHERE ($3::text IS NULL OR kind = $3)
		AND ($4::timestamptz IS NULL OR (created_at, id) < ($4, $5::uuid))
	ORDER BY created_at DESC, id DESC LIMIT $6
)
SELECT p.kind, p.id, p.title, p.subtitle, p.amount_minor, p.currency, p.occurred_at,
	(SELECT f.r2_key FROM receipt_files f WHERE f.scan_id = p.scan_id AND f.mime_type LIKE 'image/%'
		AND (p.kind <> 'receipt' OR f.page = ANY(p.pages)) AND ` + pgkit.OpenPageClause("f", 1) + ` ORDER BY f.page LIMIT 1),
	CASE p.kind
		WHEN 'receipt' THEN (SELECT coalesce(array_agg(category_id ORDER BY line), '{}') FROM (
			SELECT i.category_id, min(i.line) AS line FROM receipt_items i
			WHERE i.receipt_id = p.id AND i.category_id IS NOT NULL GROUP BY i.category_id) c)
		WHEN 'transaction' THEN (SELECT coalesce(array_agg(category_id ORDER BY line), '{}') FROM (
			SELECT x.category_id, min(x.sort_order) AS line FROM ledger_splits x
			WHERE x.transaction_id = p.id GROUP BY x.category_id) c)
		ELSE '{}' END,
	p.reviewer_sub, p.version, p.created_at
FROM page p ORDER BY p.created_at DESC, p.id DESC`

// ReviewItems는 새 항목부터 반환한다. 건수와 목록은 한 번의 왕복으로 읽는다.
func (r Repository) ReviewItems(ctx context.Context, userSub string, query app.ReviewQuery) (app.ReviewPage, error) {
	limit, cursor, err := pgkit.CursorParams[pgkit.TimeCursor](query.PageRequest)
	if err != nil {
		return app.ReviewPage{}, err
	}
	pageArgs := []any{userSub, query.Mine, query.Kind, nil, nil, limit + 1}
	if cursor != nil {
		pageArgs[3], pageArgs[4] = cursor.Time(), cursor.ID
	}
	counts := map[app.ReviewKind]int{app.ReviewReceipt: 0, app.ReviewReceiptFailed: 0, app.ReviewBooking: 0,
		app.ReviewCapture: 0, app.ReviewTransaction: 0, app.ReviewVisit: 0, app.ReviewCardPlace: 0}
	var items []app.ReviewItem
	batch := &pgx.Batch{}
	batch.Queue(countSQL, userSub, query.Mine).Query(func(rows pgx.Rows) error {
		var kind app.ReviewKind
		var count int
		_, err := pgx.ForEachRow(rows, []any{&kind, &count}, func() error {
			counts[kind] = count
			return nil
		})
		return err
	})
	batch.Queue(pageSQL, pageArgs...).Query(func(rows pgx.Rows) error {
		var err error
		items, err = pgx.CollectRows(rows, scanItem)
		return err
	})
	if err := r.DB(ctx).SendBatch(ctx, batch).Close(); err != nil {
		return app.ReviewPage{}, pgkit.DatabaseError(err)
	}
	page, err := pgkit.MakeCursorPage(items, limit, func(item app.ReviewItem) pgkit.TimeCursor {
		return pgkit.NewTimeCursor(item.CreatedAt, item.ID)
	})
	return app.ReviewPage{Items: page.Items, NextCursor: page.NextCursor, Counts: counts}, err
}

func scanItem(row pgx.CollectableRow) (app.ReviewItem, error) {
	var item app.ReviewItem
	var minor *int64
	var currency *string
	err := row.Scan(&item.Kind, &item.ID, &item.Title, &item.Subtitle, &minor, &currency, &item.OccurredAt, &item.ImageKey,
		&item.CategoryIDs, &item.ReviewerSub, &item.Version, &item.CreatedAt)
	if minor != nil && currency != nil {
		item.Amount = &money.Money{Minor: *minor, Currency: *currency}
	}
	return item, err
}
