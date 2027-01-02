package media_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/pgvector/pgvector-go"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres"
	pgkit "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	pgmedia "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
	"git.seonology.com/seonology/seonology-journey/apps/server/migrations"
)

// models는 정해진 값을 반환하는 저장소와 모델이다.
type models struct {
	ports.MediaStoragePort
	describes, failing int
	text               domain.Embedding
	textErr            error
}

func (m *models) GetObjectContent(context.Context, string, *ports.ByteRange, int64) (ports.ObjectContent, error) {
	return ports.ObjectContent{Bytes: []byte("large")}, nil
}

func (m *models) PresignObject(context.Context, ports.ObjectDownload) (ports.SignedURL, error) {
	return ports.SignedURL{URL: "https://storage.test/playback.mp4"}, nil
}

func (m *models) PutObject(context.Context, string, string, io.Reader) error { return nil }
func (m *models) DeleteObject(context.Context, string) error                 { return nil }

func (m *models) AnalyzePhoto(context.Context, ports.Document) (ports.PhotoAnalysis, error) {
	m.describes++
	return ports.PhotoAnalysis{Scene: domain.SceneFood, Tags: []string{"라멘", "ラーメン"}, Caption: "라멘 한 그릇", Score: .5}, nil
}

func (m *models) EmbedImage(_ context.Context, image ports.Document) (domain.Embedding, error) {
	if m.failing > 0 {
		m.failing--
		return domain.Embedding{}, domain.ErrProviderUnavailable
	}
	if strings.Contains(image.ObjectKey, "/frames/10000.") {
		return direction(2), nil
	}
	return direction(0), nil
}

func (m *models) EmbedText(context.Context, string) (domain.Embedding, error) {
	return m.text, m.textErr
}

func (m *models) Frames(context.Context, string, *int) ([]media.Frame, error) {
	return []media.Frame{{Ms: 0, Data: []byte("a")}, {Ms: 10_000, Data: []byte("b")}}, nil
}

// direction은 첫 축에서 angle만큼 돌아간 벡터이다. 두 벡터의 거리는 각도의 차이만으로 정해진다.
func direction(angle float64) domain.Embedding {
	return domain.Embedding{float32(math.Cos(angle)), float32(math.Sin(angle))}
}

type analysis struct {
	*fixture
	models   *models
	analyzer *media.Analyzer
	handlers map[string]func(context.Context, domain.OutboxJob) error
}

// newAnalysis는 운영과 같은 로캘 C의 데이터베이스를 쓴다.
func newAnalysis(t *testing.T) *analysis {
	f := open(t)
	f.exec(t, "CREATE DATABASE locale_c TEMPLATE template0 ENCODING 'UTF8' LC_COLLATE 'C' LC_CTYPE 'C'")
	config := f.conn.Config()
	dsn := fmt.Sprintf("postgres://postgres@%s:%d/locale_c?sslmode=disable", config.Host, config.Port)
	c := new(fixture)
	var err error
	c.conn, err = pgx.Connect(t.Context(), dsn)
	must(t, err)
	t.Cleanup(func() { _ = c.conn.Close(context.Background()) })
	c.exec(t, "CREATE EXTENSION postgis; CREATE EXTENSION vector; CREATE EXTENSION pgcrypto")
	c.db, err = postgres.Open(t.Context(), dsn, migrations.Files)
	must(t, err)
	t.Cleanup(c.db.Close)
	for sub, name := range map[string]domain.Username{alice: domain.UserSeon, bob: domain.UserKkogu} {
		must(t, postgres.Users{Store: c.db}.Upsert(t.Context(), domain.User{Sub: sub, Username: name, DisplayName: string(name),
			Role: domain.RoleJourneyAdmin, HomeTZ: "Asia/Tokyo", CreatedAt: time.Now()}))
	}
	store, m := pgmedia.AnalyzeStore{Source: c.db}, &models{text: direction(0)}
	a := &analysis{fixture: c, models: m, analyzer: &media.Analyzer{Tx: c.db, Jobs: pgkit.Jobs{Source: c.db}, Store: store, Groups: store, Searches: store,
		Storage: m, Vision: m, Embedding: m, Frames: m, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}}
	a.handlers = a.analyzer.JobHandlers()
	return a
}

func (a *analysis) run(t *testing.T, kind string, payload any, attempt int) error {
	t.Helper()
	raw, err := json.Marshal(payload)
	must(t, err)
	return a.handlers[kind](t.Context(), domain.OutboxJob{ID: newID(t), JobType: kind, Payload: raw, Attempts: attempt, MaxAttempts: 6})
}

func (a *analysis) set(t *testing.T, id domain.ID, angle float64, columns string, args ...any) {
	t.Helper()
	embedding := direction(angle)
	a.exec(t, "UPDATE media_items SET embedding=$2,"+columns+" WHERE id=$1", append([]any{id, pgvector.NewVector(embedding[:])}, args...)...)
}

func (a *analysis) search(t *testing.T, text string, query ports.MediaListQuery) ports.Page[media.SearchHit] {
	t.Helper()
	query.Query = &text
	page, err := a.analyzer.Search(t.Context(), alice, query)
	must(t, err)
	return page
}

func (a *analysis) jobs(t *testing.T, kind string) int {
	t.Helper()
	var count int
	must(t, a.conn.QueryRow(t.Context(), "SELECT count(*) FROM outbox_jobs WHERE job_type=$1", kind).Scan(&count))
	return count
}

func TestAnalysisIntegration(t *testing.T) {
	a := newAnalysis(t)
	t.Run("분석", func(t *testing.T) { testAnalyzeJob(t, a) })
	t.Run("묶음", func(t *testing.T) { testGroupJob(t, a) })
	t.Run("검색", func(t *testing.T) { testSearch(t, a) })
}

func testAnalyzeJob(t *testing.T, a *analysis) {
	trip := a.trip(t)
	id := a.photo(t, &trip)
	a.exec(t, `UPDATE media_items SET taken_at='2027-01-01T03:00:00Z',r2_thumb_lg_key='trips/old/lg.webp',
		geom=ST_SetSRID(ST_MakePoint(139,35),4326)::geography WHERE id=$1`, id)
	a.models.failing = 2
	for attempt := 1; attempt <= 2; attempt++ {
		if err := a.run(t, media.AnalyzeJob, id, attempt); !errors.Is(err, domain.ErrProviderUnavailable) {
			t.Fatalf("%d번째 실행 %v", attempt, err)
		}
	}
	var caption, status string
	must(t, a.conn.QueryRow(t.Context(), "SELECT ai_caption,ai_status FROM media_items WHERE id=$1", id).Scan(&caption, &status))
	if caption != "라멘 한 그릇" || status != "pending" || a.jobs(t, media.GroupJob) != 0 {
		t.Errorf("임베딩이 실패한 뒤 설명 %q, 상태 %q", caption, status)
	}
	must(t, a.run(t, media.AnalyzeJob, id, 3))
	var embedded bool
	must(t, a.conn.QueryRow(t.Context(), "SELECT ai_status,embedding IS NOT NULL FROM media_items WHERE id=$1", id).Scan(&status, &embedded))
	if a.models.describes != 1 || status != "done" || !embedded || a.jobs(t, media.GroupJob) != 1 || a.jobs(t, "visit.cluster") != 1 {
		t.Errorf("설명 %d번, 상태 %q, 임베딩 %v", a.models.describes, status, embedded)
	}

	video := a.photo(t, &trip)
	a.exec(t, "UPDATE media_items SET media_type='video',mime_type='video/mp4' WHERE id=$1", video)
	must(t, a.run(t, media.AnalyzeJob, video, 1))
	must(t, a.conn.QueryRow(t.Context(), "SELECT ai_status FROM media_items WHERE id=$1", video).Scan(&status))
	if status != "pending" {
		t.Errorf("포스터가 없는 동영상의 상태 %q", status)
	}
	a.exec(t, `INSERT INTO media_variants (media_id,kind,r2_key,mime_type,byte_size) VALUES ($1,'lg','v-lg','image/webp',1),($1,'playback','v-play','video/mp4',1)`, video)
	must(t, a.run(t, media.AnalyzeJob, video, 1))
	var scenes int
	must(t, a.conn.QueryRow(t.Context(), "SELECT ai_status,(SELECT count(*) FROM media_embeddings WHERE media_id=$1) FROM media_items WHERE id=$1", video).Scan(&status, &scenes))
	if status != "done" || scenes != 2 || a.jobs(t, media.DeleteObjectsJob) != 1 {
		t.Errorf("동영상의 상태 %q, 장면 %d개", status, scenes)
	}
	a.models.text = direction(2)
	page := a.search(t, "무관한말", ports.MediaListQuery{TripID: &trip})
	if len(page.Items) != 2 || page.Items[0].MediaID != video || page.Items[0].MatchMs == nil || *page.Items[0].MatchMs != 10_000 || page.Items[1].MatchMs != nil {
		t.Errorf("장면 검색 %+v", page.Items)
	}
}
