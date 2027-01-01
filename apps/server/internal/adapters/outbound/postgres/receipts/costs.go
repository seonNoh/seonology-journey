package receipts

import (
	"context"
	"time"

	pgkit "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/receipts"
)

var _ app.CostRepo = Store{}

// ModelCostSince는 공개 범위를 확인하지 않는다. 서버 지표에 쓰는 합계 하나만 반환하며 API로 보내지 않는다.
func (s Store) ModelCostSince(ctx context.Context, since time.Time) (string, error) {
	var total string
	err := s.DB(ctx).QueryRow(ctx, `SELECT coalesce(sum((usage->>'cost_usd')::numeric),0)::text FROM receipt_scans WHERE created_at>=$1`, since).
		Scan(&total)
	return total, pgkit.DatabaseError(err)
}
