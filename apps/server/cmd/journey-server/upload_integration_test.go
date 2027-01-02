package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/minio/minio-go/v7"

	api "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres"
	pgkit "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	pgmedia "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/r2"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	mediafile "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
	"git.seonology.com/seonology/seonology-journey/apps/server/migrations"
)

// uploadDetails는 갤러리 대신 완료 응답을 만든다.
type uploadDetails struct {
	store  pgmedia.Uploads
	signer media.Signer
}

func (d uploadDetails) GetMedia(ctx context.Context, _ string, id domain.ID) (media.Detail, error) {
	item, err := d.store.GetItem(ctx, id)
	if err != nil {
		return media.Detail{}, err
	}
	variants, err := pgmedia.Variants(ctx, d.store.DB(ctx), []domain.ID{id})
	if err != nil {
		return media.Detail{}, err
	}
	view, err := media.Sign(ctx, d.signer, item, variants[id])
	return media.Detail{MediaView: view}, err
}

// failingStorage는 fail에 오류가 있는 동안 조각 전송의 시작과 목록을 거절한다.
type failingStorage struct {
	ports.MediaStoragePort
	fail atomic.Pointer[error]
}

func (s *failingStorage) CreateMultipart(ctx context.Context, key, mime string) (string, error) {
	if err := s.fail.Load(); err != nil {
		return "", *err
	}
	return s.MediaStoragePort.CreateMultipart(ctx, key, mime)
}

func (s *failingStorage) ListParts(ctx context.Context, key, uploadID string) ([]ports.ObjectPart, error) {
	if err := s.fail.Load(); err != nil {
		return nil, *err
	}
	return s.MediaStoragePort.ListParts(ctx, key, uploadID)
}

type uploadFixture struct {
	t       *testing.T
	ctx     context.Context
	db      *pgx.Conn
	minio   *minio.Client
	storage *failingStorage
	offset  atomic.Int64
	seon    apiClient
	kkogu   apiClient
	trip    string
}

type uploadAnswer struct {
	ID              string  `json:"id"`
	MediaID         string  `json:"media_id"`
	Status          string  `json:"status"`
	PartCount       int     `json:"part_count"`
	PartSize        *int    `json:"part_size"`
	ExistingMediaID *string `json:"existing_media_id"`
	UploadedParts   []struct {
		Number   int    `json:"number"`
		ETag     string `json:"etag"`
		ByteSize int64  `json:"byte_size"`
	} `json:"uploaded_parts"`
	Target *uploadTarget `json:"target"`
}

type uploadTarget struct {
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
}

type uploadDetail struct {
	Media struct {
		ID string `json:"id"`
	} `json:"media"`
	OriginalState    string `json:"original_state"`
	ProcessingStatus string `json:"processing_status"`
}

func newUploadFixture(t *testing.T) *uploadFixture {
	ctx := integrationContext(t)
	files := startMinIO(t, ctx)
	dsn := startPostgres(t, ctx)
	store, err := postgres.Open(ctx, dsn, migrations.Files)
	must(t, err)
	t.Cleanup(store.Close)
	conn, err := pgx.Connect(ctx, dsn)
	must(t, err)
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	adapter, err := r2.NewCloudflareR2Adapter(r2.CloudflareR2Config{Endpoint: "http://" + files.endpoint, Bucket: bucket, AccessKeyID: files.user,
		SecretAccessKey: files.password, Region: "us-east-1", Timeout: 20 * time.Second})
	must(t, err)

	f := &uploadFixture{t: t, ctx: ctx, db: conn, minio: files.storage.client, storage: &failingStorage{MediaStoragePort: adapter}, trip: uploadID(t)}
	uploads := pgmedia.Uploads{Source: store}
	types := setOf("image/jpeg,image/png,image/webp,image/heic,image/heif,image/avif,video/mp4,video/webm,video/quicktime,application/pdf")
	service := &media.Uploads{Tx: store, Store: uploads, Jobs: pgkit.Jobs{Source: store}, Storage: f.storage, Details: uploadDetails{uploads, adapter},
		MIMETypes: types, VideoLimit: mediafile.MaxVideoBytes, Log: slog.New(slog.DiscardHandler),
		Now: func() time.Time { return time.Now().Add(time.Duration(f.offset.Load())) }}
	issuer, sign := jwks(t)
	auth := &api.Authenticator{Issuer: issuer, Audience: "seonology-journey", ClientIDs: map[string]bool{"journey-web": true},
		AdminSubs: map[string]bool{"admin-1": true, "admin-2": true}, Users: postgres.Users{Store: store}, JWKS: &api.KeySet{URL: issuer, Client: http.DefaultClient}}
	server := httptest.NewServer(auth.RequireJourneyAdmin((&api.API{Uploads: service}).Handler()))
	t.Cleanup(server.Close)
	f.seon = apiClient{t: t, ctx: ctx, addr: server.URL, token: sign("admin-1", "seon")}
	f.kkogu = apiClient{t: t, ctx: ctx, addr: server.URL, token: sign("admin-2", "kkogu")}
	// 첫 요청이 사용자를 등록한다.
	for _, client := range []apiClient{f.seon, f.kkogu} {
		client.request("GET", "/api/v1/uploads/"+uploadID(t), nil, 404, nil)
	}
	f.exec(`INSERT INTO trips (id,title,countries,start_date,end_date,timezone,status,created_by,updated_by,created_at,updated_at)
		VALUES ($1,'여행','{JP}','2026-12-31','2027-01-03','Asia/Tokyo','ongoing','admin-1','admin-1',now(),now())`, f.trip)
	return f
}

// with는 하위 시험의 실패가 그 시험에 기록되게 한다.
func (f *uploadFixture) with(t *testing.T) *uploadFixture {
	f.t, f.seon.t, f.kkogu.t = t, t, t
	return f
}

func (f *uploadFixture) exec(sql string, args ...any) {
	f.t.Helper()
	_, err := f.db.Exec(f.ctx, sql, args...)
	must(f.t, err)
}

func (f *uploadFixture) value(sql string, args ...any) string {
	f.t.Helper()
	var value *string
	must(f.t, f.db.QueryRow(f.ctx, "SELECT ("+sql+")::text", args...).Scan(&value))
	if value == nil {
		return "<null>"
	}
	return *value
}

func (f *uploadFixture) expect(want, sql string, args ...any) {
	f.t.Helper()
	if got := f.value(sql, args...); got != want {
		f.t.Errorf("%s = %q, want %q", sql, got, want)
	}
}

func uploadID(t *testing.T) string {
	t.Helper()
	id, err := uuid.NewV7()
	must(t, err)
	return id.String()
}

func randomFile(t *testing.T, head string, size int) []byte {
	t.Helper()
	data := make([]byte, size)
	_, err := rand.Read(data)
	must(t, err)
	copy(data, head)
	return data
}

const jpegHead = "\xff\xd8\xff\xe0"

func videoFile(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("../../internal/domain/media/testdata/" + name)
	must(t, err)
	// 시험마다 SHA-256이 다르도록 내용을 무시하는 상자를 붙인다.
	return append(append(data, "\x00\x00\x00\x18free"...), randomFile(t, "", 16)...)
}

func fileHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (f *uploadFixture) body(role, mime string, data []byte, more map[string]any) map[string]any {
	body := map[string]any{"id": uploadID(f.t), "media_id": uploadID(f.t), "role": role, "trip_id": f.trip, "mime_type": mime,
		"byte_size": len(data), "sha256_hex": fileHash(data)}
	maps.Copy(body, more)
	return body
}

func (f *uploadFixture) create(body map[string]any, status int) uploadAnswer {
	f.t.Helper()
	var out uploadAnswer
	if status != 201 {
		f.seon.request("POST", "/api/v1/uploads", body, status, nil)
		return out
	}
	f.seon.request("POST", "/api/v1/uploads", body, status, &out)
	return out
}

func (f *uploadFixture) get(id any) uploadAnswer {
	f.t.Helper()
	var out uploadAnswer
	f.seon.request("GET", fmt.Sprint("/api/v1/uploads/", id), nil, 200, &out)
	return out
}

func (f *uploadFixture) put(target uploadTarget, data []byte) string {
	f.t.Helper()
	req, err := http.NewRequestWithContext(f.ctx, http.MethodPut, target.URL, bytes.NewReader(data))
	must(f.t, err)
	for name, value := range target.Headers {
		req.Header.Set(name, value)
	}
	resp, err := http.DefaultClient.Do(req)
	must(f.t, err)
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != 200 {
		text, _ := io.ReadAll(resp.Body)
		f.t.Fatalf("저장소의 응답 %d: %s", resp.StatusCode, text)
	}
	return resp.Header.Get("ETag")
}

// sendParts는 조각의 주소를 받아 올리고 ETag를 반환한다.
func (f *uploadFixture) sendParts(id any, data []byte, numbers ...int) map[int]string {
	f.t.Helper()
	var signed struct {
		Parts []struct {
			Number int          `json:"number"`
			Target uploadTarget `json:"target"`
		} `json:"parts"`
	}
	f.seon.request("POST", fmt.Sprintf("/api/v1/uploads/%v/parts:sign", id), map[string]any{"numbers": numbers}, 200, &signed)
	etags := make(map[int]string)
	for _, part := range signed.Parts {
		start := (part.Number - 1) * media.PartSize
		etags[part.Number] = f.put(part.Target, data[start:min(len(data), start+media.PartSize)])
	}
	return etags
}

func (f *uploadFixture) send(view uploadAnswer, data []byte) {
	f.t.Helper()
	if view.Target != nil {
		f.put(*view.Target, data)
		return
	}
	numbers := make([]int, view.PartCount)
	for i := range numbers {
		numbers[i] = i + 1
	}
	f.sendParts(view.ID, data, numbers...)
}

func (f *uploadFixture) complete(id any, status int) uploadDetail {
	f.t.Helper()
	var out uploadDetail
	if status != 200 {
		f.seon.request("POST", fmt.Sprintf("/api/v1/uploads/%v/complete", id), map[string]any{}, status, nil)
		return out
	}
	f.seon.request("POST", fmt.Sprintf("/api/v1/uploads/%v/complete", id), map[string]any{}, 200, &out)
	return out
}

// upload는 파일 하나를 끝까지 올린다.
func (f *uploadFixture) upload(body map[string]any, data []byte) uploadDetail {
	f.t.Helper()
	f.send(f.create(body, 201), data)
	return f.complete(body["id"], 200)
}

func (f *uploadFixture) stored(key string) []byte {
	f.t.Helper()
	object, err := f.minio.GetObject(f.ctx, bucket, key, minio.GetObjectOptions{})
	must(f.t, err)
	defer func() { _ = object.Close() }()
	data, err := io.ReadAll(object)
	must(f.t, err)
	return data
}

// multiparts는 사진의 폴더에서 끝나지 않은 조각 전송의 수이다. MinIO는 정확한 키로만 목록을 준다.
func (f *uploadFixture) multiparts(id any) int {
	f.t.Helper()
	key := f.value("SELECT r2_key FROM media_uploads WHERE id=$1", id)
	core := minio.Core{Client: f.minio}
	list, err := core.ListMultipartUploads(f.ctx, bucket, key, "", "", "", 100)
	must(f.t, err)
	return len(list.Uploads)
}

const jobCount = "SELECT count(*) FROM outbox_jobs WHERE job_type=$1 AND payload=to_jsonb($2::text)"

func TestUploadIntegration(t *testing.T) {
	f := newUploadFixture(t)
	run := func(name string, test func(t *testing.T)) {
		t.Run(name, func(t *testing.T) {
			f.offset.Store(0)
			f.with(t)
			test(t)
		})
		f.with(t)
	}

	run("20MiB를 이어 올리면 원본과 같다", func(t *testing.T) {
		data := randomFile(t, jpegHead, 20<<20)
		body := f.body("original", "image/jpeg", data, map[string]any{"taken_at": "2026-12-31T15:30:00Z", "taken_tz": "Asia/Tokyo",
			"location": map[string]any{"lat": 35.6586, "lng": 139.7454}, "original_name": "IMG_1.jpg", "face_score": 0.75, "width_px": 10})
		id := body["id"]
		view := f.create(body, 201)
		if view.Status != "open" || view.PartCount != 3 || view.PartSize == nil || *view.PartSize != 8<<20 || view.Target != nil || len(view.UploadedParts) != 0 {
			t.Fatalf("시작 %+v", view)
		}
		first := f.sendParts(id, data, 1)
		for name, view := range map[string]uploadAnswer{"GET": f.get(id), "POST": f.create(body, 201)} {
			if len(view.UploadedParts) != 1 || view.UploadedParts[0].Number != 1 || view.UploadedParts[0].ByteSize != 8<<20 || view.UploadedParts[0].ETag != first[1] {
				t.Fatalf("%s: 올라간 조각 %+v", name, view.UploadedParts)
			}
		}
		f.complete(id, 400)
		if got := f.get(id).Status; got != "open" {
			t.Fatalf("조각이 모자란 완료 뒤의 상태 %s", got)
		}
		for _, numbers := range [][]int{{0}, {4}, {1, 1}, {}, make([]int, 101)} {
			f.seon.request("POST", fmt.Sprintf("/api/v1/uploads/%v/parts:sign", id), map[string]any{"numbers": numbers}, 400, nil)
		}
		for _, request := range [][2]string{{"GET", ""}, {"DELETE", ""}, {"POST", "/complete"}} {
			var in any
			if request[0] == "POST" {
				in = map[string]any{}
			}
			f.kkogu.request(request[0], fmt.Sprint("/api/v1/uploads/", id)+request[1], in, 404, nil)
		}

		rest := f.sendParts(id, data, 2, 3)
		f.seon.request("POST", fmt.Sprintf("/api/v1/uploads/%v/complete", id),
			map[string]any{"parts": []any{map[string]any{"number": 2, "etag": "다른 값"}}}, 400, nil)
		var detail uploadDetail
		f.seon.request("POST", fmt.Sprintf("/api/v1/uploads/%v/complete", id), map[string]any{"parts": []any{
			map[string]any{"number": 1, "etag": strings.Trim(first[1], `"`)}, map[string]any{"number": 3, "etag": rest[3]}}}, 200, &detail)
		if detail.Media.ID != body["media_id"] || detail.OriginalState != "stored" || detail.ProcessingStatus != "pending" {
			t.Fatalf("완료 %+v", detail)
		}
		key := f.value("SELECT r2_original_key FROM media_items WHERE id=$1", body["media_id"])
		if got := fileHash(f.stored(key)); got != body["sha256_hex"] {
			t.Fatalf("내려받은 원본의 SHA-256 %s, want %s", got, body["sha256_hex"])
		}
		f.expect("2027-01-01|Asia/Tokyo|IMG_1.jpg|0.75|10|35.6586|139.7454|photo|admin-1",
			"SELECT concat_ws('|',taken_on,taken_tz,original_name,face_score,width_px,ST_Y(geom::geometry),ST_X(geom::geometry),media_type,uploader_sub) FROM media_items WHERE id=$1", body["media_id"])
		f.complete(id, 200)
		f.expect("1", jobCount, "media.process", body["media_id"])
		f.expect("0", jobCount, "media.verify", body["media_id"])
		f.expect("media.process:"+fmt.Sprint(body["media_id"])+":"+fmt.Sprint(id), "SELECT dedup_key FROM outbox_jobs WHERE payload=to_jsonb($1::text)", body["media_id"])
		if view := f.create(body, 201); view.Status != "done" || view.ExistingMediaID == nil || *view.ExistingMediaID != body["media_id"] {
			t.Errorf("완료한 번호의 재요청 %+v", view)
		}
		f.seon.request("DELETE", fmt.Sprint("/api/v1/uploads/", id), nil, 404, nil)
	})

	run("크기와 형식 제한", func(t *testing.T) {
		small := randomFile(t, jpegHead, 100)
		for name, edit := range map[string]map[string]any{
			"사진 200MiB 초과": {"byte_size": 200<<20 + 1}, "동영상 4GiB 초과": {"mime_type": "video/mp4", "byte_size": int64(4<<30 + 1)},
			"PDF": {"mime_type": "application/pdf"}, "모르는 형식": {"mime_type": "image/gif"}, "없는 여행": {"trip_id": uploadID(t)},
		} {
			body := f.body("original", "image/jpeg", small, edit)
			f.create(body, 400)
			if got := f.value("SELECT count(*) FROM media_uploads WHERE id=$1", body["id"]); got != "0" {
				t.Errorf("%s: 거절한 업로드가 저장됨", name)
			}
		}
		largest := f.body("original", "video/mp4", small, map[string]any{"byte_size": int64(4 << 30)})
		if view := f.create(largest, 201); view.PartCount != 512 {
			t.Errorf("4GiB의 조각 %d개", view.PartCount)
		}
		f.seon.request("DELETE", fmt.Sprint("/api/v1/uploads/", largest["id"]), nil, 204, nil)

		for name, data := range map[string][]byte{"한 번에": []byte("%PDF-1.7 위조"), "조각으로": randomFile(t, "%PDF-1.7", 9<<20)} {
			body := f.body("original", "image/jpeg", data, nil)
			f.send(f.create(body, 201), data)
			f.complete(body["id"], 400)
			if got := f.get(body["id"]).Status; got != "aborted" {
				t.Errorf("%s: 위조한 파일의 상태 %s", name, got)
			}
			f.expect("0", "SELECT count(*) FROM media_items WHERE id=$1", body["media_id"])
		}

		unsent := f.body("original", "image/jpeg", small, nil)
		f.create(unsent, 201)
		f.complete(unsent["id"], 400)
		if got := f.get(unsent["id"]); got.Status != "open" || got.Target == nil {
			t.Errorf("보내지 않은 파일 %+v", got)
		}
	})

	run("같은 번호의 재요청과 충돌", func(t *testing.T) {
		data := randomFile(t, jpegHead, 9<<20)
		body := f.body("original", "image/jpeg", data, nil)
		var wait sync.WaitGroup
		statuses := make([]int, 6)
		raw, err := json.Marshal(body)
		must(t, err)
		for i := range statuses {
			wait.Go(func() { statuses[i] = f.status("POST", "/api/v1/uploads", raw) })
		}
		wait.Wait()
		if slices.Max(statuses) != 201 || slices.Min(statuses) != 201 {
			t.Fatalf("동시에 시작한 응답 %v", statuses)
		}
		if got := f.multiparts(body["id"]); got != 1 {
			t.Errorf("남은 조각 전송 %d개", got)
		}
		for name, edit := range map[string]map[string]any{"크기": {"byte_size": 5}, "SHA-256": {"sha256_hex": strings.Repeat("0", 64)},
			"사진 번호": {"media_id": uploadID(t)}, "여행": {"trip_id": nil}, "형식": {"mime_type": "image/png"}} {
			changed := maps.Clone(body)
			maps.Copy(changed, edit)
			if got := f.status("POST", "/api/v1/uploads", mustJSON(t, changed)); got != 409 {
				t.Errorf("%s이 다른 요청의 응답 %d", name, got)
			}
		}
		f.kkogu.request("POST", "/api/v1/uploads", body, 409, nil)
		other := maps.Clone(body)
		other["id"] = uploadID(t)
		f.create(other, 409)

		f.send(f.get(body["id"]), data)
		for i := range statuses {
			wait.Go(func() {
				statuses[i] = f.status("POST", fmt.Sprintf("/api/v1/uploads/%v/complete", body["id"]), []byte("{}"))
			})
		}
		wait.Wait()
		if !slices.Contains(statuses, 200) || slices.ContainsFunc(statuses, func(s int) bool { return s != 200 && s != 409 }) {
			t.Errorf("동시에 완료한 응답 %v", statuses)
		}
		f.expect("1", jobCount, "media.process", body["media_id"])
	})

	run("original_skipped를 바꾼다", func(t *testing.T) {
		original, playback := videoFile(t, "located.mp4"), videoFile(t, "plain.mp4")
		body := f.body("original", "video/mp4", original, map[string]any{"original_skipped": true, "duration_ms": 1500})
		view := f.create(body, 201)
		if view.Status != "done" || view.Target != nil || view.ExistingMediaID != nil {
			t.Fatalf("건너뛴 원본 %+v", view)
		}
		f.expect("<null>", "SELECT r2_upload_id FROM media_uploads WHERE id=$1", body["id"])
		detail := f.upload(f.body("playback", "video/mp4", playback, map[string]any{"media_id": body["media_id"]}), playback)
		if detail.OriginalState != "skipped" {
			t.Fatalf("재생본만 올린 동영상 %+v", detail)
		}
		f.expect("1500", "SELECT duration_ms FROM media_items WHERE id=$1", body["media_id"])

		body["original_skipped"] = false
		view = f.create(body, 201)
		f.expect("pending", "SELECT original_state FROM media_items WHERE id=$1", body["media_id"])
		body["original_skipped"] = true
		f.create(body, 201)
		f.expect("skipped", "SELECT original_state FROM media_items WHERE id=$1", body["media_id"])
		body["original_skipped"] = false
		view = f.create(body, 201)
		f.send(view, original)
		if detail := f.complete(body["id"], 200); detail.OriginalState != "stored" {
			t.Errorf("나중에 올린 원본 %+v", detail)
		}
		f.expect("1", jobCount, "media.verify", body["media_id"])
		f.expect("2", jobCount, "media.process", body["media_id"])
		f.create(f.body("original", "image/jpeg", original, map[string]any{"original_skipped": true}), 400)
	})

	run("재생본이 먼저 오는 동영상과 위치 검사", func(t *testing.T) {
		safe := "SELECT " + pgmedia.PlaybackWithoutLocation("m") + " FROM media_items m WHERE m.id=$1"
		for name, want := range map[string]string{"plain.mp4": "true", "located.mp4": "false"} {
			original, playback, poster := videoFile(t, "apple.mov"), videoFile(t, name), randomFile(t, jpegHead, 50)
			id := uploadID(t)
			same := map[string]any{"media_id": id}
			played := f.body("playback", "video/mp4", playback, same)
			f.send(f.create(played, 201), playback)
			f.complete(played["id"], 400) // 원본 정보가 없다.
			f.expect("0", "SELECT count(*) FROM media_items WHERE id=$1", id)

			source := f.body("original", "video/quicktime", original, same)
			view := f.create(source, 201)
			if detail := f.complete(played["id"], 200); detail.Media.ID != id || detail.OriginalState != "pending" || detail.ProcessingStatus != "pending" {
				t.Errorf("재생본을 먼저 올린 동영상 %+v", detail)
			}
			f.expect(want, safe, id)
			f.upload(f.body("poster", "image/jpeg", poster, same), poster)
			again := f.create(f.body("playback", "video/mp4", playback, same), 201)
			if again.Status != "done" || again.ExistingMediaID == nil || *again.ExistingMediaID != id {
				t.Errorf("이미 있는 재생본 %+v", again)
			}
			f.expect(want, safe, id)
			f.create(f.body("motion", "video/mp4", playback, same), 400)

			f.exec("UPDATE media_items SET processing_status='ready' WHERE id=$1", id)
			f.send(view, original)
			if detail := f.complete(source["id"], 200); detail.OriginalState != "stored" || detail.ProcessingStatus != "ready" {
				t.Errorf("나중에 올린 원본 %+v", detail)
			}
			if !bytes.Equal(f.stored(f.value("SELECT r2_original_key FROM media_items WHERE id=$1", id)), original) {
				t.Error("원본이 바뀜")
			}
			f.expect("3", jobCount, "media.process", id)
			f.expect("1", jobCount, "media.verify", id)
			f.expect("2", "SELECT count(*) FROM media_variants WHERE media_id=$1", id)
		}
	})

	run("중복", func(t *testing.T) {
		for _, trip := range []any{f.trip, nil} {
			data := randomFile(t, jpegHead, 1000)
			inTrip := map[string]any{"trip_id": trip}
			body := f.body("original", "image/jpeg", data, inTrip)
			f.upload(body, data)
			id := body["media_id"]
			again := func() uploadAnswer { t.Helper(); return f.create(f.body("original", "image/jpeg", data, inTrip), 201) }
			duplicate := func() {
				t.Helper()
				view := again()
				if view.Status != "done" || view.ExistingMediaID == nil || *view.ExistingMediaID != id || view.Target != nil {
					t.Errorf("중복 %+v", view)
				}
				f.expect("0", "SELECT count(*) FROM media_uploads WHERE id=$1", view.ID)
			}
			duplicate()

			album := uploadID(t)
			f.exec("INSERT INTO albums (id,title,created_by) VALUES ($1,'앨범','admin-1')", album)
			f.exec("INSERT INTO album_items (album_id,media_id,position) VALUES ($1,$2,1)", album, id)
			f.exec("UPDATE media_items SET deleted_at=now() WHERE id=$1", id)
			f.create(body, 201) // 앞서 올린 기기의 재시도는 사용자가 지운 사진을 되살리지 않는다.
			f.expect("false", "SELECT deleted_at IS NULL FROM media_items WHERE id=$1", id)
			duplicate()
			f.expect("true", "SELECT deleted_at IS NULL FROM media_items WHERE id=$1", id)
			f.expect("2", "SELECT version FROM albums WHERE id=$1", album)

			// 실패한 사진은 중복이 아니며 같은 사진 번호로 다시 받는다.
			f.exec("UPDATE media_items SET processing_status='failed' WHERE id=$1", id)
			retry := f.body("original", "image/jpeg", data, inTrip)
			view := f.create(retry, 201)
			if view.Status != "open" || view.MediaID != id || view.ExistingMediaID != nil {
				t.Fatalf("실패한 사진 %+v", view)
			}
			if view := f.create(retry, 201); view.Status != "open" || view.MediaID != id {
				t.Errorf("실패한 사진의 재요청 %+v", view)
			}
			f.send(view, data)
			if detail := f.complete(view.ID, 200); detail.Media.ID != id || detail.ProcessingStatus != "pending" {
				t.Errorf("다시 올린 사진 %+v", detail)
			}
			// 같은 업로드 번호로 다시 올려도 처리 작업을 새로 등록한다.
			f.exec("UPDATE media_items SET processing_status='failed' WHERE id=$1", id)
			f.upload(retry, data)
			f.expect("3", jobCount, "media.process", id)
			f.expect("1", "SELECT count(*) FROM media_items WHERE sha256_hex=$1", fileHash(data))
		}

		// 두 기기가 같은 파일을 동시에 올리면 먼저 끝낸 사진만 남는다.
		data := randomFile(t, jpegHead, 1000)
		first, second := f.body("original", "image/jpeg", data, nil), f.body("original", "image/jpeg", data, nil)
		f.send(f.create(first, 201), data)
		f.send(f.create(second, 201), data)
		f.complete(first["id"], 200)
		if detail := f.complete(second["id"], 200); detail.Media.ID != first["media_id"] {
			t.Errorf("늦게 끝낸 기기의 사진 %+v", detail)
		}
		if got := f.get(second["id"]).Status; got != "aborted" {
			t.Errorf("늦게 끝낸 업로드 %s", got)
		}
	})

	run("취소와 만료 뒤의 재개", func(t *testing.T) {
		data := randomFile(t, jpegHead, 9<<20)
		body := f.body("original", "image/jpeg", data, nil)
		path := fmt.Sprint("/api/v1/uploads/", body["id"])
		f.create(body, 201)
		f.sendParts(body["id"], data, 1)
		f.seon.request("DELETE", path, nil, 204, nil)
		if got := f.get(body["id"]); got.Status != "aborted" || f.multiparts(body["id"]) != 0 {
			t.Errorf("취소한 업로드 %+v", got)
		}
		f.seon.request("DELETE", path, nil, 204, nil)
		f.complete(body["id"], 404)
		f.seon.request("POST", path+"/parts:sign", map[string]any{"numbers": []int{1}}, 404, nil)

		if view := f.create(body, 201); view.Status != "open" || len(view.UploadedParts) != 0 {
			t.Errorf("취소한 번호로 다시 시작 %+v", view)
		}
		f.sendParts(body["id"], data, 1)
		f.offset.Store(int64(media.UploadRetention + time.Minute))
		f.seon.request("POST", path+"/parts:sign", map[string]any{"numbers": []int{2}}, 404, nil)
		view := f.create(body, 201)
		if view.Status != "open" || len(view.UploadedParts) != 0 || f.multiparts(body["id"]) != 1 {
			t.Errorf("만료한 번호로 다시 시작 %+v", view)
		}
		// 저장소가 조각 전송을 지웠어도 새로 연다.
		must(t, minio.Core{Client: f.minio}.AbortMultipartUpload(f.ctx, bucket, f.value("SELECT r2_key FROM media_uploads WHERE id=$1", body["id"]),
			f.value("SELECT r2_upload_id FROM media_uploads WHERE id=$1", body["id"])))
		f.complete(body["id"], 404)
		f.send(f.create(body, 201), data)
		f.complete(body["id"], 200)
	})

	run("합친 뒤 멈춘 완료를 이어 간다", func(t *testing.T) {
		data := randomFile(t, jpegHead, 9<<20)
		body := f.body("original", "image/jpeg", data, nil)
		f.send(f.create(body, 201), data)
		key, uploadID := f.value("SELECT r2_key FROM media_uploads WHERE id=$1", body["id"]), f.value("SELECT r2_upload_id FROM media_uploads WHERE id=$1", body["id"])
		parts, err := f.storage.ListParts(f.ctx, key, uploadID)
		must(t, err)
		must(t, f.storage.CompleteMultipart(f.ctx, key, uploadID, parts))
		f.exec("UPDATE media_uploads SET status='completing',metadata=metadata||jsonb_build_object('completing_at',now()) WHERE id=$1", body["id"])
		f.complete(body["id"], 409)
		f.offset.Store(int64(2 * time.Minute))
		if detail := f.complete(body["id"], 200); detail.OriginalState != "stored" {
			t.Errorf("이어서 완료한 사진 %+v", detail)
		}
		if fileHash(f.stored(key)) != body["sha256_hex"] {
			t.Error("원본이 바뀜")
		}
	})

	run("저장소의 오류", func(t *testing.T) {
		data := randomFile(t, jpegHead, 9<<20)
		body := f.body("original", "image/jpeg", data, nil)
		for err, status := range map[error]int{domain.ErrRateLimited: 429, domain.ErrProviderUnavailable: 503} {
			f.storage.fail.Store(&err)
			f.create(body, status)
		}
		f.storage.fail.Store(nil)
		f.send(f.create(body, 201), data)
		for err, status := range map[error]int{domain.ErrRateLimited: 429, domain.ErrProviderUnavailable: 503} {
			f.storage.fail.Store(&err)
			f.seon.request("GET", fmt.Sprint("/api/v1/uploads/", body["id"]), nil, status, nil)
			f.complete(body["id"], status)
		}
		f.storage.fail.Store(nil)
		f.complete(body["id"], 200)
	})
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	must(t, err)
	return raw
}

// status는 시험 고루틴이 아닌 곳에서도 부를 수 있게 상태만 반환한다. 요청하지 못하면 0이다.
func (f *uploadFixture) status(method, path string, body []byte) int {
	req, err := http.NewRequestWithContext(f.ctx, method, f.seon.addr+path, bytes.NewReader(body))
	if err != nil {
		return 0
	}
	req.Header.Set("Authorization", "Bearer "+f.seon.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}
