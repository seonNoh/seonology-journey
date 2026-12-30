package postgres

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

const collectTimeout = time.Second

type roundTripKey struct{}

// WithRoundTripCounter는 DB 왕복 계수기를 컨텍스트에 넣고, 지금까지 센 값을 읽는 함수를 함께 반환한다.
func WithRoundTripCounter(ctx context.Context) (context.Context, func() int) {
	counter := new(atomic.Int64)
	return context.WithValue(ctx, roundTripKey{}, counter), func() int { return int(counter.Load()) }
}

// RoundTripTracer는 컨텍스트에 계수기가 있으면 쿼리와 묶음 실행을 각각 1회로 센다.
// BEGIN과 COMMIT은 쿼리로 실행되므로 포함되고, 처음 쓰는 SQL의 준비(prepare)와 풀의 연결 확인(ping)은 포함되지 않는다.
type RoundTripTracer struct{}

var (
	_ pgx.QueryTracer = RoundTripTracer{}
	_ pgx.BatchTracer = RoundTripTracer{}
)

func countRoundTrip(ctx context.Context) context.Context {
	if counter, ok := ctx.Value(roundTripKey{}).(*atomic.Int64); ok {
		counter.Add(1)
	}
	return ctx
}

func (RoundTripTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	return countRoundTrip(ctx)
}
func (RoundTripTracer) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func (RoundTripTracer) TraceBatchStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceBatchStartData) context.Context {
	return countRoundTrip(ctx)
}
func (RoundTripTracer) TraceBatchQuery(context.Context, *pgx.Conn, pgx.TraceBatchQueryData) {}
func (RoundTripTracer) TraceBatchEnd(context.Context, *pgx.Conn, pgx.TraceBatchEndData)     {}

var poolConnections = prometheus.NewDesc("journey_db_pool_connections", "Database pool connections by state.", []string{"state"}, nil)

type poolMetrics struct{ stat func() *pgxpool.Stat }

// NewPoolMetricsCollector에는 Store.PoolStat을 넘긴다.
func NewPoolMetricsCollector(statFn func() *pgxpool.Stat) prometheus.Collector {
	return poolMetrics{stat: statFn}
}

func (m poolMetrics) Describe(ch chan<- *prometheus.Desc) { ch <- poolConnections }

func (m poolMetrics) Collect(ch chan<- prometheus.Metric) {
	stat := m.stat()
	gauge := func(state string, value int32) {
		ch <- prometheus.MustNewConstMetric(poolConnections, prometheus.GaugeValue, float64(value), state)
	}
	gauge("total", stat.TotalConns())
	gauge("acquired", stat.AcquiredConns())
	gauge("idle", stat.IdleConns())
	gauge("constructing", stat.ConstructingConns())
}

var jobOldestWait = prometheus.NewDesc("journey_job_oldest_wait_seconds", "Longest wait among due queued jobs by type.", []string{"job_type"}, nil)

type jobWaitMetrics struct {
	query func(context.Context) (map[string]float64, error)
}

// NewJobOldestWaitCollector에는 Store.OldestJobWaits를 넘긴다. 기다리는 작업이 없는 종류는 표시하지 않는다.
func NewJobOldestWaitCollector(queryFn func(context.Context) (map[string]float64, error)) prometheus.Collector {
	return jobWaitMetrics{query: queryFn}
}

func (m jobWaitMetrics) Describe(ch chan<- *prometheus.Desc) { ch <- jobOldestWait }

func (m jobWaitMetrics) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), collectTimeout)
	defer cancel()
	waits, err := m.query(ctx)
	if err != nil {
		ch <- prometheus.NewInvalidMetric(jobOldestWait, errors.New("job waits unavailable"))
		return
	}
	for jobType, seconds := range waits {
		ch <- prometheus.MustNewConstMetric(jobOldestWait, prometheus.GaugeValue, seconds, jobType)
	}
}

// OldestJobWaits는 실행 시각이 지난 대기 작업 중 가장 오래 기다린 시간(초)을 종류별로 반환한다.
func (s *Store) OldestJobWaits(ctx context.Context) (map[string]float64, error) {
	rows, err := s.db(ctx).Query(ctx, `SELECT job_type, GREATEST(0, EXTRACT(EPOCH FROM (now() - min(next_run_at))))::float8
		FROM outbox_jobs
		WHERE status = 'queued' AND next_run_at <= now()
		GROUP BY job_type`)
	if err != nil {
		return nil, databaseError(err)
	}
	defer rows.Close()
	waits := map[string]float64{}
	for rows.Next() {
		var jobType string
		var seconds float64
		if err := rows.Scan(&jobType, &seconds); err != nil {
			return nil, databaseError(err)
		}
		waits[jobType] = seconds
	}
	return waits, databaseError(rows.Err())
}
