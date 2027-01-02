package media

import (
	"fmt"
	"strings"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	mediafile "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/media"
)

// Capture는 파일에서 읽은 촬영 정보이다. 없는 값은 비어 있다.
type Capture struct {
	// TakenAt은 촬영 시각이다. Floating이면 시차 없이 적힌 현지 시각이며 시간대가 UTC로 채워져 있다.
	TakenAt  *time.Time
	Floating bool
	// Offset은 파일에 적힌 시차의 초이다.
	Offset      *int
	Location    *domain.Point
	Camera      *string
	Orientation int
	// Raw는 media_items.exif_raw에 더할 값이다. 위치는 넣지 않는다.
	Raw []byte
}

// videoCapture는 동영상에서 읽은 촬영 정보이다. 시차가 없는 시각은 UTC이다.
func videoCapture(info mediafile.VideoInfo) Capture {
	capture := Capture{TakenAt: info.TakenAt, Location: (*domain.Point)(info.Location)}
	if info.TakenAt != nil && info.HasOffset {
		_, offset := info.TakenAt.Zone()
		capture.Offset = &offset
	}
	return capture
}

// Apply는 촬영 정보를 item에 채운다. 파일에 없는 값은 item의 값을 그대로 둔다.
//
// 시간대는 위치의 지역인 area, zones의 순서로 정한다. 파일에 시차가 있으면 그 시각의 시차가 같은 zones만 쓰고,
// 맞는 것이 없으면 시차가 같은 Etc 지역을 쓴다. 위치의 지역은 카메라의 시차보다 정확하므로 시차가 달라도 쓴다.
func (c Capture) Apply(item *domain.MediaItem, area string, zones ...string) {
	if c.Location != nil {
		item.Geom = c.Location
	}
	if c.Camera != nil {
		item.CameraMakeModel = c.Camera
	}
	if c.Raw != nil {
		item.ExifRaw = c.Raw
	}
	at, offset, floating := c.TakenAt, c.Offset, c.Floating
	if at == nil {
		if at, floating = item.TakenAt, false; at == nil {
			return
		}
		offset = storedOffset(item.TakenTZ)
	}
	name, zone := captureZone(area, zones, *at, offset)
	moment := at.UTC()
	if floating {
		moment = time.Date(at.Year(), at.Month(), at.Day(), at.Hour(), at.Minute(), at.Second(), at.Nanosecond(), zone).UTC()
	}
	on := domain.Date(moment.In(zone).Format(time.DateOnly))
	item.TakenAt, item.TakenTZ, item.TakenOn = &moment, &name, &on
}

// storedOffset은 4단계까지 taken_tz에 저장한 「+09:00」의 시차이다. 지역 이름이면 nil이다.
func storedOffset(zone *string) *int {
	if zone == nil {
		return nil
	}
	return parseOffset(*zone)
}

func parseOffset(text string) *int {
	at, err := time.Parse("-07:00", text)
	if err != nil {
		return nil
	}
	_, offset := at.Zone()
	return &offset
}

// fallbackZone은 쓸 수 있는 시간대가 하나도 없을 때의 값이다. 등록 날짜도 일본 시각을 쓴다.
const fallbackZone = "Asia/Tokyo"

func captureZone(area string, zones []string, at time.Time, offset *int) (string, *time.Location) {
	if zone, ok := region(area); ok {
		return area, zone
	}
	first := fallbackZone
	for i := len(zones) - 1; i >= 0; i-- {
		if _, ok := region(zones[i]); ok {
			first = zones[i]
		}
	}
	if offset != nil {
		for _, name := range zones {
			if zone, ok := region(name); ok {
				if _, found := at.In(zone).Zone(); found == *offset {
					return name, zone
				}
			}
		}
		if *offset%3600 == 0 {
			// 이름의 부호는 시차와 반대이다. Etc/GMT-9가 UTC+9이다.
			name := fmt.Sprintf("Etc/GMT%+d", -*offset/3600)
			if *offset == 0 {
				name = "Etc/UTC"
			}
			if zone, ok := region(name); ok {
				return name, zone
			}
		}
	}
	zone, ok := region(first)
	if !ok {
		return "UTC", time.UTC
	}
	return first, zone
}

// region은 IANA 이름만 받는다. 「+09:00」과 서버의 시간대를 뜻하는 이름은 쓰지 않는다.
func region(name string) (*time.Location, bool) {
	if name == "" || name == "Local" || strings.HasPrefix(name, "+") || strings.HasPrefix(name, "-") {
		return nil, false
	}
	zone, err := time.LoadLocation(name)
	return zone, err == nil
}

// areaZone은 시·군·구가 있는 나라의 시간대이다. 두 나라 모두 시간대가 하나이다.
func areaZone(country domain.CountryCode) string {
	switch country {
	case domain.CountryJP:
		return "Asia/Tokyo"
	case domain.CountryKR:
		return "Asia/Seoul"
	}
	return ""
}
