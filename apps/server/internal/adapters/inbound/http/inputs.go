package http

import (
	"encoding/json"
	"strconv"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
	"github.com/oapi-codegen/nullable"
	openapi_types "github.com/oapi-codegen/runtime/types"
)

func mapPatch[A, B any](value nullable.Nullable[A], convert func(A) B) ports.PatchField[B] {
	result := ports.PatchField[B]{Set: value.IsSpecified()}
	if raw, err := value.Get(); err == nil {
		converted := convert(raw)
		result.Value = &converted
	}
	return result
}
func identity[T any](value T) T { return value }
func optionalSlice[T any](value *[]T) []T {
	if value == nil {
		return nil
	}
	return *value
}
func dateInput(value openapi_types.Date) domain.Date {
	if value.IsZero() {
		return ""
	}
	return domain.Date(value.Format(time.DateOnly))
}
func detailsInput(value *gen.CardDetails) (domain.CardDetails, error) {
	if value == nil {
		return nil, nil
	}
	raw, err := value.MarshalJSON()
	if err != nil || len(raw) == 0 {
		return nil, domain.ErrValidation
	}
	var key struct {
		Category domain.CardCategory `json:"category"`
	}
	if err := json.Unmarshal(raw, &key); err != nil {
		return nil, domain.ErrValidation
	}
	return domain.DecodeCardDetails(key.Category, raw)
}
func amountInput(in ports.PatchField[float64]) (ports.PatchField[domain.Amount], error) {
	result := ports.PatchField[domain.Amount]{Set: in.Set}
	if in.Value != nil {
		var amount domain.Amount
		if err := amount.UnmarshalJSON([]byte(strconv.FormatFloat(*in.Value, 'f', -1, 64))); err != nil {
			return result, err
		}
		result.Value = &amount
	}
	return result, nil
}

func tripCreateInput(body gen.TripCreateRequest) ports.TripCreateInput {

	return ports.TripCreateInput{
		Title:        body.Title,
		Summary:      mapPatch(body.Summary, identity[string]).Value,
		Countries:    optionalSlice(body.Countries),
		Regions:      optionalSlice(body.Regions),
		StartDate:    dateInput(body.StartDate),
		EndDate:      dateInput(body.EndDate),
		Timezone:     body.Timezone,
		Status:       mapPointer(body.Status, func(value gen.TripStatus) domain.TripStatus { return domain.TripStatus(value) }),
		CoverMediaID: mapPatch(body.CoverMediaId, func(value gen.ID) domain.ID { return domain.ID(value) }).Value,
		BudgetKRW:    mapPatch(body.BudgetKrw, identity[int64]).Value,
		BudgetJPY:    mapPatch(body.BudgetJpy, identity[int64]).Value,
		LiveShareOn:  body.LiveShareOn,
		Tags:         optionalSlice(body.Tags),
	}
}

func tripPatchInput(body gen.TripPatchRequest) ports.TripPatchInput {

	return ports.TripPatchInput{
		Version:      int(body.Version),
		Title:        body.Title,
		Summary:      mapPatch(body.Summary, identity[string]),
		Countries:    body.Countries,
		Regions:      body.Regions,
		StartDate:    mapPointer(body.StartDate, func(value openapi_types.Date) domain.Date { return dateInput(value) }),
		EndDate:      mapPointer(body.EndDate, func(value openapi_types.Date) domain.Date { return dateInput(value) }),
		Timezone:     body.Timezone,
		Status:       mapPointer(body.Status, func(value gen.TripStatus) domain.TripStatus { return domain.TripStatus(value) }),
		CoverMediaID: mapPatch(body.CoverMediaId, func(value gen.ID) domain.ID { return domain.ID(value) }),
		BudgetKRW:    mapPatch(body.BudgetKrw, identity[int64]),
		BudgetJPY:    mapPatch(body.BudgetJpy, identity[int64]),
		LiveShareOn:  body.LiveShareOn,
		Tags:         body.Tags,
	}
}

func dayPatchInput(body gen.TripDayPatchRequest) ports.DayPatchInput {

	return ports.DayPatchInput{
		Version:     int(body.Version),
		RegionLabel: mapPatch(body.RegionLabel, identity[string]),
		DailyNote:   mapPatch(body.DailyNote, identity[string]),
	}
}

func cardCreateInput(body gen.PlanCardCreateRequest) (ports.CardCreateInput, error) {
	amount, err := amountInput(mapPatch(body.CostAmount, identity[float64]))
	if err != nil {
		return ports.CardCreateInput{}, err
	}
	details, err := detailsInput(&body.Details)
	if err != nil {
		return ports.CardCreateInput{}, err
	}
	if details == nil {
		return ports.CardCreateInput{}, domain.ErrValidation
	}
	return ports.CardCreateInput{
		DayID:            mapPatch(body.DayId, func(value gen.ID) domain.ID { return domain.ID(value) }).Value,
		Category:         domain.CardCategory(body.Category),
		Status:           mapPointer(body.Status, func(value gen.CardStatus) domain.CardStatus { return domain.CardStatus(value) }),
		Title:            body.Title,
		Subtitle:         mapPatch(body.Subtitle, identity[string]).Value,
		StartAt:          mapPatch(body.StartAt, identity[time.Time]).Value,
		EndAt:            mapPatch(body.EndAt, identity[time.Time]).Value,
		Timezone:         body.Timezone,
		AllDay:           body.AllDay,
		SortOrder:        body.SortOrder,
		CountryCode:      mapPatch(body.CountryCode, func(value gen.CountryCode) domain.CountryCode { return domain.CountryCode(value) }).Value,
		PlaceName:        mapPatch(body.PlaceName, identity[string]).Value,
		PlaceNameLocal:   mapPatch(body.PlaceNameLocal, identity[string]).Value,
		Address:          mapPatch(body.Address, identity[string]).Value,
		Phone:            mapPatch(body.Phone, identity[string]).Value,
		Geom:             mapPatch(body.Geom, func(value gen.Coordinates) domain.Point { return domain.Point(value) }).Value,
		GeofenceRadiusM:  body.GeofenceRadiusM,
		ExternalProvider: mapPatch(body.ExternalProvider, identity[string]).Value,
		ExternalPlaceID:  mapPatch(body.ExternalPlaceId, identity[string]).Value,
		CostAmount:       amount.Value,
		CostCurrency:     mapPatch(body.CostCurrency, identity[string]),
		BookingRef:       mapPatch(body.BookingRef, identity[string]).Value,
		Notes:            mapPatch(body.Notes, identity[string]).Value,
		CalendarSyncOn:   body.CalendarSyncOn,
		AlarmMinutes:     optionalSlice(body.AlarmMinutes),
		Details:          details,
	}, nil
}

func cardPatchInput(body gen.PlanCardPatchRequest) (ports.CardPatchInput, error) {
	amount, err := amountInput(mapPatch(body.CostAmount, identity[float64]))
	if err != nil {
		return ports.CardPatchInput{}, err
	}
	details, err := detailsInput(body.Details)
	if err != nil {
		return ports.CardPatchInput{}, err
	}
	return ports.CardPatchInput{
		Version:          int(body.Version),
		DayID:            mapPatch(body.DayId, func(value gen.ID) domain.ID { return domain.ID(value) }),
		Category:         mapPointer(body.Category, func(value gen.CardCategory) domain.CardCategory { return domain.CardCategory(value) }),
		Status:           mapPointer(body.Status, func(value gen.CardStatus) domain.CardStatus { return domain.CardStatus(value) }),
		Title:            body.Title,
		Subtitle:         mapPatch(body.Subtitle, identity[string]),
		StartAt:          mapPatch(body.StartAt, identity[time.Time]),
		EndAt:            mapPatch(body.EndAt, identity[time.Time]),
		Timezone:         body.Timezone,
		AllDay:           body.AllDay,
		SortOrder:        body.SortOrder,
		CountryCode:      mapPatch(body.CountryCode, func(value gen.CountryCode) domain.CountryCode { return domain.CountryCode(value) }),
		PlaceName:        mapPatch(body.PlaceName, identity[string]),
		PlaceNameLocal:   mapPatch(body.PlaceNameLocal, identity[string]),
		Address:          mapPatch(body.Address, identity[string]),
		Phone:            mapPatch(body.Phone, identity[string]),
		Geom:             mapPatch(body.Geom, func(value gen.Coordinates) domain.Point { return domain.Point(value) }),
		GeofenceRadiusM:  body.GeofenceRadiusM,
		ExternalProvider: mapPatch(body.ExternalProvider, identity[string]),
		ExternalPlaceID:  mapPatch(body.ExternalPlaceId, identity[string]),
		CostAmount:       amount,
		CostCurrency:     mapPatch(body.CostCurrency, identity[string]),
		BookingRef:       mapPatch(body.BookingRef, identity[string]),
		Notes:            mapPatch(body.Notes, identity[string]),
		CalendarSyncOn:   body.CalendarSyncOn,
		AlarmMinutes:     body.AlarmMinutes,
		Details:          details,
	}, nil
}

func cardReorderItem(body gen.ReorderItem) ports.CardReorderItem {

	return ports.CardReorderItem{
		CardID:    domain.ID(body.CardId),
		Version:   int(body.Version),
		DayID:     mapPatch(body.DayId, func(value gen.ID) domain.ID { return domain.ID(value) }),
		SortOrder: body.SortOrder,
		StartAt:   mapPatch(body.StartAt, identity[time.Time]),
	}
}

func expenseCreateInput(body gen.ExpenseCreateRequest) (ports.ExpenseCreateInput, error) {
	amount, err := amountInput(ports.PatchField[float64]{Value: &body.Amount})
	if err != nil {
		return ports.ExpenseCreateInput{}, err
	}
	return ports.ExpenseCreateInput{
		DayID:          mapPatch(body.DayId, func(value gen.ID) domain.ID { return domain.ID(value) }).Value,
		CardID:         mapPatch(body.CardId, func(value gen.ID) domain.ID { return domain.ID(value) }).Value,
		ReceiptMediaID: mapPatch(body.ReceiptMediaId, func(value gen.ID) domain.ID { return domain.ID(value) }).Value,
		Category:       body.Category,
		MerchantName:   body.MerchantName,
		Amount:         *amount.Value,
		Currency:       mapPointer(body.Currency, func(value gen.Currency) domain.Currency { return domain.Currency(value) }),
		PaymentMethod:  body.PaymentMethod,
		SpentAt:        body.SpentAt,
		Notes:          mapPatch(body.Notes, identity[string]).Value,
	}, nil
}

func expensePatchInput(body gen.ExpensePatchRequest) (ports.ExpensePatchInput, error) {
	amount, err := amountInput(ports.PatchField[float64]{Value: body.Amount})
	if err != nil {
		return ports.ExpensePatchInput{}, err
	}
	return ports.ExpensePatchInput{
		Version:        int(body.Version),
		DayID:          mapPatch(body.DayId, func(value gen.ID) domain.ID { return domain.ID(value) }),
		CardID:         mapPatch(body.CardId, func(value gen.ID) domain.ID { return domain.ID(value) }),
		ReceiptMediaID: mapPatch(body.ReceiptMediaId, func(value gen.ID) domain.ID { return domain.ID(value) }),
		Category:       body.Category,
		MerchantName:   body.MerchantName,
		Amount:         amount.Value,
		Currency:       mapPointer(body.Currency, func(value gen.Currency) domain.Currency { return domain.Currency(value) }),
		PaymentMethod:  body.PaymentMethod,
		SpentAt:        body.SpentAt,
		Notes:          mapPatch(body.Notes, identity[string]),
	}, nil
}

func checklistCreateInput(body gen.ChecklistCreateRequest) ports.ChecklistCreateInput {

	return ports.ChecklistCreateInput{
		GroupName: domain.ChecklistGroup(body.GroupName),
		Title:     body.Title,
		IsChecked: body.IsChecked,
		SortOrder: body.SortOrder,
	}
}

func checklistPatchInput(body gen.ChecklistPatchRequest) ports.ChecklistPatchInput {

	return ports.ChecklistPatchInput{
		Version:   int(body.Version),
		GroupName: mapPointer(body.GroupName, func(value gen.ChecklistGroup) domain.ChecklistGroup { return domain.ChecklistGroup(value) }),
		Title:     body.Title,
		IsChecked: body.IsChecked,
		SortOrder: body.SortOrder,
	}
}

func mediaPatchInput(body gen.MediaPatchRequest) ports.MediaPatchInput {

	return ports.MediaPatchInput{
		Version:    int(body.Version),
		DayID:      mapPatch(body.DayId, func(value gen.ID) domain.ID { return domain.ID(value) }),
		CardID:     mapPatch(body.CardId, func(value gen.ID) domain.ID { return domain.ID(value) }),
		IsFavorite: body.IsFavorite,
	}
}

func mediaUploadInput(body gen.PresignUploadRequest) ports.PresignMediaInput {
	input := ports.PresignMediaInput{MediaUploadInput: ports.MediaUploadInput{
		MediaType: domain.MediaType(body.MediaType),
		SHA256Hex: string(body.Sha256Hex),
		MIMEType:  body.MimeType,
		ByteSize:  body.ByteSize,
	}}
	if body.Poster != nil {
		input.Poster = &ports.PosterUploadInput{MIMEType: string(body.Poster.MimeType), ByteSize: body.Poster.ByteSize}
	}
	return input
}

func calendarConnectInput(body gen.CalendarConnectRequest) ports.CalendarConnectInput {
	input := ports.CalendarConnectInput{Code: body.Code, State: body.State}
	if body.RedirectUri != nil {
		input.RedirectURI = *body.RedirectUri
	}
	return input
}

func calendarPatchInput(body gen.CalendarPatchRequest) ports.CalendarPatchInput {

	return ports.CalendarPatchInput{
		TargetCalendarID: body.TargetCalendarId,
		SyncEnabled:      body.SyncEnabled,
	}
}
