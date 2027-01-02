package media

import (
	"context"
	"crypto/sha256"
	"fmt"
	"math"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/place"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// TrackStore는 이동 경로의 저장소이다.
type TrackStore interface {
	// LockTrip은 저장하는 동안 여행이 휴지통으로 가지 않게 잠근다. 휴지통에 있거나 없으면 domain.ErrNotFound이다.
	LockTrip(ctx context.Context, tripID domain.ID) error
	PrivateZones(ctx context.Context, userSub string) ([]place.Zone, error)
	// InsertTracks는 같은 번호이거나, 같은 사람의 같은 시작 시각인 구간을 건너뛴다.
	InsertTracks(ctx context.Context, userSub string, tripID domain.ID, tracks []TrackInput) error
	// ListTracks는 시작 시각의 순서이다. 여행이 휴지통에 있거나 없으면 domain.ErrNotFound이다.
	ListTracks(ctx context.Context, tripID domain.ID, page ports.PageRequest) (ports.Page[Track], error)
}

// Tracks는 이동 경로를 저장하고 읽는다. 경로는 두 사람이 함께 본다.
type Tracks struct {
	Tx    ports.TxManager
	Store TrackStore
}

var _ TrackUseCases = (*Tracks)(nil)

func (t *Tracks) ListTracks(ctx context.Context, _ string, tripID domain.ID, page ports.PageRequest) (ports.Page[Track], error) {
	return t.Store.ListTracks(ctx, tripID, page)
}

// UploadTracks는 올린 사람의 기록 제외 구역만 적용한다. 상대의 구역까지 적용하면 끊긴 자리로 상대의 구역을 알 수 있다.
func (t *Tracks) UploadTracks(ctx context.Context, userSub string, tripID domain.ID, tracks []TrackInput) error {
	if userSub == "" || len(tracks) == 0 {
		return fmt.Errorf("%w: 이동 경로", domain.ErrValidation)
	}
	lines := make([][]place.Point, len(tracks))
	for i, track := range tracks {
		line, err := checkTrack(track)
		if err != nil {
			return err
		}
		lines[i] = line
	}
	return t.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := t.Store.LockTrip(ctx, tripID); err != nil {
			return err
		}
		zones, err := t.Store.PrivateZones(ctx, userSub)
		if err != nil {
			return err
		}
		var open []TrackInput
		for i, track := range tracks {
			open = append(open, outsideZones(track, lines[i], zones)...)
		}
		if len(open) == 0 {
			return nil
		}
		return t.Store.InsertTracks(ctx, userSub, tripID, open)
	})
}

func checkTrack(track TrackInput) ([]place.Point, error) {
	line, ok := decodeLine(track.Polyline)
	switch track.Mode {
	case "walk", "transit", "car", "unknown":
	default:
		ok = false
	}
	if !ok || len(line) < 2 || !track.ID.Valid() || track.DistanceM < 0 || track.StartedAt.IsZero() || track.EndedAt.Before(track.StartedAt) {
		return nil, fmt.Errorf("%w: 이동 경로", domain.ErrValidation)
	}
	return line, nil
}

// outsideZones는 구역에 닿는 선을 빼고 남은 부분을 구간으로 나눈다. 점이 모두 밖에 있어도 선이 구역을 지나면 나눈다.
//
// 점마다의 시각은 받지 않으므로 나눈 구간의 시각은 거리의 비율로 정한다.
// 같은 구간을 다시 보내면 번호와 시각이 같으므로 한 번만 저장된다.
func outsideZones(track TrackInput, line []place.Point, zones []place.Zone) []TrackInput {
	along := make([]float64, len(line)) // 시작점에서 각 점까지의 거리(m)
	for i := 1; i < len(line); i++ {
		along[i] = along[i-1] + line[i-1].MetersTo(line[i])
	}
	total, start := along[len(line)-1], 0
	var open []TrackInput
	add := func(end int) { // line[start:end]
		if end-start < 2 {
			return
		}
		part := track
		part.Polyline = encodeLine(line[start:end])
		if end-start < len(line) {
			part.ID = partID(track.ID, len(open))
			part.DistanceM = int(math.Round(along[end-1] - along[start]))
			if total > 0 {
				length := float64(track.EndedAt.Sub(track.StartedAt))
				part.StartedAt = track.StartedAt.Add(time.Duration(length * along[start] / total)).Truncate(time.Microsecond)
				part.EndedAt = track.StartedAt.Add(time.Duration(length * along[end-1] / total)).Truncate(time.Microsecond)
			}
		}
		open = append(open, part)
	}
	for i := 1; i < len(line); i++ {
		if touchesZone(line[i-1], line[i], zones) {
			add(i)
			start = i
		}
	}
	add(len(line))
	return open
}

// partID는 나눈 구간의 번호이다. 첫 구간은 원래 번호를 쓰고, 나머지는 원래 번호와 순서로 정한다.
func partID(id domain.ID, index int) domain.ID {
	if index == 0 {
		return id
	}
	sum := sha256.Sum256(fmt.Appendf(nil, "%s:%d", id, index))
	part := id // 앞의 6바이트는 UUIDv7의 시각이다.
	copy(part[6:], sum[:])
	part[6], part[8] = part[6]&0x0f|0x70, part[8]&0x3f|0x80
	return part
}

// zoneMargin은 좌표의 반올림(1m 이하)과, 구로 계산한 거리와 타원체로 계산한 거리의 차이(1% 이하)만큼 구역을 넓힌다.
func zoneMargin(radius float64) float64 { return radius*1.01 + 1 }

func touchesZone(a, b place.Point, zones []place.Zone) bool {
	for _, zone := range zones {
		wide := []place.Zone{{Center: zone.Center, RadiusM: zoneMargin(zone.RadiusM)}}
		if place.InZone(a, wide) || place.InZone(b, wide) || !(metersToLine(zone.Center, a, b) > wide[0].RadiusM) { // NaN이면 참이어야 한다
			return true
		}
	}
	return false
}

// metersToLine은 center에서 선분 ab까지의 거리이다. center를 원점으로 한 평면에서 계산한다.
func metersToLine(center, a, b place.Point) float64 {
	const degree = 111_195 // 반지름 6,371km인 구의 위도 1도
	shrink := math.Cos(center.Lat * math.Pi / 180)
	ax := math.Remainder(a.Lng-center.Lng, 360)
	bx := ax + math.Remainder(b.Lng-a.Lng, 360) // 날짜 변경선을 지나는 선도 짧은 쪽으로 잇는다.
	ax, bx = ax*shrink*degree, bx*shrink*degree
	ay, by := (a.Lat-center.Lat)*degree, (b.Lat-center.Lat)*degree
	dx, dy := bx-ax, by-ay
	at := 0.0
	if length := dx*dx + dy*dy; length > 0 {
		at = min(max(-(ax*dx+ay*dy)/length, 0), 1)
	}
	return math.Hypot(ax+at*dx, ay+at*dy)
}

// lineScale은 Google Encoded Polyline의 소수점 다섯째 자리이다.
// https://developers.google.com/maps/documentation/utilities/polylinealgorithm
const lineScale = 1e5

func decodeLine(text string) ([]place.Point, bool) {
	var line []place.Point
	var at [2]int64 // 위도, 경도
	for i := 0; i < len(text); {
		for axis := range at {
			var value int64
			for shift := 0; ; shift += 5 {
				if i >= len(text) || text[i] < 63 || text[i] > 126 || shift > 30 {
					return nil, false
				}
				chunk := int64(text[i] - 63)
				i++
				value |= chunk & 0x1f << shift
				if chunk < 0x20 {
					break
				}
			}
			at[axis] += value>>1 ^ -(value & 1)
		}
		point := domain.Point{Lat: float64(at[0]) / lineScale, Lng: float64(at[1]) / lineScale}
		if !point.Valid() {
			return nil, false
		}
		line = append(line, place.Point(point))
	}
	return line, true
}

func encodeLine(line []place.Point) string {
	var text []byte
	var last [2]int64
	for _, point := range line {
		for axis, degrees := range [2]float64{point.Lat, point.Lng} {
			at := int64(math.Round(degrees * lineScale))
			step := at - last[axis]
			last[axis] = at
			value := step<<1 ^ step>>63
			for value >= 0x20 {
				text = append(text, byte(value&0x1f|0x20)+63)
				value >>= 5
			}
			text = append(text, byte(value)+63)
		}
	}
	return string(text)
}
