package media

import (
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	mediafile "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/media"
)

func uploadTestID(t *testing.T, last string) domain.ID {
	t.Helper()
	id, err := domain.ParseID("01941f29-7c00-7000-8000-00000000000" + last)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestUploadInput(t *testing.T) {
	types := map[string]bool{"application/pdf": true, "image/tiff": true}
	for _, mime := range []string{"image/jpeg", "image/png", "image/webp", "image/heic", "image/heif", "image/avif", "video/mp4", "video/quicktime"} {
		types[mime] = true
	}
	s := &Uploads{MIMETypes: types, VideoLimit: mediafile.MaxVideoBytes}
	base := UploadInput{ID: uploadTestID(t, "1"), MediaID: uploadTestID(t, "2"), Role: RoleOriginal, MIMEType: "image/heic", ByteSize: 1, SHA256Hex: strings.Repeat("a", 64)}
	value := func(v float64) *float64 { return &v }
	text := func(v string) *string { return &v }
	number := func(v int) *int { return &v }
	for name, tc := range map[string]struct {
		edit func(*UploadInput)
		ok   bool
	}{
		"사진":              {func(*UploadInput) {}, true},
		"사진 200MiB":       {func(in *UploadInput) { in.ByteSize = 200 << 20 }, true},
		"사진 200MiB 초과":    {func(in *UploadInput) { in.ByteSize = 200<<20 + 1 }, false},
		"동영상 4GiB":        {func(in *UploadInput) { in.MIMEType, in.ByteSize = "video/mp4", 4<<30 }, true},
		"동영상 4GiB 초과":     {func(in *UploadInput) { in.MIMEType, in.ByteSize = "video/mp4", 4<<30+1 }, false},
		"빈 파일":            {func(in *UploadInput) { in.ByteSize = 0 }, false},
		"PDF":             {func(in *UploadInput) { in.MIMEType = "application/pdf" }, false},
		"모르는 사진 형식":       {func(in *UploadInput) { in.MIMEType = "image/tiff" }, false},
		"설정에 없는 형식":       {func(in *UploadInput) { in.MIMEType = "video/webm" }, false},
		"SHA-256 대문자":     {func(in *UploadInput) { in.SHA256Hex = strings.Repeat("A", 64) }, false},
		"SHA-256 길이":      {func(in *UploadInput) { in.SHA256Hex = "aa" }, false},
		"번호 없음":           {func(in *UploadInput) { in.MediaID = domain.ID{} }, false},
		"모르는 종류":          {func(in *UploadInput) { in.Role = "sm" }, false},
		"사진을 재생본으로":       {func(in *UploadInput) { in.Role = RolePlayback }, false},
		"MOV를 재생본으로":      {func(in *UploadInput) { in.Role, in.MIMEType = RolePlayback, "video/quicktime" }, false},
		"재생본":             {func(in *UploadInput) { in.Role, in.MIMEType = RolePlayback, "video/mp4" }, true},
		"HEIC 포스터":        {func(in *UploadInput) { in.Role = RolePoster }, false},
		"WebP 포스터":        {func(in *UploadInput) { in.Role, in.MIMEType = RolePoster, "image/webp" }, true},
		"사진의 원본 생략":       {func(in *UploadInput) { in.OriginalSkipped = true }, false},
		"동영상의 원본 생략":      {func(in *UploadInput) { in.OriginalSkipped, in.MIMEType = true, "video/mp4" }, true},
		"재생본의 원본 생략":      {func(in *UploadInput) { in.OriginalSkipped, in.Role, in.MIMEType = true, RolePlayback, "video/mp4" }, false},
		"얼굴 점수":           {func(in *UploadInput) { in.Metadata.FaceScore = value(1) }, true},
		"얼굴 점수 초과":        {func(in *UploadInput) { in.Metadata.FaceScore = value(1.01) }, false},
		"얼굴 점수 NaN":       {func(in *UploadInput) { in.Metadata.FaceScore = value(math.NaN()) }, false},
		"좌표 범위":           {func(in *UploadInput) { in.Metadata.Location = &domain.Point{Lat: 91} }, false},
		"이름의 NUL":         {func(in *UploadInput) { in.Metadata.OriginalName = text("a\x00b") }, false},
		"너비 0":            {func(in *UploadInput) { in.Metadata.WidthPx = number(0) }, false},
		"음수 길이":           {func(in *UploadInput) { in.Metadata.DurationMs = number(-1) }, false},
		"모르는 시간대도 받는다":    {func(in *UploadInput) { in.Metadata.TakenTZ = text("GMT+09:00") }, true},
		"IANA 시간대":        {func(in *UploadInput) { in.Metadata.TakenTZ = text("Asia/Tokyo") }, true},
		"SHA-256 16진수 아님": {func(in *UploadInput) { in.SHA256Hex = strings.Repeat("z", 64) }, false},
	} {
		in := base
		tc.edit(&in)
		err := s.checkInput(&in)
		if (err == nil) != tc.ok || err != nil && !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
		if strings.Contains(name, "시간대") && (in.Metadata.TakenTZ != nil) != strings.HasPrefix(name, "IANA") {
			t.Errorf("%s: 시간대 %v", name, in.Metadata.TakenTZ)
		}
	}
	small := &Uploads{MIMETypes: types, VideoLimit: 10}
	in := base
	in.MIMEType, in.ByteSize = "video/mp4", 11
	if err := small.checkInput(&in); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("설정한 상한을 넘은 동영상: %v", err)
	}
}

// 날짜는 촬영지의 시간대로 정한다.
func TestUploadItem(t *testing.T) {
	at, zone, score := time.Date(2026, 12, 31, 15, 30, 0, 0, time.UTC), "Asia/Tokyo", 0.5
	record := (&Uploads{}).newRecord("user", UploadInput{ID: uploadTestID(t, "1"), MediaID: uploadTestID(t, "2"), Role: RoleOriginal, MIMEType: "video/quicktime",
		ByteSize: 20 << 20, Metadata: UploadMetadata{TakenAt: &at, TakenTZ: &zone, FaceScore: &score}}, at)
	if record.Status != UploadOpen || record.PartCount() != 3 || record.PartBytes(3) != 4<<20 || !strings.HasSuffix(record.R2Key, "/original.mov") {
		t.Errorf("업로드 %+v", record)
	}
	item := newUploadItem(record, at)
	if item.MediaType != domain.MediaVideo || *item.TakenOn != "2027-01-01" || *item.FaceScore != 0.5 || item.ProcessingStatus != domain.ProcessingPending {
		t.Errorf("사진 %+v", item)
	}
}
