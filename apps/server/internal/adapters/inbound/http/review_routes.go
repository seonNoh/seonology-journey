package http

import (
	"context"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/receipts"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// ListReviewItems는 GET /api/v1/review이다. 사진 주소는 만료되므로 응답을 저장하지 않는다.
func (a *API) ListReviewItems(ctx context.Context, req gen.ListReviewItemsRequestObject) (gen.ListReviewItemsResponseObject, error) {
	page, err := a.Review.ListReview(ctx, sub(ctx), receipts.ReviewQuery{
		PageRequest: ports.PageRequest{Cursor: req.Params.Cursor, Limit: req.Params.Limit},
		Kind:        (*receipts.ReviewKind)(req.Params.Kind),
		Mine:        req.Params.Mine != nil && *req.Params.Mine,
	})
	if err != nil {
		return nil, err
	}
	counts := make(map[string]int, len(page.Counts))
	for kind, count := range page.Counts {
		counts[string(kind)] = count
	}
	return gen.ListReviewItems200JSONResponse{
		Items: mapItems(page.Items, reviewItemModel), Counts: counts, NextCursor: nullableValue(page.NextCursor),
	}, nil
}

func reviewItemModel(item receipts.ReviewItem) gen.ReviewItem {
	return gen.ReviewItem{
		Kind: gen.ReviewKind(item.Kind), Id: gen.ID(item.ID), Title: item.Title, Subtitle: nullableValue(item.Subtitle),
		Amount: nullableValue(mapPointer(item.Amount, func(value money.Money) gen.Money {
			return gen.Money{Minor: value.Minor, Currency: gen.CurrencyCode(value.Currency)}
		})),
		OccurredAt: nullableValue(item.OccurredAt), ImageUrl: nullableValue(item.ImageURL),
		CategoryIds: mapItems(item.CategoryIDs, func(id domain.ID) gen.ID { return gen.ID(id) }),
		ReviewerSub: nullableValue(item.ReviewerSub), Version: gen.Version(item.Version), CreatedAt: item.CreatedAt,
	}
}
