package application

import (
	"context"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type JobFailures interface {
	ListFailed(context.Context, domain.ID, ports.PageRequest) (ports.Page[domain.OutboxJob], error)
	RetryFailed(context.Context, domain.ID, domain.ID, time.Time) error
}

func (s *Service) ListFailedJobs(ctx context.Context, trip domain.ID, page ports.PageRequest) (ports.Page[domain.OutboxJob], error) {
	if _, err := s.Trips.Get(ctx, trip); err != nil {
		return ports.Page[domain.OutboxJob]{}, err
	}
	return s.JobFailures.ListFailed(ctx, trip, page)
}

func (s *Service) RetryFailedJob(ctx context.Context, trip, job domain.ID) error {
	if _, err := s.Trips.Get(ctx, trip); err != nil {
		return err
	}
	return s.JobFailures.RetryFailed(ctx, trip, job, now())
}
