package http

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/share"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// publicServer는 운영과 같은 미들웨어를 거치고 시간 제한만 짧은 서버이다.
func publicServer(t *testing.T, fake *fakeShares) string {
	t.Helper()
	middleware := Middleware{JSONLimit: 1 << 20, Log: slog.New(slog.DiscardHandler),
		Requests: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "requests"}, []string{"method", "route", "status"}),
		Latency:  prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "latency"}, []string{"method", "route"})}
	server := httptest.NewUnstartedServer(middleware.Wrap(publicMux(fake)))
	server.Config.ReadTimeout, server.Config.WriteTimeout = 200*time.Millisecond, 200*time.Millisecond
	server.Start()
	t.Cleanup(server.Close)
	return server.URL + "/api/v1/public/downloads/token"
}

// 쓰기 제한이 남으면 응답이 잘리고, 읽기 제한으로 요청이 취소되면 fakeShares.WriteArchive가 실패한다.
func TestPublicDownloadOutlivesServerTimeouts(t *testing.T) {
	fake := &fakeShares{archive: share.Archive{FileName: "20270102_090000_겨울 여행.zip"}}
	fake.write = func(w io.Writer) error {
		output := zip.NewWriter(w)
		for _, name := range []string{"a.jpg", "b.jpg", "c.jpg", "d.jpg"} {
			file, err := output.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
			if err != nil {
				return err
			}
			if _, err := file.Write(bytes.Repeat([]byte(name), 20_000)); err != nil {
				return err
			}
			time.Sleep(200 * time.Millisecond)
		}
		return output.Close()
	}
	response, err := http.Get(publicServer(t, fake))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(archive.File) != 4 {
		t.Fatalf("zip %v", err)
	}
	checkPublicHeaders(t, "zip", response.Header)
	_, params, err := mime.ParseMediaType(response.Header.Get("Content-Disposition"))
	if err != nil || params["filename"] != fake.archive.FileName || response.Header.Get("Content-Type") != "application/zip" {
		t.Errorf("파일 이름 %v %v", params, err)
	}
}

func TestPublicDownloadFailures(t *testing.T) {
	broken := &fakeShares{archive: share.Archive{FileName: "a.zip"}, write: func(w io.Writer) error {
		if _, err := w.Write(make([]byte, 100_000)); err != nil {
			return err
		}
		return domain.ErrProviderUnavailable
	}}
	response, err := http.Get(publicServer(t, broken))
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.ReadAll(response.Body)
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK || err == nil {
		t.Errorf("중간에 끊긴 zip이 정상으로 끝남: %d", response.StatusCode)
	}

	missing := &fakeShares{archive: share.Archive{FileName: "a.zip"}, write: func(io.Writer) error { return domain.ErrProviderUnavailable }}
	response, err = http.Get(publicServer(t, missing))
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusServiceUnavailable || response.Header.Get("Content-Disposition") != "" ||
		response.Header.Get("Content-Type") != "application/json" {
		t.Errorf("첫 파일을 열지 못함: %d %v", response.StatusCode, response.Header)
	}
	checkPublicHeaders(t, "첫 파일을 열지 못함", response.Header)

	head, err := http.Head(publicServer(t, missing))
	if err != nil {
		t.Fatal(err)
	}
	_ = head.Body.Close()
	if head.StatusCode != http.StatusOK { // 파일을 읽지 않는다.
		t.Errorf("HEAD %d", head.StatusCode)
	}
}

type deadlineRecorder struct {
	*httptest.ResponseRecorder
	deadlines []time.Time
}

func (r *deadlineRecorder) SetWriteDeadline(at time.Time) error {
	r.deadlines = append(r.deadlines, at)
	return nil
}

func TestPublicDownloadRenewsWriteDeadline(t *testing.T) {
	fake := &fakeShares{archive: share.Archive{FileName: "a.zip"}, write: func(w io.Writer) error {
		for range 3 {
			if _, err := w.Write([]byte("zip")); err != nil {
				return err
			}
		}
		return nil
	}}
	recorder := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	begin := time.Now()
	publicMux(fake).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/public/downloads/token", nil))
	end := time.Now()
	if len(recorder.deadlines) != 4 || recorder.Body.String() != "zipzipzip" { // 시작할 때 1회와 쓸 때마다 1회
		t.Fatalf("갱신 %d회, 본문 %q", len(recorder.deadlines), recorder.Body)
	}
	for _, at := range recorder.deadlines {
		if at.Before(begin.Add(archiveWriteTimeout)) || at.After(end.Add(archiveWriteTimeout)) {
			t.Errorf("쓰기 제한 %v", at.Sub(begin))
		}
	}
}

// 받는 쪽이 읽지 않으면 쓰기가 제한 시간 뒤에 실패한다.
func TestArchiveWriterStalledClient(t *testing.T) {
	result := make(chan error, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		body := &archiveWriter{ResponseWriter: w, control: http.NewResponseController(w), timeout: 200 * time.Millisecond}
		data := make([]byte, 1<<20)
		for range 256 {
			if _, err := body.Write(data); err != nil {
				result <- err
				return
			}
		}
		result <- nil
	}))
	defer server.Close()
	conn, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := io.WriteString(conn, "GET / HTTP/1.1\r\nHost: test\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if !errors.Is(err, os.ErrDeadlineExceeded) {
			t.Errorf("멈춘 연결의 쓰기 %v", err)
		}
	case <-time.After(10 * time.Second):
		_ = conn.Close()
		t.Fatal("멈춘 연결의 쓰기가 끝나지 않음")
	}
}
