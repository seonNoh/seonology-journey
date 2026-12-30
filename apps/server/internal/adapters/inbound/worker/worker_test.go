package worker

import (
	"context"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

func TestRetrySchedule(t *testing.T) {
	now := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	for attempt, delay := range []time.Duration{10 * time.Second, time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour} {
		job := domain.OutboxJob{Attempts: attempt + 1, MaxAttempts: 6}
		markFailure(&job, now, "FAILED")
		if job.Status != domain.OutboxQueued || !job.NextRunAt.Equal(now.Add(delay)) {
			t.Fatalf("attempt %d: %#v", attempt+1, job)
		}
	}
	job := domain.OutboxJob{Attempts: 6, MaxAttempts: 6}
	markFailure(&job, now, "FAILED")
	if job.Status != domain.OutboxDead {
		t.Fatalf("attempt 6: %v", job.Status)
	}
}

func TestJobTimeoutFollowsJobType(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		budgets := map[string]time.Duration{}
		record := func(ctx context.Context, job domain.OutboxJob) error {
			deadline, ok := ctx.Deadline()
			if !ok {
				t.Fatalf("%s has no deadline", job.JobType)
			}
			budgets[job.JobType] = time.Until(deadline)
			return nil
		}
		w := Worker{Outbox: &fakeOutbox{}, Log: discard(), Handlers: map[string]Handler{"slow": record, "fast": record},
			Timeouts: map[string]time.Duration{"slow": 100 * time.Second}}
		for _, kind := range []string{"slow", "fast"} {
			w.process(t.Context(), testJob(1, kind))
		}
		if budgets["slow"] != 100*time.Second || budgets["fast"] != defaultTimeout {
			t.Fatalf("budgets = %v", budgets)
		}
	})
}

func TestObservedOutcomes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		outbox := &fakeOutbox{}
		var result error
		var got string
		w := Worker{Outbox: outbox, Log: discard(), Defer: outbox.Defer,
			Handlers: map[string]Handler{"job": func(context.Context, domain.OutboxJob) error {
				time.Sleep(3 * time.Second)
				return result
			}},
			ObserveJob: func(kind, outcome string, elapsed time.Duration) { got = fmt.Sprint(kind, " ", outcome, " ", elapsed) }}
		for _, sample := range []struct {
			err      error
			attempts int
			want     string
		}{
			{nil, 1, OutcomeDone},
			{domain.ErrProviderUnavailable, 1, OutcomeRetry},
			{domain.ErrProviderUnavailable, 6, OutcomeDead},
			{domain.ErrJobPending, 1, OutcomeDeferred},
		} {
			result = sample.err
			job := testJob(1, "job")
			job.Attempts = sample.attempts
			w.process(t.Context(), job)
			if want := "job " + sample.want + " 3s"; got != want {
				t.Errorf("%v: observed %q, want %q", sample.err, got, want)
			}
		}
		if len(outbox.deferred) != 1 || !outbox.deferred[0].NextRunAt.Equal(time.Now().Add(10*time.Second)) {
			t.Fatalf("deferred = %+v", outbox.deferred)
		}
	})
}
