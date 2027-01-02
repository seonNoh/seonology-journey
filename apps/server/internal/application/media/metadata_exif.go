package media

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"math"
	"strings"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

var exifPrefix = []byte("Exif\x00\x00")

// EXIFBlock은 JPEG, PNG, WebP의 앞부분에서 찾은 TIFF 블록이다. 없거나 잘렸으면 nil이다.
// HEIC와 AVIF는 Converter가 돌려준 블록을 쓴다.
func EXIFBlock(data []byte) []byte {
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
				return bytes.TrimPrefix(chunks[8:8+int(size)], exifPrefix)
			}
			chunks = chunks[8+int(padded):]
		}
	default:
		return jpegEXIF(data)
	}
	return nil
}

// jpegEXIF는 APP1 구역의 TIFF 블록이다.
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
		if data[1] == 0xe1 && n >= 8 && bytes.Equal(data[4:10], exifPrefix) {
			return data[10 : n+2]
		}
		data = data[n+2:]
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

func exifString(raw []byte) string { return strings.TrimSpace(strings.TrimRight(string(raw), "\x00")) }

// ReadEXIF는 TIFF 블록의 촬영 정보이다. 읽을 수 없으면 Orientation만 1이다.
func ReadEXIF(raw []byte) Capture {
	capture := Capture{Orientation: 1}
	raw = bytes.TrimPrefix(raw, exifPrefix)
	if len(raw) < 8 {
		return capture
	}
	reader := exifReader{raw: raw}
	switch string(raw[:2]) {
	case "II":
		reader.order = binary.LittleEndian
	case "MM":
		reader.order = binary.BigEndian
	default:
		return capture
	}
	if reader.order.Uint16(raw[2:]) != 42 {
		return capture
	}
	root := reader.directory(reader.order.Uint32(raw[4:]))
	fields, gps := reader.subdirectory(root[0x8769]), reader.subdirectory(root[0x8825])
	if tag := root[0x0112]; len(tag) == 2 {
		if value := int(reader.order.Uint16(tag)); value >= 1 && value <= 8 {
			capture.Orientation = value
		}
	}
	date, offset := exifString(fields[0x9003]), exifString(fields[0x9011])
	if date == "" { // 스캔한 사진은 디지털로 만든 시각만 있을 수 있다.
		date, offset = exifString(fields[0x9004]), exifString(fields[0x9012])
	}
	if stamp, err := time.Parse("2006:01:02 15:04:05", date); err == nil {
		if capture.Offset = parseOffset(offset); capture.Offset != nil {
			stamp = stamp.Add(-time.Duration(*capture.Offset) * time.Second)
		} else {
			capture.Floating = true
		}
		capture.TakenAt = &stamp
	}
	point := domain.Point{Lat: reader.degrees(gps[2], exifString(gps[1])), Lng: reader.degrees(gps[4], exifString(gps[3]))}
	// 위치를 받지 못한 기기는 (0, 0)을 적는다.
	if point.Valid() && point != (domain.Point{}) {
		capture.Location = &point
	}
	if camera := strings.TrimSpace(exifString(root[0x010f]) + " " + exifString(root[0x0110])); camera != "" {
		capture.Camera = &camera
	}
	capture.Raw, _ = json.Marshal(map[string]any{"orientation": capture.Orientation, "date_time_original": date, "offset_time_original": offset})
	return capture
}
