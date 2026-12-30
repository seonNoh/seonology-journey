package worker

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type Handler func(context.Context, domain.OutboxJob) error

// Worker는 작업 종류마다 줄을 따로 두고 실행한다. 느린 작업은 자기 줄만 채우고 다른 종류의 시작을 막지 않는다.
//
// Handlers에 있는 종류만 가져온다. 배포 중에 다른 버전의 서버가 등록한 모르는 작업은 그 서버에 남긴다.
type Worker struct {
	// Outbox가 RenewLease(ctx, id, attempts, leaseFor)도 구현하면 실행 중인 작업의 임대를 연장한다.
	Outbox   ports.OutboxRepository
	Handlers map[string]Handler
	Log      *slog.Logger
	Defer    func(context.Context, domain.OutboxJob, time.Time) error
	// Concurrency는 작업 종류마다 이 파드에서 동시에 실행할 수이다. 없으면 defaultConcurrency를 쓴다.
	Concurrency map[string]int
	// Serial은 한 번에 1건씩 처리하는 종류이다. Concurrency에 1을 넣은 것과 같다.
	Serial []string
	// Timeouts는 작업 종류별 제한 시간이다. 없으면 defaultTimeout을 쓴다. 임대를 연장하므로 2분보다 길어도 된다.
	Timeouts map[string]time.Duration
	// ObserveJob은 작업이 끝날 때마다 결과와 실행 시간을 받는다. 결과는 Outcome으로 시작하는 상수이다.
	ObserveJob func(jobType, outcome string, elapsed time.Duration)
}

// ObserveJob에 넘기는 결과
const (
	OutcomeDone     = "done"
	OutcomeRetry    = "retry"    // 실패했고 다시 시도한다.
	OutcomeDead     = "dead"     // 실패했고 시도 횟수를 다 썼다.
	OutcomeDeferred = "deferred" // 앞선 작업을 기다린다.
	OutcomeCanceled = "canceled" // 파드가 종료되어 다른 파드에 넘긴다.
	OutcomeLost     = "lost"     // 임대를 다른 파드가 가져갔다.
)

const (
	defaultTimeout     = 60 * time.Second
	defaultConcurrency = 2
	maxClaim           = 10
	pollEvery          = time.Second

	leaseFor   = 2 * time.Minute
	renewEvery = time.Minute
	renewRetry = 10 * time.Second

	// 종료할 때 실행 중인 작업이 끝나기를 기다리는 시간. 지나면 취소하고 대기열로 돌려보낸다.
	shutdownGrace = 10 * time.Second
	saveTimeout   = 5 * time.Second
)

var errLeaseLost = errors.New("worker lease lost")

type leaseRenewer interface {
	// RenewLease는 이 시도가 아직 실행 중일 때만 임대를 연장하고, 아니면 ErrNotFound를 반환한다.
	RenewLease(ctx context.Context, id domain.ID, attempts int, leaseFor time.Duration) error
}

// Run은 ctx가 끝날 때까지 작업을 처리한다. ctx가 끝나면 새 작업을 가져오지 않고 실행 중인 작업을 정리한 뒤 돌아온다.
func (w Worker) Run(ctx context.Context) {
	if _, ok := w.Outbox.(leaseRenewer); !ok {
		w.Log.Warn("outbox lease renewal unavailable")
	}
	work, stop := context.WithCancel(context.WithoutCancel(ctx))
	defer stop()
	defer context.AfterFunc(ctx, func() { time.AfterFunc(shutdownGrace, stop) })()

	kinds := slices.Sorted(maps.Keys(w.Handlers))
	var lanes sync.WaitGroup
	for i, kind := range kinds {
		// 줄마다 조회 시각을 어긋나게 하여 DB 연결을 한꺼번에 쓰지 않는다.
		offset := pollEvery * time.Duration(i) / time.Duration(len(kinds))
		lanes.Go(func() { w.lane(ctx, work, kind, offset) })
	}
	lanes.Wait()
}

func (w Worker) concurrency(kind string) int {
	if slices.Contains(w.Serial, kind) {
		return 1
	}
	if size := w.Concurrency[kind]; size > 0 {
		return size
	}
	return defaultConcurrency
}

// lane은 한 종류의 작업을 빈 자리만큼 가져와 실행한다. 작업이 끝나 자리가 나면 다음 조회 시각을 기다리지 않는다.
func (w Worker) lane(ctx, work context.Context, kind string, offset time.Duration) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(offset):
	}
	ticker := time.NewTicker(pollEvery)
	defer ticker.Stop()
	slots := make(chan struct{}, w.concurrency(kind))
	freed := make(chan struct{}, 1)
	var running sync.WaitGroup
	defer running.Wait()
	for ctx.Err() == nil {
		for _, job := range w.claim(ctx, kind, cap(slots)-len(slots)) {
			slots <- struct{}{}
			running.Go(func() {
				w.process(work, job)
				<-slots
				select {
				case freed <- struct{}{}:
				default:
				}
			})
		}
		select {
		case <-ctx.Done():
		case <-freed:
		case <-ticker.C:
		}
	}
}

func (w Worker) claim(ctx context.Context, kind string, free int) []domain.OutboxJob {
	if free < 1 {
		return nil
	}
	jobs, err := w.Outbox.Claim(ctx, time.Now().UTC(), ports.OutboxScope{Only: []string{kind}}, min(free, maxClaim))
	if err != nil && ctx.Err() == nil {
		w.Log.Error("outbox claim failed", "job_type", kind)
	}
	return jobs
}

// process는 작업 하나를 실행하고 결과를 저장한다. ctx는 종료 유예 시간이 지나면 끝난다.
func (w Worker) process(ctx context.Context, job domain.OutboxJob) {
	started := time.Now()
	err := w.execute(ctx, job)
	elapsed := time.Since(started)
	outcome := w.save(ctx, job, err)
	if w.ObserveJob != nil {
		w.ObserveJob(job.JobType, outcome, elapsed)
	}
}

func (w Worker) execute(ctx context.Context, job domain.OutboxJob) error {
	handle := w.Handlers[job.JobType]
	if handle == nil {
		return domain.ErrProviderUnavailable
	}
	timeout := w.Timeouts[job.JobType]
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	limited, stop := context.WithTimeout(ctx, timeout)
	defer stop()
	request, cancel := context.WithCancelCause(limited)
	var renewal sync.WaitGroup
	if outbox, ok := w.Outbox.(leaseRenewer); ok {
		renewal.Go(func() { w.keepLease(request, cancel, outbox, job) })
	}
	err := handle(request, job)
	cancel(nil)
	renewal.Wait()
	if errors.Is(context.Cause(request), errLeaseLost) {
		return errLeaseLost
	}
	return err
}

// keepLease는 작업이 끝날 때까지 임대를 연장한다. 다른 파드가 작업을 가져갔으면 실행을 취소한다.
func (w Worker) keepLease(ctx context.Context, cancel context.CancelCauseFunc, outbox leaseRenewer, job domain.OutboxJob) {
	wait := renewEvery
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		// 실행이 끝나 ctx가 취소되어도 연장 중인 DB 연결을 끊지 않는다.
		save, stop := context.WithTimeout(context.WithoutCancel(ctx), saveTimeout)
		err := outbox.RenewLease(save, job.ID, job.Attempts, leaseFor)
		stop()
		switch {
		case errors.Is(err, domain.ErrNotFound):
			cancel(errLeaseLost)
			return
		case err != nil:
			w.Log.Error("outbox lease renewal failed", "job_type", job.JobType, "job_id", job.ID.String())
			wait = renewRetry
		default:
			wait = renewEvery
		}
	}
}

// save는 실행 결과를 저장하고 지표에 쓸 결과 이름을 반환한다.
func (w Worker) save(ctx context.Context, job domain.OutboxJob, err error) string {
	if errors.Is(err, errLeaseLost) {
		w.Log.Warn("outbox lease lost", "job_type", job.JobType, "job_id", job.ID.String(), "attempt", job.Attempts)
		return OutcomeLost
	}
	save, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveTimeout)
	defer cancel()
	now := time.Now().UTC()
	job.UpdatedAt = now
	if w.Defer != nil && err != nil {
		outcome, next := "", now
		switch {
		case ctx.Err() != nil:
			outcome = OutcomeCanceled // 시도 횟수를 쓰지 않고 다른 파드가 바로 이어받게 한다.
		case errors.Is(err, domain.ErrJobPending):
			outcome, next = OutcomeDeferred, now.Add(10*time.Second)
		}
		if outcome != "" {
			if err := w.Defer(save, job, next); err != nil {
				w.Log.Error("outbox deferral failed", "job_id", job.ID.String())
			}
			return outcome
		}
	}
	outcome := OutcomeDone
	if err != nil {
		markFailure(&job, now, errorCode(err))
		outcome = OutcomeRetry
		if job.Status == domain.OutboxDead {
			outcome = OutcomeDead
		}
		w.Log.Warn("outbox job failed", "job_type", job.JobType, "job_id", job.ID.String(), "attempt", job.Attempts, "status", job.Status, "code", *job.LastError)
	} else {
		job.Status = domain.OutboxDone
		job.LastError = nil
	}
	if err := w.Outbox.Update(save, job); err != nil {
		w.Log.Error("outbox update failed", "job_id", job.ID.String())
	}
	return outcome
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
