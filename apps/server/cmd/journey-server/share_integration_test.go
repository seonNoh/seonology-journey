package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/prometheus/client_golang/prometheus"

	api "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres"
	pgkit "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	pgshare "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/share"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/r2"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/share"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	mediafile "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/migrations"
)

// reencode는 libvips 없이 다시 인코딩해 메타데이터를 없앤다. 실제 변환기는 convert 패키지의 시험이 확인한다.
type reencode struct{ media.Converter }

func (reencode) ShareCopy(_ context.Context, path string, _ mediafile.Format) (media.Image, error) {
	file, err := os.Open(path)
	if err != nil {
		return media.Image{}, err
	}
	defer func() { _ = file.Close() }()
	source, err := jpeg.Decode(file)
	if err != nil {
		return media.Image{}, err
	}
	var output bytes.Buffer
	err = jpeg.Encode(&output, source, nil)
	return media.Image{Data: output.Bytes(), MIMEType: "image/jpeg", WidthPx: source.Bounds().Dx(), HeightPx: source.Bounds().Dy()}, err
}

type shareFixture struct {
	db      *pgx.Conn
	storage *r2.CloudflareR2Adapter
	service *share.Service
	owner   apiClient
	trip    domain.ID
	files   map[string][]byte // 키별 내용
}

func (f *shareFixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	_, err := f.db.Exec(t.Context(), sql, args...)
	must(t, err)
}

func (f *shareFixture) put(t *testing.T, key, mime string, data []byte) {
	t.Helper()
	must(t, f.storage.PutObject(t.Context(), key, mime, bytes.NewReader(data)))
	f.files[key] = data
}

func newShareFixture(t *testing.T) *shareFixture {
	t.Helper()
	ctx := integrationContext(t)
	dsn := startPostgres(t, ctx)
	bucketServer := startMinIO(t, ctx)
	store, err := postgres.Open(ctx, dsn, migrations.Files)
	must(t, err)
	t.Cleanup(store.Close)
	f := &shareFixture{files: map[string][]byte{}, trip: kitID(t)}
	f.db, err = pgx.Connect(ctx, dsn)
	must(t, err)
	t.Cleanup(func() { _ = f.db.Close(context.Background()) })
	f.storage, err = r2.NewCloudflareR2Adapter(r2.CloudflareR2Config{Endpoint: "http://" + bucketServer.endpoint, Bucket: bucket, Region: "us-east-1",
		AccessKeyID: bucketServer.user, SecretAccessKey: bucketServer.password})
	must(t, err)

	log := slog.New(slog.DiscardHandler)
	mux := http.NewServeMux()
	middleware := api.Middleware{JSONLimit: 1 << 20, Log: log,
		Requests: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "requests"}, []string{"method", "route", "status"}),
		Latency:  prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "latency"}, []string{"method", "route"})}
	server := httptest.NewServer(middleware.Wrap(mux))
	t.Cleanup(server.Close)
	f.service, err = share.NewService(share.Deps{Tx: store, Repo: pgshare.Store{Source: store}, Storage: f.storage, Converter: reencode{},
		ShareBaseURL: "https://journey.example/s/", APIBaseURL: server.URL, Log: log})
	must(t, err)
	issuer, sign := jwks(t)
	auth := &api.Authenticator{Issuer: issuer, Audience: "seonology-journey", ClientIDs: map[string]bool{"journey-web": true},
		AdminSubs: map[string]bool{"admin-1": true, "admin-2": true}, Users: postgres.Users{Store: store}, JWKS: &api.KeySet{URL: issuer, Client: http.DefaultClient}}
	api.PublicRoutes{Shares: f.service, Limits: api.NewPublicLimiter(), Log: log}.Register(mux)
	mux.Handle("/", auth.RequireJourneyAdmin((&api.API{Shares: f.service,
		Service: &application.Service{Repositories: application.Repositories{Kit: pgkit.New(store)}}}).Handler()))
	f.owner = apiClient{t: t, ctx: ctx, addr: server.URL, token: sign("admin-1", "seon")}

	for sub, name := range map[string]domain.Username{"admin-1": domain.UserSeon, "admin-2": domain.UserKkogu} {
		must(t, postgres.Users{Store: store}.Upsert(ctx, domain.User{Sub: sub, Username: name, DisplayName: string(name),
			Role: domain.RoleJourneyAdmin, HomeTZ: "Asia/Seoul", CreatedAt: time.Now().UTC()}))
	}
	return f
}

// public은 로그인하지 않은 사람의 요청이다. visitor마다 요청 한도를 따로 센다.
func (f *shareFixture) public(t *testing.T, visitor, path string) (*http.Response, []byte) {
	t.Helper()
	request, err := http.NewRequestWithContext(f.owner.ctx, http.MethodGet, f.owner.addr+path, nil)
	must(t, err)
	request.Header.Set("X-Forwarded-For", visitor+", 172.68.1.2")
	response, err := http.DefaultClient.Do(request)
	must(t, err)
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	must(t, err)
	for name, want := range map[string]string{"X-Robots-Tag": "noindex, nofollow", "Referrer-Policy": "no-referrer", "Cache-Control": "private, no-store"} {
		if got := response.Header.Get(name); got != want {
			t.Errorf("%d %s = %q", response.StatusCode, name, got)
		}
	}
	return response, body
}

type createdShare struct {
	ID          string    `json:"id"`
	URL         *string   `json:"url"`
	ExpiresAt   time.Time `json:"expires_at"`
	RevokedAt   *string   `json:"revoked_at"`
	ViewCount   int       `json:"view_count"`
	IncludePlan bool      `json:"include_plan"`
}

func (f *shareFixture) create(t *testing.T, body map[string]any) (createdShare, string) {
	t.Helper()
	body["id"] = kitID(t)
	var created createdShare
	f.owner.request(http.MethodPost, "/api/v1/shares", body, http.StatusCreated, &created)
	if created.URL == nil {
		t.Fatal("만든 직후의 응답에 주소가 없다")
	}
	token, ok := strings.CutPrefix(*created.URL, "https://journey.example/s/")
	if !ok || !regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`).MatchString(token) {
		t.Fatal("주소의 형식이 다르다")
	}
	return created, token
}

type sharedPage struct {
	Items []struct {
		ID          string  `json:"id"`
		Kind        string  `json:"kind"`
		ThumbURL    string  `json:"thumb_url"`
		ViewURL     string  `json:"view_url"`
		OriginalURL *string `json:"original_url"`
		TakenOn     *string `json:"taken_on"`
	} `json:"items"`
	Days []struct {
		Date  string   `json:"date"`
		Title *string  `json:"title"`
		Cards []string `json:"cards"`
	} `json:"days"`
	NextCursor *string `json:"nextCursor"`
}

func (p sharedPage) ids() []string {
	var ids []string
	for _, item := range p.Items {
		ids = append(ids, item.ID)
	}
	return ids
}

type sharedMedia struct {
	id       domain.ID
	kind     string
	mime     string
	original []byte
	playback []byte
	takenAt  time.Time
	state    string
	oldThumb bool // 4단계까지의 썸네일
}

// add는 제외해야 하는 모든 열에 표시 문자열을 넣은 사진이다.
func (f *shareFixture) add(t *testing.T, day, card, visit, place any, m sharedMedia) domain.ID {
	t.Helper()
	if m.id == (domain.ID{}) {
		m.id = kitID(t)
	}
	if m.mime == "" {
		m.mime = "image/jpeg"
	}
	if m.state == "" {
		m.state = "stored"
	}
	format := mediafile.Format(m.mime)
	key := media.OriginalKey(m.id, format)
	if m.original != nil {
		f.put(t, key, m.mime, m.original)
	}
	sum := sha256.Sum256(append(m.id[:], m.original...))
	f.exec(t, `INSERT INTO media_items (id,trip_id,day_id,card_id,visit_id,place_id,uploader_sub,media_type,r2_original_key,sha256_hex,mime_type,byte_size,
			width_px,height_px,taken_at,taken_tz,taken_on,geom,place_label,area_code,camera_make_model,exif_raw,ai_tags,ai_scene,ai_caption,original_name,original_state)
		VALUES ($1,$2,$3,$4,$5,$6,'admin-1',$7,$8,$9,$10,$11,4000,3000,$12,'Asia/Tokyo',($12::timestamptz AT TIME ZONE 'Asia/Tokyo')::date,
			ST_SetSRID(ST_MakePoint(141.354376,43.062096),4326)::geography,'CANARY_place_label','CANARY_area','CANARY_camera','{"k":"CANARY_exif"}',
			'{CANARY_tag}','CANARY_scene','CANARY_caption','CANARY_name.jpg',$13)`,
		m.id, f.trip, day, card, visit, place, m.kind, key, hex.EncodeToString(sum[:]), m.mime, max(1, len(m.original)), m.takenAt, m.state)
	for _, kind := range []domain.VariantKind{domain.VariantSmall, domain.VariantLarge} {
		variant := media.VariantKey(m.id, kind, mediafile.WebP)
		if m.oldThumb {
			variant = fmt.Sprintf("trips/%s/%s-%s.webp", f.trip, m.id, kind)
		}
		f.put(t, variant, "image/webp", []byte(string(kind)+m.id.String()))
		f.exec(t, "INSERT INTO media_variants (media_id,kind,r2_key,mime_type,byte_size) VALUES ($1,$2,$3,'image/webp',1)", m.id, string(kind), variant)
	}
	if m.playback != nil {
		variant := media.VariantKey(m.id, domain.VariantPlayback, mediafile.MP4)
		f.put(t, variant, "video/mp4", m.playback)
		f.exec(t, "INSERT INTO media_variants (media_id,kind,r2_key,mime_type,byte_size) VALUES ($1,'playback',$2,'video/mp4',$3)", m.id, variant, len(m.playback))
	}
	return m.id
}

func locatedJPEG(t *testing.T, shade uint8) []byte {
	t.Helper()
	picture := image.NewGray(image.Rect(0, 0, 40, 30))
	for i := range picture.Pix {
		picture.Pix[i] = shade
	}
	var encoded bytes.Buffer
	must(t, jpeg.Encode(&encoded, picture, nil))
	exif := fixtureExif()
	header := []byte{0xff, 0xd8, 0xff, 0xe1, byte((len(exif) + 2) >> 8), byte(len(exif) + 2)}
	return slices.Concat(header, exif, encoded.Bytes()[2:])
}

func TestShareIntegration(t *testing.T) {
	f := newShareFixture(t)
	day, card, lodging, visit, place := kitID(t), kitID(t), kitID(t), kitID(t), kitID(t)
	album, transaction, private := kitID(t), kitID(t), kitID(t)
	at := time.Date(2026, 12, 30, 8, 37, 41, 123456000, time.UTC)

	f.exec(t, `INSERT INTO trips (id,title,summary,regions,tags,start_date,end_date,status,budget_jpy,created_by,updated_by)
		VALUES ($1,'CANARY_trip_title','CANARY_summary','{CANARY_region}','{CANARY_trip_tag}','2026-12-30','2026-12-31','ongoing',7654321,'admin-1','admin-1')`, f.trip)
	f.exec(t, `INSERT INTO trip_days (id,trip_id,day_number,travel_date,region_label,daily_note,story,story_state)
		VALUES ($1,$2,1,'2026-12-30','CANARY_region_label','CANARY_daily_note','CANARY_story','edited')`, day, f.trip)
	for _, c := range []struct {
		id              domain.ID
		category, title string
		deleted         *time.Time
	}{{card, "dining", "저녁 식사", nil}, {lodging, "lodging", "CANARY_lodging_title", nil}, {kitID(t), "etc", "CANARY_deleted_card", &at}} {
		f.exec(t, `INSERT INTO plan_cards (id,trip_id,day_id,category,title,subtitle,place_name,place_name_local,address,geom,cost_amount,booking_ref,notes,phone,
				external_place_id,details,created_by,updated_by,deleted_at)
			VALUES ($1,$2,$3,$4,$5,'CANARY_subtitle','CANARY_place_name','CANARY_local_name','CANARY_address',ST_SetSRID(ST_MakePoint(141.354376,43.062096),4326)::geography,
				98765.43,'CANARY_booking','CANARY_card_note','CANARY_phone','CANARY_external','{"k":"CANARY_details"}','admin-1','admin-1',$6)`,
			c.id, f.trip, day, c.category, c.title, c.deleted)
	}
	f.exec(t, `INSERT INTO places (id,source,source_id,name,category,country_code,address,geom) VALUES ($1,'user','CANARY_source_id','CANARY_saved_place','restaurant','JP','CANARY_saved_address',
		ST_SetSRID(ST_MakePoint(141.354376,43.062096),4326)::geography)`, place)
	f.exec(t, `INSERT INTO place_visits (id,place_id,trip_id,day_id,card_id,state,source,arrived_at,timezone,visited_on,place_name,area_code,note,created_by)
		VALUES ($1,$2,$3,$4,$5,'confirmed','manual',$6,'Asia/Tokyo','2026-12-30','CANARY_visit_place','CANARY_visit_area','CANARY_visit_note','admin-1')`, visit, place, f.trip, day, card, at)
	for id, visibility := range map[domain.ID]string{transaction: "shared", private: "private"} {
		f.exec(t, `INSERT INTO ledger_transactions (id,type,occurred_at,occurred_tz,booked_on,total_minor,currency,base_minor_jpy,merchant_text,trip_id,visibility,note,created_by)
			VALUES ($1,'expense',$2,'Asia/Tokyo','2026-12-30',8765432,'JPY',8765432,'CANARY_merchant',$3,$4,'CANARY_ledger_note','admin-2')`, id, at, f.trip, visibility)
	}

	plain, err := os.ReadFile("../../internal/domain/media/testdata/plain.mp4")
	must(t, err)
	located, err := os.ReadFile("../../internal/domain/media/testdata/located.mp4")
	must(t, err)
	add := func(m sharedMedia) domain.ID { return f.add(t, day, card, visit, place, m) }
	first := add(sharedMedia{kind: "photo", original: locatedJPEG(t, 50), takenAt: at})
	second := add(sharedMedia{kind: "photo", original: locatedJPEG(t, 90), takenAt: at}) // 시각과 이름이 모두 같다.
	video := add(sharedMedia{kind: "video", mime: "video/mp4", original: located, playback: plain, takenAt: at.Add(time.Hour)})
	add(sharedMedia{kind: "video", mime: "video/mp4", playback: located, takenAt: at.Add(2 * time.Hour), state: "pending"})
	add(sharedMedia{kind: "video", mime: "video/mp4", original: located, takenAt: at.Add(2 * time.Hour)})
	voucher := add(sharedMedia{kind: "voucher", mime: "image/png", takenAt: at})
	attached := add(sharedMedia{kind: "photo", original: locatedJPEG(t, 130), takenAt: at})
	hidden := add(sharedMedia{kind: "photo", original: locatedJPEG(t, 170), takenAt: at})
	receipt := add(sharedMedia{kind: "photo", original: locatedJPEG(t, 200), takenAt: at})
	old := add(sharedMedia{kind: "photo", original: locatedJPEG(t, 220), takenAt: at, oldThumb: true})
	trashed := add(sharedMedia{kind: "photo", original: locatedJPEG(t, 240), takenAt: at})
	f.exec(t, "UPDATE media_items SET deleted_at=now() WHERE id=$1", trashed)
	f.exec(t, "INSERT INTO ledger_attachments (transaction_id,media_id) VALUES ($1,$2),($3,$4)", transaction, attached, private, hidden)
	f.exec(t, `INSERT INTO expenses (id,trip_id,receipt_media_id,category,merchant_name,amount,notes,created_by)
		VALUES ($1,$2,$3,'food','CANARY_expense_shop',98765.43,'CANARY_expense_note','admin-1')`, kitID(t), f.trip, receipt)
	f.exec(t, "INSERT INTO albums (id,title,trip_id,created_by) VALUES ($1,'CANARY_album_title',$2,'admin-1')", album, f.trip)
	for i, id := range []domain.ID{attached, voucher, trashed, first} {
		f.exec(t, "INSERT INTO album_items (album_id,media_id,position) VALUES ($1,$2,$3)", album, id, float64(i))
	}

	canary := regexp.MustCompile(`(?i)CANARY|141\.35|43\.06|8765432|98765|7654321|admin-[12]|17:37|08:37|37:41|trips/`)
	hashes := func() (values []string) {
		rows, err := f.db.Query(t.Context(), "SELECT sha256_hex FROM media_items")
		must(t, err)
		values, err = pgx.CollectRows(rows, pgx.RowTo[string])
		must(t, err)
		return values
	}()
	// checkPrivate는 응답 전체와 그 안의 커서, 주소에서 표시 문자열과 번호를 찾는다.
	checkPrivate := func(t *testing.T, body []byte, allowed ...domain.ID) {
		t.Helper()
		text := string(body)
		var page sharedPage
		must(t, json.Unmarshal(body, &page))
		if page.NextCursor != nil {
			raw, err := base64.RawURLEncoding.DecodeString(*page.NextCursor)
			must(t, err)
			text += string(raw)
			if regexp.MustCompile(`"[a-z]":\d`).Match(raw) {
				t.Errorf("커서에 시각이 있다: %s", raw)
			}
		}
		unescaped, err := url.QueryUnescape(text)
		must(t, err)
		text += unescaped
		if found := canary.FindAllString(text, -1); found != nil {
			t.Errorf("응답에 나온 값 %q", found)
		}
		for name, id := range map[string]domain.ID{"여행": f.trip, "날짜": day, "카드": card, "숙소": lodging, "방문": visit, "장소": place, "앨범": album, "거래": transaction,
			"개인 거래": private, "예약표": voucher, "거래 사진": attached, "개인 거래 사진": hidden, "영수증": receipt, "휴지통": trashed, "이전 썸네일": old} {
			if !slices.Contains(allowed, id) && strings.Contains(text, id.String()) {
				t.Errorf("%s의 번호가 나왔다", name)
			}
		}
		for _, hash := range hashes {
			if strings.Contains(text, hash) {
				t.Error("SHA-256이 나왔다")
			}
		}
		if strings.Contains(text, "/original.") {
			t.Error("원본의 주소가 나왔다")
		}
	}
	view := func(t *testing.T, visitor, token, query string) (sharedPage, []byte) {
		t.Helper()
		response, body := f.public(t, visitor, "/api/v1/public/shares/"+token+query)
		if response.StatusCode != http.StatusOK {
			t.Fatalf("%d %s", response.StatusCode, body)
		}
		var page sharedPage
		must(t, json.Unmarshal(body, &page))
		return page, body
	}
	tripShare := func(extra map[string]any) map[string]any {
		body := map[string]any{"kind": "trip", "trip_id": f.trip, "title": "겨울 여행"}
		for key, value := range extra {
			body[key] = value
		}
		return body
	}

	t.Run("제외할 내용이 응답에 없음", func(t *testing.T) {
		created, token := f.create(t, tripShare(map[string]any{"include_plan": true, "allow_original": true}))
		if days := time.Until(created.ExpiresAt).Hours() / 24; days < 13.9 || days > 14 {
			t.Errorf("기본 기간 %.1f일", days)
		}
		page, body := view(t, "203.0.113.1", token, "")
		checkPrivate(t, body)
		if want := []string{first.String(), second.String(), video.String()}; !slices.Equal(page.ids(), want) {
			t.Errorf("항목 %v, want %v", page.ids(), want)
		}
		if len(page.Days) != 1 || page.Days[0].Date != "2026-12-30" || page.Days[0].Title != nil || !slices.Equal(page.Days[0].Cards, []string{"저녁 식사"}) {
			t.Errorf("일정 %+v", page.Days)
		}
		var fields map[string]any
		must(t, json.Unmarshal(body, &fields))
		for _, item := range fields["items"].([]any) {
			for name := range item.(map[string]any) {
				if !slices.Contains([]string{"id", "kind", "thumb_url", "view_url", "original_url", "width_px", "height_px", "taken_on"}, name) {
					t.Errorf("정하지 않은 필드 %s", name)
				}
			}
		}
		for _, item := range page.Items {
			if item.OriginalURL != nil {
				t.Error("사본이 준비되기 전에 원본 주소가 있다")
			}
			if *item.TakenOn != "2026-12-30" {
				t.Errorf("촬영 날짜 %s", *item.TakenOn)
			}
			for _, address := range []string{item.ThumbURL, item.ViewURL} {
				parsed, err := url.Parse(address)
				must(t, err)
				if parsed.Query().Get("X-Amz-Expires") != "900" {
					t.Errorf("유효 시간 %s", parsed.Query().Get("X-Amz-Expires"))
				}
				if data := fetch(t, address); !bytes.Equal(data, f.files[strings.TrimPrefix(parsed.Path, "/"+bucket+"/")]) {
					t.Error("주소의 파일이 다르다")
				}
			}
		}

		// share.copy를 실행하면 위치를 뺀 JPEG의 주소가 나온다.
		rows, err := f.db.Query(t.Context(), "SELECT payload,dedup_key FROM outbox_jobs WHERE job_type='share.copy' ORDER BY dedup_key")
		must(t, err)
		jobs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (job domain.OutboxJob, err error) {
			return job, row.Scan(&job.Payload, &job.DedupKey)
		})
		must(t, err)
		if len(jobs) != 3 { // 이전 썸네일만 있는 사진도 사본은 만든다.
			t.Errorf("작업 %d건", len(jobs))
		}
		for _, job := range jobs {
			if !strings.HasPrefix(*job.DedupKey, "share.copy:") || !strings.HasSuffix(*job.DedupKey, ":"+created.ID) {
				t.Errorf("키 %s", *job.DedupKey)
			}
			must(t, f.service.JobHandlers()["share.copy"](t.Context(), job))
			must(t, f.service.JobHandlers()["share.copy"](t.Context(), job)) // 다시 실행해도 같다.
		}
		page, body = view(t, "203.0.113.1", token, "")
		checkPrivate(t, body)
		if page.Items[0].OriginalURL == nil || page.Items[1].OriginalURL == nil || page.Items[2].OriginalURL != nil {
			t.Fatal("사진에만 원본 주소가 있어야 한다")
		}
		if !bytes.Contains(f.files[media.OriginalKey(first, mediafile.JPEG)], []byte("Exif")) {
			t.Error("시험용 원본에 EXIF가 없다")
		}
		if data := fetch(t, *page.Items[0].OriginalURL); !bytes.HasPrefix(data, []byte{0xff, 0xd8}) || bytes.Contains(data, []byte("Exif")) {
			t.Error("사본이 JPEG가 아니거나 EXIF가 남았다")
		}

		// 원본과 일정을 켜지 않은 링크에는 사본이 있어도 나오지 않는다.
		_, token = f.create(t, tripShare(nil))
		page, _ = view(t, "203.0.113.1", token, "")
		if page.Items[0].OriginalURL != nil || len(page.Days) != 0 {
			t.Error("켜지 않은 내용이 나왔다")
		}
	})

	t.Run("쪽을 나눠도 같은 내용", func(t *testing.T) {
		created, token := f.create(t, tripShare(map[string]any{"include_plan": true}))
		var ids []string
		query := "?limit=1"
		for range 5 {
			page, body := view(t, "203.0.113.2", token, query)
			checkPrivate(t, body)
			if (len(page.Days) > 0) != (len(ids) == 0) {
				t.Error("일정은 첫 쪽에만 있어야 한다")
			}
			ids = append(ids, page.ids()...)
			if page.NextCursor == nil {
				break
			}
			query = "?limit=1&cursor=" + *page.NextCursor
		}
		if want := []string{first.String(), second.String(), video.String()}; !slices.Equal(ids, want) {
			t.Errorf("항목 %v", ids)
		}
		var list struct{ Items []createdShare }
		f.owner.request(http.MethodGet, "/api/v1/shares", nil, http.StatusOK, &list)
		if i := slices.IndexFunc(list.Items, func(item createdShare) bool { return item.ID == created.ID }); i != 0 || list.Items[i].ViewCount != 1 || list.Items[i].URL != nil {
			t.Errorf("목록 %d %+v", i, list.Items)
		}
		if response, _ := f.public(t, "203.0.113.2", "/api/v1/public/shares/"+token+"?limit=101"); response.StatusCode != http.StatusBadRequest {
			t.Errorf("101개 요청 %d", response.StatusCode)
		}
	})

	t.Run("앨범", func(t *testing.T) {
		_, token := f.create(t, map[string]any{"kind": "album", "album_id": album, "title": "앨범", "include_plan": true})
		page, body := view(t, "203.0.113.3", token, "")
		checkPrivate(t, body, attached)
		if want := []string{attached.String(), first.String()}; !slices.Equal(page.ids(), want) || len(page.Days) != 0 {
			t.Errorf("항목 %v, 일정 %v", page.ids(), page.Days)
		}
	})

	t.Run("토큰은 한 번만", func(t *testing.T) {
		key := kitID(t).String()
		body := tripShare(map[string]any{"id": kitID(t), "expires_in_days": 90})
		header := http.Header{"Idempotency-Key": {key}}
		status, one := f.owner.send(t, http.MethodPost, "/api/v1/shares", body, header)
		again, two := f.owner.send(t, http.MethodPost, "/api/v1/shares", body, header)
		var created createdShare
		must(t, json.Unmarshal(one, &created))
		if status != http.StatusCreated || again != http.StatusCreated || created.URL == nil || bytes.Contains(two, []byte(`"url"`)) || !bytes.Contains(two, []byte(created.ID)) {
			t.Fatalf("%d %d %s", status, again, two)
		}
		token := strings.TrimPrefix(*created.URL, "https://journey.example/s/")
		var stored int
		must(t, f.db.QueryRow(t.Context(), "SELECT count(*) FROM idempotency_keys WHERE key=$1 AND response IS NULL", key).Scan(&stored))
		if stored != 1 {
			t.Error("응답이 저장되었다")
		}
		for _, table := range []string{"idempotency_keys", "share_links", "outbox_jobs", "exports"} {
			var found int
			must(t, f.db.QueryRow(t.Context(), "SELECT count(*) FROM "+table+" x WHERE x::text LIKE '%'||$1||'%' OR x::text LIKE '%'||$2||'%'",
				token, hex.EncodeToString([]byte(token))).Scan(&found))
			if found != 0 {
				t.Errorf("%s에 토큰이 있다", table)
			}
		}
		if status, _ = f.owner.send(t, http.MethodPost, "/api/v1/shares", tripShare(map[string]any{"id": kitID(t), "expires_in_days": 91}), nil); status != http.StatusBadRequest {
			t.Errorf("91일 %d", status)
		}
		if status, _ = f.owner.send(t, http.MethodPost, "/api/v1/shares", tripShare(map[string]any{"id": kitID(t), "trip_id": kitID(t)}), nil); status != http.StatusBadRequest {
			t.Errorf("없는 여행 %d", status)
		}
	})

	t.Run("볼 수 없는 링크는 같은 404", func(t *testing.T) {
		trace := regexp.MustCompile(`"traceId":"[^"]*"`)
		bodies := map[string]bool{}
		missing := func(name, visitor, token string) {
			t.Helper()
			response, body := f.public(t, visitor, "/api/v1/public/shares/"+token)
			if response.StatusCode != http.StatusNotFound {
				t.Errorf("%s: %d", name, response.StatusCode)
			}
			bodies[trace.ReplaceAllString(string(body), "")] = true
		}
		created, token := f.create(t, tripShare(nil))
		view(t, "203.0.113.4", token, "")
		f.owner.request(http.MethodDelete, "/api/v1/shares/"+created.ID, nil, http.StatusNoContent, nil)
		missing("중지", "203.0.113.4", token)
		f.owner.request(http.MethodDelete, "/api/v1/shares/"+created.ID, nil, http.StatusNoContent, nil)
		f.owner.request(http.MethodDelete, "/api/v1/shares/"+kitID(t).String(), nil, http.StatusNotFound, nil)

		unknown, _ := share.NewToken()
		missing("없는 토큰", "203.0.113.4", unknown)
		missing("잘못된 형식", "203.0.113.4", "short")

		created, token = f.create(t, tripShare(nil))
		f.exec(t, "UPDATE share_links SET created_at=now()-interval '2 days',expires_at=now()-interval '1 second' WHERE id=$1", created.ID)
		missing("만료", "203.0.113.5", token)

		_, tripToken := f.create(t, tripShare(nil))
		_, albumToken := f.create(t, map[string]any{"kind": "album", "album_id": album, "title": "앨범"})
		f.exec(t, "UPDATE trips SET deleted_at=now() WHERE id=$1", f.trip)
		missing("휴지통의 여행", "203.0.113.5", tripToken)
		missing("휴지통에 있는 여행의 앨범", "203.0.113.5", albumToken)
		f.owner.request(http.MethodPost, "/api/v1/downloads", map[string]any{"trip_id": f.trip}, http.StatusNotFound, nil)
		f.exec(t, "UPDATE trips SET deleted_at=NULL WHERE id=$1", f.trip)
		view(t, "203.0.113.5", tripToken, "")

		other := kitID(t)
		f.exec(t, "INSERT INTO albums (id,title,created_by) VALUES ($1,'a','admin-1')", other)
		_, token = f.create(t, map[string]any{"kind": "album", "album_id": other, "title": "앨범"})
		view(t, "203.0.113.6", token, "")
		f.exec(t, "DELETE FROM albums WHERE id=$1", other)
		missing("지운 앨범", "203.0.113.6", token)
		if len(bodies) != 1 {
			t.Errorf("응답이 %d가지이다: %v", len(bodies), bodies)
		}
	})

	t.Run("요청 한도", func(t *testing.T) {
		_, token := f.create(t, tripShare(nil))
		limited := 0
		for i := range 31 { // 맨 앞의 값을 바꿔도 한도가 늘지 않는다.
			if response, _ := f.public(t, fmt.Sprintf("198.51.100.%d, 203.0.113.7", i), "/api/v1/public/shares/"+token); response.StatusCode == http.StatusTooManyRequests {
				limited++
			}
		}
		if limited != 1 {
			t.Errorf("31번 가운데 %d번 거절", limited)
		}
		view(t, "203.0.113.8", token, "")
	})

	t.Run("원본 zip", func(t *testing.T) {
		var result struct {
			Items []struct {
				URL       string `json:"url"`
				FileName  string `json:"file_name"`
				ItemCount int    `json:"item_count"`
				ByteSize  int64  `json:"byte_size"`
			} `json:"items"`
			Skipped int `json:"skipped_count"`
		}
		f.owner.request(http.MethodPost, "/api/v1/downloads", map[string]any{"trip_id": f.trip}, http.StatusCreated, &result)
		// 사진 6장과 동영상 2개. 원본이 없는 동영상 1개는 빠진다.
		if len(result.Items) != 1 || result.Items[0].ItemCount != 8 || result.Skipped != 1 {
			t.Fatalf("%+v", result)
		}
		path := strings.TrimPrefix(result.Items[0].URL, f.owner.addr)
		var found int
		must(t, f.db.QueryRow(t.Context(), "SELECT count(*) FROM exports x WHERE x::text LIKE '%'||$1||'%'", strings.TrimPrefix(path, "/api/v1/public/downloads/")).Scan(&found))
		if found != 0 {
			t.Error("exports에 토큰이 있다")
		}
		response, body := f.public(t, "203.0.113.9", path)
		if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "application/zip" {
			t.Fatalf("%d %s", response.StatusCode, body)
		}
		archive, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
		must(t, err)
		want := map[string]int{}
		for key, data := range f.files {
			if strings.Contains(key, "/original.") && !strings.Contains(key, trashed.String()) {
				want[fmt.Sprintf("%x", sha256.Sum256(data))]++
			}
		}
		names := map[string]bool{}
		var size int64
		for _, file := range archive.File {
			if !regexp.MustCompile(`^\d{8}_\d{6}_`).MatchString(file.Name) || !strings.HasPrefix(file.Name, "20261230_") || names[file.Name] || file.Method != zip.Store {
				t.Errorf("파일 %q, 방식 %d", file.Name, file.Method)
			}
			names[file.Name] = true
			reader, err := file.Open()
			must(t, err)
			data, err := io.ReadAll(reader)
			must(t, err)
			size += int64(len(data))
			want[fmt.Sprintf("%x", sha256.Sum256(data))]--
		}
		for sum, count := range want {
			if count != 0 {
				t.Errorf("SHA-256 %s: %d개 차이", sum, count)
			}
		}
		if !names["20261230_173741_CANARY_name.jpg"] || !names["20261230_173741_CANARY_name_2.jpg"] || size != result.Items[0].ByteSize {
			t.Errorf("이름 %v, 크기 %d", names, size)
		}

		f.owner.request(http.MethodPost, "/api/v1/downloads", map[string]any{"media_ids": []domain.ID{second, second, trashed}}, http.StatusCreated, &result)
		if len(result.Items) != 1 || result.Items[0].ItemCount != 1 || result.Skipped != 1 {
			t.Errorf("고른 사진 %+v", result)
		}
		f.owner.request(http.MethodPost, "/api/v1/downloads", map[string]any{"album_id": album}, http.StatusCreated, &result)
		if len(result.Items) != 1 || result.Items[0].ItemCount != 2 {
			t.Errorf("앨범 %+v", result)
		}
		for _, body := range []map[string]any{{}, {"media_ids": []string{}}, {"trip_id": f.trip, "album_id": album}} {
			f.owner.request(http.MethodPost, "/api/v1/downloads", body, http.StatusBadRequest, nil)
		}
		f.exec(t, "UPDATE exports SET expires_at=now()-interval '1 second'")
		if response, _ = f.public(t, "203.0.113.9", path); response.StatusCode != http.StatusNotFound {
			t.Errorf("기간이 지난 zip %d", response.StatusCode)
		}
	})

	t.Run("로그인이 필요한 경로", func(t *testing.T) {
		for _, path := range []string{"/api/v1/shares", "/api/v1/public/shares/", "/api/v1/public/other"} {
			response, err := http.Get(f.owner.addr + path)
			must(t, err)
			_ = response.Body.Close()
			if response.StatusCode != http.StatusUnauthorized {
				t.Errorf("%s: %d", path, response.StatusCode)
			}
		}
	})
}

func fetch(t *testing.T, address string) []byte {
	t.Helper()
	response, err := http.Get(address)
	must(t, err)
	defer func() { _ = response.Body.Close() }()
	data, err := io.ReadAll(response.Body)
	must(t, err)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("파일 %d", response.StatusCode)
	}
	return data
}
