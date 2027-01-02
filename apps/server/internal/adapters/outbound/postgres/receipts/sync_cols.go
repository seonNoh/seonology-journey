// Package receipts는 영수증 스캔, 인식 결과, 품목을 저장한다.
//
// visible_to가 있는 표를 읽는 모든 문장에 pgkit.VisibleClause를 넣는다. 사용자 식별자는 항상 $2이다.
package receipts

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	pgkit "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/receipts"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// ScanColumns와 ReceiptColumns는 목록, 상세, 동기화가 함께 쓰는 열이다.
// 테이블의 별칭은 r이고 $2는 조회하는 사람의 식별자이다. 하위 조회에도 공개 범위 조건이 들어 있다.
var (
	ScanColumns = prefixed(`id,source,owner_sub,visibility,trip_id,captured_at,captured_tz,state,doc_type,device_draft,model,prompt_version,
		attempts,usage,raw_result,failure_code,version,created_at,updated_at,deleted_at,mail_id,booking_action,booking_state,booking_card_id`) + `,
		` + bookingTarget + `,
		` + bookingTrip + `,
		CASE WHEN r.geom IS NOT NULL THEN json_build_object('lat',ST_Y(r.geom::geometry),'lng',ST_X(r.geom::geometry)) END,
		(SELECT coalesce(jsonb_agg(jsonb_build_object('id',f.id,'page',f.page,'r2_key',f.r2_key,'mime_type',f.mime_type,'byte_size',f.byte_size,
			'sha256_hex',f.sha256_hex,'dhash',f.dhash::text,'width_px',f.width_px,'height_px',f.height_px) ORDER BY f.page),'[]')
			FROM receipt_files f WHERE f.scan_id=r.id),
		(SELECT coalesce(jsonb_agg(c.id ORDER BY c.seq),'[]') FROM receipts c
			WHERE c.scan_id=r.id AND c.deleted_at IS NULL AND ` + pgkit.VisibleClause("c", 2) + `)`

	ReceiptColumns = prefixed(`id,scan_id,seq,pages,merchant_id,kind,lang,merchant_name,branch,merchant_ko,phone_norm,address,reg_no,issued_at,issued_tz,
		issued_on::text,time_known,currency,subtotal_minor,tax_minor,total_minor,tax_mode,taxes,discounts,payments,points_used_minor,points_earned::text,
		receipt_no,approval_no,people,handwritten,cut_off,unsure,checks,review_state,confirmed_by,confirmed_at,visibility,owner_sub,version,
		created_at,updated_at,deleted_at`) + `,
		(SELECT t.id FROM ledger_transactions t WHERE t.id=r.transaction_id AND ` + pgkit.VisibleClause("t", 2) + `),
		(SELECT d.id FROM receipts d WHERE d.id=r.duplicate_of AND ` + pgkit.VisibleClause("d", 2) + `),
		(SELECT coalesce(jsonb_agg(` + itemObject + ` ORDER BY i.line),'[]') FROM receipt_items i WHERE i.receipt_id=r.id),
		(SELECT coalesce(jsonb_agg(jsonb_build_object('Page',f.page,'URL',f.r2_key,'WidthPX',f.width_px,'HeightPX',f.height_px) ORDER BY f.page),'[]')
			FROM receipt_files f WHERE f.scan_id=r.scan_id AND f.page=ANY(r.pages) AND ` + pgkit.OpenPageClause("f", 2) + `),
		` + suggestedCategory + `,
		(SELECT a.id FROM jsonb_array_elements(r.payments) WITH ORDINALITY AS p(value,line) JOIN ledger_accounts a ON a.id::text=p.value->>'account_id'
			WHERE a.closed_at IS NULL AND a.kind<>'points' AND ` + pgkit.VisibleClause("a", 2) + ` ORDER BY p.line LIMIT 1),
		coalesce((SELECT m.default_scope FROM merchants m WHERE m.id=r.merchant_id),CASE r.visibility WHEN 'private' THEN 'personal' ELSE 'shared' END),
		` + suggestedTrip
)

// bookingTarget의 이름은 app.BookingCard의 칸과 같다. 카드나 여행을 지웠으면 NULL이므로 사람이 다시 고른다.
const bookingTarget = `(SELECT jsonb_build_object('ID',k.id,'Version',k.version,'Title',k.title,'BookingRef',k.booking_ref,'StartAt',k.start_at,'EndAt',k.end_at,
		'PlaceName',k.place_name,'PlaceNameLocal',k.place_name_local,'CostAmount',k.cost_amount,'CostCurrency',k.cost_currency)
		FROM plan_cards k JOIN trips kt ON kt.id=k.trip_id AND kt.deleted_at IS NULL
		WHERE k.id=r.booking_card_id AND k.deleted_at IS NULL AND r.booking_state='open')`

// bookingTrip은 스캔에 지정한 여행이고, 없으면 예약을 시작하는 날짜가 들어 있는 여행이다. 여행이 겹치면 고르지 않는다.
const bookingTrip = `CASE WHEN r.booking_state='open' THEN coalesce(
		(SELECT bt.id FROM trips bt WHERE bt.id=r.trip_id AND bt.deleted_at IS NULL),
		(SELECT (array_agg(bt.id))[1] FROM trips bt WHERE bt.deleted_at IS NULL
			AND ((r.raw_result->'booking'->>'start_at')::timestamptz AT TIME ZONE bt.timezone)::date BETWEEN bt.start_date AND bt.end_date HAVING count(*)=1)) END`

// itemObject의 이름은 app.ReceiptItem의 칸과 같다. numeric은 자릿수를 잃지 않도록 글자로 읽는다.
const itemObject = `jsonb_build_object('ID',i.id,'Line',i.line,'NameRaw',i.name_raw,'NameNorm',i.name_norm,'NameKo',i.name_ko,
	'Quantity',trim_scale(i.quantity)::text,'UnitPriceMinor',i.unit_price_minor,'AmountMinor',i.amount_minor,'DiscountMinor',i.discount_minor,
	'TaxRate',trim_scale(i.tax_rate)::text,'SizeValue',trim_scale(i.size_value)::text,'SizeUnit',i.size_unit,
	'CategoryID',i.category_id,'CategorySource',i.category_source)`

// suggestedCategory는 금액이 가장 큰 품목 분류, 가게의 기본 분류, 모델이 고른 분류 순서로 고른다.
const suggestedCategory = `coalesce(
	(SELECT i.category_id FROM receipt_items i WHERE i.receipt_id=r.id AND i.category_id IS NOT NULL
		GROUP BY i.category_id ORDER BY abs(sum(i.amount_minor-i.discount_minor)) DESC,i.category_id LIMIT 1),
	(SELECT m.default_category_id FROM merchants m WHERE m.id=r.merchant_id),
	(SELECT c.id FROM receipt_scans s JOIN ledger_categories c ON c.code=s.raw_result->'receipts'->(r.seq-1)->>'category' WHERE s.id=r.scan_id))`

// suggestedTrip은 스캔에 지정한 여행이고, 없으면 영수증 날짜가 들어 있는 여행이다. 여행이 겹치면 고르지 않는다.
const suggestedTrip = `coalesce(
	(SELECT t.id FROM receipt_scans s JOIN trips t ON t.id=s.trip_id WHERE s.id=r.scan_id AND t.deleted_at IS NULL),
	(SELECT (array_agg(t.id))[1] FROM trips t WHERE t.deleted_at IS NULL AND r.issued_on BETWEEN t.start_date AND t.end_date HAVING count(*)=1))`

func prefixed(columns string) string {
	names := strings.Split(columns, ",")
	for i, name := range names {
		names[i] = "r." + strings.TrimSpace(name)
	}
	return strings.Join(names, ",")
}

// fileJSON는 receipt_files를 읽는 JSON이다.
type fileJSON struct {
	ID        domain.ID `json:"id"`
	Page      int       `json:"page"`
	R2Key     string    `json:"r2_key"`
	MIMEType  string    `json:"mime_type"`
	ByteSize  int64     `json:"byte_size"`
	SHA256Hex string    `json:"sha256_hex"`
	DHash     *string   `json:"dhash"`
	WidthPX   *int      `json:"width_px"`
	HeightPX  *int      `json:"height_px"`
}

// ScanScan은 ScanColumns를 읽는다.
func ScanScan(row pgx.Row) (app.Scan, error) {
	var v app.Scan
	var usage, target, location, files, ids []byte
	if err := row.Scan(&v.ID, &v.Source, &v.OwnerSub, &v.Visibility, &v.TripID, &v.CapturedAt, &v.CapturedTZ, &v.State, &v.DocType, &v.DeviceDraft,
		&v.Model, &v.PromptVersion, &v.Attempts, &usage, &v.RawResult, &v.FailureCode, &v.Version, &v.CreatedAt, &v.UpdatedAt, &v.DeletedAt,
		&v.MailID, &v.BookingAction, &v.BookingState, &v.BookingCardID, &target, &v.SuggestedTripID, &location, &files, &ids); err != nil {
		return app.Scan{}, err
	}
	var rows []fileJSON
	for _, part := range []struct {
		data   []byte
		target any
	}{{usage, &v.Usage}, {target, &v.BookingTarget}, {location, &v.Location}, {files, &rows}, {ids, &v.ReceiptIDs}} {
		if err := decode(part.data, part.target); err != nil {
			return app.Scan{}, err
		}
	}
	for _, row := range rows {
		file := app.ScanFile{ID: row.ID, Page: row.Page, R2Key: row.R2Key, MIMEType: row.MIMEType, ByteSize: row.ByteSize,
			SHA256Hex: row.SHA256Hex, WidthPX: row.WidthPX, HeightPX: row.HeightPX}
		if row.DHash != nil {
			hash, err := strconv.ParseUint(*row.DHash, 2, 64)
			if err != nil {
				return app.Scan{}, fmt.Errorf("receipt file dhash: %w", err)
			}
			file.DHash = &hash
		}
		v.Files = append(v.Files, file)
	}
	var err error
	v.Booking, err = decodeBooking(v.RawResult)
	return v, err
}

// ScanReceipt는 ReceiptColumns를 읽는다. Images의 URL에는 R2 키가 들어 있으므로 응답하기 전에 서명 주소로 바꾼다.
func ScanReceipt(row pgx.Row) (app.Receipt, error) {
	var v app.Receipt
	var taxes, discounts, payments, checks, items, images []byte
	if err := row.Scan(&v.ID, &v.ScanID, &v.Seq, &v.Pages, &v.MerchantID, &v.Kind, &v.Lang, &v.MerchantName, &v.Branch, &v.MerchantKo, &v.Phone,
		&v.Address, &v.RegNo, &v.IssuedAt, &v.IssuedTZ, &v.IssuedOn, &v.TimeKnown, &v.Currency, &v.SubtotalMinor, &v.TaxMinor, &v.TotalMinor,
		&v.TaxMode, &taxes, &discounts, &payments, &v.PointsUsedMinor, &v.PointsEarned, &v.ReceiptNo, &v.ApprovalNo, &v.People, &v.Handwritten,
		&v.CutOff, &v.Unsure, &checks, &v.ReviewState, &v.ConfirmedBy, &v.ConfirmedAt, &v.Visibility, &v.OwnerSub, &v.Version, &v.CreatedAt,
		&v.UpdatedAt, &v.DeletedAt, &v.TransactionID, &v.DuplicateOf, &items, &images, &v.Suggested.CategoryID, &v.Suggested.AccountID,
		&v.Suggested.Scope, &v.Suggested.TripID); err != nil {
		return app.Receipt{}, err
	}
	if strings.HasPrefix(string(checks), "{") {
		checks = nil // 열의 기본값
	}
	for _, part := range []struct {
		data   []byte
		target any
	}{{taxes, &v.Taxes}, {discounts, &v.Discounts}, {payments, &v.Payments}, {checks, &v.Checks}, {items, &v.Items}, {images, &v.Images}} {
		if err := decode(part.data, part.target); err != nil {
			return app.Receipt{}, err
		}
	}
	return v, nil
}

func decode(data []byte, target any) error {
	if len(data) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, target); err != nil {
		return fmt.Errorf("receipt json: %w", err)
	}
	return nil
}
