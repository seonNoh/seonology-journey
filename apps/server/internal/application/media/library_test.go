package media

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// libraryID는 마지막 바이트만 다른 번호이다.
func libraryID(n byte) domain.ID { return domain.ID{6: 0x70, 8: 0x80, 15: n} }

type markerStorage struct {
	body  string
	err   error
	reads int
}

func (s *markerStorage) PresignObject(_ context.Context, request ports.ObjectDownload) (ports.SignedURL, error) {
	return ports.SignedURL{URL: "https://r2.test/" + request.Key}, nil
}

func (s *markerStorage) GetObjectBytes(_ context.Context, key string, _ *ports.ByteRange) ([]byte, error) {
	s.reads++
	if key != BackupMarkerKey {
		return nil, domain.ErrValidation
	}
	return []byte(s.body), s.err
}

func TestBackedUpAt(t *testing.T) {
	started := time.Date(2027, 1, 1, 19, 30, 0, 0, time.UTC)
	before, after := started.Add(-time.Second), started.Add(time.Second)
	now := started.Add(time.Hour)
	storage := &markerStorage{body: "2027-01-02T04:30:00+09:00\n"}
	l := &Library{LibraryDeps: LibraryDeps{Storage: storage, Now: func() time.Time { return now }}}
	l.Log = slog.New(slog.DiscardHandler)
	check := func(name string, verified, want *time.Time) {
		t.Helper()
		got := l.backedUpAt(t.Context(), verified)
		if (got == nil) != (want == nil) || got != nil && !got.Equal(*want) {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
	check("대조하지 않은 원본", nil, nil)
	if storage.reads != 0 {
		t.Errorf("필요 없는 조회 %d회", storage.reads)
	}
	check("시작하기 전에 저장한 원본", &before, &started)
	check("시작한 시각에 저장한 원본", &started, nil)
	check("시작한 뒤에 저장한 원본", &after, nil)
	if storage.reads != 1 {
		t.Errorf("표식을 %d회 읽었다", storage.reads)
	}
	now = now.Add(backupMarkerTTL)
	storage.err = domain.ErrProviderUnavailable
	check("읽지 못하면 앞의 값", &before, &started)
	now = now.Add(backupMarkerRetry)
	storage.body, storage.err = "어제", nil
	check("잘못된 표식이면 앞의 값", &before, &started)
	now = now.Add(backupMarkerRetry)
	storage.err = domain.ErrNotFound
	check("표식이 없으면 비움", &before, nil)
	if storage.reads != 4 {
		t.Errorf("표식을 %d회 읽었다", storage.reads)
	}
}

func TestBackupMarkerFuture(t *testing.T) {
	now := time.Date(2027, 1, 2, 3, 0, 0, 0, time.UTC)
	verified := now.Add(-2 * time.Hour)
	storage := &markerStorage{}
	l := &Library{LibraryDeps: LibraryDeps{Storage: storage, Now: func() time.Time { return now }, Log: slog.New(slog.DiscardHandler)}}
	check := func(name string, want *time.Time, reads int) {
		t.Helper()
		got := l.backedUpAt(t.Context(), &verified)
		if (got == nil) != (want == nil) || got != nil && !got.Equal(*want) {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
		if storage.reads != reads {
			t.Errorf("%s: 표식을 %d회 읽었다, want %d", name, storage.reads, reads)
		}
	}
	mark := func(at time.Time) { storage.body = at.Format(time.RFC3339) }

	mark(now.Add(time.Second))
	check("1초 뒤의 시각", nil, 1)
	now = now.Add(backupMarkerRetry - time.Second)
	mark(now)
	check("다시 읽기 전", nil, 1)
	now = now.Add(time.Second)
	mark(now)
	started := now
	check("현재와 같은 시각", &started, 2)
	now = now.Add(backupMarkerTTL)
	mark(now.Add(24 * time.Hour))
	check("미래 시각이면 앞의 값", &started, 3)
	now = now.Add(backupMarkerRetry)
	started = now.Add(-time.Hour)
	mark(started)
	check("바로잡은 표식", &started, 4)
}

func TestMediaQueryValidation(t *testing.T) {
	day := func(value string) *domain.Date { date := domain.Date(value); return &date }
	kind := domain.MediaType("audio")
	for name, query := range map[string]ports.MediaListQuery{"종류": {MediaType: &kind}, "형식": {From: day("2027-1-1")},
		"순서": {From: day("2027-01-02"), To: day("2027-01-01")}} {
		if err := validateMediaQuery(query); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := validateMediaQuery(ports.MediaListQuery{From: day("2027-01-01"), To: day("2027-01-01")}); err != nil {
		t.Error(err)
	}
}

func TestBatchValidation(t *testing.T) {
	many := make([]VersionedID, MaxBatch+1)
	for i := range many {
		many[i] = VersionedID{ID: domain.ID{6: 0x70, 8: 0x80, 14: byte(i >> 8), 15: byte(i)}, Version: 1}
	}
	if err := (BatchInput{Action: BatchTrash, Items: many[:MaxBatch]}).validate(); err != nil {
		t.Errorf("%d장: %v", MaxBatch, err)
	}
	for name, in := range map[string]BatchInput{"501장": {Action: BatchTrash, Items: many}, "0장": {Action: BatchTrash},
		"모르는 처리": {Action: "burn", Items: many[:1]}, "같은 사진": {Action: BatchTrash, Items: []VersionedID{many[0], many[0]}}} {
		if err := in.validate(); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

type searchStore struct {
	LibraryStore
	items []domain.MediaItem
}

func (s searchStore) MediaByID(context.Context, []domain.ID, bool) ([]domain.MediaItem, error) {
	return s.items, nil
}

func (searchStore) MediaVariants(context.Context, []domain.ID) (map[domain.ID][]domain.MediaVariant, error) {
	return nil, nil
}

type fixedSearch []SearchHit

func (s fixedSearch) Search(context.Context, string, ports.MediaListQuery) (ports.Page[SearchHit], error) {
	next := "다음"
	return ports.Page[SearchHit]{Items: s, NextCursor: &next}, nil
}

func TestSearchKeepsOrder(t *testing.T) {
	query, ms := "눈 덮인 강", 20_000
	l := &Library{LibraryDeps: LibraryDeps{Storage: &markerStorage{},
		Store: searchStore{items: []domain.MediaItem{{ID: libraryID(1)}, {ID: libraryID(3)}}}}}
	if _, err := l.ListMedia(t.Context(), "a", ports.MediaListQuery{Query: &query}); !errors.Is(err, domain.ErrProviderUnavailable) {
		t.Errorf("검색이 없을 때 %v", err)
	}
	l.Search = fixedSearch{{MediaID: libraryID(3), MatchMs: &ms}, {MediaID: libraryID(2)}, {MediaID: libraryID(1)}}
	page, err := l.ListMedia(t.Context(), "a", ports.MediaListQuery{Query: &query})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 2 || page.Items[0].Value.ID != libraryID(3) || page.Items[1].Value.ID != libraryID(1) ||
		page.Items[0].MatchMs == nil || *page.Items[0].MatchMs != ms || page.Items[1].MatchMs != nil || *page.NextCursor != "다음" {
		t.Errorf("결과 %+v", page)
	}
}

func TestClusterQueryValidation(t *testing.T) {
	world := ClusterQuery{West: -180, South: -85, East: 180, North: 85}
	if err := world.validate(); err != nil {
		t.Error(err)
	}
	for name, change := range map[string]func(*ClusterQuery){"뒤집힌 경도": func(q *ClusterQuery) { q.West, q.East = 10, 5 },
		"뒤집힌 위도": func(q *ClusterQuery) { q.South, q.North = 10, 5 }, "범위 밖": func(q *ClusterQuery) { q.East = 181 },
		"배율": func(q *ClusterQuery) { q.Zoom = maxMapZoom + 1 }} {
		query := world
		change(&query)
		if err := query.validate(); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func idsOf(photos []CleanupPhoto) []domain.ID {
	ids := make([]domain.ID, len(photos))
	for i, photo := range photos {
		ids[i] = photo.ID
	}
	return ids
}

func sameIDs(got []domain.ID, want ...byte) bool {
	return slices.EqualFunc(got, want, func(id domain.ID, n byte) bool { return id == libraryID(n) })
}
