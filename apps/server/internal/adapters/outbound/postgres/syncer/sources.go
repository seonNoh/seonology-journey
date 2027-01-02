package syncer

import (
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5"

	pgledger "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/ledger"
	pgmedia "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/media"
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
		columns: pgmedia.Columns("r") + `,
	(SELECT jsonb_agg(jsonb_build_object('kind',f.kind,'key',f.r2_key,'mime',f.mime_type,'size',f.byte_size,'width',f.width_px,'height',f.height_px) ORDER BY f.kind)
		FROM media_variants f WHERE f.media_id=r.id AND f.kind<>'share')`,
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
	// 앨범과 이동 경로는 갤러리와 같은 열을 쓰므로 별칭도 그 열을 따른다.
	app.Album: {
		from: "albums a LEFT JOIN trips t ON t.id=a.trip_id", alive: tripAlive, key: "a.id", keyType: "uuid",
		columns: pgmedia.AlbumColumns,
		scan:    scanAlbum,
	},
	app.Track: {
		from: "trip_tracks t JOIN trips p ON p.id=t.trip_id", alive: "p.deleted_at IS NULL", key: "t.id", keyType: "uuid",
		columns: pgmedia.TrackColumns,
		scan:    scanTrack,
	},
	app.RecurringRule: ledgerSource(pgledger.RecurringSync, func(v ledger.RecurringRule) (string, int) { return v.ID.String(), v.Version }),
	app.CardStatement: ledgerSource(pgledger.StatementSync, func(v ledger.CardStatement) (string, int) { return v.ID.String(), v.Version }),
	app.Capture:       ledgerSource(pgledger.CaptureSync, func(v ledger.Capture) (string, int) { return v.ID.String(), v.Version }),
	app.CaptureRule:   ledgerSource(pgledger.CaptureRuleSync, func(v ledger.CaptureRule) (string, int) { return v.ID.String(), v.Version }),
	app.SavingsGoal:   goalSource,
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

// variantJSON은 사진의 하위 조회가 만드는 값이다.
type variantJSON struct {
	Kind   domain.VariantKind `json:"kind"`
	Key    string             `json:"key"`
	MIME   string             `json:"mime"`
	Size   int64              `json:"size"`
	Width  *int               `json:"width"`
	Height *int               `json:"height"`
}

func scanMedia(row pgx.Row) (string, app.Item, error) {
	var raw []byte
	item, err := pgmedia.ScanItem(row, &raw)
	if err != nil {
		return "", app.Item{}, err
	}
	stored := app.StoredMedia{Item: item}
	if raw != nil {
		var files []variantJSON
		if err := json.Unmarshal(raw, &files); err != nil {
			return "", app.Item{}, fmt.Errorf("media variants: %w", err)
		}
		for _, file := range files {
			stored.Variants = append(stored.Variants, domain.MediaVariant{Kind: file.Kind, R2Key: file.Key, MIMEType: file.MIME, ByteSize: file.Size,
				WidthPx: file.Width, HeightPx: file.Height})
		}
	}
	return item.ID.String(), app.Item{Version: item.Version, Data: stored}, nil
}

func scanAlbum(row pgx.Row) (string, app.Item, error) {
	v, err := pgmedia.ScanAlbum(row)
	return v.ID.String(), app.Item{Version: v.Version, Data: v}, err
}

func scanTrack(row pgx.Row) (string, app.Item, error) {
	v, err := pgmedia.ScanTrack(row)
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
