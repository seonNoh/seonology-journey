package media

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// Library는 갤러리와 앨범이다.
type Library struct {
	LibraryDeps
	backup backupMarker
}

var (
	_ LibraryUseCases = (*Library)(nil)
	_ AlbumUseCases   = (*Library)(nil)
)

type LibraryDeps struct {
	Tx      ports.TxManager
	Jobs    kit.JobQueue
	Store   LibraryStore
	Storage LibraryStorage
	// Search가 nil이면 검색어가 있는 목록만 domain.ErrProviderUnavailable이다.
	Search Searcher
	// Now와 Log는 비울 수 있다.
	Now func() time.Time
	Log *slog.Logger
}

// LibraryStorage는 조회 주소와 백업 표식을 읽는 저장소이다. ports.MediaStoragePort가 구현한다.
type LibraryStorage interface {
	Signer
	GetObjectBytes(ctx context.Context, key string, byteRange *ports.ByteRange) ([]byte, error)
}

// LibraryStore는 갤러리와 앨범의 저장소이다.
type LibraryStore interface {
	MediaReader
	BatchStore
	AlbumStore
	ClusterReader
	CleanupReader
}

// MediaReader의 조회는 여행이 휴지통에 있는 사진을 뺀다. GetMedia만 모두 읽는다.
type MediaReader interface {
	ListMedia(ctx context.Context, query ports.MediaListQuery) (ports.Page[domain.MediaItem], error)
	// MediaByID는 휴지통에 없는 사진을 순서 없이 반환한다. deleted가 true이면 휴지통의 사진만 반환한다.
	MediaByID(ctx context.Context, ids []domain.ID, deleted bool) ([]domain.MediaItem, error)
	ListDates(ctx context.Context, query ports.MediaListQuery) ([]DateCount, error)
	// GetMedia는 userSub가 볼 수 있는 거래만 TransactionIDs에 넣는다.
	GetMedia(ctx context.Context, userSub string, id domain.ID) (MediaRecord, error)
	MediaVariants(ctx context.Context, ids []domain.ID) (map[domain.ID][]domain.MediaVariant, error)
}

// MediaRecord는 저장된 사진의 상세이다.
type MediaRecord struct {
	domain.MediaItem
	TransactionIDs []domain.ID
	BurstIDs       []domain.ID
	ScenesMs       []int
	// OriginalVerifiedBefore는 원본의 저장과 SHA-256 대조가 이 시각보다 늦지 않다는 뜻이다. 끝나지 않았으면 nil이다.
	OriginalVerifiedBefore *time.Time
}

func NewLibrary(deps LibraryDeps) (*Library, error) {
	if deps.Tx == nil || deps.Jobs == nil || deps.Store == nil || deps.Storage == nil {
		return nil, errors.New("media library requires a transaction manager, job queue, store and storage")
	}
	if deps.Now == nil {
		deps.Now = time.Now
	}
	if deps.Log == nil {
		deps.Log = slog.Default()
	}
	return &Library{LibraryDeps: deps}, nil
}

func validateMediaQuery(query ports.MediaListQuery) error {
	switch {
	case query.MediaType != nil && !query.MediaType.Valid():
		return fmt.Errorf("%w: 사진 종류", domain.ErrValidation)
	case query.Scene != nil && !query.Scene.Valid():
		return fmt.Errorf("%w: 장면", domain.ErrValidation)
	}
	return validateDays(query.From, query.To)
}

func validateDays(from, to *domain.Date) error {
	if from != nil && !from.Valid() || to != nil && !to.Valid() || from != nil && to != nil && *from > *to {
		return fmt.Errorf("%w: 날짜 범위", domain.ErrValidation)
	}
	return nil
}

func (l *Library) ListMedia(ctx context.Context, userSub string, query ports.MediaListQuery) (ports.Page[ports.MediaView], error) {
	var result ports.Page[ports.MediaView]
	if err := validateMediaQuery(query); err != nil {
		return result, err
	}
	if query.Query != nil && strings.TrimSpace(*query.Query) != "" {
		return l.searchMedia(ctx, userSub, query)
	}
	page, err := l.Store.ListMedia(ctx, query)
	if err != nil {
		return result, err
	}
	result.NextCursor = page.NextCursor
	result.Items, err = l.views(ctx, page.Items)
	return result, err
}

func (l *Library) searchMedia(ctx context.Context, userSub string, query ports.MediaListQuery) (ports.Page[ports.MediaView], error) {
	var result ports.Page[ports.MediaView]
	if l.Search == nil {
		return result, domain.ErrProviderUnavailable
	}
	hits, err := l.Search.Search(ctx, userSub, query)
	if err != nil {
		return result, err
	}
	ids := make([]domain.ID, len(hits.Items))
	matches := make(map[domain.ID]*int, len(hits.Items))
	for i, hit := range hits.Items {
		ids[i], matches[hit.MediaID] = hit.MediaID, hit.MatchMs
	}
	// 검색한 뒤에 지운 사진은 결과에서 빠진다.
	items, err := l.Store.MediaByID(ctx, ids, query.Deleted != nil && *query.Deleted)
	if err != nil {
		return result, err
	}
	result.NextCursor = hits.NextCursor
	if result.Items, err = l.views(ctx, inOrder(ids, items)); err != nil {
		return result, err
	}
	for i := range result.Items {
		result.Items[i].MatchMs = matches[result.Items[i].Value.ID]
	}
	return result, nil
}

// inOrder는 items를 ids의 순서로 놓는다. 없는 사진은 건너뛴다.
func inOrder(ids []domain.ID, items []domain.MediaItem) []domain.MediaItem {
	found := make(map[domain.ID]domain.MediaItem, len(items))
	for _, item := range items {
		found[item.ID] = item
	}
	ordered := make([]domain.MediaItem, 0, len(items))
	for _, id := range ids {
		if item, ok := found[id]; ok {
			ordered = append(ordered, item)
		}
	}
	return ordered
}

// views는 사진에 조회 주소를 붙인다.
func (l *Library) views(ctx context.Context, items []domain.MediaItem) ([]ports.MediaView, error) {
	ids := make([]domain.ID, len(items))
	for i, item := range items {
		ids[i] = item.ID
	}
	variants, err := l.Store.MediaVariants(ctx, ids)
	if err != nil {
		return nil, err
	}
	views := make([]ports.MediaView, 0, len(items))
	for _, item := range items {
		view, err := Sign(ctx, l.Storage, item, variants[item.ID])
		if err != nil {
			return nil, err
		}
		views = append(views, view)
	}
	return views, nil
}

// thumbURL은 썸네일이 아직 없으면 nil이다.
func (l *Library) thumbURL(ctx context.Context, key *string) (*string, error) {
	if key == nil {
		return nil, nil
	}
	signed, err := l.Storage.PresignObject(ctx, ports.ObjectDownload{Key: *key, TTL: VariantURLTTL, Stable: true})
	if err != nil {
		return nil, err
	}
	return &signed.URL, nil
}

func (l *Library) ListDates(ctx context.Context, _ string, query ports.MediaListQuery) ([]DateCount, error) {
	if err := validateMediaQuery(query); err != nil {
		return nil, err
	}
	return l.Store.ListDates(ctx, query)
}

func (l *Library) GetMedia(ctx context.Context, userSub string, id domain.ID) (Detail, error) {
	record, err := l.Store.GetMedia(ctx, userSub, id)
	if err != nil {
		return Detail{}, err
	}
	views, err := l.views(ctx, []domain.MediaItem{record.MediaItem})
	if err != nil {
		return Detail{}, err
	}
	return Detail{MediaView: views[0], TransactionIDs: record.TransactionIDs, BurstIDs: record.BurstIDs,
		ScenesMs: record.ScenesMs, BackedUpAt: l.backedUpAt(ctx, record.OriginalVerifiedBefore)}, nil
}
