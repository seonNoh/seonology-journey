// Package media는 사진, 앨범, 이동 경로의 PostgreSQL 저장소이다.
//
// 사진은 두 사람이 함께 본다. 거래와 영수증을 읽는 SQL에는 모두 kit.VisibleClause를 넣는다.
// 이 파일은 여러 저장소가 함께 쓰는 열과 읽기 함수이다.
package media

import (
	"context"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// Row는 pgx.Row와 pgx.Rows의 공통 함수이다.
type Row interface{ Scan(...any) error }

// Columns는 ScanItem이 읽는 media_items의 열이다. alias를 비우면 테이블 이름을 붙이지 않는다.
// 큰 열인 exif_raw와 embedding은 넣지 않는다. 필요하면 뒤에 적고 ScanItem의 extra로 읽는다.
func Columns(alias string) string {
	p := prefix(alias)
	return p + "id," + p + "trip_id," + p + "day_id," + p + "card_id," + p + "uploader_sub," + p + "media_type," +
		p + "r2_original_key," + p + "r2_thumb_sm_key," + p + "r2_thumb_lg_key," + p + "sha256_hex," + p + "mime_type," + p + "byte_size," +
		p + "width_px," + p + "height_px," + p + "taken_at," + p + "taken_tz,ST_Y(" + p + "geom::geometry),ST_X(" + p + "geom::geometry)," +
		p + "place_label," + p + "camera_make_model," + p + "ai_status," + p + "ai_tags," + p + "ai_scene," + p + "ai_caption," + p + "ai_score," +
		p + "burst_group_id," + p + "is_group_primary," + p + "is_favorite," + p + "created_at," + p + "deleted_at," + p + "version," +
		p + "taken_on::text," + p + "place_id," + p + "visit_id," + p + "area_code," + p + "original_name," + p + "duration_ms," +
		p + "is_motion_photo," + p + "dhash::text," + p + "sharpness," + p + "face_score," + p + "primary_locked," +
		p + "original_state," + p + "processing_status"
}

func prefix(alias string) string {
	if alias == "" {
		return ""
	}
	return alias + "."
}

// ScanItem은 Columns의 순서로 읽는다.
func ScanItem(row Row, extra ...any) (domain.MediaItem, error) {
	var value domain.MediaItem
	var lat, lng *float64
	var hash *string
	fields := []any{&value.ID, &value.TripID, &value.DayID, &value.CardID, &value.UploaderSub, &value.MediaType,
		&value.R2OriginalKey, &value.R2ThumbSMKey, &value.R2ThumbLGKey, &value.SHA256Hex, &value.MIMEType, &value.ByteSize,
		&value.WidthPx, &value.HeightPx, &value.TakenAt, &value.TakenTZ, &lat, &lng,
		&value.PlaceLabel, &value.CameraMakeModel, &value.AIStatus, &value.AITags, &value.AIScene, &value.AICaption, &value.AIScore,
		&value.BurstGroupID, &value.IsGroupPrimary, &value.IsFavorite, &value.CreatedAt, &value.DeletedAt, &value.Version,
		&value.TakenOn, &value.PlaceID, &value.VisitID, &value.AreaCode, &value.OriginalName, &value.DurationMs,
		&value.IsMotionPhoto, &hash, &value.Sharpness, &value.FaceScore, &value.PrimaryLocked,
		&value.OriginalState, &value.ProcessingStatus}
	if err := row.Scan(append(fields, extra...)...); err != nil {
		return value, kit.DatabaseError(err)
	}
	if lat != nil && lng != nil {
		value.Geom = &domain.Point{Lat: *lat, Lng: *lng}
	}
	if hash != nil {
		bits, err := strconv.ParseUint(*hash, 2, 64)
		if err != nil {
			return value, fmt.Errorf("stored dhash: %w", err)
		}
		value.DHash = &bits
	}
	return value, nil
}

// HashBits는 media_items.dhash에 저장할 값이다. SQL에서는 $n::text::bit(64)로 받는다.
func HashBits(hash *uint64) *string {
	if hash == nil {
		return nil
	}
	bits := fmt.Sprintf("%064b", *hash)
	return &bits
}

// Live는 사진과 그 여행이 모두 휴지통에 없는 조건이다. 여행이 없는 사진은 남긴다. alias는 비울 수 없다.
func Live(alias string) string {
	return alias + ".deleted_at IS NULL AND " + LiveTrip(alias)
}

// LiveTrip은 여행이 없거나 여행이 휴지통에 없는 조건이다. 휴지통의 사진 목록은 이 조건에 deleted_at IS NOT NULL을 더한다.
func LiveTrip(alias string) string {
	return "(" + alias + ".trip_id IS NULL OR EXISTS (SELECT 1 FROM trips WHERE trips.id=" + alias + ".trip_id AND trips.deleted_at IS NULL))"
}

// DayOf는 촬영지 날짜이다. 촬영 날짜가 없으면 등록한 날짜를 일본 시각으로 쓴다. 날짜 조건, 날짜별 사진 수, 지도가 같은 식을 쓴다.
func DayOf(alias string) string {
	p := prefix(alias)
	return "coalesce(" + p + "taken_on,(" + p + "created_at AT TIME ZONE 'Asia/Tokyo')::date)"
}

// Variants는 사진별 파생 파일이다. 공유용 사본도 들어 있으며 app.Sign이 뺀다.
func Variants(ctx context.Context, db kit.Queryer, ids []domain.ID) (map[domain.ID][]domain.MediaVariant, error) {
	result := make(map[domain.ID][]domain.MediaVariant, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	rows, err := db.Query(ctx, `SELECT media_id,kind,r2_key,mime_type,byte_size,width_px,height_px
		FROM media_variants WHERE media_id=ANY($1::uuid[]) ORDER BY media_id,kind`, ids)
	if err != nil {
		return nil, kit.DatabaseError(err)
	}
	var id domain.ID
	var variant domain.MediaVariant
	_, err = pgx.ForEachRow(rows, []any{&id, &variant.Kind, &variant.R2Key, &variant.MIMEType, &variant.ByteSize, &variant.WidthPx, &variant.HeightPx}, func() error {
		result[id] = append(result[id], variant)
		return nil
	})
	return result, kit.DatabaseError(err)
}

// AlbumColumns는 ScanAlbum이 읽는 albums a의 열이다. 목록, 상세, 동기화가 함께 쓴다.
// 휴지통의 사진은 빼며, 순서는 position이고 같으면 사진 번호이다.
var AlbumColumns = `a.id,a.title,a.trip_id,a.cover_media_id,a.created_by,a.version,a.updated_at,
	ARRAY(SELECT i.media_id FROM album_items i JOIN media_items m ON m.id=i.media_id WHERE i.album_id=a.id AND ` + Live("m") + ` ORDER BY i.position,i.media_id),
	coalesce((SELECT ` + smallKey + ` FROM media_items m WHERE m.id=a.cover_media_id AND ` + Live("m") + `),
		(SELECT ` + smallKey + ` FROM album_items i JOIN media_items m ON m.id=i.media_id WHERE i.album_id=a.id AND ` + Live("m") + ` ORDER BY i.position,i.media_id LIMIT 1))`

// smallKey는 사진 m의 sm이다. 4단계까지의 사진은 media_items의 열에만 있을 수 있다.
const smallKey = "coalesce((SELECT v.r2_key FROM media_variants v WHERE v.media_id=m.id AND v.kind='sm'),m.r2_thumb_sm_key)"

// ScanAlbum은 AlbumColumns의 순서로 읽는다. CoverURL은 서비스가 채운다.
func ScanAlbum(row Row, extra ...any) (app.Album, error) {
	var value app.Album
	fields := []any{&value.ID, &value.Title, &value.TripID, &value.CoverMediaID, &value.CreatedBy, &value.Version, &value.UpdatedAt,
		&value.MediaIDs, &value.CoverKey}
	err := row.Scan(append(fields, extra...)...)
	return value, kit.DatabaseError(err)
}

// TrackColumns는 ScanTrack이 읽는 trip_tracks t의 열이다.
const TrackColumns = "t.id,t.trip_id,t.day_id,t.user_sub,t.mode,t.started_at,t.ended_at,ST_AsEncodedPolyline(t.geom::geometry,5),t.distance_m,t.version"

// ScanTrack은 TrackColumns의 순서로 읽는다.
func ScanTrack(row Row, extra ...any) (app.Track, error) {
	var value app.Track
	fields := []any{&value.ID, &value.TripID, &value.DayID, &value.UserSub, &value.Mode, &value.StartedAt, &value.EndedAt,
		&value.Polyline, &value.DistanceM, &value.Version}
	err := row.Scan(append(fields, extra...)...)
	return value, kit.DatabaseError(err)
}
