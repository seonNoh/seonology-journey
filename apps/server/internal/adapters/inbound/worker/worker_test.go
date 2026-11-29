package worker

import (
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

func TestRetrySchedule(t *testing.T) {
	now := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	for attempt, delay := range []time.Duration{10 * time.Second, time.Minute, 5 * time.Minute, 30 * time.Minute} {
		job := domain.OutboxJob{Attempts: attempt + 1, MaxAttempts: 5}
		markFailure(&job, now, "FAILED")
		if job.Status != domain.OutboxQueued || !job.NextRunAt.Equal(now.Add(delay)) {
			t.Fatalf("attempt %d: %#v", attempt+1, job)
		}
	}
	job := domain.OutboxJob{Attempts: 5, MaxAttempts: 5}
	markFailure(&job, now, "FAILED")
	if job.Status != domain.OutboxDead {
		t.Fatalf("attempt 5: %v", job.Status)
	}
}
