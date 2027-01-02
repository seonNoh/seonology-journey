package share

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	mediafile "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

var testNow = time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)

func newID(t *testing.T) domain.ID {
	t.Helper()
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatal(err)
	}
	return domain.ID(id)
}

type noTx struct{}

func (noTx) WithinTx(ctx context.Context, run func(context.Context) error) error { return run(ctx) }

type fakeRepo struct {
	Repository
	link    Link
	assets  []Asset
	targets []CopyTarget
	jobs    []kit.Job
	source  Source
	saved   *domain.MediaVariant
	saveErr error
	views   int
}

func (r *fakeRepo) CreateLink(_ context.Context, link Link, _ []byte) error {
	r.link = link
	return nil
}

func (r *fakeRepo) FindLink(context.Context, []byte, time.Time) (Link, error) { return r.link, nil }
func (r *fakeRepo) CountView(context.Context, domain.ID) error                { r.views++; return nil }

func (r *fakeRepo) ListAssets(context.Context, Link, ports.PageRequest) (ports.Page[Asset], error) {
	return ports.Page[Asset]{Items: r.assets}, nil
}

func (r *fakeRepo) ListCopyTargets(context.Context, Link) ([]CopyTarget, error) {
	return r.targets, nil
}

func (r *fakeRepo) EnqueueCopies(_ context.Context, jobs []kit.Job) error {
	r.jobs = append(r.jobs, jobs...)
	return nil
}

func (r *fakeRepo) CopySource(context.Context, domain.ID) (Source, error) { return r.source, nil }

func (r *fakeRepo) SaveCopy(_ context.Context, _ domain.ID, copied domain.MediaVariant) error {
	r.saved = &copied
	return r.saveErr
}

type fakeStorage struct {
	ports.MediaStoragePort
	objects map[string][]byte
	signed  []ports.ObjectDownload
	reads   atomic.Int32
}

func (s *fakeStorage) PresignObject(_ context.Context, request ports.ObjectDownload) (ports.SignedURL, error) {
	s.signed = append(s.signed, request)
	return ports.SignedURL{URL: "https://s.example/" + request.Key}, nil
}

func (s *fakeStorage) GetObjectBytes(_ context.Context, key string, part *ports.ByteRange) ([]byte, error) {
	s.reads.Add(1)
	data, ok := s.objects[key]
	if !ok {
		return nil, domain.ErrNotFound
	}
	return data[min(part.Start, int64(len(data))):min(part.End+1, int64(len(data)))], nil
}

func (s *fakeStorage) OpenObject(_ context.Context, key string, _ *ports.ByteRange) (ports.ObjectStream, error) {
	data, ok := s.objects[key]
	if !ok {
		return ports.ObjectStream{}, domain.ErrNotFound
	}
	return ports.ObjectStream{ReadCloser: io.NopCloser(bytes.NewReader(data))}, nil
}

func (s *fakeStorage) PutObject(_ context.Context, key, _ string, body io.Reader) (err error) {
	s.objects[key], err = io.ReadAll(body)
	return err
}

func (s *fakeStorage) DeleteObject(_ context.Context, key string) error {
	delete(s.objects, key)
	return nil
}

type fakeConverter struct {
	media.Converter
	path string
}

func (c *fakeConverter) ShareCopy(_ context.Context, path string, _ mediafile.Format) (media.Image, error) {
	c.path = path
	data, err := os.ReadFile(path)
	return media.Image{Data: append([]byte("copy of "), data...), MIMEType: "image/jpeg", WidthPx: 4, HeightPx: 3}, err
}

func testService(t *testing.T, repo *fakeRepo, storage *fakeStorage) (*Service, *fakeConverter) {
	t.Helper()
	converter := new(fakeConverter)
	service, err := NewService(Deps{Tx: noTx{}, Repo: repo, Storage: storage, Converter: converter, ShareBaseURL: "https://journey.example/s/",
		APIBaseURL: "https://api.example/", Log: slog.New(slog.DiscardHandler), Now: func() time.Time { return testNow }})
	if err != nil {
		t.Fatal(err)
	}
	return service, converter
}

func TestCreateLink(t *testing.T) {
	trip, album := newID(t), newID(t)
	days := func(n int) *int { return &n }
	repo := &fakeRepo{targets: []CopyTarget{{MediaID: newID(t), TripID: &trip}}}
	service, _ := testService(t, repo, nil)
	link, err := service.CreateLink(t.Context(), "seon", LinkInput{ID: newID(t), Kind: KindTrip, TripID: &trip, Title: " 겨울 ", IncludePlan: true})
	if err != nil || link.Title != "겨울" || !link.IncludePlan || !link.ExpiresAt.Equal(testNow.AddDate(0, 0, 14)) || len(repo.jobs) != 0 {
		t.Fatalf("%+v %v", link, err)
	}
	token, ok := strings.CutPrefix(*link.URL, "https://journey.example/s/")
	if _, valid := HashToken(token); !ok || !valid {
		t.Error("주소에 올바른 토큰이 없다")
	}
	link, err = service.CreateLink(t.Context(), "seon", LinkInput{ID: newID(t), Kind: KindAlbum, AlbumID: &album, Title: "앨범", IncludePlan: true,
		AllowOriginal: true, ExpiresInDays: days(90)})
	if err != nil || link.IncludePlan || !link.ExpiresAt.Equal(testNow.AddDate(0, 0, 90)) {
		t.Fatalf("%+v %v", link, err)
	}
	if want := "share.copy:" + repo.targets[0].MediaID.String() + ":" + link.ID.String(); len(repo.jobs) != 1 || repo.jobs[0].DedupKey != want {
		t.Errorf("작업 %+v", repo.jobs)
	}
	for name, in := range map[string]LinkInput{
		"기간 0일":  {ID: newID(t), Kind: KindTrip, TripID: &trip, Title: "a", ExpiresInDays: days(0)},
		"기간 91일": {ID: newID(t), Kind: KindTrip, TripID: &trip, Title: "a", ExpiresInDays: days(91)},
		"제목 없음":  {ID: newID(t), Kind: KindTrip, TripID: &trip, Title: " "},
		"대상 없음":  {ID: newID(t), Kind: KindTrip, Title: "a"},
		"대상 둘":   {ID: newID(t), Kind: KindTrip, TripID: &trip, AlbumID: &album, Title: "a"},
		"다른 대상":  {ID: newID(t), Kind: KindAlbum, TripID: &trip, Title: "a"},
		"다른 종류":  {ID: newID(t), Kind: "day", TripID: &trip, Title: "a"},
	} {
		if _, err := service.CreateLink(t.Context(), "seon", in); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func testVideo(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("../../domain/media/testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestViewSkipsLocatedPlayback(t *testing.T) {
	plain, located := testVideo(t, "plain.mp4"), testVideo(t, "located.mp4")
	video := func(key string, size int) Asset {
		return Asset{ID: newID(t), Kind: domain.MediaVideo, SmallKey: key + "/sm", LargeKey: key + "/lg", Playback: &Playback{Key: key, ByteSize: int64(size), CreatedAt: testNow}}
	}
	photo := Asset{ID: newID(t), Kind: domain.MediaPhoto, SmallKey: "p/sm", LargeKey: "p/lg"}
	ready := Asset{ID: newID(t), Kind: domain.MediaPhoto, SmallKey: "r/sm", LargeKey: "r/lg", CopyKey: new(string)}
	*ready.CopyKey = "r/share"
	repo := &fakeRepo{link: Link{ID: newID(t), Kind: KindTrip, AllowOriginal: true}, assets: []Asset{video("plain", len(plain)), video("located", len(located)),
		video("missing", 100), {ID: newID(t), Kind: domain.MediaVideo}, photo, ready}}
	storage := &fakeStorage{objects: map[string][]byte{"plain": plain, "located": located}}
	service, _ := testService(t, repo, storage)
	token, _ := NewToken()
	value, err := service.View(t.Context(), token, ports.PageRequest{})
	if err != nil || len(value.Items) != 3 || value.Items[0].ViewURL != "https://s.example/plain" || value.Items[1].ViewURL != "https://s.example/p/lg" {
		t.Fatalf("%+v %v", value, err)
	}
	if value.Items[0].OriginalURL != nil || value.Items[1].OriginalURL != nil || value.Items[2].OriginalURL == nil {
		t.Error("사본이 준비된 사진에만 원본 주소가 있어야 한다")
	}
	for _, request := range storage.signed {
		if request.TTL != 15*time.Minute || request.Stable {
			t.Errorf("주소의 조건 %+v", request)
		}
	}
	if len(repo.jobs) != 1 || repo.jobs[0].Payload != photo.ID || repo.views != 1 {
		t.Errorf("작업 %+v, 조회 수 %d", repo.jobs, repo.views)
	}
	reads, cursor := storage.reads.Load(), "next"
	repo.assets = repo.assets[:2]
	if _, err := service.View(t.Context(), token, ports.PageRequest{Cursor: &cursor}); err != nil || storage.reads.Load() != reads || repo.views != 1 {
		t.Errorf("다시 읽음 %d, 조회 수 %d, %v", storage.reads.Load()-reads, repo.views, err)
	}
	if _, err := service.View(t.Context(), "short", ports.PageRequest{}); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("잘못된 토큰: %v", err)
	}
}

func TestShareCopyJob(t *testing.T) {
	id := newID(t)
	repo := &fakeRepo{source: Source{Key: "original", MIMEType: "image/heic", ByteSize: 3}}
	storage := &fakeStorage{objects: map[string][]byte{"original": []byte("abc")}}
	service, converter := testService(t, repo, storage)
	run := service.JobHandlers()["share.copy"]
	job := domain.OutboxJob{Payload: []byte(`"` + id.String() + `"`)}
	if err := run(t.Context(), job); err != nil {
		t.Fatal(err)
	}
	key := media.VariantKey(id, domain.VariantShare, mediafile.JPEG)
	if string(storage.objects[key]) != "copy of abc" || repo.saved.R2Key != key || repo.saved.ByteSize != 11 || !strings.HasSuffix(key, id.String()+"/share.jpg") {
		t.Errorf("사본 %s %+v", key, repo.saved)
	}
	if _, err := os.Stat(converter.path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("임시 파일이 남음: %v", err)
	}
	repo.saveErr = domain.ErrNotFound
	if err := run(t.Context(), job); err != nil || storage.objects[key] != nil {
		t.Errorf("지워진 사진의 사본이 남음: %v", err)
	}
	repo.source.ByteSize = 2
	if err := run(t.Context(), job); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("크기가 다른 원본: %v", err)
	}
}

func TestSplitArchives(t *testing.T) {
	name := "a.jpg"
	item := func(size int64, state domain.OriginalState) domain.MediaItem {
		return domain.MediaItem{ID: newID(t), R2OriginalKey: "k", ByteSize: size, MIMEType: "image/jpeg", OriginalName: &name, TakenAt: &testNow, OriginalState: state}
	}
	const gb = 1 << 30
	items := []domain.MediaItem{item(gb, "stored"), item(gb, "stored"), item(1, "stored"), item(3*gb, "stored"), item(1, "pending"), item(1, "skipped"), item(5, "stored")}
	archives, skipped := splitArchives(Originals{Title: "겨울/여행", Items: items}, testNow, MaxArchiveBytes)
	var sizes []int64
	seen := make(map[string]bool)
	for _, archive := range archives {
		sizes = append(sizes, archive.byteSize())
		for _, entry := range archive.Entries {
			if seen[entry.Name] || !strings.HasPrefix(entry.Name, "20270102_120405_a") {
				t.Errorf("이름 %q", entry.Name)
			}
			seen[entry.Name] = true
		}
	}
	if len(sizes) != 4 || sizes[0] != 2*gb || sizes[1] != 1 || sizes[2] != 3*gb || sizes[3] != 5 || skipped != 2 {
		t.Errorf("크기 %v, 제외 %d", sizes, skipped)
	}
	if archives[0].FileName != "20270102_120405_겨울여행_1.zip" {
		t.Errorf("zip 이름 %q", archives[0].FileName)
	}
}

func TestWriteArchiveFailures(t *testing.T) {
	service, _ := testService(t, new(fakeRepo), &fakeStorage{objects: map[string][]byte{"a": []byte("abc")}})
	var output bytes.Buffer
	if err := service.WriteArchive(t.Context(), &output, Archive{Entries: []ArchiveEntry{{Key: "none", Name: "a"}}}); !errors.Is(err, domain.ErrProviderUnavailable) ||
		errors.Is(err, domain.ErrNotFound) || output.Len() != 0 {
		t.Errorf("없는 원본: %v, %d바이트", err, output.Len())
	}
	if err := service.WriteArchive(t.Context(), &output, Archive{Entries: []ArchiveEntry{{Key: "a", Name: "a", ByteSize: 4}}}); !errors.Is(err, domain.ErrProviderUnavailable) {
		t.Errorf("크기가 다른 원본: %v", err)
	}
}
