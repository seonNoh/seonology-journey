package media

import (
	"errors"
	"testing"
)

func ftyp(brands ...string) []byte {
	body := brands[0] + "\x00\x00\x00\x00"
	for _, brand := range brands[1:] {
		body += brand
	}
	return box("ftyp", []byte(body))
}

func TestDetect(t *testing.T) {
	for name, tc := range map[string]struct {
		head []byte
		want Format
	}{
		"jpeg":             {[]byte("\xff\xd8\xff\xe1rest"), JPEG},
		"png":              {[]byte("\x89PNG\r\n\x1a\nrest"), PNG},
		"webp":             {[]byte("RIFF\x10\x00\x00\x00WEBPVP8 "), WebP},
		"wav":              {[]byte("RIFF\x10\x00\x00\x00WAVEfmt "), ""},
		"iPhone heic":      {ftyp("heic", "mif1", "MiHE", "heic"), HEIC},
		"galaxy heic":      {ftyp("mif1", "mif1", "heic"), HEIC},
		"heif":             {ftyp("mif1", "mif1"), HEIF},
		"avif before mif1": {ftyp("mif1", "mif1", "avif", "miaf"), AVIF},
		"avif":             {ftyp("avif", "avif", "mif1", "miaf"), AVIF},
		"android mp4":      {ftyp("mp42", "isom", "mp42"), MP4},
		"isom only":        {ftyp("isom", "isom", "iso2"), MP4},
		"mov":              {ftyp("qt  ", "qt  "), QuickTime},
		"mov with isom":    {ftyp("qt  ", "isom", "qt  "), QuickTime},
		"webm":             {[]byte("\x1a\x45\xdf\xa3\x9f\x42\x86\x81\x01\x42\x82\x84webm"), WebM},
		"matroska":         {[]byte("\x1a\x45\xdf\xa3\x9f\x42\x86\x81\x01\x42\x82\x88matroska"), ""},
		"unknown brand":    {ftyp("crx ", "crx "), ""},
		"truncated ftyp":   {ftyp("isom", "isom")[:12], ""},
		"html":             {[]byte("<html><body></body></html>"), ""},
		"pdf":              {[]byte("%PDF-1.7"), ""},
		"empty":            {nil, ""},
	} {
		if got := Detect(tc.head); got != tc.want {
			t.Errorf("%s: %q, 기대 %q", name, got, tc.want)
		}
	}
}

func TestMatches(t *testing.T) {
	heic, mp4, mov := ftyp("heic", "mif1", "heic"), ftyp("isom", "isom"), ftyp("qt  ", "qt  ")
	for name, tc := range map[string]struct {
		head []byte
		mime string
		want bool
	}{
		"same":                 {heic, "image/heic", true},
		"heic declared heif":   {heic, "image/heif", true},
		"heif declared heic":   {ftyp("mif1", "mif1"), "image/heic", true},
		"avif declared heic":   {ftyp("mif1", "mif1", "avif"), "image/heic", false},
		"jpeg declared png":    {[]byte("\xff\xd8\xff\xe0"), "image/png", false},
		"html declared jpeg":   {[]byte("<html></html>"), "image/jpeg", false},
		"mov declared mp4":     {mov, "video/mp4", false},
		"mp4 declared mov":     {mp4, "video/quicktime", false},
		"both brands as mov":   {ftyp("mp42", "isom", "qt  "), "video/quicktime", true},
		"unknown declaration":  {heic, "application/pdf", false},
		"unknown and declared": {[]byte("x"), "", false},
	} {
		if got := Matches(tc.head, tc.mime); got != tc.want {
			t.Errorf("%s: %t", name, got)
		}
	}
}

func TestCheckSize(t *testing.T) {
	const limit = 4 << 30
	for name, tc := range map[string]struct {
		format Format
		size   int64
		limit  int64
		want   error
	}{
		"photo limit":      {HEIC, 200 << 20, limit, nil},
		"photo over":       {HEIC, 200<<20 + 1, limit, ErrTooLarge},
		"video limit":      {MP4, 4 << 30, limit, nil},
		"video over":       {QuickTime, 4<<30 + 1, limit * 2, ErrTooLarge},
		"configured limit": {MP4, 101, 100, ErrTooLarge},
		"photo configured": {JPEG, 101, 100, ErrTooLarge},
		"empty":            {JPEG, 0, limit, ErrTooLarge},
		"unsupported":      {"application/pdf", 1, limit, ErrFormat},
	} {
		if err := CheckSize(tc.format, tc.size, tc.limit); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if HEIC.Kind() != Photo || MP4.Kind() != Video || Format("text/html").Kind() != "" || QuickTime.Extension() != "mov" {
		t.Error("종류와 확장자")
	}
}
