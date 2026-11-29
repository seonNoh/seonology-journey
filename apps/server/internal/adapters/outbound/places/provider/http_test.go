package provider

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestProviderHTTPDeadline(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(time.Second):
		}
	}))
	defer s.Close()
	cfg := (HTTP{Timeout: 30 * time.Millisecond}).WithDefault(s.URL)
	_, err := cfg.Do(t.Context(), http.MethodGet, "/", nil, nil, nil)
	if !errors.Is(err, ErrUnavailable) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timeout error %v", err)
	}
}

func TestProviderDoesNotFollowRedirects(t *testing.T) {
	var redirected atomic.Bool
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { redirected.Store(true) }))
	defer target.Close()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target.URL, http.StatusFound) }))
	defer s.Close()
	cfg := (HTTP{}).WithDefault(s.URL)
	_, err := cfg.Do(t.Context(), http.MethodGet, "/", nil, http.Header{"Authorization": {"Bearer fixture"}}, nil)
	if !errors.Is(err, ErrUnavailable) || Status(err) != http.StatusFound || redirected.Load() ||
		strings.Contains(err.Error(), "fixture") {
		t.Fatalf("redirect result %v", err)
	}
}
