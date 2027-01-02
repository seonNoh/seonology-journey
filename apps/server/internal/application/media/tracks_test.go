package media

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/place"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// Google 문서의 예시이다.
func TestPolyline(t *testing.T) {
	const text = "_p~iF~ps|U_ulLnnqC_mqNvxq`@"
	want := []place.Point{{Lat: 38.5, Lng: -120.2}, {Lat: 40.7, Lng: -120.95}, {Lat: 43.252, Lng: -126.453}}
	line, ok := decodeLine(text)
	if !ok || len(line) != len(want) {
		t.Fatalf("좌표 %v %v", line, ok)
	}
	for i := range want {
		if math.Abs(line[i].Lat-want[i].Lat) > 1e-9 || math.Abs(line[i].Lng-want[i].Lng) > 1e-9 {
			t.Errorf("좌표 %v, 예상 %v", line[i], want[i])
		}
	}
	if got := encodeLine(line); got != text {
		t.Errorf("선 %q", got)
	}
	edge := []place.Point{{Lat: -90, Lng: 180}, {Lat: 90, Lng: -180}, {}}
	if got, ok := decodeLine(encodeLine(edge)); !ok || got[0] != edge[0] || got[1] != edge[1] || got[2] != edge[2] {
		t.Errorf("경계 %v %v", got, ok)
	}
	for name, broken := range map[string]string{
		"잘림": text[:len(text)-1], "위도만": "_p~iF", "다른 문자": "_p~iF\n", "범위 밖": encodeLine([]place.Point{{Lat: 91}}),
		"너무 긴 값": strings.Repeat("~", 9) + "?", "한글": "가나",
	} {
		if got, ok := decodeLine(broken); ok {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestMetersToLine(t *testing.T) {
	center := place.Point{Lat: 10, Lng: 20}
	for name, test := range map[string]struct {
		center, a, b place.Point
		want         float64
	}{
		"선의 가운데":   {center, place.Point{Lat: 10.01, Lng: 19.9}, place.Point{Lat: 10.01, Lng: 20.1}, 1112},
		"선의 끝":     {center, place.Point{Lat: 10.01, Lng: 20}, place.Point{Lat: 10.05, Lng: 20}, 1112},
		"길이가 0":    {center, place.Point{Lat: 10.01, Lng: 20}, place.Point{Lat: 10.01, Lng: 20}, 1112},
		"날짜 변경선":   {place.Point{Lat: 0, Lng: 180}, place.Point{Lat: 0.01, Lng: 179.9}, place.Point{Lat: 0.01, Lng: -179.9}, 1112},
		"변경선의 반대편": {place.Point{Lat: 0, Lng: 0}, place.Point{Lat: 0.01, Lng: 179.9}, place.Point{Lat: 0.01, Lng: -179.9}, 19_000_000},
	} {
		got := metersToLine(test.center, test.a, test.b)
		if test.want < 1e6 && math.Abs(got-test.want) > 2 || test.want >= 1e6 && got < test.want {
			t.Errorf("%s: %.1fm, 예상 %.1fm", name, got, test.want)
		}
	}
}

// memoryTracks는 DB의 유일성 조건을 흉내 낸다.
type memoryTracks struct {
	zones  []place.Zone
	saved  []TrackInput
	asked  string
	locked bool
	err    error
}

func (m *memoryTracks) WithinTx(ctx context.Context, run func(context.Context) error) error {
	return run(ctx)
}

func (m *memoryTracks) LockTrip(context.Context, domain.ID) error { m.locked = true; return m.err }

func (m *memoryTracks) PrivateZones(_ context.Context, userSub string) ([]place.Zone, error) {
	m.asked = userSub
	return m.zones, nil
}

func (m *memoryTracks) InsertTracks(_ context.Context, _ string, _ domain.ID, tracks []TrackInput) error {
next:
	for _, track := range tracks {
		for _, saved := range m.saved {
			if saved.ID == track.ID || saved.StartedAt.Equal(track.StartedAt) {
				continue next
			}
		}
		m.saved = append(m.saved, track)
	}
	return nil
}

func (m *memoryTracks) ListTracks(context.Context, domain.ID, ports.PageRequest) (ports.Page[Track], error) {
	return ports.Page[Track]{}, nil
}

func trackID(n byte) domain.ID { return domain.ID{0x01, 0x94, 0, 0, 0, 0, 0x70, 0, 0x80, 15: n} }

// eastward는 위도 10도에서 동쪽으로 0.01도(약 1,095m)씩 가는 길이다.
func eastward(from, to int) []place.Point {
	var line []place.Point
	for i := from; i <= to; i++ {
		line = append(line, place.Point{Lat: 10, Lng: 20 + float64(i)/100})
	}
	return line
}

func TestUploadTracksLeavesOutPrivateZones(t *testing.T) {
	began := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	track := TrackInput{ID: trackID(1), Mode: "walk", StartedAt: began, EndedAt: began.Add(100 * time.Minute), Polyline: encodeLine(eastward(0, 10)), DistanceM: 11000}
	at := func(lng float64, radius float64) place.Zone {
		return place.Zone{Center: place.Point{Lat: 10, Lng: lng}, RadiusM: radius}
	}
	type part struct{ from, to int } // 남은 점의 번호
	for name, test := range map[string]struct {
		zones []place.Zone
		want  []part
	}{
		"구역 없음":       {nil, []part{{0, 10}}},
		"먼 구역":        {[]place.Zone{at(21, 2000)}, []part{{0, 10}}},
		"시작점":         {[]place.Zone{at(20, 200)}, []part{{1, 10}}},
		"끝점":          {[]place.Zone{at(20.1, 200)}, []part{{0, 9}}},
		"가운데 점":       {[]place.Zone{at(20.05, 200)}, []part{{0, 4}, {6, 10}}},
		"점 사이를 지나는 선": {[]place.Zone{at(20.055, 200)}, []part{{0, 5}, {6, 10}}},
		"두 구역":        {[]place.Zone{at(20.02, 200), at(20.075, 200)}, []part{{0, 1}, {3, 7}, {8, 10}}},
		"한 점만 남음":     {[]place.Zone{at(20.01, 200), at(20.03, 200)}, []part{{4, 10}}},
		"모두 안":        {[]place.Zone{at(20.05, 20000)}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			store := &memoryTracks{zones: test.zones}
			service := &Tracks{Tx: store, Store: store}
			for range 2 { // 다시 보내도 늘지 않아야 한다.
				if err := service.UploadTracks(t.Context(), "sub-a", trackID(9), []TrackInput{track}); err != nil {
					t.Fatal(err)
				}
			}
			if store.asked != "sub-a" || !store.locked {
				t.Errorf("구역을 읽은 사람 %q, 여행 잠금 %v", store.asked, store.locked)
			}
			if len(store.saved) != len(test.want) {
				t.Fatalf("저장한 구간 %d개, 예상 %d개: %+v", len(store.saved), len(test.want), store.saved)
			}
			seen := map[domain.ID]bool{}
			for i, want := range test.want {
				got := store.saved[i]
				if got.Polyline != encodeLine(eastward(want.from, want.to)) {
					t.Errorf("%d번 구간의 선이 다르다", i)
				}
				if !got.ID.Valid() || seen[got.ID] {
					t.Errorf("%d번 구간의 번호 %v", i, got.ID)
				}
				seen[got.ID] = true
				start, end := began.Add(time.Duration(want.from)*10*time.Minute), began.Add(time.Duration(want.to)*10*time.Minute)
				if got.StartedAt.Sub(start).Abs() > time.Second || got.EndedAt.Sub(end).Abs() > time.Second || got.Mode != "walk" {
					t.Errorf("%d번 구간 %v~%v, 예상 %v~%v", i, got.StartedAt, got.EndedAt, start, end)
				}
				if whole := want == (part{0, 10}); whole && got != track || !whole && math.Abs(float64(got.DistanceM)-1095*float64(want.to-want.from)) > 10 {
					t.Errorf("%d번 구간 %+v", i, got)
				}
				line, _ := decodeLine(got.Polyline)
				for _, point := range line {
					if place.InZone(point, test.zones) {
						t.Errorf("구역 안의 점 %v", point)
					}
				}
			}
		})
	}
}

func TestUploadTracksChecksInput(t *testing.T) {
	began := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	good := TrackInput{ID: trackID(1), Mode: "car", StartedAt: began, EndedAt: began, Polyline: encodeLine(eastward(0, 1))}
	store := new(memoryTracks)
	service := &Tracks{Tx: store, Store: store}
	for name, change := range map[string]func(*TrackInput){
		"방법": func(v *TrackInput) { v.Mode = "plane" }, "번호": func(v *TrackInput) { v.ID = domain.ID{} },
		"시각": func(v *TrackInput) { v.EndedAt = began.Add(-1) }, "시작 없음": func(v *TrackInput) { v.StartedAt = time.Time{} },
		"거리": func(v *TrackInput) { v.DistanceM = -1 }, "점 하나": func(v *TrackInput) { v.Polyline = encodeLine(eastward(0, 0)) },
		"빈 선": func(v *TrackInput) { v.Polyline = "" }, "깨진 선": func(v *TrackInput) { v.Polyline = "~" },
	} {
		bad := good
		change(&bad)
		if err := service.UploadTracks(t.Context(), "sub-a", trackID(9), []TrackInput{good, bad}); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := service.UploadTracks(t.Context(), "sub-a", trackID(9), nil); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("빈 묶음: %v", err)
	}
	store.err = domain.ErrNotFound
	if err := service.UploadTracks(t.Context(), "sub-a", trackID(9), []TrackInput{good}); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("없는 여행: %v", err)
	}
	if len(store.saved) != 0 {
		t.Errorf("저장한 구간 %+v", store.saved)
	}
	store.err = nil
	if err := service.UploadTracks(t.Context(), "sub-a", trackID(9), []TrackInput{good}); err != nil || len(store.saved) != 1 {
		t.Errorf("움직이지 않은 시각: %v", err)
	}
}
