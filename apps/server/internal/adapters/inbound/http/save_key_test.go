package http

import (
	"bytes"
	"errors"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

func TestWithSaveKey(t *testing.T) {
	const key = "0193a5b0-0000-7000-8000-000000000001"
	read := func(method, path, header, body string) (*kit.Request, error) {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if header != "" {
			r.Header.Set("Idempotency-Key", header)
		}
		r, err := withSaveKey(r)
		if err != nil {
			return nil, err
		}
		if left, err := io.ReadAll(r.Body); err != nil || string(left) != body {
			t.Errorf("%s %s: body %q, %v", method, path, left, err)
		}
		request, ok := r.Context().Value(saveKey{}).(kit.Request)
		if !ok {
			return nil, nil
		}
		return &request, nil
	}

	first, err := read("POST", "/api/v1/trips", key, `{"title":"a","tags":[]}`)
	if err != nil || first == nil || first.Key.String() != key || first.Method != "POST" || first.Path != "/api/v1/trips" {
		t.Fatalf("request %+v, %v", first, err)
	}
	same, err := read("POST", "/api/v1/trips", key, `{ "tags": [], "title": "a" }`)
	if err != nil || !bytes.Equal(first.Hash, same.Hash) {
		t.Fatalf("equivalent body: %v", err)
	}
	other, err := read("POST", "/api/v1/trips", key, `{"title":"b","tags":[]}`)
	if err != nil || bytes.Equal(first.Hash, other.Hash) {
		t.Fatalf("different body: %v", err)
	}
	if request, err := read("DELETE", "/api/v1/trips/x", key, ""); err != nil || request == nil || len(request.Hash) == 0 {
		t.Fatalf("delete: %+v, %v", request, err)
	}
	for _, header := range []string{"key", "0193a5b0-0000-4000-8000-000000000001"} {
		if _, err := read("POST", "/api/v1/trips", header, `{}`); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("header %q: %v", header, err)
		}
	}
	for name, c := range map[string][3]string{
		"헤더 없음":  {"POST", "/api/v1/trips", ""},
		"조회":     {"GET", "/api/v1/trips", key},
		"예약표 파일": {"POST", "/api/v1/trips/x/vouchers:parse", key},
		"명세서 파일": {"POST", "/api/v1/ledger/imports:preview", key},
		"다른 경로":  {"POST", "/healthz", key},
	} {
		if request, err := read(c[0], c[1], c[2], "x"); err != nil || request != nil {
			t.Errorf("%s: %+v, %v", name, request, err)
		}
	}
}
