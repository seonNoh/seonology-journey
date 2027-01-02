package media

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"
	"strings"
	"testing"
	"time"
)

func box(kind string, parts ...[]byte) []byte {
	body := bytes.Join(parts, nil)
	return append(append(binary.BigEndian.AppendUint32(nil, uint32(len(body)+8)), kind...), body...)
}

func u32(values ...uint32) []byte {
	var out []byte
	for _, value := range values {
		out = binary.BigEndian.AppendUint32(out, value)
	}
	return out
}

func mvhd(created, duration uint32) []byte {
	return box("mvhd", u32(0, created, 0, 1000, duration), make([]byte, 80))
}

// androidXYZ는 안드로이드 MediaMuxer가 쓰는 위치 상자이다.
func androidXYZ(text string) []byte {
	return box(locationBox, binary.BigEndian.AppendUint16(nil, uint16(len(text))), []byte("\x15\xc7"+text))
}

func near(p *Point, lat, lng float64) bool {
	return p != nil && math.Abs(p.Lat-lat) < 1e-4 && math.Abs(p.Lng-lng) < 1e-4
}

// 시험 파일은 ffmpeg로 만들었다. 좌표는 도쿄 타워이다.
func TestReadVideoFiles(t *testing.T) {
	recorded := time.Date(2026, 11, 29, 1, 2, 3, 0, time.UTC)
	for name, tc := range map[string]struct {
		codec         Codec
		width, height int
		offset        bool
		taken         bool
		located       bool
		format        Format
		playable      bool
	}{
		"located.mp4": {codec: H264, width: 64, height: 32, taken: true, located: true, format: MP4, playable: true},
		"plain.mp4":   {codec: H264, width: 64, height: 32, format: MP4, playable: true},
		"apple.mov":   {codec: HEVC, width: 32, height: 64, taken: true, offset: true, located: true, format: QuickTime},
	} {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile("testdata/" + name)
			if err != nil {
				t.Fatal(err)
			}
			info, err := ReadVideo(bytes.NewReader(data), int64(len(data)))
			if err != nil {
				t.Fatal(err)
			}
			if info.Duration != 1500*time.Millisecond || info.Codec != tc.codec || info.Width != tc.width || info.Height != tc.height || info.HasOffset != tc.offset {
				t.Errorf("정보 %+v", info)
			}
			if (info.TakenAt != nil) != tc.taken || tc.taken && !info.TakenAt.Equal(recorded) {
				t.Fatalf("촬영 시각 %v", info.TakenAt)
			}
			if tc.offset {
				if _, seconds := info.TakenAt.Zone(); seconds != 9*3600 {
					t.Errorf("시차 %d", seconds)
				}
			}
			if near(info.Location, 35.6586, 139.7454) != tc.located || (info.Location != nil) != tc.located {
				t.Errorf("위치 %v", info.Location)
			}
			if got := Detect(data); got != tc.format || info.Playable(got) != tc.playable {
				t.Errorf("형식 %q, 재생 %t", got, info.Playable(got))
			}
			if located, err := HasLocation(bytes.NewReader(data), int64(len(data))); err != nil || located != tc.located {
				t.Errorf("위치 검사 %t %v", located, err)
			}
		})
	}
}

// countingReader는 본문을 읽지 않고 구간만 읽는지 확인한다.
type countingReader struct {
	*bytes.Reader
	read int
}

func (r *countingReader) ReadAt(p []byte, offset int64) (int, error) {
	r.read += len(p)
	return r.Reader.ReadAt(p, offset)
}

func TestReadVideoSkipsMediaData(t *testing.T) {
	movie := box("moov", mvhd(0, 2500), box("udta", androidXYZ("+35.6586+139.7454/"), u32(0)))
	wide := append(append(u32(1), "mdat"...), binary.BigEndian.AppendUint64(nil, 16+1<<20)...)
	data := bytes.Join([][]byte{ftyp("isom", "isom"), wide, make([]byte, 1<<20), movie}, nil)
	reader := &countingReader{Reader: bytes.NewReader(data)}
	info, err := ReadVideo(reader, int64(len(data)))
	if err != nil || info.Duration != 2500*time.Millisecond || info.TakenAt != nil || !near(info.Location, 35.6586, 139.7454) {
		t.Fatalf("%+v %v", info, err)
	}
	if reader.read > len(movie)+64 {
		t.Errorf("%d바이트를 읽음", reader.read)
	}
}

// iPhone은 버전이 없는 meta를 moov 바로 아래에 둔다.
func TestReadVideoDeviceMetadata(t *testing.T) {
	entry := func(index uint32, text string) []byte {
		return box(string(u32(index)), box("data", u32(1, 0), []byte(text)))
	}
	name := func(text string) []byte { return box("mdta", []byte(text)) }
	meta := box("meta", box("hdlr", u32(0, 0), []byte("mdta"), make([]byte, 13)),
		box("keys", u32(0, 2), name(creationKey), name(locationKey)),
		box("ilst", entry(1, "2026-11-29T10:02:03+0900"), entry(2, "+35.6586+139.7454+012.3/"), entry(3, "x"), entry(0, "x")))
	data := append(ftyp("qt  ", "qt  "), box("moov", mvhd(2_082_844_800+1, 1000), meta)...)
	info, err := ReadVideo(bytes.NewReader(data), int64(len(data)))
	if err != nil || !info.HasOffset || !info.TakenAt.Equal(time.Date(2026, 11, 29, 1, 2, 3, 0, time.UTC)) || !near(info.Location, 35.6586, 139.7454) {
		t.Fatalf("%+v %v", info, err)
	}
}

func TestHasLocation(t *testing.T) {
	plain := mvhd(0, 1000)
	track := func(entry string, extra ...[]byte) []byte {
		return box("trak", append(extra, box("mdia", box("minf", box("stbl", box("stsd", u32(0, 1), box(entry, make([]byte, 28)))))))...)
	}
	file := func(parts ...[]byte) []byte { return bytes.Join(append([][]byte{ftyp("isom", "isom")}, parts...), nil) }
	for name, tc := range map[string]struct {
		data []byte
		want bool
	}{
		"none":              {file(box("moov", plain, track("avc1"))), false},
		"empty user data":   {file(box("moov", plain, box("udta", u32(0)))), false},
		"android":           {file(box("moov", plain, box("udta", androidXYZ("+35.6586+139.7454/")))), true},
		"unreadable value":  {file(box("moov", plain, box("udta", androidXYZ("?")))), true},
		"zero coordinates":  {file(box("moov", plain, box("udta", androidXYZ("+00.0000+000.0000/")))), true},
		"track user data":   {file(box("moov", plain, track("avc1", box("udta", androidXYZ("+35.6586+139.7454/"))))), true},
		"gopro track":       {file(box("moov", plain, track("gpmd"))), true},
		"camera motion":     {file(box("moov", plain, track("camm"))), true},
		"xmp after moov":    {file(box("moov", plain), box("mdat", []byte("x")), box("uuid", make([]byte, 16), []byte("<exif:GPSLatitude>35,39N</exif:GPSLatitude>"))), true},
		"similar bytes":     {file(box("moov", plain), box("mdat", []byte("GPSLatitude"))), false},
		"top level udta":    {file(box("moov", plain), box("udta", androidXYZ("+35.6586+139.7454/"))), true},
		"apple mixed track": {file(box("moov", plain, track("mebx", box("keys", []byte("mdtacom.apple.quicktime.location.ISO6709"))))), true},
	} {
		if got, err := HasLocation(bytes.NewReader(tc.data), int64(len(tc.data))); err != nil || got != tc.want {
			t.Errorf("%s: %t %v", name, got, err)
		}
	}
}

func TestBrokenVideo(t *testing.T) {
	head := ftyp("isom", "isom")
	many := bytes.Repeat(box("free"), maxTopBoxes+1)
	for name, data := range map[string][]byte{
		"empty":            nil,
		"no moov":          head,
		"cut moov":         append(bytes.Clone(head), box("moov", mvhd(0, 1))[:40]...),
		"small box":        append(bytes.Clone(head), append(u32(4), "moov"...)...),
		"huge box":         append(bytes.Clone(head), append(append(u32(1), "moov"...), bytes.Repeat([]byte{0xff}, 8)...)...),
		"no mvhd":          append(bytes.Clone(head), box("moov", box("udta"))...),
		"zero timescale":   append(bytes.Clone(head), box("moov", box("mvhd", make([]byte, 100)))...),
		"too many boxes":   many,
		"short large size": append(bytes.Clone(head), append(u32(1), "moov"...)...),
	} {
		if _, err := ReadVideo(bytes.NewReader(data), int64(len(data))); !errors.Is(err, ErrVideo) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// 공개할 파일은 끝까지 읽지 못하면 오류여야 한다.
	cut := append(bytes.Clone(head), box("moov", mvhd(0, 1))...)
	cut = append(cut, u32(100)...)
	cut = append(cut, "uuid"...)
	if _, err := HasLocation(bytes.NewReader(cut), int64(len(cut))); !errors.Is(err, ErrVideo) {
		t.Errorf("잘린 파일의 위치 검사: %v", err)
	}
	failure := errors.New("storage")
	if _, err := ReadVideo(brokenReader{failure}, 100); !errors.Is(err, failure) || errors.Is(err, ErrVideo) {
		t.Errorf("저장소 오류: %v", err)
	}
}

type brokenReader struct{ err error }

func (r brokenReader) ReadAt([]byte, int64) (int, error) { return 0, r.err }

func FuzzReadVideo(f *testing.F) {
	for _, name := range []string{"located.mp4", "plain.mp4", "apple.mov"} {
		data, err := os.ReadFile("testdata/" + name)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(data)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = ReadVideo(bytes.NewReader(data), int64(len(data)))
		_, _ = HasLocation(bytes.NewReader(data), int64(len(data)))
		_ = Matches(data, "video/mp4")
	})
}

func TestParseISO6709(t *testing.T) {
	for text, want := range map[string]*Point{
		"+35.6586+139.7454/":          {35.6586, 139.7454},
		"+35.6586+139.7454+012.3/":    {35.6586, 139.7454},
		"-33.8568+151.2153/":          {-33.8568, 151.2153},
		"+3539.516+13944.724/":        {35.6586, 139.745400},
		"+353930.96-1394443.44CRS/":   {35.6586, -139.7454},
		"+00.0000+000.0000/":          nil,
		"+95.0+139.0/":                nil,
		"35.6586,139.7454":            nil,
		"+35.6586":                    nil,
		"++":                          nil,
		"+1.2.3+4.5/":                 nil,
		strings.Repeat("+", 100):      nil,
		"+" + strings.Repeat("9", 99): nil,
	} {
		got := parseISO6709(text)
		if want == nil && got != nil || want != nil && !near(got, want.Lat, want.Lng) {
			t.Errorf("%q: %v", text, got)
		}
	}
}

var _ io.ReaderAt = brokenReader{}
