package media

import (
	"context"
	"encoding/json"
	"fmt"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// Uploads는 media_uploads와, 업로드가 등록하는 사진을 저장한다.
type Uploads struct{ kit.Source }

var _ app.UploadStore = Uploads{}

// PlaybackWithoutLocation은 사진 alias의 재생본에 촬영 위치가 없다고 확인된 조건이다. 로그인하지 않은 사람에게 재생본을 보내는 조회에 넣는다.
// 확인한 기록이 없으면 거짓이다.
func PlaybackWithoutLocation(alias string) string {
	return "EXISTS (SELECT 1 FROM media_uploads pu WHERE pu.media_id=" + alias + ".id AND pu.role='playback' AND pu.status='done' AND pu.metadata->>'playback_location'='" +
		string(app.LocationNone) + "')"
}

func (r Uploads) exec(ctx context.Context, sql string, args ...any) (int64, error) {
	tag, err := r.DB(ctx).Exec(ctx, sql, args...)
	return tag.RowsAffected(), kit.DatabaseError(err)
}

// execOne은 바뀐 행이 없으면 domain.ErrNotFound이다.
func (r Uploads) execOne(ctx context.Context, sql string, args ...any) error {
	rows, err := r.exec(ctx, sql, args...)
	if err == nil && rows == 0 {
		err = domain.ErrNotFound
	}
	return err
}

func (r Uploads) exists(ctx context.Context, sql string, args ...any) (bool, error) {
	var found bool
	err := r.DB(ctx).QueryRow(ctx, "SELECT EXISTS ("+sql+")", args...).Scan(&found)
	return found, kit.DatabaseError(err)
}

func (r Uploads) LockMedia(ctx context.Context, id domain.ID) error {
	_, err := r.exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('media_upload:'||$1,0))", id.String())
	return err
}

func (r Uploads) HasTrip(ctx context.Context, id domain.ID) (bool, error) {
	return r.exists(ctx, "SELECT 1 FROM trips WHERE id=$1 AND deleted_at IS NULL", id)
}

// uploadMetadata는 기기가 보낸 값과 서버의 기록을 한 JSON에 저장한다.
type uploadMetadata struct {
	app.UploadMetadata
	app.UploadExtra
}

const uploadColumns = `id,media_id,role,trip_id,r2_key,r2_upload_id,mime_type,byte_size,part_size,sha256_hex,metadata,status,created_by,created_at,expires_at`

func scanUpload(row Row) (app.UploadRecord, error) {
	var value app.UploadRecord
	var raw []byte
	if err := row.Scan(&value.ID, &value.MediaID, &value.Role, &value.TripID, &value.R2Key, &value.R2UploadID, &value.MIMEType, &value.ByteSize,
		&value.PartSize, &value.SHA256Hex, &raw, &value.Status, &value.CreatedBy, &value.CreatedAt, &value.ExpiresAt); err != nil {
		return value, kit.DatabaseError(err)
	}
	var metadata uploadMetadata
	if err := json.Unmarshal(raw, &metadata); err != nil {
		return value, fmt.Errorf("stored upload metadata: %w", err)
	}
	value.Metadata, value.Extra = metadata.UploadMetadata, metadata.UploadExtra
	return value, nil
}

func (r Uploads) GetUpload(ctx context.Context, id domain.ID) (app.UploadRecord, error) {
	return scanUpload(r.DB(ctx).QueryRow(ctx, "SELECT "+uploadColumns+" FROM media_uploads WHERE id=$1", id))
}

func (r Uploads) FindUpload(ctx context.Context, mediaID domain.ID, role app.UploadRole) (app.UploadRecord, error) {
	return scanUpload(r.DB(ctx).QueryRow(ctx, "SELECT "+uploadColumns+" FROM media_uploads WHERE media_id=$1 AND role=$2", mediaID, role))
}

func (r Uploads) SaveUpload(ctx context.Context, v app.UploadRecord) error {
	metadata, err := json.Marshal(uploadMetadata{v.Metadata, v.Extra})
	if err != nil {
		return err
	}
	_, err = r.exec(ctx, `INSERT INTO media_uploads (`+uploadColumns+`) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)
		ON CONFLICT (id) DO UPDATE SET media_id=excluded.media_id,role=excluded.role,trip_id=excluded.trip_id,r2_key=excluded.r2_key,
			r2_upload_id=excluded.r2_upload_id,mime_type=excluded.mime_type,byte_size=excluded.byte_size,part_size=excluded.part_size,
			sha256_hex=excluded.sha256_hex,metadata=excluded.metadata,status=excluded.status,expires_at=excluded.expires_at
		WHERE media_uploads.created_by=excluded.created_by`,
		v.ID, v.MediaID, v.Role, v.TripID, v.R2Key, v.R2UploadID, v.MIMEType, v.ByteSize, v.PartSize, v.SHA256Hex, metadata, v.Status,
		v.CreatedBy, v.CreatedAt, v.ExpiresAt)
	return err
}

func (r Uploads) DeleteUpload(ctx context.Context, id domain.ID) error {
	return r.execOne(ctx, "DELETE FROM media_uploads WHERE id=$1", id)
}

func (r Uploads) GetItem(ctx context.Context, id domain.ID) (domain.MediaItem, error) {
	return ScanItem(r.DB(ctx).QueryRow(ctx, "SELECT "+Columns("m")+" FROM media_items m WHERE m.id=$1", id))
}

func (r Uploads) FindSameItem(ctx context.Context, tripID *domain.ID, sha256Hex string) (domain.MediaItem, error) {
	sql, args := "m.trip_id IS NULL", []any{sha256Hex}
	if tripID != nil {
		sql, args = "m.trip_id=$2", append(args, tripID)
	}
	return ScanItem(r.DB(ctx).QueryRow(ctx, "SELECT "+Columns("m")+" FROM media_items m WHERE m.sha256_hex=$1 AND "+sql+
		" ORDER BY m.deleted_at IS NOT NULL,m.deleted_at DESC,m.id LIMIT 1", args...))
}

func uploadItemArgs(v domain.MediaItem) []any {
	var lat, lng *float64
	if v.Geom != nil {
		lat, lng = &v.Geom.Lat, &v.Geom.Lng
	}
	return []any{v.ID, v.R2OriginalKey, v.SHA256Hex, v.MIMEType, v.ByteSize, v.WidthPx, v.HeightPx, v.TakenAt, v.TakenTZ, v.TakenOn, lng, lat,
		v.CameraMakeModel, v.OriginalName, v.DurationMs, v.IsMotionPhoto, v.FaceScore, v.OriginalState}
}

const uploadItemPoint = "ST_SetSRID(ST_MakePoint($11::float8,$12::float8),4326)::geography"

func (r Uploads) CreateItem(ctx context.Context, v domain.MediaItem) (bool, error) {
	rows, err := r.exec(ctx, `INSERT INTO media_items (id,r2_original_key,sha256_hex,mime_type,byte_size,width_px,height_px,taken_at,taken_tz,taken_on,geom,
			camera_make_model,original_name,duration_ms,is_motion_photo,face_score,original_state,
			trip_id,uploader_sub,media_type,ai_status,is_group_primary,processing_status,created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10::text::date,`+uploadItemPoint+`,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25) ON CONFLICT DO NOTHING`,
		append(uploadItemArgs(v), v.TripID, v.UploaderSub, v.MediaType, v.AIStatus, v.IsGroupPrimary, v.ProcessingStatus, v.CreatedAt)...)
	return rows == 1, err
}

// StoreOriginal은 재생본으로 볼 수 있던 동영상이 처리 중으로 돌아가지 않게 실패한 사진의 상태만 되돌린다.
func (r Uploads) StoreOriginal(ctx context.Context, v domain.MediaItem) error {
	return r.execOne(ctx, `UPDATE media_items SET r2_original_key=$2,sha256_hex=$3,mime_type=$4,byte_size=$5,width_px=coalesce(width_px,$6),height_px=coalesce(height_px,$7),
			taken_at=coalesce(taken_at,$8),taken_tz=coalesce(taken_tz,$9),taken_on=coalesce(taken_on,$10::text::date),geom=coalesce(geom,`+uploadItemPoint+`),
			camera_make_model=coalesce(camera_make_model,$13),original_name=coalesce(original_name,$14),duration_ms=coalesce(duration_ms,$15),
			is_motion_photo=is_motion_photo OR $16,face_score=coalesce(face_score,$17),original_state=$18,
			processing_status=CASE processing_status WHEN 'failed' THEN 'pending' ELSE processing_status END,
			version=version+1,updated_at=now() WHERE id=$1`, uploadItemArgs(v)...)
}

// RestoreItem은 사진이 다시 나타나는 앨범의 버전도 올린다. album_items에는 변경 순번 트리거가 없다.
func (r Uploads) RestoreItem(ctx context.Context, id domain.ID) error {
	if err := r.execOne(ctx, "UPDATE media_items SET deleted_at=NULL,version=version+1,updated_at=now() WHERE id=$1 AND deleted_at IS NOT NULL", id); err != nil {
		return err
	}
	_, err := r.exec(ctx, "UPDATE albums SET version=version+1,updated_at=now() WHERE id IN (SELECT album_id FROM album_items WHERE media_id=$1)", id)
	return err
}

func (r Uploads) SetOriginalState(ctx context.Context, id domain.ID, state domain.OriginalState) error {
	return r.execOne(ctx, "UPDATE media_items SET original_state=$2,version=version+1,updated_at=now() WHERE id=$1", id, state)
}

func (r Uploads) HasVariant(ctx context.Context, id domain.ID, kind domain.VariantKind) (bool, error) {
	return r.exists(ctx, "SELECT 1 FROM media_variants WHERE media_id=$1 AND kind=$2", id, kind)
}

func (r Uploads) SaveVariant(ctx context.Context, id domain.ID, v domain.MediaVariant) error {
	if _, err := r.exec(ctx, `INSERT INTO media_variants (media_id,kind,r2_key,mime_type,byte_size,width_px,height_px) VALUES ($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (media_id,kind) DO UPDATE SET r2_key=excluded.r2_key,mime_type=excluded.mime_type,byte_size=excluded.byte_size,
			width_px=excluded.width_px,height_px=excluded.height_px`, id, v.Kind, v.R2Key, v.MIMEType, v.ByteSize, v.WidthPx, v.HeightPx); err != nil {
		return err
	}
	return r.execOne(ctx, "UPDATE media_items SET version=version+1,updated_at=now() WHERE id=$1", id)
}
