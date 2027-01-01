package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/go-connections/nat"
	"github.com/gen2brain/webp"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const postgisImage = "ghcr.io/cloudnative-pg/postgis:17.11-3.7.0-202611091010-standard-trixie"
const bucket = "journey-test"

func integrationContext(t *testing.T) context.Context {
	t.Helper()
	if os.Getenv("JOURNEY_INTEGRATION") != "1" {
		t.Skip("set JOURNEY_INTEGRATION=1 to start local containers")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	t.Cleanup(cancel)
	return ctx
}

// 컨테이너는 시험 프로세스마다 하나씩 처음 쓸 때 띄우고, 시험마다 새 DB와 빈 버킷을 준다.
// TestServerProcess 하위 프로세스는 컨테이너를 쓰지 않으므로 TestMain에서 띄우지 않는다.
var (
	sharedMu       sync.Mutex
	sharedPG       testcontainers.Container
	sharedPGAddr   string
	sharedMinIO    testcontainers.Container
	sharedMinIOFix minioFixture
)

func TestMain(m *testing.M) {
	code := m.Run()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	for _, c := range []testcontainers.Container{sharedPG, sharedMinIO} {
		if c == nil {
			continue
		}
		// 시간 안에 지우지 못한 컨테이너는 ryuk이 정리한다.
		if err := testcontainers.TerminateContainer(c, testcontainers.StopContext(ctx)); err != nil {
			fmt.Fprintln(os.Stderr, "terminate shared container:", err)
		}
	}
	cancel()
	os.Exit(code)
}

func sharedPostgres() (string, error) {
	sharedMu.Lock()
	defer sharedMu.Unlock()
	if sharedPG != nil {
		return sharedPGAddr, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	c, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image: postgisImage, ExposedPorts: []string{"5432/tcp"}, Entrypoint: []string{"sh", "-ec"},
			Cmd: []string{`bin="$(pg_config --bindir)"
			"$bin/initdb" -D /tmp/journey-pgdata -A trust -U postgres --encoding=UTF8
			printf 'host all all all trust\n' >> /tmp/journey-pgdata/pg_hba.conf
			exec "$bin/postgres" -D /tmp/journey-pgdata -h 0.0.0.0`},
			HostConfigModifier: func(config *container.HostConfig) {
				config.PortBindings = nat.PortMap{"5432/tcp": {{HostIP: "127.0.0.1"}}}
				config.Tmpfs = map[string]string{"/tmp": "rw,mode=1777,size=512m"}
			},
			WaitingFor: wait.ForSQL("5432/tcp", "pgx", func(host string, port nat.Port) string {
				return "postgres://postgres@" + net.JoinHostPort(host, port.Port()) + "/postgres?sslmode=disable"
			}).WithStartupTimeout(3 * time.Minute),
		}, Started: true,
	})
	var endpoint string
	if err == nil {
		endpoint, err = c.PortEndpoint(ctx, "5432/tcp", "")
	}
	if err == nil {
		err = adminExec(ctx, endpoint, "postgres", "CREATE ROLE journey_app LOGIN")
	}
	if err != nil {
		return "", errors.Join(err, testcontainers.TerminateContainer(c))
	}
	sharedPG, sharedPGAddr = c, endpoint
	return endpoint, nil
}

func adminExec(ctx context.Context, endpoint, db, sql string) error {
	conn, err := pgx.Connect(ctx, "postgres://postgres@"+endpoint+"/"+db+"?sslmode=disable")
	if err != nil {
		return err
	}
	_, err = conn.Exec(ctx, sql)
	return errors.Join(err, conn.Close(ctx))
}

func startPostgres(t *testing.T, ctx context.Context) string {
	t.Helper()
	endpoint, err := sharedPostgres()
	must(t, err)
	var id [4]byte
	_, err = rand.Read(id[:])
	must(t, err)
	db := "journey_" + hex.EncodeToString(id[:])
	must(t, adminExec(ctx, endpoint, "postgres", "CREATE DATABASE "+db+" OWNER journey_app"))
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if err := adminExec(ctx, endpoint, "postgres", "DROP DATABASE IF EXISTS "+db+" WITH (FORCE)"); err != nil {
			t.Error(err)
		}
	})
	must(t, adminExec(ctx, endpoint, db, "CREATE EXTENSION postgis; CREATE EXTENSION vector; CREATE EXTENSION pgcrypto"))
	return "postgres://journey_app@" + endpoint + "/" + db + "?sslmode=disable"
}

type minioFixture struct {
	endpoint, user, password string
	storage                  s3Storage
}

func sharedStorage() (minioFixture, error) {
	sharedMu.Lock()
	defer sharedMu.Unlock()
	if sharedMinIO != nil {
		return sharedMinIOFix, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	fixture := minioFixture{user: uuid.NewString(), password: uuid.NewString()}
	c, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image: env("JOURNEY_TEST_MINIO_IMAGE", "journey-minio:s1-local"), ExposedPorts: []string{"9000/tcp"},
			Env: map[string]string{"MINIO_ROOT_USER": fixture.user, "MINIO_ROOT_PASSWORD": fixture.password},
			Cmd: []string{"server", "/data"},
			HostConfigModifier: func(config *container.HostConfig) {
				config.PortBindings = nat.PortMap{"9000/tcp": {{HostIP: "127.0.0.1"}}}
				config.Tmpfs = map[string]string{"/data": "rw,mode=1777,size=256m"}
			},
			WaitingFor: wait.ForHTTP("/minio/health/ready").WithPort("9000/tcp").WithStartupTimeout(2 * time.Minute),
		}, Started: true,
	})
	if err == nil {
		fixture.endpoint, err = c.PortEndpoint(ctx, "9000/tcp", "")
	}
	if err == nil {
		fixture.storage, err = newS3(fixture.endpoint, fixture.user, fixture.password)
	}
	if err != nil {
		return minioFixture{}, errors.Join(err, testcontainers.TerminateContainer(c))
	}
	sharedMinIO, sharedMinIOFix = c, fixture
	return fixture, nil
}

func emptyBucket(ctx context.Context, client *minio.Client) error {
	for object := range client.ListObjects(ctx, bucket, minio.ListObjectsOptions{Recursive: true}) {
		if object.Err != nil {
			return object.Err
		}
		if err := client.RemoveObject(ctx, bucket, object.Key, minio.RemoveObjectOptions{}); err != nil {
			return err
		}
	}
	return nil
}

func startMinIO(t *testing.T, ctx context.Context) minioFixture {
	t.Helper()
	fixture, err := sharedStorage()
	must(t, err)
	client := fixture.storage.client
	exists, err := client.BucketExists(ctx, bucket)
	must(t, err)
	if !exists {
		must(t, client.MakeBucket(ctx, bucket, minio.MakeBucketOptions{}))
	}
	must(t, emptyBucket(ctx, client))
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if err := emptyBucket(ctx, client); err != nil {
			t.Error(err)
		}
	})
	return fixture
}

type s3Storage struct{ client *minio.Client }

var _ ports.StoragePort = s3Storage{}

func newS3(endpoint, user, password string) (s3Storage, error) {
	client, err := minio.New(endpoint, &minio.Options{Creds: credentials.NewStaticV4(user, password, ""), Region: "us-east-1", BucketLookup: minio.BucketLookupPath})
	return s3Storage{client: client}, err
}

func (s s3Storage) PresignUpload(ctx context.Context, req ports.ObjectUpload) (ports.SignedURL, error) {
	headers := make(map[string]string, len(req.Metadata)+1)
	headers["Content-Type"] = req.MIMEType
	signedHeaders := make(http.Header, len(headers))
	signedHeaders.Set("Content-Type", req.MIMEType)
	for name, value := range req.Metadata {
		header := "X-Amz-Meta-" + name
		headers[header] = value
		signedHeaders.Set(header, value)
	}
	u, err := s.client.PresignHeader(ctx, http.MethodPut, bucket, req.Key, req.TTL, nil, signedHeaders)
	if err != nil {
		return ports.SignedURL{}, err
	}
	return ports.SignedURL{URL: u.String(), Headers: headers, ExpiresAt: time.Now().UTC().Add(req.TTL)}, nil
}
func (s s3Storage) PresignDownload(ctx context.Context, key string, ttl time.Duration) (ports.SignedURL, error) {
	u, err := s.client.PresignedGetObject(ctx, bucket, key, ttl, url.Values{})
	if err != nil {
		return ports.SignedURL{}, err
	}
	return ports.SignedURL{URL: u.String(), ExpiresAt: time.Now().UTC().Add(ttl)}, nil
}
func (s s3Storage) GetObjectBytes(ctx context.Context, key string, r *ports.ByteRange) ([]byte, error) {
	opts := minio.GetObjectOptions{}
	if r != nil {
		if err := opts.SetRange(r.Start, r.End); err != nil {
			return nil, err
		}
	}
	object, err := s.client.GetObject(ctx, bucket, key, opts)
	if err != nil {
		return nil, err
	}
	defer func() { _ = object.Close() }()
	return io.ReadAll(object)
}
func (s s3Storage) GetObjectContent(ctx context.Context, key string, r *ports.ByteRange, maxBytes int64) (ports.ObjectContent, error) {
	opts := minio.GetObjectOptions{}
	if r != nil {
		if err := opts.SetRange(r.Start, r.End); err != nil {
			return ports.ObjectContent{}, err
		}
	}
	object, err := s.client.GetObject(ctx, bucket, key, opts)
	if err != nil {
		return ports.ObjectContent{}, err
	}
	defer func() { _ = object.Close() }()
	// Reading first preserves the range and caches its response metadata.
	data, err := io.ReadAll(io.LimitReader(object, maxBytes+1))
	if minio.ToErrorResponse(err).Code == "NoSuchKey" {
		return ports.ObjectContent{}, domain.ErrNotFound
	}
	if err != nil {
		return ports.ObjectContent{}, err
	}
	if int64(len(data)) > maxBytes {
		return ports.ObjectContent{}, domain.ErrValidation
	}
	info, err := object.Stat()
	if err != nil {
		return ports.ObjectContent{}, err
	}
	return ports.ObjectContent{Bytes: data, MIMEType: info.ContentType, Metadata: info.UserMetadata}, nil
}

func (s s3Storage) PutObject(ctx context.Context, key, mime string, data io.Reader) error {
	var length int64 = -1
	if value, ok := data.(interface{ Len() int }); ok {
		length = int64(value.Len())
	}
	_, err := s.client.PutObject(ctx, bucket, key, data, length, minio.PutObjectOptions{ContentType: mime})
	return err
}
func (s s3Storage) DeleteObject(ctx context.Context, key string) error {
	return s.client.RemoveObject(ctx, bucket, key, minio.RemoveObjectOptions{})
}

// The integration binary runs the production entry point with only StoragePort replaced.
func TestServerProcess(t *testing.T) {
	if os.Getenv("JOURNEY_TEST_SERVER_PROCESS") != "1" {
		t.Skip("subprocess only")
	}
	cfg, err := loadConfig()
	must(t, err)
	var override func(*application.Providers)
	if endpoint := os.Getenv("JOURNEY_TEST_S3_ENDPOINT"); endpoint != "" {
		storage, err := newS3(endpoint, os.Getenv("JOURNEY_TEST_S3_USER"), os.Getenv("JOURNEY_TEST_S3_PASSWORD"))
		must(t, err)
		override = func(p *application.Providers) { p.Storage = storage }
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	must(t, run(ctx, cfg, slog.New(slog.NewJSONHandler(os.Stdout, nil)), override))
}

func launchServer(t *testing.T, ctx context.Context, dsn, issuer string, fixture minioFixture, settings ...string) (string, string) {
	t.Helper()
	web, metrics := freePort(t), freePort(t)
	binary, err := os.Executable()
	must(t, err)
	useProduction := fixture.endpoint == "" && os.Getenv("JOURNEY_TEST_SERVER_BINARY") != ""
	args := []string{"-test.run=^TestServerProcess$"}
	if useProduction {
		binary, args = os.Getenv("JOURNEY_TEST_SERVER_BINARY"), nil
	}
	cmd := exec.CommandContext(ctx, binary, args...)
	environment := os.Environ()
	if fixture.endpoint == "" {
		environment = slices.DeleteFunc(environment, func(value string) bool { return strings.HasPrefix(value, "JOURNEY_") })
	}
	cmd.Env = append(environment, "JOURNEY_TEST_SERVER_PROCESS=1", "JOURNEY_DATABASE_URL="+dsn, "JOURNEY_ISSUER_URL="+issuer,
		"JOURNEY_ALLOWED_ADMIN_SUBS=admin-1,admin-2", "JOURNEY_HTTP_ADDR="+web, "JOURNEY_METRICS_ADDR="+metrics,
		"JOURNEY_TEST_S3_ENDPOINT="+fixture.endpoint, "JOURNEY_TEST_S3_USER="+fixture.user, "JOURNEY_TEST_S3_PASSWORD="+fixture.password)
	cmd.Env = append(cmd.Env, settings...)
	var logs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &logs, &logs
	must(t, cmd.Start())
	t.Cleanup(func() {
		_ = cmd.Process.Signal(os.Interrupt)
		finished := make(chan error, 1)
		go func() { finished <- cmd.Wait() }()
		select {
		case err := <-finished:
			if err != nil {
				t.Errorf("server subprocess: %v\n%s", err, logs.String())
			}
		case <-time.After(15 * time.Second):
			_ = cmd.Process.Kill()
			<-finished
			t.Error("server shutdown timeout")
		}
	})
	return "http://" + web, "http://" + metrics
}

func freePort(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	address := listener.Addr().String()
	must(t, listener.Close())
	return address
}

func waitReady(t *testing.T, ctx context.Context, endpoint string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"/readyz", nil)
		must(t, err)
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == 200 {
				return
			}
		}
		select {
		case <-ctx.Done():
			t.Fatal("server readiness timed out")
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func jwks(t *testing.T) (string, func(string, string) string) {
	t.Helper()
	issuer, sign := jwksSigner(t)
	return issuer, func(sub, user string) string {
		return sign(sub, user, "journey-web", []string{"seonology-journey", "account"}, time.Now().Add(time.Hour))
	}
}

func jwksSigner(t *testing.T) (string, func(string, string, string, []string, time.Time) string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	must(t, err)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kid": "test", "kty": "RSA", "alg": "RS256", "use": "sig", "n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
		}}})
	}))
	t.Cleanup(server.Close)
	return server.URL, func(sub, user, azp string, aud []string, expiresAt time.Time) string {
		token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{"sub": sub, "iss": server.URL, "aud": aud, "azp": azp,
			"exp": expiresAt.Unix(), "preferred_username": user, "realm_access": map[string]any{"roles": []string{"journey-admin"}}})
		token.Header["kid"] = "test"
		value, err := token.SignedString(key)
		must(t, err)
		return value
	}
}

type apiClient struct {
	t           *testing.T
	ctx         context.Context
	addr, token string
}

func (api apiClient) request(method, path string, in any, status int, out any) {
	api.t.Helper()
	api.requestWithLanguage(method, path, in, status, out, "")
}

func (api apiClient) requestWithLanguage(method, path string, in any, status int, out any, language string) {
	api.t.Helper()
	var body io.Reader
	if in != nil {
		data, err := json.Marshal(in)
		must(api.t, err)
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(api.ctx, method, api.addr+path, body)
	must(api.t, err)
	req.Header.Set("Authorization", "Bearer "+api.token)
	req.Header.Set("Content-Type", "application/json")
	if language != "" {
		req.Header.Set("Accept-Language", language)
	}
	resp, err := http.DefaultClient.Do(req)
	must(api.t, err)
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != status {
		data, _ := io.ReadAll(resp.Body)
		api.t.Fatalf("%s %s: status %d, want %d: %s", method, path, resp.StatusCode, status, data)
	}
	if out != nil {
		must(api.t, json.NewDecoder(resp.Body).Decode(out))
	}
}

func dialRoom(t *testing.T, ctx context.Context, base, id, token string) *websocket.Conn {
	t.Helper()
	conn, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(base, "http")+"/ws/v1/trips/"+id, &websocket.DialOptions{Subprotocols: []string{"bearer", token}})
	if err != nil && resp != nil {
		t.Fatalf("websocket status %d: %v", resp.StatusCode, err)
	}
	must(t, err)
	if conn.Subprotocol() != "bearer" {
		t.Fatal("server did not select bearer subprotocol")
	}
	t.Cleanup(func() { _ = conn.CloseNow() })
	return conn
}

func event(t *testing.T, ctx context.Context, c *websocket.Conn, kind string, data any) {
	t.Helper()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	for {
		_, body, err := c.Read(ctx)
		must(t, err)
		var current struct {
			Type string
			Data json.RawMessage
		}
		must(t, json.Unmarshal(body, &current))
		if current.Type == kind {
			must(t, json.Unmarshal(current.Data, data))
			return
		}
	}
}

func TestJourneyEndToEnd(t *testing.T) {
	ctx := integrationContext(t)
	dsn := startPostgres(t, ctx)
	fixture := startMinIO(t, ctx)
	issuer, token := jwks(t)
	one, metrics := launchServer(t, ctx, dsn, issuer, fixture)
	two, _ := launchServer(t, ctx, dsn, issuer, fixture)
	waitReady(t, ctx, one)
	waitReady(t, ctx, two)
	alice, bob := token("admin-1", "seon"), token("admin-2", "kkogu")
	api := apiClient{t: t, ctx: ctx, addr: one, token: alice}
	var trip struct {
		Trip struct{ ID string }
		Days []struct{ ID string }
	}
	api.request("POST", "/api/v1/trips", map[string]any{"title": "S1", "start_date": "2026-11-29", "end_date": "2026-11-30", "status": "ongoing", "live_share_on": true}, 201, &trip)
	if len(trip.Days) != 2 {
		t.Fatalf("trip days = %d", len(trip.Days))
	}
	path := "/api/v1/trips/" + trip.Trip.ID
	connOne, connTwo := dialRoom(t, ctx, one, trip.Trip.ID, alice), dialRoom(t, ctx, two, trip.Trip.ID, bob)

	var first struct {
		ID      string
		Version int
	}
	for _, kind := range []string{"schedule", "transit", "lodging", "dining", "visit_candidate", "etc"} {
		var card struct {
			ID      string
			Version int
		}
		body := map[string]any{"title": kind, "category": kind, "details": map[string]any{"category": kind}}
		if kind != "visit_candidate" {
			body["day_id"] = trip.Days[0].ID
		}
		if kind == "schedule" {
			body["start_at"] = "2026-11-29T10:00:00+09:00"
			body["end_at"] = "2026-11-29T10:45:00+09:00"
			body["geom"] = map[string]float64{"lat": 35.5, "lng": 139.5}
		}
		api.request("POST", path+"/cards", body, 201, &card)
		for _, conn := range []*websocket.Conn{connOne, connTwo} {
			var changed struct {
				Action string
				Card   struct{ ID string }
			}
			event(t, ctx, conn, "card.changed", &changed)
			if changed.Action != "created" || changed.Card.ID != card.ID {
				t.Fatalf("unexpected card event: %+v", changed)
			}
		}
		if kind == "schedule" {
			first = card
		}
		if kind == "visit_candidate" {
			api.request("POST", path+"/cards:reorder", map[string]any{"items": []map[string]any{{"card_id": card.ID, "version": card.Version, "day_id": trip.Days[1].ID, "sort_order": 1250}}}, 204, nil)
			for _, conn := range []*websocket.Conn{connOne, connTwo} {
				var changed struct{ Action string }
				event(t, ctx, conn, "card.changed", &changed)
				if changed.Action != "reordered" {
					t.Fatalf("unexpected reorder event: %+v", changed)
				}
			}
		}
	}
	api.request("PATCH", "/api/v1/cards/"+first.ID, map[string]any{"version": 1, "title": "Edited"}, 200, nil)
	var conflict struct {
		Error struct {
			Code           string
			CurrentVersion int
			TraceID        string
		}
	}
	api.request("PATCH", "/api/v1/cards/"+first.ID, map[string]any{"version": 1, "title": "Stale"}, 409, &conflict)
	if conflict.Error.Code != "VERSION_CONFLICT" || conflict.Error.CurrentVersion != 2 || conflict.Error.TraceID == "" {
		t.Fatalf("unexpected conflict: %+v", conflict)
	}
	unauthorized := apiClient{t: t, ctx: ctx, addr: one, token: token("unknown", "seon")}
	unauthorized.request("GET", "/api/v1/trips", nil, 403, nil)
	api.request("GET", "/api/v1/integrations/places:search?q=station", nil, 503, nil)
	checkPresence(t, ctx, connOne, connTwo)
	photo := fixtureJPEG(t)
	total, stages := measurePhotos(t, api, path, metrics, photo, fixture.storage, first.ID, trip.Days[0].ID, connOne, connTwo)
	slices.Sort(total)
	t.Logf("media:confirm server processing n=%d p50=%s p95=%s", len(total), total[14], total[28])
	for _, stage := range []string{"range_read", "exif", "matching_query", "decode", "resize", "webp_encode", "upload"} {
		result := stages[stage]
		t.Logf("media:confirm stage %s: calls=%d mean=%s", stage, result.count, result.sum/time.Duration(max(result.count, 1)))
	}
}

func measurePhotos(t *testing.T, api apiClient, path, metrics string, photo []byte, storage s3Storage, card, day string, clients ...*websocket.Conn) ([]time.Duration, map[string]measurement) {
	t.Helper()
	samples := make([]time.Duration, 0, 30)
	first := readMetrics(t, api.ctx, metrics)
	prior := first
	for i := range 30 {
		raw := append(bytes.Clone(photo), byte(i))
		sum := sha256.Sum256(raw)
		input := map[string]any{"media_type": "photo", "sha256_hex": hex.EncodeToString(sum[:]), "mime_type": "image/jpeg", "byte_size": len(raw)}
		var result struct {
			Upload struct {
				ID        string `json:"media_id"`
				ObjectKey string `json:"object_key"`
				URL       string `json:"upload_url"`
				Headers   map[string]string
			}
		}
		api.request("POST", path+"/media:presign", input, 200, &result)
		req, err := http.NewRequestWithContext(api.ctx, http.MethodPut, result.Upload.URL, bytes.NewReader(raw))
		must(t, err)
		for k, v := range result.Upload.Headers {
			req.Header.Set(k, v)
		}
		resp, err := http.DefaultClient.Do(req)
		must(t, err)
		_ = resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("presigned upload status %d", resp.StatusCode)
		}
		input["media_id"], input["object_key"] = result.Upload.ID, result.Upload.ObjectKey
		var media struct {
			ID      string
			CardID  string `json:"card_id"`
			DayID   string `json:"day_id"`
			Width   int    `json:"width_px"`
			Height  int    `json:"height_px"`
			TakenTZ string `json:"taken_tz"`
			Geom    domain.Point
		}
		api.request("POST", path+"/media:confirm", input, 200, &media)
		if media.ID != result.Upload.ID || media.CardID != card || media.DayID != day || media.Width != 4000 || media.Height != 3000 ||
			media.TakenTZ != "+09:00" || media.Geom.Lat != 35.5 || media.Geom.Lng != 139.5 {
			t.Fatalf("unexpected confirmed media: %+v", media)
		}
		current := readMetrics(t, api.ctx, metrics)
		if current["total"].count-prior["total"].count != 1 {
			t.Fatal("confirmation observation missing")
		}
		samples = append(samples, current["total"].sum-prior["total"].sum)
		prior = current
		for _, conn := range clients {
			var updated struct {
				ID     string `json:"media_id"`
				CardID string `json:"card_id"`
			}
			event(t, api.ctx, conn, "media.updated", &updated)
			if updated.ID != media.ID || updated.CardID != card {
				t.Fatalf("unexpected media event: %+v", updated)
			}
		}
		if i == 0 {
			for _, width := range []int{400, 1600} {
				key := strings.TrimSuffix(result.Upload.ObjectKey, "original.jpg") + fmt.Sprintf("thumb-%d.webp", width)
				raw, err := storage.GetObjectBytes(api.ctx, key, nil)
				must(t, err)
				config, err := webp.DecodeConfig(bytes.NewReader(raw))
				must(t, err)
				if config.Height != width || config.Width != width*3/4 {
					t.Fatalf("orientation missing: %s %dx%d", key, config.Width, config.Height)
				}
			}
		}
	}
	for stage, value := range prior {
		value.sum -= first[stage].sum
		value.count -= first[stage].count
		prior[stage] = value
	}
	return samples, prior
}

type measurement struct {
	sum   time.Duration
	count int
}

func readMetrics(t *testing.T, ctx context.Context, addr string) map[string]measurement {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, addr+"/metrics", nil)
	must(t, err)
	resp, err := http.DefaultClient.Do(req)
	must(t, err)
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != 200 {
		t.Fatalf("metrics status %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(resp.Body)
	must(t, err)
	result := map[string]measurement{}
	const prefix = "journey_media_confirm_stage_duration_seconds_"
	for _, line := range strings.Split(string(raw), "\n") {
		if !strings.HasPrefix(line, prefix) {
			continue
		}
		metric, sample, ok := strings.Cut(line, " ")
		if !ok {
			continue
		}
		label := strings.Index(metric, `stage="`)
		if label < 0 {
			continue
		}
		stage, _, _ := strings.Cut(metric[label+7:], `"`)
		item := result[stage]
		if strings.HasPrefix(metric, prefix+"sum{") {
			seconds, err := strconv.ParseFloat(sample, 64)
			must(t, err)
			item.sum = time.Duration(seconds * float64(time.Second))
		} else if strings.HasPrefix(metric, prefix+"count{") {
			item.count, err = strconv.Atoi(sample)
			must(t, err)
		}
		result[stage] = item
	}
	return result
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func checkPresence(t *testing.T, ctx context.Context, one, two *websocket.Conn) {
	t.Helper()
	for _, sample := range []struct {
		accuracy int
		latitude float64
	}{{101, 35.51}, {100, 35.5}} {
		body, err := json.Marshal(map[string]any{"type": "presence.location", "sentAt": time.Now().UTC(), "data": map[string]any{
			"lat": sample.latitude, "lng": 139.5, "accuracy_m": sample.accuracy, "battery_pct": 75, "recorded_at": time.Now().UTC(),
		}})
		must(t, err)
		must(t, one.Write(ctx, websocket.MessageText, body))
	}
	for {
		var partner struct {
			Username string
			Location *struct {
				Lat      float64
				Accuracy int `json:"accuracy_m"`
			}
		}
		event(t, ctx, two, "presence.partner", &partner)
		if partner.Location == nil {
			continue
		}
		if partner.Username != "seon" || partner.Location.Accuracy != 100 || partner.Location.Lat != 35.5 {
			t.Fatalf("unexpected partner location: %+v", partner.Location)
		}
		break
	}
}
