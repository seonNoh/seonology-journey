// Package media는 사진과 동영상의 형식 판정, 동영상 정보, 비슷한 사진 비교, 연속 사진 묶음, 내려받는 파일 이름을 계산한다.
//
// DB와 저장소를 모르며 표준 라이브러리만 쓴다.
package media

import (
	"bytes"
	"encoding/binary"
	"errors"
	"slices"
)

// Format은 파일 앞부분으로 판정한 형식이며 값은 MIME과 같다.
type Format string

const (
	JPEG      Format = "image/jpeg"
	PNG       Format = "image/png"
	WebP      Format = "image/webp"
	HEIC      Format = "image/heic"
	HEIF      Format = "image/heif"
	AVIF      Format = "image/avif"
	MP4       Format = "video/mp4"
	QuickTime Format = "video/quicktime"
	WebM      Format = "video/webm"
)

// Kind는 media_items.media_type의 값이다.
type Kind string

const (
	Photo Kind = "photo"
	Video Kind = "video"
)

const (
	// HeaderBytes는 형식을 판정할 때 읽을 앞부분의 크기이다.
	HeaderBytes = 4096
	// MaxPhotoBytes와 MaxVideoBytes는 업로드할 수 있는 원본의 최대 크기이다.
	MaxPhotoBytes = 200 << 20
	MaxVideoBytes = 4 << 30
	// MaxPhotoPixels를 넘는 사진은 변환하지 않는다.
	MaxPhotoPixels = 64_000_000
)

var (
	ErrFormat   = errors.New("지원하지 않는 파일 형식")
	ErrTooLarge = errors.New("파일이 너무 큼")
)

var formats = map[Format]struct {
	kind      Kind
	extension string
}{
	JPEG: {Photo, "jpg"}, PNG: {Photo, "png"}, WebP: {Photo, "webp"}, HEIC: {Photo, "heic"}, HEIF: {Photo, "heif"}, AVIF: {Photo, "avif"},
	MP4: {Video, "mp4"}, QuickTime: {Video, "mov"}, WebM: {Video, "webm"},
}

// Kind는 지원하지 않는 형식이면 빈 문자열이다.
func (f Format) Kind() Kind { return formats[f].kind }

// Extension은 점을 뺀 확장자이다.
func (f Format) Extension() string { return formats[f].extension }

// CheckSize는 형식을 지원하는지와 원본의 크기를 확인한다. videoLimit은 서버 설정의 동영상 상한이며 사진에도 함께 적용한다.
func CheckSize(f Format, size, videoLimit int64) error {
	limit := min(videoLimit, MaxVideoBytes)
	switch f.Kind() {
	case Photo:
		limit = min(limit, MaxPhotoBytes)
	case Video:
	default:
		return ErrFormat
	}
	if size < 1 || size > limit {
		return ErrTooLarge
	}
	return nil
}

var (
	avifBrands = []string{"avif", "avis"}
	heicBrands = []string{"heic", "heix", "heim", "heis", "hevc", "hevx", "hevm", "hevs"}
	heifBrands = []string{"mif1", "msf1", "mif2"}
	mp4Brands  = []string{"isom", "iso2", "iso3", "iso4", "iso5", "iso6", "iso7", "iso8", "iso9", "mp41", "mp42", "avc1", "hvc1", "dash", "M4V ", "MSNV", "3gp4", "3gp5", "3gp6", "3gp7"}
)

const quickTimeBrand = "qt  "

// Detect는 파일 앞부분의 형식 표시로 형식을 판정한다. 모르는 형식이면 빈 문자열이다.
func Detect(head []byte) Format {
	switch {
	case bytes.HasPrefix(head, []byte("\xff\xd8\xff")):
		return JPEG
	case bytes.HasPrefix(head, []byte("\x89PNG\r\n\x1a\n")):
		return PNG
	case len(head) >= 12 && string(head[:4]) == "RIFF" && string(head[8:12]) == "WEBP":
		return WebP
	case bytes.HasPrefix(head, []byte("\x1a\x45\xdf\xa3")) && bytes.Contains(head[:min(len(head), 64)], []byte("webm")):
		return WebM
	}
	brands := fileBrands(head)
	has := func(candidates ...string) bool {
		return slices.ContainsFunc(brands, func(brand string) bool { return slices.Contains(candidates, brand) })
	}
	switch {
	case len(brands) == 0:
		return ""
	case has(avifBrands...): // mif1이 함께 있으므로 HEIF보다 먼저 확인한다.
		return AVIF
	case has(heicBrands...):
		return HEIC
	case has(heifBrands...):
		return HEIF
	case brands[0] == quickTimeBrand:
		return QuickTime
	case has(mp4Brands...):
		return MP4
	case has(quickTimeBrand):
		return QuickTime
	}
	return ""
}

// Matches는 파일 앞부분이 요청에 적힌 MIME과 맞는지 확인한다.
// 기기마다 HEIC와 HEIF를 섞어 적고, MP4 상표와 QuickTime 상표를 함께 가진 파일이 있으므로 이 두 경우는 같은 형식으로 본다.
func Matches(head []byte, mime string) bool {
	declared, detected := Format(mime), Detect(head)
	switch {
	case detected == "":
		return false
	case declared == detected:
		return true
	case declared == HEIC || declared == HEIF:
		return detected == HEIC || detected == HEIF
	case declared == QuickTime:
		return detected == MP4 && slices.Contains(fileBrands(head), quickTimeBrand)
	}
	return false
}

// fileBrands는 ftyp 상자의 상표이다. 첫 값이 대표 상표이다.
func fileBrands(head []byte) []string {
	if len(head) < 16 || string(head[4:8]) != "ftyp" {
		return nil
	}
	size := binary.BigEndian.Uint32(head)
	if size < 16 || size%4 != 0 {
		return nil
	}
	brands := []string{string(head[8:12])}
	for offset := 16; offset+4 <= min(int(size), len(head)); offset += 4 {
		brands = append(brands, string(head[offset:offset+4]))
	}
	return brands
}
