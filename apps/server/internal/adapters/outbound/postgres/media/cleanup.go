package media

import (
	"context"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

var cleanupSQL = `SELECT m.id,m.trip_id,m.media_type,m.taken_at,` + takenOrAdded + `,CASE WHEN m.original_state='stored' THEN m.byte_size ELSE 0 END,
		coalesce(m.width_px::bigint*m.height_px,0),m.dhash::text,m.sharpness,m.burst_group_id,m.is_group_primary,m.primary_locked,m.is_favorite
	FROM media_items m WHERE m.media_type IN ('photo','video') AND m.processing_status='ready' AND ($1::uuid IS NULL OR m.trip_id=$1) AND ` + Live("m")

func (s LibraryStore) CleanupPhotos(ctx context.Context, tripID *domain.ID) ([]app.CleanupPhoto, error) {
	rows, err := s.DB(ctx).Query(ctx, cleanupSQL, tripID)
	if err != nil {
		return nil, kit.DatabaseError(err)
	}
	photos, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (app.CleanupPhoto, error) {
		var p app.CleanupPhoto
		var hash *string
		if err := row.Scan(&p.ID, &p.TripID, &p.Type, &p.TakenAt, &p.SortAt, &p.ByteSize, &p.Pixels, &hash, &p.Sharpness,
			&p.BurstID, &p.Primary, &p.Locked, &p.Favorite); err != nil {
			return p, err
		}
		if hash != nil {
			bits, err := strconv.ParseUint(*hash, 2, 64)
			if err != nil {
				return p, fmt.Errorf("stored dhash: %w", err)
			}
			p.DHash = &bits
		}
		return p, nil
	})
	return photos, kit.DatabaseError(err)
}
