package postgres

import (
	"context"
	"errors"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
	"github.com/pgvector/pgvector-go"
)

type Media struct{ *Store }

var _ ports.MediaRepository = Media{}

const media_itemsColumns = `id, trip_id, day_id, card_id, uploader_sub, media_type, r2_original_key, r2_thumb_sm_key, r2_thumb_lg_key, sha256_hex, mime_type, byte_size, width_px, height_px, taken_at, taken_tz, ST_Y(geom::geometry), ST_X(geom::geometry), place_label, camera_make_model, exif_raw, ai_status, ai_tags, ai_scene, ai_caption, ai_score, burst_group_id, is_group_primary, is_favorite, embedding, created_at, version`

func scanMediaItem(row scanner) (domain.MediaItem, error) {
	var value domain.MediaItem
	var lat, lng *float64
	var embedding *pgvector.Vector

	if err := row.Scan(&value.ID, &value.TripID, &value.DayID, &value.CardID, &value.UploaderSub, &value.MediaType, &value.R2OriginalKey, &value.R2ThumbSMKey, &value.R2ThumbLGKey, &value.SHA256Hex, &value.MIMEType, &value.ByteSize, &value.WidthPx, &value.HeightPx, &value.TakenAt, &value.TakenTZ, &lat, &lng, &value.PlaceLabel, &value.CameraMakeModel, &value.ExifRaw, &value.AIStatus, &value.AITags, &value.AIScene, &value.AICaption, &value.AIScore, &value.BurstGroupID, &value.IsGroupPrimary, &value.IsFavorite, &embedding, &value.CreatedAt, &value.Version); err != nil {
		return value, databaseError(err)
	}
	value.Geom = point(lat, lng)
	if embedding != nil {
		if len(embedding.Slice()) != len(domain.Embedding{}) {
			return value, errors.New("invalid stored embedding dimension")
		}
		value.Embedding = (*domain.Embedding)(embedding.Slice())
	}
	return value, nil
}

func (r Media) Get(ctx context.Context, id domain.ID) (domain.MediaItem, error) {
	return scanMediaItem(r.db(ctx).QueryRow(ctx, `SELECT `+media_itemsColumns+` FROM media_items WHERE id=$1`, id))
}

func (r Media) Create(ctx context.Context, value domain.MediaItem) error {
	lat, lng := coordinates(value.Geom)
	return execute(ctx, r.db(ctx), `INSERT INTO media_items (id, trip_id, day_id, card_id, uploader_sub, media_type, r2_original_key, r2_thumb_sm_key, r2_thumb_lg_key, sha256_hex, mime_type, byte_size, width_px, height_px, taken_at, taken_tz, geom, place_label, camera_make_model, exif_raw, ai_status, ai_tags, ai_scene, ai_caption, ai_score, burst_group_id, is_group_primary, is_favorite, embedding, created_at, version)
 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, ST_SetSRID(ST_MakePoint($17::float8, $18::float8),4326)::geography, $19, $20, $21, $22, $23, $24, $25, $26, $27, $28, $29, $30, $31, $32)`, value.ID, value.TripID, value.DayID, value.CardID, value.UploaderSub, value.MediaType, value.R2OriginalKey, value.R2ThumbSMKey, value.R2ThumbLGKey, value.SHA256Hex, value.MIMEType, value.ByteSize, value.WidthPx, value.HeightPx, value.TakenAt, value.TakenTZ, lng, lat, value.PlaceLabel, value.CameraMakeModel, defaultJSON(value.ExifRaw), value.AIStatus, finiteArray(value.AITags), value.AIScene, value.AICaption, value.AIScore, value.BurstGroupID, value.IsGroupPrimary, value.IsFavorite, vector(value.Embedding), value.CreatedAt, initialVersion(value.Version))
}

func (r Media) Update(ctx context.Context, value domain.MediaItem) error {
	_, err := r.update(ctx, value, value.Version)
	return err
}
func (r Media) update(ctx context.Context, value domain.MediaItem, expectedVersion int) (domain.MediaItem, error) {

	return updateVersion(ctx, r.db(ctx), scanMediaItem, `UPDATE media_items SET
 day_id=$2, card_id=$3, r2_thumb_sm_key=$4, r2_thumb_lg_key=$5, ai_status=$6, ai_tags=$7, ai_scene=$8, ai_caption=$9, ai_score=$10, burst_group_id=$11, is_group_primary=$12, is_favorite=$13, embedding=$14, version=version+1
 WHERE id=$1 AND version=$15 RETURNING `+media_itemsColumns,
		`SELECT version FROM media_items WHERE id=$1`, value.ID, value.DayID, value.CardID, value.R2ThumbSMKey, value.R2ThumbLGKey, value.AIStatus, finiteArray(value.AITags), value.AIScene, value.AICaption, value.AIScore, value.BurstGroupID, value.IsGroupPrimary, value.IsFavorite, vector(value.Embedding), expectedVersion)
}
func (r Media) Delete(ctx context.Context, id domain.ID) error {
	return deleteRow(ctx, r.db(ctx), "DELETE FROM media_items WHERE id=$1", id)
}

func vector(embedding *domain.Embedding) *pgvector.Vector {
	if embedding == nil {
		return nil
	}
	value := pgvector.NewVector(embedding[:])
	return &value
}

func (r Media) GetByTripSHA256(ctx context.Context, tripID domain.ID, hash string) (domain.MediaItem, error) {
	return scanMediaItem(r.db(ctx).QueryRow(ctx, "SELECT "+media_itemsColumns+" FROM media_items WHERE trip_id=$1 AND sha256_hex=$2", tripID, hash))
}

func (r Media) List(ctx context.Context, query ports.MediaListQuery, embedding *domain.Embedding) (ports.Page[domain.MediaItem], error) {
	limit, cursor, err := pageParams(query.PageRequest)
	if err != nil {
		return ports.Page[domain.MediaItem]{}, err
	}
	items, err := collect(ctx, r.db(ctx), scanMediaItem, `WITH ranked AS (
		SELECT media_items.*, coalesce(taken_at,created_at) AS sort_date,
			coalesce(embedding <=> $10::vector, 2) AS distance
		FROM media_items
		WHERE ($1::uuid IS NULL OR trip_id=$1)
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
		SELECT `+media_itemsColumns+` FROM ranked
		WHERE ($11::uuid IS NULL OR (distance, -extract(epoch FROM sort_date), id)
			> (SELECT distance,-extract(epoch FROM sort_date),id FROM ranked WHERE id=$11))
		ORDER BY distance,sort_date DESC,id LIMIT $12`,
		query.TripID, query.DayID, query.CardID, query.MediaType, query.Place, query.AITag, query.Scene, query.CollapseBursts, query.Favorite, vector(embedding), cursor, limit+1)
	return makePage(items, limit, func(value domain.MediaItem) domain.ID { return value.ID }), err
}

func (r Media) BurstNeighbors(ctx context.Context, value domain.MediaItem) ([]domain.MediaItem, error) {
	return collect(ctx, r.db(ctx), scanMediaItem, `WITH near AS (
			SELECT id, burst_group_id FROM media_items
			WHERE trip_id=$1 AND id<>$2 AND taken_at BETWEEN $3::timestamptz - interval '15 seconds' AND $3 + interval '15 seconds'
				AND embedding <=> $4::vector <= 0.06
		)
		SELECT `+media_itemsColumns+` FROM media_items
		WHERE trip_id=$1 AND id<>$2 AND (id IN (SELECT id FROM near) OR burst_group_id IN (SELECT burst_group_id FROM near))
		ORDER BY id`, value.TripID, value.ID, value.TakenAt, vector(value.Embedding))
}
