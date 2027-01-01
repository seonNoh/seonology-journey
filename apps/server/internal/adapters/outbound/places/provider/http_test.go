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

func TestProviderReturnsResponseHeaders(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Fixture-Cost", "0.00123")
		switch r.URL.Path {
		case "/busy":
			w.WriteHeader(http.StatusServiceUnavailable)
		case "/text":
			_, _ = w.Write([]byte("text"))
		default:
			_, _ = w.Write([]byte(`{"ok":true}`))
		}
	}))
	defer s.Close()
	cfg := (HTTP{}).WithDefault(s.URL)
	for _, tc := range []struct {
		path   string
		status int
		fail   bool
	}{{"/", 0, false}, {"/busy", http.StatusServiceUnavailable, true}, {"/text", 0, true}} {
		var out struct{ OK bool }
		header, err := cfg.RequestWithHeaders(t.Context(), http.MethodGet, tc.path, nil, nil, nil, &out)
		if header.Get("X-Fixture-Cost") != "0.00123" || (err != nil) != tc.fail || Status(err) != tc.status || out.OK == tc.fail {
			t.Errorf("%s: %v %v", tc.path, header, err)
		}
	}
	body, header, err := cfg.DoWithHeaders(t.Context(), http.MethodGet, "/", nil, nil, nil)
	plain, plainErr := cfg.Do(t.Context(), http.MethodGet, "/", nil, nil, nil)
	if err != nil || plainErr != nil || string(body) != string(plain) || header.Get("X-Fixture-Cost") != "0.00123" {
		t.Errorf("Do와 다름: %s %s %v %v", body, plain, err, plainErr)
	}
	s.Close()
	if _, header, err := cfg.DoWithHeaders(t.Context(), http.MethodGet, "/", nil, nil, nil); err == nil || header != nil {
		t.Errorf("응답이 없을 때 헤더 %v, 오류 %v", header, err)
	}
}
