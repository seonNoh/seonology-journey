package postgres

import (
	"context"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

type Highlights struct{ *Store }

func (r Highlights) ListHighlights(ctx context.Context, trip domain.ID) ([]domain.ID, error) {
	return collect(ctx, r.db(ctx), func(row scanner) (domain.ID, error) {
		var id domain.ID
		return id, databaseError(row.Scan(&id))
	}, `SELECT h.media_id FROM trip_highlights h JOIN media_items ON media_items.id=h.media_id AND `+liveMedia+`
		WHERE h.trip_id=$1 ORDER BY h.position`, trip)
}

func (r Highlights) ReplaceHighlights(ctx context.Context, trip domain.ID, media []domain.ID) error {
	if err := execute(ctx, r.db(ctx), "DELETE FROM trip_highlights WHERE trip_id=$1", trip); err != nil {
		return err
	}
	ids := make([]string, 0, len(media))
	for _, id := range media {
		ids = append(ids, id.String())
	}
	tag, err := r.db(ctx).Exec(ctx, `INSERT INTO trip_highlights (trip_id,media_id,position)
		SELECT $1, media_items.id, selections.position-1 FROM unnest($2::text[]) WITH ORDINALITY AS selections(id,position)
		JOIN media_items ON media_items.id=selections.id::uuid AND media_items.trip_id=$1 AND media_items.media_type='photo' AND `+liveMedia, trip, ids)
	if err != nil {
		return databaseError(err)
	}
	if tag.RowsAffected() != int64(len(media)) {
		return domain.ErrValidation
	}
	return nil
}
