package application

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const curationJob = "media.curate_album"
const curationPollJob = "media.curate_result"

func (s *Service) Jobs() map[string]func(context.Context, domain.OutboxJob) error {
	return map[string]func(context.Context, domain.OutboxJob) error{
		calendarSyncJob:      s.runCalendar,
		calendarMoveEventJob: s.runCalendarMoveEvent,
		calendarFinishJob:    s.runCalendarFinish,
		mediaExtractExifJob:  s.runExtractExif,
		contextPushJob:       s.runContextPush,
		MediaAnalysisJob:     s.runAnalysis,
		mediaDeleteJob:       s.runDelete,
		mediaAbortJob:        s.runAbort,
		curationJob:          s.runCuration,
		curationPollJob:      s.runCurationPoll,
	}
}

func (s *Service) runCalendar(ctx context.Context, job domain.OutboxJob) error {
	var payload calendarJob
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		return domain.ErrValidation
	}
	return s.synchronizeCard(ctx, payload)
}

// runDelete는 키마다 쓰는 곳이 없는지 다시 확인하고 지운다. 작업이 늦게 실행되는 동안 같은 번호로 다시 올린 파일을 지우지 않기 위해서이다.
func (s *Service) runDelete(ctx context.Context, job domain.OutboxJob) error {
	var keys []string
	if err := json.Unmarshal(job.Payload, &keys); err != nil {
		return domain.ErrValidation
	}
	if len(keys) == 0 {
		return nil
	}
	store, err := s.mediaStore()
	if err != nil {
		return err
	}
	for _, key := range keys {
		used, err := store.ObjectInUse(ctx, key)
		if err != nil {
			return err
		}
		if used {
			continue
		}
		if err := s.recordProvider("storage", s.Storage.DeleteObject(ctx, key)); err != nil && !errors.Is(err, domain.ErrNotFound) {
			return err
		}
	}
	return nil
}

// runAbort는 만료된 조각 전송을 취소한다. 이미 합쳤거나 취소한 전송은 건너뛴다.
func (s *Service) runAbort(ctx context.Context, job domain.OutboxJob) error {
	var uploads []MultipartUpload
	if err := json.Unmarshal(job.Payload, &uploads); err != nil {
		return domain.ErrValidation
	}
	storage, ok := s.Storage.(ports.MediaStoragePort)
	if !ok {
		return domain.ErrProviderUnavailable
	}
	for _, upload := range uploads {
		err := storage.AbortMultipart(ctx, upload.Key, upload.UploadID)
		if errors.Is(err, domain.ErrNotFound) {
			err = nil
		}
		if err := s.recordProvider("storage", err); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) runAnalysis(ctx context.Context, job domain.OutboxJob) error {
	var id domain.ID
	if err := json.Unmarshal(job.Payload, &id); err != nil {
		return domain.ErrValidation
	}
	item, err := s.Media.Get(ctx, id)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil || item.AIStatus == domain.AIDone {
		return err
	}
	analysis, embedding, err := s.inspectPhoto(ctx, item)
	if err != nil && job.Attempts < job.MaxAttempts {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	save := s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if item.TripID != nil {
			if lockErr := s.TripLocker.LockTrip(ctx, *item.TripID); lockErr != nil && !errors.Is(lockErr, domain.ErrNotFound) {
				return lockErr
			}
		}
		latest, loadErr := s.Media.Get(ctx, id)
		if errors.Is(loadErr, domain.ErrNotFound) {
			return nil
		}
		if loadErr != nil {
			return loadErr
		}
		if latest.AIStatus == domain.AIDone {
			return nil
		}
		latest.AIStatus = domain.AIFailed
		if err == nil {
			latest.AIStatus = domain.AIDone
			latest.AITags, latest.AIScene, latest.AICaption, latest.AIScore = analysis.Tags, &analysis.Scene, &analysis.Caption, &analysis.Score
			latest.Embedding = &embedding
			if groupErr := s.groupBurst(ctx, &latest); groupErr != nil {
				return groupErr
			}
		}
		if updateErr := s.Media.Update(ctx, latest); updateErr != nil {
			return updateErr
		}
		view, viewErr := s.mediaView(ctx, latest)
		if viewErr != nil {
			return viewErr
		}
		return s.mediaEvent(ctx, view)
	})
	return errors.Join(err, save)
}

func (s *Service) inspectPhoto(ctx context.Context, item domain.MediaItem) (ports.PhotoAnalysis, domain.Embedding, error) {
	var analysis ports.PhotoAnalysis
	var embedding domain.Embedding
	if s.Vision == nil {
		return analysis, embedding, s.recordProvider("vision", domain.ErrProviderUnavailable)
	}
	data, err := s.Storage.GetObjectBytes(ctx, item.R2OriginalKey, &ports.ByteRange{Start: 0, End: item.ByteSize - 1})
	if err := s.recordProvider("storage", err); err != nil {
		return analysis, embedding, err
	}
	analysis, err = s.Vision.AnalyzePhoto(ctx, ports.Document{MIMEType: item.MIMEType, Body: bytes.NewReader(data)})
	if err := s.recordProvider("vision", err); err != nil {
		return analysis, embedding, err
	}
	if !analysis.Scene.Valid() || !finite(float64(analysis.Score)) {
		return analysis, embedding, domain.ErrProviderUnavailable
	}
	embedding, err = s.Embedding.EmbedImage(ctx, ports.Document{MIMEType: item.MIMEType, ObjectKey: item.R2OriginalKey, Body: bytes.NewReader(data)})
	err = s.recordProvider("embedding", err)
	return analysis, embedding, err
}

func (s *Service) groupBurst(ctx context.Context, value *domain.MediaItem) error {
	if value.TripID == nil || value.TakenAt == nil || s.BurstMatcher == nil {
		return nil
	}
	neighbors, err := s.BurstMatcher.BurstNeighbors(ctx, *value)
	if err != nil || len(neighbors) == 0 {
		return err
	}
	groupID, primary := value.ID, value.ID
	score := option(value.AIScore, float32(-math.MaxFloat32))
	for _, neighbor := range neighbors {
		candidate := option(neighbor.BurstGroupID, neighbor.ID)
		if candidate.String() < groupID.String() {
			groupID = candidate
		}
		rating := option(neighbor.AIScore, float32(-math.MaxFloat32))
		if rating > score || rating == score && neighbor.ID.String() < primary.String() {
			primary, score = neighbor.ID, rating
		}
	}
	value.BurstGroupID, value.IsGroupPrimary = &groupID, value.ID == primary
	for _, neighbor := range neighbors {
		isPrimary := neighbor.ID == primary
		if neighbor.BurstGroupID != nil && *neighbor.BurstGroupID == groupID && neighbor.IsGroupPrimary == isPrimary {
			continue
		}
		neighbor.BurstGroupID, neighbor.IsGroupPrimary = &groupID, isPrimary
		if err := s.Media.Update(ctx, neighbor); err != nil {
			return err
		}
		view, err := s.mediaView(ctx, neighbor)
		if err != nil {
			return err
		}
		if err := s.mediaEvent(ctx, view); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) queueCuration(ctx context.Context, trip domain.Trip) error {
	kind := domain.MediaPhoto
	limit := 100
	query := ports.MediaListQuery{TripID: &trip.ID, MediaType: &kind, PageRequest: ports.PageRequest{Limit: &limit}}
	count := 0
	for {
		media, err := s.Media.List(ctx, query, nil)
		if err != nil {
			return err
		}
		count += len(media.Items)
		if count >= curationMinPhotos {
			key := fmt.Sprintf("curate:%s:%d", trip.ID, trip.Version)
			return s.enqueue(ctx, &trip.ID, curationJob, &key, trip.ID)
		}
		if media.NextCursor == nil {
			return nil
		}
		query.Cursor = media.NextCursor
	}
}

type curationPoll struct {
	TripID domain.ID
	JobID  string
}

func (s *Service) runCuration(ctx context.Context, job domain.OutboxJob) error {
	var tripID domain.ID
	if err := json.Unmarshal(job.Payload, &tripID); err != nil {
		return domain.ErrValidation
	}
	trip, err := s.Trips.Get(ctx, tripID)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if trip.Status != domain.TripCompleted {
		return nil
	}
	kind := domain.MediaPhoto
	query := ports.MediaListQuery{TripID: &tripID, MediaType: &kind}
	var photos []domain.MediaItem
	for {
		media, err := s.Media.List(ctx, query, nil)
		if err != nil {
			return err
		}
		photos = append(photos, media.Items...)
		if media.NextCursor == nil {
			break
		}
		query.Cursor = media.NextCursor
	}
	if len(photos) < curationMinPhotos {
		return nil
	}
	request := ports.AlbumCurationRequest{TripID: tripID}
	for _, item := range curationCandidates(photos, ports.AlbumCurationMaxPhotos) {
		signed, err := s.Storage.PresignDownload(ctx, item.R2OriginalKey, signedURLTTL)
		if err := s.recordProvider("storage", err); err != nil {
			return err
		}
		request.Photos = append(request.Photos, ports.CurationPhoto{MediaID: item.ID, URL: signed.URL})
	}
	jobID, err := s.Curation.SubmitAlbumCuration(ctx, request)
	if err := s.recordProvider("album_curation", err); err != nil {
		return err
	}
	if jobID == "" {
		return domain.ErrProviderUnavailable
	}
	key := "curate-result:" + job.ID.String()
	return s.enqueue(ctx, &tripID, curationPollJob, &key, curationPoll{TripID: tripID, JobID: jobID})
}

func (s *Service) runCurationPoll(ctx context.Context, job domain.OutboxJob) error {
	var payload curationPoll
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		return domain.ErrValidation
	}
	result, err := s.Curation.GetJobResult(ctx, payload.JobID)
	if err := s.recordProvider("album_curation", err); err != nil {
		return err
	}
	if (result.Status == domain.OutboxQueued || result.Status == domain.OutboxRunning) && now().Before(job.CreatedAt.Add(2*time.Hour)) {
		return domain.ErrJobPending
	}
	if result.Status != domain.OutboxDone {
		return domain.ErrProviderUnavailable
	}
	return s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := s.TripLocker.LockTrip(ctx, payload.TripID); err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				return nil
			}
			return err
		}
		trip, err := s.Trips.Get(ctx, payload.TripID)
		if errors.Is(err, domain.ErrNotFound) {
			return nil
		}
		if err != nil || trip.Status != domain.TripCompleted {
			return err
		}
		if err := s.Highlights.ReplaceHighlights(ctx, trip.ID, result.HighlightIDs); err != nil {
			return err
		}
		if trip.CoverMediaID != nil || result.CoverCandidate == nil {
			return nil
		}
		if err := s.checkMedia(ctx, trip.ID, result.CoverCandidate); err != nil {
			return err
		}
		trip.CoverMediaID, trip.UpdatedAt = result.CoverCandidate, now()
		_, err = s.Trips.Update(ctx, trip, trip.Version)
		return err
	})
}
