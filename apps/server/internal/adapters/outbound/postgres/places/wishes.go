package places

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

var _ app.WishRepo = Store{}

const wishesColumns = "w.id,w.place_id,w.trip_id,w.added_by,w.liked_by,w.reason,w.source_url,w.tags,w.notify_nearby,w.archived_at,w.version,w.created_at"

func wishesScan(row pgx.Row) (app.Wish, error) {
	var v app.Wish
	err := row.Scan(&v.ID, &v.PlaceID, &v.TripID, &v.AddedBy, &v.LikedBy, &v.Reason, &v.SourceURL, &v.Tags, &v.NotifyNearby, &v.ArchivedAt, &v.Version, &v.CreatedAt)
	return v, kit.DatabaseError(err)
}

func (s Store) Wishes(ctx context.Context, _ string, query app.WishQuery) (ports.Page[app.Wish], error) {
	limit, cursor, err := kit.CursorParams[kit.TimeCursor](query.PageRequest)
	if err != nil {
		return ports.Page[app.Wish]{}, err
	}
	sql, args := wishesListSQL(query, limit, cursor)
	rows, err := s.DB(ctx).Query(ctx, sql, args...)
	items, err := placesCollect(rows, err, wishesScan)
	if err != nil {
		return ports.Page[app.Wish]{}, err
	}
	return kit.MakeCursorPage(items, limit, func(v app.Wish) kit.TimeCursor { return kit.NewTimeCursor(v.CreatedAt, v.ID) })
}

func wishesListSQL(query app.WishQuery, limit int, cursor *kit.TimeCursor) (string, []any) {
	c := placesWhere{args: []any{limit + 1}, parts: []string{"w.deleted_at IS NULL", "w.archived_at IS NULL"}}
	if query.Archived {
		c.parts[1] = "w.archived_at IS NOT NULL"
	}
	if query.TripID != nil {
		c.add("w.trip_id=?", *query.TripID)
	}
	if cursor != nil {
		c.before("w.created_at,w.id", cursor.Time(), cursor.ID)
	}
	return "SELECT " + wishesColumns + " FROM wish_places w WHERE " + strings.Join(c.parts, " AND ") + " ORDER BY w.created_at DESC,w.id DESC LIMIT $1", c.args
}

func (s Store) LockWish(ctx context.Context, _ string, id domain.ID) (app.Wish, error) {
	return wishesScan(s.DB(ctx).QueryRow(ctx, "SELECT "+wishesColumns+" FROM wish_places w WHERE w.id=$1 AND w.deleted_at IS NULL FOR UPDATE", id))
}

// LockActiveWish는 두 사람이 동시에 찜해도 하나만 생기도록 장소를 먼저 잠근다.
func (s Store) LockActiveWish(ctx context.Context, _ string, placeID domain.ID) (app.Wish, error) {
	db := s.DB(ctx)
	if err := placesExec(ctx, db, "SELECT 1 FROM places WHERE id=$1 FOR NO KEY UPDATE", placeID); err != nil {
		return app.Wish{}, err
	}
	return wishesScan(db.QueryRow(ctx, "SELECT "+wishesColumns+" FROM wish_places w WHERE w.place_id=$1 AND w.archived_at IS NULL AND w.deleted_at IS NULL FOR UPDATE", placeID))
}

// SaveWish는 찜한 장소를 휴대폰에도 보내도록 in_use를 켠다.
func (s Store) SaveWish(ctx context.Context, _ string, v app.Wish, expected int) (app.Wish, error) {
	db := s.DB(ctx)
	if v.LikedBy == nil {
		v.LikedBy = []string{}
	}
	if v.Tags == nil {
		v.Tags = []string{}
	}
	args := []any{v.ID, v.TripID, v.LikedBy, v.Reason, v.SourceURL, v.Tags, v.NotifyNearby, v.ArchivedAt}
	var saved app.Wish
	var err error
	if expected == 0 {
		saved, err = wishesScan(db.QueryRow(ctx, `INSERT INTO wish_places AS w (id,trip_id,liked_by,reason,source_url,tags,notify_nearby,archived_at,place_id,added_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING `+wishesColumns, append(args, v.PlaceID, v.AddedBy)...))
	} else {
		saved, err = kit.UpdateVersion(ctx, db, wishesScan, `UPDATE wish_places w SET trip_id=$2,liked_by=$3,reason=$4,source_url=$5,tags=$6,notify_nearby=$7,archived_at=$8,
			version=version+1,updated_at=now() WHERE w.id=$1 AND w.version=$9 AND w.deleted_at IS NULL RETURNING `+wishesColumns,
			"SELECT version FROM wish_places WHERE id=$1 AND deleted_at IS NULL", append(args, expected)...)
	}
	if err != nil {
		return app.Wish{}, err
	}
	_, err = db.Exec(ctx, placesUse, saved.PlaceID, nil)
	return saved, kit.DatabaseError(err)
}

func (s Store) DeleteWish(ctx context.Context, _ string, id domain.ID) error {
	return placesExec(ctx, s.DB(ctx), "UPDATE wish_places SET deleted_at=now(),version=version+1,updated_at=now() WHERE id=$1 AND deleted_at IS NULL", id)
}
