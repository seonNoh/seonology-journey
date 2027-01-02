package http

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/share"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// 로그인 없이 받는 경로이다. 토큰을 변수로 두어 요청 로그와 지표에 토큰이 남지 않는다.
const (
	publicSharePattern    = "GET /api/v1/public/shares/{token}"
	publicDownloadPattern = "GET /api/v1/public/downloads/{token}"
)

// PublicRoutes는 로그인 없이 받는 공유 화면과 zip이다. API와 달리 RequireJourneyAdmin 밖에 등록한다.
type PublicRoutes struct {
	Shares share.PublicUseCases
	Limits *PublicLimiter
	Log    *slog.Logger // nil이면 slog.Default()
}

// Register는 두 경로만 정확한 패턴으로 등록한다. 나머지 /api/v1/ 경로는 그대로 로그인을 거친다.
func (p PublicRoutes) Register(mux *http.ServeMux) {
	mux.Handle(publicSharePattern, publicHeaders(http.HandlerFunc(p.share)))
	mux.Handle(publicDownloadPattern, publicHeaders(http.HandlerFunc(p.download)))
}

// publicHeaders는 오류를 포함한 모든 응답에 헤더를 붙인다.
func publicHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "private, no-store")
		next.ServeHTTP(w, r)
	})
}

func (p PublicRoutes) log() *slog.Logger {
	if p.Log == nil {
		return slog.Default()
	}
	return p.Log
}

// fail은 없는 토큰을 세고 오류를 보낸다. 토큰은 로그에 남기지 않는다.
func (p PublicRoutes) fail(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, domain.ErrNotFound) {
		p.Limits.Miss(r)
	}
	if status, _, _ := errorResponse(err); status >= http.StatusInternalServerError && r.Context().Err() == nil {
		p.log().Error("public request failed", "route", r.Pattern, "error", err)
	}
	WriteError(w, r, err)
}

func tooManyRequests(w http.ResponseWriter, r *http.Request, perMinute int) {
	w.Header().Set("Retry-After", strconv.Itoa(60/perMinute))
	WriteError(w, r, domain.ErrRateLimited)
}

func (p PublicRoutes) share(w http.ResponseWriter, r *http.Request) {
	if !p.Limits.AllowView(r) {
		tooManyRequests(w, r, publicMissesPerMinute)
		return
	}
	page, err := pageQuery(r)
	if err != nil {
		p.fail(w, r, err)
		return
	}
	value, err := p.Shares.View(r.Context(), r.PathValue("token"), page)
	if err != nil {
		p.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(publicShareModel(value))
}

func pageQuery(r *http.Request) (ports.PageRequest, error) {
	var page ports.PageRequest
	query := r.URL.Query()
	if query.Has("cursor") {
		cursor := query.Get("cursor")
		page.Cursor = &cursor
	}
	if query.Has("limit") {
		limit, err := strconv.Atoi(query.Get("limit"))
		if err != nil {
			return page, domain.ErrValidation
		}
		page.Limit = &limit
	}
	return page, nil
}

func publicShareModel(value share.PublicShare) gen.PublicShare {
	return gen.PublicShare{Kind: gen.PublicShareKind(value.Kind), Title: value.Title, NextCursor: nullableValue(value.NextCursor),
		Items: mapItems(value.Items, func(item share.PublicItem) gen.PublicShareItem {
			return gen.PublicShareItem{Id: gen.ID(item.ID), Kind: gen.PublicShareItemKind(item.Kind), ThumbUrl: item.ThumbURL, ViewUrl: item.ViewURL,
				OriginalUrl: nullableValue(item.OriginalURL), WidthPx: nullableValue(mapPointer(item.WidthPx, toInt32)),
				HeightPx: nullableValue(mapPointer(item.HeightPx, toInt32)), TakenOn: nullableValue(mapPointer(item.TakenOn, dateModel))}
		}),
		Days: mapItems(value.Days, func(day share.PublicDay) gen.PublicShareDay {
			return gen.PublicShareDay{Date: dateModel(day.Date), Title: nullableValue(day.Title), Cards: nonNil(day.Cards)}
		})}
}

func toInt32(value int) int32 { return int32(value) }

func (a *API) ListShareLinks(ctx context.Context, req gen.ListShareLinksRequestObject) (gen.ListShareLinksResponseObject, error) {
	if a.Shares == nil { // 서비스를 연결하기 전
		return nil, errNotImplemented
	}
	page, err := a.Shares.ListLinks(ctx, sub(ctx), ports.PageRequest{Cursor: req.Params.Cursor, Limit: req.Params.Limit})
	if err != nil {
		return nil, err
	}
	return gen.ListShareLinks200JSONResponse{Items: mapItems(page.Items, shareLinkModel), NextCursor: nullableValue(page.NextCursor)}, nil
}

// CreateShareLink의 응답에는 토큰이 있으므로 idempotency_keys에 저장하지 않는다. 같은 키로 다시 오면 url을 뺀 현재 상태를 보낸다.
func (a *API) CreateShareLink(ctx context.Context, req gen.CreateShareLinkRequestObject) (gen.CreateShareLinkResponseObject, error) {
	if a.Shares == nil { // 서비스를 연결하기 전
		return nil, errNotImplemented
	}
	body := *req.Body
	input := share.LinkInput{ID: domain.ID(body.Id), Kind: share.Kind(body.Kind), TripID: (*domain.ID)(body.TripId), AlbumID: (*domain.ID)(body.AlbumId),
		Title: body.Title, IncludePlan: isTrue(body.IncludePlan), AllowOriginal: isTrue(body.AllowOriginal),
		ExpiresInDays: mapPointer(body.ExpiresInDays, func(days int32) int { return int(days) })}
	model, err := saveOnce(ctx, a, http.StatusCreated, func(ctx context.Context) (share.Link, error) {
		return a.Shares.CreateLink(ctx, sub(ctx), input)
	}, shareLinkModel, kit.SkipStoreResponse(func(ctx context.Context) (gen.ShareLink, error) {
		link, err := a.Shares.GetLink(ctx, sub(ctx), input.ID)
		return shareLinkModel(link), err
	}))
	if err != nil {
		return nil, err
	}
	return gen.CreateShareLink201JSONResponse(model), nil
}

func (a *API) RevokeShareLink(ctx context.Context, req gen.RevokeShareLinkRequestObject) (gen.RevokeShareLinkResponseObject, error) {
	if a.Shares == nil { // 서비스를 연결하기 전
		return nil, errNotImplemented
	}
	if err := runOnce(ctx, a, func(ctx context.Context) error {
		return a.Shares.RevokeLink(ctx, sub(ctx), domain.ID(req.Id))
	}); err != nil {
		return nil, err
	}
	return gen.RevokeShareLink204Response{}, nil
}

func shareLinkModel(link share.Link) gen.ShareLink {
	model := gen.ShareLink{Id: gen.ID(link.ID), Kind: gen.ShareLinkKind(link.Kind), Title: link.Title, IncludePlan: link.IncludePlan,
		AllowOriginal: link.AllowOriginal, CreatedAt: link.CreatedAt, ExpiresAt: link.ExpiresAt, ViewCount: int32(link.ViewCount),
		TripId: nullableValue((*gen.ID)(link.TripID)), AlbumId: nullableValue((*gen.ID)(link.AlbumID)), RevokedAt: nullableValue(link.RevokedAt)}
	if link.URL != nil { // 없으면 필드를 뺀다.
		model.Url = nullableValue(link.URL)
	}
	return model
}
