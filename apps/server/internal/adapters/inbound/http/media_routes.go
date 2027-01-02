package http

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

func mediaListQuery(q gen.ListMediaParams) ports.MediaListQuery {
	return ports.MediaListQuery{PageRequest: ports.PageRequest{Cursor: q.Cursor, Limit: q.Limit},
		TripID: (*domain.ID)(q.TripId), DayID: (*domain.ID)(q.DayId), CardID: (*domain.ID)(q.CardId), AlbumID: (*domain.ID)(q.AlbumId), VisitID: (*domain.ID)(q.VisitId),
		MediaType: (*domain.MediaType)(q.MediaType), Place: q.Place, AITag: q.AiTag, Scene: (*domain.Scene)(q.Scene), Query: q.Q,
		From: mapPointer(q.From, dateInput), To: mapPointer(q.To, dateInput),
		CollapseBursts: q.CollapseBursts, Favorite: q.Favorite, Deleted: q.Deleted, NeedsPlayback: q.NeedsPlayback}
}

func isTrue(value *bool) bool { return value != nil && *value }

var _ media.LibraryUseCases = (*media.Library)(nil)

// library는 연결하지 않은 서버에서 501을 반환하게 한다.
func (a *API) library() (media.LibraryUseCases, error) {
	if a.Library == nil {
		return nil, errNotImplemented
	}
	return a.Library, nil
}

func (a *API) ListMedia(ctx context.Context, req gen.ListMediaRequestObject) (gen.ListMediaResponseObject, error) {
	library, err := a.library()
	if err != nil {
		return nil, err
	}
	value, err := library.ListMedia(ctx, sub(ctx), mediaListQuery(req.Params))
	if err != nil {
		return nil, err
	}
	return gen.ListMedia200JSONResponse(gen.MediaItemPage{Items: mapItems(value.Items, mediaItemModel), NextCursor: nullableValue(value.NextCursor)}), nil
}

func (a *API) ListMediaDates(ctx context.Context, req gen.ListMediaDatesRequestObject) (gen.ListMediaDatesResponseObject, error) {
	library, err := a.library()
	if err != nil {
		return nil, err
	}
	q := req.Params
	dates, err := library.ListDates(ctx, sub(ctx), mediaListQuery(gen.ListMediaParams{TripId: q.TripId, DayId: q.DayId, CardId: q.CardId, AlbumId: q.AlbumId,
		VisitId: q.VisitId, MediaType: q.MediaType, Place: q.Place, AiTag: q.AiTag, Scene: q.Scene, CollapseBursts: q.CollapseBursts, Favorite: q.Favorite,
		From: q.From, To: q.To, Deleted: q.Deleted, NeedsPlayback: q.NeedsPlayback}))
	if err != nil {
		return nil, err
	}
	return gen.ListMediaDates200JSONResponse{NextCursor: nullableValue[string](nil), Items: mapItems(dates, func(value media.DateCount) gen.MediaDateCount {
		return gen.MediaDateCount{Date: dateModel(value.Date), Count: int32Model(value.Count)}
	})}, nil
}

func (a *API) GetMedia(ctx context.Context, req gen.GetMediaRequestObject) (gen.GetMediaResponseObject, error) {
	library, err := a.library()
	if err != nil {
		return nil, err
	}
	value, err := library.GetMedia(ctx, sub(ctx), domain.ID(req.MediaId))
	if err != nil {
		return nil, err
	}
	return gen.GetMedia200JSONResponse(mediaDetailModel(value)), nil
}

func (a *API) DeleteMedia(ctx context.Context, req gen.DeleteMediaRequestObject) (gen.DeleteMediaResponseObject, error) {
	library, err := a.library()
	if err != nil {
		return nil, err
	}
	if err := runOnce(ctx, a, func(ctx context.Context) error { return library.TrashMedia(ctx, sub(ctx), domain.ID(req.MediaId)) }); err != nil {
		return nil, err
	}
	return gen.DeleteMedia204Response{}, nil
}

func (a *API) BatchMedia(ctx context.Context, req gen.BatchMediaRequestObject) (gen.BatchMediaResponseObject, error) {
	library, err := a.library()
	if err != nil {
		return nil, err
	}
	input, err := mediaBatchInput(*req.Body)
	if err != nil {
		return nil, err
	}
	model, err := saveOnce(ctx, a, http.StatusOK, func(ctx context.Context) (media.BatchResult, error) {
		return library.BatchMedia(ctx, sub(ctx), input)
	}, mediaBatchResultModel)
	if err != nil {
		return nil, err
	}
	return gen.BatchMedia200JSONResponse(model), nil
}

// mediaBatchInput은 여행과 방문을 빠뜨린 요청이 연결을 끊지 않도록 거절한다. 끊으려면 null을 보낸다.
func mediaBatchInput(body gen.MediaBatchRequest) (media.BatchInput, error) {
	trip, visit := mapPatch(body.TripId, idInput), mapPatch(body.VisitId, idInput)
	input := media.BatchInput{Action: media.BatchAction(body.Action), TripID: trip.Value, VisitID: visit.Value,
		Items: mapItems(body.Items, func(item gen.VersionedId) media.VersionedID {
			return media.VersionedID{ID: idInput(item.Id), Version: int(item.Version)}
		})}
	if input.Action == media.BatchSetTrip && !trip.Set || input.Action == media.BatchSetVisit && !visit.Set {
		return input, fmt.Errorf("%w: 연결할 대상", domain.ErrValidation)
	}
	return input, nil
}

func mediaBatchResultModel(value media.BatchResult) gen.BatchResult {
	return gen.BatchResult{
		Conflicts: mapItems(value.Conflicts, func(item media.BatchConflict) gen.BatchConflict {
			reason := gen.BatchConflictConflictReason(item.Reason)
			return gen.BatchConflict{Id: idModel(item.ID), Version: int32Model(item.Version), ConflictReason: &reason}
		}),
		Missing:   mapItems(value.Missing, idModel),
		Succeeded: mapItems(value.Succeeded, idModel),
	}
}

func (a *API) ListMediaClusters(ctx context.Context, req gen.ListMediaClustersRequestObject) (gen.ListMediaClustersResponseObject, error) {
	library, err := a.library()
	if err != nil {
		return nil, err
	}
	query := media.ClusterQuery{Zoom: int(req.Params.Zoom), TripID: (*domain.ID)(req.Params.Trip),
		From: mapPointer(req.Params.From, dateInput), To: mapPointer(req.Params.To, dateInput)}
	if query.West, query.South, query.East, query.North, err = bboxInput(req.Params.Bbox); err != nil {
		return nil, err
	}
	clusters, err := library.ListClusters(ctx, sub(ctx), query)
	if err != nil {
		return nil, err
	}
	return gen.ListMediaClusters200JSONResponse{NextCursor: nullableValue[string](nil), Items: mapItems(clusters, func(value media.Cluster) gen.MediaCluster {
		return gen.MediaCluster{Count: int32Model(value.Count), Geom: gen.Coordinates(value.Center), MediaId: idModel(value.MediaID), ThumbUrl: value.ThumbURL}
	})}, nil
}

// bboxInput은 west,south,east,north를 읽는다.
func bboxInput(value string) (west, south, east, north float64, err error) {
	parts := strings.Split(value, ",")
	edges := []*float64{&west, &south, &east, &north}
	if len(parts) != len(edges) {
		return 0, 0, 0, 0, fmt.Errorf("%w: 지도 범위", domain.ErrValidation)
	}
	for i, part := range parts {
		if *edges[i], err = strconv.ParseFloat(strings.TrimSpace(part), 64); err != nil {
			return 0, 0, 0, 0, fmt.Errorf("%w: 지도 범위", domain.ErrValidation)
		}
	}
	return west, south, east, north, nil
}

func (a *API) ListCleanupGroups(ctx context.Context, req gen.ListCleanupGroupsRequestObject) (gen.ListCleanupGroupsResponseObject, error) {
	library, err := a.library()
	if err != nil {
		return nil, err
	}
	page, err := library.ListCleanup(ctx, sub(ctx), (*domain.ID)(req.Params.Trip), pageRequest(req.Params.Cursor, req.Params.Limit))
	if err != nil {
		return nil, err
	}
	return gen.ListCleanupGroups200JSONResponse{NextCursor: nullableValue(page.NextCursor), Items: mapItems(page.Items, func(value media.CleanupGroup) gen.CleanupGroup {
		return gen.CleanupGroup{Kind: gen.CleanupGroupKind(value.Kind), ByteSize: value.ByteSize, Items: mapItems(value.Items, mediaItemModel),
			MediaIds: mapItems(value.Items, func(view ports.MediaView) gen.ID { return idModel(view.Value.ID) }), KeepIds: mapItems(value.KeepIDs, idModel)}
	})}, nil
}

func (a *API) PatchMedia(ctx context.Context, req gen.PatchMediaRequestObject) (gen.PatchMediaResponseObject, error) {

	model, err := saveOnce(ctx, a, http.StatusOK, func(ctx context.Context) (ports.MediaView, error) {
		return a.Service.PatchMedia(ctx, sub(ctx), domain.ID(req.MediaId), mediaPatchInput(*req.Body))
	}, mediaItemModel, kit.SkipStoreResponse(func(ctx context.Context) (gen.MediaItem, error) {
		value, err := a.Service.GetMedia(ctx, sub(ctx), domain.ID(req.MediaId))
		if err != nil {
			return gen.MediaItem{}, err
		}
		return mediaItemModel(value), nil
	}))
	if err != nil {
		return nil, err
	}
	// 저장한 뒤의 상세에는 파생 파일과 처리 상태가 있다. 읽지 못해도 저장은 끝났으므로 앞의 결과를 보낸다.
	if a.Library != nil {
		if detail, err := a.Library.GetMedia(ctx, sub(ctx), domain.ID(req.MediaId)); err == nil {
			model = mediaItemModel(detail.MediaView)
		}
	}
	return gen.PatchMedia200JSONResponse(model), nil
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
