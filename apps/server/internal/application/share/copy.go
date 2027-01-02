package share

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	mediafile "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/media"
)

const (
	// CopyJob은 위치를 뺀 공유용 JPEG을 만든다.
	CopyJob = media.ShareCopyJob
	// CopyTimeout은 작업의 제한 시간이다. 파드에서 한 번에 하나만 실행한다.
	CopyTimeout = 100 * time.Second
)

func (s *Service) JobHandlers() map[string]func(context.Context, domain.OutboxJob) error {
	return map[string]func(context.Context, domain.OutboxJob) error{CopyJob: s.runCopy}
}

func (s *Service) enqueueCopies(ctx context.Context, link Link, targets []CopyTarget) error {
	if len(targets) == 0 {
		return nil
	}
	jobs := make([]kit.Job, len(targets))
	for i, target := range targets {
		jobs[i] = media.NewShareCopyJob(target.MediaID, link.ID, target.TripID, link.CreatedBy)
	}
	return s.Repo.EnqueueCopies(ctx, jobs)
}

// runCopy는 원본에서 위치를 뺀 JPEG을 만든다. 저장소와 변환기는 트랜잭션 밖에서 부른다.
func (s *Service) runCopy(ctx context.Context, job domain.OutboxJob) error {
	var id domain.ID
	if err := json.Unmarshal(job.Payload, &id); err != nil || !id.Valid() {
		return fmt.Errorf("%w: 작업 내용", domain.ErrValidation)
	}
	source, err := s.Repo.CopySource(ctx, id)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	path, err := s.download(ctx, source)
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(path) }()
	image, err := s.Converter.ShareCopy(ctx, path, mediafile.Format(source.MIMEType))
	if err != nil {
		return err
	}
	if image.MIMEType != string(mediafile.JPEG) {
		return fmt.Errorf("공유용 사본의 형식: %s", image.MIMEType)
	}
	key := media.VariantKey(id, domain.VariantShare, mediafile.JPEG)
	if err := s.Storage.PutObject(ctx, key, image.MIMEType, bytes.NewReader(image.Data)); err != nil {
		return err
	}
	err = s.Repo.SaveCopy(ctx, id, domain.MediaVariant{Kind: domain.VariantShare, R2Key: key, MIMEType: image.MIMEType,
		ByteSize: int64(len(image.Data)), WidthPx: &image.WidthPx, HeightPx: &image.HeightPx})
	if errors.Is(err, domain.ErrNotFound) { // 만드는 동안 사진이 완전히 지워졌다. 정리 작업은 이 파일을 모른다.
		return s.Storage.DeleteObject(ctx, key)
	}
	return err
}

// download는 원본을 임시 파일로 받는다. 부른 쪽이 파일을 지운다.
func (s *Service) download(ctx context.Context, source Source) (path string, err error) {
	if source.ByteSize < 1 || source.ByteSize > mediafile.MaxPhotoBytes {
		return "", fmt.Errorf("%w: 원본 크기", domain.ErrValidation)
	}
	object, err := s.Storage.OpenObject(ctx, source.Key, nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = object.Close() }()
	file, err := os.CreateTemp("", "journey-share-*")
	if err != nil {
		return "", err
	}
	defer func() {
		err = errors.Join(err, file.Close())
		if err != nil {
			_ = os.Remove(file.Name())
			path = ""
		}
	}()
	n, err := io.Copy(file, io.LimitReader(object, source.ByteSize+1))
	if err == nil && n != source.ByteSize {
		err = fmt.Errorf("%w: 원본 크기", domain.ErrValidation)
	}
	return file.Name(), err
}
