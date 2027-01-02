package convert

import (
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"math"
	"os"
	"strings"

	"github.com/davidbyttow/govips/v2/vips"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	mediafile "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/media"
)

const (
	smallEdge, smallQuality = 512, 75
	largeEdge, largeQuality = 2048, 80
	shareQuality            = 90
	// fullEdge는 libvips가 받는 가장 큰 변이다. 커지지는 않으므로 원래 크기로 읽는다.
	fullEdge = 10_000_000

	// sRGB는 libvips에 들어 있는 색 프로파일의 이름이다.
	sRGB = "srgb"
)

// slot은 파드에서 동시에 변환하는 사진을 한 장으로 제한한다. media.process와 share.copy가 함께 쓰므로 작업별 동시 실행 수로는 막을 수 없다.
var slot = make(chan struct{}, 1)

type converter struct{}

// New는 libvips를 준비하고 변환기를 만든다. 여러 번 불러도 파드에서는 한 장씩 변환한다.
func New() (media.Converter, error) {
	if err := Start(); err != nil {
		return nil, err
	}
	return converter{}, nil
}

// acquire는 앞의 변환이 끝날 때까지 기다린다. 시작한 변환은 중간에 멈출 수 없다.
func acquire(ctx context.Context) (release func(), err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	select {
	case slot <- struct{}{}:
		return func() { <-slot }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (converter) Thumbnails(ctx context.Context, path string, format mediafile.Format) (media.Thumbnails, error) {
	var result media.Thumbnails
	release, err := acquire(ctx)
	if err != nil {
		return result, err
	}
	defer release()
	source, err := inspect(path, format)
	if err != nil {
		return result, err
	}
	result.WidthPx, result.HeightPx, result.EXIF = source.width, source.height, source.exif

	pixels, err := readLarge(path)
	if err != nil {
		return result, err
	}
	large, err := pixels.image()
	if err != nil {
		return result, err
	}
	defer large.Close()
	if result.Large, err = webP(large, largeQuality); err != nil {
		return result, err
	}
	// 원본을 다시 해독하지 않고 lg의 화소를 줄인다.
	if err := large.ThumbnailWithSize(smallEdge, smallEdge, vips.InterestingNone, vips.SizeDown); err != nil {
		return result, failed("sm", err)
	}
	if pixels, err = rasterOf(large); err != nil {
		return result, err
	}
	small, err := pixels.image()
	if err != nil {
		return result, err
	}
	defer small.Close()
	if result.Small, err = webP(small, smallQuality); err != nil {
		return result, err
	}
	result.Gray = pixels.gray()
	return result, nil
}

func (converter) ShareCopy(ctx context.Context, path string, format mediafile.Format) (media.Image, error) {
	release, err := acquire(ctx)
	if err != nil {
		return media.Image{}, err
	}
	defer release()
	if _, err := inspect(path, format); err != nil {
		return media.Image{}, err
	}
	full, err := open(path, fullEdge)
	if err != nil {
		return media.Image{}, err
	}
	defer full.Close()
	if full.HasAlpha() {
		if err := full.Flatten(&vips.Color{R: 255, G: 255, B: 255}); err != nil {
			return media.Image{}, failed("투명 배경", err)
		}
	}
	if err := full.RemoveMetadata(); err != nil {
		return media.Image{}, failed("메타데이터", err)
	}
	// 허프만 최적화와 점진 저장은 사진 전체의 계수를 메모리에 모으므로 쓰지 않는다.
	data, _, err := full.ExportJpeg(&vips.JpegExportParams{StripMetadata: true, Quality: shareQuality})
	if err != nil {
		return media.Image{}, unreadable(err) // 화소는 저장할 때 읽는다.
	}
	return media.Image{Data: data, MIMEType: string(mediafile.JPEG), WidthPx: full.Width(), HeightPx: full.Height()}, nil
}

type source struct {
	width, height int
	exif          []byte
}

// inspect는 화소를 해독하지 않고 형식과 크기를 확인한다.
func inspect(path string, format mediafile.Format) (source, error) {
	head, err := readHead(path)
	if err != nil {
		return source{}, err
	}
	if format.Kind() != mediafile.Photo || !mediafile.Matches(head, string(format)) {
		return source{}, fmt.Errorf("%w: 사진 형식", domain.ErrValidation)
	}
	header, err := vips.NewImageFromFileDirect(path)
	if err != nil {
		return source{}, unreadable(err)
	}
	defer header.Close()
	result := source{width: header.Width(), height: header.Height(), exif: tiffBlock(header.GetBlob("exif-data"))}
	if int64(result.width)*int64(result.height) > mediafile.MaxPhotoPixels {
		return source{}, fmt.Errorf("%w: 사진의 화소 수", domain.ErrValidation)
	}
	if header.Orientation() >= 5 { // 90도나 270도로 돌려야 바로 선다.
		result.width, result.height = result.height, result.width
	}
	return result, nil
}

func readHead(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	head := make([]byte, mediafile.HeaderBytes)
	n, err := io.ReadFull(file, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, err
	}
	return head[:n], nil
}

// tiffBlock은 libvips가 형식에 따라 붙이는 머리말을 뺀다.
func tiffBlock(data []byte) []byte {
	data = []byte(strings.TrimPrefix(string(data), "Exif\x00\x00"))
	if text := string(data); !strings.HasPrefix(text, "II*\x00") && !strings.HasPrefix(text, "MM\x00*") {
		return nil
	}
	return data
}

// open은 긴 변이 edge를 넘지 않게 줄여 읽고, 사진을 바로 세워 8비트 sRGB로 바꾼다.
// JPEG와 WebP는 해독하면서 줄이므로 전체 크기의 화소를 만들지 않는다. 결과의 화소는 한 번만 읽을 수 있다.
func open(path string, edge int) (*vips.ImageRef, error) {
	opened, err := vips.NewThumbnailWithSizeFromFile(path, edge, edge, vips.InterestingNone, vips.SizeDown)
	if err != nil {
		return nil, unreadable(err)
	}
	if opened.HasICCProfile() {
		// 프로파일만 지우면 Display P3 사진의 색이 달라진다.
		if err := opened.TransformICCProfileWithFallback(sRGB, sRGB); err != nil {
			if err := opened.RemoveICCProfile(); err != nil { // 깨진 프로파일은 없는 것으로 본다.
				opened.Close()
				return nil, failed("색 프로파일", err)
			}
		}
	}
	if opened.Interpretation() != vips.InterpretationSRGB || opened.BandFormat() != vips.BandFormatUchar {
		if err := opened.ToColorSpace(vips.InterpretationSRGB); err != nil {
			opened.Close()
			return nil, failed("색 공간", err)
		}
	}
	return opened, nil
}

// raster는 메타데이터가 없는 8비트 sRGB 화소이다. bands는 3이나 4이다.
type raster struct {
	data                 []byte
	width, height, bands int
}

func readLarge(path string) (raster, error) {
	opened, err := open(path, largeEdge)
	if err != nil {
		return raster{}, err
	}
	defer opened.Close()
	return rasterOf(opened)
}

// rasterOf는 화소를 모두 읽는다. 잘못된 파일의 오류는 대부분 여기에서 나온다.
func rasterOf(from *vips.ImageRef) (raster, error) {
	data, err := from.ToBytes()
	if err != nil {
		return raster{}, unreadable(err)
	}
	result := raster{data: data, width: from.Width(), height: from.Height(), bands: from.Bands()}
	if result.bands != 3 && result.bands != 4 || len(data) != result.width*result.height*result.bands {
		return raster{}, fmt.Errorf("sRGB %d×%d, 채널 %d개: %d바이트", result.width, result.height, result.bands, len(data))
	}
	return result, nil
}

func (r raster) image() (*vips.ImageRef, error) {
	made, err := vips.NewImageFromMemory(r.data, r.width, r.height, r.bands, vips.BandFormatUchar, vips.InterpretationSRGB)
	if err != nil {
		return nil, failed("화소", err)
	}
	return made, nil
}

// gray는 mediafile.Gray와 같은 값이 나오도록 color.GrayModel의 식을 쓴다. 투명한 곳은 흰 배경으로 본다.
func (r raster) gray() *image.Gray {
	gray := image.NewGray(image.Rect(0, 0, r.width, r.height))
	for i := range gray.Pix {
		pixel := r.data[i*r.bands:]
		const wide = 0x101 // 8비트를 16비트로 늘린다.
		value := (19595*wide*uint32(pixel[0]) + 38470*wide*uint32(pixel[1]) + 7471*wide*uint32(pixel[2]) + 1<<15) >> 24
		if r.bands == 4 {
			alpha := uint32(pixel[3])
			value = (value*alpha + math.MaxUint8*(math.MaxUint8-alpha)) / math.MaxUint8
		}
		gray.Pix[i] = uint8(value)
	}
	return gray
}

func webP(from *vips.ImageRef, quality int) (media.Image, error) {
	params := vips.NewWebpExportParams()
	params.Quality, params.StripMetadata = quality, true
	data, _, err := from.ExportWebp(params)
	if err != nil {
		return media.Image{}, failed("WebP", err)
	}
	return media.Image{Data: data, MIMEType: string(mediafile.WebP), WidthPx: from.Width(), HeightPx: from.Height()}, nil
}

// unreadable은 다시 시도해도 읽을 수 없는 파일의 오류이다.
func unreadable(err error) error {
	return fmt.Errorf("%w: 사진 해독: %s", domain.ErrValidation, firstLine(err))
}

func failed(step string, err error) error {
	return fmt.Errorf("사진 변환(%s): %s", step, firstLine(err))
}

// firstLine은 govips가 오류에 붙이는 호출 스택을 뺀다.
func firstLine(err error) string {
	line, _, _ := strings.Cut(strings.TrimSpace(err.Error()), "\n")
	return line
}
