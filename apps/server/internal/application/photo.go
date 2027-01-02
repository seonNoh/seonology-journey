package application

import (
	"bytes"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"time"

	"github.com/gen2brain/webp"
	"golang.org/x/image/draw"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

const photoHeaderBytes = 128 * 1024
const maxPhotoPixels = 64 * 1000 * 1000

// extractPhotoMetadata는 앞부분의 촬영 정보를 media에 채우고 사진의 방향을 반환한다.
func extractPhotoMetadata(item *domain.MediaItem, header []byte, location *time.Location) int {
	capture := media.ReadEXIF(media.EXIFBlock(header))
	capture.Apply(item, "", location.String())
	return capture.Orientation
}

func decodePhoto(data []byte) (image.Image, error) {
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width < 1 || config.Height < 1 || int64(config.Width)*int64(config.Height) > maxPhotoPixels {
		return nil, domain.ErrValidation
	}
	if format == "jpeg" {
		if img := fastJPEG(data, config); img != nil {
			return img, nil
		}
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, domain.ErrValidation
	}
	return img, nil
}

func resizePhoto(source image.Image, size, orientation int) *image.NRGBA {
	width, height := source.Bounds().Dx(), source.Bounds().Dy()
	if longest := max(width, height); longest > size {
		width, height = max(1, width*size/longest), max(1, height*size/longest)
	}
	scaled := image.NewNRGBA(image.Rect(0, 0, width, height))
	draw.ApproxBiLinear.Scale(scaled, scaled.Bounds(), source, source.Bounds(), draw.Src, nil)
	if orientation == 1 {
		return scaled
	}
	outWidth, outHeight := width, height
	if orientation >= 5 {
		outWidth, outHeight = height, width
	}
	out := image.NewNRGBA(image.Rect(0, 0, outWidth, outHeight))
	for y := range height {
		for x := range width {
			tx, ty := orientedPoint(x, y, width, height, orientation)
			from, to := scaled.PixOffset(x, y), out.PixOffset(tx, ty)
			copy(out.Pix[to:to+4], scaled.Pix[from:from+4])
		}
	}
	return out
}

func orientedPoint(x, y, w, h, orientation int) (int, int) {
	switch orientation {
	case 2:
		return w - 1 - x, y
	case 3:
		return w - 1 - x, h - 1 - y
	case 4:
		return x, h - 1 - y
	case 5:
		return y, x
	case 6:
		return h - 1 - y, x
	case 7:
		return h - 1 - y, w - 1 - x
	case 8:
		return y, w - 1 - x
	default:
		return x, y
	}
}

func encodeThumbnail(w io.Writer, img image.Image) error {
	return webp.Encode(w, img, webp.Options{Quality: 75, Method: 0})
}
