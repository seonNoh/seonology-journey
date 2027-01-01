package receipts

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	pgkit "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/receipts"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// Receipts의 첫 쪽은 최근에 등록한 영수증이다. 여행 조건은 연결된 거래의 여행이나 스캔에 지정한 여행이다.
func (s Store) Receipts(ctx context.Context, userSub string, query app.ReceiptQuery) (ports.Page[app.Receipt], error) {
	limit, cursor, err := pgkit.CursorParams[pgkit.TimeCursor](query.PageRequest)
	if err != nil {
		return ports.Page[app.Receipt]{}, err
	}
	var after *time.Time
	var afterID *domain.ID
	if cursor != nil {
		at := cursor.Time()
		after, afterID = &at, &cursor.ID
	}
	rows, err := s.DB(ctx).Query(ctx, `SELECT `+ReceiptColumns+` FROM receipts r
		WHERE r.deleted_at IS NULL AND `+pgkit.VisibleClause("r", 2)+`
			AND ($3::text IS NULL OR r.review_state=$3)
			AND ($4::uuid IS NULL OR EXISTS (SELECT 1 FROM receipt_scans s WHERE s.id=r.scan_id AND s.trip_id=$4)
				OR EXISTS (SELECT 1 FROM ledger_transactions t WHERE t.id=r.transaction_id AND t.trip_id=$4 AND t.deleted_at IS NULL AND `+
		pgkit.VisibleClause("t", 2)+`))
			AND ($5::text IS NULL OR r.issued_on>=$5::text::date) AND ($6::text IS NULL OR r.issued_on<=$6::text::date)
			AND ($7::timestamptz IS NULL OR (r.created_at,r.id)<($7,$8::uuid))
		ORDER BY r.created_at DESC,r.id DESC LIMIT $1`,
		limit+1, userSub, query.State, query.TripID, query.From, query.To, after, afterID)
	if err != nil {
		return ports.Page[app.Receipt]{}, pgkit.DatabaseError(err)
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (app.Receipt, error) { return ScanReceipt(row) })
	if err != nil {
		return ports.Page[app.Receipt]{}, pgkit.DatabaseError(err)
	}
	return pgkit.MakeCursorPage(items, limit, func(item app.Receipt) pgkit.TimeCursor {
		return pgkit.NewTimeCursor(item.CreatedAt, item.ID)
	})
}

// Receipt는 품목마다 지난 구매 가격도 읽는다. 두 조회를 한 번에 보낸다.
func (s Store) Receipt(ctx context.Context, userSub string, id domain.ID) (app.Receipt, error) {
	var result app.Receipt
	batch := new(pgx.Batch)
	batch.Queue(selectReceipt, id, userSub).QueryRow(func(row pgx.Row) error {
		var err error
		result, err = ScanReceipt(row)
		return err
	})
	last := make(map[domain.ID]app.PricePoint)
	batch.Queue(lastPriceSQL, id, userSub).Query(func(rows pgx.Rows) error {
		for rows.Next() {
			var itemID domain.ID
			sample, err := scanSample(rows, &itemID)
			if err != nil {
				return err
			}
			if point, ok := sample.Point(); ok {
				last[itemID] = point
			}
		}
		return rows.Err()
	})
	if err := s.DB(ctx).SendBatch(ctx, batch).Close(); err != nil {
		return app.Receipt{}, pgkit.DatabaseError(err)
	}
	for i, item := range result.Items {
		if point, ok := last[item.ID]; ok {
			result.Items[i].LastPrice = &point
		}
	}
	return result, nil
}

var selectReceipt = `SELECT ` + ReceiptColumns + ` FROM receipts r WHERE r.id=$1 AND r.deleted_at IS NULL AND ` + pgkit.VisibleClause("r", 2)

func (s Store) LockReceipt(ctx context.Context, userSub string, id domain.ID) (app.Receipt, error) {
	db, err := s.tx(ctx)
	if err != nil {
		return app.Receipt{}, err
	}
	receipt, err := ScanReceipt(db.QueryRow(ctx, selectReceipt+" FOR UPDATE OF r", id, userSub))
	return receipt, pgkit.DatabaseError(err)
}

// ReplaceReceipts는 새로 저장한 영수증만 반환한다. 사람이 확정했거나 고친 영수증은 그대로 두며 결과에도 없다.
func (s Store) ReplaceReceipts(ctx context.Context, userSub string, scanID domain.ID, receipts []app.Receipt) ([]app.Receipt, error) {
	db, err := s.tx(ctx)
	if err != nil {
		return nil, err
	}
	type existing struct {
		id   domain.ID
		keep bool
	}
	rows, err := db.Query(ctx, `SELECT r.seq,r.id,r.review_state IN ('confirmed','auto_confirmed','total_only','rejected') OR r.confirmed_by IS NOT NULL
			OR (r.transaction_id IS NOT NULL AND r.review_state<>'duplicate') OR EXISTS (SELECT 1 FROM receipt_corrections c WHERE c.receipt_id=r.id)
		FROM receipts r WHERE r.scan_id=$1 AND `+pgkit.VisibleClause("r", 2)+` ORDER BY r.seq FOR UPDATE OF r`, scanID, userSub)
	if err != nil {
		return nil, pgkit.DatabaseError(err)
	}
	found := make(map[int]existing)
	var seq int
	var row existing
	if _, err := pgx.ForEachRow(rows, []any{&seq, &row.id, &row.keep}, func() error { found[seq] = row; return nil }); err != nil {
		return nil, pgkit.DatabaseError(err)
	}
	saved := make([]domain.ID, 0, len(receipts))
	for _, receipt := range receipts {
		if old, ok := found[receipt.Seq]; ok {
			if old.keep {
				continue
			}
			receipt.ID = old.id
		}
		receipt.ScanID = scanID
		if err := putReceipt(ctx, db, userSub, receipt); err != nil {
			return nil, err
		}
		saved = append(saved, receipt.ID)
	}
	var extra []domain.ID
	for seq, old := range found {
		if seq > len(receipts) && !old.keep {
			extra = append(extra, old.id)
		}
	}
	if len(extra) > 0 {
		if _, err := db.Exec(ctx, `UPDATE receipts SET deleted_at=now(),version=version+1,updated_at=now()
			WHERE id=ANY($1) AND deleted_at IS NULL AND `+pgkit.VisibleClause("", 2), extra, userSub); err != nil {
			return nil, pgkit.DatabaseError(err)
		}
	}
	rows, err = db.Query(ctx, `SELECT `+ReceiptColumns+` FROM receipts r WHERE r.id=ANY($1) AND `+pgkit.VisibleClause("r", 2)+` ORDER BY r.seq`, saved, userSub)
	if err != nil {
		return nil, pgkit.DatabaseError(err)
	}
	result, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (app.Receipt, error) { return ScanReceipt(row) })
	return result, pgkit.DatabaseError(err)
}

func (s Store) SaveReceipt(ctx context.Context, userSub string, receipt app.Receipt, expected int) (app.Receipt, error) {
	db, err := s.tx(ctx)
	if err != nil {
		return app.Receipt{}, err
	}
	var version int
	if err := db.QueryRow(ctx, `SELECT version FROM receipts WHERE id=$1 AND deleted_at IS NULL AND `+pgkit.VisibleClause("", 2)+` FOR UPDATE`,
		receipt.ID, userSub).Scan(&version); err != nil {
		return app.Receipt{}, pgkit.DatabaseError(err)
	}
	if version != expected {
		return app.Receipt{}, domain.VersionConflictError{CurrentVersion: version}
	}
	if err := putReceipt(ctx, db, userSub, receipt); err != nil {
		return app.Receipt{}, err
	}
	return s.Receipt(ctx, userSub, receipt.ID)
}

// receiptFields는 인식과 수정이 저장하는 열이다. 소유자와 공개 범위는 SetScanVisibility만 바꾼다.
var receiptFields = strings.Split("pages,merchant_id,kind,lang,merchant_name,branch,merchant_ko,phone_norm,address,reg_no,issued_at,issued_tz,issued_on,"+
	"time_known,currency,subtotal_minor,tax_minor,total_minor,tax_mode,taxes,discounts,payments,points_used_minor,points_earned,receipt_no,approval_no,"+
	"people,handwritten,cut_off,unsure,checks,review_state,confirmed_by,confirmed_at,transaction_id,duplicate_of", ",")

// putReceiptSQL은 $1부터 id, 요청한 사람, scan_id, seq, owner_sub, visibility이고 그 뒤가 receiptFields이다.
// 요청한 사람이 볼 수 없는 거래나 원본 영수증은 읽을 때 비어 있으므로, 그대로 저장해도 연결이 끊기지 않게 한다.
var putReceiptSQL = func() string {
	values, updates := make([]string, len(receiptFields)), make([]string, len(receiptFields))
	for i, field := range receiptFields {
		cast := ""
		switch field {
		case "issued_on":
			cast = "::text::date"
		case "points_earned":
			cast = "::text::numeric"
		}
		values[i] = fmt.Sprintf("$%d%s", i+7, cast)
		updates[i] = field + "=EXCLUDED." + field
	}
	hidden := func(field, table string) string {
		return field + "=CASE WHEN EXCLUDED." + field + " IS NULL AND EXISTS (SELECT 1 FROM " + table + " h WHERE h.id=receipts." + field +
			" AND NOT " + pgkit.VisibleClause("h", 2) + ") THEN receipts." + field + " ELSE EXCLUDED." + field + " END"
	}
	updates[len(updates)-2] = hidden("transaction_id", "ledger_transactions")
	updates[len(updates)-1] = hidden("duplicate_of", "receipts")
	return `INSERT INTO receipts (id,scan_id,seq,owner_sub,visibility,` + strings.Join(receiptFields, ",") + `)
		VALUES ($1,$3,$4,$5,$6,` + strings.Join(values, ",") + `)
		ON CONFLICT (id) DO UPDATE SET ` + strings.Join(updates, ",") + `,deleted_at=NULL,version=receipts.version+1,updated_at=now()
		WHERE ` + pgkit.VisibleClause("receipts", 2)
}()

func putReceipt(ctx context.Context, db pgkit.Queryer, userSub string, r app.Receipt) error {
	encoded := make([]string, 4)
	for i, value := range []any{nonNil(r.Taxes), nonNil(r.Discounts), nonNil(r.Payments), nonNil(r.Checks)} {
		data, err := json.Marshal(value)
		if err != nil {
			return err
		}
		encoded[i] = string(data)
	}
	batch := new(pgx.Batch)
	batch.Queue(putReceiptSQL, r.ID, userSub, r.ScanID, r.Seq, r.OwnerSub, r.Visibility,
		nonNil(r.Pages), r.MerchantID, r.Kind, r.Lang, r.MerchantName, r.Branch, r.MerchantKo, r.Phone, r.Address, r.RegNo, r.IssuedAt, r.IssuedTZ, r.IssuedOn,
		r.TimeKnown, r.Currency, r.SubtotalMinor, r.TaxMinor, r.TotalMinor, r.TaxMode, encoded[0], encoded[1], encoded[2], r.PointsUsedMinor, r.PointsEarned,
		r.ReceiptNo, r.ApprovalNo, r.People, r.Handwritten, r.CutOff, nonNil(r.Unsure), encoded[3], r.ReviewState, r.ConfirmedBy, r.ConfirmedAt,
		r.TransactionID, r.DuplicateOf)
	putItems(batch, r)
	return pgkit.DatabaseError(db.SendBatch(ctx, batch).Close())
}

func nonNil[T any](values []T) []T {
	if values == nil {
		return []T{}
	}
	return values
}

func (s Store) AddCorrections(ctx context.Context, userSub string, receiptID domain.ID, corrections []app.Correction) error {
	if len(corrections) == 0 {
		return nil
	}
	db, err := s.tx(ctx)
	if err != nil {
		return err
	}
	batch := new(pgx.Batch)
	for _, correction := range corrections {
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		batch.Queue(`INSERT INTO receipt_corrections (id,receipt_id,field,before,after,user_sub) VALUES ($1,$2,$3,$4,$5,$6)`,
			domain.ID(id), receiptID, correction.Field, correction.Before, correction.After, userSub)
	}
	return pgkit.DatabaseError(db.SendBatch(ctx, batch).Close())
}

// ReviewStats는 두 사람에게 모두 공개된 영수증만 센다. 요청한 사람에 따라 결과가 달라지지 않는다.
// 자동 확정한 영수증은 처음 100장에는 넣지 않고 최근 200장에는 넣는다.
func (s Store) ReviewStats(ctx context.Context, _ string) (app.ReviewStats, error) {
	var stats app.ReviewStats
	err := s.DB(ctx).QueryRow(ctx, `WITH reviewed AS (
			SELECT r.confirmed_by IS NOT NULL AS by_person,
				row_number() OVER (PARTITION BY r.confirmed_by IS NOT NULL ORDER BY r.confirmed_at,r.id) AS earliest,
				row_number() OVER (ORDER BY r.confirmed_at DESC,r.id DESC) AS latest,
				EXISTS (SELECT 1 FROM receipt_corrections c WHERE c.receipt_id=r.id AND c.field IN ('total_minor','issued_on','currency')) AS wrong
			FROM receipts r WHERE r.visible_to IS NULL AND r.confirmed_at IS NOT NULL AND r.review_state IN ('confirmed','auto_confirmed'))
		SELECT count(*) FILTER (WHERE by_person),count(*) FILTER (WHERE by_person AND earliest<=100 AND wrong),
			count(*) FILTER (WHERE latest<=200 AND wrong) FROM reviewed`).Scan(&stats.Reviewed, &stats.TrialWrong, &stats.RecentWrong)
	return stats, pgkit.DatabaseError(err)
}

func (s Store) ReceiptsByFile(ctx context.Context, userSub string, sha256Hex []string) ([]domain.ID, error) {
	rows, err := s.DB(ctx).Query(ctx, `SELECT r.id FROM receipts r WHERE r.deleted_at IS NULL AND r.review_state NOT IN ('duplicate','rejected')
			AND `+pgkit.VisibleClause("r", 2)+`
			AND EXISTS (SELECT 1 FROM receipt_files f WHERE f.scan_id=r.scan_id AND f.page=ANY(r.pages) AND f.sha256_hex=ANY($1::text[]))
		ORDER BY r.id LIMIT 100`, sha256Hex, userSub)
	if err != nil {
		return nil, pgkit.DatabaseError(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[domain.ID])
	return ids, pgkit.DatabaseError(err)
}

func (s Store) DuplicateCandidates(ctx context.Context, userSub string, fingerprint app.DuplicateCandidate) ([]app.DuplicateCandidate, error) {
	return MatchStore(s).DuplicateCandidates(ctx, userSub, fingerprint)
}
