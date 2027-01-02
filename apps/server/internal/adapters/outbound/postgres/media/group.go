package media

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// LockGroup은 여행 행을 잠근다. 여행과 사진을 함께 바꾸는 다른 요청도 여행부터 잠근다. 여행이 없는 사진은 한 번에 하나만 계산한다.
func (s AnalyzeStore) LockGroup(ctx context.Context, tripID *domain.ID) error {
	db := s.DB(ctx)
	if _, ok := db.(pgx.Tx); !ok {
		return errors.New("group lock requires a transaction")
	}
	if tripID == nil {
		_, err := db.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext('media.group'))")
		return kit.DatabaseError(err)
	}
	var id domain.ID
	return kit.DatabaseError(db.QueryRow(ctx, "SELECT id FROM trips WHERE id=$1 FOR UPDATE", *tripID).Scan(&id))
}

func (s AnalyzeStore) GroupPhotos(ctx context.Context, tripID *domain.ID, from, to time.Time) ([]domain.MediaItem, error) {
	rows, err := s.DB(ctx).Query(ctx, "SELECT "+Columns("m")+`,m.embedding FROM media_items m
		WHERE m.trip_id IS NOT DISTINCT FROM $1 AND m.media_type='photo' AND m.deleted_at IS NULL AND m.taken_at>=$2 AND m.taken_at<$3
		ORDER BY m.taken_at,m.id`, tripID, from, to)
	if err != nil {
		return nil, kit.DatabaseError(err)
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.MediaItem, error) { return scanEmbedded(row) })
	return items, kit.DatabaseError(err)
}

func (s AnalyzeStore) SaveGroups(ctx context.Context, marks []app.GroupMark) error {
	ids, versions := make([]domain.ID, len(marks)), make([]int, len(marks))
	groups, primary := make([]*domain.ID, len(marks)), make([]bool, len(marks))
	for i, mark := range marks {
		ids[i], versions[i], groups[i], primary[i] = mark.ID, mark.Version, mark.GroupID, mark.Primary
	}
	tag, err := s.DB(ctx).Exec(ctx, `UPDATE media_items m SET burst_group_id=n.burst,is_group_primary=n.main,version=m.version+1,updated_at=now()
		FROM unnest($1::uuid[],$2::int[],$3::uuid[],$4::bool[]) AS n(id,version,burst,main) WHERE m.id=n.id AND m.version=n.version`,
		ids, versions, groups, primary)
	if err == nil && tag.RowsAffected() != int64(len(marks)) {
		return domain.ErrJobPending
	}
	return kit.DatabaseError(err)
}
