package media

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// verify는 동영상의 원본을 끝까지 읽어 SHA-256을 대조한다. 메모리와 디스크에 저장하지 않는다.
func (p *Processor) verify(ctx context.Context, job domain.OutboxJob) error {
	source, err := p.source(ctx, job)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	item := source.Item
	if item.MediaType != domain.MediaVideo || item.OriginalState != domain.OriginalStored {
		return nil // 사진은 media.process가 대조한다.
	}
	size, sum, err := p.digest(ctx, item.R2OriginalKey, item.ByteSize)
	if err == nil && (size != item.ByteSize || sum != item.SHA256Hex) {
		err = errMismatch
	}
	if err != nil {
		return p.failure(ctx, job, item, err)
	}
	return nil
}

func (p *Processor) digest(ctx context.Context, key string, limit int64) (int64, string, error) {
	body, err := p.Storage.OpenObject(ctx, key, nil)
	if p.observe(err) != nil {
		return 0, "", err
	}
	defer func() { _ = body.Close() }()
	hash := sha256.New()
	size, err := io.Copy(hash, io.LimitReader(body, limit+1))
	return size, hex.EncodeToString(hash.Sum(nil)), err
}
