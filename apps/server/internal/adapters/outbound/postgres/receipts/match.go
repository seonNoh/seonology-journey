package receipts

import (
	"context"
	"encoding/json"
	"strconv"

	"github.com/jackc/pgx/v5"

	pgkit "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/receipts"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// MatchStore는 중복 판정과 거래 연결에 쓰는 조회이다. 모든 SQL의 $1은 조회하는 사람이다.
type MatchStore struct{ pgkit.Source }

var (
	_ app.MatchRepo       = MatchStore{}
	_ app.DuplicateFinder = MatchStore{}
)

// 하위 조회의 거래와 영수증에도 공개 범위를 넣는다. 확인한 영수증도 새 영수증의 원본이 될 수 있으므로 뺀 상태만 적는다.
var duplicateSQL = `SELECT r.id, r.scan_id, r.kind, r.pages, r.merchant_name, r.reg_no, r.issued_at, r.issued_tz,
	r.issued_on::text, r.time_known, r.currency, r.total_minor, r.receipt_no, r.approval_no,
	(SELECT t.id FROM ledger_transactions t WHERE t.id = r.transaction_id AND t.deleted_at IS NULL AND ` + pgkit.VisibleClause("t", 1) + `),
	(SELECT coalesce(jsonb_agg(jsonb_build_object('page', f.page, 'sha', f.sha256_hex, 'dhash', f.dhash::bigint::text) ORDER BY f.page), '[]')
		FROM receipt_files f WHERE f.scan_id = r.scan_id)
FROM receipts r
WHERE ` + pgkit.VisibleClause("r", 1) + ` AND r.deleted_at IS NULL AND r.review_state NOT IN ('duplicate', 'rejected')
	AND r.id <> $2 AND r.scan_id::text <> $3
	AND (EXISTS (SELECT 1 FROM receipt_files f WHERE f.scan_id = r.scan_id AND f.sha256_hex = ANY($4::text[]))
		OR (r.approval_no = $5 AND r.total_minor = $8 AND r.currency = $9)
		OR (r.receipt_no = $6 AND r.issued_on = $7::text::date)
		OR (r.issued_on = $7::text::date AND r.total_minor = $8 AND r.currency = $9)
		OR (r.total_minor = $8 AND r.currency = $9 AND EXISTS (SELECT 1 FROM receipt_files f, unnest($10::bigint[]) AS own(dhash)
			WHERE f.scan_id = r.scan_id AND bit_count(f.dhash # own.dhash::bit(64)) <= 6)))
ORDER BY r.id LIMIT 200`

type fileRow struct {
	Page  int     `json:"page"`
	SHA   string  `json:"sha"`
	DHash *string `json:"dhash"`
}

// DuplicateCandidates는 파일, 번호, 날짜와 합계, 사진 가운데 하나라도 같은 영수증이다. 휴지통에 있거나 제외한 영수증과
// 이미 중복으로 표시한 영수증은 뺀다. 같은 영수증인지는 receipt.CompareReceipts가 판정한다.
func (s MatchStore) DuplicateCandidates(ctx context.Context, userSub string, own app.DuplicateCandidate) ([]app.DuplicateCandidate, error) {
	fingerprint := own.Fingerprint
	hashes := make([]int64, 0, len(fingerprint.DHash))
	for _, hash := range fingerprint.DHash {
		hashes = append(hashes, int64(hash)) // 비트를 그대로 옮긴다
	}
	rows, err := s.DB(ctx).Query(ctx, duplicateSQL, userSub, own.ReceiptID, fingerprint.ScanID, fingerprint.SHA256,
		optional(fingerprint.ApprovalNo), optional(fingerprint.ReceiptNo), optional(fingerprint.IssuedOn),
		fingerprint.TotalMinor, optional(fingerprint.Currency), hashes)
	if err != nil {
		return nil, pgkit.DatabaseError(err)
	}
	found, err := pgx.CollectRows(rows, scanDuplicate)
	return found, pgkit.DatabaseError(err)
}

func scanDuplicate(row pgx.CollectableRow) (app.DuplicateCandidate, error) {
	var value app.Receipt
	var raw []byte
	if err := row.Scan(&value.ID, &value.ScanID, &value.Kind, &value.Pages, &value.MerchantName, &value.RegNo, &value.IssuedAt, &value.IssuedTZ,
		&value.IssuedOn, &value.TimeKnown, &value.Currency, &value.TotalMinor, &value.ReceiptNo, &value.ApprovalNo, &value.TransactionID, &raw); err != nil {
		return app.DuplicateCandidate{}, err
	}
	var rows []fileRow
	if err := json.Unmarshal(raw, &rows); err != nil {
		return app.DuplicateCandidate{}, err
	}
	files := make([]app.ScanFile, 0, len(rows))
	for _, row := range rows {
		file := app.ScanFile{Page: row.Page, SHA256Hex: row.SHA}
		if row.DHash != nil {
			signed, err := strconv.ParseInt(*row.DHash, 10, 64)
			if err != nil {
				return app.DuplicateCandidate{}, err
			}
			hash := uint64(signed)
			file.DHash = &hash
		}
		files = append(files, file)
	}
	return app.DuplicateCandidate{ReceiptID: value.ID, TransactionID: value.TransactionID, Fingerprint: app.NewFingerprint(value, files)}, nil
}

// 상대의 비공개 계정으로 낸 공동 거래에서는 카드 번호를 읽지 않는다.
var targetSQL = `SELECT t.id, t.version, t.occurred_at, t.booked_on::text, t.total_minor, t.currency, coalesce(m.name, t.merchant_text),
	(SELECT a.mask FROM ledger_entries e JOIN ledger_accounts a ON a.id = e.account_id
		WHERE e.transaction_id = t.id AND length(a.mask) = 4 AND ` + pgkit.VisibleClause("a", 1) + ` ORDER BY e.amount_minor, e.id LIMIT 1),
	(SELECT coalesce(array_agg(r.id ORDER BY r.id), '{}') FROM receipts r
		WHERE r.transaction_id = t.id AND r.deleted_at IS NULL AND ` + pgkit.VisibleClause("r", 1) + `)
FROM ledger_transactions t LEFT JOIN merchants m ON m.id = t.merchant_id
WHERE ` + pgkit.VisibleClause("t", 1) + ` AND t.deleted_at IS NULL AND t.status <> 'voided'
	AND t.type = CASE WHEN $2::bigint < 0 THEN 'refund' ELSE 'expense' END
	AND t.total_minor = abs($2::bigint) AND t.currency = $3 AND t.booked_on BETWEEN $4::text::date AND $5::text::date
ORDER BY t.booked_on, t.id LIMIT 200`

// MatchTargets는 금액과 통화가 같은 거래이다. 합계가 음수이면 환불을, 양수이면 지출을 찾는다.
func (s MatchStore) MatchTargets(ctx context.Context, userSub string, query app.MatchQuery) ([]app.MatchTarget, error) {
	rows, err := s.DB(ctx).Query(ctx, targetSQL, userSub, query.Total.Minor, query.Total.Currency, string(query.From), string(query.To))
	if err != nil {
		return nil, pgkit.DatabaseError(err)
	}
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (app.MatchTarget, error) {
		var value app.MatchTarget
		err := row.Scan(&value.TransactionID, &value.Version, &value.OccurredAt, &value.BookedOn, &value.Total.Minor, &value.Total.Currency,
			&value.MerchantName, &value.Last4, &value.ReceiptIDs)
		return value, err
	})
	return found, pgkit.DatabaseError(err)
}

// CaptureDraft는 결제로 만든 거래인지 확인한다. 그런 거래의 ID는 마지막 바이트만 결제와 다르다(ledger.MadeFromCapture).
// 상대의 결제도 확인하지만 참인지만 알려 주고 내용은 읽지 않는다.
func (s MatchStore) CaptureDraft(ctx context.Context, transactionID domain.ID) (bool, error) {
	var draft bool
	err := s.DB(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM ledger_captures c WHERE c.transaction_id = $1
		AND substring(uuid_send(c.id) FROM 1 FOR 15) = substring(uuid_send(c.transaction_id) FROM 1 FOR 15))`, transactionID).Scan(&draft)
	return draft, pgkit.DatabaseError(err)
}

func optional(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}
