package syncer

import (
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5"

	pgledger "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/ledger"
	pgreceipts "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/receipts"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/receipts"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/syncer"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

const (
	// inTrip과 tripAlive는 여행에 딸린 테이블, 사진처럼 여행이 없을 수 있는 테이블은 maybeInTrip을 쓴다.
	inTrip      = " r JOIN trips t ON t.id=r.trip_id"
	maybeInTrip = " r LEFT JOIN trips t ON t.id=r.trip_id"
	tripAlive   = "t.deleted_at IS NULL"
	rowAlive    = "r.deleted_at IS NULL"
)

// sources에는 app.Entities()의 모든 종류가 있다.
var sources = map[app.Entity]source{
	app.Trip: {
		from: "trips r", alive: rowAlive, key: "r.id", keyType: "uuid",
		columns: prefixed("id,title,summary,countries,regions,start_date::text,end_date::text,timezone,status,cover_media_id,budget_krw,budget_jpy,live_share_on,tags,created_by,updated_by,version,created_at,updated_at"),
		scan:    scanTrip,
	},
	app.TripDay: {
		from: "trip_days" + inTrip, alive: tripAlive, key: "r.id", keyType: "uuid",
		columns: prefixed("id,trip_id,day_number,travel_date::text,region_label,daily_note,version"),
		scan:    scanTripDay,
	},
	app.PlanCard: {
		from: "plan_cards" + inTrip, alive: rowAlive + " AND " + tripAlive, key: "r.id", keyType: "uuid",
		columns: prefixed("id,trip_id,day_id,category,status,title,subtitle,start_at,end_at,timezone,all_day,sort_order,country_code,place_name,place_name_local,address,phone,geofence_radius_m,external_provider,external_place_id,cost_amount::text,cost_currency,booking_ref,notes,calendar_sync_on,alarm_minutes,details,created_by,updated_by,version,created_at,updated_at,coord_source") +
			",ST_Y(r.geom::geometry),ST_X(r.geom::geometry)",
		scan: scanPlanCard,
	},
	app.Checklist: {
		from: "checklists" + inTrip, alive: rowAlive + " AND " + tripAlive, key: "r.id", keyType: "uuid",
		columns: prefixed("id,trip_id,group_name,title,is_checked,sort_order,updated_by,updated_at,version"),
		scan:    scanChecklist,
	},
	app.ChecklistTemplate: {
		from: "checklist_templates r", alive: "true", key: "r.id", keyType: "uuid",
		columns: prefixed("id,name,items,season,version"),
		scan:    scanTemplate,
	},
	app.Media: {
		from: "media_items" + maybeInTrip, alive: rowAlive + " AND " + tripAlive, key: "r.id", keyType: "uuid",
		columns: prefixed("id,trip_id,day_id,card_id,uploader_sub,media_type,r2_original_key,r2_thumb_sm_key,r2_thumb_lg_key,sha256_hex,mime_type,byte_size,width_px,height_px,taken_at,taken_tz,place_label,camera_make_model,ai_status,ai_tags,ai_scene,ai_caption,ai_score,burst_group_id,is_group_primary,is_favorite,created_at,version") +
			",ST_Y(r.geom::geometry),ST_X(r.geom::geometry)",
		scan: scanMedia,
	},
	app.UserSettings: {
		from: "user_settings r", alive: "true", key: "r.user_sub", keyType: "text", scoped: true,
		columns: prefixed("user_sub,settings,version"),
		scan:    scanSettings,
	},
	app.Notification: {
		from: "notifications r", alive: "true", key: "r.id", keyType: "uuid", scoped: true,
		columns: prefixed("id,kind,params,link,created_at,read_at,version"),
		scan:    scanNotice,
	},
	app.HouseholdSettings: ledgerSource(pgledger.SettingsSync, func(v ledger.HouseholdSettings) (string, int) { return householdID, v.Version }),
	app.Account:           ledgerSource(pgledger.AccountSync, func(v ledger.Account) (string, int) { return v.ID.String(), v.Version }),
	app.Category:          ledgerSource(pgledger.CategorySync, func(v ledger.Category) (string, int) { return v.ID.String(), v.Version }),
	app.Merchant:          ledgerSource(pgledger.MerchantSync, func(v ledger.Merchant) (string, int) { return v.ID.String(), v.Version }),
	app.CategoryRule:      ledgerSource(pgledger.RuleSync, func(v ledger.CategoryRule) (string, int) { return v.ID.String(), v.Version }),
	app.Budget: {
		from: "budgets" + maybeInTrip, alive: tripAlive, key: "r.id", keyType: "uuid", scoped: true,
		columns: budgetColumns,
		scan:    scanBudget,
	},
	app.Transaction: ledgerSource(pgledger.TransactionSync, func(v ledger.Transaction) (string, int) { return v.ID.String(), v.Version }),
	app.ReceiptScan: {
		from: "receipt_scans r", alive: rowAlive, key: "r.id", keyType: "uuid", scoped: true,
		columns: pgreceipts.ScanColumns,
		scan:    scanWith(pgreceipts.ScanScan, func(v receipts.Scan) (string, int) { return v.ID.String(), v.Version }),
	},
	app.Receipt: {
		from: "receipts r", alive: rowAlive, key: "r.id", keyType: "uuid", scoped: true,
		columns: pgreceipts.ReceiptColumns,
		scan:    scanWith(pgreceipts.ScanReceipt, func(v receipts.Receipt) (string, int) { return v.ID.String(), v.Version }),
	},
	app.Place:        placeSource,
	app.PlaceProfile: profileSource,
	app.Visit:        visitSource,
	app.VisitDish:    dishSource,
	app.WishPlace:    wishSource,
	app.PrivateZone:  zoneSource,
}

func scanTrip(row pgx.Row) (string, app.Item, error) {
	var v domain.Trip
	err := row.Scan(&v.ID, &v.Title, &v.Summary, &v.Countries, &v.Regions, &v.StartDate, &v.EndDate, &v.Timezone, &v.Status, &v.CoverMediaID,
		&v.BudgetKRW, &v.BudgetJPY, &v.LiveShareOn, &v.Tags, &v.CreatedBy, &v.UpdatedBy, &v.Version, &v.CreatedAt, &v.UpdatedAt)
	return v.ID.String(), app.Item{Version: v.Version, Data: v}, err
}

func scanTripDay(row pgx.Row) (string, app.Item, error) {
	var v domain.TripDay
	err := row.Scan(&v.ID, &v.TripID, &v.DayNumber, &v.TravelDate, &v.RegionLabel, &v.DailyNote, &v.Version)
	return v.ID.String(), app.Item{Version: v.Version, Data: v}, err
}

func scanPlanCard(row pgx.Row) (string, app.Item, error) {
	var v domain.PlanCard
	var lat, lng *float64
	var amount *string
	var details []byte
	if err := row.Scan(&v.ID, &v.TripID, &v.DayID, &v.Category, &v.Status, &v.Title, &v.Subtitle, &v.StartAt, &v.EndAt, &v.Timezone, &v.AllDay,
		&v.SortOrder, &v.CountryCode, &v.PlaceName, &v.PlaceNameLocal, &v.Address, &v.Phone, &v.GeofenceRadiusM, &v.ExternalProvider, &v.ExternalPlaceID,
		&amount, &v.CostCurrency, &v.BookingRef, &v.Notes, &v.CalendarSyncOn, &v.AlarmMinutes, &details, &v.CreatedBy, &v.UpdatedBy, &v.Version,
		&v.CreatedAt, &v.UpdatedAt, &v.CoordSource, &lat, &lng); err != nil {
		return "", app.Item{}, err
	}
	v.Geom = point(lat, lng)
	if amount != nil {
		v.CostAmount = new(domain.Amount)
		if err := v.CostAmount.UnmarshalJSON([]byte(*amount)); err != nil {
			return "", app.Item{}, err
		}
	}
	var err error
	v.Details, err = domain.DecodeCardDetails(v.Category, details)
	return v.ID.String(), app.Item{Version: v.Version, Data: v}, err
}

func scanChecklist(row pgx.Row) (string, app.Item, error) {
	var v domain.Checklist
	err := row.Scan(&v.ID, &v.TripID, &v.GroupName, &v.Title, &v.IsChecked, &v.SortOrder, &v.UpdatedBy, &v.UpdatedAt, &v.Version)
	return v.ID.String(), app.Item{Version: v.Version, Data: v}, err
}

func scanTemplate(row pgx.Row) (string, app.Item, error) {
	var v app.Template
	var items []byte
	if err := row.Scan(&v.ID, &v.Name, &items, &v.Season, &v.Version); err != nil {
		return "", app.Item{}, err
	}
	err := json.Unmarshal(items, &v.Items)
	return v.ID.String(), app.Item{Version: v.Version, Data: v}, err
}

func scanMedia(row pgx.Row) (string, app.Item, error) {
	var v domain.MediaItem
	var lat, lng *float64
	err := row.Scan(&v.ID, &v.TripID, &v.DayID, &v.CardID, &v.UploaderSub, &v.MediaType, &v.R2OriginalKey, &v.R2ThumbSMKey, &v.R2ThumbLGKey,
		&v.SHA256Hex, &v.MIMEType, &v.ByteSize, &v.WidthPx, &v.HeightPx, &v.TakenAt, &v.TakenTZ, &v.PlaceLabel, &v.CameraMakeModel, &v.AIStatus,
		&v.AITags, &v.AIScene, &v.AICaption, &v.AIScore, &v.BurstGroupID, &v.IsGroupPrimary, &v.IsFavorite, &v.CreatedAt, &v.Version, &lat, &lng)
	v.Geom = point(lat, lng)
	return v.ID.String(), app.Item{Version: v.Version, Data: v}, err
}

func scanSettings(row pgx.Row) (string, app.Item, error) {
	var sub string
	var v app.Settings
	err := row.Scan(&sub, &v.Values, &v.Version)
	return sub, app.Item{Version: v.Version, Data: v}, err
}

func scanNotice(row pgx.Row) (string, app.Item, error) {
	var v app.Notice
	var params []byte
	if err := row.Scan(&v.ID, &v.Kind, &params, &v.Link, &v.CreatedAt, &v.ReadAt, &v.Version); err != nil {
		return "", app.Item{}, err
	}
	var err error
	v.Params, err = textParams(params)
	return v.ID.String(), app.Item{Version: v.Version, Data: v}, err
}

// textParams는 알림의 값을 응답 형식인 문자열로 바꾼다. 문자열이 아닌 값은 JSON 표기를 그대로 쓴다.
func textParams(raw []byte) (map[string]string, error) {
	var values map[string]json.RawMessage
	if err := json.Unmarshal(raw, &values); err != nil {
		return nil, fmt.Errorf("notification params: %w", err)
	}
	params := make(map[string]string, len(values))
	for name, value := range values {
		var text string
		if json.Unmarshal(value, &text) != nil {
			text = string(value)
		}
		params[name] = text
	}
	return params, nil
}

func point(lat, lng *float64) *domain.Point {
	if lat == nil || lng == nil {
		return nil
	}
	return &domain.Point{Lat: *lat, Lng: *lng}
}
