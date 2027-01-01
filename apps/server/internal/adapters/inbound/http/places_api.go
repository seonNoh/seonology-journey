package http

import (
	"context"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
)

// 장소, 방문, 추천 요청이다. Places에는 *places.Service를 그대로 넣어야 대표 사진의 주소를 채운다.

func (a *API) ListPlaces(ctx context.Context, req gen.ListPlacesRequestObject) (gen.ListPlacesResponseObject, error) {
	return HandleListPlaces(ctx, a.Places, req)
}

func (a *API) CreatePlace(ctx context.Context, req gen.CreatePlaceRequestObject) (gen.CreatePlaceResponseObject, error) {
	return HandleCreatePlace(ctx, a, a.Places, req)
}

func (a *API) GetPlace(ctx context.Context, req gen.GetPlaceRequestObject) (gen.GetPlaceResponseObject, error) {
	return HandleGetPlace(ctx, a.Places, req)
}

func (a *API) PatchPlace(ctx context.Context, req gen.PatchPlaceRequestObject) (gen.PatchPlaceResponseObject, error) {
	return HandlePatchPlace(ctx, a, a.Places, req)
}

func (a *API) ResolvePlaces(ctx context.Context, req gen.ResolvePlacesRequestObject) (gen.ResolvePlacesResponseObject, error) {
	return HandleResolvePlaces(ctx, a.Places, req)
}

func (a *API) ListVisits(ctx context.Context, req gen.ListVisitsRequestObject) (gen.ListVisitsResponseObject, error) {
	return HandleListVisits(ctx, a.Places, req)
}

func (a *API) CreateVisit(ctx context.Context, req gen.CreateVisitRequestObject) (gen.CreateVisitResponseObject, error) {
	return HandleCreateVisit(ctx, a, a.Places, req)
}

func (a *API) ImportVisits(ctx context.Context, req gen.ImportVisitsRequestObject) (gen.ImportVisitsResponseObject, error) {
	return HandleImportVisits(ctx, a, a.Batches, req)
}

func (a *API) UploadLocations(ctx context.Context, req gen.UploadLocationsRequestObject) (gen.UploadLocationsResponseObject, error) {
	return HandleUploadLocations(ctx, a, a.Batches, req)
}

func (a *API) PatchVisit(ctx context.Context, req gen.PatchVisitRequestObject) (gen.PatchVisitResponseObject, error) {
	return HandlePatchVisit(ctx, a, a.Places, req)
}

func (a *API) DeleteVisit(ctx context.Context, req gen.DeleteVisitRequestObject) (gen.DeleteVisitResponseObject, error) {
	return HandleDeleteVisit(ctx, a, a.Places, req)
}

func (a *API) RateVisit(ctx context.Context, req gen.RateVisitRequestObject) (gen.RateVisitResponseObject, error) {
	return HandleRateVisit(ctx, a, a.Places, req)
}

func (a *API) AddVisitDish(ctx context.Context, req gen.AddVisitDishRequestObject) (gen.AddVisitDishResponseObject, error) {
	return HandleAddVisitDish(ctx, a, a.Places, req)
}

func (a *API) PatchVisitDish(ctx context.Context, req gen.PatchVisitDishRequestObject) (gen.PatchVisitDishResponseObject, error) {
	return HandlePatchVisitDish(ctx, a, a.Places, req)
}

func (a *API) DeleteVisitDish(ctx context.Context, req gen.DeleteVisitDishRequestObject) (gen.DeleteVisitDishResponseObject, error) {
	return HandleDeleteVisitDish(ctx, a, a.Places, req)
}

func (a *API) ListWishes(ctx context.Context, req gen.ListWishesRequestObject) (gen.ListWishesResponseObject, error) {
	return HandleListWishes(ctx, a.Places, req)
}

func (a *API) CreateWish(ctx context.Context, req gen.CreateWishRequestObject) (gen.CreateWishResponseObject, error) {
	return HandleCreateWish(ctx, a, a.Places, req)
}

func (a *API) PatchWish(ctx context.Context, req gen.PatchWishRequestObject) (gen.PatchWishResponseObject, error) {
	return HandlePatchWish(ctx, a, a.Places, req)
}

func (a *API) DeleteWish(ctx context.Context, req gen.DeleteWishRequestObject) (gen.DeleteWishResponseObject, error) {
	return HandleDeleteWish(ctx, a, a.Places, req)
}

func (a *API) ListPrivateZones(ctx context.Context, req gen.ListPrivateZonesRequestObject) (gen.ListPrivateZonesResponseObject, error) {
	return HandleListPrivateZones(ctx, a.Places, req)
}

func (a *API) CreatePrivateZone(ctx context.Context, req gen.CreatePrivateZoneRequestObject) (gen.CreatePrivateZoneResponseObject, error) {
	return HandleCreatePrivateZone(ctx, a, a.Places, req)
}

func (a *API) DeletePrivateZone(ctx context.Context, req gen.DeletePrivateZoneRequestObject) (gen.DeletePrivateZoneResponseObject, error) {
	return HandleDeletePrivateZone(ctx, a, a.Places, req)
}

func (a *API) DiscoverNearby(ctx context.Context, req gen.DiscoverNearbyRequestObject) (gen.DiscoverNearbyResponseObject, error) {
	return HandleDiscoverNearby(ctx, a.Discover, req)
}

func (a *API) GetWeekendPlan(ctx context.Context, req gen.GetWeekendPlanRequestObject) (gen.GetWeekendPlanResponseObject, error) {
	return HandleGetWeekendPlan(ctx, a.Discover, req)
}

func (a *API) ListRevisits(ctx context.Context, req gen.ListRevisitsRequestObject) (gen.ListRevisitsResponseObject, error) {
	return HandleListRevisits(ctx, a.Discover, req)
}

func (a *API) DismissRecommendation(ctx context.Context, req gen.DismissRecommendationRequestObject) (gen.DismissRecommendationResponseObject, error) {
	return HandleDismissRecommendation(ctx, a.Discover, req)
}

func (a *API) PlanGeofences(ctx context.Context, req gen.PlanGeofencesRequestObject) (gen.PlanGeofencesResponseObject, error) {
	return HandlePlanGeofences(ctx, a.Discover, req)
}

func (a *API) GetVisitedAreas(ctx context.Context, req gen.GetVisitedAreasRequestObject) (gen.GetVisitedAreasResponseObject, error) {
	return HandleGetVisitedAreas(ctx, a.Discover, req)
}
