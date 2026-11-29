package application

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"strings"
	"time"

	"github.com/gen2brain/webp"
	"golang.org/x/image/draw"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

const photoHeaderBytes = 128 * 1024
const maxPhotoPixels = 64 * 1000 * 1000

// jpegEXIF returns the bounded TIFF payload from the JPEG APP1 header.
func jpegEXIF(data []byte) []byte {
	if len(data) < 2 || data[0] != 0xff || data[1] != 0xd8 {
		return nil
	}
	data = data[2:]
	for len(data) >= 4 && data[0] == 0xff {
		if data[1] == 0xff {
			data = data[1:]
			continue
		}
		if data[1] == 0xda || data[1] == 0xd9 {
			break
		}
		n := int(binary.BigEndian.Uint16(data[2:4]))
		if n < 2 || n > len(data)-2 {
			break
		}
		if data[1] == 0xe1 && n >= 8 && string(data[4:10]) == "Exif\x00\x00" {
			return data[10 : n+2]
		}
		data = data[n+2:]
	}
	return nil
}

func photoEXIF(data []byte) []byte {
	switch {
	case len(data) >= 8 && string(data[:8]) == "\x89PNG\r\n\x1a\n":
		for chunks := data[8:]; len(chunks) >= 12; {
			size := uint64(binary.BigEndian.Uint32(chunks[:4]))
			if size > uint64(len(chunks)-12) {
				break
			}
			end := 8 + int(size)
			if string(chunks[4:8]) == "eXIf" {
				return chunks[8:end]
			}
			chunks = chunks[end+4:]
		}
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		for chunks := data[12:]; len(chunks) >= 8; {
			size := uint64(binary.LittleEndian.Uint32(chunks[4:8]))
			padded := size + size%2
			if padded > uint64(len(chunks)-8) {
				break
			}
			if string(chunks[:4]) == "EXIF" {
				return bytes.TrimPrefix(chunks[8:8+int(size)], []byte("Exif\x00\x00"))
			}
			chunks = chunks[8+int(padded):]
		}
	default:
		return jpegEXIF(data)
	}
	return nil
}

type exifReader struct {
	raw   []byte
	order binary.ByteOrder
}

func (r exifReader) directory(offset uint32) map[uint16][]byte {
	if uint64(offset)+2 > uint64(len(r.raw)) {
		return nil
	}
	data := r.raw[int(offset):]
	count := int(r.order.Uint16(data))
	if count > (len(data)-2)/12 {
		return nil
	}
	fields := make(map[uint16][]byte)
	for i := range count {
		field := data[2+12*i:][:12]
		tag, kind := r.order.Uint16(field), r.order.Uint16(field[2:])
		var itemSize uint64
		switch kind {
		case 1, 2, 7:
			itemSize = 1
		case 3:
			itemSize = 2
		case 4:
			itemSize = 4
		case 5:
			itemSize = 8
		default:
			continue
		}
		size := uint64(r.order.Uint32(field[4:])) * itemSize
		if size <= 4 {
			fields[tag] = field[8 : 8+int(size)]
			continue
		}
		start := uint64(r.order.Uint32(field[8:]))
		if start+size <= uint64(len(r.raw)) {
			fields[tag] = r.raw[int(start):int(start+size)]
		}
	}
	return fields
}

func (r exifReader) subdirectory(pointer []byte) map[uint16][]byte {
	if len(pointer) != 4 {
		return nil
	}
	return r.directory(r.order.Uint32(pointer))
}

func (r exifReader) degrees(rationals []byte, sign string) float64 {
	if len(rationals) != 24 {
		return math.NaN()
	}
	var result float64
	for i, scale := range []float64{1, 60, 3600} {
		a, b := r.order.Uint32(rationals[i*8:]), r.order.Uint32(rationals[i*8+4:])
		if b == 0 {
			return math.NaN()
		}
		result += float64(a) / float64(b) / scale
	}
	switch sign {
	case "N", "E":
		return result
	case "S", "W":
		return -result
	default:
		return math.NaN()
	}
}

func exifString(raw []byte) string { return strings.TrimRight(string(raw), "\x00") }

func extractPhotoMetadata(media *domain.MediaItem, header []byte, location *time.Location) int {
	raw := photoEXIF(header)
	if len(raw) < 8 {
		return 1
	}
	reader := exifReader{raw: raw}
	switch string(raw[:2]) {
	case "II":
		reader.order = binary.LittleEndian
	case "MM":
		reader.order = binary.BigEndian
	default:
		return 1
	}
	if reader.order.Uint16(raw[2:]) != 42 {
		return 1
	}
	root := reader.directory(reader.order.Uint32(raw[4:]))
	fields := reader.subdirectory(root[0x8769])
	gps := reader.subdirectory(root[0x8825])
	orientation := 1
	if tag := root[0x0112]; len(tag) == 2 {
		if value := int(reader.order.Uint16(tag)); value >= 1 && value <= 8 {
			orientation = value
		}
	}
	date, offset := exifString(fields[0x9003]), exifString(fields[0x9011])
	if date != "" {
		if stamp, err := time.Parse("2006:01:02 15:04:05 -07:00", date+" "+offset); err == nil {
			media.TakenAt, media.TakenTZ = &stamp, &offset
		} else if stamp, err := time.ParseInLocation("2006:01:02 15:04:05", date, location); err == nil {
			tz := location.String()
			media.TakenAt, media.TakenTZ = &stamp, &tz
		}
	}
	point := domain.Point{Lat: reader.degrees(gps[2], exifString(gps[1])), Lng: reader.degrees(gps[4], exifString(gps[3]))}
	if point.Valid() {
		media.Geom = &point
	}
	camera := strings.TrimSpace(exifString(root[0x010f]) + " " + exifString(root[0x0110]))
	if camera != "" {
		media.CameraMakeModel = &camera
	}
	media.ExifRaw, _ = json.Marshal(map[string]any{"orientation": orientation, "date_time_original": date, "offset_time_original": offset})
	return orientation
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
