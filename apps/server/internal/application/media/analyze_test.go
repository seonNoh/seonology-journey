package media

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type analysisTx struct{ open bool }

func (x *analysisTx) WithinTx(ctx context.Context, run func(context.Context) error) error {
	x.open = true
	defer func() { x.open = false }()
	return run(ctx)
}

// analysisWorld는 분석에 필요한 저장소와 모델이다. 트랜잭션 안에서 외부를 부르면 시험이 실패한다.
type analysisWorld struct {
	ports.MediaStoragePort
	t      *testing.T
	tx     analysisTx
	source AnalyzeSource
	jobs   []kit.Job
	stored []SceneEmbedding

	describes, embeds, failures int
	embedErr, framesErr         error
	frames                      []Frame
	objects                     map[string]bool
	searched                    *SearchRequest
}

func (w *analysisWorld) outside() {
	w.t.Helper()
	if w.tx.open {
		w.t.Error("트랜잭션 안에서 외부를 불렀다")
	}
}

func (w *analysisWorld) AnalyzeSource(context.Context, domain.ID) (AnalyzeSource, error) {
	return w.source, nil
}

func (w *analysisWorld) SaveCaption(_ context.Context, _ domain.ID, analysis ports.PhotoAnalysis) error {
	w.source.Item.AICaption, w.source.Item.AIScene = &analysis.Caption, &analysis.Scene
	return nil
}

func (w *analysisWorld) SaveEmbedding(_ context.Context, _ domain.ID, embedding domain.Embedding) error {
	w.source.Item.Embedding = &embedding
	return nil
}

func (w *analysisWorld) FinishAnalysis(_ context.Context, _ domain.ID, embedding *domain.Embedding, scenes []SceneEmbedding) (domain.MediaItem, error) {
	w.source.Item.AIStatus = domain.AIDone
	if embedding != nil {
		w.source.Item.Embedding = embedding
	}
	w.stored = append(w.stored, scenes...)
	w.source.HasScenes = len(w.stored) > 0
	return w.source.Item, nil
}

func (w *analysisWorld) FailAnalysis(context.Context, domain.ID) error {
	w.failures++
	return nil
}

func (w *analysisWorld) EnqueueJob(_ context.Context, job kit.Job) (bool, error) {
	w.jobs = append(w.jobs, job)
	return true, nil
}

func (w *analysisWorld) AnalyzePhoto(_ context.Context, photo ports.Document) (ports.PhotoAnalysis, error) {
	w.outside()
	w.describes++
	if data, err := io.ReadAll(photo.Body); err != nil || string(data) != "large" || photo.MIMEType != "image/webp" {
		w.t.Errorf("설명 요청 %q %v", data, err)
	}
	return ports.PhotoAnalysis{Scene: domain.SceneFood, Tags: []string{"라멘"}, Caption: "라멘 한 그릇", Score: .5}, nil
}

func (w *analysisWorld) EmbedImage(_ context.Context, image ports.Document) (domain.Embedding, error) {
	w.outside()
	w.embeds++
	if image.ObjectKey != "lg" && !w.objects[image.ObjectKey] {
		w.t.Errorf("저장하지 않은 사진 %q", image.ObjectKey)
	}
	return domain.Embedding{1}, w.embedErr
}

func (w *analysisWorld) EmbedText(context.Context, string) (domain.Embedding, error) {
	w.outside()
	return domain.Embedding{1}, w.embedErr
}

func (w *analysisWorld) Frames(context.Context, string, *int) ([]Frame, error) {
	w.outside()
	return w.frames, w.framesErr
}

func (w *analysisWorld) GetObjectContent(context.Context, string, *ports.ByteRange, int64) (ports.ObjectContent, error) {
	w.outside()
	return ports.ObjectContent{Bytes: []byte("large")}, nil
}

func (w *analysisWorld) PresignObject(context.Context, ports.ObjectDownload) (ports.SignedURL, error) {
	return ports.SignedURL{URL: "https://storage.test/playback"}, nil
}

func (w *analysisWorld) PutObject(_ context.Context, key, _ string, _ io.Reader) error {
	w.outside()
	if !slices.ContainsFunc(w.jobs, func(job kit.Job) bool { return job.Type == DeleteObjectsJob }) {
		w.t.Error("지우는 작업보다 먼저 저장했다")
	}
	w.objects[key] = true
	return nil
}

func (w *analysisWorld) DeleteObject(_ context.Context, key string) error {
	w.outside()
	delete(w.objects, key)
	return nil
}

func (w *analysisWorld) Search(_ context.Context, request SearchRequest) (ports.Page[SearchHit], error) {
	w.searched = &request
	return ports.Page[SearchHit]{Items: []SearchHit{{MediaID: w.source.Item.ID}}}, nil
}

func (w *analysisWorld) types() []string {
	var types []string
	for _, job := range w.jobs {
		types = append(types, job.Type)
	}
	return types
}

func newWorld(t *testing.T, kind domain.MediaType) (*analysisWorld, *Analyzer) {
	id, large, taken := domain.ID(uuid.Must(uuid.NewV7())), "lg", time.Date(2027, 1, 1, 3, 0, 0, 0, time.UTC)
	w := &analysisWorld{t: t, objects: map[string]bool{}, source: AnalyzeSource{LargeKey: &large,
		Item: domain.MediaItem{ID: id, MediaType: kind, TakenAt: &taken, Geom: &domain.Point{Lat: 35, Lng: 139}, UploaderSub: "sub", AIStatus: domain.AIPending}}}
	return w, &Analyzer{Tx: &w.tx, Jobs: w, Store: w, Searches: w, Storage: w, Vision: w, Embedding: w, Frames: w,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

func (w *analysisWorld) job(attempt int) domain.OutboxJob {
	payload, err := json.Marshal(w.source.Item.ID)
	if err != nil {
		w.t.Fatal(err)
	}
	return domain.OutboxJob{ID: w.source.Item.ID, Payload: payload, Attempts: attempt, MaxAttempts: 6}
}

func TestAnalyzeKeepsCaption(t *testing.T) {
	w, analyzer := newWorld(t, domain.MediaPhoto)
	w.embedErr = domain.ErrProviderUnavailable
	for attempt := 1; attempt <= 2; attempt++ {
		if err := analyzer.analyze(t.Context(), w.job(attempt)); !errors.Is(err, domain.ErrProviderUnavailable) {
			t.Fatalf("%d번째 실행 %v", attempt, err)
		}
		if w.source.Item.AIStatus != domain.AIPending || w.source.Item.AICaption == nil || len(w.jobs) != 0 {
			t.Fatalf("임베딩이 실패한 뒤의 상태 %+v", w.source.Item)
		}
	}
	w.embedErr = nil
	if err := analyzer.analyze(t.Context(), w.job(3)); err != nil {
		t.Fatal(err)
	}
	if w.describes != 1 || w.embeds != 3 || w.source.Item.AIStatus != domain.AIDone || w.failures != 0 {
		t.Errorf("설명 %d번, 임베딩 %d번, 상태 %s", w.describes, w.embeds, w.source.Item.AIStatus)
	}
	if got := w.types(); !slices.Equal(got, []string{GroupJob, "visit.cluster"}) {
		t.Errorf("다음 작업 %v", got)
	}
}

func TestAnalyzeFailsOnLastAttempt(t *testing.T) {
	w, analyzer := newWorld(t, domain.MediaPhoto)
	w.embedErr = domain.ErrProviderUnavailable
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if err := analyzer.analyze(canceled, w.job(6)); err == nil || w.failures != 0 {
		t.Errorf("종료된 파드가 실패로 표시했다: %v", err)
	}
	if err := analyzer.analyze(t.Context(), w.job(6)); err == nil || w.failures != 1 {
		t.Errorf("마지막 실패 %v, 표시 %d번", err, w.failures)
	}
}

func TestAnalyzeVideo(t *testing.T) {
	w, analyzer := newWorld(t, domain.MediaVideo)
	if err := analyzer.analyze(t.Context(), w.job(1)); err != nil || w.describes != 1 || w.embeds != 1 || len(w.stored) != 0 || w.source.Item.AIStatus != domain.AIDone {
		t.Fatalf("재생본이 없는 동영상 %v %+v", err, w)
	}
	playback := "playback"
	w.source.PlaybackKey, w.frames = &playback, []Frame{{Ms: 0, Data: []byte("a")}, {Ms: 10_000, Data: []byte("b")}}
	if err := analyzer.analyze(t.Context(), w.job(1)); err != nil {
		t.Fatal(err)
	}
	if w.describes != 1 || w.embeds != 3 || len(w.stored) != 2 || w.stored[1].Ms != 10_000 || len(w.objects) != 0 {
		t.Errorf("장면 %v, 남은 파일 %v, 설명 %d번, 임베딩 %d번", len(w.stored), w.objects, w.describes, w.embeds)
	}
	if got := w.types(); !slices.Equal(got, []string{DeleteObjectsJob}) {
		t.Errorf("동영상의 작업 %v", got)
	}

	w, analyzer = newWorld(t, domain.MediaVideo)
	w.source.PlaybackKey, w.framesErr = &playback, domain.ErrProviderUnavailable
	if err := analyzer.analyze(t.Context(), w.job(1)); err == nil || w.source.Item.Embedding == nil || w.source.Item.AIStatus == domain.AIDone {
		t.Errorf("장면만 실패한 동영상 %v", err)
	}
}

func TestSearchFallsBackToWords(t *testing.T) {
	w, analyzer := newWorld(t, domain.MediaPhoto)
	text := "  Snow 눈 덮인 snow 강 "
	if _, err := analyzer.Search(t.Context(), "sub", ports.MediaListQuery{Query: &text}); err != nil || w.searched.Embedding == nil ||
		!slices.Equal(w.searched.Words, []string{"snow", "눈", "덮인", "강"}) {
		t.Errorf("검색 조건 %+v %v", w.searched, err)
	}
	w.embedErr = domain.ErrProviderUnavailable
	if page, err := analyzer.Search(t.Context(), "sub", ports.MediaListQuery{Query: &text}); err != nil || w.searched.Embedding != nil || len(page.Items) != 1 {
		t.Errorf("임베딩이 실패한 검색 %+v %v", page, err)
	}
	blank := "  "
	if _, err := analyzer.Search(t.Context(), "sub", ports.MediaListQuery{Query: &blank}); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("빈 검색어 %v", err)
	}
}
