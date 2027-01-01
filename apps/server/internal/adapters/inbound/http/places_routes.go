package http

import (
	"context"
	"net/http"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// 요청마다 API의 메서드가 부를 함수이다. 저장 요청은 멱등 키를 쓰므로 a를 함께 받는다.

func HandleListPlaces(ctx context.Context, service places.UseCases, req gen.ListPlacesRequestObject) (gen.ListPlacesResponseObject, error) {
	query, err := placeQueryInput(req.Params)
	if err != nil {
		return nil, err
	}
	page, err := service.ListPlaces(ctx, sub(ctx), query)
	if err != nil {
		return nil, err
	}
	return gen.ListPlaces200JSONResponse{Items: mapItems(page.Items, savedPlaceModel), NextCursor: nullableValue(page.NextCursor)}, nil
}

func HandleCreatePlace(ctx context.Context, a *API, service places.UseCases, req gen.CreatePlaceRequestObject) (gen.CreatePlaceResponseObject, error) {
	model, err := saveOnce(ctx, a, http.StatusCreated, func(ctx context.Context) (places.SavedPlace, error) {
		return service.CreatePlace(ctx, sub(ctx), placeInput(*req.Body))
	}, unsignedPlaceModel)
	if err != nil {
		return nil, err
	}
	return gen.CreatePlace201JSONResponse(signPlace(ctx, service, model)), nil
}

func HandleGetPlace(ctx context.Context, service places.UseCases, req gen.GetPlaceRequestObject) (gen.GetPlaceResponseObject, error) {
	value, err := service.GetPlace(ctx, sub(ctx), domain.ID(req.Id))
	if err != nil {
		return nil, err
	}
	return gen.GetPlace200JSONResponse(placeDetailModel(value)), nil
}

func HandlePatchPlace(ctx context.Context, a *API, service places.UseCases, req gen.PatchPlaceRequestObject) (gen.PatchPlaceResponseObject, error) {
	input, err := placePatchInput(*req.Body)
	if err != nil {
		return nil, err
	}
	model, err := saveOnce(ctx, a, http.StatusOK, func(ctx context.Context) (places.SavedPlace, error) {
		return service.PatchPlace(ctx, sub(ctx), domain.ID(req.Id), input)
	}, unsignedPlaceModel)
	if err != nil {
		return nil, err
	}
	return gen.PatchPlace200JSONResponse(signPlace(ctx, service, model)), nil
}

// signPlace는 저장한 응답에 대표 사진의 주소를 넣는다. 멱등 키와 함께 저장한 주소는 다시 보낼 때 만료되어 있을 수 있다.
// 사진 주소는 선택 값이므로 읽지 못하면 비워 둔다.
func signPlace(ctx context.Context, service places.UseCases, model gen.SavedPlace) gen.SavedPlace {
	lookup, ok := service.(places.Lookup)
	if !ok {
		return model
	}
	id := idInput(model.Id)
	found, err := lookup.PlacesByID(ctx, sub(ctx), []domain.ID{id})
	if err == nil {
		model.CoverUrl = nullableValue(found[id].CoverURL)
	}
	return model
}

// HandleResolvePlaces는 외부 서비스를 부르고 Google의 결과를 담으므로 멱등 키로 응답을 저장하지 않는다.
func HandleResolvePlaces(ctx context.Context, service places.UseCases, req gen.ResolvePlacesRequestObject) (gen.ResolvePlacesResponseObject, error) {
	found, err := service.ResolvePlaces(ctx, sub(ctx), resolveInput(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.ResolvePlaces200JSONResponse{Items: mapItems(found, placeCandidateModel), NextCursor: nullableValue[string](nil)}, nil
}

func HandleListVisits(ctx context.Context, service places.UseCases, req gen.ListVisitsRequestObject) (gen.ListVisitsResponseObject, error) {
	page, err := service.ListVisits(ctx, sub(ctx), visitQueryInput(req.Params))
	if err != nil {
		return nil, err
	}
	return gen.ListVisits200JSONResponse{Items: mapItems(page.Items, visitModel), NextCursor: nullableValue(page.NextCursor)}, nil
}

// HandleCreateVisit은 기존 방문에 합쳤을 때도 201이다. openapi.yaml의 성공 응답은 하나이다.
func HandleCreateVisit(ctx context.Context, a *API, service places.UseCases, req gen.CreateVisitRequestObject) (gen.CreateVisitResponseObject, error) {
	model, err := saveOnce(ctx, a, http.StatusCreated, func(ctx context.Context) (places.Visit, error) {
		return service.CreateVisit(ctx, sub(ctx), placeVisitInput(*req.Body))
	}, visitModel)
	if err != nil {
		return nil, err
	}
	return gen.CreateVisit201JSONResponse(model), nil
}

func HandlePatchVisit(ctx context.Context, a *API, service places.UseCases, req gen.PatchVisitRequestObject) (gen.PatchVisitResponseObject, error) {
	model, err := saveOnce(ctx, a, http.StatusOK, func(ctx context.Context) (places.Visit, error) {
		return service.PatchVisit(ctx, sub(ctx), domain.ID(req.Id), visitPatchInput(*req.Body))
	}, visitModel)
	if err != nil {
		return nil, err
	}
	return gen.PatchVisit200JSONResponse(model), nil
}

func HandleDeleteVisit(ctx context.Context, a *API, service places.UseCases, req gen.DeleteVisitRequestObject) (gen.DeleteVisitResponseObject, error) {
	if err := runOnce(ctx, a, func(ctx context.Context) error {
		return service.DeleteVisit(ctx, sub(ctx), domain.ID(req.Id))
	}); err != nil {
		return nil, err
	}
	return gen.DeleteVisit204Response{}, nil
}

func HandleRateVisit(ctx context.Context, a *API, service places.UseCases, req gen.RateVisitRequestObject) (gen.RateVisitResponseObject, error) {
	rating := places.Rating{Stars: mapPatch(req.Body.Stars, intInput).Value, Again: mapPatch(req.Body.Again, intInput).Value,
		Comment: mapPatch(req.Body.Comment, identity[string]).Value}
	model, err := saveOnce(ctx, a, http.StatusOK, func(ctx context.Context) (places.Visit, error) {
		return service.RateVisit(ctx, sub(ctx), domain.ID(req.Id), rating)
	}, visitModel)
	if err != nil {
		return nil, err
	}
	return gen.RateVisit200JSONResponse(model), nil
}

func HandleAddVisitDish(ctx context.Context, a *API, service places.UseCases, req gen.AddVisitDishRequestObject) (gen.AddVisitDishResponseObject, error) {
	input, err := dishInput(*req.Body)
	if err != nil {
		return nil, err
	}
	model, err := saveOnce(ctx, a, http.StatusCreated, func(ctx context.Context) (places.Dish, error) {
		return service.AddDish(ctx, sub(ctx), domain.ID(req.Id), input)
	}, dishModel)
	if err != nil {
		return nil, err
	}
	return gen.AddVisitDish201JSONResponse(model), nil
}

func HandlePatchVisitDish(ctx context.Context, a *API, service places.UseCases, req gen.PatchVisitDishRequestObject) (gen.PatchVisitDishResponseObject, error) {
	model, err := saveOnce(ctx, a, http.StatusOK, func(ctx context.Context) (places.Dish, error) {
		return service.PatchDish(ctx, sub(ctx), domain.ID(req.Id), dishPatchInput(*req.Body))
	}, dishModel)
	if err != nil {
		return nil, err
	}
	return gen.PatchVisitDish200JSONResponse(model), nil
}

func HandleDeleteVisitDish(ctx context.Context, a *API, service places.UseCases, req gen.DeleteVisitDishRequestObject) (gen.DeleteVisitDishResponseObject, error) {
	if err := runOnce(ctx, a, func(ctx context.Context) error {
		return service.DeleteDish(ctx, sub(ctx), domain.ID(req.Id))
	}); err != nil {
		return nil, err
	}
	return gen.DeleteVisitDish204Response{}, nil
}

func HandleListWishes(ctx context.Context, service places.UseCases, req gen.ListWishesRequestObject) (gen.ListWishesResponseObject, error) {
	page, err := service.ListWishes(ctx, sub(ctx), places.WishQuery{PageRequest: pageRequest(req.Params.Cursor, req.Params.Limit),
		TripID: mapPointer(req.Params.Trip, idInput), Archived: req.Params.Archived != nil && *req.Params.Archived})
	if err != nil {
		return nil, err
	}
	return gen.ListWishes200JSONResponse{Items: mapItems(page.Items, wishModel), NextCursor: nullableValue(page.NextCursor)}, nil
}

func HandleCreateWish(ctx context.Context, a *API, service places.UseCases, req gen.CreateWishRequestObject) (gen.CreateWishResponseObject, error) {
	input := places.WishInput{ID: idInput(req.Body.Id), PlaceID: idInput(req.Body.PlaceId), TripID: mapPatch(req.Body.TripId, idInput).Value,
		Reason: mapPatch(req.Body.Reason, identity[string]).Value, SourceURL: mapPatch(req.Body.SourceUrl, identity[string]).Value, Tags: optionalSlice(req.Body.Tags)}
	model, err := saveOnce(ctx, a, http.StatusCreated, func(ctx context.Context) (places.Wish, error) {
		return service.CreateWish(ctx, sub(ctx), input)
	}, wishModel)
	if err != nil {
		return nil, err
	}
	return gen.CreateWish201JSONResponse(model), nil
}

func HandlePatchWish(ctx context.Context, a *API, service places.UseCases, req gen.PatchWishRequestObject) (gen.PatchWishResponseObject, error) {
	input := places.WishPatch{Version: int(req.Body.Version), TripID: mapPatch(req.Body.TripId, idInput), Liked: req.Body.Liked,
		Reason: mapPatch(req.Body.Reason, identity[string]), Tags: req.Body.Tags, NotifyNearby: req.Body.NotifyNearby, Archived: req.Body.Archived}
	model, err := saveOnce(ctx, a, http.StatusOK, func(ctx context.Context) (places.Wish, error) {
		return service.PatchWish(ctx, sub(ctx), domain.ID(req.Id), input)
	}, wishModel)
	if err != nil {
		return nil, err
	}
	return gen.PatchWish200JSONResponse(model), nil
}

func HandleDeleteWish(ctx context.Context, a *API, service places.UseCases, req gen.DeleteWishRequestObject) (gen.DeleteWishResponseObject, error) {
	if err := runOnce(ctx, a, func(ctx context.Context) error {
		return service.DeleteWish(ctx, sub(ctx), domain.ID(req.Id))
	}); err != nil {
		return nil, err
	}
	return gen.DeleteWish204Response{}, nil
}

func HandleListPrivateZones(ctx context.Context, service places.UseCases, _ gen.ListPrivateZonesRequestObject) (gen.ListPrivateZonesResponseObject, error) {
	zones, err := service.ListZones(ctx, sub(ctx))
	if err != nil {
		return nil, err
	}
	return gen.ListPrivateZones200JSONResponse{Items: mapItems(zones, zoneModel), NextCursor: nullableValue[string](nil)}, nil
}

func HandleCreatePrivateZone(ctx context.Context, a *API, service places.UseCases, req gen.CreatePrivateZoneRequestObject) (gen.CreatePrivateZoneResponseObject, error) {
	input := places.ZoneInput{ID: idInput(req.Body.Id), Label: req.Body.Label, Geom: domain.Point(req.Body.Geom), RadiusM: mapPointer(req.Body.RadiusM, intInput)}
	model, err := saveOnce(ctx, a, http.StatusCreated, func(ctx context.Context) (places.Zone, error) {
		return service.CreateZone(ctx, sub(ctx), input)
	}, zoneModel)
	if err != nil {
		return nil, err
	}
	return gen.CreatePrivateZone201JSONResponse(model), nil
}

func HandleDeletePrivateZone(ctx context.Context, a *API, service places.UseCases, req gen.DeletePrivateZoneRequestObject) (gen.DeletePrivateZoneResponseObject, error) {
	if err := runOnce(ctx, a, func(ctx context.Context) error {
		return service.DeleteZone(ctx, sub(ctx), domain.ID(req.Id))
	}); err != nil {
		return nil, err
	}
	return gen.DeletePrivateZone204Response{}, nil
}
