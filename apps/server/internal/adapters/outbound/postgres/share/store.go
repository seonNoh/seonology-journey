// Package share는 공유 링크와 원본 zip의 PostgreSQL 저장소이다.
//
// 공유 화면에 보내는 SQL은 여행, 날짜, 카드의 번호와 위치, 메모, 파일 이름을 읽지 않는다.
package share

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	pgmedia "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/media"
	appkit "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/share"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type Store struct{ kit.Source }

var _ app.Repository = Store{}

const linkColumns = "l.id,l.kind,l.trip_id,l.album_id,l.title,l.include_plan,l.allow_original,l.created_by,l.created_at,l.expires_at,l.revoked_at,l.view_count"

func scanLink(row pgx.Row) (app.Link, error) {
	var l app.Link
	err := row.Scan(&l.ID, &l.Kind, &l.TripID, &l.AlbumID, &l.Title, &l.IncludePlan, &l.AllowOriginal, &l.CreatedBy, &l.CreatedAt, &l.ExpiresAt,
		&l.RevokedAt, &l.ViewCount)
	return l, kit.DatabaseError(err)
}

// 여행이나 앨범이 휴지통에 없는 조건이다. 앨범은 지우면 행이 없어지므로 앨범이 속한 여행을 확인한다.
const (
	liveTrip  = "EXISTS (SELECT 1 FROM trips t WHERE t.id=%s AND t.deleted_at IS NULL)"
	liveAlbum = "EXISTS (SELECT 1 FROM albums a LEFT JOIN trips t ON t.id=a.trip_id WHERE a.id=%s AND t.deleted_at IS NULL)"
)

func live(trip, album string) string {
	return "(" + fmt.Sprintf(liveTrip, trip) + " OR " + fmt.Sprintf(liveAlbum, album) + ")"
}

func (s Store) CreateLink(ctx context.Context, l app.Link, tokenHash []byte) error {
	tag, err := s.DB(ctx).Exec(ctx, `INSERT INTO share_links
			(id,token_sha256,kind,trip_id,album_id,title,include_plan,allow_original,created_by,created_at,expires_at)
		SELECT $1::uuid,$2::bytea,$3::text,$4::uuid,$5::uuid,$6::text,$7::boolean,$8::boolean,$9::text,$10::timestamptz,$11::timestamptz
		WHERE `+live("$4::uuid", "$5::uuid"),
		l.ID, tokenHash, string(l.Kind), l.TripID, l.AlbumID, l.Title, l.IncludePlan, l.AllowOriginal, l.CreatedBy, l.CreatedAt, l.ExpiresAt)
	if err == nil && tag.RowsAffected() == 0 {
		return fmt.Errorf("%w: 공유할 대상", domain.ErrValidation)
	}
	return kit.DatabaseError(err)
}

func (s Store) ListLinks(ctx context.Context, page ports.PageRequest) (ports.Page[app.Link], error) {
	limit, cursor, err := kit.CursorParams[kit.TimeCursor](page)
	if err != nil {
		return ports.Page[app.Link]{}, err
	}
	var at *time.Time
	var id *domain.ID
	if cursor != nil {
		value := cursor.Time()
		at, id = &value, &cursor.ID
	}
	links, err := collect(ctx, s.DB(ctx), scanLink, `SELECT `+linkColumns+` FROM share_links l
		WHERE $1::timestamptz IS NULL OR (l.created_at,l.id)<($1::timestamptz,$2::uuid)
		ORDER BY l.created_at DESC,l.id DESC LIMIT $3`, at, id, limit+1)
	if err != nil {
		return ports.Page[app.Link]{}, err
	}
	return kit.MakeCursorPage(links, limit, func(l app.Link) kit.TimeCursor { return kit.NewTimeCursor(l.CreatedAt, l.ID) })
}

func (s Store) GetLink(ctx context.Context, id domain.ID) (app.Link, error) {
	return scanLink(s.DB(ctx).QueryRow(ctx, "SELECT "+linkColumns+" FROM share_links l WHERE l.id=$1", id))
}

func (s Store) RevokeLink(ctx context.Context, id domain.ID, at time.Time) error {
	return s.changeOne(ctx, "UPDATE share_links SET revoked_at=coalesce(revoked_at,$2) WHERE id=$1", id, at)
}

func (s Store) FindLink(ctx context.Context, tokenHash []byte, at time.Time) (app.Link, error) {
	return scanLink(s.DB(ctx).QueryRow(ctx, "SELECT "+linkColumns+` FROM share_links l
		WHERE l.token_sha256=$1 AND l.revoked_at IS NULL AND l.expires_at>$2 AND `+live("l.trip_id", "l.album_id"), tokenHash, at))
}

func (s Store) CountView(ctx context.Context, id domain.ID) error {
	_, err := s.DB(ctx).Exec(ctx, "UPDATE share_links SET view_count=view_count+1 WHERE id=$1", id)
	return kit.DatabaseError(err)
}

func (s Store) changeOne(ctx context.Context, sql string, args ...any) error {
	tag, err := s.DB(ctx).Exec(ctx, sql, args...)
	if err == nil && tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return kit.DatabaseError(err)
}

// scope는 링크로 볼 수 있는 사진 m을 고르는 조건과 순서이다. $1은 여행이나 앨범의 번호이다.
type scope struct {
	from, where, order string
	// position은 $2번 사진의 순서이다. 휴지통으로 옮긴 사진의 순서도 찾는다.
	position string
	id       domain.ID
}

func scopeOf(link app.Link) (scope, error) {
	switch {
	case link.Kind == app.KindTrip && link.TripID != nil:
		// 거래에 붙인 사진에는 금액과 가게가 찍혀 있다. 3단계 전에 등록한 지출의 영수증 사진은 expenses에만 있을 수 있다.
		return scope{id: *link.TripID,
			from: "media_items m",
			where: `m.trip_id=$1 AND m.media_type<>'voucher' AND ` + pgmedia.Live("m") + `
				AND NOT EXISTS (SELECT 1 FROM ledger_attachments x WHERE x.media_id=m.id)
				AND NOT EXISTS (SELECT 1 FROM expenses x WHERE x.receipt_media_id=m.id)`,
			order:    "coalesce(m.taken_at,m.created_at),m.id",
			position: "SELECT coalesce(p.taken_at,p.created_at),p.id FROM media_items p WHERE p.id=$2 AND p.trip_id=$1"}, nil
	case link.Kind == app.KindAlbum && link.AlbumID != nil:
		return scope{id: *link.AlbumID,
			from:     "album_items i JOIN media_items m ON m.id=i.media_id",
			where:    "i.album_id=$1 AND m.media_type<>'voucher' AND " + pgmedia.Live("m"),
			order:    "i.position,m.id",
			position: "SELECT p.position,p.media_id FROM album_items p WHERE p.media_id=$2 AND p.album_id=$1"}, nil
	default:
		return scope{}, errors.New("공유 대상이 없는 링크")
	}
}

// assetCursor에는 사진 번호만 넣는다. 정렬에 쓰는 촬영 시각을 넣으면 공유 화면에서 읽을 수 있다.
type assetCursor struct {
	ID domain.ID `json:"i"`
}

func (c assetCursor) Valid() bool { return c.ID.Valid() }

func (s Store) ListAssets(ctx context.Context, link app.Link, page ports.PageRequest) (ports.Page[app.Asset], error) {
	limit, cursor, err := kit.CursorParams[assetCursor](page)
	if err != nil {
		return ports.Page[app.Asset]{}, err
	}
	scope, err := scopeOf(link)
	if err != nil {
		return ports.Page[app.Asset]{}, err
	}
	var after *domain.ID
	if cursor != nil {
		after = &cursor.ID
		var found bool
		if err := s.DB(ctx).QueryRow(ctx, "SELECT EXISTS ("+scope.position+")", scope.id, after).Scan(&found); err != nil {
			return ports.Page[app.Asset]{}, kit.DatabaseError(err)
		}
		if !found {
			return ports.Page[app.Asset]{}, fmt.Errorf("%w: 커서", domain.ErrValidation)
		}
	}
	// 4단계까지의 썸네일은 키에 여행 번호가 있어 media/의 파일만 쓴다. 원본을 그대로 쓰는 재생본도 뺀다.
	assets, err := collect(ctx, s.DB(ctx), scanAsset, `SELECT m.id,m.trip_id,m.media_type,sm.r2_key,lg.r2_key,
			play.r2_key,play.byte_size,play.created_at,copied.r2_key,m.width_px,m.height_px,m.taken_on::text
		FROM `+scope.from+`
			JOIN media_variants sm ON sm.media_id=m.id AND sm.kind='sm' AND sm.r2_key LIKE 'media/%'
			JOIN media_variants lg ON lg.media_id=m.id AND lg.kind='lg' AND lg.r2_key LIKE 'media/%'
			LEFT JOIN media_variants play ON play.media_id=m.id AND play.kind='playback' AND play.r2_key LIKE 'media/%'
				AND play.r2_key<>m.r2_original_key AND m.media_type='video'
			LEFT JOIN media_variants copied ON copied.media_id=m.id AND copied.kind='share'
		WHERE `+scope.where+` AND (m.media_type='photo' OR play.r2_key IS NOT NULL)
			AND ($2::uuid IS NULL OR (`+scope.order+`)>(`+scope.position+`))
		ORDER BY `+scope.order+` LIMIT $3`, scope.id, after, limit+1)
	if err != nil {
		return ports.Page[app.Asset]{}, err
	}
	return kit.MakeCursorPage(assets, limit, func(a app.Asset) assetCursor { return assetCursor{a.ID} })
}

func scanAsset(row pgx.Row) (app.Asset, error) {
	var a app.Asset
	var key *string
	var size *int64
	var at *time.Time
	err := row.Scan(&a.ID, &a.TripID, &a.Kind, &a.SmallKey, &a.LargeKey, &key, &size, &at, &a.CopyKey, &a.WidthPx, &a.HeightPx, &a.TakenOn)
	if err == nil && key != nil {
		a.Playback = &app.Playback{Key: *key, ByteSize: *size, CreatedAt: *at}
	}
	return a, kit.DatabaseError(err)
}

func (s Store) ListDays(ctx context.Context, tripID domain.ID) ([]app.PublicDay, error) {
	return collect(ctx, s.DB(ctx), func(row pgx.Row) (app.PublicDay, error) {
		var day app.PublicDay
		err := row.Scan(&day.Date, &day.Cards)
		return day, kit.DatabaseError(err)
	}, `SELECT d.travel_date::text,ARRAY(SELECT c.title FROM plan_cards c
			WHERE c.day_id=d.id AND c.category<>'lodging' AND c.deleted_at IS NULL ORDER BY c.sort_order,c.id)
		FROM trip_days d WHERE d.trip_id=$1 ORDER BY d.travel_date`, tripID)
}

func (s Store) ListCopyTargets(ctx context.Context, link app.Link) ([]app.CopyTarget, error) {
	scope, err := scopeOf(link)
	if err != nil {
		return nil, err
	}
	return collect(ctx, s.DB(ctx), func(row pgx.Row) (app.CopyTarget, error) {
		var target app.CopyTarget
		err := row.Scan(&target.MediaID, &target.TripID)
		return target, kit.DatabaseError(err)
	}, "SELECT m.id,m.trip_id FROM "+scope.from+" WHERE "+scope.where+" AND "+copyable+" ORDER BY "+scope.order, scope.id)
}

const copyable = `m.media_type='photo' AND m.original_state='stored'
	AND NOT EXISTS (SELECT 1 FROM media_variants v WHERE v.media_id=m.id AND v.kind='share')`

// EnqueueCopies는 사진이 수천 장이어도 링크를 만드는 요청이 길어지지 않도록 kit.Jobs 대신 한 문장으로 넣는다.
func (s Store) EnqueueCopies(ctx context.Context, jobs []appkit.Job) error {
	var ids, trips []*domain.ID
	var kinds, keys, payloads []string
	var owners []*string
	for _, job := range jobs {
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		payload, err := json.Marshal(job.Payload)
		if err != nil {
			return err
		}
		ids, trips, owners = append(ids, (*domain.ID)(&id)), append(trips, job.TripID), append(owners, job.OwnerSub)
		kinds, keys, payloads = append(kinds, job.Type), append(keys, job.DedupKey), append(payloads, string(payload))
	}
	_, err := s.DB(ctx).Exec(ctx, `INSERT INTO outbox_jobs (id,job_type,dedup_key,payload,trip_id,owner_sub,max_attempts)
		SELECT id,kind,key,payload::jsonb,trip,owner,6
		FROM unnest($1::uuid[],$2::text[],$3::text[],$4::text[],$5::uuid[],$6::text[]) AS j(id,kind,key,payload,trip,owner)
		ON CONFLICT (dedup_key) DO NOTHING`, ids, kinds, keys, payloads, trips, owners)
	return kit.DatabaseError(err)
}

func (s Store) CopySource(ctx context.Context, mediaID domain.ID) (app.Source, error) {
	var source app.Source
	err := s.DB(ctx).QueryRow(ctx, "SELECT m.r2_original_key,m.mime_type,m.byte_size FROM media_items m WHERE m.id=$1 AND "+
		pgmedia.Live("m")+" AND "+copyable, mediaID).Scan(&source.Key, &source.MIMEType, &source.ByteSize)
	return source, kit.DatabaseError(err)
}

func (s Store) SaveCopy(ctx context.Context, mediaID domain.ID, copied domain.MediaVariant) error {
	err := s.changeOne(ctx, `INSERT INTO media_variants (media_id,kind,r2_key,mime_type,byte_size,width_px,height_px)
		SELECT m.id,'share',$2,$3,$4,$5,$6 FROM media_items m WHERE m.id=$1
		ON CONFLICT (media_id,kind) DO UPDATE SET r2_key=excluded.r2_key,mime_type=excluded.mime_type,byte_size=excluded.byte_size,
			width_px=excluded.width_px,height_px=excluded.height_px,created_at=now()`,
		mediaID, copied.R2Key, copied.MIMEType, copied.ByteSize, copied.WidthPx, copied.HeightPx)
	if errors.Is(err, domain.ErrValidation) { // 읽은 뒤에 사진이 지워져 외래 키를 어겼다.
		return domain.ErrNotFound
	}
	return err
}

func (s Store) ListOriginals(ctx context.Context, in app.DownloadInput) (app.Originals, error) {
	var result app.Originals
	from, arg := "media_items m WHERE m.id=ANY($1::uuid[])", any(in.MediaIDs)
	var title string
	switch {
	case in.TripID != nil:
		title = "SELECT title FROM trips WHERE id=$1 AND deleted_at IS NULL"
		from, arg = "media_items m WHERE m.trip_id=$1 AND m.media_type<>'voucher'", *in.TripID
	case in.AlbumID != nil:
		title = "SELECT a.title FROM albums a LEFT JOIN trips t ON t.id=a.trip_id WHERE a.id=$1 AND t.deleted_at IS NULL"
		from, arg = "album_items i JOIN media_items m ON m.id=i.media_id WHERE i.album_id=$1 AND m.media_type<>'voucher'", *in.AlbumID
	}
	if title != "" {
		if err := s.DB(ctx).QueryRow(ctx, title, arg).Scan(&result.Title); err != nil {
			return result, kit.DatabaseError(err)
		}
	}
	var err error
	result.Items, err = collect(ctx, s.DB(ctx), func(row pgx.Row) (domain.MediaItem, error) { return pgmedia.ScanItem(row) },
		"SELECT "+pgmedia.Columns("m")+" FROM "+from+" AND "+pgmedia.Live("m")+" ORDER BY coalesce(m.taken_at,m.created_at),m.id", arg)
	return result, err
}

// archiveParams는 exports.params의 내용이다. 토큰은 SHA-256만 저장한다.
type archiveParams struct {
	TokenSHA256 string      `json:"token_sha256"`
	Archive     app.Archive `json:"archive"`
}

func (s Store) CreateArchive(ctx context.Context, userSub string, tokenHash []byte, archive app.Archive, createdAt, expiresAt time.Time) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	params, err := json.Marshal(archiveParams{hex.EncodeToString(tokenHash), archive})
	if err != nil {
		return err
	}
	var size int64
	for _, entry := range archive.Entries {
		size += entry.ByteSize
	}
	_, err = s.DB(ctx).Exec(ctx, `INSERT INTO exports (id,requested_by,kind,params,state,byte_size,created_at,expires_at)
		VALUES ($1,$2,'trip_zip',$3,'done',$4,$5,$6)`, domain.ID(id), userSub, params, size, createdAt, expiresAt)
	return kit.DatabaseError(err)
}

func (s Store) FindArchive(ctx context.Context, tokenHash []byte, at time.Time) (app.Archive, error) {
	var raw []byte
	var archive app.Archive
	err := s.DB(ctx).QueryRow(ctx, `SELECT params->'archive' FROM exports
		WHERE kind='trip_zip' AND expires_at>$2 AND params->>'token_sha256'=$1`, hex.EncodeToString(tokenHash), at).Scan(&raw)
	if err != nil {
		return archive, kit.DatabaseError(err)
	}
	return archive, json.Unmarshal(raw, &archive)
}

func collect[T any](ctx context.Context, db kit.Queryer, scan func(pgx.Row) (T, error), sql string, args ...any) ([]T, error) {
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return nil, kit.DatabaseError(err)
	}
	values, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (T, error) { return scan(row) })
	return values, kit.DatabaseError(err)
}
