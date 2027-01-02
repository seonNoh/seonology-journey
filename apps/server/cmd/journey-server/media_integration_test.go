package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gen2brain/webp"
	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media/convert"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// mediaModels는 사진 설명과 임베딩 모델의 대역이다. 사진은 서버가 보낸 주소로 직접 받는다.
type mediaModels struct {
	server *httptest.Server
	images atomic.Int32
}

func newMediaModels(t *testing.T) *mediaModels {
	t.Helper()
	m := new(mediaModels)
	vector := make([]float32, 1024)
	vector[0] = 1
	m.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/chat/completions":
			writeFixture(w, `{"choices":[{"finish_reason":"stop","message":{"content":"{\"scene\":\"scenery\",\"tags\":[\"강\"],\"caption\":\"눈 덮인 강\",\"score\":0.8}"}}]}`)
			return
		case "/embed/image":
			var input struct{ Images []struct{ URL string } }
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil || len(input.Images) != 1 {
				t.Errorf("임베딩 요청: %v", err)
				break
			}
			address, err := url.Parse(input.Images[0].URL)
			if err != nil || !strings.HasPrefix(address.Path, "/"+bucket+"/media/") {
				t.Error("media/ 밖의 사진을 보냈다")
				break
			}
			response, err := http.Get(address.String())
			if err != nil {
				t.Error("서명한 주소를 열지 못했다")
				break
			}
			_ = response.Body.Close()
			if response.StatusCode != http.StatusOK {
				t.Errorf("서명한 주소의 응답 %d", response.StatusCode)
			}
			m.images.Add(1)
		case "/embed/text":
		default:
			t.Errorf("모르는 요청 %s", r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"model": "jinaai/jina-clip-v2", "dimensions": 1024, "embeddings": [][]float32{vector}})
	}))
	t.Cleanup(m.server.Close)
	return m
}

type wiredMedia struct {
	ID               string   `json:"id"`
	Version          int      `json:"version"`
	TakenTZ          string   `json:"taken_tz"`
	CardID           *string  `json:"card_id"`
	ProcessingStatus string   `json:"processing_status"`
	AIStatus         string   `json:"ai_status"`
	AICaption        *string  `json:"ai_caption"`
	WidthPx          int      `json:"width_px"`
	HeightPx         int      `json:"height_px"`
	Variants         []string `json:"-"`
	RawVariants      []struct {
		Kind string `json:"kind"`
		URL  string `json:"url"`
	} `json:"variants"`
}

// TestMediaServerIntegration은 실제 서버에 연결한 사진 기능을 업로드부터 공유까지 확인한다. 기능별 세부 동작은 각 통합 시험이 맡는다.
func TestMediaServerIntegration(t *testing.T) {
	ctx := integrationContext(t)
	if _, err := convert.New(); errors.Is(err, domain.ErrProviderUnavailable) {
		t.Skip("libvips가 없는 환경에서는 사진을 변환하지 않는다")
	}
	dsn := startPostgres(t, ctx)
	files := startMinIO(t, ctx)
	issuer, token := jwks(t)
	models := newMediaModels(t)
	addr, _ := launchServer(t, ctx, dsn, issuer, minioFixture{},
		"JOURNEY_R2_ENDPOINT=http://"+files.endpoint, "JOURNEY_R2_BUCKET="+bucket, "JOURNEY_R2_REGION=us-east-1",
		"JOURNEY_R2_ACCESS_KEY_ID="+files.user, "JOURNEY_R2_SECRET_ACCESS_KEY="+files.password,
		"JOURNEY_LITELLM_BASE_URL="+models.server.URL, "JOURNEY_LITELLM_API_KEY=fixture", "JOURNEY_UIEMBED_BASE_URL="+models.server.URL,
		"JOURNEY_SHARE_BASE_URL=https://share.example.test/s/", "JOURNEY_API_BASE_URL=https://api.example.test/")
	waitReady(t, ctx, addr)
	client := apiClient{t: t, ctx: ctx, addr: addr, token: token("admin-1", "seon")}
	db, err := pgx.Connect(ctx, dsn)
	must(t, err)
	t.Cleanup(func() { _ = db.Close(ctx) })
	count := func(sql string, args ...any) (rows int) {
		t.Helper()
		must(t, db.QueryRow(ctx, sql, args...).Scan(&rows))
		return rows
	}
	// open은 로그인하지 않은 요청이다.
	open := func(path string, status int) []byte {
		t.Helper()
		response, err := http.Get(addr + path)
		must(t, err)
		defer func() { _ = response.Body.Close() }()
		body, err := io.ReadAll(response.Body)
		must(t, err)
		if response.StatusCode != status {
			t.Fatalf("로그인 없는 요청: %d, 기대값 %d", response.StatusCode, status)
		}
		return body
	}
	download := func(address string) []byte {
		t.Helper()
		response, err := http.Get(address)
		must(t, err)
		defer func() { _ = response.Body.Close() }()
		body, err := io.ReadAll(response.Body)
		must(t, err)
		if response.StatusCode != http.StatusOK {
			t.Fatalf("파일의 응답 %d", response.StatusCode)
		}
		return body
	}

	var trip struct{ Trip struct{ ID string } }
	client.request("POST", "/api/v1/trips", map[string]any{"title": "사진", "start_date": "2026-11-29", "end_date": "2026-11-30", "status": "ongoing"}, 201, &trip)
	heic, err := os.ReadFile("../../internal/application/media/convert/testdata/located.heic")
	must(t, err)
	jpeg := fixtureJPEG(t)
	upload := func(mime string, data []byte) string {
		t.Helper()
		body := map[string]any{"id": newFixtureID(t), "media_id": newFixtureID(t), "role": "original", "trip_id": trip.Trip.ID, "mime_type": mime,
			"byte_size": len(data), "sha256_hex": fileHash(data)}
		var created uploadAnswer
		client.request("POST", "/api/v1/uploads", body, 201, &created)
		if created.Target == nil {
			t.Fatalf("보낼 주소가 없다: %+v", created)
		}
		putS3Upload(t, ctx, created.Target.URL, created.Target.Headers, data)
		client.request("POST", "/api/v1/uploads/"+created.ID+"/complete", map[string]any{}, 200, nil)
		return created.MediaID
	}
	read := func(id string) wiredMedia {
		t.Helper()
		var detail struct{ Media wiredMedia }
		client.request("GET", "/api/v1/media/"+id, nil, 200, &detail)
		for _, variant := range detail.Media.RawVariants {
			detail.Media.Variants = append(detail.Media.Variants, variant.Kind)
		}
		return detail.Media
	}

	photos := map[string][]byte{}
	for mime, data := range map[string][]byte{"image/jpeg": jpeg, "image/heic": heic} {
		id := upload(mime, data)
		photos[id] = data
		eventually(t, func() bool {
			found := read(id)
			if found.ProcessingStatus == "failed" || found.AIStatus == "failed" {
				t.Fatalf("%s 처리 실패 %+v", mime, found)
			}
			return found.ProcessingStatus == "ready" && found.AIStatus == "done"
		})
		found := read(id)
		// HEIC 자료에는 위치만 있고 촬영 시각이 없다.
		if zone := map[string]string{"image/jpeg": "Asia/Tokyo"}[mime]; found.TakenTZ != zone || found.AICaption == nil || *found.AICaption != "눈 덮인 강" || len(found.RawVariants) != 2 {
			t.Errorf("%s 처리 결과 %+v", mime, found)
		}
		for _, variant := range found.RawVariants {
			thumbnail := download(variant.URL)
			config, err := webp.DecodeConfig(bytes.NewReader(thumbnail))
			must(t, err)
			if edge := max(config.Width, config.Height); edge > 2048 || bytes.Contains(thumbnail, []byte("EXIF")) {
				t.Errorf("%s %s: 긴 변 %d 또는 촬영 정보", mime, variant.Kind, edge)
			}
		}
	}
	// 이전 media.analyze 처리기는 묶기 작업을 등록하지 않는다.
	if rows := count("SELECT count(*) FROM outbox_jobs WHERE job_type='media.group' AND payload->>'trip_id'=$1", trip.Trip.ID); rows == 0 {
		t.Error("media.group이 없다")
	}
	if calls := models.images.Load(); calls != 2 {
		t.Errorf("임베딩 요청 %d건", calls)
	}
	var page struct{ Items []struct{ ID string } }
	client.request("GET", "/api/v1/media?q="+url.QueryEscape("눈 덮인 강"), nil, 200, &page)
	if len(page.Items) != 2 {
		t.Errorf("검색 결과 %+v", page.Items)
	}

	t.Run("공유", func(t *testing.T) {
		var link struct{ URL string }
		id := newFixtureID(t)
		client.request("POST", "/api/v1/shares", map[string]any{"id": id, "kind": "trip", "trip_id": trip.Trip.ID, "title": "사진", "allow_original": true}, 201, &link)
		shared, ok := strings.CutPrefix(link.URL, "https://share.example.test/s/")
		if !ok {
			t.Fatal("공유 주소가 설정과 다르다")
		}
		eventually(t, func() bool { return count("SELECT count(*) FROM media_variants WHERE kind='share'") == 2 })
		var view struct {
			Items []struct {
				OriginalURL *string `json:"original_url"`
			}
		}
		must(t, json.Unmarshal(open("/api/v1/public/shares/"+shared, 200), &view))
		if len(view.Items) != 2 {
			t.Fatalf("공유한 사진 %d장", len(view.Items))
		}
		for _, item := range view.Items {
			if item.OriginalURL == nil {
				t.Fatal("원본을 허용했지만 사본이 없다")
			}
			if copied := download(*item.OriginalURL); !bytes.HasPrefix(copied, []byte{0xff, 0xd8}) || bytes.Contains(copied, []byte("Exif\x00\x00")) {
				t.Error("사본이 JPEG가 아니거나 촬영 정보가 남아 있다")
			}
		}
		// 정확한 두 경로 밖은 로그인을 거친다.
		for _, path := range []string{"/api/v1/shares", "/api/v1/media", "/api/v1/public/shares/" + shared + "/", "/api/v1/public/"} {
			open(path, 401)
		}
		client.request("DELETE", "/api/v1/shares/"+id, nil, 204, nil)
		open("/api/v1/public/shares/"+shared, 404)
	})

	t.Run("원본 zip", func(t *testing.T) {
		var made struct{ Items []struct{ URL string } }
		client.request("POST", "/api/v1/downloads", map[string]any{"trip_id": trip.Trip.ID}, 201, &made)
		if len(made.Items) != 1 {
			t.Fatalf("zip %d개", len(made.Items))
		}
		path, ok := strings.CutPrefix(made.Items[0].URL, "https://api.example.test/api/v1/")
		if !ok {
			t.Fatal("zip의 주소가 설정과 다르다")
		}
		body := open("/api/v1/"+path, 200)
		archive, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
		must(t, err)
		hashes := map[string]bool{}
		for _, file := range archive.File {
			reader, err := file.Open()
			must(t, err)
			data, err := io.ReadAll(reader)
			must(t, err)
			must(t, reader.Close())
			hashes[fileHash(data)] = true
		}
		for _, data := range photos {
			if !hashes[fileHash(data)] {
				t.Error("zip의 파일이 원본과 다르다")
			}
		}
	})

	t.Run("휴지통과 재전송", func(t *testing.T) {
		for id, data := range photos {
			client.request("DELETE", "/api/v1/media/"+id, nil, 204, nil)
			runSQL(t, ctx, db, "DELETE FROM outbox_jobs WHERE job_type IN ('media.group','visit.cluster')")
			mime, want := "image/jpeg", 1
			if !bytes.HasPrefix(data, []byte{0xff, 0xd8}) {
				mime, want = "image/heic", 0 // 촬영 시각이 없으면 묶음과 방문도 없다.
			}
			var again uploadAnswer
			client.request("POST", "/api/v1/uploads", map[string]any{"id": newFixtureID(t), "media_id": newFixtureID(t), "role": "original", "trip_id": trip.Trip.ID,
				"mime_type": mime, "byte_size": len(data), "sha256_hex": fileHash(data)}, 201, &again)
			if again.ExistingMediaID == nil || *again.ExistingMediaID != id {
				t.Fatalf("되살린 사진 %+v", again)
			}
			if groups, visits := count("SELECT count(*) FROM outbox_jobs WHERE job_type='media.group'"), count("SELECT count(*) FROM outbox_jobs WHERE job_type='visit.cluster'"); groups != want || visits != want {
				t.Errorf("%s: media.group %d건, visit.cluster %d건", mime, groups, visits)
			}
		}
	})
}
