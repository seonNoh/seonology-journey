package media

import (
	"slices"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

var cleanupStart = time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)

// cleanupPhoto는 서로 10분씩 떨어져 어떤 묶음에도 들지 않는 사진이다.
func cleanupPhoto(n byte, change func(*CleanupPhoto)) CleanupPhoto {
	trip, hash, sharpness := libraryID(200), uint64(0), float32(100+int(n))
	at := cleanupStart.Add(time.Duration(n) * 10 * time.Minute)
	photo := CleanupPhoto{ID: libraryID(n), TripID: &trip, Type: domain.MediaPhoto, TakenAt: &at, SortAt: at, ByteSize: 10, Pixels: 100,
		DHash: &hash, Sharpness: &sharpness, Primary: true}
	if change != nil {
		change(&photo)
	}
	return photo
}

func (p *CleanupPhoto) at(offset time.Duration) {
	at := cleanupStart.Add(offset)
	p.TakenAt, p.SortAt = &at, at
}

func TestPlanCleanup(t *testing.T) {
	burst, blurred := libraryID(100), float32(1)
	hash := func(value uint64) func(*CleanupPhoto) { return func(p *CleanupPhoto) { p.DHash = &value } }
	photos := []CleanupPhoto{
		// 연속 사진. 가장 흐리고 해시도 같지만 다른 묶음에 다시 나오지 않는다.
		cleanupPhoto(1, func(p *CleanupPhoto) { p.BurstID = &burst; p.at(0) }),
		cleanupPhoto(2, func(p *CleanupPhoto) { p.BurstID, p.Primary, p.Sharpness = &burst, false, &blurred; p.at(time.Second) }),
		cleanupPhoto(3, func(p *CleanupPhoto) { p.BurstID, p.Primary, p.Favorite = &burst, false, true; p.at(2 * time.Second) }),
		// 형식만 다른 사진. 화소가 많은 5를 남긴다.
		cleanupPhoto(4, func(p *CleanupPhoto) { hash(0)(p); p.at(time.Hour) }),
		cleanupPhoto(5, func(p *CleanupPhoto) { hash(0b111111)(p); p.Pixels = 200; p.at(time.Hour + 2*time.Second) }),
		// 7비트가 다르거나 2초를 넘으면 다른 사진이다.
		cleanupPhoto(6, func(p *CleanupPhoto) { hash(0b1111111)(p); p.at(time.Hour) }),
		cleanupPhoto(7, func(p *CleanupPhoto) { hash(0)(p); p.at(time.Hour + 2*time.Second + time.Millisecond) }),
		// 큰 동영상
		cleanupPhoto(8, func(p *CleanupPhoto) { p.Type, p.ByteSize = domain.MediaVideo, LargeVideoBytes }),
		cleanupPhoto(9, func(p *CleanupPhoto) { p.Type, p.ByteSize = domain.MediaVideo, LargeVideoBytes-1 }),
		cleanupPhoto(70, func(p *CleanupPhoto) { p.Type, p.ByteSize = domain.MediaVideo, LargeVideoBytes }),
		cleanupPhoto(71, func(p *CleanupPhoto) { p.Type, p.ByteSize, p.TripID = domain.MediaVideo, LargeVideoBytes, nil }),
		cleanupPhoto(10, func(p *CleanupPhoto) { p.Type, p.ByteSize, p.Favorite = domain.MediaVideo, LargeVideoBytes, true }),
	}
	// 사진 60장의 5%는 3장이다. 가장 흐린 2는 연속 사진이고, 12는 즐겨찾기이므로 11만 남는다.
	for n := byte(11); n <= 63; n++ {
		photos = append(photos, cleanupPhoto(n, func(p *CleanupPhoto) {
			if n <= 12 {
				sharpness := float32(n)
				p.Sharpness, p.Favorite = &sharpness, n == 12
			}
		}))
	}
	slices.Reverse(photos)
	plans := planCleanup(photos)
	want := []struct {
		kind CleanupKind
		ids  []byte
		keep []byte
		size int64
	}{{CleanupBurst, []byte{1, 2, 3}, []byte{1, 3}, 10}, {CleanupDuplicate, []byte{4, 5}, []byte{5}, 10},
		{CleanupBlurry, []byte{11}, nil, 10}, {CleanupLargeVideo, []byte{71}, nil, LargeVideoBytes}, {CleanupLargeVideo, []byte{8, 70}, nil, 2 * LargeVideoBytes}}
	if len(plans) != len(want) {
		t.Fatalf("묶음 %d개: %+v", len(plans), plans)
	}
	seen := map[domain.ID]bool{}
	for i, plan := range plans {
		if plan.kind != want[i].kind || !sameIDs(idsOf(plan.photos), want[i].ids...) || !sameIDs(plan.keep, want[i].keep...) || plan.byteSize != want[i].size {
			t.Errorf("%d번째 묶음 %s %v 남김 %v 크기 %d", i, plan.kind, idsOf(plan.photos), plan.keep, plan.byteSize)
		}
		for _, photo := range plan.photos {
			if seen[photo.ID] {
				t.Errorf("%s가 두 번 나온다", photo.ID)
			}
			seen[photo.ID] = true
		}
	}
}

func TestPlanCleanupEdges(t *testing.T) {
	burst, other := libraryID(100), libraryID(201)
	at := func(offset time.Duration, change func(*CleanupPhoto)) func(*CleanupPhoto) {
		return func(p *CleanupPhoto) {
			p.at(offset)
			if change != nil {
				change(p)
			}
		}
	}
	for name, photos := range map[string][]CleanupPhoto{
		"빈 목록":      nil,
		"모두 남길 묶음":  {cleanupPhoto(1, at(0, func(p *CleanupPhoto) { p.BurstID = &burst })), cleanupPhoto(2, at(0, func(p *CleanupPhoto) { p.BurstID, p.Primary, p.Locked = &burst, false, true }))},
		"한 장 남은 묶음": {cleanupPhoto(1, func(p *CleanupPhoto) { p.BurstID = &burst })},
		"다른 여행":     {cleanupPhoto(1, at(0, nil)), cleanupPhoto(2, at(0, func(p *CleanupPhoto) { p.TripID = &other }))},
		"촬영 시각 없음":  {cleanupPhoto(1, func(p *CleanupPhoto) { p.TakenAt = nil }), cleanupPhoto(2, func(p *CleanupPhoto) { p.TakenAt = nil })},
	} {
		if plans := planCleanup(photos); len(plans) != 0 {
			t.Errorf("%s: %+v", name, plans)
		}
	}
	// 대표가 지워진 묶음에서는 가장 선명한 사진을 남긴다.
	plans := planCleanup([]CleanupPhoto{cleanupPhoto(1, func(p *CleanupPhoto) { p.BurstID, p.Primary = &burst, false }),
		cleanupPhoto(2, func(p *CleanupPhoto) { p.BurstID, p.Primary = &burst, false })})
	if len(plans) != 1 || !sameIDs(plans[0].keep, 2) {
		t.Errorf("대표가 없는 묶음 %+v", plans)
	}
}
