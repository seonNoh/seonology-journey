package http

import (
	"context"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/discover"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// 추천과 근처 알림의 POST는 조회이므로 Idempotency-Key로 응답을 저장하지 않는다. 위치와 Google 자료가 남지 않게 한다.
// 추천 제외는 같은 요청을 되풀이해도 결과가 같다.

// HandleDiscoverNearby는 POST /api/v1/discover/nearby에 응답한다.
func HandleDiscoverNearby(ctx context.Context, service discover.UseCases, req gen.DiscoverNearbyRequestObject) (gen.DiscoverNearbyResponseObject, error) {
	result, err := service.Nearby(ctx, sub(ctx), nearbyInput(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.DiscoverNearby200JSONResponse(nearbyModel(result)), nil
}

// HandleGetWeekendPlan은 GET /api/v1/discover/weekend에 응답한다.
func HandleGetWeekendPlan(ctx context.Context, service discover.UseCases, req gen.GetWeekendPlanRequestObject) (gen.GetWeekendPlanResponseObject, error) {
	nights := 0
	if req.Params.Nights != nil {
		nights = int(*req.Params.Nights)
	}
	plan, err := service.Weekend(ctx, sub(ctx), nights)
	if err != nil {
		return nil, err
	}
	return gen.GetWeekendPlan200JSONResponse(weekendModel(plan)), nil
}

// HandleListRevisits는 GET /api/v1/discover/revisit에 응답한다.
func HandleListRevisits(ctx context.Context, service discover.UseCases, req gen.ListRevisitsRequestObject) (gen.ListRevisitsResponseObject, error) {
	page, err := service.ListRevisits(ctx, sub(ctx), ports.PageRequest{Cursor: req.Params.Cursor, Limit: req.Params.Limit})
	if err != nil {
		return nil, err
	}
	return gen.ListRevisits200JSONResponse{Items: mapItems(page.Items, recommendationModel), NextCursor: nullableValue(page.NextCursor)}, nil
}

// HandleDismissRecommendation은 POST /api/v1/discover/recommendations/{id}/dismiss에 응답한다. id는 장소 번호이다.
func HandleDismissRecommendation(ctx context.Context, service discover.UseCases, req gen.DismissRecommendationRequestObject) (gen.DismissRecommendationResponseObject, error) {
	if err := service.Dismiss(ctx, sub(ctx), domain.ID(req.Id)); err != nil {
		return nil, err
	}
	return gen.DismissRecommendation204Response{}, nil
}

// HandlePlanGeofences는 POST /api/v1/discover/geofences에 응답한다.
func HandlePlanGeofences(ctx context.Context, service discover.UseCases, req gen.PlanGeofencesRequestObject) (gen.PlanGeofencesResponseObject, error) {
	plan, err := service.PlanGeofences(ctx, sub(ctx), discover.GeofenceInput{At: domain.Point(req.Body.Location), Limit: mapPointer(req.Body.Limit, intInput)})
	if err != nil {
		return nil, err
	}
	return gen.PlanGeofences200JSONResponse(geofencePlanModel(plan)), nil
}

// HandleGetVisitedAreas는 GET /api/v1/areas/visited에 응답한다.
func HandleGetVisitedAreas(ctx context.Context, service discover.UseCases, req gen.GetVisitedAreasRequestObject) (gen.GetVisitedAreasResponseObject, error) {
	areas, err := service.VisitedAreas(ctx, sub(ctx), domain.CountryCode(req.Params.Country))
	if err != nil {
		return nil, err
	}
	return gen.GetVisitedAreas200JSONResponse(visitedAreasModel(areas)), nil
}
