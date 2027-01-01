package http

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// NewRoundTripHistogram은 요청 하나가 DB를 왕복한 횟수의 분포이다.
func NewRoundTripHistogram() *prometheus.HistogramVec {
	return prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name: "journey_db_round_trips", Help: "Database round trips per HTTP request.",
		Buckets: []float64{0, 1, 2, 3, 4, 5, 8, 12, 20, 40},
	}, []string{"method", "route"})
}

// ObserveRoundTrips의 method와 route에는 journey_http_requests_total과 같은 값을 넣는다.
func ObserveRoundTrips(hist *prometheus.HistogramVec, method, route string, trips int) {
	hist.WithLabelValues(method, route).Observe(float64(trips))
}

// NewJobDurationHistogram은 작업 종류와 결과별 실행 시간의 분포이다.
func NewJobDurationHistogram() *prometheus.HistogramVec {
	return prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name: "journey_job_duration_seconds", Help: "Background job duration by type and outcome.",
		Buckets: []float64{.01, .05, .1, .25, .5, 1, 2, 5, 10, 30, 60, 100, 300},
	}, []string{"job_type", "outcome"})
}

// ObserveJobDuration은 작업 처리기의 ObserveJob에 연결할 함수를 만든다.
func ObserveJobDuration(hist *prometheus.HistogramVec) func(jobType, outcome string, elapsed time.Duration) {
	return func(jobType, outcome string, elapsed time.Duration) {
		hist.WithLabelValues(jobType, outcome).Observe(elapsed.Seconds())
	}
}

const modelCostTimeout = time.Second

var modelCost = prometheus.NewDesc("journey_model_cost_month_usd", "Receipt model spending in the current month in US dollars.", nil, nil)

type modelCostMetrics struct {
	query func(context.Context) (string, error)
}

// NewModelCostCollector에는 이번 달 영수증 인식 비용을 십진 문자열로 돌려주는 함수를 넘긴다.
// 비용은 DB가 numeric으로 더하며 여기에서 내보낼 때만 부동소수점으로 바꾼다. 파드마다 같은 값을 내보내므로 대시보드에서는 max()로 읽는다.
func NewModelCostCollector(query func(context.Context) (string, error)) prometheus.Collector {
	return modelCostMetrics{query: query}
}

func (m modelCostMetrics) Describe(ch chan<- *prometheus.Desc) { ch <- modelCost }

func (m modelCostMetrics) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), modelCostTimeout)
	defer cancel()
	total, err := m.query(ctx)
	if err == nil {
		value, parseErr := strconv.ParseFloat(total, 64)
		if parseErr == nil {
			ch <- prometheus.MustNewConstMetric(modelCost, prometheus.GaugeValue, value)
			return
		}
	}
	ch <- prometheus.NewInvalidMetric(modelCost, errors.New("model cost unavailable"))
}
