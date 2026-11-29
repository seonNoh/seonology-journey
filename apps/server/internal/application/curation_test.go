package application

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

func curationPhotos(day domain.ID, n int, primary func(int) bool, start time.Time) []domain.MediaItem {
	items := make([]domain.MediaItem, 0, n)
	for i := range n {
		taken := start.Add(time.Duration(i) * time.Minute)
		d := day
		items = append(items, domain.MediaItem{ID: domain.ID(uuid.New()), DayID: &d, TakenAt: &taken, IsGroupPrimary: primary(i)})
	}
	return items
}

func TestCurationCandidatesKeepsOnlyGroupPrimary(t *testing.T) {
	day := domain.ID(uuid.New())
	photos := curationPhotos(day, 1500, func(i int) bool { return i%2 == 0 }, time.Unix(0, 0))
	got := curationCandidates(photos, 1000)
	if len(got) != 750 {
		t.Fatalf("len = %d, want 750", len(got))
	}
	for _, item := range got {
		if !item.IsGroupPrimary {
			t.Fatal("non-primary photo selected")
		}
	}
}

func TestCurationCandidatesSplitsByDay(t *testing.T) {
	all := func(int) bool { return true }
	dayA, dayB, dayC := domain.ID(uuid.New()), domain.ID(uuid.New()), domain.ID(uuid.New())
	base := time.Date(2026, 2, 18, 0, 0, 0, 0, time.UTC)
	var photos []domain.MediaItem
	photos = append(photos, curationPhotos(dayA, 1200, all, base)...)
	photos = append(photos, curationPhotos(dayB, 600, all, base.Add(24*time.Hour))...)
	photos = append(photos, curationPhotos(dayC, 3, all, base.Add(48*time.Hour))...)
	noDay := curationPhotos(dayA, 1, all, base)
	noDay[0].DayID = nil
	photos = append(photos, noDay...)

	got := curationCandidates(photos, 1000)
	if len(got) != 1000 {
		t.Fatalf("len = %d, want 1000", len(got))
	}
	perDay := map[domain.ID]int{}
	seen := map[domain.ID]bool{}
	for _, item := range got {
		if seen[item.ID] {
			t.Fatal("duplicate photo selected")
		}
		seen[item.ID] = true
		if item.DayID != nil {
			perDay[*item.DayID]++
		}
	}
	// 1,804장 중 1,000장: 일차별 비율은 1200:600:3:1이다.
	if perDay[dayA] < 664 || perDay[dayA] > 666 || perDay[dayB] < 332 || perDay[dayB] > 334 || perDay[dayC] < 1 || perDay[dayC] > 2 {
		t.Fatalf("per-day quota = A %d, B %d, C %d", perDay[dayA], perDay[dayB], perDay[dayC])
	}
}

func TestCurationCandidatesUnderLimitReturnsAllPrimary(t *testing.T) {
	day := domain.ID(uuid.New())
	photos := curationPhotos(day, 300, func(int) bool { return true }, time.Unix(0, 0))
	if got := curationCandidates(photos, 1000); len(got) != 300 {
		t.Fatalf("len = %d, want 300", len(got))
	}
}
