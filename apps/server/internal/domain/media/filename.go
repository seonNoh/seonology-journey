package media

import (
	"path"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// maxNameBytes는 번호를 붙여도 파일 시스템의 한도 255바이트를 넘지 않는 길이이다.
const maxNameBytes = 200

// Zone은 media_items.taken_tz를 읽는다. 값은 Asia/Tokyo 같은 지역 이름이고, 4단계까지 저장한 행은 +09:00 형식이다.
func Zone(name string) (*time.Location, bool) {
	if at, err := time.Parse("-07:00", name); err == nil {
		_, offset := at.Zone()
		return time.FixedZone(name, offset), true
	}
	if name == "" || name == "Local" { // LoadLocation은 두 값을 오류 없이 받는다.
		return nil, false
	}
	location, err := time.LoadLocation(name)
	return location, err == nil
}

// DownloadName은 내려받는 원본의 이름 「YYYYMMDD_HHMMSS_원래이름」이다. 시각은 zone의 시각으로 적는다.
// 원래 이름이 없으면 photo나 video를 쓰고, 확장자가 없으면 형식의 확장자를 붙인다.
func DownloadName(original string, takenAt time.Time, zone *time.Location, format Format) string {
	name := cleanName(original)
	extension := extensionOf(name)
	stem := strings.TrimSuffix(name, extension)
	if stem == "" {
		stem = string(format.Kind())
	}
	if extension == "" && format.Extension() != "" {
		extension = "." + format.Extension()
	}
	prefix := takenAt.In(zone).Format("20060102_150405_")
	return prefix + cutBytes(stem, maxNameBytes-len(prefix)-len(extension)) + extension
}

// extensionOf는 점을 포함한 확장자이다. 「사진 1.5배」처럼 점이 이름의 일부이면 빈 문자열이다.
func extensionOf(name string) string {
	extension := path.Ext(name)
	letters := 0
	for _, r := range strings.TrimPrefix(extension, ".") {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z':
			letters++
		case r < '0' || r > '9':
			return ""
		}
	}
	if letters == 0 || len(extension) > 6 {
		return ""
	}
	return extension
}

// cleanName은 경로 구분자, 윈도우에서 쓸 수 없는 글자, 제어 문자, 글자 방향을 바꾸는 문자를 없앤다.
func cleanName(name string) string {
	name = strings.Map(func(r rune) rune {
		switch {
		case r == utf8.RuneError, unicode.IsControl(r), unicode.Is(unicode.Cf, r), strings.ContainsRune(`/\:*?"<>|`, r):
			return -1
		}
		return r
	}, name)
	return strings.Trim(name, " .")
}

func cutBytes(text string, limit int) string {
	for len(text) > limit {
		_, size := utf8.DecodeLastRuneInString(text)
		text = text[:len(text)-size]
	}
	return text
}

// Names는 zip 하나에 넣은 이름이다. 대소문자만 다른 이름도 같은 이름으로 본다.
type Names map[string]bool

// Unique는 이미 쓴 이름이면 확장자 앞에 _2부터 번호를 붙인다.
func (n Names) Unique(name string) string {
	extension := extensionOf(name)
	stem, unique := strings.TrimSuffix(name, extension), name
	for i := 2; n[strings.ToLower(unique)]; i++ {
		unique = stem + "_" + strconv.Itoa(i) + extension
	}
	n[strings.ToLower(unique)] = true
	return unique
}
