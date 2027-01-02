package http

import (
	"context"
	"net/http"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// albumReader는 같은 키의 요청이 다시 왔을 때 현재 앨범을 읽는다. 표지의 서명 주소는 만료되므로 첫 응답을 저장하지 않는다.
type albumReader interface {
	GetAlbum(ctx context.Context, userSub string, id domain.ID) (media.Album, error)
}

var _ albumReader = (*media.Library)(nil)

func (a *API) albums() (media.AlbumUseCases, error) {
	if a.Albums == nil {
		return nil, errNotImplemented
	}
	return a.Albums, nil
}

func (a *API) ListAlbums(ctx context.Context, req gen.ListAlbumsRequestObject) (gen.ListAlbumsResponseObject, error) {
	albums, err := a.albums()
	if err != nil {
		return nil, err
	}
	page, err := albums.ListAlbums(ctx, sub(ctx), (*domain.ID)(req.Params.Trip), pageRequest(req.Params.Cursor, req.Params.Limit))
	if err != nil {
		return nil, err
	}
	return gen.ListAlbums200JSONResponse{Items: mapItems(page.Items, albumModel), NextCursor: nullableValue(page.NextCursor)}, nil
}

func (a *API) saveAlbum(ctx context.Context, status int, id domain.ID, save func(context.Context, media.AlbumUseCases) (media.Album, error)) (gen.Album, error) {
	albums, err := a.albums()
	if err != nil {
		return gen.Album{}, err
	}
	var options []kit.Option[gen.Album]
	if reader, ok := albums.(albumReader); ok {
		options = append(options, kit.SkipStoreResponse(func(ctx context.Context) (gen.Album, error) {
			album, err := reader.GetAlbum(ctx, sub(ctx), id)
			if err != nil {
				return gen.Album{}, err
			}
			return albumModel(album), nil
		}))
	}
	return saveOnce(ctx, a, status, func(ctx context.Context) (media.Album, error) { return save(ctx, albums) }, albumModel, options...)
}

func (a *API) CreateAlbum(ctx context.Context, req gen.CreateAlbumRequestObject) (gen.CreateAlbumResponseObject, error) {
	input := media.AlbumInput{ID: idInput(req.Body.Id), Title: req.Body.Title, TripID: mapPatch(req.Body.TripId, idInput).Value,
		MediaIDs: mapItems(optionalSlice(req.Body.MediaIds), idInput)}
	model, err := a.saveAlbum(ctx, http.StatusCreated, input.ID, func(ctx context.Context, albums media.AlbumUseCases) (media.Album, error) {
		return albums.CreateAlbum(ctx, sub(ctx), input)
	})
	if err != nil {
		return nil, err
	}
	return gen.CreateAlbum201JSONResponse(model), nil
}

func (a *API) PatchAlbum(ctx context.Context, req gen.PatchAlbumRequestObject) (gen.PatchAlbumResponseObject, error) {
	id := domain.ID(req.Id)
	input := media.AlbumPatch{Version: int(req.Body.Version), Title: req.Body.Title, CoverMediaID: mapPatch(req.Body.CoverMediaId, idInput)}
	model, err := a.saveAlbum(ctx, http.StatusOK, id, func(ctx context.Context, albums media.AlbumUseCases) (media.Album, error) {
		return albums.PatchAlbum(ctx, sub(ctx), id, input)
	})
	if err != nil {
		return nil, err
	}
	return gen.PatchAlbum200JSONResponse(model), nil
}

func (a *API) UpdateAlbumItems(ctx context.Context, req gen.UpdateAlbumItemsRequestObject) (gen.UpdateAlbumItemsResponseObject, error) {
	id := domain.ID(req.Id)
	input := media.AlbumItems{Version: int(req.Body.Version), Add: mapItems(optionalSlice(req.Body.Add), idInput), Remove: mapItems(optionalSlice(req.Body.Remove), idInput)}
	if req.Body.Order != nil {
		input.Order = mapItems(*req.Body.Order, idInput)
	}
	model, err := a.saveAlbum(ctx, http.StatusOK, id, func(ctx context.Context, albums media.AlbumUseCases) (media.Album, error) {
		return albums.UpdateAlbumItems(ctx, sub(ctx), id, input)
	})
	if err != nil {
		return nil, err
	}
	return gen.UpdateAlbumItems200JSONResponse(model), nil
}

func (a *API) DeleteAlbum(ctx context.Context, req gen.DeleteAlbumRequestObject) (gen.DeleteAlbumResponseObject, error) {
	albums, err := a.albums()
	if err != nil {
		return nil, err
	}
	if err := runOnce(ctx, a, func(ctx context.Context) error { return albums.DeleteAlbum(ctx, sub(ctx), domain.ID(req.Id)) }); err != nil {
		return nil, err
	}
	return gen.DeleteAlbum204Response{}, nil
}
