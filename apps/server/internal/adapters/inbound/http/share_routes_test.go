package http

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/share"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type fakeShares struct {
	share.UseCases
	page    ports.PageRequest
	view    share.PublicShare
	viewErr error
	archive share.Archive
	openErr error
	write   func(io.Writer) error
}

func (f *fakeShares) View(_ context.Context, _ string, page ports.PageRequest) (share.PublicShare, error) {
	f.page = page
	return f.view, f.viewErr
}

func (f *fakeShares) OpenArchive(context.Context, string) (share.Archive, error) {
	return f.archive, f.openErr
}

// WriteArchive는 저장소에서 읽는 것처럼 요청이 취소되면 실패한다.
func (f *fakeShares) WriteArchive(ctx context.Context, w io.Writer, _ share.Archive) error {
	return errors.Join(f.write(w), ctx.Err())
}

func publicMux(fake *fakeShares) *http.ServeMux {
	mux := http.NewServeMux()
	PublicRoutes{Shares: fake, Limits: NewPublicLimiter(), Log: slog.New(slog.DiscardHandler)}.Register(mux)
	return mux
}

func checkPublicHeaders(t *testing.T, name string, header http.Header) {
	t.Helper()
	for key, want := range map[string]string{"X-Robots-Tag": "noindex, nofollow", "Referrer-Policy": "no-referrer", "Cache-Control": "private, no-store"} {
		if got := header.Values(key); len(got) != 1 || got[0] != want {
			t.Errorf("%s: %s = %q", name, key, got)
		}
	}
}

func TestPublicShareResponses(t *testing.T) {
	id, err := domain.ParseID("01941f29-7c00-7000-8000-000000000001")
	if err != nil {
		t.Fatal(err)
	}
	width, on, next := 4000, domain.Date("2026-12-30"), "next"
	fake := &fakeShares{view: share.PublicShare{Kind: share.KindTrip, Title: "겨울 여행", NextCursor: &next,
		Items: []share.PublicItem{{ID: id, Kind: domain.MediaPhoto, ThumbURL: "https://s.example/sm", ViewURL: "https://s.example/lg", WidthPx: &width, TakenOn: &on}},
		Days:  []share.PublicDay{{Date: on}}}}
	get := func(mux http.Handler, path string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		mux.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
		return recorder
	}
	response := get(publicMux(fake), "/api/v1/public/shares/token?limit=2&cursor=abc")
	want := `{"days":[{"cards":[],"date":"2026-12-30","title":null}],"items":[{"height_px":null,"id":"01941f29-7c00-7000-8000-000000000001","kind":"photo",` +
		`"original_url":null,"taken_on":"2026-12-30","thumb_url":"https://s.example/sm","view_url":"https://s.example/lg","width_px":4000}],` +
		`"kind":"trip","nextCursor":"next","title":"겨울 여행"}`
	if body := strings.TrimSpace(response.Body.String()); response.Code != http.StatusOK || body != want {
		t.Fatalf("%d %s", response.Code, body)
	}
	if *fake.page.Limit != 2 || *fake.page.Cursor != "abc" {
		t.Errorf("쪽 %+v", fake.page)
	}
	checkPublicHeaders(t, "성공", response.Header())

	for name, sample := range map[string]struct {
		err    error
		path   string
		status int
	}{
		"없는 토큰":  {domain.ErrNotFound, "/api/v1/public/shares/token", 404},
		"잘못된 쪽":  {nil, "/api/v1/public/shares/token?limit=x", 400},
		"서버 오류":  {errors.New("broken"), "/api/v1/public/shares/token", 500},
		"없는 zip": {domain.ErrNotFound, "/api/v1/public/downloads/token", 404},
	} {
		response := get(publicMux(&fakeShares{viewErr: sample.err, openErr: sample.err}), sample.path)
		if response.Code != sample.status {
			t.Errorf("%s: %d", name, response.Code)
		}
		checkPublicHeaders(t, name, response.Header())
	}

	// 없는 토큰은 1분에 5번까지이다.
	mux := publicMux(&fakeShares{viewErr: domain.ErrNotFound})
	for i := range 6 {
		response = get(mux, "/api/v1/public/shares/token")
		if limited := response.Code == http.StatusTooManyRequests; limited != (i == 5) {
			t.Errorf("%d번째: %d", i+1, response.Code)
		}
	}
	checkPublicHeaders(t, "한도", response.Header())
	if !regexp.MustCompile(`^[1-9]\d*$`).MatchString(response.Header().Get("Retry-After")) {
		t.Errorf("Retry-After %q", response.Header().Get("Retry-After"))
	}
}
