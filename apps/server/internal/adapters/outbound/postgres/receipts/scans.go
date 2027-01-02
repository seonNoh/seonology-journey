package receipts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	pgkit "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/receipts"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// Store는 app.Repository와 여행 기간 조회를 구현한다.
type Store struct{ pgkit.Source }

var (
	_ app.Repository = Store{}
	_ app.TripReader = Store{}
)

func (s Store) tx(ctx context.Context) (pgkit.Queryer, error) {
	db := s.DB(ctx)
	if _, ok := db.(pgx.Tx); !ok {
		return nil, errors.New("receipt write requires a transaction")
	}
	return db, nil
}

func (s Store) CreateScan(ctx context.Context, userSub string, scan app.Scan) (app.Scan, error) {
	db, err := s.tx(ctx)
	if err != nil {
		return app.Scan{}, err
	}
	var location []byte
	if scan.Location != nil {
		if location, err = json.Marshal(scan.Location); err != nil {
			return app.Scan{}, err
		}
	}
	if _, err := db.Exec(ctx, `INSERT INTO receipt_scans (id,source,owner_sub,visibility,trip_id,captured_at,captured_tz,state,device_draft,geom,mail_id)
		VALUES ($1,$3,$2,$4,$5,$6,$7,$8,$9,ST_SetSRID(ST_MakePoint(($10::jsonb->>'lng')::numeric,($10::jsonb->>'lat')::numeric),4326)::geography,$11)`,
		scan.ID, userSub, scan.Source, scan.Visibility, scan.TripID, scan.CapturedAt, scan.CapturedTZ, scan.State, jsonValue(scan.DeviceDraft),
		jsonValue(location), scan.MailID); err != nil {
		return app.Scan{}, pgkit.DatabaseError(err)
	}
	if err := saveFiles(ctx, db, scan.ID, scan.Files); err != nil {
		return app.Scan{}, err
	}
	return s.Scan(ctx, userSub, scan.ID)
}

func (s Store) Scan(ctx context.Context, userSub string, id domain.ID) (app.Scan, error) {
	return s.readScan(ctx, userSub, id, "")
}

func (s Store) LockScan(ctx context.Context, userSub string, id domain.ID) (app.Scan, error) {
	if _, err := s.tx(ctx); err != nil {
		return app.Scan{}, err
	}
	return s.readScan(ctx, userSub, id, " FOR UPDATE OF r")
}

func (s Store) readScan(ctx context.Context, userSub string, id domain.ID, lock string) (app.Scan, error) {
	scan, err := ScanScan(s.DB(ctx).QueryRow(ctx, `SELECT `+ScanColumns+` FROM receipt_scans r
		WHERE r.id=$1 AND r.deleted_at IS NULL AND `+pgkit.VisibleClause("r", 2)+lock, id, userSub))
	return scan, pgkit.DatabaseError(err)
}

func (s Store) SaveScan(ctx context.Context, userSub string, scan app.Scan, expected int) (app.Scan, error) {
	db, err := s.tx(ctx)
	if err != nil {
		return app.Scan{}, err
	}
	raw, err := encodeResult(scan)
	if err != nil {
		return app.Scan{}, err
	}
	where := ` WHERE id=$1 AND deleted_at IS NULL AND ` + pgkit.VisibleClause("", 2)
	if err := update(ctx, db, `UPDATE receipt_scans SET trip_id=$4,state=$5,doc_type=$6,model=$7,prompt_version=$8,attempts=$9,raw_result=$10,
		failure_code=$11,booking_action=$12,booking_state=$13,booking_card_id=$14,version=version+1,updated_at=now()`+where+` AND version=$3 RETURNING version`, `SELECT version FROM receipt_scans`+where,
		scan.ID, userSub, expected, scan.TripID, scan.State, scan.DocType, scan.Model, scan.PromptVersion, scan.Attempts, jsonValue(raw),
		scan.FailureCode, scan.BookingAction, scan.BookingState, scan.BookingCardID); err != nil {
		return app.Scan{}, err
	}
	if err := saveFiles(ctx, db, scan.ID, scan.Files); err != nil {
		return app.Scan{}, err
	}
	return s.Scan(ctx, userSub, scan.ID)
}

// saveFiles는 쪽의 크기와 이미지 해시만 고친다. R2 키와 SHA-256은 등록한 뒤에 바뀌지 않는다.
func saveFiles(ctx context.Context, db pgkit.Queryer, scanID domain.ID, files []app.ScanFile) error {
	if len(files) == 0 {
		return nil
	}
	batch := new(pgx.Batch)
	for _, file := range files {
		var hash *string
		if file.DHash != nil {
			bits := fmt.Sprintf("%064b", *file.DHash)
			hash = &bits
		}
		batch.Queue(`INSERT INTO receipt_files (id,scan_id,page,r2_key,mime_type,byte_size,sha256_hex,dhash,width_px,height_px)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8::text::bit(64),$9,$10)
			ON CONFLICT (id) DO UPDATE SET dhash=EXCLUDED.dhash,width_px=EXCLUDED.width_px,height_px=EXCLUDED.height_px
			WHERE receipt_files.scan_id=EXCLUDED.scan_id`,
			file.ID, scanID, file.Page, file.R2Key, file.MIMEType, file.ByteSize, file.SHA256Hex, hash, file.WidthPX, file.HeightPX)
	}
	return pgkit.DatabaseError(db.SendBatch(ctx, batch).Close())
}

// AddUsage는 휴지통에 있는 스캔에도 더한다. 인식하는 동안 지워도 비용은 이미 들었다.
func (s Store) AddUsage(ctx context.Context, userSub string, scanID domain.ID, calls ...app.Usage) error {
	db, err := s.tx(ctx)
	if err != nil {
		return err
	}
	var raw []byte
	if err := db.QueryRow(ctx, `SELECT usage FROM receipt_scans WHERE id=$1 AND `+pgkit.VisibleClause("", 2)+` FOR UPDATE`, scanID, userSub).
		Scan(&raw); err != nil {
		return pgkit.DatabaseError(err)
	}
	var usage app.UsageLog
	if err := decode(raw, &usage); err != nil {
		return err
	}
	if usage, err = usage.Add(calls...); err != nil {
		return err
	}
	if raw, err = json.Marshal(usage); err != nil {
		return err
	}
	_, err = db.Exec(ctx, `UPDATE receipt_scans SET usage=$3 WHERE id=$1 AND `+pgkit.VisibleClause("", 2), scanID, userSub, raw)
	return pgkit.DatabaseError(err)
}

func (s Store) DeleteScan(ctx context.Context, userSub string, id domain.ID) error {
	db, err := s.tx(ctx)
	if err != nil {
		return err
	}
	tag, err := db.Exec(ctx, `UPDATE receipt_scans SET deleted_at=now(),version=version+1,updated_at=now()
		WHERE id=$1 AND deleted_at IS NULL AND `+pgkit.VisibleClause("", 2), id, userSub)
	if err != nil {
		return pgkit.DatabaseError(err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	_, err = db.Exec(ctx, `UPDATE receipts SET deleted_at=now(),version=version+1,updated_at=now()
		WHERE scan_id=$1 AND deleted_at IS NULL AND `+pgkit.VisibleClause("", 2), id, userSub)
	return pgkit.DatabaseError(err)
}

func (s Store) SetScanVisibility(ctx context.Context, userSub string, scanID domain.ID, visibility ledger.Visibility) error {
	db, err := s.tx(ctx)
	if err != nil {
		return err
	}
	var owner string
	if err := db.QueryRow(ctx, `SELECT owner_sub FROM receipt_scans WHERE id=$1 AND deleted_at IS NULL AND `+pgkit.VisibleClause("", 2)+` FOR UPDATE`,
		scanID, userSub).Scan(&owner); err != nil {
		return pgkit.DatabaseError(err)
	}
	if owner != userSub {
		return domain.ErrForbidden
	}
	for _, statement := range []string{
		`UPDATE receipt_scans SET visibility=$3,version=version+1,updated_at=now() WHERE id=$1 AND owner_sub=$2 AND visibility<>$3`,
		`UPDATE receipts SET visibility=$3,version=version+1,updated_at=now() WHERE scan_id=$1 AND owner_sub=$2 AND visibility<>$3`,
	} {
		if _, err := db.Exec(ctx, statement, scanID, userSub, visibility); err != nil {
			return pgkit.DatabaseError(err)
		}
	}
	return nil
}

func (s Store) TripPeriod(ctx context.Context, tripID domain.ID) (app.TripPeriod, error) {
	var trip app.TripPeriod
	err := s.DB(ctx).QueryRow(ctx, `SELECT start_date::text,end_date::text,timezone FROM trips WHERE id=$1 AND deleted_at IS NULL`, tripID).
		Scan(&trip.Start, &trip.End, &trip.Timezone)
	return trip, pgkit.DatabaseError(err)
}

// update는 버전 조건이 있는 UPDATE를 실행한다. pgkit.UpdateVersion은 current에 키 하나만 넘기므로 공개 범위 조건을 넣을 수 없다.
// args는 키, 사용자 식별자, 기준 버전 순서로 시작한다.
func update(ctx context.Context, db pgkit.Queryer, statement, current string, args ...any) error {
	var version int
	err := db.QueryRow(ctx, statement, args...).Scan(&version)
	if !errors.Is(err, pgx.ErrNoRows) {
		return pgkit.DatabaseError(err)
	}
	if err := db.QueryRow(ctx, current, args[:2]...).Scan(&version); err != nil {
		return pgkit.DatabaseError(err)
	}
	return domain.VersionConflictError{CurrentVersion: version}
}

// jsonValue는 빈 JSON을 NULL로 저장한다.
func jsonValue(data []byte) *string {
	if len(data) == 0 {
		return nil
	}
	text := string(data)
	return &text
}

// bookingRow는 raw_result의 booking이다. 상세 정보는 분류를 알아야 읽을 수 있어 따로 저장한다.
type bookingRow struct {
	MediaID        *domain.ID          `json:"media_id"` // 원본을 여행 사진으로 저장하지 않았으면 null
	Category       domain.CardCategory `json:"category"`
	Title          string              `json:"title"`
	BookingRef     *string             `json:"booking_ref"`
	StartAt        *time.Time          `json:"start_at"`
	EndAt          *time.Time          `json:"end_at"`
	PlaceName      *string             `json:"place_name"`
	PlaceNameLocal *string             `json:"place_name_local"`
	CostAmount     *domain.Amount      `json:"cost_amount"`
	CostCurrency   *string             `json:"cost_currency"`
	Details        json.RawMessage     `json:"details"`
}

// encodeResult는 카드 초안을 모델의 답과 함께 raw_result에 넣는다.
func encodeResult(scan app.Scan) ([]byte, error) {
	if scan.Booking == nil {
		return scan.RawResult, nil
	}
	fields := map[string]json.RawMessage{}
	if err := decode(scan.RawResult, &fields); err != nil {
		return nil, err
	}
	draft := *scan.Booking
	row := bookingRow{Category: draft.Category, Title: draft.Title, BookingRef: draft.BookingRef, StartAt: draft.StartAt,
		EndAt: draft.EndAt, PlaceName: draft.PlaceName, PlaceNameLocal: draft.PlaceNameLocal, CostAmount: draft.CostAmount, CostCurrency: draft.CostCurrency}
	if draft.MediaID.Valid() {
		row.MediaID = &draft.MediaID
	}
	var err error
	if draft.Details != nil {
		if row.Details, err = json.Marshal(draft.Details); err != nil {
			return nil, err
		}
	}
	if fields["booking"], err = json.Marshal(row); err != nil {
		return nil, err
	}
	return json.Marshal(fields)
}

func decodeBooking(raw []byte) (*domain.VoucherDraft, error) {
	var result struct {
		Booking *bookingRow `json:"booking"`
	}
	if err := decode(raw, &result); err != nil || result.Booking == nil {
		return nil, err
	}
	row := *result.Booking
	draft := domain.VoucherDraft{Category: row.Category, Title: row.Title, BookingRef: row.BookingRef, StartAt: row.StartAt,
		EndAt: row.EndAt, PlaceName: row.PlaceName, PlaceNameLocal: row.PlaceNameLocal, CostAmount: row.CostAmount, CostCurrency: row.CostCurrency}
	if row.MediaID != nil {
		draft.MediaID = *row.MediaID
	}
	if len(row.Details) > 0 && string(row.Details) != "null" {
		details, err := domain.DecodeCardDetails(row.Category, row.Details)
		if err != nil {
			return nil, fmt.Errorf("booking details: %w", err)
		}
		draft.Details = details
	}
	return &draft, nil
}

// referenceSQL은 예약 번호에서 영문자와 숫자만 남긴다. app.NormalizeReference와 같은 규칙이다.
func referenceSQL(column string) string {
	return `upper(regexp_replace(` + column + `,'[^0-9A-Za-z]','','g'))`
}

// BookingCards는 일정 카드가 두 사람에게 모두 보이므로 사용자 조건을 쓰지 않는다.
func (s Store) BookingCards(ctx context.Context, _ string, reference string) ([]domain.ID, error) {
	reference = app.NormalizeReference(reference)
	if reference == "" {
		return nil, nil
	}
	rows, err := s.DB(ctx).Query(ctx, `SELECT c.id FROM plan_cards c JOIN trips t ON t.id=c.trip_id AND t.deleted_at IS NULL
		WHERE c.deleted_at IS NULL AND c.booking_ref IS NOT NULL AND `+referenceSQL("c.booking_ref")+`=$1 ORDER BY c.id LIMIT 2`, reference)
	if err != nil {
		return nil, pgkit.DatabaseError(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[domain.ID])
	return ids, pgkit.DatabaseError(err)
}

func (s Store) HasMailBooking(ctx context.Context, userSub string, scan app.Scan, draft domain.VoucherDraft) (bool, error) {
	if scan.MailID == nil {
		return false, nil
	}
	reference := ""
	if draft.BookingRef != nil {
		reference = app.NormalizeReference(*draft.BookingRef)
	}
	var found bool
	// 예약 번호가 한쪽에 없으면 분류와 시작 시각이 같은 초안을 같은 예약으로 본다.
	err := s.DB(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM receipt_scans r
		CROSS JOIN LATERAL (SELECT `+referenceSQL("coalesce(r.raw_result->'booking'->>'booking_ref','')")+` AS reference,
			r.raw_result->'booking'->>'category' AS category,(r.raw_result->'booking'->>'start_at')::timestamptz AS start_at) b
		WHERE r.mail_id=$1 AND r.id<>$3 AND r.booking_state IS NOT NULL AND r.deleted_at IS NULL AND `+pgkit.VisibleClause("r", 2)+`
			AND (b.start_at=$6::timestamptz OR b.start_at IS NULL OR $6::timestamptz IS NULL)
			AND CASE WHEN b.reference<>'' AND $4::text<>'' THEN b.reference=$4 ELSE b.category=$5 AND b.start_at=$6::timestamptz END)`,
		*scan.MailID, userSub, scan.ID, reference, string(draft.Category), draft.StartAt).Scan(&found)
	return found, pgkit.DatabaseError(err)
}

func (s Store) BookingDay(ctx context.Context, tripID domain.ID, at time.Time) (*domain.ID, error) {
	var id domain.ID
	err := s.DB(ctx).QueryRow(ctx, `SELECT d.id FROM trip_days d JOIN trips t ON t.id=d.trip_id AND t.deleted_at IS NULL
		WHERE d.trip_id=$1 AND d.travel_date=($2::timestamptz AT TIME ZONE t.timezone)::date`, tripID, at).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, pgkit.DatabaseError(err)
	}
	return &id, nil
}
