package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image"
	"maps"
	"net/http"
	"os"
	"path"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/gen2brain/webp"
	"github.com/jackc/pgx/v5"
	"github.com/minio/minio-go/v7"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
)

func TestS3ServerIntegration(t *testing.T) {
	ctx := integrationContext(t)
	dsn := startPostgres(t, ctx)
	fixture := startMinIO(t, ctx)
	issuer, sign := jwksSigner(t)
	addr, _ := launchServer(t, ctx, dsn, issuer, minioFixture{},
		"JOURNEY_R2_ENDPOINT=http://"+fixture.endpoint, "JOURNEY_R2_BUCKET="+bucket, "JOURNEY_R2_REGION=us-east-1",
		"JOURNEY_R2_ACCESS_KEY_ID="+fixture.user, "JOURNEY_R2_SECRET_ACCESS_KEY="+fixture.password)
	waitReady(t, ctx, addr)

	audience := []string{"seonology-journey", "account"}
	expires := time.Now().Add(time.Hour)
	client := apiClient{t: t, ctx: ctx, addr: addr, token: sign("admin-1", "seon", "journey-web", audience, expires)}
	client.request("GET", "/api/v1/trips", nil, 200, nil)
	wrong := client
	wrong.token = sign("admin-1", "seon", "journey-web", []string{"journey-web", "account"}, expires)
	wrong.request("GET", "/api/v1/trips", nil, 401, nil)
	t.Log("GET /api/v1/trips: production-shaped claims 200, altered audience 401")

	var trip struct{ Trip struct{ ID string } }
	client.request("POST", "/api/v1/trips", map[string]any{"title": "S3", "start_date": "2026-11-29", "end_date": "2026-11-30",
		"status": "ongoing", "live_share_on": true}, 201, &trip)
	room := "ws" + strings.TrimPrefix(addr, "http") + "/ws/v1/trips/" + trip.Trip.ID
	t.Run("websocket_origin", func(t *testing.T) {
		for _, c := range []struct {
			name   string
			origin string
			status int
		}{
			{"web", "https://journey.seonology.com", 101},
			{"other_origin", "https://other.example", 403},
		} {
			t.Run(c.name, func(t *testing.T) {
				ws, response, err := websocket.Dial(ctx, room, &websocket.DialOptions{
					Subprotocols: []string{"bearer", client.token}, HTTPHeader: http.Header{"Origin": {c.origin}},
				})
				if ws != nil {
					defer func() { _ = ws.CloseNow() }()
				}
				if response == nil || response.StatusCode != c.status || (err != nil) != (c.status != 101) {
					t.Fatalf("Origin %q: response %v, error %v", c.origin, response, err)
				}
			})
		}
	})
	t.Run("android_token_expiration", func(t *testing.T) {
		exp := time.Now().Truncate(time.Second).Add(3 * time.Second)
		token := sign("admin-1", "seon", "journey-android", audience, exp)
		ws := dialRoom(t, ctx, addr, trip.Trip.ID, token)
		read, cancel := context.WithDeadline(ctx, exp.Add(5*time.Second))
		defer cancel()
		for {
			if _, _, err := ws.Read(read); err != nil {
				if got := websocket.CloseStatus(err); got != 4401 || time.Now().Before(exp) {
					t.Fatalf("expected close 4401 at token expiration, got %d: %v", got, err)
				}
				t.Log("Android handshake without Origin: 101, close at exp: 4401")
				break
			}
		}
	})
	t.Run("optional_battery", func(t *testing.T) {
		sender := dialRoom(t, ctx, addr, trip.Trip.ID, client.token)
		receiver := dialRoom(t, ctx, addr, trip.Trip.ID, sign("admin-2", "kkogu", "journey-android", audience, expires))
		for i, battery := range []string{"0", "", "80", "null"} {
			stamp := time.Now().UTC().Add(time.Duration(i) * time.Millisecond)
			location := map[string]any{"lat": 35.5, "lng": 139.5, "accuracy_m": 10, "recorded_at": stamp}
			if battery != "" {
				location["battery_pct"] = json.RawMessage(battery)
			}
			msg, err := json.Marshal(map[string]any{"type": "presence.location", "data": location})
			must(t, err)
			must(t, sender.Write(ctx, websocket.MessageText, msg))
			for {
				var partner struct {
					Location map[string]json.RawMessage
				}
				event(t, ctx, receiver, "presence.partner", &partner)
				var observed time.Time
				if raw := partner.Location["recorded_at"]; raw == nil {
					continue
				} else {
					must(t, json.Unmarshal(raw, &observed))
				}
				if !observed.Equal(stamp) {
					continue
				}
				want := battery
				if want == "null" {
					want = ""
				}
				if got := string(partner.Location["battery_pct"]); got != want {
					t.Fatalf("input battery %q: got %q, want %q", battery, got, want)
				}
				break
			}
		}
	})
	t.Run("video_poster", func(t *testing.T) {
		client.t = t
		verifyVideoPoster(t, client, dsn, fixture, trip.Trip.ID)
	})
	t.Run("video_without_poster", func(t *testing.T) {
		for _, video := range []struct{ name, file, mime string }{
			{"mp4", "testdata/video.mp4", "video/mp4"},
			{"hevc_mov", "testdata/hevc.mov", "video/quicktime"},
		} {
			t.Run(video.name, func(t *testing.T) {
				api := client
				api.t = t
				var trip struct{ Trip struct{ ID string } }
				api.request("POST", "/api/v1/trips", map[string]any{"title": "Video without poster", "start_date": "2026-11-29",
					"end_date": "2026-11-30", "status": "ongoing"}, 201, &trip)
				verifyVideoWithoutPoster(t, api, dsn, trip.Trip.ID, video.file, video.mime)
			})
		}
	})
}

func verifyVideoPoster(t *testing.T, api apiClient, dsn string, fixture minioFixture, trip string) {
	t.Helper()
	video, err := os.ReadFile("testdata/video.mp4")
	must(t, err)
	var poster bytes.Buffer
	must(t, webp.Encode(&poster, image.NewNRGBA(image.Rect(0, 1800, 1800, 2800)), webp.Options{Quality: 80}))
	endpoint := "/api/v1/trips/" + trip + "/media:"
	in := map[string]any{"media_type": "video", "sha256_hex": fmt.Sprintf("%x", sha256.Sum256(video)),
		"mime_type": "video/mp4", "byte_size": len(video)}
	in["poster"] = map[string]any{"mime_type": "image/webp", "byte_size": poster.Len()}
	photo := maps.Clone(in)
	photo["media_type"], photo["mime_type"] = "photo", "image/jpeg"
	api.request("POST", endpoint+"presign", photo, 400, nil)
	voucher := maps.Clone(in)
	voucher["media_type"], voucher["mime_type"] = "voucher", "application/pdf"
	api.request("POST", endpoint+"presign", voucher, 400, nil)

	var response gen.PresignUploadResponse0
	api.request("POST", endpoint+"presign", in, 200, &response)
	upload := response.Upload
	if upload.PosterUpload == nil || path.Dir(upload.ObjectKey) != path.Dir(upload.PosterUpload.ObjectKey) {
		t.Fatalf("poster upload should share the original prefix: %+v", upload.PosterUpload)
	}
	putS3Upload(t, api.ctx, upload.UploadUrl, upload.Headers, video)

	delete(in, "poster")
	in["media_id"], in["object_key"] = upload.MediaId, upload.ObjectKey
	api.request("POST", endpoint+"confirm", in, 400, nil)
	in["poster_object_key"] = upload.PosterUpload.ObjectKey + ".wrong"
	api.request("POST", endpoint+"confirm", in, 400, nil)
	in["poster_object_key"] = upload.PosterUpload.ObjectKey
	api.request("POST", endpoint+"confirm", in, 400, nil)

	// Direct fixture writes isolate content verification from PUT signature checks.
	statHeaders := make(map[string]string)
	for name, value := range upload.PosterUpload.Headers {
		if strings.HasPrefix(strings.ToLower(name), "x-amz-meta-") {
			statHeaders[strings.ToLower(name)] = value
		}
	}
	for _, c := range []struct {
		name string
		data []byte
	}{
		{"wrong_size", poster.Bytes()[:poster.Len()-1]},
		{"wrong_content_type", bytes.Repeat([]byte("x"), poster.Len())},
	} {
		t.Run(c.name, func(t *testing.T) {
			data := bytes.NewReader(c.data)
			_, err := fixture.storage.client.PutObject(api.ctx, bucket, upload.PosterUpload.ObjectKey, data, int64(data.Len()),
				minio.PutObjectOptions{ContentType: "image/webp", UserMetadata: statHeaders})
			must(t, err)
			child := api
			child.t = t
			child.request("POST", endpoint+"confirm", in, 400, nil)
		})
	}

	putS3Upload(t, api.ctx, upload.PosterUpload.UploadUrl, upload.PosterUpload.Headers, poster.Bytes())
	var media gen.MediaItem
	api.request("POST", endpoint+"confirm", in, 200, &media)
	if media.Id != upload.MediaId || media.ThumbSmUrl == nil || media.ThumbLgUrl == nil ||
		media.TakenAt != nil || media.Geom != nil || media.AiStatus != gen.AIStatusDone {
		t.Fatalf("unexpected video response: ID=%v, thumbnail URLs available=%t/%t, AI status=%s",
			media.Id, media.ThumbSmUrl != nil, media.ThumbLgUrl != nil, media.AiStatus)
	}
	db, err := pgx.Connect(api.ctx, dsn)
	must(t, err)
	defer func() { _ = db.Close(api.ctx) }()
	var small, large string
	must(t, db.QueryRow(api.ctx, "SELECT r2_thumb_sm_key, r2_thumb_lg_key FROM media_items WHERE id=$1", upload.MediaId).Scan(&small, &large)) // gitleaks:allow 열 이름 오탐
	for _, c := range []struct {
		key   string
		width int
	}{{small, 400}, {large, 1600}} {
		if c.key != path.Dir(upload.ObjectKey)+fmt.Sprintf("/thumb-%d.webp", c.width) {
			t.Fatalf("unexpected thumbnail key %q", c.key)
		}
		raw, err := fixture.storage.GetObjectBytes(api.ctx, c.key, nil)
		must(t, err)
		cfg, err := webp.DecodeConfig(bytes.NewReader(raw))
		must(t, err)
		if cfg.Width != c.width || cfg.Height != 1000*c.width/1800 {
			t.Fatalf("thumbnail dimensions %dx%d at %q", cfg.Width, cfg.Height, c.key)
		}
	}
	eventually(t, func() bool {
		var status string
		must(t, db.QueryRow(api.ctx, "SELECT status FROM outbox_jobs WHERE job_type='media.delete_objects' AND payload=jsonb_build_array($1::text)",
			upload.PosterUpload.ObjectKey).Scan(&status))
		return status == "done"
	})
	_, err = fixture.storage.client.StatObject(api.ctx, bucket, upload.PosterUpload.ObjectKey, minio.StatObjectOptions{})
	if minio.ToErrorResponse(err).Code != "NoSuchKey" {
		t.Fatalf("poster still exists or stat failed: %v", err)
	}
	// 확인할 때는 분석을 등록하지 않고, media.process가 끝나면 한 번 등록한다.
	eventually(t, func() bool {
		var processed bool
		var jobs, followed int
		must(t, db.QueryRow(api.ctx, `SELECT bool_and(p.status='done'),count(a.id),count(a.id) FILTER (WHERE a.dedup_key='media.analyze:'||$1||':'||p.id)
			FROM outbox_jobs p LEFT JOIN outbox_jobs a ON a.job_type='media.analyze' AND a.payload=p.payload
			WHERE p.job_type='media.process' AND p.payload=to_jsonb($1::text)`, upload.MediaId.String()).Scan(&processed, &jobs, &followed))
		if jobs != followed || jobs > 1 {
			t.Fatalf("video AI jobs = %d, registered by media.process = %d", jobs, followed)
		}
		return processed && jobs == 1
	})
	api.request("POST", endpoint+"confirm", in, 200, &media)
	delete(in, "poster_object_key")
	api.request("POST", endpoint+"confirm", in, 400, nil)
}

func verifyVideoWithoutPoster(t *testing.T, api apiClient, dsn, trip, file, mime string) {
	t.Helper()
	video, err := os.ReadFile(file)
	must(t, err)
	endpoint := "/api/v1/trips/" + trip + "/media:"
	in := map[string]any{"media_type": "video", "sha256_hex": fmt.Sprintf("%x", sha256.Sum256(video)),
		"mime_type": mime, "byte_size": len(video)}
	var response gen.PresignUploadResponse0
	api.request("POST", endpoint+"presign", in, 200, &response)
	upload := response.Upload
	if upload.PosterUpload != nil {
		t.Fatal("presign returned an unrequested poster upload")
	}
	putS3Upload(t, api.ctx, upload.UploadUrl, upload.Headers, video)
	ws := dialRoom(t, api.ctx, api.addr, trip, api.token)
	in["media_id"], in["object_key"] = upload.MediaId, upload.ObjectKey
	in["poster_object_key"] = path.Dir(upload.ObjectKey) + "/poster"
	api.request("POST", endpoint+"confirm", in, 400, nil)

	delete(in, "poster_object_key")
	var media gen.MediaItem
	api.request("POST", endpoint+"confirm", in, 200, &media)
	if media.Id != upload.MediaId || media.OriginalUrl == nil || media.ThumbSmUrl != nil || media.ThumbLgUrl != nil {
		t.Fatalf("unexpected video response: %+v", media)
	}
	db, err := pgx.Connect(api.ctx, dsn)
	must(t, err)
	defer func() { _ = db.Close(api.ctx) }()
	var small, large *string
	must(t, db.QueryRow(api.ctx, "SELECT r2_thumb_sm_key, r2_thumb_lg_key FROM media_items WHERE id=$1", upload.MediaId).Scan(&small, &large)) // gitleaks:allow 열 이름 오탐
	if small != nil || large != nil {
		t.Fatalf("video without a poster has thumbnail keys: %v/%v", small, large)
	}
	var deletes int
	must(t, db.QueryRow(api.ctx, "SELECT count(*) FROM outbox_jobs WHERE job_type='media.delete_objects' AND dedup_key=$1",
		"delete-poster:"+upload.MediaId.String()).Scan(&deletes))
	if deletes != 0 {
		t.Fatalf("video without a poster has %d poster deletion jobs", deletes)
	}

	for _, filter := range []string{"", "&mediaType=video&collapseBursts=true"} {
		var page gen.MediaItemPage
		api.request("GET", "/api/v1/media?tripId="+trip+filter, nil, 200, &page)
		if len(page.Items) != 1 || page.Items[0].Id != media.Id || page.Items[0].ThumbSmUrl != nil || page.Items[0].ThumbLgUrl != nil {
			t.Fatalf("unexpected media list for filter %q: %+v", filter, page.Items)
		}
	}
	var updated struct {
		MediaID    gen.ID          `json:"media_id"`
		ThumbSMURL json.RawMessage `json:"thumb_sm_url"`
	}
	event(t, api.ctx, ws, "media.updated", &updated)
	if updated.MediaID != media.Id || string(updated.ThumbSMURL) != "null" {
		t.Fatalf("unexpected media.updated payload: %+v", updated)
	}
	api.request("POST", endpoint+"confirm", in, 200, &media)
	in["poster_object_key"] = path.Dir(upload.ObjectKey) + "/poster"
	api.request("POST", endpoint+"confirm", in, 400, nil)
}

func putS3Upload(t *testing.T, ctx context.Context, url string, headers map[string]string, data []byte) {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, url, bytes.NewReader(data))
	must(t, err)
	for k, v := range headers {
		if !strings.EqualFold(k, "Content-Length") {
			req.Header.Set(k, v)
		}
	}
	resp, err := http.DefaultClient.Do(req)
	must(t, err)
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != 200 {
		t.Fatalf("presigned PUT status %d", resp.StatusCode)
	}
}
