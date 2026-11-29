package push

import (
	"context"
	"errors"

	shared "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

var ErrNotConfigured = shared.ErrNotConfigured

type TripEventBroadcaster interface {
	BroadcastTripEvent(context.Context, domain.ID, domain.TripEvent) error
}

func broadcast(ctx context.Context, b TripEventBroadcaster, id domain.ID, event domain.TripEvent) error {
	if b == nil {
		return shared.ErrUnavailable
	}
	return b.BroadcastTripEvent(ctx, id, event)
}

func sendAll[T any](ctx context.Context, targets []T, send func(context.Context, T) error) error {
	var failures []error
	for _, target := range targets {
		if err := ctx.Err(); err != nil {
			return errors.Join(errors.Join(failures...), err)
		}
		if err := send(ctx, target); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}
