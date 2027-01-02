package media

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"
)

// ErrVideo는 MP4나 MOV의 구조를 읽지 못한 경우이다.
var ErrVideo = errors.New("동영상 정보를 읽을 수 없음")

const (
	// maxMovieBytes는 메모리에 올리는 moov의 최대 크기이다. 4GiB 동영상의 moov도 보통 수 MiB이다.
	maxMovieBytes = 64 << 20
	// maxMetadataBytes는 위치를 찾으려고 읽는 최상위 메타데이터 상자의 최대 크기이다.
	maxMetadataBytes = 8 << 20
	// maxTopBoxes를 넘게 나뉜 파일은 상자마다 구간 읽기가 필요하므로 끝까지 읽지 않는다.
	maxTopBoxes = 512
)

// Point는 WGS 84 좌표이다.
type Point struct {
	Lat, Lng float64
}

// Codec은 영상 트랙의 압축 방식이다. 아래에 없는 방식은 파일에 적힌 네 글자이다.
type Codec string

const (
	H264 Codec = "h264"
	HEVC Codec = "hevc"
	AV1  Codec = "av1"
	VP9  Codec = "vp9"
)

// VideoInfo는 MP4와 MOV의 moov에서 읽은 정보이다. 없는 값은 비어 있다.
type VideoInfo struct {
	Duration time.Duration
	// Width와 Height는 회전을 적용한 화면의 크기이다.
	Width, Height int
	Codec         Codec
	// TakenAt의 시간대는 파일에 시차가 적혀 있을 때만 믿을 수 있다. HasOffset이 false이면 UTC이다.
	TakenAt   *time.Time
	HasOffset bool
	Location  *Point
}

// Playable은 변환하지 않아도 브라우저에서 재생할 수 있는 파일인지 확인한다.
func (v VideoInfo) Playable(format Format) bool { return format == MP4 && v.Codec == H264 }

// ReadVideo는 상자의 위치를 따라가며 moov만 읽는다. r에는 저장소의 구간 읽기를 넣을 수 있고, 읽기 오류는 그대로 반환한다.
func ReadVideo(r io.ReaderAt, size int64) (VideoInfo, error) {
	var info VideoInfo
	found := false
	err := topBoxes(r, size, func(kind string, offset, length int64) (bool, error) {
		if kind != "moov" {
			return true, nil
		}
		movie, err := readBox(r, offset, length, maxMovieBytes)
		if err != nil {
			return false, err
		}
		found = true
		info, err = parseMovie(movie)
		return false, err
	})
	if err == nil && !found {
		err = fmt.Errorf("%w: moov 없음", ErrVideo)
	}
	return info, err
}

// HasLocation은 동영상에 촬영 위치가 남아 있는지 확인한다. 좌표를 해석하지 못해도 위치 상자가 있으면 true이다.
// 오류가 나면 위치가 없다고 확인하지 못한 것이므로, 공개할 파일이면 위치가 있는 것으로 처리한다.
func HasLocation(r io.ReaderAt, size int64) (bool, error) {
	found, movie := false, false
	err := topBoxes(r, size, func(kind string, offset, length int64) (bool, error) {
		var limit int64
		switch kind {
		case "moov":
			movie, limit = true, maxMovieBytes
		case "uuid", "meta", "udta": // XMP는 최상위 uuid 상자에도 들어간다.
			limit = maxMetadataBytes
		default:
			return true, nil
		}
		data, err := readBox(r, offset, length, limit)
		if err != nil {
			return false, err
		}
		found = hasLocationText(data) || kind == "moov" && movieHasLocation(data) || kind == "udta" && userDataHasLocation(data)
		return !found, nil
	})
	if err == nil && !found && !movie {
		err = fmt.Errorf("%w: moov 없음", ErrVideo)
	}
	return found, err
}

// topBoxes는 최상위 상자를 차례로 알린다. visit이 false를 반환하면 멈춘다. offset과 length는 상자 머리를 뺀 내용의 구간이다.
func topBoxes(r io.ReaderAt, size int64, visit func(kind string, offset, length int64) (bool, error)) error {
	offset := int64(0)
	for count := 0; offset+8 <= size; count++ {
		if count == maxTopBoxes {
			return fmt.Errorf("%w: 상자가 너무 많음", ErrVideo)
		}
		head, err := readBox(r, offset, min(16, size-offset), 16)
		if err != nil {
			return err
		}
		start, length, ok := boxSize(head, size-offset)
		if !ok {
			return fmt.Errorf("%w: 상자 크기", ErrVideo)
		}
		next, err := visit(string(head[4:8]), offset+start, length-start)
		if err != nil || !next {
			return err
		}
		offset += length
	}
	return nil
}

// boxSize는 머리의 크기와 머리를 포함한 상자의 크기이다. 크기가 remaining을 넘으면 false이다.
func boxSize(head []byte, remaining int64) (start, length int64, ok bool) {
	if len(head) < 8 {
		return 0, 0, false
	}
	start, length = 8, int64(binary.BigEndian.Uint32(head))
	switch length {
	case 0: // 파일이나 바깥 상자의 끝까지이다.
		length = remaining
	case 1:
		if len(head) < 16 {
			return 0, 0, false
		}
		large := binary.BigEndian.Uint64(head[8:])
		if large > math.MaxInt64 {
			return 0, 0, false
		}
		start, length = 16, int64(large)
	}
	return start, length, length >= start && length <= remaining
}

func readBox(r io.ReaderAt, offset, length, limit int64) ([]byte, error) {
	if length > limit {
		return nil, fmt.Errorf("%w: 상자가 너무 큼", ErrVideo)
	}
	data := make([]byte, length)
	if n, err := r.ReadAt(data, offset); n < len(data) {
		if err == nil || errors.Is(err, io.EOF) {
			err = fmt.Errorf("%w: 파일이 잘림", ErrVideo)
		}
		return nil, err
	}
	return data, nil
}

// children은 상자 안의 상자를 차례로 알린다. 남은 바이트가 상자가 아니면 멈춘다. udta의 끝에는 0이 네 개 붙기도 한다.
func children(data []byte, visit func(kind string, body []byte)) {
	for len(data) >= 8 {
		start, length, ok := boxSize(data, int64(len(data)))
		if !ok {
			return
		}
		visit(string(data[4:8]), data[start:length])
		data = data[length:]
	}
}

// child는 처음 나오는 kind 상자의 내용이다. 없으면 nil이다.
func child(data []byte, path ...string) []byte {
	for _, kind := range path {
		var found []byte
		children(data, func(name string, body []byte) {
			if found == nil && name == kind {
				found = body
			}
		})
		if data = found; data == nil {
			return nil
		}
	}
	return data
}

const (
	locationBox = "\xa9xyz"
	threeGPPBox = "loci"
	locationKey = "com.apple.quicktime.location.ISO6709"
	creationKey = "com.apple.quicktime.creationdate"
)

func parseMovie(movie []byte) (VideoInfo, error) {
	var info VideoInfo
	header := child(movie, "mvhd")
	created, timescale, duration, ok := timing(header)
	if !ok || timescale == 0 {
		return info, fmt.Errorf("%w: mvhd", ErrVideo)
	}
	if duration == 0 { // 조각으로 나눈 파일은 길이를 mehd에 적는다.
		duration = fragmentDuration(child(movie, "mvex", "mehd"))
	}
	if seconds := float64(duration) / float64(timescale); seconds < float64(math.MaxInt32)/1000 {
		info.Duration = time.Duration(math.Round(seconds*1000)) * time.Millisecond
	}
	info.TakenAt = created

	children(movie, func(kind string, track []byte) {
		if kind == "trak" && info.Codec == "" && handler(track) == "vide" {
			info.Codec, info.Width, info.Height = videoTrack(track)
		}
	})

	items := appleMetadata(movie)
	if value := items[creationKey]; value != "" {
		for _, layout := range []string{"2006-01-02T15:04:05-0700", time.RFC3339} {
			if at, err := time.Parse(layout, value); err == nil {
				info.TakenAt, info.HasOffset = &at, true
				break
			}
		}
	}
	info.Location = parseISO6709(items[locationKey])
	userData := child(movie, "udta")
	if info.Location == nil {
		if body := child(userData, locationBox); len(body) > 4 { // 글자 수와 언어가 2바이트씩 앞에 있다.
			text := body[4:]
			info.Location = parseISO6709(string(text[:min(len(text), int(binary.BigEndian.Uint16(body)))]))
		}
	}
	if info.Location == nil {
		info.Location = parseLoci(child(userData, threeGPPBox))
	}
	return info, nil
}

// timing은 mvhd의 만든 시각, 시간 단위, 길이이다. 만든 시각은 1904년부터의 초이며 0이면 nil이다.
func timing(body []byte) (created *time.Time, timescale uint32, duration uint64, ok bool) {
	var seconds uint64
	switch {
	case len(body) >= 32 && body[0] == 1:
		seconds, timescale, duration = binary.BigEndian.Uint64(body[4:]), binary.BigEndian.Uint32(body[20:]), binary.BigEndian.Uint64(body[24:])
	case len(body) >= 20 && body[0] == 0:
		seconds, timescale = uint64(binary.BigEndian.Uint32(body[4:])), binary.BigEndian.Uint32(body[12:])
		if value := binary.BigEndian.Uint32(body[16:]); value != math.MaxUint32 {
			duration = uint64(value)
		}
	default:
		return nil, 0, 0, false
	}
	const toUnix = 2_082_844_800
	// 1970년 앞의 값은 시계를 맞추지 않은 기기의 기본값이다.
	if seconds > toUnix && seconds < toUnix+math.MaxUint32 {
		at := time.Unix(int64(seconds)-toUnix, 0).UTC()
		created = &at
	}
	return created, timescale, duration, true
}

func fragmentDuration(body []byte) uint64 {
	switch {
	case len(body) >= 12 && body[0] == 1:
		return binary.BigEndian.Uint64(body[4:])
	case len(body) >= 8 && body[0] == 0:
		return uint64(binary.BigEndian.Uint32(body[4:]))
	}
	return 0
}

func handler(track []byte) string {
	if body := child(track, "mdia", "hdlr"); len(body) >= 12 {
		return string(body[8:12])
	}
	return ""
}

func videoTrack(track []byte) (codec Codec, width, height int) {
	rotated := false
	if header := child(track, "tkhd"); len(header) >= 84 {
		at := 40
		if header[0] == 1 {
			at = 52
		}
		if len(header) >= at+44 {
			matrix := header[at:]
			fixed := func(i int) int32 { return int32(binary.BigEndian.Uint32(matrix[i*4:])) }
			// 90도나 270도를 돌리면 가로 성분이 0이 된다.
			rotated = fixed(0) == 0 && fixed(4) == 0 && fixed(1) != 0 && fixed(3) != 0
			width, height = int(binary.BigEndian.Uint32(matrix[36:])>>16), int(binary.BigEndian.Uint32(matrix[40:])>>16)
		}
	}
	// stsd는 버전과 개수 8바이트 뒤에 항목이 온다. 항목은 상자이며 너비와 높이가 24바이트 뒤에 있다.
	if table := child(track, "mdia", "minf", "stbl", "stsd"); len(table) >= 16 {
		codec = codecOf(string(table[12:16]))
		if entry := table[16:]; (width == 0 || height == 0) && len(entry) >= 28 {
			width, height = int(binary.BigEndian.Uint16(entry[24:])), int(binary.BigEndian.Uint16(entry[26:]))
		}
	}
	if rotated {
		width, height = height, width
	}
	return codec, width, height
}

func codecOf(entry string) Codec {
	switch entry {
	case "avc1", "avc3":
		return H264
	case "hvc1", "hev1", "dvh1", "dvhe":
		return HEVC
	case "av01":
		return AV1
	case "vp09":
		return VP9
	}
	return Codec(strings.TrimSpace(entry))
}

// appleMetadata는 이름이 붙은 글자 값을 읽는다. meta는 기기가 저장한 파일에서는 moov 바로 아래에, 편집하거나 변환한 파일에서는 udta 안에 있다.
func appleMetadata(movie []byte) map[string]string {
	values := make(map[string]string)
	for _, meta := range [][]byte{child(movie, "udta", "meta"), child(movie, "meta")} {
		if len(meta) >= 12 && string(meta[4:8]) != "hdlr" { // MP4의 meta에는 버전 4바이트가 먼저 온다.
			meta = meta[4:]
		}
		table := child(meta, "keys")
		if len(table) < 8 {
			continue
		}
		var names []string
		children(table[8:], func(_ string, name []byte) { names = append(names, string(name)) })
		// ilst 안의 상자는 이름의 순서 번호를 종류로 쓰고, 값은 data 상자의 종류와 언어 8바이트 뒤에 있다.
		children(child(meta, "ilst"), func(kind string, item []byte) {
			index := int64(binary.BigEndian.Uint32([]byte(kind)))
			if data := child(item, "data"); index >= 1 && index <= int64(len(names)) && len(data) > 8 {
				values[names[index-1]] = string(data[8:])
			}
		})
	}
	return values
}

// parseISO6709는 「+35.6812+139.7671/」처럼 적은 좌표를 읽는다. 도, 도와 분, 도와 분과 초의 표기를 모두 받는다.
func parseISO6709(text string) *Point {
	lat, rest, ok := cutCoordinate(text, 2)
	if !ok {
		return nil
	}
	lng, _, ok := cutCoordinate(rest, 3)
	if !ok {
		return nil
	}
	return validPoint(lat, lng)
}

func cutCoordinate(text string, degreeDigits int) (value float64, rest string, ok bool) {
	if text == "" || text[0] != '+' && text[0] != '-' {
		return 0, "", false
	}
	end := 1
	for end < len(text) && (text[end] >= '0' && text[end] <= '9' || text[end] == '.') {
		end++
	}
	digits, rest := text[1:end], text[end:]
	whole, _, _ := strings.Cut(digits, ".")
	scale := 1.0
	for len(digits) > 0 {
		cut := len(digits)
		if len(whole) > degreeDigits {
			cut = degreeDigits
		}
		part, err := strconv.ParseFloat(digits[:cut], 64)
		if err != nil {
			return 0, "", false
		}
		value += part / scale
		digits, whole, scale, degreeDigits, ok = digits[cut:], whole[min(cut, len(whole)):], scale*60, 2, true
	}
	if text[0] == '-' {
		value = -value
	}
	return value, rest, ok
}

// parseLoci는 3GPP의 위치 상자를 읽는다. 이름 뒤에 역할 1바이트, 경도, 위도가 16.16 고정 소수점으로 온다.
func parseLoci(body []byte) *Point {
	if len(body) < 6 {
		return nil
	}
	end := bytes.IndexByte(body[6:], 0)
	if end < 0 {
		return nil
	}
	rest := body[6+end+1:]
	if len(rest) < 9 {
		return nil
	}
	fixed := func(b []byte) float64 { return float64(int32(binary.BigEndian.Uint32(b))) / 65536 }
	return validPoint(fixed(rest[5:]), fixed(rest[1:]))
}

// validPoint는 범위를 벗어난 좌표와, 위치를 받지 못한 기기가 적는 (0, 0)을 버린다.
func validPoint(lat, lng float64) *Point {
	if math.Abs(lat) > 90 || math.Abs(lng) > 180 || lat == 0 && lng == 0 {
		return nil
	}
	return &Point{Lat: lat, Lng: lng}
}

func userDataHasLocation(data []byte) bool {
	return child(data, locationBox) != nil || child(data, threeGPPBox) != nil
}

// movieHasLocation은 moov와 트랙의 위치 상자, 위치를 시간별로 기록한 트랙을 찾는다. GoPro는 gpmd, 360도 카메라는 camm을 쓴다.
func movieHasLocation(movie []byte) bool {
	found := userDataHasLocation(child(movie, "udta"))
	children(movie, func(kind string, track []byte) {
		if kind != "trak" {
			return
		}
		table := child(track, "mdia", "minf", "stbl", "stsd")
		found = found || userDataHasLocation(child(track, "udta")) || len(table) >= 16 && (string(table[12:16]) == "gpmd" || string(table[12:16]) == "camm")
	})
	return found
}

// hasLocationText는 이름이 글자로 적힌 위치를 찾는다. XMP의 GPS 항목과 Apple의 위치 항목이 여기에 해당한다.
func hasLocationText(data []byte) bool {
	for _, name := range []string{"GPSLatitude", "GPSLongitude", "location.ISO6709"} {
		if bytes.Contains(data, []byte(name)) {
			return true
		}
	}
	return false
}
