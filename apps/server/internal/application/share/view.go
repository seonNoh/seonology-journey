package share

import (
	"context"
	"encoding/hex"
	"sync"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	mediafile "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const (
	// maxChecks는 한 요청에서 동시에 확인하는 동영상 수이다.
	maxChecks = 8
	// checkTTL은 같은 재생본을 다시 읽지 않는 시간이다.
	checkTTL        = time.Hour
	maxCheckEntries = 10_000
)

func (s *Service) View(ctx context.Context, token string, page ports.PageRequest) (PublicShare, error) {
	hash, ok := HashToken(token)
	if !ok {
		return PublicShare{}, domain.ErrNotFound
	}
	link, err := s.Repo.FindLink(ctx, hash, s.now())
	if err != nil {
		return PublicShare{}, err
	}
	assets, err := s.Repo.ListAssets(ctx, link, page)
	if err != nil {
		return PublicShare{}, err
	}
	result := PublicShare{Kind: link.Kind, Title: link.Title, Items: []PublicItem{}, NextCursor: assets.NextCursor}
	safe := s.withoutLocation(ctx, assets.Items)
	var missing []CopyTarget
	for i, asset := range assets.Items {
		if !safe[i] {
			continue
		}
		item, err := s.publicItem(ctx, link, asset)
		if err != nil {
			return PublicShare{}, err
		}
		result.Items = append(result.Items, item)
		if link.AllowOriginal && asset.Kind == domain.MediaPhoto && asset.CopyKey == nil {
			missing = append(missing, CopyTarget{MediaID: asset.ID, TripID: asset.TripID})
		}
	}
	// 링크를 만든 뒤에 추가한 사진의 사본을 만든다. 같은 키의 작업은 한 번만 등록되며, 실패해도 화면은 보여 준다.
	if err := s.enqueueCopies(ctx, link, missing); err != nil {
		s.Log.WarnContext(ctx, "share copy enqueue failed", "error", err)
	}
	if page.Cursor != nil {
		return result, nil
	}
	if link.IncludePlan && link.TripID != nil {
		if result.Days, err = s.Repo.ListDays(ctx, *link.TripID); err != nil {
			return PublicShare{}, err
		}
	}
	return result, s.Repo.CountView(ctx, link.ID)
}

func (s *Service) publicItem(ctx context.Context, link Link, asset Asset) (PublicItem, error) {
	item := PublicItem{ID: asset.ID, Kind: asset.Kind, WidthPx: asset.WidthPx, HeightPx: asset.HeightPx, TakenOn: asset.TakenOn}
	view := asset.LargeKey
	if asset.Playback != nil {
		view = asset.Playback.Key
	}
	var err error
	if item.ThumbURL, err = s.sign(ctx, asset.SmallKey, ""); err != nil {
		return item, err
	}
	if item.ViewURL, err = s.sign(ctx, view, ""); err != nil {
		return item, err
	}
	if link.AllowOriginal && asset.Kind == domain.MediaPhoto && asset.CopyKey != nil {
		// 원래 파일 이름과 촬영 시각 대신 사진 번호의 뒷자리로 구분한다.
		url, err := s.sign(ctx, *asset.CopyKey, "photo_"+hex.EncodeToString(asset.ID[10:])+".jpg")
		if err != nil {
			return item, err
		}
		item.OriginalURL = &url
	}
	return item, nil
}

func (s *Service) sign(ctx context.Context, key, fileName string) (string, error) {
	signed, err := s.Storage.PresignObject(ctx, ports.ObjectDownload{Key: key, TTL: URLTTL, FileName: fileName})
	return signed.URL, err
}

// withoutLocation은 보여 줘도 되는 항목을 표시한다. 재생본에 위치가 남았거나 확인하지 못한 동영상은 false이다.
func (s *Service) withoutLocation(ctx context.Context, assets []Asset) []bool {
	safe := make([]bool, len(assets))
	slots := make(chan struct{}, maxChecks)
	var group sync.WaitGroup
	for i, asset := range assets {
		switch {
		case asset.Kind == domain.MediaPhoto:
			safe[i] = true
		case asset.Kind == domain.MediaVideo && asset.Playback != nil:
			group.Go(func() {
				slots <- struct{}{}
				defer func() { <-slots }()
				safe[i] = s.playbackSafe(ctx, *asset.Playback)
			})
		}
	}
	group.Wait()
	return safe
}

func (s *Service) playbackSafe(ctx context.Context, playback Playback) bool {
	playback.CreatedAt = playback.CreatedAt.UTC()
	now := s.Now()
	if located, ok := s.checks.get(playback, now); ok {
		return !located
	}
	located, err := mediafile.HasLocation(media.ObjectReader{Context: ctx, Storage: s.Storage, Key: playback.Key}, playback.ByteSize)
	if err != nil {
		s.Log.WarnContext(ctx, "shared playback check failed", "error", err)
		return false
	}
	s.checks.put(playback, located, now)
	return !located
}

// locationChecks는 재생본을 확인한 결과이다. 파일을 다시 올리면 크기나 등록 시각이 달라져 새로 확인한다.
type locationChecks struct {
	mu      sync.Mutex
	entries map[Playback]locationCheck
}

type locationCheck struct {
	located bool
	at      time.Time
}

func (c *locationChecks) get(playback Playback, now time.Time) (located, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	check, ok := c.entries[playback]
	return check.located, ok && now.Sub(check.at) < checkTTL
}

func (c *locationChecks) put(playback Playback, located bool, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil || len(c.entries) >= maxCheckEntries {
		c.entries = make(map[Playback]locationCheck)
	}
	c.entries[playback] = locationCheck{located, now}
}
