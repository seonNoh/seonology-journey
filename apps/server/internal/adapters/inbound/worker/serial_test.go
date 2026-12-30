package worker

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// fakeOutbox는 메모리에 있는 작업 대기열이다. 시각은 synctest의 가상 시간을 쓴다.
type fakeOutbox struct {
	mu       sync.Mutex
	queued   []domain.OutboxJob
	claims   []claimCall
	updated  []domain.OutboxJob
	deferred []domain.OutboxJob
	renewed  []renewal
	renewErr func(count int) error
}

type claimCall struct {
	scope ports.OutboxScope
	limit int
}

type renewal struct {
	id       domain.ID
	attempts int
	leaseFor time.Duration
	at       time.Time
}

func (o *fakeOutbox) Enqueue(context.Context, domain.OutboxJob) error { return nil }

func (o *fakeOutbox) Claim(_ context.Context, _ time.Time, scope ports.OutboxScope, limit int) ([]domain.OutboxJob, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.claims = append(o.claims, claimCall{scope, limit})
	var claimed, rest []domain.OutboxJob
	for _, job := range o.queued {
		if len(claimed) < limit && (len(scope.Only) == 0 || slices.Contains(scope.Only, job.JobType)) {
			claimed = append(claimed, job)
		} else {
			rest = append(rest, job)
		}
	}
	o.queued = rest
	return claimed, nil
}

func (o *fakeOutbox) Update(_ context.Context, job domain.OutboxJob) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.updated = append(o.updated, job)
	return nil
}

func (o *fakeOutbox) Defer(_ context.Context, job domain.OutboxJob, next time.Time) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	job.NextRunAt = next
	o.deferred = append(o.deferred, job)
	return nil
}

func (o *fakeOutbox) RenewLease(_ context.Context, id domain.ID, attempts int, leaseFor time.Duration) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.renewed = append(o.renewed, renewal{id, attempts, leaseFor, time.Now()})
	if o.renewErr != nil {
		return o.renewErr(len(o.renewed))
	}
	return nil
}

func (o *fakeOutbox) finished(kind string) int {
	o.mu.Lock()
	defer o.mu.Unlock()
	count := 0
	for _, job := range o.updated {
		if job.JobType == kind && job.Status == domain.OutboxDone {
			count++
		}
	}
	return count
}

func testJob(id int, kind string) domain.OutboxJob {
	return domain.OutboxJob{ID: domain.ID{byte(id)}, JobType: kind, Attempts: 1, MaxAttempts: 6}
}

func discard() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// start는 처리기를 띄우고, 종료하고 끝나기를 기다리는 함수를 반환한다.
func start(t *testing.T, w Worker) (stop func()) {
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { w.Run(ctx); close(done) }()
	return func() { cancel(); <-done }
}

func TestSlowJobsDoNotBlockOtherKinds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		outbox := &fakeOutbox{queued: []domain.OutboxJob{testJob(1, "slow"), testJob(2, "slow"), testJob(3, "fast"), testJob(4, "fast"), testJob(5, "fast")}}
		var mu sync.Mutex
		running, peak := 0, 0
		w := Worker{Outbox: outbox, Log: discard(), Concurrency: map[string]int{"slow": 1}, Handlers: map[string]Handler{
			"fast": func(context.Context, domain.OutboxJob) error { return nil },
			"slow": func(context.Context, domain.OutboxJob) error {
				mu.Lock()
				running++
				peak = max(peak, running)
				mu.Unlock()
				time.Sleep(50 * time.Second)
				mu.Lock()
				running--
				mu.Unlock()
				return nil
			},
		}}
		stop := start(t, w)
		defer stop()

		time.Sleep(2500 * time.Millisecond) // 조회 시각과 겹치지 않게 한다.
		if outbox.finished("fast") != 3 || outbox.finished("slow") != 0 {
			t.Fatalf("after 2.5s: fast %d, slow %d", outbox.finished("fast"), outbox.finished("slow"))
		}
		// 자기 줄이 꽉 찬 동안에도 뒤에 들어온 다른 종류는 1초 안에 시작한다.
		outbox.mu.Lock()
		outbox.queued = append(outbox.queued, testJob(6, "fast"))
		outbox.mu.Unlock()
		time.Sleep(time.Second)
		if outbox.finished("fast") != 4 {
			t.Fatalf("late fast job waited for the slow one: %d", outbox.finished("fast"))
		}
		time.Sleep(100 * time.Second)
		if outbox.finished("slow") != 2 || peak != 1 {
			t.Fatalf("slow finished %d, peak %d", outbox.finished("slow"), peak)
		}
	})
}

func TestConcurrencyLimits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		outbox := &fakeOutbox{}
		for i := range 12 {
			outbox.queued = append(outbox.queued, testJob(i, "push"), testJob(20+i, "plain"), testJob(40+i, "serial"))
		}
		var mu sync.Mutex
		running, peak := map[string]int{}, map[string]int{}
		handle := func(_ context.Context, job domain.OutboxJob) error {
			mu.Lock()
			running[job.JobType]++
			peak[job.JobType] = max(peak[job.JobType], running[job.JobType])
			mu.Unlock()
			time.Sleep(5 * time.Second)
			mu.Lock()
			running[job.JobType]--
			mu.Unlock()
			return nil
		}
		stop := start(t, Worker{Outbox: outbox, Log: discard(), Concurrency: map[string]int{"push": 4}, Serial: []string{"serial"},
			Handlers: map[string]Handler{"push": handle, "plain": handle, "serial": handle}})
		time.Sleep(70 * time.Second)
		stop()
		if peak["push"] != 4 || peak["plain"] != defaultConcurrency || peak["serial"] != 1 {
			t.Fatalf("peak = %v", peak)
		}
		for _, kind := range []string{"push", "plain", "serial"} {
			if outbox.finished(kind) != 12 {
				t.Errorf("%s finished %d", kind, outbox.finished(kind))
			}
		}
	})
}

func TestClaimsOnlyRegisteredKinds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		outbox := &fakeOutbox{queued: []domain.OutboxJob{testJob(1, "known"), testJob(2, "from.newer.server")}}
		noop := func(context.Context, domain.OutboxJob) error { return nil }
		stop := start(t, Worker{Outbox: outbox, Log: discard(), Handlers: map[string]Handler{"known": noop, "other": noop}})
		time.Sleep(5 * time.Second)
		stop()
		if outbox.finished("known") != 1 || len(outbox.queued) != 1 || outbox.queued[0].JobType != "from.newer.server" {
			t.Fatalf("queue = %+v", outbox.queued)
		}
		seen := map[string]bool{}
		for _, call := range outbox.claims {
			if len(call.scope.Only) != 1 || call.limit < 1 || call.limit > maxClaim {
				t.Fatalf("claim = %+v", call)
			}
			seen[call.scope.Only[0]] = true
		}
		if len(seen) != 2 || !seen["known"] || !seen["other"] {
			t.Fatalf("claimed kinds = %v", seen)
		}
	})
}

func TestLongJobRenewsLease(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		outbox := &fakeOutbox{renewErr: func(count int) error {
			if count == 2 {
				return errors.New("connection reset")
			}
			return nil
		}}
		w := Worker{Outbox: outbox, Log: discard(), Timeouts: map[string]time.Duration{"export": 30 * time.Minute},
			Handlers: map[string]Handler{"export": func(ctx context.Context, _ domain.OutboxJob) error {
				select {
				case <-time.After(4 * time.Minute):
					return nil
				case <-ctx.Done():
					return ctx.Err()
				}
			}}}
		began := time.Now()
		job := testJob(7, "export")
		job.Attempts = 3
		w.process(t.Context(), job)
		if outbox.finished("export") != 1 {
			t.Fatalf("updates = %+v", outbox.updated)
		}
		// 두 번째 연장이 실패하면 임대가 끝나기 전에 10초 뒤 다시 시도한다.
		want := []time.Duration{time.Minute, 2 * time.Minute, 2*time.Minute + 10*time.Second, 3*time.Minute + 10*time.Second}
		if len(outbox.renewed) != len(want) {
			t.Fatalf("renewals = %+v", outbox.renewed)
		}
		for i, call := range outbox.renewed {
			if call.at.Sub(began) != want[i] || call.id != job.ID || call.attempts != 3 || call.leaseFor != 2*time.Minute {
				t.Errorf("renewal %d = %+v after %v", i, call, call.at.Sub(began))
			}
		}
	})
}

func TestLostLeaseCancelsWithoutSaving(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		outbox := &fakeOutbox{renewErr: func(int) error { return domain.ErrNotFound }}
		var outcome string
		w := Worker{Outbox: outbox, Log: discard(), Defer: outbox.Defer, Timeouts: map[string]time.Duration{"export": 30 * time.Minute},
			ObserveJob: func(_, result string, _ time.Duration) { outcome = result },
			Handlers:   map[string]Handler{"export": func(ctx context.Context, _ domain.OutboxJob) error { <-ctx.Done(); return ctx.Err() }}}
		began := time.Now()
		w.process(t.Context(), testJob(1, "export"))
		if time.Since(began) != time.Minute || outcome != OutcomeLost || len(outbox.updated)+len(outbox.deferred) != 0 {
			t.Fatalf("after %v: outcome %q, updated %v, deferred %v", time.Since(began), outcome, outbox.updated, outbox.deferred)
		}
	})
}

func TestShutdown(t *testing.T) {
	for _, sample := range []struct {
		name     string
		duration time.Duration
		waited   time.Duration
		outcome  string
	}{
		{"유예 시간 안에 끝난 작업은 완료", 8 * time.Second, 5500 * time.Millisecond, OutcomeDone},
		{"끝나지 않은 작업은 다른 파드로", 50 * time.Second, shutdownGrace, OutcomeCanceled},
	} {
		t.Run(sample.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				outbox := &fakeOutbox{queued: []domain.OutboxJob{testJob(1, "job")}}
				var outcomes []string
				stop := start(t, Worker{Outbox: outbox, Log: discard(), Defer: outbox.Defer,
					ObserveJob: func(_, result string, _ time.Duration) { outcomes = append(outcomes, result) },
					Handlers: map[string]Handler{"job": func(ctx context.Context, _ domain.OutboxJob) error {
						select {
						case <-time.After(sample.duration):
							return nil
						case <-ctx.Done():
							return ctx.Err()
						}
					}}})
				time.Sleep(2500 * time.Millisecond) // 다음 조회 전에 종료한다.
				outbox.mu.Lock()
				outbox.queued = append(outbox.queued, testJob(2, "job"))
				claims := len(outbox.claims)
				outbox.mu.Unlock()
				began := time.Now()
				stop()
				if waited := time.Since(began); waited != sample.waited {
					t.Errorf("shutdown took %v", waited)
				}
				if !slices.Equal(outcomes, []string{sample.outcome}) || len(outbox.claims) != claims || len(outbox.queued) != 1 {
					t.Fatalf("outcomes %v, new claims %d, queued %d", outcomes, len(outbox.claims)-claims, len(outbox.queued))
				}
				if sample.outcome == OutcomeCanceled && (len(outbox.updated) != 0 || len(outbox.deferred) != 1 || outbox.deferred[0].NextRunAt.After(time.Now())) {
					t.Fatalf("updated %v, deferred %v", outbox.updated, outbox.deferred)
				}
			})
		})
	}
}
