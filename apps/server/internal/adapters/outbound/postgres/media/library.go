package media

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// LibraryStore는 갤러리와 앨범의 저장소이다.
type LibraryStore struct{ kit.Source }

var _ app.LibraryStore = LibraryStore{}

// needsPlayback은 원본은 있고 재생본이 없는 동영상이다. 코덱이 H.264로 확인된 MP4와 브라우저가 재생하는 WebM은 뺀다.
// 코덱을 모르는 MP4는 HEVC일 수 있으므로 넣는다.
const needsPlayback = `m.media_type='video' AND m.original_state='stored' AND m.processing_status<>'failed'
	AND (m.mime_type='video/quicktime' OR m.mime_type='video/mp4' AND m.exif_raw->>'codec' IS DISTINCT FROM 'h264')
	AND NOT EXISTS (SELECT 1 FROM media_variants v WHERE v.media_id=m.id AND v.kind='playback')`

// takenOrAdded는 목록의 정렬 시각이다.
const takenOrAdded = "coalesce(m.taken_at,m.created_at)"

// libraryQuery는 media_items m의 조건을 모은다.
type libraryQuery struct {
	where []string
	args  []any
}

// add의 condition에서 %s는 value의 자리 번호가 된다.
func (q *libraryQuery) add(condition string, value any) {
	q.where = append(q.where, fmt.Sprintf(condition, q.arg(value)))
}

func (q *libraryQuery) arg(value any) string {
	q.args = append(q.args, value)
	return fmt.Sprintf("$%d", len(q.args))
}

func (q *libraryQuery) sql() string { return strings.Join(q.where, " AND ") }

// liveOrTrashed는 휴지통의 사진만, 또는 휴지통을 뺀 사진만 남기는 조건이다.
func liveOrTrashed(trashed bool) string {
	if trashed {
		return "m.deleted_at IS NOT NULL AND " + LiveTrip("m")
	}
	return Live("m")
}

func isSet(value *bool) bool { return value != nil && *value }

// newLibraryQuery는 Query, Cursor, Limit을 뺀 모든 조건이다.
func newLibraryQuery(query ports.MediaListQuery) *libraryQuery {
	q := &libraryQuery{where: []string{liveOrTrashed(isSet(query.Deleted))}}
	for _, filter := range []struct {
		condition string
		id        *domain.ID
	}{{"m.trip_id=%s", query.TripID}, {"m.day_id=%s", query.DayID}, {"m.card_id=%s", query.CardID}, {"m.visit_id=%s", query.VisitID},
		{"EXISTS (SELECT 1 FROM album_items i WHERE i.media_id=m.id AND i.album_id=%s)", query.AlbumID}} {
		if filter.id != nil {
			q.add(filter.condition, *filter.id)
		}
	}
	if query.MediaType != nil {
		q.add("m.media_type=%s", *query.MediaType)
	}
	if query.Place != nil {
		q.add("m.place_label=%s", *query.Place)
	}
	if query.AITag != nil {
		q.add("%s=ANY(m.ai_tags)", *query.AITag)
	}
	if query.Scene != nil {
		q.add("m.ai_scene=%s", *query.Scene)
	}
	if query.Favorite != nil {
		q.add("m.is_favorite=%s", *query.Favorite)
	}
	if query.From != nil {
		q.add(DayOf("m")+">=%s::text::date", *query.From)
	}
	if query.To != nil {
		q.add(DayOf("m")+"<=%s::text::date", *query.To)
	}
	if isSet(query.CollapseBursts) {
		q.where = append(q.where, "m.is_group_primary")
	}
	if isSet(query.NeedsPlayback) {
		q.where = append(q.where, needsPlayback)
	}
	return q
}

// albumCursor는 앨범 순서의 위치이다.
type albumCursor struct {
	Position float64   `json:"p"`
	ID       domain.ID `json:"i"`
}

func (c albumCursor) Valid() bool { return c.ID.Valid() }

func (s LibraryStore) ListMedia(ctx context.Context, query ports.MediaListQuery) (ports.Page[domain.MediaItem], error) {
	q := newLibraryQuery(query)
	if query.AlbumID != nil {
		return s.listAlbumMedia(ctx, query, q)
	}
	limit, cursor, err := kit.CursorParams[kit.TimeCursor](query.PageRequest)
	if err != nil {
		return ports.Page[domain.MediaItem]{}, err
	}
	if cursor != nil {
		q.where = append(q.where, fmt.Sprintf("(%[1]s<%[2]s OR %[1]s=%[2]s AND m.id>%[3]s)", takenOrAdded, q.arg(cursor.Time()), q.arg(cursor.ID)))
	}
	items, err := s.media(ctx, "SELECT "+Columns("m")+" FROM media_items m WHERE "+q.sql()+" ORDER BY "+takenOrAdded+" DESC,m.id LIMIT "+q.arg(limit+1), q)
	if err != nil {
		return ports.Page[domain.MediaItem]{}, err
	}
	return kit.MakeCursorPage(items, limit, func(item domain.MediaItem) kit.TimeCursor {
		at := item.CreatedAt
		if item.TakenAt != nil {
			at = *item.TakenAt
		}
		return kit.NewTimeCursor(at, item.ID)
	})
}

func (s LibraryStore) listAlbumMedia(ctx context.Context, query ports.MediaListQuery, q *libraryQuery) (ports.Page[domain.MediaItem], error) {
	var page ports.Page[domain.MediaItem]
	limit, cursor, err := kit.CursorParams[albumCursor](query.PageRequest)
	if err != nil {
		return page, err
	}
	q.add("a.album_id=%s", *query.AlbumID)
	if cursor != nil {
		q.where = append(q.where, fmt.Sprintf("(a.position,m.id)>(%s::float8,%s::uuid)", q.arg(cursor.Position), q.arg(cursor.ID)))
	}
	sql := "SELECT " + Columns("m") + ",a.position FROM album_items a JOIN media_items m ON m.id=a.media_id WHERE " + q.sql() +
		" ORDER BY a.position,m.id LIMIT " + q.arg(limit+1)
	rows, err := s.DB(ctx).Query(ctx, sql, q.args...)
	if err != nil {
		return page, kit.DatabaseError(err)
	}
	type placed struct {
		item     domain.MediaItem
		position float64
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (value placed, err error) {
		value.item, err = ScanItem(row, &value.position)
		return value, err
	})
	if err != nil {
		return page, kit.DatabaseError(err)
	}
	found, err := kit.MakeCursorPage(items, limit, func(value placed) albumCursor { return albumCursor{Position: value.position, ID: value.item.ID} })
	page.NextCursor = found.NextCursor
	for _, value := range found.Items {
		page.Items = append(page.Items, value.item)
	}
	return page, err
}

func (s LibraryStore) media(ctx context.Context, sql string, q *libraryQuery) ([]domain.MediaItem, error) {
	rows, err := s.DB(ctx).Query(ctx, sql, q.args...)
	if err != nil {
		return nil, kit.DatabaseError(err)
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.MediaItem, error) { return ScanItem(row) })
	return items, kit.DatabaseError(err)
}

func (s LibraryStore) MediaByID(ctx context.Context, ids []domain.ID, deleted bool) ([]domain.MediaItem, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	return s.media(ctx, "SELECT "+Columns("m")+" FROM media_items m WHERE m.id=ANY($1::uuid[]) AND "+liveOrTrashed(deleted), &libraryQuery{args: []any{ids}})
}

func (s LibraryStore) ListDates(ctx context.Context, query ports.MediaListQuery) ([]app.DateCount, error) {
	q := newLibraryQuery(query)
	rows, err := s.DB(ctx).Query(ctx, "SELECT "+DayOf("m")+"::text AS day,count(*) FROM media_items m WHERE "+q.sql()+" GROUP BY day ORDER BY day DESC", q.args...)
	if err != nil {
		return nil, kit.DatabaseError(err)
	}
	dates, err := pgx.CollectRows(rows, pgx.RowToStructByPos[app.DateCount])
	return dates, kit.DatabaseError(err)
}

// detailSQL의 마지막 열은 원본의 저장과 대조가 끝난 시각의 상한이다. 저장한 시각을 따로 남기지 않으므로 마지막으로 바뀐 시각을 쓴다.
// 그래서 사진을 고치면 다음 백업까지 비지만, 복사하지 않은 원본을 복사했다고 알리지는 않는다.
var detailSQL = "SELECT " + Columns("m") + `,
	ARRAY(SELECT t.id FROM ledger_attachments x JOIN ledger_transactions t ON t.id=x.transaction_id
		WHERE x.media_id=m.id AND t.deleted_at IS NULL AND ` + kit.VisibleClause("t", 2) + ` ORDER BY t.booked_on DESC,t.id DESC),
	ARRAY(SELECT b.id FROM media_items b WHERE b.burst_group_id=m.burst_group_id AND (b.id=m.id OR ` + Live("b") + `) ORDER BY b.taken_at,b.id),
	ARRAY(SELECT e.frame_ms FROM media_embeddings e WHERE e.media_id=m.id ORDER BY e.frame_ms),
	CASE WHEN m.original_state='stored' AND m.processing_status='ready'
		AND NOT EXISTS (SELECT 1 FROM media_uploads u WHERE u.media_id=m.id AND u.role='original' AND u.status<>'done')
		AND NOT EXISTS (SELECT 1 FROM outbox_jobs j WHERE j.job_type='media.verify' AND j.payload=to_jsonb(m.id) AND j.status<>'done')
		THEN greatest(m.created_at,m.updated_at) END
	FROM media_items m WHERE m.id=$1`

func (s LibraryStore) GetMedia(ctx context.Context, userSub string, id domain.ID) (app.MediaRecord, error) {
	var record app.MediaRecord
	var err error
	record.MediaItem, err = ScanItem(s.DB(ctx).QueryRow(ctx, detailSQL, id, userSub),
		&record.TransactionIDs, &record.BurstIDs, &record.ScenesMs, &record.OriginalVerifiedBefore)
	return record, err
}

func (s LibraryStore) MediaVariants(ctx context.Context, ids []domain.ID) (map[domain.ID][]domain.MediaVariant, error) {
	return Variants(ctx, s.DB(ctx), ids)
}
