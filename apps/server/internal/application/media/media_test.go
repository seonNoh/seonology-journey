package media

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	mediafile "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

func ptr[T any](value T) *T { return &value }

func newID(t *testing.T) domain.ID {
	t.Helper()
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatal(err)
	}
	return domain.ID(id)
}

func TestUploadParts(t *testing.T) {
	for _, test := range []struct {
		name  string
		size  int64
		part  *int
		count int
		last  int64
	}{
		{"한 번에 보내는 파일", 5, nil, 1, 5},
		{"나누어떨어지는 크기", 3 * PartSize, ptr(PartSize), 3, PartSize},
		{"마지막 조각이 작은 크기", 2*PartSize + 1, ptr(PartSize), 3, 1},
		{"동영상의 최대 크기", mediafile.MaxVideoBytes, ptr(PartSize), 512, PartSize},
	} {
		upload := Upload{ByteSize: test.size, PartSize: test.part}
		if got := upload.PartCount(); got != test.count {
			t.Errorf("%s: 조각 %d개, want %d", test.name, got, test.count)
		}
		if got := upload.PartBytes(test.count); got != test.last {
			t.Errorf("%s: 마지막 조각 %d, want %d", test.name, got, test.last)
		}
		var sum int64
		for number := range test.count + 2 {
			sum += upload.PartBytes(number)
		}
		if sum != test.size {
			t.Errorf("%s: 조각의 합 %d, want %d", test.name, sum, test.size)
		}
	}
}

func TestKeys(t *testing.T) {
	// 2026-12-31T23:59:59.999Z와 2027-01-01T00:00:00Z에 만든 번호이다.
	for millis, year := range map[int64]string{1798761599999: "2026", 1798761600000: "2027"} {
		var raw uuid.UUID
		for i := range 6 {
			raw[i] = byte(millis >> (40 - 8*i))
		}
		raw[6], raw[8] = 0x70, 0x80
		id := domain.ID(raw)
		if !id.Valid() {
			t.Fatal("시험 번호가 UUIDv7이 아니다")
		}
		folder := "media/" + year + "/" + id.String() + "/"
		for got, want := range map[string]string{
			OriginalKey(id, mediafile.HEIC):                       folder + "original.heic",
			OriginalKey(id, mediafile.QuickTime):                  folder + "original.mov",
			VariantKey(id, domain.VariantSmall, mediafile.WebP):   folder + "sm.webp",
			VariantKey(id, domain.VariantPlayback, mediafile.MP4): folder + "playback.mp4",
			VariantKey(id, domain.VariantShare, mediafile.JPEG):   folder + "share.jpg",
		} {
			if got != want {
				t.Errorf("키 %s, want %s", got, want)
			}
		}
	}
}

func TestJobs(t *testing.T) {
	media, upload, trip := newID(t), newID(t), newID(t)
	job := NewProcessJob(media, upload, &trip, "sub-a")
	payload, err := json.Marshal(job.Payload)
	if err != nil {
		t.Fatal(err)
	}
	// 실패 목록은 to_jsonb(media_items.id) = payload로 여행을 찾는다.
	if string(payload) != `"`+media.String()+`"` || *job.TripID != trip || *job.OwnerSub != "sub-a" {
		t.Errorf("작업 내용이 다르다: %s", payload)
	}
	if job.DedupKey == NewProcessJob(media, newID(t), &trip, "sub-a").DedupKey {
		t.Error("다시 올린 원본의 작업이 등록되지 않는다")
	}
	if job.DedupKey == NewVerifyJob(media, upload, &trip, "sub-a").DedupKey {
		t.Error("종류가 다른 작업의 키가 같다")
	}
}

func TestGroupJobCoalesces(t *testing.T) {
	trip := newID(t)
	taken := time.Date(2027, 1, 1, 8, 30, 0, 0, time.FixedZone("", 9*60*60)) // UTC로는 전날
	now := time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)
	job := NewGroupJob(&trip, taken, now)
	if got := job.Payload.(GroupPayload); got.Day != "2026-12-31" || *got.TripID != trip {
		t.Errorf("내용이 다르다: %+v", got)
	}
	if same := NewGroupJob(&trip, taken.Add(time.Hour/4), now.Add(54*time.Second)); same.DedupKey != job.DedupKey {
		t.Error("같은 1분의 작업이 합쳐지지 않는다")
	}
	if !job.RunAt.Equal(time.Date(2027, 1, 2, 3, 5, 30, 0, time.UTC)) {
		t.Errorf("실행 시각 %s", job.RunAt)
	}
	for name, other := range map[string]string{
		"다음 1분": NewGroupJob(&trip, taken, now.Add(55*time.Second)).DedupKey,
		"다른 날짜": NewGroupJob(&trip, taken.Add(time.Hour), now).DedupKey,
		"여행 없음": NewGroupJob(nil, taken, now).DedupKey,
	} {
		if other == job.DedupKey {
			t.Errorf("%s: 키가 같다", name)
		}
	}
}

type signer struct {
	requests []ports.ObjectDownload
	fail     bool
}

func (s *signer) PresignObject(_ context.Context, request ports.ObjectDownload) (ports.SignedURL, error) {
	if s.fail {
		return ports.SignedURL{}, domain.ErrProviderUnavailable
	}
	s.requests = append(s.requests, request)
	return ports.SignedURL{URL: "https://storage.invalid/" + request.Key}, nil
}

func TestSign(t *testing.T) {
	taken := time.Date(2026, 12, 31, 15, 4, 5, 0, time.UTC)
	item := domain.MediaItem{ID: newID(t), Version: 3, R2OriginalKey: "original", R2ThumbSMKey: ptr("old-sm"), R2ThumbLGKey: ptr("old-lg"),
		MIMEType: "image/heic", OriginalName: ptr("IMG_1.HEIC"), TakenAt: &taken, TakenTZ: ptr("+09:00"), OriginalState: domain.OriginalStored}
	variants := []domain.MediaVariant{{Kind: domain.VariantSmall, R2Key: "new-sm"}, {Kind: domain.VariantShare, R2Key: "share-copy"},
		{Kind: domain.VariantPlayback, R2Key: "playback"}}

	storage := new(signer)
	view, err := Sign(t.Context(), storage, item, variants)
	if err != nil {
		t.Fatal(err)
	}
	if view.Version != 3 || *view.OriginalURL != "https://storage.invalid/original" || *view.ThumbSMURL != "https://storage.invalid/new-sm" ||
		*view.ThumbLGURL != "https://storage.invalid/old-lg" || len(view.Variants) != 2 {
		t.Errorf("주소가 다르다: %+v", view)
	}
	for _, request := range storage.requests {
		original := request.Key == "original"
		switch {
		case request.Key == "share-copy":
			t.Error("공유용 사본의 주소를 만들었다")
		case original && (request.TTL != OriginalURLTTL || request.Stable || request.FileName != "20270101_000405_IMG_1.HEIC"):
			t.Errorf("원본 주소의 조건이 다르다: %+v", request)
		case !original && (request.TTL != VariantURLTTL || !request.Stable || request.FileName != ""):
			t.Errorf("파생 파일 주소의 조건이 다르다: %+v", request)
		}
	}

	for _, state := range []domain.OriginalState{domain.OriginalPending, domain.OriginalSkipped} {
		item.OriginalState = state
		if view, err := Sign(t.Context(), new(signer), item, nil); err != nil || view.OriginalURL != nil || view.ThumbSMURL == nil || view.Variants == nil {
			t.Errorf("%s: 없는 원본의 주소를 만들었다: %+v %v", state, view, err)
		}
	}
	item.OriginalState = ""
	if view, err := Sign(t.Context(), new(signer), item, nil); err != nil || view.OriginalURL == nil {
		t.Errorf("상태를 읽지 않은 조회에서 원본 주소가 빠졌다: %v", err)
	}
	if _, err := Sign(t.Context(), &signer{fail: true}, item, variants); !errors.Is(err, domain.ErrProviderUnavailable) {
		t.Errorf("저장소 오류가 사라졌다: %v", err)
	}
}

func TestFileNameWithoutCaptureTime(t *testing.T) {
	item := domain.MediaItem{CreatedAt: time.Date(2027, 1, 1, 15, 0, 0, 0, time.UTC), MIMEType: "video/mp4", TakenTZ: ptr("없는 시간대")}
	if got := FileName(item); !strings.HasPrefix(got, "20270102_000000") || !strings.HasSuffix(got, ".mp4") {
		t.Errorf("이름 %q", got)
	}
}

func TestBurstPhoto(t *testing.T) {
	if _, ok := BurstPhoto(domain.MediaItem{}); ok {
		t.Error("촬영 시각이 없는 사진을 묶었다")
	}
	taken := time.Now()
	item := domain.MediaItem{ID: newID(t), TakenAt: &taken, Geom: &domain.Point{Lat: 1, Lng: 2}, AIScore: ptr(float32(0.5)), IsFavorite: true,
		PrimaryLocked: true, Embedding: new(domain.Embedding)}
	photo, ok := BurstPhoto(item)
	if !ok || photo.ID != item.ID.String() || photo.Location.Lng != 2 || *photo.AIScore != 0.5 || photo.Sharpness != nil || photo.FaceScore != nil ||
		!photo.Favorite || !photo.Locked || len(photo.Embedding) != len(domain.Embedding{}) {
		t.Errorf("바꾼 값이 다르다: %+v", photo)
	}
}

type object struct {
	ports.StoragePort
	data []byte
}

func (o object) GetObjectBytes(_ context.Context, _ string, requested *ports.ByteRange) ([]byte, error) {
	if requested.Start >= int64(len(o.data)) {
		return nil, domain.ErrValidation
	}
	return o.data[requested.Start:min(requested.End+1, int64(len(o.data)))], nil
}

func TestObjectReader(t *testing.T) {
	reader := ObjectReader{Context: t.Context(), Storage: object{data: []byte("0123456789")}, Key: "original"}
	p := make([]byte, 4)
	if n, err := reader.ReadAt(p, 2); n != 4 || err != nil || string(p) != "2345" {
		t.Errorf("ReadAt = %d %v %q", n, err, p)
	}
	if n, err := reader.ReadAt(p, 8); n != 2 || !errors.Is(err, io.EOF) || string(p[:n]) != "89" {
		t.Errorf("끝에서 ReadAt = %d %v %q", n, err, p[:n])
	}
	if n, err := reader.ReadAt(nil, 20); n != 0 || err != nil {
		t.Errorf("빈 읽기 = %d %v", n, err)
	}
	if _, err := reader.ReadAt(p, 20); err == nil {
		t.Error("범위 밖의 오류가 사라졌다")
	}
}
