package application

import (
	"context"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type HighlightRepository interface {
	ListHighlights(context.Context, domain.ID) ([]domain.ID, error)
	ReplaceHighlights(context.Context, domain.ID, []domain.ID) error
}

func (s *Service) ListHighlights(ctx context.Context, trip domain.ID) ([]ports.MediaView, error) {
	if _, err := s.Trips.Get(ctx, trip); err != nil {
		return nil, err
	}
	ids, err := s.Highlights.ListHighlights(ctx, trip)
	if err != nil {
		return nil, err
	}
	items := make([]ports.MediaView, 0, len(ids))
	for _, id := range ids {
		item, err := s.Media.Get(ctx, id)
		if err != nil {
			return nil, err
		}
		view, err := s.mediaView(ctx, item)
		if err != nil {
			return nil, err
		}
		items = append(items, view)
	}
	return items, nil
}
