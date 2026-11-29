package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

var (
	ErrNotConfigured = fmt.Errorf("configuration missing: %w", domain.ErrProviderUnavailable)
	ErrUnavailable   = domain.ErrProviderUnavailable
	ErrRateLimited   = domain.ErrRateLimited
)

type HTTP struct {
	BaseURL string
	Client  *http.Client
	Timeout time.Duration
}

func (cfg HTTP) WithDefault(baseURL string) HTTP {
	if cfg.BaseURL == "" {
		cfg.BaseURL = baseURL
	}
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	if cfg.Timeout <= 0 {
		cfg.Timeout = 10 * time.Second
	}
	client := http.DefaultClient
	if cfg.Client != nil {
		client = cfg.Client
	}
	copy := *client
	copy.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	cfg.Client = &copy
	return cfg
}

func HTTPURL(value string) bool {
	u, err := url.Parse(value)
	return err == nil && u.Hostname() != "" && (u.Scheme == "https" || u.Scheme == "http") && u.User == nil && u.RawQuery == "" && u.Fragment == ""
}

func (cfg HTTP) Request(ctx context.Context, method, path string, query url.Values, headers http.Header, input, output any) error {
	body, err := cfg.Do(ctx, method, path, query, headers, input)
	if err != nil || output == nil {
		return err
	}
	if json.Unmarshal(body, output) != nil {
		return ErrUnavailable
	}
	return nil
}

func (cfg HTTP) Do(ctx context.Context, method, path string, query url.Values, headers http.Header, input any) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, cfg.Timeout)
	defer cancel()
	endpoint := cfg.BaseURL + path
	if len(query) != 0 {
		endpoint += "?" + query.Encode()
	}
	var body io.Reader
	switch v := input.(type) {
	case nil:
	case url.Values:
		body = strings.NewReader(v.Encode())
	default:
		data, err := json.Marshal(input)
		if err != nil {
			return nil, ErrUnavailable
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, ErrUnavailable
	}
	if headers != nil {
		req.Header = headers.Clone()
	}
	if body != nil && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := cfg.Client.Do(req)
	if err != nil {
		return nil, TransportError(ctx)
	}
	defer func() { _ = resp.Body.Close() }()
	if err := StatusError(resp.StatusCode); err != nil {
		const maxErrorBody = 4096
		data, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
		if resp.StatusCode == http.StatusForbidden {
			var envelope struct {
				Error struct{ Errors []struct{ Reason string } }
			}
			if json.Unmarshal(data, &envelope) == nil {
				for _, item := range envelope.Error.Errors {
					switch item.Reason {
					case "rateLimitExceeded", "userRateLimitExceeded", "quotaExceeded":
						return data, HTTPError{Status: resp.StatusCode, cause: ErrRateLimited}
					}
				}
			}
		}
		return data, err
	}
	const maxResponse = 16 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return nil, TransportError(ctx)
	}
	if len(data) > maxResponse {
		return nil, ErrUnavailable
	}
	return data, nil
}

type HTTPError struct {
	Status int
	cause  error
}

func (e HTTPError) Error() string { return e.cause.Error() }
func (e HTTPError) Unwrap() error { return e.cause }

func Status(err error) int {
	var httpErr HTTPError
	if errors.As(err, &httpErr) {
		return httpErr.Status
	}
	return 0
}

func StatusError(status int) error {
	if status >= 200 && status < 300 {
		return nil
	}
	if status == http.StatusTooManyRequests {
		return HTTPError{Status: status, cause: ErrRateLimited}
	}
	return HTTPError{Status: status, cause: ErrUnavailable}
}

func TransportError(ctx context.Context) error {
	if ctx.Err() != nil {
		return errors.Join(ErrUnavailable, ctx.Err())
	}
	return ErrUnavailable
}

func Ptr[T any](v T) *T { return &v }

func Text(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}
