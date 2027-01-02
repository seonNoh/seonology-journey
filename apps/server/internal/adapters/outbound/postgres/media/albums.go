package media

import (
	"context"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// albumListCursor는 최근에 만든 앨범부터의 위치이다.
type albumListCursor struct {
	ID domain.ID `json:"i"`
}

func (c albumListCursor) Valid() bool { return c.ID.Valid() }

func (s LibraryStore) ListAlbums(ctx context.Context, tripID *domain.ID, request ports.PageRequest) (ports.Page[app.Album], error) {
	var page ports.Page[app.Album]
	limit, cursor, err := kit.CursorParams[albumListCursor](request)
	if err != nil {
		return page, err
	}
	var after *domain.ID
	if cursor != nil {
		after = &cursor.ID
	}
	rows, err := s.DB(ctx).Query(ctx, "SELECT "+AlbumColumns+" FROM albums a WHERE "+LiveTrip("a")+
		" AND ($1::uuid IS NULL OR a.trip_id=$1) AND ($2::uuid IS NULL OR a.id<$2) ORDER BY a.id DESC LIMIT $3", tripID, after, limit+1)
	if err != nil {
		return page, kit.DatabaseError(err)
	}
	albums, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (app.Album, error) { return ScanAlbum(row) })
	if err != nil {
		return page, kit.DatabaseError(err)
	}
	return kit.MakeCursorPage(albums, limit, func(album app.Album) albumListCursor { return albumListCursor{album.ID} })
}

func (s LibraryStore) GetAlbum(ctx context.Context, id domain.ID) (app.Album, error) {
	return ScanAlbum(s.DB(ctx).QueryRow(ctx, "SELECT "+AlbumColumns+" FROM albums a WHERE a.id=$1 AND "+LiveTrip("a"), id))
}

func (s LibraryStore) CreateAlbum(ctx context.Context, userSub string, in app.AlbumInput) error {
	db := s.DB(ctx)
	if _, err := db.Exec(ctx, "INSERT INTO albums (id,title,trip_id,created_by) VALUES ($1,$2,$3,$4)", in.ID, in.Title, in.TripID, userSub); err != nil {
		return kit.DatabaseError(err)
	}
	return placeAlbumItems(ctx, db, in.ID, in.MediaIDs)
}

// placeAlbumItems는 ids의 순서를 저장한다. 이미 있는 사진은 자리만 바꾼다.
func placeAlbumItems(ctx context.Context, db kit.Queryer, id domain.ID, ids []domain.ID) error {
	_, err := db.Exec(ctx, `INSERT INTO album_items (album_id,media_id,position)
		SELECT $1::uuid,x.media_id,x.position FROM unnest($2::uuid[]) WITH ORDINALITY AS x(media_id,position)
		ON CONFLICT (album_id,media_id) DO UPDATE SET position=excluded.position WHERE album_items.position<>excluded.position`, id, ids)
	return kit.DatabaseError(err)
}

func (s LibraryStore) PatchAlbum(ctx context.Context, id domain.ID, in app.AlbumPatch) error {
	_, err := kit.UpdateVersion(ctx, s.DB(ctx), func(row pgx.Row) (int, error) {
		var version int
		err := row.Scan(&version)
		return version, err
	}, `UPDATE albums SET title=coalesce($3,title),cover_media_id=CASE WHEN $4 THEN $5::uuid ELSE cover_media_id END,version=version+1,updated_at=now()
		WHERE id=$1 AND version=$2 RETURNING version`, "SELECT version FROM albums WHERE id=$1",
		id, in.Version, in.Title, in.CoverMediaID.Set, in.CoverMediaID.Value)
	return err
}

func (s LibraryStore) DeleteAlbum(ctx context.Context, id domain.ID) error {
	tag, err := s.DB(ctx).Exec(ctx, "DELETE FROM albums a WHERE a.id=$1 AND "+LiveTrip("a"), id)
	if err == nil && tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return kit.DatabaseError(err)
}

func (s LibraryStore) LockAlbum(ctx context.Context, id domain.ID) (int, error) {
	var version int
	err := s.DB(ctx).QueryRow(ctx, "SELECT a.version FROM albums a WHERE a.id=$1 AND "+LiveTrip("a")+" FOR NO KEY UPDATE OF a", id).Scan(&version)
	return version, kit.DatabaseError(err)
}

func (s LibraryStore) AlbumEntries(ctx context.Context, id domain.ID) ([]app.AlbumEntry, error) {
	rows, err := s.DB(ctx).Query(ctx, "SELECT i.media_id,NOT ("+Live("m")+`) FROM album_items i JOIN media_items m ON m.id=i.media_id
		WHERE i.album_id=$1 ORDER BY i.position,i.media_id`, id)
	if err != nil {
		return nil, kit.DatabaseError(err)
	}
	entries, err := pgx.CollectRows(rows, pgx.RowToStructByPos[app.AlbumEntry])
	return entries, kit.DatabaseError(err)
}

func (s LibraryStore) SaveAlbumEntries(ctx context.Context, id domain.ID, ids []domain.ID) error {
	db := s.DB(ctx)
	if _, err := db.Exec(ctx, "DELETE FROM album_items WHERE album_id=$1 AND media_id<>ALL($2::uuid[])", id, ids); err != nil {
		return kit.DatabaseError(err)
	}
	if err := placeAlbumItems(ctx, db, id, ids); err != nil {
		return err
	}
	_, err := db.Exec(ctx, `UPDATE albums SET cover_media_id=CASE WHEN cover_media_id=ANY($2::uuid[]) THEN cover_media_id END,version=version+1,updated_at=now()
		WHERE id=$1`, id, ids)
	return kit.DatabaseError(err)
}

func (s LibraryStore) MissingMedia(ctx context.Context, ids []domain.ID) (int, error) {
	var found int
	err := s.DB(ctx).QueryRow(ctx, "SELECT count(*) FROM media_items m WHERE m.id=ANY($1::uuid[]) AND "+Live("m"), ids).Scan(&found)
	return len(ids) - found, kit.DatabaseError(err)
}
