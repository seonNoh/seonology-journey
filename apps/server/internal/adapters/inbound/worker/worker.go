package worker

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type Handler func(context.Context, domain.OutboxJob) error

type Worker struct {
	Outbox   ports.OutboxRepository
	Handlers map[string]Handler
	Log      *slog.Logger
	Defer    func(context.Context, domain.OutboxJob, time.Time) error
}

func (w Worker) Run(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		w.poll(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (w Worker) poll(ctx context.Context) {
	jobs, err := w.Outbox.Claim(ctx, time.Now().UTC(), 10)
	if err != nil {
		if ctx.Err() == nil {
			w.Log.Error("outbox claim failed")
		}
		return
	}
	var group sync.WaitGroup
	for _, job := range jobs {
		group.Go(func() { w.process(ctx, job) })
	}
	group.Wait()
}

func (w Worker) process(ctx context.Context, job domain.OutboxJob) {
	handle := w.Handlers[job.JobType]
	err := domain.ErrProviderUnavailable
	if handle != nil {
		request, cancel := context.WithTimeout(ctx, 60*time.Second)
		err = handle(request, job)
		cancel()
	}
	now := time.Now().UTC()
	job.UpdatedAt = now
	if errors.Is(err, domain.ErrJobPending) && w.Defer != nil {
		save, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := w.Defer(save, job, now.Add(10*time.Second)); err != nil {
			w.Log.Error("outbox deferral failed", "job_id", job.ID.String())
		}
		return
	}
	if err != nil {
		markFailure(&job, now, errorCode(err))
		w.Log.Warn("outbox job failed", "job_type", job.JobType, "job_id", job.ID.String(), "attempt", job.Attempts, "status", job.Status, "code", *job.LastError)
	} else {
		job.Status = domain.OutboxDone
		job.LastError = nil
	}
	save, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := w.Outbox.Update(save, job); err != nil {
		w.Log.Error("outbox update failed", "job_id", job.ID.String())
	}
}

var retryDelays = []time.Duration{10 * time.Second, time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour}

func markFailure(job *domain.OutboxJob, now time.Time, code string) {
	job.LastError = &code
	if job.Attempts >= job.MaxAttempts {
		job.Status = domain.OutboxDead
		return
	}
	job.Status = domain.OutboxQueued
	job.NextRunAt = now.Add(retryDelays[max(0, min(job.Attempts-1, len(retryDelays)-1))])
}

func errorCode(err error) string {
	switch {
	case errors.Is(err, domain.ErrProviderUnavailable):
		return "PROVIDER_UNAVAILABLE"
	case errors.Is(err, domain.ErrRateLimited):
		return "RATE_LIMITED"
	case errors.Is(err, context.DeadlineExceeded):
		return "DEADLINE_EXCEEDED"
	case errors.Is(err, domain.ErrValidation):
		return "VALIDATION_FAILED"
	default:
		return "JOB_FAILED"
	}
}
