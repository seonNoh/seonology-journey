package http

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	"github.com/oapi-codegen/nullable"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/receipts"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/syncer"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// SyncChanges는 변경 목록을 만든다. *syncer.Service가 구현한다.
type SyncChanges interface {
	ListChanges(ctx context.Context, userSub, cursor, from string, limit *int) (syncer.Page, error)
}

var _ SyncChanges = (*syncer.Service)(nil)

func (a *API) ListSyncChanges(ctx context.Context, request gen.ListSyncChangesRequestObject) (gen.ListSyncChangesResponseObject, error) {
	return HandleListSyncChanges(ctx, a.Sync, request)
}

// HandleListSyncChanges는 GET /api/v1/sync/changes에 응답한다.
func HandleListSyncChanges(ctx context.Context, service SyncChanges, request gen.ListSyncChangesRequestObject) (gen.ListSyncChangesResponseObject, error) {
	var cursor, from string
	if request.Params.Cursor != nil {
		cursor = *request.Params.Cursor
	}
	if request.Params.From != nil {
		from = string(*request.Params.From)
	}
	page, err := service.ListChanges(ctx, sub(ctx), cursor, from, request.Params.Limit)
	if err != nil {
		return nil, err
	}
	result := gen.ListSyncChanges200JSONResponse{Changes: make([]gen.SyncChange, 0, len(page.Changes)),
		NextCursor: page.NextCursor, HasMore: page.HasMore}
	for _, change := range page.Changes {
		model, err := syncChangeModel(change)
		if err != nil {
			return nil, err
		}
		result.Changes = append(result.Changes, model)
	}
	return result, nil
}

func syncChangeModel(change syncer.Change) (gen.SyncChange, error) {
	model := gen.SyncChange{Entity: gen.SyncEntity(change.Entity), Id: change.ID, Op: gen.SyncChangeOp(change.Op),
		Version: nullable.NewNullNullable[int32]()}
	if change.Version != nil {
		model.Version.Set(int32(*change.Version))
	}
	if change.Op == syncer.Delete {
		return model, nil
	}
	data, err := syncData(change.Data)
	if err != nil {
		return model, fmt.Errorf("sync %s: %w", change.Entity, err)
	}
	model.Data = &data
	return model, nil
}

// syncData는 항목을 그 항목의 조회 응답과 같은 형식으로 바꾼다.
func syncData(value any) (gen.JsonObject, error) {
	var model any
	switch value := value.(type) {
	case domain.Trip:
		model = tripModel(value)
	case domain.TripDay:
		model = tripDayModel(value)
	case domain.PlanCard:
		model = planCardModel(value)
	case domain.Checklist:
		model = checklistModel(value)
	case syncer.Template:
		model = syncTemplateModel(value)
	case ports.MediaView:
		model = mediaItemModel(value)
	case syncer.Settings:
		settings, err := syncSettingsModel(value)
		if err != nil {
			return nil, err
		}
		model = settings
	case syncer.Notice:
		model = syncNoticeModel(value)
	case ledger.HouseholdSettings:
		model = householdSettingsModel(value)
	case ledger.Account:
		model = accountModel(value)
	case ledger.Category:
		model = ledgerCategoryModel(value)
	case ledger.Merchant:
		model = merchantModel(value)
	case ledger.CategoryRule:
		model = categoryRuleModel(value)
	case ledger.Budget:
		model = budgetModel(value)
	case ledger.Transaction:
		model = transactionModel(value)
	case receipts.Scan:
		model = receiptScanModel(value)
	case receipts.Receipt:
		model = receiptModel(value)
	case places.SavedPlace:
		model = syncPlaceModel(value)
	case places.Profile:
		model = syncProfileModel(value)
	case places.Visit:
		model = syncVisitModel(value)
	case places.Dish:
		model = syncDishModel(value)
	case places.Wish:
		model = syncWishModel(value)
	case places.Zone:
		model = syncZoneModel(value)
	case media.Album:
		model = albumModel(value)
	case media.Track:
		model = trackModel(value)
	case ledger.RecurringRule:
		model = recurringRuleModel(value)
	case ledger.CardStatement:
		model = cardStatementModel(value)
	case ledger.Capture:
		model = captureModel(value)
	case ledger.CaptureRule:
		model = captureRuleModel(value)
	case ledger.SavingsGoal:
		model = savingsGoalModel(value)
	default:
		return nil, fmt.Errorf("unsupported data %T", value)
	}
	raw, err := json.Marshal(model)
	if err != nil {
		return nil, err
	}
	// 큰 정수가 float64를 거치며 바뀌지 않도록 숫자의 표기를 그대로 둔다.
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var data gen.JsonObject
	err = decoder.Decode(&data)
	return data, err
}

func syncTemplateModel(value syncer.Template) gen.ChecklistTemplate {
	return gen.ChecklistTemplate{
		Id: gen.ID(value.ID),
		Items: mapItems(value.Items, func(item syncer.TemplateItem) gen.ChecklistTemplateItem {
			return gen.ChecklistTemplateItem{GroupName: gen.ChecklistGroup(item.Group), Title: item.Title}
		}),
		Name:    value.Name,
		Season:  nullableValue(mapPointer(value.Season, func(value string) gen.ChecklistTemplateSeason { return gen.ChecklistTemplateSeason(value) })),
		Version: int32(value.Version),
	}
}

// syncSettingsModel은 저장된 칸을 기본값 위에 덮는다.
func syncSettingsModel(value syncer.Settings) (gen.UserSettings, error) {
	settings := gen.UserSettings{Locale: "ko", Theme: "system", TrackMode: "off",
		QuietFrom: nullable.NewNullNullable[string](), QuietTo: nullable.NewNullNullable[string]()}
	if len(value.Values) > 0 {
		if err := json.Unmarshal(value.Values, &settings); err != nil {
			return settings, err
		}
	}
	settings.CapturePackages = nonNil(settings.CapturePackages)
	if settings.Notify == nil {
		settings.Notify = map[string]bool{}
	}
	settings.Version = int32(value.Version)
	return settings, nil
}

func syncNoticeModel(value syncer.Notice) gen.Notification {
	params := value.Params
	if params == nil {
		params = map[string]string{}
	}
	return gen.Notification{
		CreatedAt: value.CreatedAt,
		Id:        gen.ID(value.ID),
		Kind:      value.Kind,
		Link:      nullableValue(value.Link),
		Params:    params,
		ReadAt:    nullableValue(value.ReadAt),
		Version:   int32(value.Version),
	}
}

func syncPlaceModel(value places.SavedPlace) gen.SavedPlace {
	return gen.SavedPlace{
		Address:           nullableValue(value.Address),
		AgainBy:           nonNil(value.AgainBy),
		Alias:             nullableValue(value.Alias),
		AreaCode:          nullableValue(value.AreaCode),
		AreaName:          nullableValue(value.AreaName),
		Attribution:       nullableValue(value.Source.Attribution()),
		AverageStars:      nullableValue(value.AverageStars),
		Category:          gen.PlaceCategory(value.Category),
		CountryCode:       gen.CountryCode(value.CountryCode),
		CoverUrl:          nullableValue(value.CoverURL),
		Cuisine:           nullableValue(value.Cuisine),
		DistanceM:         nullableInt(value.DistanceM),
		Geom:              gen.Coordinates(value.Geom),
		GooglePlaceId:     nullableValue(value.GooglePlaceID),
		Hidden:            value.Hidden,
		Id:                idModel(value.ID),
		Indoor:            nullableValue(value.Indoor),
		LastVisitedOn:     nullableDate(value.LastVisitedOn),
		Memo:              nullableValue(value.Memo),
		Name:              syncNameModel(value.Name),
		OpeningHours:      nullableValue(value.OpeningHours),
		Phone:             nullableValue(value.Phone),
		ProfileVersion:    nullableInt(value.ProfileVersion),
		Source:            gen.SavedPlaceSource(value.Source),
		SpendPerPersonJpy: nullableValue(value.SpendPerPersonJPY),
		Tags:              nonNil(value.Tags),
		Version:           int32(value.Version),
		VisitCount:        int32(value.VisitCount),
		Website:           nullableValue(value.Website),
		Wished:            value.Wished,
	}
}

func syncNameModel(value places.Name) gen.LocalizedName {
	return gen.LocalizedName{Original: value.Original, Ko: nullableValue(value.Ko), Ja: nullableValue(value.Ja)}
}

func syncProfileModel(value places.Profile) gen.PlaceProfile {
	return gen.PlaceProfile{
		Alias:        nullableValue(value.Alias),
		CoverMediaId: nullableID(value.CoverMediaID),
		Cuisine:      nullableValue(value.Cuisine),
		Hidden:       value.Hidden,
		Memo:         nullableValue(value.Memo),
		PlaceId:      idModel(value.PlaceID),
		Tags:         nonNil(value.Tags),
		Version:      int32(value.Version),
	}
}

// syncVisitModel은 SpentJPY에 값이 있어도 보내지 않는다. 방문의 변경은 두 사람에게 같이 가므로 상대의 개인 지출이 드러날 수 있다.
func syncVisitModel(value places.Visit) gen.Visit {
	return gen.Visit{
		AreaCode:      nullableValue(value.AreaCode),
		ArrivedAt:     value.ArrivedAt,
		Candidates:    mapItems(value.Candidates, syncCandidateModel),
		CardId:        nullableID(value.CardID),
		Confidence:    nullableValue(value.Confidence),
		DayId:         nullableID(value.DayID),
		Dishes:        mapItems(value.Dishes, syncDishModel),
		Geom:          nullableValue(mapPointer(value.Geom, func(value domain.Point) gen.Coordinates { return gen.Coordinates(value) })),
		Id:            idModel(value.ID),
		LeftAt:        nullableValue(value.LeftAt),
		MediaCount:    int32(value.MediaCount),
		Note:          nullableValue(value.Note),
		PlaceId:       nullableID(value.PlaceID),
		PlaceName:     value.PlaceName,
		Ratings:       mapItems(value.Ratings, syncRatingModel),
		Source:        gen.VisitSource(value.Source),
		SpentMinorJpy: nullable.NewNullNullable[int64](),
		State:         gen.VisitState(value.State),
		Timezone:      value.Timezone,
		TripId:        nullableID(value.TripID),
		Version:       int32(value.Version),
		VisitedOn:     dateModel(value.VisitedOn),
		Visitors:      nonNil(value.Visitors),
	}
}

func syncCandidateModel(value places.Candidate) gen.PlaceCandidate {
	return gen.PlaceCandidate{
		Address:       nullableValue(value.Address),
		CatalogId:     nullableID(value.CatalogID),
		Category:      nullableValue((*gen.PlaceCategory)(value.Category)),
		Confidence:    value.Confidence,
		Geom:          nullableValue(mapPointer(value.Geom, func(value domain.Point) gen.Coordinates { return gen.Coordinates(value) })),
		GooglePlaceId: nullableValue(value.GooglePlaceID),
		Name:          syncNameModel(value.Name),
		SourceText:    nullableValue(value.SourceText),
	}
}

func syncRatingModel(value places.Rating) gen.VisitRating {
	return gen.VisitRating{UserSub: value.UserSub, Stars: nullableInt(value.Stars), Again: nullableInt(value.Again), Comment: nullableValue(value.Comment)}
}

func syncDishModel(value places.Dish) gen.VisitDish {
	return gen.VisitDish{
		Comment:       nullableValue(value.Comment),
		DislikedBy:    nonNil(value.DislikedBy),
		Id:            idModel(value.ID),
		LikedBy:       nonNil(value.LikedBy),
		MediaId:       nullableID(value.MediaID),
		Name:          value.Name,
		NameKo:        nullableValue(value.NameKo),
		Price:         nullableValue(mapPointer(value.Price, moneyModel)),
		ReceiptItemId: nullableID(value.ReceiptItemID),
		Version:       int32(value.Version),
		VisitId:       idModel(value.VisitID),
	}
}

func syncWishModel(value places.Wish) gen.WishPlace {
	return gen.WishPlace{
		AddedBy:      value.AddedBy,
		ArchivedAt:   nullableValue(value.ArchivedAt),
		CreatedAt:    value.CreatedAt,
		Id:           idModel(value.ID),
		LikedBy:      nonNil(value.LikedBy),
		NotifyNearby: value.NotifyNearby,
		PlaceId:      idModel(value.PlaceID),
		Reason:       nullableValue(value.Reason),
		SourceUrl:    nullableValue(value.SourceURL),
		Tags:         nonNil(value.Tags),
		TripId:       nullableID(value.TripID),
		Version:      int32(value.Version),
	}
}

func syncZoneModel(value places.Zone) gen.PrivateZone {
	return gen.PrivateZone{Geom: gen.Coordinates(value.Geom), Id: idModel(value.ID), Label: value.Label, RadiusM: int32(value.RadiusM), Version: int32(value.Version)}
}
