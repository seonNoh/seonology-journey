package media

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// ProcessStore는 media.process와 media.verify의 저장소이다.
type ProcessStore struct{ kit.Source }

var _ app.ProcessStore = ProcessStore{}

func (s ProcessStore) ProcessSource(ctx context.Context, id domain.ID) (app.ProcessSource, error) {
	var source app.ProcessSource
	db := s.DB(ctx)
	var err error
	source.Item, err = ScanItem(db.QueryRow(ctx, "SELECT "+Columns("m")+`,t.timezone,u.home_tz FROM media_items m
		JOIN users u ON u.sub=m.uploader_sub LEFT JOIN trips t ON t.id=m.trip_id WHERE m.id=$1`, id), &source.TripZone, &source.UserZone)
	if err != nil {
		return source, err
	}
	variants, err := Variants(ctx, db, []domain.ID{id})
	source.Variants = variants[id]
	return source, err
}

func (s ProcessStore) FindTrip(ctx context.Context, on domain.Date, at domain.Point, sha256Hex string) (*domain.ID, error) {
	return optionalID(s.DB(ctx).QueryRow(ctx, `WITH dated AS (
			SELECT t.id FROM trips t WHERE t.deleted_at IS NULL AND $1::text::date BETWEEN t.start_date AND t.end_date
		)
		SELECT d.id FROM dated d WHERE (SELECT count(*) FROM dated)=1
			AND EXISTS (SELECT 1 FROM plan_cards c WHERE c.trip_id=d.id AND c.deleted_at IS NULL
				AND ST_DWithin(c.geom,ST_SetSRID(ST_MakePoint($2::float8,$3::float8),4326)::geography,50000))
			AND NOT EXISTS (SELECT 1 FROM media_items m WHERE m.trip_id=d.id AND m.sha256_hex=$4)`, string(on), at.Lng, at.Lat, sha256Hex))
}

// LockItem은 여행을 먼저 잠근다. 여행과 사진을 함께 바꾸는 다른 요청도 여행부터 잠그므로 서로 기다리지 않는다.
func (s ProcessStore) LockItem(ctx context.Context, id domain.ID, tripID *domain.ID) (domain.MediaItem, error) {
	db := s.DB(ctx)
	if _, ok := db.(pgx.Tx); !ok {
		return domain.MediaItem{}, errors.New("media lock requires a transaction")
	}
	if tripID != nil {
		if _, err := db.Exec(ctx, "SELECT id FROM trips WHERE id=$1 FOR UPDATE", *tripID); err != nil {
			return domain.MediaItem{}, kit.DatabaseError(err)
		}
	}
	return ScanItem(db.QueryRow(ctx, "SELECT "+Columns("m")+" FROM media_items m WHERE m.id=$1 FOR UPDATE", id))
}

func (s ProcessStore) TripDay(ctx context.Context, tripID domain.ID, on domain.Date) (*domain.ID, error) {
	return optionalID(s.DB(ctx).QueryRow(ctx, "SELECT id FROM trip_days WHERE trip_id=$1 AND travel_date=$2::text::date", tripID, string(on)))
}

func optionalID(row pgx.Row) (*domain.ID, error) {
	var id domain.ID
	err := row.Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, kit.DatabaseError(err)
	}
	return &id, nil
}

func (s ProcessStore) SaveMetadata(ctx context.Context, item domain.MediaItem) error {
	return SaveMetadata(ctx, s.DB(ctx), item)
}

// SaveMetadata는 파일에서 읽은 값만 저장한다. 즐겨찾기, 대표, AI 결과는 바꾸지 않는다.
func SaveMetadata(ctx context.Context, db kit.Queryer, item domain.MediaItem) error {
	var lat, lng *float64
	if item.Geom != nil {
		lat, lng = &item.Geom.Lat, &item.Geom.Lng
	}
	var on *string
	if item.TakenOn != nil {
		text := string(*item.TakenOn)
		on = &text
	}
	exif := []byte(item.ExifRaw)
	if len(exif) == 0 {
		exif = []byte("{}")
	}
	status := item.ProcessingStatus
	if status == "" {
		status = domain.ProcessingReady
	}
	tag, err := db.Exec(ctx, `UPDATE media_items SET trip_id=$3,day_id=$4,card_id=$5,taken_at=$6,taken_tz=$7,taken_on=$8::text::date,
			geom=ST_SetSRID(ST_MakePoint($9::float8,$10::float8),4326)::geography,camera_make_model=$11,exif_raw=exif_raw||$12::jsonb,
			width_px=$13,height_px=$14,duration_ms=$15,area_code=$16,dhash=$17::text::bit(64),sharpness=$18,
			r2_thumb_sm_key=$19,r2_thumb_lg_key=$20,processing_status=$21,version=version+1,updated_at=now()
		WHERE id=$1 AND version=$2`, item.ID, item.Version, item.TripID, item.DayID, item.CardID, item.TakenAt, item.TakenTZ, on, lng, lat,
		item.CameraMakeModel, exif, item.WidthPx, item.HeightPx, item.DurationMs, item.AreaCode, HashBits(item.DHash), item.Sharpness,
		item.R2ThumbSMKey, item.R2ThumbLGKey, status)
	if err == nil && tag.RowsAffected() == 0 {
		return domain.VersionConflictError{CurrentVersion: item.Version}
	}
	return kit.DatabaseError(err)
}

func (s ProcessStore) SaveVariants(ctx context.Context, id domain.ID, variants []domain.MediaVariant) error {
	for _, v := range variants {
		if _, err := s.DB(ctx).Exec(ctx, `INSERT INTO media_variants (media_id,kind,r2_key,mime_type,byte_size,width_px,height_px)
			VALUES ($1,$2,$3,$4,$5,$6,$7) ON CONFLICT (media_id,kind) DO UPDATE SET r2_key=excluded.r2_key,mime_type=excluded.mime_type,
				byte_size=excluded.byte_size,width_px=excluded.width_px,height_px=excluded.height_px`,
			id, v.Kind, v.R2Key, v.MIMEType, v.ByteSize, v.WidthPx, v.HeightPx); err != nil {
			return kit.DatabaseError(err)
		}
	}
	return nil
}

func (s ProcessStore) MarkFailed(ctx context.Context, item domain.MediaItem) error {
	_, err := s.DB(ctx).Exec(ctx, `UPDATE media_items SET processing_status='failed',version=version+1,updated_at=now()
		WHERE id=$1 AND sha256_hex=$2 AND original_state='stored' AND processing_status<>'failed'`, item.ID, item.SHA256Hex)
	return kit.DatabaseError(err)
}

// ObjectInUse는 저장소의 파일을 쓰는 사진이나 진행 중인 업로드가 있는지 확인한다. 휴지통의 사진도 파일을 쓴다.
// 원본은 original_state가 stored일 때만 쓰는 것으로 본다. pending이면 다시 올릴 때까지 파일이 없어도 된다.
func ObjectInUse(ctx context.Context, db kit.Queryer, key string) (bool, error) {
	var used bool
	err := db.QueryRow(ctx, "SELECT "+ObjectReferenced("$1::text")+` OR EXISTS (
		SELECT 1 FROM media_uploads u WHERE u.r2_key=$1::text AND u.status IN ('open','completing'))`, key).Scan(&used)
	return used, kit.DatabaseError(err)
}

// ObjectReferenced는 SQL 식 key의 파일을 사진이 쓰는지 확인하는 조건이다.
func ObjectReferenced(key string) string {
	return `(EXISTS (SELECT 1 FROM media_items m WHERE m.r2_original_key=` + key + ` AND m.original_state='stored'
			OR m.r2_thumb_sm_key=` + key + ` OR m.r2_thumb_lg_key=` + key + `)
		OR EXISTS (SELECT 1 FROM media_variants v WHERE v.r2_key=` + key + `))`
}
