package media

import (
	"encoding/binary"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// tiff는 촬영 시각, 시차, 위치, 방향을 적은 EXIF 블록이다. 빈 값은 적지 않는다.
func tiff(date, offset string, at *domain.Point) []byte {
	order := binary.LittleEndian
	type field struct {
		tag, kind uint16
		count     uint32
		data      []byte
	}
	text := func(tag uint16, value string) field {
		return field{tag, 2, uint32(len(value) + 1), append([]byte(value), 0)}
	}
	out := append([]byte("II"), 42, 0, 8, 0, 0, 0)
	// write는 폴더 하나를 쓴다. pointers는 다음 폴더의 위치를 나중에 적을 자리이다.
	write := func(fields []field) map[uint16]int {
		pointers := map[uint16]int{}
		start := len(out)
		out = order.AppendUint16(out, uint16(len(fields)))
		out = append(out, make([]byte, 12*len(fields)+4)...)
		for i, f := range fields {
			entry := start + 2 + 12*i
			order.PutUint16(out[entry:], f.tag)
			order.PutUint16(out[entry+2:], f.kind)
			order.PutUint32(out[entry+4:], f.count)
			if len(f.data) <= 4 {
				copy(out[entry+8:], f.data)
				pointers[f.tag] = entry + 8
				continue
			}
			order.PutUint32(out[entry+8:], uint32(len(out)))
			out = append(out, f.data...)
		}
		return pointers
	}
	root := []field{{0x0112, 3, 1, []byte{6, 0}}, text(0x0110, "Galaxy S25"), {0x8769, 4, 1, make([]byte, 4)}}
	if at != nil {
		root = append(root, field{0x8825, 4, 1, make([]byte, 4)})
	}
	pointers := write(root)
	var exif []field
	if date != "" {
		exif = append(exif, text(0x9003, date))
	}
	if offset != "" {
		exif = append(exif, text(0x9011, offset))
	}
	order.PutUint32(out[pointers[0x8769]:], uint32(len(out)))
	write(exif)
	if at != nil {
		rational := func(value float64) []byte {
			data := order.AppendUint32(nil, uint32(value*1e6+0.5))
			data = order.AppendUint32(data, 1e6)
			return append(data, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0)
		}
		order.PutUint32(out[pointers[0x8825]:], uint32(len(out)))
		write([]field{text(1, "N"), {2, 5, 3, rational(at.Lat)}, text(3, "E"), {4, 5, 3, rational(at.Lng)}})
	}
	return out
}

func TestReadEXIF(t *testing.T) {
	point := domain.Point{Lat: 35.5, Lng: 139.5}
	capture := ReadEXIF(append([]byte("Exif\x00\x00"), tiff("2026:11:03 10:00:00", "+09:00", &point)...))
	if capture.Floating || capture.Offset == nil || *capture.Offset != 9*3600 || !capture.TakenAt.Equal(time.Date(2026, 11, 3, 1, 0, 0, 0, time.UTC)) ||
		capture.Location == nil || *capture.Location != point || *capture.Camera != "Galaxy S25" || capture.Orientation != 6 {
		t.Fatalf("%+v", capture)
	}
	if capture := ReadEXIF(tiff("2026:11:03 10:00:00", "", nil)); !capture.Floating || capture.Offset != nil || capture.Location != nil {
		t.Errorf("시차가 없는 시각: %+v", capture)
	}
	if capture := ReadEXIF(tiff("0000:00:00 00:00:00", "+09:00", &domain.Point{})); capture.TakenAt != nil || capture.Location != nil {
		t.Errorf("비어 있는 값: %+v", capture)
	}
	for _, raw := range [][]byte{nil, []byte("II"), []byte("XX*\x00\x08\x00\x00\x00"), tiff("2026:11:03 10:00:00", "", nil)[:40]} {
		if capture := ReadEXIF(raw); capture.TakenAt != nil || capture.Orientation < 1 {
			t.Errorf("잘린 블록: %+v", capture)
		}
	}
}

func TestCaptureZone(t *testing.T) {
	utc := func(hour int) time.Time { return time.Date(2026, 11, 3, hour, 0, 0, 0, time.UTC) }
	for name, test := range map[string]struct {
		date, offset string
		area         string
		zones        []string
		at           time.Time
		zone         string
		on           domain.Date
	}{
		"위치의 지역":         {"2026:11:03 10:00:00", "+09:00", "Asia/Tokyo", []string{"Asia/Seoul"}, utc(1), "Asia/Tokyo", "2026-11-03"},
		"시차가 다른 위치의 지역":  {"2026:11:03 20:00:00", "+01:00", "Asia/Tokyo", []string{"Europe/Paris"}, utc(19), "Asia/Tokyo", "2026-11-04"},
		"여행":             {"2026:11:03 10:00:00", "", "", []string{"Asia/Seoul", "Europe/Paris"}, utc(1), "Asia/Seoul", "2026-11-03"},
		"시차가 맞는 시간대":     {"2026:11:03 10:00:00", "+01:00", "", []string{"Asia/Tokyo", "Europe/Paris"}, utc(9), "Europe/Paris", "2026-11-03"},
		"시차가 맞는 시간대가 없음": {"2026:11:03 10:00:00", "+07:00", "", []string{"Asia/Tokyo"}, utc(3), "Etc/GMT-7", "2026-11-03"},
		"UTC":            {"2026:11:03 10:00:00", "+00:00", "", []string{"Asia/Tokyo"}, utc(10), "Etc/UTC", "2026-11-03"},
		"30분 시차":         {"2026:11:03 10:30:00", "+05:30", "", []string{"Asia/Tokyo"}, utc(5), "Asia/Tokyo", "2026-11-03"},
		"이름이 아닌 값은 건너뜀":  {"2026:11:03 10:00:00", "+09:00", "", []string{"+09:00", "Local", "", "Asia/Seoul"}, utc(1), "Asia/Seoul", "2026-11-03"},
		"쓸 수 있는 값이 없음":   {"2026:11:03 10:00:00", "", "", nil, utc(1), "Asia/Tokyo", "2026-11-03"},
	} {
		t.Run(name, func(t *testing.T) {
			var item domain.MediaItem
			ReadEXIF(tiff(test.date, test.offset, nil)).Apply(&item, test.area, test.zones...)
			if !item.TakenAt.Equal(test.at) || *item.TakenTZ != test.zone || *item.TakenOn != test.on {
				t.Fatalf("%s %s %s", item.TakenAt, *item.TakenTZ, *item.TakenOn)
			}
		})
	}
}

// 4단계까지의 사진은 시간대에 「+09:00」이 저장되어 있다.
func TestCaptureKeepsStoredTime(t *testing.T) {
	at, stored := time.Date(2026, 11, 3, 1, 0, 0, 0, time.UTC), "+09:00"
	item := domain.MediaItem{TakenAt: &at, TakenTZ: &stored}
	Capture{}.Apply(&item, "", "Europe/Paris", "Asia/Seoul")
	if !item.TakenAt.Equal(at) || *item.TakenTZ != "Asia/Seoul" || *item.TakenOn != "2026-11-03" {
		t.Fatalf("%s %s %s", item.TakenAt, *item.TakenTZ, *item.TakenOn)
	}
	item = domain.MediaItem{}
	if (Capture{}).Apply(&item, "Asia/Tokyo"); item.TakenAt != nil || item.TakenTZ != nil || item.TakenOn != nil {
		t.Fatal("촬영 시각이 없는 사진에 시간대를 적었다")
	}
}
