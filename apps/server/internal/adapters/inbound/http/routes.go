package http

import (
	"context"
	"mime"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

func (a *API) DeletePlanCard(ctx context.Context, req gen.DeletePlanCardRequestObject) (gen.DeletePlanCardResponseObject, error) {

	err := a.Service.DeletePlanCard(ctx, sub(ctx), domain.ID(req.CardId))
	if err != nil {
		return nil, err
	}
	return gen.DeletePlanCard204Response{}, nil
}

func (a *API) PatchPlanCard(ctx context.Context, req gen.PatchPlanCardRequestObject) (gen.PatchPlanCardResponseObject, error) {
	input, err := cardPatchInput(*req.Body)
	if err != nil {
		return nil, err
	}
	value, err := a.Service.PatchPlanCard(ctx, sub(ctx), domain.ID(req.CardId), input)
	if err != nil {
		return nil, err
	}
	return gen.PatchPlanCard200JSONResponse(planCardModel(value)), nil
}

func (a *API) DeleteChecklist(ctx context.Context, req gen.DeleteChecklistRequestObject) (gen.DeleteChecklistResponseObject, error) {

	err := a.Service.DeleteChecklist(ctx, sub(ctx), domain.ID(req.Id))
	if err != nil {
		return nil, err
	}
	return gen.DeleteChecklist204Response{}, nil
}

func (a *API) PatchChecklist(ctx context.Context, req gen.PatchChecklistRequestObject) (gen.PatchChecklistResponseObject, error) {

	value, err := a.Service.PatchChecklist(ctx, sub(ctx), domain.ID(req.Id), checklistPatchInput(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.PatchChecklist200JSONResponse(checklistModel(value.Value)), nil
}

func (a *API) DeleteExpense(ctx context.Context, req gen.DeleteExpenseRequestObject) (gen.DeleteExpenseResponseObject, error) {

	err := a.Service.DeleteExpense(ctx, sub(ctx), domain.ID(req.Id))
	if err != nil {
		return nil, err
	}
	return gen.DeleteExpense204Response{}, nil
}

func (a *API) PatchExpense(ctx context.Context, req gen.PatchExpenseRequestObject) (gen.PatchExpenseResponseObject, error) {
	input, err := expensePatchInput(*req.Body)
	if err != nil {
		return nil, err
	}
	value, err := a.Service.PatchExpense(ctx, sub(ctx), domain.ID(req.Id), input)
	if err != nil {
		return nil, err
	}
	return gen.PatchExpense200JSONResponse(expenseModel(value.Value)), nil
}

func (a *API) DisconnectGoogleCalendar(ctx context.Context, req gen.DisconnectGoogleCalendarRequestObject) (gen.DisconnectGoogleCalendarResponseObject, error) {

	err := a.Service.DisconnectGoogleCalendar(ctx, sub(ctx))
	if err != nil {
		return nil, err
	}
	return gen.DisconnectGoogleCalendar204Response{}, nil
}

func (a *API) PatchGoogleCalendar(ctx context.Context, req gen.PatchGoogleCalendarRequestObject) (gen.PatchGoogleCalendarResponseObject, error) {

	value, err := a.Service.PatchGoogleCalendar(ctx, sub(ctx), calendarPatchInput(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.PatchGoogleCalendar200JSONResponse(calendarConnectionModel(value)), nil
}

func (a *API) ListGoogleCalendars(ctx context.Context, req gen.ListGoogleCalendarsRequestObject) (gen.ListGoogleCalendarsResponseObject, error) {

	value, err := a.Service.ListGoogleCalendars(ctx, sub(ctx), ports.PageRequest{Cursor: req.Params.Cursor, Limit: req.Params.Limit})
	if err != nil {
		return nil, err
	}
	return gen.ListGoogleCalendars200JSONResponse(gen.CalendarListEntryPage{Items: mapItems(value.Items, calendarListEntryModel), NextCursor: nullableValue(value.NextCursor)}), nil
}

func (a *API) ConnectGoogleCalendar(ctx context.Context, req gen.ConnectGoogleCalendarRequestObject) (gen.ConnectGoogleCalendarResponseObject, error) {

	value, err := a.Service.ConnectGoogleCalendar(ctx, sub(ctx), calendarConnectInput(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.ConnectGoogleCalendar200JSONResponse(calendarConnectionModel(value)), nil
}

func (a *API) SearchLodging(ctx context.Context, req gen.SearchLodgingRequestObject) (gen.SearchLodgingResponseObject, error) {

	value, err := a.Service.SearchLodging(ctx, ports.PlaceSearchQuery{PageRequest: ports.PageRequest{Cursor: req.Params.Cursor, Limit: req.Params.Limit}, Query: req.Params.Q, Language: requestLanguage(req.Params.AcceptLanguage), CountryCode: (*domain.CountryCode)(req.Params.Country)})
	if err != nil {
		return nil, err
	}
	return gen.SearchLodging200JSONResponse(gen.LodgingCandidatePage{Items: mapItems(value.Items, lodgingCandidateModel), NextCursor: nullableValue(value.NextCursor)}), nil
}

func (a *API) SearchPlaces(ctx context.Context, req gen.SearchPlacesRequestObject) (gen.SearchPlacesResponseObject, error) {

	value, err := a.Service.SearchPlaces(ctx, ports.PlaceSearchQuery{PageRequest: ports.PageRequest{Cursor: req.Params.Cursor, Limit: req.Params.Limit}, Query: req.Params.Q, Language: requestLanguage(req.Params.AcceptLanguage), CountryCode: (*domain.CountryCode)(req.Params.Country)})
	if err != nil {
		return nil, err
	}
	return gen.SearchPlaces200JSONResponse(gen.PlacePage{Items: mapItems(value.Items, placeModel), NextCursor: nullableValue(value.NextCursor)}), nil
}

func (a *API) SearchStations(ctx context.Context, req gen.SearchStationsRequestObject) (gen.SearchStationsResponseObject, error) {

	value, err := a.Service.SearchStations(ctx, ports.PlaceSearchQuery{PageRequest: ports.PageRequest{Cursor: req.Params.Cursor, Limit: req.Params.Limit}, Query: req.Params.Q, CountryCode: (*domain.CountryCode)(req.Params.Country)})
	if err != nil {
		return nil, err
	}
	return gen.SearchStations200JSONResponse(gen.StationPage{Items: mapItems(value.Items, stationModel), NextCursor: nullableValue(value.NextCursor)}), nil
}

func (a *API) SearchTransitRoutes(ctx context.Context, req gen.SearchTransitRoutesRequestObject) (gen.SearchTransitRoutesResponseObject, error) {
	input := ports.TransitSearchQuery{PageRequest: ports.PageRequest{Cursor: req.Params.Cursor, Limit: req.Params.Limit}, CountryCode: domain.CountryCode(req.Body.CountryCode), Origin: domain.Point(req.Body.Origin), Destination: domain.Point(req.Body.Destination), DepartureAt: req.Body.DepartureAt, Modes: mapItems(optionalSlice(req.Body.Modes), func(mode gen.TransitMode) domain.TransitMode { return domain.TransitMode(mode) })}

	value, err := a.Service.SearchTransitRoutes(ctx, input)
	if err != nil {
		return nil, err
	}
	return gen.SearchTransitRoutes200JSONResponse(gen.TransitRoutePage{Items: mapItems(value.Items, transitRouteModel), NextCursor: nullableValue(value.NextCursor)}), nil
}

func (a *API) GetMe(ctx context.Context, req gen.GetMeRequestObject) (gen.GetMeResponseObject, error) {

	value, err := a.Service.GetMe(ctx, sub(ctx))
	if err != nil {
		return nil, err
	}
	return gen.GetMe200JSONResponse(meModel(value)), nil
}

func (a *API) ListMedia(ctx context.Context, req gen.ListMediaRequestObject) (gen.ListMediaResponseObject, error) {
	q := req.Params
	query := ports.MediaListQuery{PageRequest: ports.PageRequest{Cursor: q.Cursor, Limit: q.Limit}, TripID: (*domain.ID)(q.TripId), DayID: (*domain.ID)(q.DayId), CardID: (*domain.ID)(q.CardId), MediaType: (*domain.MediaType)(q.MediaType), Place: q.Place, AITag: q.AiTag, Scene: (*domain.Scene)(q.Scene), Query: q.Q, CollapseBursts: q.CollapseBursts, Favorite: q.Favorite}

	value, err := a.Service.ListMedia(ctx, sub(ctx), query)
	if err != nil {
		return nil, err
	}
	return gen.ListMedia200JSONResponse(gen.MediaItemPage{Items: mapItems(value.Items, mediaItemModel), NextCursor: nullableValue(value.NextCursor)}), nil
}

func (a *API) DeleteMedia(ctx context.Context, req gen.DeleteMediaRequestObject) (gen.DeleteMediaResponseObject, error) {

	err := a.Service.DeleteMedia(ctx, sub(ctx), domain.ID(req.MediaId))
	if err != nil {
		return nil, err
	}
	return gen.DeleteMedia204Response{}, nil
}

func (a *API) PatchMedia(ctx context.Context, req gen.PatchMediaRequestObject) (gen.PatchMediaResponseObject, error) {

	value, err := a.Service.PatchMedia(ctx, sub(ctx), domain.ID(req.MediaId), mediaPatchInput(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.PatchMedia200JSONResponse(mediaItemModel(value)), nil
}

func (a *API) ListTrips(ctx context.Context, req gen.ListTripsRequestObject) (gen.ListTripsResponseObject, error) {
	q := req.Params
	query := ports.TripListQuery{PageRequest: ports.PageRequest{Cursor: q.Cursor, Limit: q.Limit}, Status: (*domain.TripStatus)(q.Status), Year: q.Year, Tag: q.Tag}

	value, err := a.Service.ListTrips(ctx, sub(ctx), query)
	if err != nil {
		return nil, err
	}
	return gen.ListTrips200JSONResponse(gen.TripPage{Items: mapItems(value.Items, tripModel), NextCursor: nullableValue(value.NextCursor)}), nil
}

func (a *API) CreateTrip(ctx context.Context, req gen.CreateTripRequestObject) (gen.CreateTripResponseObject, error) {

	value, err := a.Service.CreateTrip(ctx, sub(ctx), tripCreateInput(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.CreateTrip201JSONResponse(tripDetailModel(value)), nil
}

func (a *API) DeleteTrip(ctx context.Context, req gen.DeleteTripRequestObject) (gen.DeleteTripResponseObject, error) {

	err := a.Service.DeleteTrip(ctx, sub(ctx), domain.ID(req.TripId))
	if err != nil {
		return nil, err
	}
	return gen.DeleteTrip204Response{}, nil
}

func (a *API) GetTrip(ctx context.Context, req gen.GetTripRequestObject) (gen.GetTripResponseObject, error) {

	value, err := a.Service.GetTrip(ctx, sub(ctx), domain.ID(req.TripId))
	if err != nil {
		return nil, err
	}
	return gen.GetTrip200JSONResponse(tripDetailModel(value)), nil
}

func (a *API) PatchTrip(ctx context.Context, req gen.PatchTripRequestObject) (gen.PatchTripResponseObject, error) {

	value, err := a.Service.PatchTrip(ctx, sub(ctx), domain.ID(req.TripId), tripPatchInput(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.PatchTrip200JSONResponse(tripModel(value)), nil
}

func (a *API) SyncTripCalendar(ctx context.Context, req gen.SyncTripCalendarRequestObject) (gen.SyncTripCalendarResponseObject, error) {

	err := a.Service.SyncTripCalendar(ctx, sub(ctx), domain.ID(req.TripId))
	if err != nil {
		return nil, err
	}
	return gen.SyncTripCalendar202Response{}, nil
}

func (a *API) ListPlanCards(ctx context.Context, req gen.ListPlanCardsRequestObject) (gen.ListPlanCardsResponseObject, error) {
	q := req.Params
	query := ports.CardListQuery{PageRequest: ports.PageRequest{Cursor: q.Cursor, Limit: q.Limit}, Category: (*domain.CardCategory)(q.Category), DayID: (*domain.ID)(q.DayId), Unassigned: q.Unassigned}

	value, err := a.Service.ListPlanCards(ctx, sub(ctx), domain.ID(req.TripId), query)
	if err != nil {
		return nil, err
	}
	return gen.ListPlanCards200JSONResponse(gen.PlanCardPage{Items: mapItems(value.Items, planCardModel), NextCursor: nullableValue(value.NextCursor)}), nil
}

func (a *API) CreatePlanCard(ctx context.Context, req gen.CreatePlanCardRequestObject) (gen.CreatePlanCardResponseObject, error) {
	input, err := cardCreateInput(*req.Body)
	if err != nil {
		return nil, err
	}
	value, err := a.Service.CreatePlanCard(ctx, sub(ctx), domain.ID(req.TripId), input)
	if err != nil {
		return nil, err
	}
	return gen.CreatePlanCard201JSONResponse(planCardModel(value)), nil
}

func (a *API) ReorderPlanCards(ctx context.Context, req gen.ReorderPlanCardsRequestObject) (gen.ReorderPlanCardsResponseObject, error) {

	err := a.Service.ReorderPlanCards(ctx, sub(ctx), domain.ID(req.TripId), mapItems(req.Body.Items, cardReorderItem))
	if err != nil {
		return nil, err
	}
	return gen.ReorderPlanCards204Response{}, nil
}

func (a *API) ListChecklists(ctx context.Context, req gen.ListChecklistsRequestObject) (gen.ListChecklistsResponseObject, error) {
	q := req.Params
	query := ports.ChecklistListQuery{PageRequest: ports.PageRequest{Cursor: q.Cursor, Limit: q.Limit}, Group: (*domain.ChecklistGroup)(q.Group)}

	value, err := a.Service.ListChecklists(ctx, sub(ctx), domain.ID(req.TripId), query)
	if err != nil {
		return nil, err
	}
	return gen.ListChecklists200JSONResponse(gen.ChecklistPage{Items: mapItems(value.Items, func(item ports.Versioned[domain.Checklist]) gen.Checklist { return checklistModel(item.Value) }), NextCursor: nullableValue(value.NextCursor)}), nil
}

func (a *API) CreateChecklist(ctx context.Context, req gen.CreateChecklistRequestObject) (gen.CreateChecklistResponseObject, error) {

	value, err := a.Service.CreateChecklist(ctx, sub(ctx), domain.ID(req.TripId), checklistCreateInput(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.CreateChecklist201JSONResponse(checklistModel(value.Value)), nil
}

func (a *API) GetHereContext(ctx context.Context, req gen.GetHereContextRequestObject) (gen.GetHereContextResponseObject, error) {

	value, err := a.Service.GetHereContext(ctx, sub(ctx), domain.ID(req.TripId), domain.Point{Lat: req.Params.Lat, Lng: req.Params.Lng})
	if err != nil {
		return nil, err
	}
	trip := domain.ID(req.TripId)
	if value.NextDeparture != nil {
		if err := a.Service.QueueContextAlert(ctx, sub(ctx), trip, domain.ContextAlert{Departure: value.NextDeparture}); err != nil {
			return nil, err
		}
	}
	for _, nearby := range value.NearbyCards {
		if err := a.Service.QueueContextAlert(ctx, sub(ctx), trip, domain.ContextAlert{NearbyCard: &nearby}); err != nil {
			return nil, err
		}
	}
	return gen.GetHereContext200JSONResponse(hereContextModel(value)), nil
}

func (a *API) GetTripDay(ctx context.Context, req gen.GetTripDayRequestObject) (gen.GetTripDayResponseObject, error) {

	value, err := a.Service.GetTripDay(ctx, sub(ctx), domain.ID(req.TripId), domain.ID(req.DayId))
	if err != nil {
		return nil, err
	}
	return gen.GetTripDay200JSONResponse(tripDayModel(value.Value)), nil
}

func (a *API) PatchTripDay(ctx context.Context, req gen.PatchTripDayRequestObject) (gen.PatchTripDayResponseObject, error) {

	value, err := a.Service.PatchTripDay(ctx, sub(ctx), domain.ID(req.TripId), domain.ID(req.DayId), dayPatchInput(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.PatchTripDay200JSONResponse(tripDayModel(value.Value)), nil
}

func (a *API) ListExpenses(ctx context.Context, req gen.ListExpensesRequestObject) (gen.ListExpensesResponseObject, error) {

	value, err := a.Service.ListExpenses(ctx, sub(ctx), domain.ID(req.TripId), ports.PageRequest{Cursor: req.Params.Cursor, Limit: req.Params.Limit})
	if err != nil {
		return nil, err
	}
	return gen.ListExpenses200JSONResponse(gen.ExpensePage{Items: mapItems(value.Items, func(item ports.Versioned[domain.Expense]) gen.Expense { return expenseModel(item.Value) }), NextCursor: nullableValue(value.NextCursor), Totals: gen.ExpenseTotals{JPY: float64(value.Totals.JPY) / 100, KRW: float64(value.Totals.KRW) / 100}}), nil
}

func (a *API) CreateExpense(ctx context.Context, req gen.CreateExpenseRequestObject) (gen.CreateExpenseResponseObject, error) {
	input, err := expenseCreateInput(*req.Body)
	if err != nil {
		return nil, err
	}
	value, err := a.Service.CreateExpense(ctx, sub(ctx), domain.ID(req.TripId), input)
	if err != nil {
		return nil, err
	}
	return gen.CreateExpense201JSONResponse(expenseModel(value.Value)), nil
}

func (a *API) ConfirmMediaUpload(ctx context.Context, req gen.ConfirmMediaUploadRequestObject) (gen.ConfirmMediaUploadResponseObject, error) {
	body := req.Body
	input := ports.ConfirmMediaInput{MediaID: domain.ID(body.MediaId), ObjectKey: body.ObjectKey, PosterObjectKey: body.PosterObjectKey,
		MediaUploadInput: ports.MediaUploadInput{MediaType: domain.MediaType(body.MediaType), SHA256Hex: body.Sha256Hex, MIMEType: body.MimeType, ByteSize: body.ByteSize}}

	value, err := a.Service.ConfirmMediaUpload(ctx, sub(ctx), domain.ID(req.TripId), input)
	if err != nil {
		return nil, err
	}
	return gen.ConfirmMediaUpload200JSONResponse(mediaItemModel(value)), nil
}

func (a *API) ParseTravelVoucher(ctx context.Context, req gen.ParseTravelVoucherRequestObject) (gen.ParseTravelVoucherResponseObject, error) {
	part, err := req.Body.NextPart()
	if err != nil {
		return nil, requestError(err)
	}
	defer func() { _ = part.Close() }()
	if part.FormName() != "file" || part.FileName() == "" {
		return nil, domain.ErrValidation
	}
	contentType, _, err := mime.ParseMediaType(part.Header.Get("Content-Type"))
	if err != nil {
		return nil, domain.ErrValidation
	}
	input := ports.Document{MIMEType: contentType, Body: part}

	value, err := a.Service.ParseTravelVoucher(ctx, sub(ctx), domain.ID(req.TripId), input)
	if err != nil {
		return nil, err
	}
	return gen.ParseTravelVoucher200JSONResponse(voucherDraftModel(value)), nil
}

func (a *API) PresignMediaUpload(ctx context.Context, req gen.PresignMediaUploadRequestObject) (gen.PresignMediaUploadResponseObject, error) {
	value, err := a.Service.PresignMediaUpload(ctx, sub(ctx), domain.ID(req.TripId), mediaUploadInput(*req.Body))
	if err != nil {
		return nil, err
	}
	var result gen.PresignUploadResponse
	if value.Upload != nil {
		generated := value.Upload
		headers := generated.Headers
		if headers == nil {
			headers = map[string]string{}
		}
		upload := gen.PresignedUpload{MediaId: gen.ID(generated.MediaID), ObjectKey: generated.ObjectKey,
			UploadUrl: generated.URL, Headers: headers, ExpiresAt: generated.ExpiresAt}
		if poster := generated.Poster; poster != nil {
			upload.PosterUpload = &gen.PosterUpload{ObjectKey: poster.ObjectKey, UploadUrl: poster.URL, Headers: poster.Headers, ExpiresAt: poster.ExpiresAt}
		}
		err = result.FromPresignUploadResponse0(gen.PresignUploadResponse0{Upload: upload})
	} else if value.Media != nil {
		err = result.FromPresignUploadResponse1(gen.PresignUploadResponse1{Media: mediaItemModel(*value.Media)})
	} else {
		err = domain.ErrProviderUnavailable
	}
	if err != nil {
		return nil, err
	}
	return gen.PresignMediaUpload200JSONResponse(result), nil
}

func (a *API) GetHealth(context.Context, gen.GetHealthRequestObject) (gen.GetHealthResponseObject, error) {
	return gen.GetHealth200TextResponse("ok\n"), nil
}

func (a *API) GetReadiness(ctx context.Context, _ gen.GetReadinessRequestObject) (gen.GetReadinessResponseObject, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if err := a.Ready(ctx); err != nil {
		return nil, domain.ErrProviderUnavailable
	}
	return gen.GetReadiness200TextResponse("ok\n"), nil
}

func (a *API) GetMetrics(context.Context, gen.GetMetricsRequestObject) (gen.GetMetricsResponseObject, error) {
	return nil, domain.ErrNotFound
}
