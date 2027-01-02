package r2

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	shared "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

func testAdapter(t *testing.T, cfg CloudflareR2Config, handler http.HandlerFunc) *CloudflareR2Adapter {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	cfg.Endpoint, cfg.Bucket, cfg.AccessKeyID, cfg.SecretAccessKey = server.URL, "journey", "fixture", "fixture"
	a, err := NewCloudflareR2Adapter(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestStableURL(t *testing.T) {
	a := testAdapter(t, CloudflareR2Config{}, http.NotFound)
	sign := func(at time.Time, request ports.ObjectDownload) ports.SignedURL {
		t.Helper()
		a.now = func() time.Time { return at }
		signed, err := a.PresignObject(t.Context(), request)
		if err != nil {
			t.Fatal(err)
		}
		return signed
	}
	window := time.Date(2026, 11, 29, 6, 0, 0, 0, time.UTC)
	stable := ports.ObjectDownload{Key: "media/2026/a/sm.webp", TTL: 12 * time.Hour, Stable: true}
	first, last := sign(window, stable), sign(window.Add(6*time.Hour-time.Second), stable)
	if first.URL != last.URL || !first.ExpiresAt.Equal(window.Add(12*time.Hour)) || !last.ExpiresAt.Equal(first.ExpiresAt) {
		t.Errorf("같은 시간대의 주소가 다름: %v %v", first, last)
	}
	if next := sign(window.Add(6*time.Hour), stable); next.URL == first.URL {
		t.Error("다음 시간대의 주소가 같음")
	}
	query, err := url.Parse(first.URL)
	if err != nil || query.Query().Get("X-Amz-Date") != "20261129T060000Z" || query.Query().Get("X-Amz-Expires") != "43200" {
		t.Errorf("서명 시각 %v %v", query, err)
	}

	at := window.Add(90 * time.Minute)
	original := ports.ObjectDownload{Key: "media/2026/a/original.heic", TTL: 15 * time.Minute}
	if signed := sign(at, original); !signed.ExpiresAt.Equal(at.Add(15*time.Minute)) || !strings.Contains(signed.URL, "X-Amz-Date=20261129T073000Z") {
		t.Errorf("원본 주소의 시각을 내림: %v", signed)
	}
	for name, request := range map[string]ports.ObjectDownload{
		"no key": {TTL: time.Minute}, "no ttl": {Key: "a"}, "stable too short": {Key: "a", TTL: 6 * time.Hour, Stable: true},
	} {
		if _, err := a.PresignObject(t.Context(), request); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestDownloadFileName(t *testing.T) {
	a := testAdapter(t, CloudflareR2Config{}, http.NotFound)
	for _, name := range []string{"20261129_100203_IMG_0001.HEIC", "20261129_100203_눈 덮인 강.jpg", `20261129_100203_a"b;c.jpg`} {
		signed, err := a.PresignObject(t.Context(), ports.ObjectDownload{Key: "a", TTL: time.Minute, FileName: name})
		if err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(signed.URL)
		if err != nil {
			t.Fatal(err)
		}
		kind, params, err := mime.ParseMediaType(u.Query().Get("response-content-disposition"))
		if err != nil || kind != "attachment" || params["filename"] != name {
			t.Errorf("%q: %q %v %v", name, kind, params, err)
		}
	}
}

func TestPresignPart(t *testing.T) {
	a := testAdapter(t, CloudflareR2Config{}, http.NotFound)
	signed, err := a.PresignPart(t.Context(), ports.PartUpload{Key: "media/2026/a/original.mp4", UploadID: "upload", Number: 512, ByteSize: 8 << 20, TTL: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(signed.URL)
	query := u.Query()
	if err != nil || u.Path != "/journey/media/2026/a/original.mp4" || query.Get("partNumber") != "512" || query.Get("uploadId") != "upload" || query.Get("X-Amz-Expires") != "3600" {
		t.Errorf("조각 주소 %v %v", u, err)
	}
	// 브라우저가 보낼 수 없는 체크섬을 요구하지 않고, 조각의 크기는 서명에 넣는다.
	if query.Get("X-Amz-SignedHeaders") != "content-length;host" || strings.Contains(strings.ToLower(signed.URL), "checksum") || signed.Headers["Content-Length"] != "8388608" {
		t.Errorf("서명한 헤더 %q %v", query.Get("X-Amz-SignedHeaders"), signed.Headers)
	}
	for _, request := range []ports.PartUpload{
		{UploadID: "u", Number: 1, ByteSize: 1, TTL: time.Hour}, {Key: "a", Number: 1, ByteSize: 1, TTL: time.Hour}, {Key: "a", UploadID: "u", ByteSize: 1, TTL: time.Hour},
		{Key: "a", UploadID: "u", Number: maxParts + 1, ByteSize: 1, TTL: time.Hour}, {Key: "a", UploadID: "u", Number: 1, TTL: time.Hour}, {Key: "a", UploadID: "u", Number: 1, ByteSize: 1},
	} {
		if _, err := a.PresignPart(t.Context(), request); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%+v: %v", request, err)
		}
	}
}

func TestMultipartRequests(t *testing.T) {
	var completed, method string
	a := testAdapter(t, CloudflareR2Config{}, func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		fail := func(code string) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = fmt.Fprintf(w, "<Error><Code>%s</Code><Message>x</Message></Error>", code)
		}
		switch {
		case r.Method == http.MethodHead:
			if strings.HasSuffix(r.URL.Path, "/missing") {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Length", "4294967296")
			w.Header().Set("Content-Type", "video/mp4")
		case r.Method == http.MethodPost && query.Has("uploads"):
			if r.Header.Get("Content-Type") != "video/mp4" {
				t.Errorf("형식 %q", r.Header.Get("Content-Type"))
			}
			_, _ = io.WriteString(w, "<InitiateMultipartUploadResult><UploadId>upload-1</UploadId></InitiateMultipartUploadResult>")
		case query.Get("uploadId") == "gone":
			fail("NoSuchUpload")
		case r.Method == http.MethodGet && query.Get("part-number-marker") == "":
			_, _ = io.WriteString(w, `<ListPartsResult><IsTruncated>true</IsTruncated><NextPartNumberMarker>1</NextPartNumberMarker><Part><PartNumber>1</PartNumber><ETag>"a"</ETag><Size>8388608</Size></Part></ListPartsResult>`)
		case r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `<ListPartsResult><IsTruncated>false</IsTruncated><Part><PartNumber>3</PartNumber><ETag>"c"</ETag><Size>10</Size></Part></ListPartsResult>`)
		case r.Method == http.MethodPost:
			body, _ := io.ReadAll(r.Body)
			completed = string(body)
			switch query.Get("uploadId") {
			case "late": // S3는 합치다가 실패하면 200과 함께 오류를 보낸다.
				_, _ = io.WriteString(w, "<Error><Code>InternalError</Code><Message>x</Message></Error>")
			case "changed":
				fail("InvalidPart")
			default:
				_, _ = io.WriteString(w, "<CompleteMultipartUploadResult><Key>x</Key></CompleteMultipartUploadResult>")
			}
		case r.Method == http.MethodDelete:
			method = r.Method
			w.WriteHeader(http.StatusNoContent)
		}
	})
	ctx := t.Context()
	if id, err := a.CreateMultipart(ctx, "k", "video/mp4"); err != nil || id != "upload-1" {
		t.Errorf("시작 %q %v", id, err)
	}
	parts, err := a.ListParts(ctx, "k", "upload-1")
	if want := []ports.ObjectPart{{Number: 1, ETag: `"a"`, ByteSize: 8 << 20}, {Number: 3, ETag: `"c"`, ByteSize: 10}}; err != nil || !slices.Equal(parts, want) {
		t.Errorf("두 쪽으로 나뉜 조각 목록 %v %v", parts, err)
	}
	good := []ports.ObjectPart{{Number: 1, ETag: `"a"`}, {Number: 2, ETag: `"b"`}}
	if err := a.CompleteMultipart(ctx, "k", "upload-1", good); err != nil || strings.Count(completed, "<PartNumber>") != 2 {
		t.Errorf("합치기 %q %v", completed, err)
	}
	if err := a.CompleteMultipart(ctx, "k", "late", good); !errors.Is(err, shared.ErrUnavailable) {
		t.Errorf("200으로 온 오류 %v", err)
	}
	if err := a.CompleteMultipart(ctx, "k", "changed", good); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("바뀐 조각 %v", err)
	}
	if err := a.CompleteMultipart(ctx, "k", "upload-1", []ports.ObjectPart{{Number: 1, ETag: "a"}, {Number: 3, ETag: "c"}}); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("빠진 조각 %v", err)
	}
	if err := a.AbortMultipart(ctx, "k", "upload-1"); err != nil || method != http.MethodDelete {
		t.Errorf("취소 %v", err)
	}
	_, listErr := a.ListParts(ctx, "k", "gone")
	for name, err := range map[string]error{"목록": listErr, "합치기": a.CompleteMultipart(ctx, "k", "gone", good), "취소": a.AbortMultipart(ctx, "k", "gone")} {
		if !errors.Is(err, ports.ErrNoSuchUpload) || !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("끝난 전송의 %s: %v", name, err)
		}
	}
	if info, err := a.HeadObject(ctx, "k"); err != nil || info.ByteSize != 4<<30 || info.MIMEType != "video/mp4" {
		t.Errorf("크기 %+v %v", info, err)
	}
	if _, err := a.HeadObject(ctx, "missing"); !errors.Is(err, domain.ErrNotFound) || errors.Is(err, ports.ErrNoSuchUpload) {
		t.Errorf("없는 파일 %v", err)
	}
}

func TestOpenObject(t *testing.T) {
	const timeout = 150 * time.Millisecond
	closed := make(chan struct{}, 1)
	a := testAdapter(t, CloudflareR2Config{Timeout: timeout, IdleTimeout: timeout}, func(w http.ResponseWriter, r *http.Request) {
		flush := func(text string) {
			_, _ = io.WriteString(w, text)
			_ = http.NewResponseController(w).Flush()
		}
		switch r.URL.Path {
		case "/journey/slow": // 전체는 제한 시간보다 길지만 계속 온다.
			for range 5 {
				flush("ab")
				time.Sleep(timeout / 2)
			}
		case "/journey/range":
			if r.Header.Get("Range") != "bytes=2-4" {
				t.Errorf("구간 %q", r.Header.Get("Range"))
			}
			w.Header().Set("Content-Length", "3")
			w.WriteHeader(http.StatusPartialContent)
			flush("cde")
		case "/journey/stalled":
			flush("ab")
			<-r.Context().Done()
		case "/journey/silent":
			<-r.Context().Done()
		case "/journey/endless":
			for r.Context().Err() == nil {
				flush(strings.Repeat("x", 1024))
			}
			closed <- struct{}{}
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, "<Error><Code>NoSuchKey</Code></Error>")
		}
	})
	stream, err := a.OpenObject(t.Context(), "slow", nil)
	if err != nil {
		t.Fatal(err)
	}
	// 받는 쪽이 느려서 기다린 시간은 세지 않는다.
	first := make([]byte, 2)
	if _, err := io.ReadFull(stream, first); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * timeout)
	rest, err := io.ReadAll(stream)
	if err != nil || string(first)+string(rest) != "ababababab" {
		t.Errorf("제한 시간보다 긴 전송 %q%q %v", first, rest, err)
	}
	_ = stream.Close()

	stream, err = a.OpenObject(t.Context(), "range", &ports.ByteRange{Start: 2, End: 4})
	if err != nil {
		t.Fatal(err)
	}
	if data, err := io.ReadAll(stream); err != nil || string(data) != "cde" || stream.ByteSize != 3 {
		t.Errorf("구간 %q %d %v", data, stream.ByteSize, err)
	}
	_ = stream.Close()

	stream, err = a.OpenObject(t.Context(), "stalled", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadAll(stream); !errors.Is(err, shared.ErrUnavailable) || errors.Is(err, context.Canceled) {
		t.Errorf("멈춘 전송 %v", err)
	}
	_ = stream.Close()
	if _, err := a.OpenObject(t.Context(), "silent", nil); !errors.Is(err, shared.ErrUnavailable) || errors.Is(err, context.Canceled) {
		t.Errorf("응답 없음 %v", err)
	}
	if _, err := a.OpenObject(t.Context(), "missing", nil); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("없는 파일 %v", err)
	}

	stream, err = a.OpenObject(t.Context(), "endless", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = stream.Close()
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Error("닫은 뒤에도 전송이 계속됨")
	}

	ctx, cancel := context.WithCancel(t.Context())
	if stream, err = a.OpenObject(ctx, "endless", nil); err != nil {
		t.Fatal(err)
	}
	cancel()
	if _, err := io.Copy(io.Discard, stream); !errors.Is(err, context.Canceled) {
		t.Errorf("요청 취소 %v", err)
	}
	_ = stream.Close()
	<-closed
}

// checkMultipart는 중간에 끊긴 조각 전송을 이어서 끝내는 과정을 실제 S3 호환 저장소에서 확인한다.
func checkMultipart(t *testing.T, ctx context.Context, a *CloudflareR2Adapter) {
	t.Helper()
	const key, partSize = "media/2026/example/original.mp4", 5 << 20
	content := make([]byte, 2*partSize+1000)
	_, _ = rand.NewChaCha8([32]byte{1}).Read(content)
	uploadID, err := a.CreateMultipart(ctx, key, "video/mp4")
	if err != nil {
		t.Fatal(err)
	}
	send := func(number int, body []byte, signedSize int) int {
		t.Helper()
		signed, err := a.PresignPart(ctx, ports.PartUpload{Key: key, UploadID: uploadID, Number: number, ByteSize: int64(signedSize), TTL: time.Hour})
		if err != nil {
			t.Fatal(err)
		}
		request, err := http.NewRequestWithContext(ctx, http.MethodPut, signed.URL, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		return response.StatusCode
	}
	part := func(number int) []byte { return content[(number-1)*partSize : min(number*partSize, len(content))] }
	for _, number := range []int{1, 3} {
		if status := send(number, part(number), len(part(number))); status != http.StatusOK {
			t.Fatalf("조각 %d: %d", number, status)
		}
	}
	if status := send(2, part(2)[:100], partSize); status == http.StatusOK {
		t.Error("서명한 크기와 다른 조각을 받음")
	}
	parts, err := a.ListParts(ctx, key, uploadID)
	if err != nil || len(parts) != 2 || parts[0].Number != 1 || parts[1].Number != 3 || parts[1].ByteSize != 1000 {
		t.Fatalf("올라간 조각 %+v %v", parts, err)
	}
	if status := send(2, part(2), partSize); status != http.StatusOK {
		t.Fatalf("이어 올린 조각 %d", status)
	}
	if parts, err = a.ListParts(ctx, key, uploadID); err != nil {
		t.Fatal(err)
	}
	if err := a.CompleteMultipart(ctx, key, uploadID, parts); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ListParts(ctx, key, uploadID); !errors.Is(err, ports.ErrNoSuchUpload) {
		t.Errorf("끝난 전송의 조각 목록 %v", err)
	}
	if info, err := a.HeadObject(ctx, key); err != nil || info.ByteSize != int64(len(content)) || info.MIMEType != "video/mp4" {
		t.Errorf("합친 파일 %+v %v", info, err)
	}
	stream, err := a.OpenObject(ctx, key, nil)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.New()
	if _, err := io.Copy(sum, stream); err != nil {
		t.Fatal(err)
	}
	_ = stream.Close()
	if want := sha256.Sum256(content); !bytes.Equal(sum.Sum(nil), want[:]) {
		t.Error("합친 파일의 SHA-256이 다름")
	}
	signed, err := a.PresignObject(ctx, ports.ObjectDownload{Key: key, TTL: 12 * time.Hour, Stable: true, FileName: "20261129_100203_강.mp4"})
	if err != nil {
		t.Fatal(err)
	}
	response, err := http.Head(signed.URL) // GET으로 서명한 주소이므로 HEAD는 거절된다.
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusForbidden {
		t.Errorf("다른 방식의 요청 %d", response.StatusCode)
	}
	if response, err = http.Get(signed.URL); err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	_, params, err := mime.ParseMediaType(response.Header.Get("Content-Disposition"))
	if err != nil || response.StatusCode != http.StatusOK || params["filename"] != "20261129_100203_강.mp4" {
		t.Errorf("내림한 서명 주소 %d %v %v", response.StatusCode, params, err)
	}
	if uploadID, err = a.CreateMultipart(ctx, key+".2", "video/mp4"); err != nil {
		t.Fatal(err)
	}
	if err := a.AbortMultipart(ctx, key+".2", uploadID); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ListParts(ctx, key+".2", uploadID); !errors.Is(err, ports.ErrNoSuchUpload) {
		t.Errorf("취소한 전송 %v", err)
	}
}
