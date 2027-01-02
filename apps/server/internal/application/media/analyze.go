package media

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const (
	// AnalyzeTimeout과 GroupTimeout은 작업의 제한 시간이다. 두 작업 모두 파드에서 한 번에 하나만 실행한다.
	AnalyzeTimeout = 100 * time.Second
	GroupTimeout   = 100 * time.Second

	maxLargeBytes = 20 << 20
	// frameRetention은 장면 사진을 지우지 못하고 끝났을 때 남겨 두는 시간이다. 다시 시도하는 시간을 모두 더한 것보다 길다.
	frameRetention = 24 * time.Hour
)

// AnalyzeSource는 분석할 사진과 파생 파일의 위치이다. Item.Embedding도 채운다.
type AnalyzeSource struct {
	Item        domain.MediaItem
	LargeKey    *string
	PlaybackKey *string
	// HasScenes는 동영상의 장면을 이미 저장했는지이다.
	HasScenes bool
}

// SceneEmbedding은 동영상의 한 장면이다.
type SceneEmbedding struct {
	Ms        int
	Embedding domain.Embedding
}

// AnalyzeStore는 사진 분석의 저장소이다. 휴지통의 사진도 분석해야 되살린 뒤에 바로 찾을 수 있으므로 모두 읽는다.
type AnalyzeStore interface {
	AnalyzeSource(ctx context.Context, id domain.ID) (AnalyzeSource, error)
	// SaveCaption은 설명이 비어 있을 때만 설명, 태그, 장면, 점수를 저장한다.
	SaveCaption(ctx context.Context, id domain.ID, analysis ports.PhotoAnalysis) error
	SaveEmbedding(ctx context.Context, id domain.ID, embedding domain.Embedding) error
	// FinishAnalysis는 장면을 바꾸고 ai_status를 done으로 바꾼다. nil인 값은 바꾸지 않는다. 지워진 사진이면 domain.ErrNotFound이다.
	FinishAnalysis(ctx context.Context, id domain.ID, embedding *domain.Embedding, scenes []SceneEmbedding) (domain.MediaItem, error)
	// FailAnalysis는 끝나지 않은 분석만 failed로 바꾼다.
	FailAnalysis(ctx context.Context, id domain.ID) error
}

// Analyzer는 설명과 임베딩을 만들고, 연속 사진을 묶고, 문장으로 사진을 찾는다.
type Analyzer struct {
	Tx        ports.TxManager
	Jobs      kit.JobQueue
	Store     AnalyzeStore
	Groups    GroupStore
	Searches  SearchStore
	Storage   ports.MediaStoragePort
	Vision    ports.VisionPort
	Embedding ports.EmbeddingPort
	Frames    FrameExtractor
	Log       *slog.Logger
	// ObserveProvider는 저장소와 모델 호출의 결과를 받는다. nil이면 기록하지 않는다.
	ObserveProvider func(provider, outcome string)
}

var (
	_ JobHandlers = (*Analyzer)(nil)
	_ Searcher    = (*Analyzer)(nil)
)

func (a *Analyzer) JobHandlers() map[string]func(context.Context, domain.OutboxJob) error {
	return map[string]func(context.Context, domain.OutboxJob) error{AnalyzeJob: a.analyze, GroupJob: a.group}
}

// analyze는 이미 저장한 단계를 건너뛴다. 4단계까지의 사진과 재생본이 나중에 온 동영상은 빠진 단계만 실행한다.
func (a *Analyzer) analyze(ctx context.Context, job domain.OutboxJob) error {
	var id domain.ID
	if err := json.Unmarshal(job.Payload, &id); err != nil {
		return domain.ErrValidation
	}
	source, err := a.Store.AnalyzeSource(ctx, id)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if source.Item.MediaType == domain.MediaVoucher || source.LargeKey == nil {
		return nil // lg를 만들면 media.process가 다시 등록한다.
	}
	if err := a.inspect(ctx, job, source); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			if _, readErr := a.Store.AnalyzeSource(ctx, id); errors.Is(readErr, domain.ErrNotFound) {
				return nil // 분석하는 동안 완전히 지워졌다.
			}
		}
		return a.failed(ctx, job, id, err)
	}
	return nil
}

// failed는 시도를 다 쓴 작업의 사진만 failed로 바꾼다.
func (a *Analyzer) failed(ctx context.Context, job domain.OutboxJob, id domain.ID, err error) error {
	// 파드가 종료되어 취소된 작업은 다른 파드가 이어받는다.
	if errors.Is(ctx.Err(), context.Canceled) || job.Attempts < job.MaxAttempts {
		return err
	}
	// 제한 시간이 지나 실패했어도 결과는 저장한다.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return errors.Join(err, a.Store.FailAnalysis(ctx, id))
}

func (a *Analyzer) inspect(ctx context.Context, job domain.OutboxJob, source AnalyzeSource) error {
	item := source.Item
	// 설명은 부를 때마다 비용이 들므로 임베딩을 요청하기 전에 저장한다.
	if item.AICaption == nil {
		analysis, err := a.describe(ctx, *source.LargeKey)
		if err != nil {
			return err
		}
		if err := a.Store.SaveCaption(ctx, item.ID, analysis); err != nil {
			return err
		}
	}
	var embedding *domain.Embedding
	if item.Embedding == nil {
		value, err := a.embedImage(ctx, *source.LargeKey, "image/webp")
		if err != nil {
			return err
		}
		embedding = &value
	}
	var scenes []SceneEmbedding
	if item.MediaType == domain.MediaVideo && source.PlaybackKey != nil && !source.HasScenes {
		if embedding != nil { // 재생본을 읽지 못해도 포스터로는 찾을 수 있어야 한다.
			if err := a.Store.SaveEmbedding(ctx, item.ID, *embedding); err != nil {
				return err
			}
			embedding = nil
		}
		var err error
		if scenes, err = a.scenes(ctx, job, item, *source.PlaybackKey); err != nil {
			return err
		}
	}
	return a.Tx.WithinTx(ctx, func(ctx context.Context) error {
		saved := item
		if item.AIStatus != domain.AIDone || embedding != nil || len(scenes) > 0 {
			var err error
			if saved, err = a.Store.FinishAnalysis(ctx, item.ID, embedding, scenes); err != nil {
				return err
			}
		}
		return a.follow(ctx, saved)
	})
}

// follow는 사진의 다음 작업을 등록한다.
func (a *Analyzer) follow(ctx context.Context, item domain.MediaItem) error {
	if item.MediaType != domain.MediaPhoto || item.TakenAt == nil {
		return nil
	}
	now := time.Now()
	if _, err := a.Jobs.EnqueueJob(ctx, NewGroupJob(item.TripID, *item.TakenAt, now)); err != nil {
		return err
	}
	// 음식 사진은 영수증의 거래와 이어지므로 장면을 안 뒤에 방문을 한 번 더 계산한다.
	if item.AIScene == nil || *item.AIScene != domain.SceneFood || item.Geom == nil {
		return nil
	}
	_, err := a.Jobs.EnqueueJob(ctx, places.NewVisitClusterJob(item.UploaderSub, *item.TakenAt, now))
	return err
}

func (a *Analyzer) describe(ctx context.Context, key string) (ports.PhotoAnalysis, error) {
	object, err := a.Storage.GetObjectContent(ctx, key, nil, maxLargeBytes)
	if err := a.observe("storage", err); err != nil {
		return ports.PhotoAnalysis{}, err
	}
	if a.Vision == nil {
		return ports.PhotoAnalysis{}, a.observe("vision", domain.ErrProviderUnavailable)
	}
	analysis, err := a.Vision.AnalyzePhoto(ctx, ports.Document{MIMEType: "image/webp", ObjectKey: key, Body: bytes.NewReader(object.Bytes)})
	if err == nil && (!analysis.Scene.Valid() || analysis.Caption == "" || math.IsNaN(float64(analysis.Score))) {
		err = domain.ErrProviderUnavailable
	}
	return analysis, a.observe("vision", err)
}

// embedImage는 저장소의 사진을 보낸다. 어댑터가 서명한 주소를 만들고 모델이 그 주소를 읽는다.
func (a *Analyzer) embedImage(ctx context.Context, key, mimeType string) (domain.Embedding, error) {
	if a.Embedding == nil {
		return domain.Embedding{}, a.observe("embedding", domain.ErrProviderUnavailable)
	}
	value, err := a.Embedding.EmbedImage(ctx, ports.Document{MIMEType: mimeType, ObjectKey: key})
	return value, a.observe("embedding", err)
}

// scenes는 재생본의 장면을 임베딩으로 바꾼다.
// 모델은 사진의 주소만 받으므로 장면을 저장소에 잠시 두었다가 지운다. 도중에 파드가 종료되어도 남지 않도록 지우는 작업을 먼저 등록한다.
func (a *Analyzer) scenes(ctx context.Context, job domain.OutboxJob, item domain.MediaItem, playback string) ([]SceneEmbedding, error) {
	signed, err := a.Storage.PresignObject(ctx, ports.ObjectDownload{Key: playback, TTL: OriginalURLTTL})
	if err := a.observe("storage", err); err != nil {
		return nil, err
	}
	frames, err := a.Frames.Frames(ctx, signed.URL, item.DurationMs)
	if err != nil {
		return nil, fmt.Errorf("media %s: %w", item.ID, err)
	}
	if len(frames) == 0 {
		return nil, nil
	}
	keys := make([]string, len(frames))
	for i, frame := range frames {
		keys[i] = frameKey(item.ID, frame.Ms)
	}
	if err := a.Tx.WithinTx(ctx, func(ctx context.Context) error {
		_, err := a.Jobs.EnqueueJob(ctx, kit.Job{Type: DeleteObjectsJob, DedupKey: DeleteObjectsJob + ":frames:" + job.ID.String(),
			Payload: keys, RunAt: time.Now().Add(frameRetention)})
		return err
	}); err != nil {
		return nil, err
	}
	defer a.removeFrames(ctx, keys)
	scenes := make([]SceneEmbedding, 0, len(frames))
	for i, frame := range frames {
		if err := a.observe("storage", a.Storage.PutObject(ctx, keys[i], frameMIME, bytes.NewReader(frame.Data))); err != nil {
			return nil, err
		}
		embedding, err := a.embedImage(ctx, keys[i], frameMIME)
		if err != nil {
			return nil, err
		}
		scenes = append(scenes, SceneEmbedding{Ms: frame.Ms, Embedding: embedding})
	}
	return scenes, nil
}

func (a *Analyzer) removeFrames(ctx context.Context, keys []string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	for _, key := range keys {
		if err := a.Storage.DeleteObject(ctx, key); err != nil && !errors.Is(err, domain.ErrNotFound) {
			_ = a.observe("storage", err)
			return // 등록해 둔 작업이 지운다.
		}
	}
}

func frameKey(id domain.ID, ms int) string { return fmt.Sprintf("%sframes/%d.jpg", prefix(id), ms) }

func (a *Analyzer) observe(provider string, err error) error {
	if a.ObserveProvider != nil {
		outcome := "success"
		if err != nil {
			outcome = "error"
		}
		a.ObserveProvider(provider, outcome)
	}
	return err
}
