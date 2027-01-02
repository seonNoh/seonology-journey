package convert

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/davidbyttow/govips/v2/vips"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	mediafile "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/media"
)

// testdata의 사진은 이 파일의 pattern과 locatedEXIF로 만들었다. 촬영 위치는 바다 위의 가짜 좌표이고, HEIC와 AVIF의 해독만 시험한다.

func newConverter(t *testing.T) media.Converter {
	t.Helper()
	made, err := New()
	if err != nil {
		t.Fatal(err)
	}
	return made
}

// pattern은 네 귀퉁이의 색이 다른 사진이다. 방향과 색을 확인한다.
func pattern(width, height int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	halfX, halfY := width/2, height/2
	for _, part := range []struct {
		area  image.Rectangle
		color color.RGBA
	}{
		{image.Rect(0, 0, halfX, halfY), color.RGBA{200, 40, 40, 255}},
		{image.Rect(halfX, 0, width, halfY), color.RGBA{40, 180, 60, 255}},
		{image.Rect(0, halfY, halfX, height), color.RGBA{50, 60, 200, 255}},
		{image.Rect(halfX, halfY, width, height), color.RGBA{230, 220, 60, 255}},
	} {
		draw.Draw(img, part.area, image.NewUniform(part.color), image.Point{}, draw.Src)
	}
	return img
}

const cameraName = "GPSMARK-CAMERA"

// locatedEXIF는 방향, 기기 이름, 위치가 든 TIFF 블록이다.
func locatedEXIF(orientation uint16) []byte {
	const root, gps, name, lat, lng = 8, 50, 104, 120, 144
	data := []byte("II*\x00")
	put16 := func(values ...uint16) {
		for _, value := range values {
			data = binary.LittleEndian.AppendUint16(data, value)
		}
	}
	put32 := func(values ...uint32) {
		for _, value := range values {
			data = binary.LittleEndian.AppendUint32(data, value)
		}
	}
	field := func(tag, kind uint16, count, value uint32) {
		put16(tag, kind)
		put32(count, value)
	}
	put32(root)
	put16(3)
	field(0x0110, 2, uint32(len(cameraName)+1), name)
	field(0x0112, 3, 1, uint32(orientation))
	field(0x8825, 4, 1, gps)
	put32(0)
	put16(4)
	field(1, 2, 2, 'N')
	field(2, 5, 3, lat)
	field(3, 2, 2, 'E')
	field(4, 5, 3, lng)
	put32(0)
	data = append(data, cameraName...)
	data = append(data, make([]byte, lat-len(data))...)
	put32(10, 1, 20, 1, 30, 1)
	put32(150, 1, 40, 1, 50, 1)
	return data
}

func locatedJPEG(t *testing.T, img image.Image, orientation uint16) []byte {
	t.Helper()
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, img, &jpeg.Options{Quality: 92}); err != nil {
		t.Fatal(err)
	}
	block := append([]byte("Exif\x00\x00"), locatedEXIF(orientation)...)
	data := append([]byte{0xff, 0xd8, 0xff, 0xe1}, binary.BigEndian.AppendUint16(nil, uint16(len(block)+2))...)
	return append(append(data, block...), encoded.Bytes()[2:]...)
}

func save(t *testing.T, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "original")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// segments는 파일에 든 구역의 이름이다. JPEG는 표시 번호, WebP는 네 글자 이름이다.
func segments(t *testing.T, img media.Image) []string {
	t.Helper()
	var names []string
	data := img.Data
	switch mediafile.Detect(data) {
	case mediafile.WebP:
		for data = data[12:]; len(data) >= 8; {
			size := int(binary.LittleEndian.Uint32(data[4:]))
			names = append(names, string(data[:4]))
			data = data[min(8+size+size%2, len(data)):]
		}
	case mediafile.JPEG:
		for data = data[2:]; len(data) >= 4 && data[1] != 0xda; data = data[2+int(binary.BigEndian.Uint16(data[2:])):] {
			names = append(names, strconv.FormatUint(uint64(data[1]), 16))
		}
	default:
		t.Fatalf("형식을 알 수 없는 결과 %q", data[:min(len(data), 12)])
	}
	return names
}

// checkClean은 EXIF, XMP, IPTC, 색 프로파일, 주석이 하나도 없는지 확인한다.
func checkClean(t *testing.T, name string, img media.Image) {
	t.Helper()
	for _, segment := range segments(t, img) {
		switch segment {
		case "VP8 ", "VP8L", "VP8X", "ALPH": // WebP의 화소
		case "e0", "db", "c0", "c4", "dd", "ee": // JPEG의 JFIF, 양자화표, 프레임, 허프만표, 재시작 간격, 색 변환 표시
		default:
			t.Errorf("%s: 구역 %q가 남았다", name, segment)
		}
	}
	for _, secret := range []string{"Exif", cameraName, "GPS", "http://ns.adobe.com", string(locatedEXIF(1)[:20])} {
		if bytes.Contains(img.Data, []byte(secret)) {
			t.Errorf("%s: %q가 남았다", name, secret)
		}
	}
	header, err := vips.NewImageFromBuffer(img.Data)
	if err != nil {
		t.Fatal(err)
	}
	defer header.Close()
	if header.HasExif() || header.HasICCProfile() || header.Orientation() > 1 || header.Width() != img.WidthPx || header.Height() != img.HeightPx {
		t.Errorf("%s: EXIF %v, 프로파일 %v, 방향 %d, %d×%d(기록 %d×%d)", name, header.HasExif(), header.HasICCProfile(), header.Orientation(),
			header.Width(), header.Height(), img.WidthPx, img.HeightPx)
	}
}

// quarters는 왼쪽 위, 오른쪽 위, 왼쪽 아래, 오른쪽 아래의 색이다.
func quarters(t *testing.T, img media.Image) [4][3]int {
	t.Helper()
	decoded, err := vips.NewImageFromBuffer(img.Data)
	if err != nil {
		t.Fatal(err)
	}
	defer decoded.Close()
	pixels, err := rasterOf(decoded)
	if err != nil {
		t.Fatal(err)
	}
	var result [4][3]int
	for i := range result {
		x, y := pixels.width/4+i%2*pixels.width/2, pixels.height/4+i/2*pixels.height/2
		at := (y*pixels.width + x) * pixels.bands
		for band := range 3 {
			result[i][band] = int(pixels.data[at+band])
		}
	}
	return result
}

func checkColors(t *testing.T, name string, img media.Image, want [4][3]int) {
	t.Helper()
	got := quarters(t, img)
	for i := range want {
		for band := range 3 {
			if math.Abs(float64(got[i][band]-want[i][band])) > 12 {
				t.Errorf("%s: %d번 칸의 색 %v, 예상 %v", name, i, got[i], want[i])
				break
			}
		}
	}
}

var (
	red, green, blue, yellow = [3]int{200, 40, 40}, [3]int{40, 180, 60}, [3]int{50, 60, 200}, [3]int{230, 220, 60}
	upright                  = [4][3]int{red, green, blue, yellow}
)

func TestThumbnailsAndShareCopyRemoveLocation(t *testing.T) {
	converter := newConverter(t)
	read := func(name string) []byte {
		data, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	for _, test := range []struct {
		name          string
		data          []byte
		format        mediafile.Format
		width, height int
		large, small  [2]int
		colors        [4][3]int
	}{
		{"jpeg", locatedJPEG(t, pattern(3000, 2000), 1), mediafile.JPEG, 3000, 2000, [2]int{2048, 1365}, [2]int{512, 341}, upright},
		// 방향 6은 시계 방향으로 90도 돌려야 바로 선다.
		{"rotated jpeg", locatedJPEG(t, pattern(3000, 2000), 6), mediafile.JPEG, 2000, 3000, [2]int{1365, 2048}, [2]int{341, 512}, [4][3]int{blue, red, yellow, green}},
		{"small jpeg", locatedJPEG(t, pattern(300, 200), 1), mediafile.JPEG, 300, 200, [2]int{300, 200}, [2]int{300, 200}, upright},
		{"heic", read("located.heic"), mediafile.HEIC, 640, 480, [2]int{640, 480}, [2]int{512, 384}, upright},
		{"heic declared as heif", read("located.heic"), mediafile.HEIF, 640, 480, [2]int{640, 480}, [2]int{512, 384}, upright},
		{"avif", read("located.avif"), mediafile.AVIF, 640, 480, [2]int{640, 480}, [2]int{512, 384}, upright},
		{"webp", read("located.webp"), mediafile.WebP, 640, 480, [2]int{640, 480}, [2]int{512, 384}, upright},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := save(t, test.data)
			result, err := converter.Thumbnails(t.Context(), path, test.format)
			if err != nil {
				t.Fatal(err)
			}
			if result.WidthPx != test.width || result.HeightPx != test.height {
				t.Errorf("원본 %d×%d", result.WidthPx, result.HeightPx)
			}
			if got := [2]int{result.Large.WidthPx, result.Large.HeightPx}; got != test.large {
				t.Errorf("lg %v, 예상 %v", got, test.large)
			}
			if got := [2]int{result.Small.WidthPx, result.Small.HeightPx}; got != test.small {
				t.Errorf("sm %v, 예상 %v", got, test.small)
			}
			if result.Gray.Rect.Dx() != test.small[0] || result.Gray.Rect.Dy() != test.small[1] {
				t.Errorf("밝기 이미지 %v", result.Gray.Rect)
			}
			// 지운 것은 사본의 위치뿐이고, 촬영 정보는 DB에 저장하도록 돌려준다.
			if !bytes.Contains(result.EXIF, []byte(cameraName)) || !bytes.HasPrefix(result.EXIF, []byte("II*\x00")) {
				t.Errorf("원본의 EXIF를 읽지 못했다: %q", result.EXIF)
			}
			share, err := converter.ShareCopy(t.Context(), path, test.format)
			if err != nil {
				t.Fatal(err)
			}
			if share.WidthPx != test.width || share.HeightPx != test.height || share.MIMEType != "image/jpeg" || mediafile.Detect(share.Data) != mediafile.JPEG {
				t.Errorf("공유용 사본 %d×%d %s", share.WidthPx, share.HeightPx, share.MIMEType)
			}
			for name, img := range map[string]media.Image{"sm": result.Small, "lg": result.Large, "share": share} {
				checkClean(t, name, img)
				checkColors(t, name, img, test.colors)
			}
			if result.Small.MIMEType != "image/webp" || result.Large.MIMEType != "image/webp" {
				t.Errorf("MIME %s %s", result.Small.MIMEType, result.Large.MIMEType)
			}
			if after, err := os.ReadFile(path); err != nil || !bytes.Equal(after, test.data) {
				t.Errorf("원본이 바뀌었다: %v", err)
			}
		})
	}
	vips.AssertNoLeaks(t)
}

// 형식이 달라도 같은 그림이면 비슷한 사진으로 찾아야 한다.
func TestGrayFindsSimilarPhotos(t *testing.T) {
	converter := newConverter(t)
	heic, err := os.ReadFile("testdata/located.heic")
	if err != nil {
		t.Fatal(err)
	}
	a, err := converter.Thumbnails(t.Context(), save(t, heic), mediafile.HEIC)
	if err != nil {
		t.Fatal(err)
	}
	b, err := converter.Thumbnails(t.Context(), save(t, locatedJPEG(t, pattern(2400, 1800), 1)), mediafile.JPEG)
	if err != nil {
		t.Fatal(err)
	}
	if distance := mediafile.HashDistance(mediafile.DHash(a.Gray), mediafile.DHash(b.Gray)); distance > mediafile.SameShotBits {
		t.Errorf("해시의 차이 %d비트", distance)
	}
	if mediafile.Sharpness(a.Gray) <= 0 {
		t.Error("선명도가 0이다")
	}
}

func TestGrayMatchesStandardLibrary(t *testing.T) {
	opaque := raster{data: []byte{200, 40, 40, 1, 2, 3, 255, 255, 255, 0, 0, 0}, width: 2, height: 2, bands: 3}
	for i, got := range opaque.gray().Pix {
		pixel := opaque.data[i*3:]
		if want := color.GrayModel.Convert(color.RGBA{pixel[0], pixel[1], pixel[2], 255}).(color.Gray).Y; got != want {
			t.Errorf("밝기 %d, 예상 %d", got, want)
		}
	}
	seeThrough := raster{data: []byte{0, 0, 0, 0, 0, 0, 0, 255}, width: 2, height: 1, bands: 4}
	if got := seeThrough.gray().Pix; got[0] != 255 || got[1] != 0 {
		t.Errorf("투명한 화소 %v", got)
	}
}

// Display P3의 화소를 그대로 두고 프로파일만 지우면 색이 달라진다.
func TestWideColorBecomesSRGB(t *testing.T) {
	converter := newConverter(t)
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, pattern(800, 600)); err != nil {
		t.Fatal(err)
	}
	wide, err := vips.NewImageFromBuffer(encoded.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	defer wide.Close()
	if err := wide.TransformICCProfileWithFallback("p3", sRGB); err != nil {
		t.Fatal(err)
	}
	data, _, err := wide.ExportJpeg(&vips.JpegExportParams{Quality: 95})
	if err != nil {
		t.Fatal(err)
	}
	if raw := quarters(t, media.Image{Data: data}); math.Abs(float64(raw[1][0]-green[0])) < 20 {
		t.Fatalf("시험 사진이 P3가 아니다: %v", raw)
	}
	path := save(t, data)
	result, err := converter.Thumbnails(t.Context(), path, mediafile.JPEG)
	if err != nil {
		t.Fatal(err)
	}
	share, err := converter.ShareCopy(t.Context(), path, mediafile.JPEG)
	if err != nil {
		t.Fatal(err)
	}
	for name, img := range map[string]media.Image{"sm": result.Small, "lg": result.Large, "share": share} {
		checkClean(t, name, img)
		checkColors(t, name, img, upright)
	}
}

func TestUnusualPNG(t *testing.T) {
	converter := newConverter(t)
	encode := func(img image.Image) string {
		var data bytes.Buffer
		if err := png.Encode(&data, img); err != nil {
			t.Fatal(err)
		}
		return save(t, data.Bytes())
	}
	white := [3]int{255, 255, 255}
	deep := image.NewGray16(image.Rect(0, 0, 600, 400))
	draw.Draw(deep, deep.Rect, image.NewUniform(color.Gray16{Y: 0x8080}), image.Point{}, draw.Src)
	gray := [3]int{128, 128, 128}
	for name, test := range map[string]struct {
		path string
		want [4][3]int
	}{
		"transparent": {encode(image.NewNRGBA(image.Rect(0, 0, 600, 400))), [4][3]int{white, white, white, white}},
		"16-bit gray": {encode(deep), [4][3]int{gray, gray, gray, gray}},
	} {
		if _, err := converter.Thumbnails(t.Context(), test.path, mediafile.PNG); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		share, err := converter.ShareCopy(t.Context(), test.path, mediafile.PNG)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		checkColors(t, name, share, test.want)
	}
}

func TestRejectedFiles(t *testing.T) {
	converter := newConverter(t)
	photo := locatedJPEG(t, pattern(64, 48), 1)
	// 머리말에만 큰 크기를 적은 PNG. 해독하기 전에 거절해야 한다.
	var huge bytes.Buffer
	if err := png.Encode(&huge, image.NewGray(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	header := huge.Bytes()[12:29] // IHDR의 이름과 내용
	binary.BigEndian.PutUint32(header[4:], 8001)
	binary.BigEndian.PutUint32(header[8:], 8000)
	binary.BigEndian.PutUint32(huge.Bytes()[29:], crc32.ChecksumIEEE(header))
	for name, test := range map[string]struct {
		data   []byte
		format mediafile.Format
	}{
		"other format":    {photo, mediafile.PNG},
		"video":           {photo, mediafile.MP4},
		"unknown":         {[]byte("<svg xmlns='http://www.w3.org/2000/svg'/>"), mediafile.JPEG},
		"empty":           {nil, mediafile.JPEG},
		"too many pixels": {huge.Bytes(), mediafile.PNG},
		"broken header":   {[]byte("\xff\xd8\xff\xe0broken"), mediafile.JPEG},
	} {
		path := save(t, test.data)
		if _, err := converter.Thumbnails(t.Context(), path, test.format); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: 썸네일 %v", name, err)
		}
		if _, err := converter.ShareCopy(t.Context(), path, test.format); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: 공유용 사본 %v", name, err)
		}
	}
	if _, err := converter.Thumbnails(t.Context(), save(t, huge.Bytes()), mediafile.PNG); err == nil || !strings.Contains(err.Error(), "화소 수") {
		t.Errorf("큰 사진을 거절한 이유: %v", err)
	}
	// 파일을 읽지 못한 것은 사진의 잘못이 아니므로 다시 시도해야 한다.
	if _, err := converter.Thumbnails(t.Context(), filepath.Join(t.TempDir(), "none"), mediafile.JPEG); err == nil || errors.Is(err, domain.ErrValidation) {
		t.Errorf("없는 파일: %v", err)
	}
	vips.AssertNoLeaks(t)
}

func TestOneConversionAtATime(t *testing.T) {
	converter := newConverter(t)
	release, err := acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	path := save(t, locatedJPEG(t, pattern(64, 48), 1))
	waiting := make(chan error, 2)
	go func() { _, err := converter.Thumbnails(ctx, path, mediafile.JPEG); waiting <- err }()
	go func() { _, err := converter.ShareCopy(ctx, path, mediafile.JPEG); waiting <- err }()
	cancel()
	for range 2 {
		if err := <-waiting; !errors.Is(err, context.Canceled) {
			t.Errorf("기다리던 변환: %v", err)
		}
	}
	release()
	if _, err := converter.Thumbnails(t.Context(), path, mediafile.JPEG); err != nil {
		t.Errorf("차례를 돌려준 뒤: %v", err)
	}
}

// JOURNEY_CONVERT_SAMPLE에 사진의 경로를 넣으면 그 사진으로 측정한다. 저장소에 넣기 어려운 큰 HEIC와 AVIF를 확인할 때 쓴다.
const (
	sampleEnv = "JOURNEY_CONVERT_SAMPLE"
	childEnv  = "JOURNEY_CONVERT_CHILD"
	peakLimit = 600 << 10 // KiB
)

// 6,400만 화소 사진의 변환 전체가 600MiB 안에서 끝나는지 확인한다. 최대 메모리는 프로세스마다 하나이므로 따로 실행한다.
func TestPeakMemory(t *testing.T) {
	if testing.Short() {
		t.Skip("큰 사진을 만든다")
	}
	sample := os.Getenv(sampleEnv)
	if sample == "" {
		noisy := image.NewYCbCr(image.Rect(0, 0, 8000, 8000), image.YCbCrSubsampleRatio420)
		seed := uint32(1)
		for i := range noisy.Y {
			seed = seed*1664525 + 1013904223
			noisy.Y[i] = byte(i/977) + byte(seed>>27)
		}
		// 돌려야 하는 사진은 화소를 메모리에 모으므로 가장 많이 쓴다.
		sample = save(t, locatedJPEG(t, noisy, 6))
	}
	for _, work := range []string{"thumbnails", "share"} {
		command := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestPeakMemoryChild$", "-test.v")
		command.Env = append(os.Environ(), childEnv+"="+work, sampleEnv+"="+sample)
		output, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", work, err, output)
		}
		_, after, _ := strings.Cut(string(output), "VmHWM:")
		fields := strings.Fields(after)
		if len(fields) == 0 {
			t.Fatalf("%s: 최대 메모리가 없다\n%s", work, output)
		}
		peak, err := strconv.Atoi(fields[0])
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%s: 최대 메모리 %dMiB", work, peak>>10)
		if peak > peakLimit {
			t.Errorf("%s: 최대 메모리 %dMiB", work, peak>>10)
		}
	}
}

func TestPeakMemoryChild(t *testing.T) {
	work := os.Getenv(childEnv)
	if work == "" {
		t.Skip("TestPeakMemory가 실행한다")
	}
	converter, path := newConverter(t), os.Getenv(sampleEnv)
	head, err := readHead(path)
	if err != nil {
		t.Fatal(err)
	}
	if work == "share" {
		_, err = converter.ShareCopy(t.Context(), path, mediafile.Detect(head))
	} else {
		_, err = converter.Thumbnails(t.Context(), path, mediafile.Detect(head))
	}
	if err != nil {
		t.Fatal(err)
	}
	status, err := os.ReadFile("/proc/self/status")
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(status)) {
		if strings.HasPrefix(line, "VmHWM:") {
			t.Log(strings.TrimSpace(line))
		}
	}
}
