package http

import (
	"encoding/json"
	"time"

	"github.com/oapi-codegen/nullable"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

func nullableValue[T any](value *T) nullable.Nullable[T] {
	if value == nil {
		return nullable.NewNullNullable[T]()
	}
	return nullable.NewNullableWithValue(*value)
}
func mapPointer[A, B any](value *A, convert func(A) B) *B {
	if value == nil {
		return nil
	}
	result := convert(*value)
	return &result
}
func nonNil[T any](values []T) []T {
	if values == nil {
		return []T{}
	}
	return values
}
func slicePointer[T any](values []T) *[]T {
	if values == nil {
		return nil
	}
	return &values
}
func mapItems[A, B any](values []A, convert func(A) B) []B {
	result := make([]B, 0, len(values))
	for _, value := range values {
		result = append(result, convert(value))
	}
	return result
}
func dateModel(value domain.Date) openapi_types.Date {
	date, _ := time.Parse(time.DateOnly, string(value))
	return openapi_types.Date{Time: date}
}
func detailsModel(details domain.CardDetails) gen.CardDetails {
	var result gen.CardDetails
	if details == nil {
		return result
	}
	raw, err := json.Marshal(details)
	if err != nil {
		return result
	}
	fields := map[string]json.RawMessage{}
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return result
	}
	category, err := json.Marshal(details.Category())
	if err != nil {
		return result
	}
	fields["category"] = category
	data, err := json.Marshal(fields)
	if err != nil {
		return result
	}
	_ = result.UnmarshalJSON(data)
	return result
}
func optionalDetails(details domain.CardDetails) *gen.CardDetails {
	if details == nil {
		return nil
	}
	value := detailsModel(details)
	return &value
}
func tripDetailModel(value ports.TripDetail) gen.TripDetail {
	return gen.TripDetail{Trip: tripModel(value.Trip), Days: mapItems(value.Days, func(day ports.Versioned[domain.TripDay]) gen.TripDay { return tripDayModel(day.Value) })}
}
func meModel(value ports.Me) gen.Me {
	return gen.Me{Sub: value.User.Sub, Username: gen.Username(value.User.Username), DisplayName: value.User.DisplayName,
		Role: gen.MeRole(value.User.Role), HomeTz: value.User.HomeTZ, CalendarConnection: nullableValue(mapPointer(value.CalendarConnection, calendarConnectionModel)),
		Partner: partnerPresenceDataModel(value.Partner)}
}
func EncodeEvent(event domain.TripEvent) ([]byte, error) {
	var data any
	switch value := event.Data.(type) {
	case domain.CardChanged:
		data = cardChangedDataModel(value)
	case domain.MediaUpdated:
		data = mediaUpdatedDataModel(value)
	case domain.PartnerPresence:
		data = partnerPresenceDataModel(value)
	case domain.ContextAlert:
		if value.Departure != nil {
			data = gen.ContextAlertData0{Departure: departureContextModel(*value.Departure)}
		} else if value.NearbyCard != nil {
			data = gen.ContextAlertData1{NearbyCard: nearbyCardModel(*value.NearbyCard)}
		}
	default:
		return nil, domain.ErrValidation
	}
	return json.Marshal(struct {
		Type   domain.TripEventType `json:"type"`
		SentAt time.Time            `json:"sentAt"`
		Data   any                  `json:"data"`
	}{event.Type, event.SentAt, data})
}

func tripModel(value domain.Trip) gen.Trip {
	return gen.Trip{
		BudgetJpy:    nullableValue(value.BudgetJPY),
		BudgetKrw:    nullableValue(value.BudgetKRW),
		Countries:    nonNil(value.Countries),
		CoverMediaId: nullableValue(mapPointer(value.CoverMediaID, func(value domain.ID) gen.ID { return gen.ID(value) })),
		CreatedAt:    value.CreatedAt,
		CreatedBy:    value.CreatedBy,
		EndDate:      dateModel(value.EndDate),
		Id:           gen.ID(value.ID),
		LiveShareOn:  value.LiveShareOn,
		Regions:      nonNil(value.Regions),
		StartDate:    dateModel(value.StartDate),
		Status:       gen.TripStatus(value.Status),
		Summary:      nullableValue(value.Summary),
		Tags:         nonNil(value.Tags),
		Timezone:     value.Timezone,
		Title:        value.Title,
		UpdatedAt:    value.UpdatedAt,
		UpdatedBy:    value.UpdatedBy,
		Version:      int32(value.Version),
	}
}

func tripDayModel(value domain.TripDay) gen.TripDay {
	return gen.TripDay{
		DailyNote:   nullableValue(value.DailyNote),
		DayNumber:   value.DayNumber,
		Id:          gen.ID(value.ID),
		RegionLabel: nullableValue(value.RegionLabel),
		TravelDate:  dateModel(value.TravelDate),
		TripId:      gen.ID(value.TripID),
		Version:     int32(value.Version),
	}
}

func planCardModel(value domain.PlanCard) gen.PlanCard {
	return gen.PlanCard{
		Address:          nullableValue(value.Address),
		Phone:            nullableValue(value.Phone),
		AlarmMinutes:     nonNil(value.AlarmMinutes),
		AllDay:           value.AllDay,
		BookingRef:       nullableValue(value.BookingRef),
		CalendarSyncOn:   value.CalendarSyncOn,
		Category:         gen.CardCategory(value.Category),
		CostAmount:       nullableValue(mapPointer(value.CostAmount, func(value domain.Amount) float64 { return float64(value) / 100 })),
		CostCurrency:     nullableValue(value.CostCurrency),
		CoordSource:      nullableValue((*gen.CoordSource)(value.CoordSource)),
		CountryCode:      nullableValue(mapPointer(value.CountryCode, func(value domain.CountryCode) gen.CountryCode { return gen.CountryCode(value) })),
		CreatedAt:        value.CreatedAt,
		CreatedBy:        value.CreatedBy,
		DayId:            nullableValue(mapPointer(value.DayID, func(value domain.ID) gen.ID { return gen.ID(value) })),
		Details:          detailsModel(value.Details),
		EndAt:            nullableValue(value.EndAt),
		ExternalPlaceId:  nullableValue(value.ExternalPlaceID),
		ExternalProvider: nullableValue(value.ExternalProvider),
		GeofenceRadiusM:  value.GeofenceRadiusM,
		Geom:             nullableValue(mapPointer(value.Geom, func(value domain.Point) gen.Coordinates { return gen.Coordinates(value) })),
		Id:               gen.ID(value.ID),
		Notes:            nullableValue(value.Notes),
		PlaceName:        nullableValue(value.PlaceName),
		PlaceNameLocal:   nullableValue(value.PlaceNameLocal),
		SortOrder:        value.SortOrder,
		StartAt:          nullableValue(value.StartAt),
		Status:           gen.CardStatus(value.Status),
		Subtitle:         nullableValue(value.Subtitle),
		Timezone:         value.Timezone,
		Title:            value.Title,
		TripId:           gen.ID(value.TripID),
		UpdatedAt:        value.UpdatedAt,
		UpdatedBy:        value.UpdatedBy,
		Version:          int32(value.Version),
	}
}

func expenseModel(value domain.Expense) gen.Expense {
	return gen.Expense{
		Amount:         float64(value.Amount) / 100,
		CardId:         nullableValue(mapPointer(value.CardID, func(value domain.ID) gen.ID { return gen.ID(value) })),
		Category:       value.Category,
		CreatedBy:      value.CreatedBy,
		Currency:       gen.Currency(value.Currency),
		DayId:          nullableValue(mapPointer(value.DayID, func(value domain.ID) gen.ID { return gen.ID(value) })),
		Id:             gen.ID(value.ID),
		MerchantName:   value.MerchantName,
		Notes:          nullableValue(value.Notes),
		PaymentMethod:  value.PaymentMethod,
		ReceiptMediaId: nullableValue(mapPointer(value.ReceiptMediaID, func(value domain.ID) gen.ID { return gen.ID(value) })),
		SpentAt:        value.SpentAt,
		TripId:         gen.ID(value.TripID),
		Version:        int32(value.Version),
	}
}

func checklistModel(value domain.Checklist) gen.Checklist {
	return gen.Checklist{
		GroupName: gen.ChecklistGroup(value.GroupName),
		Id:        gen.ID(value.ID),
		IsChecked: value.IsChecked,
		SortOrder: value.SortOrder,
		Title:     value.Title,
		TripId:    gen.ID(value.TripID),
		UpdatedAt: value.UpdatedAt,
		UpdatedBy: value.UpdatedBy,
		Version:   int32(value.Version),
	}
}

func mediaItemModel(view ports.MediaView) gen.MediaItem {
	value := view.Value
	model := gen.MediaItem{
		AiCaption:       value.AICaption,
		AiScene:         mapPointer(value.AIScene, func(value domain.Scene) gen.Scene { return gen.Scene(value) }),
		AiScore:         mapPointer(value.AIScore, func(value float32) float64 { return float64(value) }),
		AiStatus:        gen.AIStatus(value.AIStatus),
		AiTags:          nonNil(value.AITags),
		BurstGroupId:    mapPointer(value.BurstGroupID, func(value domain.ID) gen.ID { return gen.ID(value) }),
		ByteSize:        value.ByteSize,
		CameraMakeModel: value.CameraMakeModel,
		CardId:          nullableValue(mapPointer(value.CardID, func(value domain.ID) gen.ID { return gen.ID(value) })),
		CreatedAt:       value.CreatedAt,
		DeletedAt:       value.DeletedAt,
		DayId:           nullableValue(mapPointer(value.DayID, func(value domain.ID) gen.ID { return gen.ID(value) })),
		Geom:            mapPointer(value.Geom, func(value domain.Point) gen.Coordinates { return gen.Coordinates(value) }),
		HeightPx:        mapPointer(value.HeightPx, func(value int) int { return value }),
		Id:              gen.ID(value.ID),
		IsFavorite:      value.IsFavorite,
		IsGroupPrimary:  value.IsGroupPrimary,
		MatchMs:         mapPointer(view.MatchMs, int32Model),
		MediaType:       gen.MediaType(value.MediaType),
		MimeType:        value.MIMEType,
		OriginalUrl:     view.OriginalURL,
		PlaceLabel:      value.PlaceLabel,
		Sha256Hex:       gen.SHA256(value.SHA256Hex),
		TakenAt:         value.TakenAt,
		TakenTz:         value.TakenTZ,
		ThumbLgUrl:      view.ThumbLGURL,
		ThumbSmUrl:      view.ThumbSMURL,
		TripId:          nullableValue(mapPointer(value.TripID, func(value domain.ID) gen.ID { return gen.ID(value) })),
		UploaderSub:     value.UploaderSub,
		Version:         int32(value.Version),
		WidthPx:         mapPointer(value.WidthPx, func(value int) int { return value }),
	}
	if view.Variants != nil {
		variants := mediaVariantModels(view.Variants)
		model.Variants = &variants
	}
	// 읽지 않은 열을 빈 값으로 알리지 않는다.
	if value.ProcessingStatus != "" {
		original, processing := gen.OriginalState(value.OriginalState), gen.ProcessingStatus(value.ProcessingStatus)
		model.OriginalState, model.ProcessingStatus = &original, &processing
		model.IsMotionPhoto, model.PrimaryLocked = &value.IsMotionPhoto, &value.PrimaryLocked
		model.PlaceId, model.VisitId = nullableID(value.PlaceID), nullableID(value.VisitID)
		model.TakenOn = mapPointer(value.TakenOn, dateModel)
		model.DurationMs = mapPointer(value.DurationMs, int32Model)
		model.OriginalName = value.OriginalName
	}
	return model
}

// mediaVariantModels는 공유용 사본을 빼고 반환한다.
func mediaVariantModels(views []ports.MediaVariantView) []gen.MediaVariant {
	models := make([]gen.MediaVariant, 0, len(views))
	for _, view := range views {
		if view.Kind == domain.VariantShare {
			continue
		}
		models = append(models, gen.MediaVariant{Kind: gen.MediaVariantKind(view.Kind), Url: view.URL, MimeType: view.MIMEType, ByteSize: view.ByteSize,
			WidthPx: nullableInt(view.WidthPx), HeightPx: nullableInt(view.HeightPx)})
	}
	return models
}

// mediaDetailModel은 사진 상세와 업로드 완료의 응답이다.
func mediaDetailModel(detail media.Detail) gen.MediaDetail {
	value := detail.Value
	scenes := mapItems(detail.ScenesMs, func(ms int) gen.MediaScene { return gen.MediaScene{Ms: int32(ms)} })
	return gen.MediaDetail{
		BackedUpAt:       nullableValue(detail.BackedUpAt),
		Burst:            mapItems(detail.BurstIDs, idModel),
		DeletedAt:        nullableValue(value.DeletedAt),
		DurationMs:       nullableInt(value.DurationMs),
		IsMotionPhoto:    value.IsMotionPhoto,
		Media:            mediaItemModel(detail.MediaView),
		OriginalName:     nullableValue(value.OriginalName),
		OriginalState:    gen.OriginalState(value.OriginalState),
		OriginalUrl:      nullableValue(detail.OriginalURL),
		PlaceId:          nullableID(value.PlaceID),
		ProcessingStatus: gen.ProcessingStatus(value.ProcessingStatus),
		Scenes:           &scenes,
		TransactionIds:   mapItems(detail.TransactionIDs, idModel),
		Variants:         mediaVariantModels(detail.Variants),
		VisitId:          nullableID(value.VisitID),
	}
}

// albumModel은 앨범 화면과 동기화가 함께 쓴다.
func albumModel(value media.Album) gen.Album {
	return gen.Album{
		CoverMediaId: nullableID(value.CoverMediaID),
		CoverUrl:     value.CoverURL,
		CreatedBy:    value.CreatedBy,
		Id:           idModel(value.ID),
		ItemCount:    int32(len(value.MediaIDs)),
		MediaIds:     mapItems(value.MediaIDs, idModel),
		Title:        value.Title,
		TripId:       nullableID(value.TripID),
		UpdatedAt:    value.UpdatedAt,
		Version:      int32(value.Version),
	}
}

// trackModel은 이동 경로 조회와 동기화가 함께 쓴다.
func trackModel(value media.Track) gen.Track {
	return gen.Track{
		DayId:     nullableID(value.DayID),
		DistanceM: int32(value.DistanceM),
		EndedAt:   value.EndedAt,
		Id:        idModel(value.ID),
		Mode:      gen.TrackMode(value.Mode),
		Polyline:  value.Polyline,
		StartedAt: value.StartedAt,
		TripId:    idModel(value.TripID),
		UserSub:   value.UserSub,
		Version:   int32(value.Version),
	}
}

func calendarConnectionModel(value ports.CalendarConnectionView) gen.CalendarConnection {
	return gen.CalendarConnection{
		GoogleEmail:      openapi_types.Email(value.GoogleEmail),
		SyncEnabled:      value.SyncEnabled,
		TargetCalendarId: value.TargetCalendarID,
		UpdatedAt:        value.UpdatedAt,
	}
}

func calendarListEntryModel(value domain.CalendarListEntry) gen.CalendarListEntry {
	return gen.CalendarListEntry{
		AccessRole: value.AccessRole,
		Id:         value.ID,
		Primary:    value.Primary,
		Summary:    value.Summary,
		Timezone:   value.Timezone,
	}
}

func locationPresenceDataModel(value domain.LocationPresence) gen.LocationPresenceData {
	result := gen.LocationPresenceData{
		AccuracyM:  value.AccuracyM,
		Lat:        value.Lat,
		Lng:        value.Lng,
		RecordedAt: value.RecordedAt,
	}
	if value.BatteryPct != nil {
		result.BatteryPct = nullableValue(value.BatteryPct)
	}
	return result
}

func partnerPresenceDataModel(value domain.PartnerPresence) gen.PartnerPresenceData {
	return gen.PartnerPresenceData{
		Location:  nullableValue(mapPointer(value.Location, func(value domain.LocationPresence) gen.LocationPresenceData { return locationPresenceDataModel(value) })),
		Online:    value.Online,
		UpdatedAt: value.UpdatedAt,
		Username:  gen.Username(value.Username),
	}
}

func lodgingDetailsModel(value domain.LodgingDetails) gen.LodgingDetails {
	return gen.LodgingDetails{
		Category:        gen.LodgingDetailsCategoryLodging,
		CheckInTime:     value.CheckInTime,
		CheckOutTime:    value.CheckOutTime,
		HotelType:       mapPointer(value.HotelType, func(value domain.HotelType) gen.HotelType { return gen.HotelType(value) }),
		MealPlan:        mapPointer(value.MealPlan, func(value domain.MealPlan) gen.MealPlan { return gen.MealPlan(value) }),
		Nights:          mapPointer(value.Nights, func(value int) int { return value }),
		OnsenHours:      value.OnsenHours,
		Phone:           value.Phone,
		PinOrAccessCode: value.PINOrAccessCode,
		RoomType:        value.RoomType,
	}
}

func placeModel(value domain.Place) gen.Place {
	return gen.Place{
		Address:     value.Address,
		CountryCode: gen.CountryCode(value.CountryCode),
		Geom:        mapPointer(value.Geom, func(value domain.Point) gen.Coordinates { return gen.Coordinates(value) }),
		Id:          value.ID,
		Name:        value.Name,
		NameLocal:   value.NameLocal,
		Phone:       value.Phone,
		PhotoRefs:   slicePointer(value.PhotoRefs),
		Provider:    value.Provider,
		Rating:      mapPointer(value.Rating, func(value float64) float64 { return value }),
		WebsiteUrl:  value.WebsiteURL,
	}
}

func lodgingCandidateModel(value domain.LodgingCandidate) gen.LodgingCandidate {
	return gen.LodgingCandidate{
		Address:     value.Address,
		CountryCode: gen.CountryCode(value.CountryCode),
		Details:     mapPointer(value.Details, func(value domain.LodgingDetails) gen.LodgingDetails { return lodgingDetailsModel(value) }),
		Geom:        mapPointer(value.Geom, func(value domain.Point) gen.Coordinates { return gen.Coordinates(value) }),
		Id:          value.ID,
		Name:        value.Name,
		NameLocal:   value.NameLocal,
		Phone:       value.Phone,
		PhotoRefs:   slicePointer(value.PhotoRefs),
		Provider:    value.Provider,
		Rating:      mapPointer(value.Rating, func(value float64) float64 { return value }),
		WebsiteUrl:  value.WebsiteURL,
	}
}

func stationModel(value domain.Station) gen.Station {
	return gen.Station{
		CountryCode: gen.CountryCode(value.CountryCode),
		Geom:        mapPointer(value.Geom, func(value domain.Point) gen.Coordinates { return gen.Coordinates(value) }),
		Id:          value.ID,
		Name:        value.Name,
		NameLocal:   value.NameLocal,
		Provider:    value.Provider,
	}
}

func transitRouteModel(value domain.TransitRoute) gen.TransitRoute {
	return gen.TransitRoute{
		DistanceM:     value.DistanceM,
		Currency:      mapPointer(value.Currency, func(value domain.Currency) gen.Currency { return gen.Currency(value) }),
		DurationMin:   mapPointer(value.DurationMin, func(value int) int { return value }),
		EndAt:         value.EndAt,
		IcCardFare:    mapPointer(value.ICCardFare, func(value domain.Amount) float64 { return float64(value) / 100 }),
		Polyline:      value.Polyline,
		Provider:      value.Provider,
		Segments:      mapItems(value.Segments, transitSegmentModel),
		StartAt:       value.StartAt,
		TransferCount: mapPointer(value.TransferCount, func(value int) int { return value }),
	}
}

func transitSegmentModel(value domain.TransitSegment) gen.TransitSegment {
	return gen.TransitSegment{
		ArrPlatform:     value.ArrPlatform,
		ArrStation:      mapPointer(value.ArrStation, func(value domain.Station) gen.Station { return stationModel(value) }),
		Currency:        mapPointer(value.Currency, func(value domain.Currency) gen.Currency { return gen.Currency(value) }),
		DepPlatform:     value.DepPlatform,
		DepStation:      mapPointer(value.DepStation, func(value domain.Station) gen.Station { return stationModel(value) }),
		DurationMin:     mapPointer(value.DurationMin, func(value int) int { return value }),
		EndAt:           value.EndAt,
		IcCardFare:      mapPointer(value.ICCardFare, func(value domain.Amount) float64 { return float64(value) / 100 }),
		LineName:        value.LineName,
		Mode:            gen.TransitMode(value.Mode),
		Operator:        value.Operator,
		Polyline:        value.Polyline,
		StartAt:         value.StartAt,
		TrainOrFlightNo: value.TrainOrFlightNo,
	}
}

func departureContextModel(value domain.DepartureContext) gen.DepartureContext {
	return gen.DepartureContext{
		Card:    planCardModel(value.Card),
		LeaveAt: value.LeaveAt,
		Route:   mapPointer(value.Route, func(value domain.TransitRoute) gen.TransitRoute { return transitRouteModel(value) }),
	}
}

func nearbyCardModel(value domain.NearbyCard) gen.NearbyCard {
	return gen.NearbyCard{
		Card:      planCardModel(value.Card),
		DistanceM: value.DistanceM,
	}
}

func reservationBriefingModel(value domain.ReservationBriefing) gen.ReservationBriefing {
	return gen.ReservationBriefing{
		Card:            planCardModel(value.Card),
		VoucherMediaIds: mapItems(value.VoucherMediaIDs, func(id domain.ID) gen.ID { return gen.ID(id) }),
	}
}

func hereContextModel(value domain.HereContext) gen.HereContext {
	return gen.HereContext{
		NearbyCards:         mapItems(value.NearbyCards, nearbyCardModel),
		NextDeparture:       mapPointer(value.NextDeparture, func(value domain.DepartureContext) gen.DepartureContext { return departureContextModel(value) }),
		ReservationBriefing: mapPointer(value.ReservationBriefing, func(value domain.ReservationBriefing) gen.ReservationBriefing { return reservationBriefingModel(value) }),
	}
}

func voucherDraftModel(value domain.VoucherDraft) gen.VoucherDraft {
	return gen.VoucherDraft{
		BookingRef:     nullableValue(value.BookingRef),
		Category:       gen.VoucherDraftCategory(value.Category),
		CostAmount:     nullableValue(mapPointer(value.CostAmount, func(value domain.Amount) float64 { return float64(value) / 100 })),
		CostCurrency:   nullableValue(value.CostCurrency),
		Details:        optionalDetails(value.Details),
		EndAt:          nullableValue(value.EndAt),
		MediaId:        gen.ID(value.MediaID),
		PlaceName:      nullableValue(value.PlaceName),
		PlaceNameLocal: nullableValue(value.PlaceNameLocal),
		StartAt:        nullableValue(value.StartAt),
		Title:          value.Title,
	}
}

func mediaUpdatedDataModel(value domain.MediaUpdated) gen.MediaUpdatedData {
	return gen.MediaUpdatedData{
		AiStatus:     gen.AIStatus(value.AIStatus),
		AiTags:       nonNil(value.AITags),
		BurstGroupId: nullableValue(mapPointer(value.BurstGroupID, func(value domain.ID) gen.ID { return gen.ID(value) })),
		CardId:       nullableValue(mapPointer(value.CardID, func(value domain.ID) gen.ID { return gen.ID(value) })),
		MediaId:      gen.ID(value.MediaID),
		ThumbSmUrl:   nullableValue(value.ThumbSMURL),
	}
}

func cardChangedDataModel(value domain.CardChanged) gen.CardChangedData {
	return gen.CardChangedData{
		Action:  gen.CardChangedDataAction(value.Action),
		Actor:   gen.Username(value.Actor),
		Card:    planCardModel(value.Card),
		Version: int32(value.Version),
	}
}
