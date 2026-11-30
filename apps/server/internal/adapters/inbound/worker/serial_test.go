package worker

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type scopedOutbox struct {
	mu      sync.Mutex
	queued  []domain.OutboxJob
	limits  map[string][]int
	updates chan domain.OutboxJob
}

func (o *scopedOutbox) Enqueue(context.Context, domain.OutboxJob) error { return nil }

func (o *scopedOutbox) Claim(_ context.Context, _ time.Time, scope ports.OutboxScope, limit int) ([]domain.OutboxJob, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	key := "all"
	if len(scope.Only) > 0 {
		key = "only:" + scope.Only[0]
	}
	o.limits[key] = append(o.limits[key], limit)
	var claimed, rest []domain.OutboxJob
	for _, job := range o.queued {
		inScope := (len(scope.Only) == 0 || slices.Contains(scope.Only, job.JobType)) && !slices.Contains(scope.Except, job.JobType)
		if inScope && len(claimed) < limit {
			claimed = append(claimed, job)
		} else {
			rest = append(rest, job)
		}
	}
	o.queued = rest
	return claimed, nil
}

func (o *scopedOutbox) Update(_ context.Context, job domain.OutboxJob) error {
	o.updates <- job
	return nil
}

func TestSerialJobsRunOneAtATimeWithoutBlockingOthers(t *testing.T) {
	job := func(id int, kind string) domain.OutboxJob {
		return domain.OutboxJob{ID: domain.ID{byte(id)}, JobType: kind, Attempts: 1, MaxAttempts: 6}
	}
	outbox := &scopedOutbox{
		queued:  []domain.OutboxJob{job(1, "slow"), job(2, "slow"), job(3, "fast")},
		limits:  map[string][]int{},
		updates: make(chan domain.OutboxJob, 3),
	}
	started, release := make(chan domain.ID, 2), make(chan struct{})
	w := Worker{
		Outbox: outbox,
		Log:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		Serial: []string{"slow"},
		Handlers: map[string]Handler{
			"fast": func(context.Context, domain.OutboxJob) error { return nil },
			"slow": func(ctx context.Context, job domain.OutboxJob) error {
				started <- job.ID
				select {
				case <-release:
					return nil
				case <-ctx.Done():
					return ctx.Err()
				}
			},
		},
	}
	ctx, cancel := context.WithCancel(t.Context())
	var running sync.WaitGroup
	running.Go(func() { w.Run(ctx) })
	defer func() { cancel(); running.Wait() }()

	wait := func(what string) domain.OutboxJob {
		t.Helper()
		select {
		case done := <-outbox.updates:
			return done
		case <-time.After(5 * time.Second):
			t.Fatalf("timed out waiting for %s", what)
			return domain.OutboxJob{}
		}
	}
	<-started
	if done := wait("the fast job"); done.JobType != "fast" || done.Status != domain.OutboxDone {
		t.Fatalf("fast job = %+v", done)
	}
	// The second slow job must wait while the first one is still running.
	select {
	case id := <-started:
		t.Fatalf("slow job %v started while another slow job was running", id)
	case <-time.After(1500 * time.Millisecond):
	}
	close(release)
	for range 2 {
		if done := wait("a slow job"); done.JobType != "slow" || done.Status != domain.OutboxDone {
			t.Fatalf("slow job = %+v", done)
		}
	}

	outbox.mu.Lock()
	defer outbox.mu.Unlock()
	for _, limit := range outbox.limits["only:slow"] {
		if limit != 1 {
			t.Fatalf("slow claims = %v", outbox.limits["only:slow"])
		}
	}
	if len(outbox.limits["only:slow"]) < 2 || len(outbox.limits["all"]) == 0 || outbox.limits["all"][0] != 10 {
		t.Fatalf("claims = %v", outbox.limits)
	}
}

func TestJobTimeoutFollowsJobType(t *testing.T) {
	outbox := &scopedOutbox{limits: map[string][]int{}, updates: make(chan domain.OutboxJob, 2)}
	budgets := map[string]time.Duration{}
	record := func(ctx context.Context, job domain.OutboxJob) error {
		deadline, ok := ctx.Deadline()
		if !ok {
			t.Fatalf("%s has no deadline", job.JobType)
		}
		budgets[job.JobType] = time.Until(deadline)
		return nil
	}
	w := Worker{
		Outbox:   outbox,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		Handlers: map[string]Handler{"slow": record, "fast": record},
		Timeouts: map[string]time.Duration{"slow": 100 * time.Second},
	}
	for _, kind := range []string{"slow", "fast"} {
		w.process(t.Context(), domain.OutboxJob{JobType: kind, Attempts: 1, MaxAttempts: 6})
		<-outbox.updates
	}
	if budgets["slow"] <= 99*time.Second || budgets["slow"] > 100*time.Second ||
		budgets["fast"] <= 59*time.Second || budgets["fast"] > defaultTimeout {
		t.Fatalf("budgets = %v", budgets)
	}
}
