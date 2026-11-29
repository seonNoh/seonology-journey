package application

import (
	"sort"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// curationMinPhotos는 여정 종료 후 하이라이트 선별을 실행하는 최소 사진 수이다(설계서 6.6).
const curationMinPhotos = 200

// curationCandidates는 선별 작업에 보낼 사진을 고른다.
// 연사·중복 묶음의 대표 컷만 남기고, 그래도 limit를 넘으면 일차별 사진 수에 비례해
// 각 일차에서 촬영 시각 순으로 고르게 뽑아 limit장에 맞춘다.
func curationCandidates(photos []domain.MediaItem, limit int) []domain.MediaItem {
	var primary []domain.MediaItem
	for _, item := range photos {
		if item.IsGroupPrimary {
			primary = append(primary, item)
		}
	}
	if len(primary) <= limit {
		return primary
	}

	days := make(map[string][]domain.MediaItem)
	var keys []string
	for _, item := range primary {
		key := ""
		if item.DayID != nil {
			key = item.DayID.String()
		}
		if _, ok := days[key]; !ok {
			keys = append(keys, key)
		}
		days[key] = append(days[key], item)
	}
	sort.Strings(keys)
	for _, key := range keys {
		sortByTakenAt(days[key])
	}

	quota := proportionalQuota(keys, days, len(primary), limit)
	result := make([]domain.MediaItem, 0, limit)
	for _, key := range keys {
		result = append(result, evenSample(days[key], quota[key])...)
	}
	return result
}

func sortByTakenAt(items []domain.MediaItem) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i].TakenAt, items[j].TakenAt
		switch {
		case a != nil && b != nil && !a.Equal(*b):
			return a.Before(*b)
		case a != nil && b == nil:
			return true
		case a == nil && b != nil:
			return false
		}
		return items[i].ID.String() < items[j].ID.String()
	})
}

// proportionalQuota는 일차별 할당량을 사진 수에 비례해 나누고, 내림으로 남은 장수는
// 소수점 이하가 큰 일차부터 하나씩 더해 합계를 limit에 맞춘다.
func proportionalQuota(keys []string, days map[string][]domain.MediaItem, total, limit int) map[string]int {
	quota := make(map[string]int, len(keys))
	type remainder struct {
		key  string
		frac int
	}
	var rest []remainder
	assigned := 0
	for _, key := range keys {
		n := len(days[key])
		q := n * limit / total
		quota[key] = q
		assigned += q
		rest = append(rest, remainder{key, n*limit - q*total})
	}
	sort.SliceStable(rest, func(i, j int) bool { return rest[i].frac > rest[j].frac })
	for i := 0; assigned < limit && i < len(rest); i++ {
		if quota[rest[i].key] < len(days[rest[i].key]) {
			quota[rest[i].key]++
			assigned++
		}
	}
	return quota
}

// evenSample은 정렬된 items에서 count장을 같은 간격으로 고른다.
func evenSample(items []domain.MediaItem, count int) []domain.MediaItem {
	if count >= len(items) {
		return items
	}
	if count <= 0 {
		return nil
	}
	result := make([]domain.MediaItem, 0, count)
	for i := range count {
		result = append(result, items[i*len(items)/count])
	}
	return result
}
