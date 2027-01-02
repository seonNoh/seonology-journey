package media

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

func (s LibraryStore) LockTrips(ctx context.Context, mediaIDs []domain.ID, target *domain.ID) error {
	_, err := s.DB(ctx).Exec(ctx, `SELECT 1 FROM trips WHERE id=$2 OR id IN (SELECT trip_id FROM media_items WHERE id=ANY($1::uuid[]))
		ORDER BY id FOR UPDATE`, mediaIDs, target)
	return kit.DatabaseError(err)
}

func (s LibraryStore) exists(ctx context.Context, sql string, args ...any) (bool, error) {
	var found bool
	err := s.DB(ctx).QueryRow(ctx, "SELECT EXISTS ("+sql+")", args...).Scan(&found)
	return found, kit.DatabaseError(err)
}

func (s LibraryStore) TripLive(ctx context.Context, id domain.ID) (bool, error) {
	return s.exists(ctx, "SELECT 1 FROM trips WHERE id=$1 AND deleted_at IS NULL", id)
}

func (s LibraryStore) VisitLive(ctx context.Context, id domain.ID) (bool, error) {
	return s.exists(ctx, "SELECT 1 FROM place_visits WHERE id=$1 AND deleted_at IS NULL", id)
}

// LockMedia는 앨범에 넣는 요청이 잡는 외래 키 잠금과 겹치지 않도록 FOR NO KEY UPDATE를 쓴다.
func (s LibraryStore) LockMedia(ctx context.Context, ids []domain.ID) ([]app.LockedMedia, error) {
	rows, err := s.DB(ctx).Query(ctx, `SELECT m.id,m.version,m.deleted_at IS NOT NULL,m.trip_id,NOT `+LiveTrip("m")+`,m.uploader_sub,m.taken_at,
		m.geom IS NOT NULL,m.burst_group_id IS NOT NULL
		FROM media_items m WHERE m.id=ANY($1::uuid[]) ORDER BY m.id FOR NO KEY UPDATE OF m`, ids)
	if err != nil {
		return nil, kit.DatabaseError(err)
	}
	locked, err := pgx.CollectRows(rows, pgx.RowToStructByPos[app.LockedMedia])
	return locked, kit.DatabaseError(err)
}

const batchChanged = ",version=m.version+1,updated_at=now() WHERE m.id=$1"

// batchSetTripSQL은 사진을 옮기고 날짜를 다시 찾는다. 카드, 방문, 장소, 연속 사진의 묶음은 앞 여행의 것이므로 비운다.
const batchSetTripSQL = `UPDATE media_items m SET trip_id=$2,card_id=NULL,visit_id=NULL,place_id=NULL,burst_group_id=NULL,is_group_primary=true,
	day_id=(SELECT d.id FROM trip_days d JOIN trips t ON t.id=d.trip_id WHERE d.trip_id=$2
		AND d.travel_date=coalesce(m.taken_on,(m.taken_at AT TIME ZONE t.timezone)::date))` + batchChanged

func (s LibraryStore) ApplyBatch(ctx context.Context, id domain.ID, in app.BatchInput) error {
	tx, ok := s.DB(ctx).(pgx.Tx)
	if !ok {
		return errors.New("media batch requires a transaction")
	}
	type statement struct {
		sql  string
		args []any
	}
	var statements []statement
	add := func(sql string, args ...any) {
		statements = append(statements, statement{sql, append([]any{id}, args...)})
	}
	// 여행의 표지는 그 여행의 보이는 사진이어야 한다.
	clearCover := func() {
		add("UPDATE trips SET cover_media_id=NULL,updated_at=now(),version=version+1 WHERE cover_media_id=$1")
	}
	switch in.Action {
	case app.BatchTrash:
		add("UPDATE media_items m SET deleted_at=now()" + batchChanged)
		clearCover()
	case app.BatchRestore:
		add("UPDATE media_items m SET deleted_at=NULL" + batchChanged)
	case app.BatchFavorite, app.BatchUnfavorite:
		add("UPDATE media_items m SET is_favorite=$2"+batchChanged, in.Action == app.BatchFavorite)
	case app.BatchSetTrip:
		add(batchSetTripSQL, in.TripID)
		clearCover()
	case app.BatchSetVisit:
		add("UPDATE media_items m SET visit_id=$2,place_id=(SELECT v.place_id FROM place_visits v WHERE v.id=$2)"+batchChanged, in.VisitID)
	case app.BatchSetPrimary:
		add(`UPDATE media_items o SET is_group_primary=false,primary_locked=false,version=o.version+1,updated_at=now() FROM media_items m
			WHERE m.id=$1 AND o.burst_group_id=m.burst_group_id AND o.id<>m.id AND (o.is_group_primary OR o.primary_locked)`)
		add("UPDATE media_items m SET is_group_primary=true,primary_locked=true" + batchChanged)
	default:
		return fmt.Errorf("%w: 사진 처리", domain.ErrValidation)
	}
	// 트랜잭션 안의 BeginFunc는 저장점이다.
	return kit.DatabaseError(pgx.BeginFunc(ctx, tx, func(tx pgx.Tx) error {
		for _, s := range statements {
			if _, err := tx.Exec(ctx, s.sql, s.args...); err != nil {
				return err
			}
		}
		return nil
	}))
}

func (s LibraryStore) TouchAlbumsOf(ctx context.Context, mediaIDs []domain.ID) error {
	_, err := s.DB(ctx).Exec(ctx, `WITH touched AS (SELECT id FROM albums WHERE id IN (SELECT album_id FROM album_items WHERE media_id=ANY($1::uuid[]))
			ORDER BY id FOR NO KEY UPDATE)
		UPDATE albums a SET version=a.version+1,updated_at=now() FROM touched WHERE a.id=touched.id`, mediaIDs)
	return kit.DatabaseError(err)
}
