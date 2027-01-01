package places

import (
	"context"

	"github.com/jackc/pgx/v5"

	pgkit "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

var _ app.ReceiptVisitRepo = SignalStore{}

// sigReceiptSQL의 $1은 조회하는 사람이다. 가게의 장소가 비어 있으면 같은 등록번호의 가게가 모두 한 장소를 가리킬 때만 그 장소를 쓴다.
var sigReceiptSQL = `SELECT r.id, r.kind, r.review_state, r.visibility, t.id, t.place_id, t.visit_id,
	coalesce(m.place_id, (SELECT min(o.place_id::text)::uuid FROM merchants o
		WHERE o.reg_no = r.reg_no AND o.place_id IS NOT NULL HAVING count(DISTINCT o.place_id) = 1)),
	coalesce(t.trip_id, s.trip_id), t.card_id, r.merchant_name, r.phone_norm, r.reg_no, r.issued_at, r.issued_tz, r.time_known,
	ST_Y(s.geom::geometry), ST_X(s.geom::geometry), r.deleted_at IS NOT NULL
FROM receipts r JOIN receipt_scans s ON s.id = r.scan_id
LEFT JOIN ledger_transactions t ON t.id = r.transaction_id AND t.deleted_at IS NULL AND ` + pgkit.VisibleClause("t", 1) + `
LEFT JOIN merchants m ON m.id = coalesce(t.merchant_id, r.merchant_id)`

var sigLockReceiptSQL = sigReceiptSQL + `
WHERE r.id = $2 AND ` + pgkit.VisibleClause("r", 1) + `
FOR UPDATE OF r`

func sigScanReceipt(row pgx.Row) (app.ReceiptSource, bool, error) {
	var source app.ReceiptSource
	var lat, lng *float64
	var deleted bool
	err := row.Scan(&source.ReceiptID, &source.Kind, &source.ReviewState, &source.Visibility, &source.TransactionID, &source.PlaceID,
		&source.VisitID, &source.MerchantPlaceID, &source.TripID, &source.CardID, &source.MerchantName, &source.Phone, &source.RegNo,
		&source.IssuedAt, &source.IssuedTZ, &source.TimeKnown, &lat, &lng, &deleted)
	source.At = sigPoint(lat, lng)
	return source, deleted, err
}

func (s SignalStore) LockReceiptSource(ctx context.Context, userSub string, receiptID domain.ID) (app.ReceiptSource, bool, error) {
	db, err := s.sigTx(ctx)
	if err != nil {
		return app.ReceiptSource{}, false, err
	}
	source, deleted, err := sigScanReceipt(db.QueryRow(ctx, sigLockReceiptSQL, userSub, receiptID))
	if err != nil {
		return app.ReceiptSource{}, false, pgkit.DatabaseError(err)
	}
	return source, deleted, nil
}
