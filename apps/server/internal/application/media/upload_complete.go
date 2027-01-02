package media

import (
	"context"
	"errors"
	"strings"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	mediafile "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

var (
	// errLostParts는 조각 전송도 합친 파일도 없는 경우이다. 404로 답해 POST /uploads로 다시 열게 한다.
	errLostParts = errors.Join(domain.ErrNotFound, errors.New("조각이 남아 있지 않음"))
	// errRejected는 받을 수 없는 파일이라 업로드를 끝내야 하는 경우이다.
	errRejected = errors.Join(domain.ErrValidation, errors.New("내용이 파일 형식과 다름"))
)

func (s *Uploads) CompleteUpload(ctx context.Context, userSub string, id domain.ID, parts []ports.ObjectPart) (Detail, error) {
	if _, err := s.owned(ctx, userSub, id); err != nil {
		return Detail{}, err
	}
	// 기다리던 기기의 연결이 끊겨도 합치기와 저장을 끝낸다.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), completeTimeout)
	defer cancel()
	claimed := false
	record, err := s.change(ctx, id, func(current *UploadRecord) bool {
		now := s.now()
		running := current.Status == UploadCompleting && current.Extra.CompletingAt != nil && now.Before(current.Extra.CompletingAt.Add(completeLease))
		claimed = current.Status == UploadOpen || current.Status == UploadCompleting && !running
		if !claimed {
			return false
		}
		current.Status, current.Extra.CompletingAt = UploadCompleting, &now
		// 완료하는 사이에 만료 정리가 행과 파일을 지우지 않게 한다.
		if minimum := now.Add(closedRetention); current.ExpiresAt.Before(minimum) {
			current.ExpiresAt = minimum
		}
		return true
	})
	if err != nil {
		return Detail{}, err
	}
	switch {
	case claimed:
	case record.Status == UploadDone:
		return s.Details.GetMedia(ctx, userSub, record.MediaID)
	case record.Status == UploadAborted:
		return Detail{}, domain.ErrNotFound
	default:
		return Detail{}, domain.ErrConflict
	}

	location, err := s.assemble(ctx, record, parts)
	mediaID := record.MediaID
	if err == nil {
		mediaID, err = s.finish(ctx, record, location)
	}
	if err != nil {
		s.release(ctx, id, err)
		return Detail{}, err
	}
	return s.Details.GetMedia(ctx, userSub, mediaID)
}

// release는 실패한 완료를 다시 시도할 수 있게 되돌린다. 받을 수 없는 파일이면 업로드를 끝낸다.
func (s *Uploads) release(ctx context.Context, id domain.ID, cause error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	_, err := s.change(ctx, id, func(current *UploadRecord) bool {
		if current.Status != UploadCompleting {
			return false
		}
		current.Status, current.Extra.CompletingAt = UploadOpen, nil
		switch {
		case errors.Is(cause, errRejected):
			current.Status, current.ExpiresAt = UploadAborted, s.now().Add(closedRetention)
		case errors.Is(cause, errLostParts):
			current.R2UploadID = nil
		}
		return true
	})
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		s.log().Warn("release failed upload completion", "upload_id", id.String(), "error", err)
	}
}

// assemble은 조각을 합치고 저장된 파일의 크기와 형식을 확인한다. 재생본이면 위치가 남아 있는지도 확인한다.
func (s *Uploads) assemble(ctx context.Context, record UploadRecord, given []ports.ObjectPart) (PlaybackLocation, error) {
	lost := false
	if record.PartSize != nil {
		err := s.merge(ctx, record, given)
		lost = errors.Is(err, ports.ErrNoSuchUpload) // 앞선 요청이 합친 뒤 저장하기 전에 멈췄을 수 있다.
		if err != nil && !lost {
			return "", err
		}
	}
	info, err := s.Storage.HeadObject(ctx, record.R2Key)
	if errors.Is(err, domain.ErrNotFound) || err == nil && info.ByteSize != record.ByteSize {
		if lost {
			return "", errLostParts
		}
		return "", uploadInvalid("파일이 아직 올라오지 않았거나 크기가 다름")
	}
	if err != nil {
		return "", err
	}
	head, err := s.Storage.GetObjectBytes(ctx, record.R2Key, &ports.ByteRange{End: min(record.ByteSize, mediafile.HeaderBytes) - 1})
	if err != nil {
		return "", err
	}
	if !mediafile.Matches(head, record.MIMEType) {
		return "", errRejected
	}
	if record.Role != RolePlayback {
		return "", nil
	}
	located, err := mediafile.HasLocation(ObjectReader{Context: ctx, Storage: s.Storage, Key: record.R2Key}, record.ByteSize)
	switch {
	case errors.Is(err, mediafile.ErrVideo):
		s.log().Warn("playback location could not be checked; excluded from sharing", "media_id", record.MediaID.String())
		return LocationUnknown, nil
	case err != nil:
		return "", err
	case located:
		s.log().Warn("playback contains location; excluded from sharing", "media_id", record.MediaID.String())
		return LocationPresent, nil
	}
	return LocationNone, nil
}

// merge는 저장소의 조각 목록을 기준으로 합친다. given은 기기가 알고 있는 값과 다른 파일이 섞였는지 확인할 때만 쓴다.
func (s *Uploads) merge(ctx context.Context, record UploadRecord, given []ports.ObjectPart) error {
	if record.R2UploadID == nil {
		return ports.ErrNoSuchUpload
	}
	parts, err := s.Storage.ListParts(ctx, record.R2Key, *record.R2UploadID)
	if err != nil {
		return err
	}
	if len(parts) != record.PartCount() {
		return uploadInvalid("올라온 조각 수")
	}
	total := int64(0)
	for i, part := range parts {
		if part.Number != i+1 || part.ByteSize != record.PartBytes(part.Number) {
			return uploadInvalid("조각의 크기")
		}
		total += part.ByteSize
	}
	if total != record.ByteSize {
		return uploadInvalid("조각의 합계 크기")
	}
	for _, part := range given {
		if part.Number < 1 || part.Number > len(parts) || strings.Trim(part.ETag, `"`) != strings.Trim(parts[part.Number-1].ETag, `"`) {
			return uploadInvalid("조각의 ETag")
		}
	}
	return s.Storage.CompleteMultipart(ctx, record.R2Key, *record.R2UploadID, parts)
}

// finish는 사진과 작업을 한 트랜잭션으로 저장하고 사진 번호를 반환한다.
func (s *Uploads) finish(ctx context.Context, claimed UploadRecord, location PlaybackLocation) (domain.ID, error) {
	mediaID, aborted := claimed.MediaID, false
	err := s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		record, err := s.locked(ctx, claimed.ID)
		if err != nil {
			return err
		}
		if record.Status == UploadDone { // 겹쳐 실행된 다른 요청이 먼저 저장했다.
			return nil
		}
		if record.Status != UploadCompleting {
			aborted = true
			return nil
		}
		record.Extra.CompletingAt, record.Extra.PlaybackLocation = nil, location
		var saved bool
		if record.Role == RoleOriginal {
			mediaID, saved, err = s.saveOriginal(ctx, record)
		} else {
			saved, err = true, s.saveVariant(ctx, record)
		}
		if err != nil {
			return err
		}
		if !saved { // 같은 파일이 이미 있어 이 파일은 쓰지 않는다.
			record.Status, record.ExpiresAt = UploadAborted, s.now().Add(closedRetention)
			return s.Store.SaveUpload(ctx, record)
		}
		record.Status = UploadDone
		if err := s.Store.SaveUpload(ctx, record); err != nil {
			return err
		}
		if err := s.enqueue(ctx, record.ID, func(cause domain.ID) kit.Job {
			return NewProcessJob(mediaID, cause, record.TripID, record.CreatedBy)
		}); err != nil {
			return err
		}
		if record.Role != RoleOriginal || mediafile.Format(record.MIMEType).Kind() != mediafile.Video {
			return nil
		}
		return s.enqueue(ctx, record.ID, func(cause domain.ID) kit.Job {
			return NewVerifyJob(mediaID, cause, record.TripID, record.CreatedBy)
		})
	})
	if errors.Is(err, domain.ErrAlreadyExists) {
		err = domain.ErrConflict
	}
	if err == nil && aborted {
		err = domain.ErrNotFound
	}
	return mediaID, err
}

// saveOriginal은 같은 여행에 같은 파일이 먼저 등록되었으면 그 사진의 번호와 false를 반환한다.
func (s *Uploads) saveOriginal(ctx context.Context, record UploadRecord) (domain.ID, bool, error) {
	item := newUploadItem(record, s.now())
	item.OriginalState = domain.OriginalStored
	current, err := s.Store.GetItem(ctx, record.MediaID)
	if err == nil {
		if current.R2OriginalKey != item.R2OriginalKey {
			if err := s.deleteLater(ctx, current.R2OriginalKey); err != nil {
				return record.MediaID, false, err
			}
		}
		return record.MediaID, true, s.Store.StoreOriginal(ctx, item)
	}
	if !errors.Is(err, domain.ErrNotFound) {
		return record.MediaID, false, err
	}
	created, err := s.Store.CreateItem(ctx, item)
	if err != nil || created {
		return record.MediaID, created, err
	}
	same, err := s.Store.FindSameItem(ctx, record.TripID, record.SHA256Hex)
	if err != nil {
		return record.MediaID, false, err
	}
	if same.DeletedAt != nil {
		err = s.restore(ctx, same)
	}
	return same.ID, false, err
}

func (s *Uploads) saveVariant(ctx context.Context, record UploadRecord) error {
	item, err := s.Store.GetItem(ctx, record.MediaID)
	if errors.Is(err, domain.ErrNotFound) {
		item, err = s.itemFromOriginal(ctx, record)
	}
	if err != nil {
		return err
	}
	if !acceptsRole(item.MediaType, record.Role) {
		return uploadInvalid("사진의 종류와 맞지 않는 파일")
	}
	kind, _ := record.Role.Variant()
	return s.Store.SaveVariant(ctx, item.ID, domain.MediaVariant{Kind: kind, R2Key: record.R2Key, MIMEType: record.MIMEType, ByteSize: record.ByteSize,
		WidthPx: record.Metadata.WidthPx, HeightPx: record.Metadata.HeightPx})
}

// itemFromOriginal은 재생본이 원본보다 먼저 올라온 동영상을 등록해 둔 원본 정보로 만든다.
func (s *Uploads) itemFromOriginal(ctx context.Context, record UploadRecord) (domain.MediaItem, error) {
	original, err := s.Store.FindUpload(ctx, record.MediaID, RoleOriginal)
	if errors.Is(err, domain.ErrNotFound) || err == nil && original.Status == UploadAborted {
		return domain.MediaItem{}, uploadInvalid("원본 정보가 없음")
	}
	if err != nil {
		return domain.MediaItem{}, err
	}
	item := newUploadItem(original, s.now())
	if item.MediaType != domain.MediaVideo {
		// 사진은 원본이 있어야 썸네일을 만들 수 있으므로 원본을 먼저 끝내야 한다.
		return item, uploadInvalid("사진의 원본이 없음")
	}
	item.OriginalState = domain.OriginalPending
	if original.Extra.OriginalSkipped {
		item.OriginalState = domain.OriginalSkipped
	}
	created, err := s.Store.CreateItem(ctx, item)
	if err == nil && !created {
		err = domain.ErrConflict // 원본을 다시 등록하면 existing_media_id를 받는다.
	}
	return item, err
}

func newUploadItem(original UploadRecord, now time.Time) domain.MediaItem {
	meta := original.Metadata
	item := domain.MediaItem{ID: original.MediaID, TripID: original.TripID, UploaderSub: original.CreatedBy, MediaType: domain.MediaPhoto,
		R2OriginalKey: original.R2Key, SHA256Hex: original.SHA256Hex, MIMEType: original.MIMEType, ByteSize: original.ByteSize,
		WidthPx: meta.WidthPx, HeightPx: meta.HeightPx, TakenAt: meta.TakenAt, TakenTZ: meta.TakenTZ, Geom: meta.Location,
		CameraMakeModel: meta.CameraMakeModel, OriginalName: meta.OriginalName, DurationMs: meta.DurationMs, IsMotionPhoto: meta.IsMotionPhoto,
		AIStatus: domain.AIPending, IsGroupPrimary: true, CreatedAt: now, Version: 1, ProcessingStatus: domain.ProcessingPending}
	if mediafile.Format(original.MIMEType).Kind() == mediafile.Video {
		item.MediaType = domain.MediaVideo
	}
	if meta.FaceScore != nil {
		score := float32(*meta.FaceScore)
		item.FaceScore = &score
	}
	if meta.TakenAt != nil && meta.TakenTZ != nil {
		if zone, ok := mediafile.Zone(*meta.TakenTZ); ok {
			day := domain.Date(meta.TakenAt.In(zone).Format(time.DateOnly))
			item.TakenOn = &day
		}
	}
	return item
}
