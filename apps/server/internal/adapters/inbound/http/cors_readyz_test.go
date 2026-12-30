package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

const testOrigin = "https://journey.example"

func testMiddleware() Middleware {
	return Middleware{
		Origins: map[string]bool{testOrigin: true}, JSONLimit: 1 << 20, MultipartLimit: 1 << 20,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		Requests: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "test_requests_total"}, []string{"method", "route", "status"}),
		Latency:  prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "test_latency_seconds"}, []string{"method", "route"}),
	}
}

func headerList(value string) map[string]bool {
	items := map[string]bool{}
	for item := range strings.SplitSeq(value, ",") {
		items[strings.ToLower(strings.TrimSpace(item))] = true
	}
	return items
}

func requireHeaderItems(t *testing.T, header http.Header, name string, want ...string) {
	t.Helper()
	got := headerList(header.Get(name))
	for _, item := range want {
		if !got[strings.ToLower(item)] {
			t.Errorf("%s = %q, want %q included", name, header.Get(name), item)
		}
	}
}

func requireErrorCode(t *testing.T, body []byte, want string) {
	t.Helper()
	var value struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &value); err != nil {
		t.Fatalf("error body %q: %v", body, err)
	}
	if value.Error.Code != want {
		t.Errorf("error code = %q, want %q", value.Error.Code, want)
	}
}

func TestCORSPreflight(t *testing.T) {
	handler := testMiddleware().Wrap(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("preflight reached the next handler")
	}))
	for _, c := range []struct {
		name, origin string
		status       int
	}{
		{"allowed", testOrigin, http.StatusNoContent},
		{"denied", "https://other.example", http.StatusForbidden},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodOptions, "/api/v1/ledger/budgets", nil)
			r.Header.Set("Origin", c.origin)
			r.Header.Set("Access-Control-Request-Method", http.MethodPut)
			r.Header.Set("Access-Control-Request-Headers", "idempotency-key,if-none-match")
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if w.Code != c.status {
				t.Fatalf("status = %d, want %d", w.Code, c.status)
			}
			if c.status == http.StatusForbidden {
				requireErrorCode(t, w.Body.Bytes(), "FORBIDDEN")
				for name := range w.Header() {
					if strings.HasPrefix(name, "Access-Control-") {
						t.Errorf("denied origin received %s", name)
					}
				}
				return
			}
			if got := w.Header().Get("Access-Control-Allow-Origin"); got != testOrigin {
				t.Errorf("Access-Control-Allow-Origin = %q", got)
			}
			requireHeaderItems(t, w.Header(), "Access-Control-Allow-Methods", "GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS")
			requireHeaderItems(t, w.Header(), "Access-Control-Allow-Headers", "Authorization", "Content-Type", "Accept-Language", "Idempotency-Key", "If-None-Match")
		})
	}
}

func TestCORSExposesHeadersAndRecordsPut(t *testing.T) {
	type counterKey struct{}
	m := testMiddleware()
	m.WithRoundTripCounter = func(ctx context.Context) (context.Context, func() int) {
		count := new(int)
		return context.WithValue(ctx, counterKey{}, count), func() int { return *count }
	}
	var observed []string
	m.ObserveRoundTrips = func(method, route string, trips int) {
		observed = append(observed, fmt.Sprintf("%s %s %d", method, route, trips))
	}
	handler := m.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*r.Context().Value(counterKey{}).(*int) += 2
		w.WriteHeader(http.StatusOK)
	}))
	r := httptest.NewRequest(http.MethodPut, "/api/v1/ledger/budgets", strings.NewReader("{}"))
	r.Header.Set("Origin", testOrigin)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	requireHeaderItems(t, w.Header(), "Access-Control-Expose-Headers", "X-Request-ID", "ETag")
	registry := prometheus.NewRegistry()
	registry.MustRegister(m.Requests)
	families, err := registry.Gather()
	if err != nil || len(families) != 1 || len(families[0].GetMetric()) != 1 {
		t.Fatalf("request metrics = %v, %v", families, err)
	}
	labels := map[string]string{}
	for _, label := range families[0].GetMetric()[0].GetLabel() {
		labels[label.GetName()] = label.GetValue()
	}
	if labels["method"] != http.MethodPut || labels["status"] != "200" {
		t.Errorf("request labels = %v, want PUT and 200", labels)
	}
	if len(observed) != 1 || observed[0] != "PUT unmatched 2" {
		t.Errorf("round trips = %q", observed)
	}
}

func TestErrorResponse(t *testing.T) {
	for _, c := range []struct {
		err    error
		status int
		code   string
	}{
		{domain.ErrUnauthorized, 401, "UNAUTHORIZED"},
		{domain.ErrForbidden, 403, "FORBIDDEN"},
		{domain.ErrIdempotencyMismatch, 400, "IDEMPOTENCY_MISMATCH"},
		{domain.ErrValidation, 400, "VALIDATION_FAILED"},
		{domain.ErrCursorExpired, 410, "CURSOR_EXPIRED"},
		{domain.ErrProviderUnavailable, 503, "PROVIDER_UNAVAILABLE"},
		{errNotImplemented, 501, "NOT_IMPLEMENTED"},
	} {
		t.Run(c.code, func(t *testing.T) {
			w := httptest.NewRecorder()
			WriteError(w, httptest.NewRequest(http.MethodGet, "/", nil), fmt.Errorf("wrapped: %w", c.err))
			if w.Code != c.status {
				t.Errorf("status = %d, want %d", w.Code, c.status)
			}
			requireErrorCode(t, w.Body.Bytes(), c.code)
		})
	}
}

func TestErrorResponsePutRejectsInvalidJSON(t *testing.T) {
	w := httptest.NewRecorder()
	(&API{}).Handler().ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/api/v1/ledger/budgets", strings.NewReader("[]")))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", w.Code)
	}
	requireErrorCode(t, w.Body.Bytes(), "VALIDATION_FAILED")
}

func TestReadyz(t *testing.T) {
	for _, c := range []struct {
		name   string
		delay  time.Duration
		err    error
		status int
		reason string
	}{
		{"slow_success", 2 * time.Second, nil, http.StatusOK, ""},
		{"failure", 0, errors.New("connection refused"), http.StatusServiceUnavailable, "connection refused"},
		{"timeout", 4 * time.Second, nil, http.StatusServiceUnavailable, context.DeadlineExceeded.Error()},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var logs bytes.Buffer
				api := &API{ReadyLog: slog.New(slog.NewJSONHandler(&logs, nil)), Ready: func(ctx context.Context) error {
					select {
					case <-ctx.Done():
						return ctx.Err()
					case <-time.After(c.delay):
						return c.err
					}
				}}
				start := time.Now()
				w := httptest.NewRecorder()
				api.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/readyz", nil))
				if w.Code != c.status {
					t.Fatalf("status = %d, want %d", w.Code, c.status)
				}
				if elapsed := time.Since(start); elapsed != min(c.delay, 3*time.Second) {
					t.Errorf("elapsed = %v", elapsed)
				}
				if c.reason == "" {
					if logs.Len() != 0 {
						t.Errorf("unexpected log %s", logs.String())
					}
					return
				}
				var entry struct{ Level, Msg, Error string }
				if err := json.Unmarshal(logs.Bytes(), &entry); err != nil {
					t.Fatalf("log %q: %v", logs.String(), err)
				}
				if entry.Level != "WARN" || entry.Error != c.reason {
					t.Errorf("log = %+v, want reason %q", entry, c.reason)
				}
				requireErrorCode(t, w.Body.Bytes(), "PROVIDER_UNAVAILABLE")
			})
		})
	}
}
