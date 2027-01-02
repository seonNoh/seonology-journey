package http

import (
	"context"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

func (a *API) ListTracks(ctx context.Context, req gen.ListTracksRequestObject) (gen.ListTracksResponseObject, error) {
	page, err := a.Tracks.ListTracks(ctx, sub(ctx), domain.ID(req.TripId), pageRequest(req.Params.Cursor, req.Params.Limit))
	if err != nil {
		return nil, err
	}
	return gen.ListTracks200JSONResponse{Items: mapItems(page.Items, trackModel), NextCursor: nullableValue(page.NextCursor)}, nil
}

func (a *API) UploadTracks(ctx context.Context, req gen.UploadTracksRequestObject) (gen.UploadTracksResponseObject, error) {
	tracks := mapItems(req.Body.Tracks, trackInput)
	if err := runOnce(ctx, a, func(ctx context.Context) error {
		return a.Tracks.UploadTracks(ctx, sub(ctx), domain.ID(req.TripId), tracks)
	}); err != nil {
		return nil, err
	}
	return gen.UploadTracks204Response{}, nil
}

func trackInput(body gen.TrackInput) media.TrackInput {
	return media.TrackInput{ID: idInput(body.Id), Mode: string(body.Mode), StartedAt: body.StartedAt, EndedAt: body.EndedAt,
		Polyline: body.Polyline, DistanceM: intInput(body.DistanceM)}
}
