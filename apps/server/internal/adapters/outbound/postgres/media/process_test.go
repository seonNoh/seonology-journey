package media_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"log/slog"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres"
	pgkit "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	pgmedia "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/media"
	pgplaces "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	mediafile "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// bucket은 메모리의 저장소이다. 트랜잭션 안에서 부르면 시험이 실패한다.
type bucket struct {
	ports.MediaStoragePort
	t       *testing.T
	db      *postgres.Store
	objects map[string][]byte
	aborted []string
	broken  error
}

func (b *bucket) outside(ctx context.Context) {
	b.t.Helper()
	if _, ok := b.db.DB(ctx).(interface{ Rollback(context.Context) error }); ok {
		b.t.Error("트랜잭션 안에서 저장소를 불렀다")
	}
}

func (b *bucket) OpenObject(ctx context.Context, key string, _ *ports.ByteRange) (ports.ObjectStream, error) {
	b.outside(ctx)
	data, ok := b.objects[key]
	if b.broken != nil || !ok {
		return ports.ObjectStream{}, errors.Join(b.broken, domain.ErrNotFound)
	}
	return ports.ObjectStream{ReadCloser: io.NopCloser(bytes.NewReader(data))}, nil
}

func (b *bucket) GetObjectBytes(ctx context.Context, key string, r *ports.ByteRange) ([]byte, error) {
	b.outside(ctx)
	data, ok := b.objects[key]
	if !ok || r.Start >= int64(len(data)) {
		return nil, domain.ErrNotFound
	}
	return data[r.Start:min(r.End+1, int64(len(data)))], nil
}

func (b *bucket) PutObject(ctx context.Context, key, _ string, body io.Reader) error {
	b.outside(ctx)
	data, err := io.ReadAll(body)
	b.objects[key] = data
	return err
}

func (b *bucket) DeleteObject(ctx context.Context, key string) error {
	b.outside(ctx)
	delete(b.objects, key)
	return nil
}

func (b *bucket) AbortMultipart(ctx context.Context, key, upload string) error {
	b.outside(ctx)
	b.aborted = append(b.aborted, key+" "+upload)
	return nil
}

// converter는 libvips 없이 정해진 결과를 반환한다.
type converter struct {
	media.Converter
	exif []byte
	err  error
}

func (c converter) Thumbnails(_ context.Context, path string, format mediafile.Format) (media.Thumbnails, error) {
	if _, err := os.Stat(path); err != nil || format == "" {
		return media.Thumbnails{}, errors.Join(err, domain.ErrValidation)
	}
	gray := image.NewGray(image.Rect(0, 0, 90, 80))
	for i := range gray.Pix {
		gray.Pix[i] = uint8(i * 7)
	}
	return media.Thumbnails{WidthPx: 4000, HeightPx: 3000, Small: media.Image{Data: []byte("small"), MIMEType: "image/webp", WidthPx: 512, HeightPx: 384},
		Large: media.Image{Data: []byte("large!"), MIMEType: "image/webp", WidthPx: 2048, HeightPx: 1536}, Gray: gray, EXIF: c.exif}, c.err
}

// tiff는 2027-01-01 10:00:00 +09:00에 북위 43도 3분 36초, 동경 141도 21분 0초에서 찍은 EXIF이다.
func tiff() []byte {
	text := "II*\x00\x08\x00\x00\x00" +
		"\x02\x00" + "\x69\x87\x04\x00\x01\x00\x00\x00\x26\x00\x00\x00" + "\x25\x88\x04\x00\x01\x00\x00\x00\x5f\x00\x00\x00" + "\x00\x00\x00\x00" +
		"\x02\x00" + "\x03\x90\x02\x00\x14\x00\x00\x00\x44\x00\x00\x00" + "\x11\x90\x02\x00\x07\x00\x00\x00\x58\x00\x00\x00" + "\x00\x00\x00\x00" +
		"2027:01:01 10:00:00\x00" + "+09:00\x00" +
		"\x04\x00" + "\x01\x00\x02\x00\x02\x00\x00\x00N\x00\x00\x00" + "\x02\x00\x05\x00\x03\x00\x00\x00\x95\x00\x00\x00" +
		"\x03\x00\x02\x00\x02\x00\x00\x00E\x00\x00\x00" + "\x04\x00\x05\x00\x03\x00\x00\x00\xad\x00\x00\x00" + "\x00\x00\x00\x00"
	raw := []byte(text)
	for _, value := range []byte{43, 3, 36, 141, 21, 0} {
		raw = append(raw, value, 0, 0, 0, 1, 0, 0, 0)
	}
	return raw
}

type processing struct {
	*fixture
	bucket    *bucket
	converter *converter
	processor *media.Processor
}

func newProcessing(t *testing.T) *processing {
	f := open(t)
	p := &processing{fixture: f, bucket: &bucket{t: t, db: f.db, objects: map[string][]byte{}}, converter: &converter{exif: tiff()}}
	p.processor = &media.Processor{Tx: f.db, Jobs: pgkit.Jobs{Source: f.db}, Store: pgmedia.ProcessStore{Source: f.db}, Cards: postgres.Cards{Store: f.db},
		Areas: pgplaces.Store{Source: f.db}, Storage: p.bucket, Converter: p.converter, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), TempDir: t.TempDir()}
	f.exec(t, `INSERT INTO areas (code,country_code,name,name_ko,prefecture,centroid,revision) VALUES ('T-SAPPORO','JP','札幌市中央区','삿포로시 주오구','北海道',
		ST_SetSRID(ST_MakePoint(141.35,43.06),4326)::geography,'test')`)
	f.exec(t, `INSERT INTO area_parts (code,part,geom) VALUES ('T-SAPPORO',1,ST_MakeEnvelope(141.2,42.9,141.5,43.2,4326))`)
	return p
}

// TestProcessing은 컨테이너를 시작하는 시간이 길어 데이터베이스 하나를 함께 쓴다.
// 정리는 전체 행을 세므로 먼저, 처리는 날짜가 겹치는 여행을 세므로 다른 여행을 만들기 전에 실행한다.
func TestProcessing(t *testing.T) {
	p := newProcessing(t)
	for _, step := range []struct {
		name string
		run  func(*testing.T, *processing)
	}{{"정리", testCleanup}, {"처리", testProcess}, {"동영상", testVideoJobs}, {"휴지통과 방문", testTrashAndVisits}} {
		t.Run(step.name, func(t *testing.T) { step.run(t, p) })
	}
}

// add는 저장소의 파일과 그 파일을 쓰는 사진을 만든다.
func (p *processing) add(t *testing.T, trip *domain.ID, kind, mime, data, status string) domain.MediaItem {
	t.Helper()
	id := newID(t)
	sum := sha256.Sum256([]byte(data))
	item := domain.MediaItem{ID: id, R2OriginalKey: "media/2027/" + id.String() + "/original", SHA256Hex: hex.EncodeToString(sum[:]), ByteSize: int64(len(data))}
	p.bucket.objects[item.R2OriginalKey] = []byte(data)
	p.exec(t, `INSERT INTO media_items (id,trip_id,uploader_sub,media_type,r2_original_key,sha256_hex,mime_type,byte_size,processing_status)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, id, trip, alice, kind, item.R2OriginalKey, item.SHA256Hex, mime, item.ByteSize, status)
	return item
}

func (p *processing) run(t *testing.T, kind string, id domain.ID, attempts int) (domain.OutboxJob, error) {
	t.Helper()
	payload, err := json.Marshal(id)
	must(t, err)
	job := domain.OutboxJob{ID: newID(t), JobType: kind, Payload: payload, Attempts: attempts, MaxAttempts: 6}
	err = p.processor.JobHandlers()[kind](t.Context(), job)
	files, readErr := os.ReadDir(p.processor.TempDir)
	must(t, readErr)
	if len(files) != 0 {
		t.Errorf("임시 파일 %d개가 남았다", len(files))
	}
	return job, err
}

func (p *processing) read(t *testing.T, id domain.ID) domain.MediaItem {
	t.Helper()
	item, err := pgmedia.ScanItem(p.conn.QueryRow(t.Context(), "SELECT "+pgmedia.Columns("m")+" FROM media_items m WHERE m.id=$1", id))
	must(t, err)
	return item
}

func (p *processing) count(t *testing.T, from string, args ...any) int {
	t.Helper()
	var count int
	must(t, p.conn.QueryRow(t.Context(), "SELECT count(*) FROM "+from, args...).Scan(&count))
	return count
}

func (p *processing) card(t *testing.T, trip domain.ID, start string, lat, lng float64) domain.ID {
	t.Helper()
	id := newID(t)
	p.exec(t, `INSERT INTO plan_cards (id,trip_id,category,title,status,start_at,timezone,sort_order,geom,created_by,updated_by)
		VALUES ($1,$2,'schedule','일정','confirmed',$3,'Asia/Tokyo',1,ST_SetSRID(ST_MakePoint($5::float8,$4::float8),4326)::geography,$6,$6)`, id, trip, start, lat, lng, alice)
	return id
}

const jpegData = "\xff\xd8\xff\xe0photo "

func testProcess(t *testing.T, p *processing) {
	trip, day := p.trip(t), newID(t)
	p.exec(t, "INSERT INTO trip_days (id,trip_id,day_number,travel_date) VALUES ($1,$2,2,'2027-01-01')", day, trip)
	card := p.card(t, trip, "2027-01-01T01:30:00Z", 43.0601, 141.3501)

	t.Run("위치가 있는 사진", func(t *testing.T) {
		added := p.add(t, &trip, "photo", "image/jpeg", jpegData+"1", "pending")
		job, err := p.run(t, media.ProcessJob, added.ID, 1)
		must(t, err)
		item := p.read(t, added.ID)
		small, large := media.VariantKey(item.ID, domain.VariantSmall, mediafile.WebP), media.VariantKey(item.ID, domain.VariantLarge, mediafile.WebP)
		if !item.TakenAt.Equal(time.Date(2027, 1, 1, 1, 0, 0, 0, time.UTC)) || *item.TakenTZ != "Asia/Tokyo" || *item.TakenOn != "2027-01-01" ||
			item.Geom == nil || *item.AreaCode != "T-SAPPORO" || *item.DayID != day || *item.CardID != card || item.ProcessingStatus != domain.ProcessingReady {
			t.Errorf("촬영 정보가 다르다: %+v", item)
		}
		if *item.R2ThumbSMKey != small || *item.R2ThumbLGKey != large || *item.WidthPx != 4000 || item.DHash == nil || item.Sharpness == nil || *item.Sharpness <= 0 {
			t.Errorf("썸네일 정보가 다르다: %+v", item)
		}
		if string(p.bucket.objects[small]) != "small" || string(p.bucket.objects[large]) != "large!" {
			t.Error("썸네일이 저장소에 없다")
		}
		if p.count(t, "media_variants WHERE media_id=$1 AND (kind,r2_key,byte_size,width_px) IN (('sm',$2,5,512),('lg',$3,6,2048))", item.ID, small, large) != 2 {
			t.Error("파생 파일이 다르다")
		}
		if p.count(t, "outbox_jobs WHERE job_type=$1 AND owner_sub=$2 AND payload->>'day'='2027-01-01'", places.VisitClusterJob, alice) != 1 {
			t.Error("방문 작업이 없다")
		}
		if p.count(t, "outbox_jobs WHERE dedup_key=$1 AND trip_id=$2", "media.analyze:"+item.ID.String()+":"+job.ID.String(), trip) != 1 {
			t.Error("분석 작업이 없다")
		}
	})

	// 4단계까지의 사진은 처리하지 않았어도 ready이고, 썸네일이 trips/에 있다.
	t.Run("이미 ready인 사진", func(t *testing.T) {
		added := p.add(t, &trip, "photo", "image/jpeg", jpegData+"2", "ready")
		chosen := newID(t)
		p.exec(t, "INSERT INTO trip_days (id,trip_id,day_number,travel_date) VALUES ($1,$2,1,'2026-12-31')", chosen, trip)
		p.exec(t, "UPDATE media_items SET day_id=$2,card_id=$3,r2_thumb_sm_key='trips/old-sm',is_favorite=true,ai_caption='설명' WHERE id=$1", added.ID, chosen, card)
		_, err := p.run(t, media.ProcessJob, added.ID, 1)
		must(t, err)
		item := p.read(t, added.ID)
		if item.TakenAt == nil || *item.TakenTZ != "Asia/Tokyo" || item.AreaCode == nil || item.R2ThumbLGKey == nil || item.DHash == nil {
			t.Errorf("채우지 않았다: %+v", item)
		}
		if *item.DayID != chosen || *item.CardID != card || !item.IsFavorite || *item.AICaption != "설명" {
			t.Errorf("사용자가 고른 값을 바꾸었다: %+v", item)
		}
		if p.count(t, `outbox_jobs WHERE job_type='media.delete_objects' AND payload='["trips/old-sm"]' AND next_run_at>now()+interval '12 hours'`) != 1 {
			t.Error("바꾼 썸네일을 정리하지 않는다")
		}
	})

	t.Run("위치가 없는 사진", func(t *testing.T) {
		before := p.count(t, "outbox_jobs WHERE job_type=$1", places.VisitClusterJob)
		p.exec(t, "DELETE FROM outbox_jobs WHERE job_type=$1", places.VisitClusterJob)
		p.converter.exif = nil
		defer func() { p.converter.exif = tiff() }()
		added := p.add(t, &trip, "photo", "image/jpeg", jpegData+"3", "pending")
		_, err := p.run(t, media.ProcessJob, added.ID, 1)
		must(t, err)
		if item := p.read(t, added.ID); item.TakenAt != nil || item.TakenTZ != nil || item.ProcessingStatus != domain.ProcessingReady {
			t.Errorf("%+v", item)
		}
		if before != 1 || p.count(t, "outbox_jobs WHERE job_type=$1", places.VisitClusterJob) != 0 {
			t.Error("위치와 시각이 없는 사진이 방문 작업을 등록했다")
		}
	})

	for name, change := range map[string]func(*testing.T, domain.MediaItem){
		"다른 내용": func(_ *testing.T, item domain.MediaItem) {
			p.bucket.objects[item.R2OriginalKey] = []byte(jpegData + "X")
		},
		"더 긴 파일": func(_ *testing.T, item domain.MediaItem) {
			p.bucket.objects[item.R2OriginalKey] = append(p.bucket.objects[item.R2OriginalKey], '!')
		},
		"잘린 파일": func(_ *testing.T, item domain.MediaItem) {
			p.bucket.objects[item.R2OriginalKey] = p.bucket.objects[item.R2OriginalKey][:5]
		},
		"다른 형식": func(t *testing.T, item domain.MediaItem) {
			p.exec(t, "UPDATE media_items SET mime_type='image/png' WHERE id=$1", item.ID)
		},
	} {
		t.Run("대조 실패/"+name, func(t *testing.T) {
			added := p.add(t, &trip, "photo", "image/jpeg", jpegData+name, "pending")
			change(t, added)
			job, err := p.run(t, media.ProcessJob, added.ID, 1)
			must(t, err)
			item := p.read(t, added.ID)
			if item.ProcessingStatus != domain.ProcessingFailed || item.Version != 2 || item.R2ThumbSMKey != nil ||
				p.count(t, "outbox_jobs WHERE dedup_key=$1", "media.analyze:"+item.ID.String()+":"+job.ID.String()) != 0 {
				t.Errorf("%+v", item)
			}
		})
	}

	t.Run("저장소 오류", func(t *testing.T) {
		added := p.add(t, &trip, "photo", "image/jpeg", jpegData+"4", "pending")
		p.bucket.broken = domain.ErrProviderUnavailable
		defer func() { p.bucket.broken = nil }()
		for attempt, want := range map[int]domain.ProcessingStatus{1: domain.ProcessingPending, 6: domain.ProcessingFailed} {
			p.exec(t, "UPDATE media_items SET processing_status='pending' WHERE id=$1", added.ID)
			if _, err := p.run(t, media.ProcessJob, added.ID, attempt); !errors.Is(err, domain.ErrProviderUnavailable) {
				t.Errorf("%d번째 오류 %v", attempt, err)
			}
			if got := p.read(t, added.ID).ProcessingStatus; got != want {
				t.Errorf("%d번째 상태 %s", attempt, got)
			}
		}
	})

	t.Run("여행이 없는 사진", func(t *testing.T) {
		process := func(status, data string) *domain.ID {
			t.Helper()
			added := p.add(t, nil, "photo", "image/jpeg", jpegData+data, status)
			_, err := p.run(t, media.ProcessJob, added.ID, 1)
			must(t, err)
			return p.read(t, added.ID).TripID
		}
		if got := process("pending", "5"); got == nil || *got != trip {
			t.Errorf("여행에 넣지 않았다: %v", got)
		}
		if got := process("ready", "6"); got != nil {
			t.Error("이미 처리한 사진을 여행에 넣었다")
		}
		if got := process("pending", "1"); got != nil {
			t.Error("같은 파일이 있는 여행에 넣었다")
		}
		p.exec(t, "UPDATE plan_cards SET geom=ST_SetSRID(ST_MakePoint(139.7,35.6),4326)::geography WHERE id=$1", card)
		if got := process("pending", "7"); got != nil {
			t.Error("50km 밖의 여행에 넣었다")
		}
		p.exec(t, "UPDATE plan_cards SET geom=ST_SetSRID(ST_MakePoint(141.35,43.06),4326)::geography WHERE id=$1", card)
		other := p.trip(t)
		if got := process("pending", "8"); got != nil {
			t.Error("날짜가 겹치는 여행이 둘인데 넣었다")
		}
		p.exec(t, "UPDATE trips SET deleted_at=now() WHERE id=$1", other)
		if got := process("pending", "9"); got == nil {
			t.Error("휴지통의 여행도 세었다")
		}
	})

	t.Run("지워진 사진", func(t *testing.T) {
		_, err := p.run(t, media.ProcessJob, newID(t), 1)
		must(t, err)
	})
}

func testVideoJobs(t *testing.T, p *processing) {
	trip := p.trip(t)
	data, err := os.ReadFile("../../../../domain/media/testdata/located.mp4")
	must(t, err)
	video := p.add(t, &trip, "video", "video/mp4", string(data), "pending")
	info, err := mediafile.ReadVideo(bytes.NewReader(data), int64(len(data)))
	must(t, err)

	_, err = p.run(t, media.ProcessJob, video.ID, 1)
	must(t, err)
	item := p.read(t, video.ID)
	if item.DurationMs == nil || *item.DurationMs != int(info.Duration/time.Millisecond) || *item.WidthPx != info.Width || item.Geom == nil ||
		item.R2ThumbSMKey != nil || item.ProcessingStatus != domain.ProcessingReady {
		t.Fatalf("동영상 정보가 다르다: %+v", item)
	}
	p.exec(t, "INSERT INTO media_variants (media_id,kind,r2_key,mime_type,byte_size) VALUES ($1,'poster','poster','image/jpeg',10)", video.ID)
	p.bucket.objects["poster"] = []byte(jpegData)
	_, err = p.run(t, media.ProcessJob, video.ID, 1)
	must(t, err)
	if item = p.read(t, video.ID); item.R2ThumbSMKey == nil || item.DHash != nil || *item.WidthPx != info.Width {
		t.Errorf("포스터의 썸네일이 다르다: %+v", item)
	}

	_, err = p.run(t, media.VerifyJob, video.ID, 1)
	must(t, err)
	if got := p.read(t, video.ID); got.ProcessingStatus != domain.ProcessingReady || got.Version != item.Version {
		t.Errorf("맞는 원본을 바꾸었다: %+v", got)
	}
	p.bucket.objects[video.R2OriginalKey] = append(slices.Clone(data[:len(data)-1]), data[len(data)-1]^1)
	_, err = p.run(t, media.VerifyJob, video.ID, 1)
	must(t, err)
	if got := p.read(t, video.ID).ProcessingStatus; got != domain.ProcessingFailed {
		t.Errorf("상태 %s", got)
	}
	_, err = p.run(t, media.ProcessJob, video.ID, 1)
	must(t, err)
	if got := p.read(t, video.ID).ProcessingStatus; got != domain.ProcessingFailed {
		t.Errorf("대조에 실패한 동영상을 %s로 바꾸었다", got)
	}
}

// 만료된 업로드, 30일이 지난 사진, 정상 사진, 같은 번호로 다시 올린 파일을 함께 두고 대상만 지워지는지 확인한다.
func testCleanup(t *testing.T, p *processing) {
	system := postgres.System{Store: p.db}
	jobs := application.SystemJobs{Store: system, Tx: p.db, Jobs: pgkit.Jobs{Source: p.db}, Storage: p.bucket, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	service := &application.Service{Repositories: application.Repositories{Media: postgres.Media{Store: p.db}}, Providers: application.Providers{Storage: p.bucket}}
	put := func(key string) { p.bucket.objects[key] = []byte(key) }
	upload := func(mediaID domain.ID, role, key string, multipart *string, status, expires string) {
		t.Helper()
		put(key)
		p.exec(t, `INSERT INTO media_uploads (id,media_id,role,r2_key,r2_upload_id,mime_type,byte_size,sha256_hex,status,created_by,expires_at)
			VALUES ($1,$2,$3,$4,$5,'video/mp4',10,$6,$7,$8,now()+$9::text::interval)`, newID(t), mediaID, role, key, multipart, strings.Repeat("c", 64), status, alice, expires)
	}

	normal := p.add(t, nil, "photo", "image/jpeg", "normal", "ready")
	recent := p.add(t, nil, "photo", "image/jpeg", "recent", "ready")
	old := p.add(t, nil, "photo", "image/jpeg", "old", "ready")
	failed := p.add(t, nil, "photo", "image/jpeg", "failed", "failed")
	waiting := p.add(t, nil, "video", "video/mp4", "waiting", "ready") // 재생본만 등록하고 원본을 끝내지 못했다.
	p.exec(t, "UPDATE media_items SET original_state='pending' WHERE id=$1", waiting.ID)
	p.exec(t, "UPDATE media_items SET deleted_at=now()-interval '29 days' WHERE id=$1", recent.ID)
	p.exec(t, "UPDATE media_items SET deleted_at=now()-interval '31 days',r2_thumb_sm_key='old-sm' WHERE id=$1", old.ID)
	for id, key := range map[domain.ID]string{normal.ID: "normal-lg", old.ID: "old-lg", waiting.ID: "waiting-playback"} {
		put(key)
		p.exec(t, "INSERT INTO media_variants (media_id,kind,r2_key,mime_type,byte_size) VALUES ($1,'playback',$2,'video/mp4',1)", id, key)
	}
	put("old-sm")
	multipart, running := "multipart-1", "multipart-2"
	upload(newID(t), "original", "abandoned", nil, "open", "-1 hour")
	upload(newID(t), "original", "abandoned-parts", &multipart, "open", "-1 hour")
	upload(newID(t), "original", "fresh-parts", &running, "open", "1 hour")
	upload(newID(t), "original", "completing", nil, "completing", "-10 minutes")
	p.exec(t, `INSERT INTO media_uploads (id,media_id,role,r2_key,mime_type,byte_size,sha256_hex,status,created_by,expires_at) VALUES
		($1,$2,'original',$3,'video/mp4',10,$7,'open',$8,now()-interval '1 hour'),
		($4,$5,'original',$6,'image/jpeg',10,$7,'open',$8,now()-interval '1 hour')`, newID(t), waiting.ID, waiting.R2OriginalKey, newID(t), normal.ID, normal.R2OriginalKey,
		strings.Repeat("c", 64), alice)
	upload(old.ID, "playback", "old-done", nil, "done", "-1 hour")

	must(t, jobs.SystemJobHandlers()[application.SystemCleanupJob](t.Context(), domain.OutboxJob{}))

	// 삭제 작업이 늦게 실행되는 동안 같은 키로 다시 올린 파일이다.
	upload(newID(t), "original", "abandoned", nil, "open", "1 hour")
	reused := p.add(t, nil, "photo", "image/jpeg", "reused", "ready")
	p.exec(t, "UPDATE media_items SET r2_original_key='old-lg' WHERE id=$1", reused.ID)

	rows, err := p.conn.Query(t.Context(), "SELECT job_type,payload FROM outbox_jobs WHERE job_type IN ('media.delete_objects','media.abort_uploads')")
	must(t, err)
	var queued []domain.OutboxJob
	for rows.Next() {
		var job domain.OutboxJob
		must(t, rows.Scan(&job.JobType, &job.Payload))
		queued = append(queued, job)
	}
	must(t, rows.Err())
	for _, job := range queued {
		must(t, service.Jobs()[job.JobType](t.Context(), job))
	}

	for key, want := range map[string]bool{
		normal.R2OriginalKey: true, "normal-lg": true, recent.R2OriginalKey: true, failed.R2OriginalKey: true, "waiting-playback": true,
		"fresh-parts": true, "completing": true, "abandoned": true, "old-lg": true,
		old.R2OriginalKey: false, "old-sm": false, waiting.R2OriginalKey: false, "abandoned-parts": false,
	} {
		if _, ok := p.bucket.objects[key]; ok != want {
			t.Errorf("%s: 남음 %t, want %t", key, ok, want)
		}
	}
	if !slices.Equal(p.bucket.aborted, []string{"abandoned-parts multipart-1"}) {
		t.Errorf("취소한 전송 %v", p.bucket.aborted)
	}
	if p.count(t, "media_items WHERE id=ANY($1)", []domain.ID{normal.ID, recent.ID, failed.ID, waiting.ID}) != 4 || p.count(t, "media_items WHERE id=$1", old.ID) != 0 {
		t.Error("지운 사진이 다르다")
	}
	if p.count(t, "media_uploads") != 3 || p.count(t, "media_uploads WHERE media_id=$1", old.ID) != 0 {
		t.Errorf("남은 업로드 %d건", p.count(t, "media_uploads"))
	}
	if want := fmt.Sprintf("%s\t%s\t%d\t%s\n", normal.R2OriginalKey, normal.SHA256Hex, normal.ByteSize, normal.ID); string(p.bucket.objects["backup/originals.tsv"]) != want {
		t.Errorf("원본 목록 %q", p.bucket.objects["backup/originals.tsv"])
	}
}

func testTrashAndVisits(t *testing.T, p *processing) {
	ctx := t.Context()
	trip := p.trip(t)
	photo, album := p.photo(t, &trip), newID(t)
	p.exec(t, "INSERT INTO albums (id,title,created_by) VALUES ($1,'앨범',$2)", album, bob)
	p.exec(t, "INSERT INTO album_items (album_id,media_id,position) VALUES ($1,$2,1)", album, photo)
	repository := postgres.Media{Store: p.db}
	must(t, repository.Delete(ctx, photo))
	if _, err := repository.Get(ctx, photo); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("휴지통의 사진이 보인다: %v", err)
	}
	if err := repository.Delete(ctx, photo); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("두 번 지운 결과 %v", err)
	}
	restored, err := repository.Restore(ctx, photo)
	must(t, err)
	if restored.DeletedAt != nil || restored.Version != 3 || p.count(t, "albums WHERE id=$1 AND version=3", album) != 1 {
		t.Errorf("되살린 사진 %+v", restored)
	}
	if _, err := repository.Restore(ctx, photo); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("정상 사진을 되살린 결과 %v", err)
	}

	first, second, visit := newID(t), newID(t), newID(t)
	for _, id := range []domain.ID{first, second} {
		p.exec(t, `INSERT INTO places (id,source,source_id,name,category,country_code,geom) VALUES ($1::uuid,'user',$1::text,'가게','restaurant','JP',
			ST_SetSRID(ST_MakePoint(141.35,43.06),4326)::geography)`, id)
	}
	store := pgplaces.Store{Source: p.db}
	save := func(v places.Visit, expected int) places.Visit {
		t.Helper()
		var saved places.Visit
		must(t, p.db.WithinTx(ctx, func(ctx context.Context) error {
			var err error
			saved, err = store.SaveVisit(ctx, alice, v, expected)
			return err
		}))
		return saved
	}
	place := func(want *domain.ID, version int) {
		t.Helper()
		item := p.read(t, photo)
		if (item.PlaceID == nil) != (want == nil) || want != nil && *item.PlaceID != *want || item.Version != version {
			t.Errorf("장소 %v, 버전 %d, want %v %d", item.PlaceID, item.Version, want, version)
		}
	}
	saved := save(places.Visit{ID: visit, PlaceID: &first, PlaceName: "가게", State: places.VisitConfirmed, Source: places.VisitPhoto,
		ArrivedAt: time.Date(2027, 1, 1, 1, 0, 0, 0, time.UTC), Timezone: "Asia/Tokyo", VisitedOn: "2027-01-01", Visitors: []string{alice}}, 0)
	must(t, pgplaces.SignalStore{Source: p.db}.LinkMedia(ctx, alice, visit, []domain.ID{photo}))
	place(&first, 4)
	saved.PlaceID = &second
	saved = save(saved, saved.Version)
	place(&second, 5)
	saved = save(saved, saved.Version) // 장소가 그대로이면 사진을 바꾸지 않는다.
	place(&second, 5)
	saved.State = places.VisitRejected
	saved = save(saved, saved.Version)
	place(nil, 6)
	saved.State = places.VisitConfirmed
	save(saved, saved.Version)
	place(&second, 7)
	must(t, p.db.WithinTx(ctx, func(ctx context.Context) error { return store.DeleteVisit(ctx, alice, visit) }))
	place(nil, 8)
	if item := p.read(t, photo); item.VisitID != nil {
		t.Error("지운 방문에 연결되어 있다")
	}
}
