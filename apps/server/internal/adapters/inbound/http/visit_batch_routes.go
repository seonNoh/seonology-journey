package http

import (
	"context"
	"net/http"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

var _ places.BatchUseCases = (*places.Recorder)(nil)

// HandleImportVisits는 POST /api/v1/visits:batch에 응답한다.
func HandleImportVisits(ctx context.Context, a *API, service places.BatchUseCases, req gen.ImportVisitsRequestObject) (gen.ImportVisitsResponseObject, error) {
	if len(req.Body.Visits) > places.MaxBatch {
		return nil, domain.ErrValidation
	}
	visits := mapItems(req.Body.Visits, visitBatchInput)
	response, err := saveOnce(ctx, a, http.StatusOK, func(ctx context.Context) (places.BatchResult, error) {
		return service.ImportVisits(ctx, sub(ctx), visits)
	}, func(value places.BatchResult) gen.VisitBatchResult {
		return gen.VisitBatchResult{Created: int32(value.Created), Duplicates: int32(value.Duplicates), SkippedPrivate: int32(value.SkippedPrivate)}
	})
	if err != nil {
		return nil, err
	}
	return gen.ImportVisits200JSONResponse(response), nil
}

// HandleUploadLocations는 POST /api/v1/locations:batch에 응답한다.
func HandleUploadLocations(ctx context.Context, a *API, service places.BatchUseCases, req gen.UploadLocationsRequestObject) (gen.UploadLocationsResponseObject, error) {
	if len(req.Body.Points) > places.MaxBatch {
		return nil, domain.ErrValidation
	}
	points := mapItems(req.Body.Points, func(point gen.LocationPoint) places.LocationPoint {
		return places.LocationPoint{RecordedAt: point.RecordedAt, At: visitBatchPoint(point.Location),
			AccuracyM: mapPatch(point.AccuracyM, identity[float64]).Value, Source: places.PointSource(point.Source)}
	})
	if err := runOnce(ctx, a, func(ctx context.Context) error { return service.UploadLocations(ctx, sub(ctx), points) }); err != nil {
		return nil, err
	}
	return gen.UploadLocations204Response{}, nil
}

func visitBatchPoint(value gen.Coordinates) domain.Point {
	return domain.Point{Lat: value.Lat, Lng: value.Lng}
}

func visitBatchInput(body gen.VisitCreateRequest) places.VisitInput {
	return places.VisitInput{
		ID: domain.ID(body.Id), Source: places.VisitSource(body.Source), State: (*places.VisitState)(body.State),
		PlaceID: mapPatch(body.PlaceId, idInput).Value, GooglePlaceID: mapPatch(body.GooglePlaceId, identity[string]).Value, PlaceName: body.PlaceName,
		ArrivedAt: body.ArrivedAt, LeftAt: mapPatch(body.LeftAt, identity).Value, Timezone: body.Timezone,
		Geom: mapPatch(body.Geom, visitBatchPoint).Value, TripID: mapPatch(body.TripId, idInput).Value, CardID: mapPatch(body.CardId, idInput).Value,
		Confidence: mapPatch(body.Confidence, identity[float64]).Value, PhotoCount: mapPatch(body.PhotoCount, intInput).Value,
		Visitors: optionalSlice(body.Visitors), Note: mapPatch(body.Note, identity[string]).Value, DedupKey: mapPatch(body.DedupKey, identity[string]).Value,
	}
}
