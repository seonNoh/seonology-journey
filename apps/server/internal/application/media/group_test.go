package media

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

func burstItems(start time.Time, seconds ...int) []domain.MediaItem {
	items := make([]domain.MediaItem, len(seconds))
	for i, second := range seconds {
		at, sharpness, score := start.Add(time.Duration(second)*time.Second), float32(10-i), float32(.5)
		items[i] = domain.MediaItem{ID: domain.ID(uuid.Must(uuid.NewV7())), MediaType: domain.MediaPhoto, TakenAt: &at, Sharpness: &sharpness, AIScore: &score,
			Embedding: &domain.Embedding{1}, IsGroupPrimary: true}
	}
	return items
}

// apply는 바뀐 값을 반영한다.
func apply(t *testing.T, items []domain.MediaItem) int {
	t.Helper()
	marks, err := groupMarks(items)
	if err != nil {
		t.Fatal(err)
	}
	for _, mark := range marks {
		for i := range items {
			if items[i].ID == mark.ID {
				items[i].BurstGroupID, items[i].IsGroupPrimary = mark.GroupID, mark.Primary
			}
		}
	}
	return len(marks)
}

func TestGroupSpan(t *testing.T) {
	items := burstItems(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), 0, 12, 24, 36, 48, 60, 72, 200)
	apply(t, items)
	for i, item := range items {
		switch {
		case i <= 5 && (item.BurstGroupID == nil || *item.BurstGroupID != items[0].ID || item.IsGroupPrimary != (i == 0)),
			i > 5 && (item.BurstGroupID != nil || !item.IsGroupPrimary):
			t.Errorf("%d번째 사진의 묶음 %v, 대표 %v", i, item.BurstGroupID, item.IsGroupPrimary)
		}
	}
	if changed := apply(t, items); changed != 0 {
		t.Errorf("다시 계산하면 %d장이 바뀐다", changed)
	}
}

func TestGroupPrimary(t *testing.T) {
	start := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	score := func(value float32) *float32 { return &value }
	for name, tc := range map[string]struct {
		change  func([]domain.MediaItem)
		primary []bool
	}{
		"가장 선명한 사진": {func([]domain.MediaItem) {}, []bool{true, false, false}},
		"고른 대표":     {func(p []domain.MediaItem) { p[2].PrimaryLocked = true }, []bool{false, false, true}},
		"고른 대표 둘":   {func(p []domain.MediaItem) { p[1].PrimaryLocked, p[2].PrimaryLocked = true, true }, []bool{false, true, true}},
		"즐겨찾기":      {func(p []domain.MediaItem) { p[1].IsFavorite = true }, []bool{false, true, false}},
		"얼굴": {func(p []domain.MediaItem) {
			p[0].FaceScore, p[1].FaceScore, p[2].FaceScore = score(0), score(1), score(0)
			p[1].AIScore = score(.8)
		}, []bool{false, true, false}},
		"얼굴 값 누락": {func(p []domain.MediaItem) {
			p[0].FaceScore, p[1].FaceScore = score(0), score(1)
			p[1].AIScore = score(.8)
		}, []bool{true, false, false}},
	} {
		t.Run(name, func(t *testing.T) {
			items := burstItems(start, 0, 1, 2)
			tc.change(items)
			apply(t, items)
			for i, item := range items {
				if item.BurstGroupID == nil || item.IsGroupPrimary != tc.primary[i] {
					t.Errorf("%d번째 사진의 묶음 %v, 대표 %v", i, item.BurstGroupID, item.IsGroupPrimary)
				}
			}
		})
	}
}

func TestConnected(t *testing.T) {
	day := time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	items := burstItems(day, -100, -20, -10, 5, 86_399, 86_405, 86_500)
	if got := connected(items, day, day.AddDate(0, 0, 1)); len(got) != 5 || got[0].ID != items[1].ID || got[4].ID != items[5].ID {
		t.Errorf("남은 사진 %d장", len(got))
	}
	if got := connected(items[:3], day, day.AddDate(0, 0, 1)); got != nil {
		t.Errorf("그 날짜의 사진이 없는데 %d장", len(got))
	}
}
