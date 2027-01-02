package postgres

import (
	"context"
	"errors"
	"time"

	pgmedia "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
	"github.com/pgvector/pgvector-go"
)

type Media struct{ *Store }

var _ ports.MediaRepository = Media{}

var _ application.MediaStore = Media{}

// mediaColumns는 공통 열에 exif_raw와 embedding을 더한다. table은 읽는 테이블이나 WITH의 이름이다.
func mediaColumns(table string) string {
	return pgmedia.Columns(table) + "," + table + ".exif_raw," + table + ".embedding"
}

func scanMediaItem(row scanner) (domain.MediaItem, error) { return scanMedia(row) }

func scanMedia(row scanner, extra ...any) (domain.MediaItem, error) {
	var exif []byte
	var embedding *pgvector.Vector
	value, err := pgmedia.ScanItem(row, append([]any{&exif, &embedding}, extra...)...)
	if err != nil {
		return value, err
	}
	value.ExifRaw = exif
	if embedding != nil {
		if len(embedding.Slice()) != len(domain.Embedding{}) {
			return value, errors.New("invalid stored embedding dimension")
		}
		value.Embedding = (*domain.Embedding)(embedding.Slice())
	}
	return value, nil
}

// liveMedia는 사진과 그 여행이 모두 휴지통에 없는 조건이다. 여행이 없는 사진은 그대로 남긴다.
var liveMedia = "media_items.deleted_at IS NULL AND (media_items.trip_id IS NULL OR " + liveTrip("media_items") + ")"

func (r Media) Get(ctx context.Context, id domain.ID) (domain.MediaItem, error) {
	return scanMediaItem(r.db(ctx).QueryRow(ctx, `SELECT `+mediaColumns("media_items")+` FROM media_items WHERE id=$1 AND `+liveMedia, id))
}

func (r Media) Create(ctx context.Context, value domain.MediaItem) error {
	lat, lng := coordinates(value.Geom)
	return execute(ctx, r.db(ctx), `INSERT INTO media_items (id, trip_id, day_id, card_id, uploader_sub, media_type, r2_original_key, r2_thumb_sm_key, r2_thumb_lg_key, sha256_hex, mime_type, byte_size, width_px, height_px, taken_at, taken_tz, geom, place_label, camera_make_model, exif_raw, ai_status, ai_tags, ai_scene, ai_caption, ai_score, burst_group_id, is_group_primary, is_favorite, embedding, created_at, version, taken_on)
 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, ST_SetSRID(ST_MakePoint($17::float8, $18::float8),4326)::geography, $19, $20, $21, $22, $23, $24, $25, $26, $27, $28, $29, $30, $31, $32, $33::text::date)`, value.ID, value.TripID, value.DayID, value.CardID, value.UploaderSub, value.MediaType, value.R2OriginalKey, value.R2ThumbSMKey, value.R2ThumbLGKey, value.SHA256Hex, value.MIMEType, value.ByteSize, value.WidthPx, value.HeightPx, value.TakenAt, value.TakenTZ, lng, lat, value.PlaceLabel, value.CameraMakeModel, defaultJSON(value.ExifRaw), value.AIStatus, finiteArray(value.AITags), value.AIScene, value.AICaption, value.AIScore, value.BurstGroupID, value.IsGroupPrimary, value.IsFavorite, vector(value.Embedding), value.CreatedAt, initialVersion(value.Version), (*string)(value.TakenOn))
}

// Update는 촬영 정보를 바꾸지 않는다. 촬영 정보는 SaveMetadata로 저장한다.
func (r Media) Update(ctx context.Context, value domain.MediaItem) error {
	_, err := r.update(ctx, value, value.Version)
	return err
}
func (r Media) update(ctx context.Context, value domain.MediaItem, expectedVersion int) (domain.MediaItem, error) {

	return updateVersion(ctx, r.db(ctx), scanMediaItem, `UPDATE media_items SET
 day_id=$2, card_id=$3, r2_thumb_sm_key=$4, r2_thumb_lg_key=$5, ai_status=$6, ai_tags=$7, ai_scene=$8, ai_caption=$9, ai_score=$10, burst_group_id=$11, is_group_primary=$12, is_favorite=$13, embedding=$14, version=version+1, updated_at=now()
 WHERE id=$1 AND version=$15 AND `+liveMedia+` RETURNING `+mediaColumns("media_items"),
		`SELECT version FROM media_items WHERE id=$1 AND `+liveMedia, value.ID, value.DayID, value.CardID, value.R2ThumbSMKey, value.R2ThumbLGKey, value.AIStatus, finiteArray(value.AITags), value.AIScene, value.AICaption, value.AIScore, value.BurstGroupID, value.IsGroupPrimary, value.IsFavorite, vector(value.Embedding), expectedVersion)
}

// touchAlbums는 moved의 사진이 든 앨범의 버전을 올린다. album_items에는 변경 순번이 없어 앨범의 버전으로 다른 기기에 알린다.
const touchAlbums = `albums_touched AS (UPDATE albums SET version=version+1,updated_at=now()
	WHERE id IN (SELECT album_id FROM album_items WHERE media_id IN (SELECT id FROM moved)))`

// Delete는 사진을 휴지통으로 옮긴다. 30일 뒤에 TakeExpiredFiles가 행과 파일을 지운다.
func (r Media) Delete(ctx context.Context, id domain.ID) error {
	return deleteRow(ctx, r.db(ctx), `WITH moved AS (UPDATE media_items SET deleted_at=now(),updated_at=now(),version=version+1
		WHERE id=$1 AND `+liveMedia+` RETURNING id), `+touchAlbums+` SELECT id FROM moved`, id)
}

// Restore는 휴지통의 사진을 되살린다. 앨범과 거래의 연결은 지우지 않았으므로 그대로 다시 보인다.
func (r Media) Restore(ctx context.Context, id domain.ID) (domain.MediaItem, error) {
	return scanMediaItem(r.db(ctx).QueryRow(ctx, `WITH moved AS (UPDATE media_items SET deleted_at=NULL,updated_at=now(),version=version+1
		WHERE id=$1 AND deleted_at IS NOT NULL AND (trip_id IS NULL OR `+liveTrip("media_items")+`) RETURNING *), `+touchAlbums+`
		SELECT `+mediaColumns("moved")+` FROM moved`, id))
}

func (r Media) SaveMetadata(ctx context.Context, value domain.MediaItem) error {
	return pgmedia.SaveMetadata(ctx, r.db(ctx), value)
}

func (r Media) ObjectInUse(ctx context.Context, key string) (bool, error) {
	return pgmedia.ObjectInUse(ctx, r.db(ctx), key)
}

func (r Media) CreateUploads(ctx context.Context, uploads []ports.MediaUpload) error {
	return r.WithinTx(ctx, func(ctx context.Context) error {
		for _, upload := range uploads {
			if err := execute(ctx, r.db(ctx), `INSERT INTO media_uploads (id,media_id,role,trip_id,r2_key,mime_type,byte_size,sha256_hex,status,created_by,expires_at)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,'open',$9,$10)`, upload.ID, upload.MediaID, upload.Role, upload.TripID, upload.ObjectKey,
				upload.MIMEType, upload.ByteSize, upload.SHA256Hex, upload.CreatedBy, upload.ExpiresAt); err != nil {
				return err
			}
		}
		return nil
	})
}

func (r Media) CompleteUploads(ctx context.Context, mediaID domain.ID) error {
	return execute(ctx, r.db(ctx), "UPDATE media_uploads SET status='done' WHERE media_id=$1", mediaID)
}

func vector(embedding *domain.Embedding) *pgvector.Vector {
	if embedding == nil {
		return nil
	}
	value := pgvector.NewVector(embedding[:])
	return &value
}

// GetByTripSHA256은 휴지통에 있는 사진도 찾는다. media_items_trip_sha256_uidx가 삭제한 행을 포함하므로 빼면 다시 올릴 때 충돌한다.
func (r Media) GetByTripSHA256(ctx context.Context, tripID domain.ID, hash string) (domain.MediaItem, error) {
	return scanMediaItem(r.db(ctx).QueryRow(ctx, "SELECT "+mediaColumns("media_items")+" FROM media_items WHERE trip_id=$1 AND sha256_hex=$2", tripID, hash))
}

func (r Media) List(ctx context.Context, query ports.MediaListQuery, embedding *domain.Embedding) (ports.Page[domain.MediaItem], error) {
	limit, cursor, err := cursorParams[mediaCursor](query.PageRequest)
	if err != nil {
		return ports.Page[domain.MediaItem]{}, err
	}
	var distance *float64
	var date *time.Time
	var id *domain.ID
	if cursor != nil {
		at := time.UnixMicro(cursor.At).UTC()
		distance, date, id = (*float64)(&cursor.Distance), &at, &cursor.ID
	}
	type rankedMedia struct {
		item     domain.MediaItem
		distance float64
		date     time.Time
	}
	ranked, err := collect(ctx, r.db(ctx), func(row scanner) (rankedMedia, error) {
		var value rankedMedia
		var err error
		value.item, err = scanMedia(row, &value.distance, &value.date)
		return value, err
	}, `WITH ranked AS (
		SELECT media_items.*, coalesce(taken_at,created_at) AS sort_date,
			coalesce(embedding <=> $10::vector, 2) AS distance
		FROM media_items
		WHERE `+liveMedia+` AND ($1::uuid IS NULL OR trip_id=$1)
			AND ($2::uuid IS NULL OR day_id=$2)
			AND ($3::uuid IS NULL OR card_id=$3)
			AND ($4::text IS NULL OR media_type=$4)
			AND ($5::text IS NULL OR place_label=$5)
			AND ($6::text IS NULL OR $6=ANY(ai_tags))
			AND ($7::text IS NULL OR ai_scene=$7)
			AND (NOT coalesce($8::bool,false) OR is_group_primary)
			AND ($9::bool IS NULL OR is_favorite=$9)
			AND ($10 IS NULL OR embedding IS NOT NULL)
		)
		SELECT `+mediaColumns("ranked")+`, distance, sort_date FROM ranked
		WHERE ($11::uuid IS NULL OR (distance, -extract(epoch FROM sort_date), id)
			> ($12::float8, -extract(epoch FROM $13::timestamptz), $11::uuid))
		ORDER BY distance,sort_date DESC,id LIMIT $14`,
		query.TripID, query.DayID, query.CardID, query.MediaType, query.Place, query.AITag, query.Scene, query.CollapseBursts, query.Favorite, vector(embedding), id, distance, date, limit+1)
	if err != nil {
		return ports.Page[domain.MediaItem]{}, err
	}
	page, err := makeCursorPage(ranked, limit, func(value rankedMedia) mediaCursor {
		return mediaCursor{Distance: exactFloat(value.distance), At: value.date.UnixMicro(), ID: value.item.ID}
	})
	items := make([]domain.MediaItem, 0, len(page.Items))
	for _, value := range page.Items {
		items = append(items, value.item)
	}
	return ports.Page[domain.MediaItem]{Items: items, NextCursor: page.NextCursor}, err
}

func (r Media) BurstNeighbors(ctx context.Context, value domain.MediaItem) ([]domain.MediaItem, error) {
	return collect(ctx, r.db(ctx), scanMediaItem, `WITH near AS (
			SELECT id, burst_group_id FROM media_items
			WHERE trip_id=$1 AND id<>$2 AND taken_at BETWEEN $3::timestamptz - interval '15 seconds' AND $3 + interval '15 seconds'
				AND embedding <=> $4::vector <= 0.06 AND `+liveMedia+`
		)
		SELECT `+mediaColumns("media_items")+` FROM media_items
		WHERE trip_id=$1 AND id<>$2 AND (id IN (SELECT id FROM near) OR burst_group_id IN (SELECT burst_group_id FROM near)) AND `+liveMedia+`
		ORDER BY id`, value.TripID, value.ID, value.TakenAt, vector(value.Embedding))
}
