package postgres

import (
	"context"
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

func TestRoundTripTracer(t *testing.T) {
	var tracer pgx.QueryTracer = RoundTripTracer{}
	batch, ok := tracer.(pgx.BatchTracer)
	if !ok {
		t.Fatal("tracer does not implement pgx.BatchTracer")
	}
	run := func(ctx context.Context) {
		for range 3 {
			tracer.TraceQueryEnd(tracer.TraceQueryStart(ctx, nil, pgx.TraceQueryStartData{}), nil, pgx.TraceQueryEndData{})
		}
		batchCtx := batch.TraceBatchStart(ctx, nil, pgx.TraceBatchStartData{})
		batch.TraceBatchQuery(batchCtx, nil, pgx.TraceBatchQueryData{})
		batch.TraceBatchQuery(batchCtx, nil, pgx.TraceBatchQueryData{})
		batch.TraceBatchEnd(batchCtx, nil, pgx.TraceBatchEndData{})
	}
	ctx, trips := WithRoundTripCounter(t.Context())
	_, other := WithRoundTripCounter(t.Context())
	run(ctx)
	run(t.Context()) // 계수기가 없는 컨텍스트
	if trips() != 4 || other() != 0 {
		t.Fatalf("round trips = %d, other request = %d; want 4, 0", trips(), other())
	}
}

// gatherGauges는 이름과 라벨이 맞는 게이지를 라벨 값별로 모은다.
func gatherGauges(t *testing.T, registry *prometheus.Registry, name, label string) map[string]float64 {
	t.Helper()
	families, err := registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	if len(families) != 1 || families[0].GetName() != name {
		t.Fatalf("metric families = %v; want only %s", families, name)
	}
	values := map[string]float64{}
	for _, metric := range families[0].GetMetric() {
		labels := metric.GetLabel()
		if len(labels) != 1 || labels[0].GetName() != label || metric.GetGauge() == nil {
			t.Fatalf("metric = %v; want a gauge labeled %s", metric, label)
		}
		values[labels[0].GetValue()] = metric.GetGauge().GetValue()
	}
	return values
}

func TestPoolMetricsCollector(t *testing.T) {
	// 연결은 처음 쓸 때 열리므로 DB가 없어도 풀을 만들 수 있다.
	pool, err := pgxpool.New(t.Context(), "postgres://journey@127.0.0.1:1/journey")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	registry := prometheus.NewRegistry()
	registry.MustRegister(NewPoolMetricsCollector(pool.Stat))
	want := map[string]float64{"total": 0, "acquired": 0, "idle": 0, "constructing": 0}
	if got := gatherGauges(t, registry, "journey_db_pool_connections", "state"); !maps.Equal(got, want) {
		t.Fatalf("pool gauges = %v; want %v", got, want)
	}
}

func TestJobOldestWaitCollector(t *testing.T) {
	var failure error
	registry := prometheus.NewRegistry()
	registry.MustRegister(NewJobOldestWaitCollector(func(ctx context.Context) (map[string]float64, error) {
		if _, ok := ctx.Deadline(); !ok {
			t.Error("collector query has no deadline")
		}
		return map[string]float64{"media.derive": 12.5, "calendar.sync": 0}, failure
	}))
	want := map[string]float64{"media.derive": 12.5, "calendar.sync": 0}
	if got := gatherGauges(t, registry, "journey_job_oldest_wait_seconds", "job_type"); !maps.Equal(got, want) {
		t.Fatalf("job waits = %v; want %v", got, want)
	}
	failure = errors.New("connection to db-host failed")
	if _, err := registry.Gather(); err == nil || strings.Contains(err.Error(), "db-host") {
		t.Fatalf("gather error = %v; want an error without connection details", err)
	}
}
