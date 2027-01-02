package r2

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/s3"

	shared "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

func TestR2SignedRequestAndErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 ") || !strings.HasPrefix(r.URL.Path, "/journey/") {
			t.Error("path style or request signature")
		}
		switch r.URL.Path {
		case "/journey/range":
			if r.Header.Get("Range") != "bytes=3-6" {
				t.Error("range header")
			}
			w.Header().Set("Content-Range", "bytes 3-6/10")
			w.WriteHeader(206)
			_, _ = io.WriteString(w, "3456")
		case "/journey/throttled":
			w.WriteHeader(429)
		default:
			w.WriteHeader(403)
		}
	}))
	defer server.Close()
	a, err := NewCloudflareR2Adapter(CloudflareR2Config{Endpoint: server.URL, Bucket: "journey", AccessKeyID: "fixture", SecretAccessKey: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	signed, err := a.PresignDownload(t.Context(), "folder/name with space", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(signed.URL)
	if err != nil || u.Path != "/journey/folder/name with space" || u.Query().Get("X-Amz-Signature") == "" || u.Query().Get("X-Amz-Expires") != "60" {
		t.Fatal("signed URL path, expiry or signature")
	}
	raw, err := a.GetObjectBytes(t.Context(), "range", &ports.ByteRange{Start: 3, End: 6})
	if err != nil || string(raw) != "3456" {
		t.Fatalf("range %q %v", raw, err)
	}
	for _, c := range []struct {
		key  string
		want error
	}{{"throttled", shared.ErrRateLimited}, {"auth", shared.ErrUnavailable}} {
		if _, err := a.GetObjectBytes(t.Context(), c.key, nil); !errors.Is(err, c.want) {
			t.Fatalf("error %v", err)
		}
	}
}

func TestR2SessionToken(t *testing.T) {
	var got string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("X-Amz-Security-Token")
		_, _ = io.WriteString(w, "body")
	}))
	defer server.Close()
	for _, token := range []string{"", "session"} {
		a, err := NewCloudflareR2Adapter(CloudflareR2Config{Endpoint: server.URL, Bucket: "journey", AccessKeyID: "fixture", SecretAccessKey: "fixture", SessionToken: token})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := a.GetObjectBytes(t.Context(), "object", nil); err != nil || got != token {
			t.Fatalf("request token %q, want %q: %v", got, token, err)
		}
		signed, err := a.PresignDownload(t.Context(), "object", time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(signed.URL)
		if err != nil || u.Query().Get("X-Amz-Security-Token") != token {
			t.Fatalf("presigned URL token, want %q", token)
		}
	}
}

func TestCloudflareR2AdapterMinIO(t *testing.T) {
	image := os.Getenv("JOURNEY_A1_MINIO_IMAGE")
	if image == "" {
		t.Skip("set JOURNEY_A1_MINIO_IMAGE to a local MinIO image")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Minute) // 느린 디스크에서는 컨테이너 시작에 몇 분이 걸린다
	defer cancel()
	var testData [24]byte
	if _, err := rand.Read(testData[:]); err != nil {
		t.Fatal(err)
	}
	secret := hex.EncodeToString(testData[:])
	const access = "journey-local-test"
	command := exec.CommandContext(ctx, "docker", "run", "--rm", "--detach", "--publish", "127.0.0.1::9000", "--tmpfs", "/data",
		"--env", "MINIO_ROOT_USER="+access, "--env", "MINIO_ROOT_PASSWORD="+secret, "--env", "MINIO_BROWSER=off", image, "server", "/data")
	out, err := command.Output()
	if err != nil {
		t.Fatalf("start MinIO: %v", err)
	}
	container := strings.TrimSpace(string(out))
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), time.Minute) // 느린 디스크에서는 종료에 10초 넘게 걸린다
		defer cancel()
		if err := exec.CommandContext(cleanup, "docker", "stop", "-t", "2", container).Run(); err != nil {
			t.Errorf("stop MinIO: %v", err)
		}
	})
	out, err = exec.CommandContext(ctx, "docker", "port", container, "9000/tcp").Output()
	if err != nil {
		t.Fatalf("MinIO port: %v", err)
	}
	endpoint := "http://" + strings.TrimSpace(string(out))
	httpClient := &http.Client{Timeout: 2 * time.Second}
	if err := waitMinIO(ctx, httpClient, endpoint); err != nil {
		t.Fatalf("MinIO health: %v", err)
	}
	const bucket = "journey-test"
	a, err := NewCloudflareR2Adapter(CloudflareR2Config{Endpoint: endpoint, Bucket: bucket, AccessKeyID: access, SecretAccessKey: secret})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: shared.Ptr(bucket)}); err != nil {
		t.Fatal("create MinIO bucket failed")
	}
	const object = "trips/example/original.jpg"
	const contents = "presigned upload range test"
	sum := sha256.Sum256([]byte(contents))
	signed, err := a.PresignUpload(ctx, ports.ObjectUpload{Key: object, MIMEType: "image/jpeg", ByteSize: int64(len(contents)), SHA256Hex: hex.EncodeToString(sum[:]), TTL: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	upload, err := http.NewRequestWithContext(ctx, http.MethodPut, signed.URL, strings.NewReader(contents))
	if err != nil {
		t.Fatal("prepare MinIO upload")
	}
	for k, v := range signed.Headers {
		if strings.EqualFold(k, "Content-Length") {
			length, err := strconv.ParseInt(v, 10, 64)
			if err != nil || length != upload.ContentLength {
				t.Fatal("signed upload size mismatch")
			}
			continue
		}
		upload.Header.Set(k, v)
	}
	resp, err := httpClient.Do(upload)
	if err != nil {
		t.Fatal("MinIO presigned PUT transport")
	}
	_ = resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("MinIO presigned PUT returned %d", resp.StatusCode)
	}
	objectInfo, err := a.client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: shared.Ptr(bucket), Key: shared.Ptr(object)})
	if err != nil || objectInfo.Metadata["sha256"] != hex.EncodeToString(sum[:]) || objectInfo.ContentType == nil || *objectInfo.ContentType != "image/jpeg" {
		t.Fatal("signed object metadata or content type was not stored")
	}
	data, err := a.GetObjectBytes(ctx, object, &ports.ByteRange{Start: 10, End: 15})
	if err != nil || string(data) != "upload" {
		t.Fatalf("MinIO range %q %v", data, err)
	}
	download, err := a.PresignDownload(ctx, object, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	get, err := http.NewRequestWithContext(ctx, http.MethodGet, download.URL, nil)
	if err != nil {
		t.Fatal("prepare MinIO GET")
	}
	resp, err = httpClient.Do(get)
	if err != nil {
		t.Fatal("MinIO presigned GET transport")
	}
	data, err = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil || resp.StatusCode != 200 || string(data) != contents {
		t.Fatalf("presigned GET %d %v", resp.StatusCode, err)
	}
	if err := a.DeleteObject(ctx, object); err != nil {
		t.Fatal(err)
	}
	if _, err := a.GetObjectBytes(ctx, object, nil); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("object after delete %v", err)
	}
	nonSeekable := struct{ io.Reader }{strings.NewReader(contents)}
	if err := a.PutObject(ctx, object, "text/plain", nonSeekable); err != nil {
		t.Fatalf("MinIO streaming PUT: %v", err)
	}
	data, err = a.GetObjectBytes(ctx, object, nil)
	if err != nil || string(data) != contents {
		t.Fatalf("streamed object %q %v", data, err)
	}
	checkMultipart(t, ctx, a)
}

func waitMinIO(ctx context.Context, c *http.Client, endpoint string) error {
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		r, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"/minio/health/ready", nil)
		if err != nil {
			return err
		}
		resp, err := c.Do(r)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == 200 {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
