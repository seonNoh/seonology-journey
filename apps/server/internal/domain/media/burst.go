package media

import (
	"cmp"
	"math"
	"slices"
	"time"
)

const (
	burstGap      = 15 * time.Second
	burstSpan     = 60 * time.Second
	burstMeters   = 30
	burstDistance = 0.06

	earthMeters = 6_371_000
)

// BurstPhoto는 연속 사진을 묶고 대표를 고르는 데 쓰는 값이다. 모르는 점수는 nil이다.
type BurstPhoto struct {
	ID        string
	TakenAt   time.Time
	Location  *Point
	Embedding []float32

	Sharpness, AIScore, FaceScore *float64
	// Locked는 사용자가 대표로 고른 사진이다.
	Locked, Favorite bool
}

// Burst는 두 장 이상의 연속 사진이다. PhotoIDs는 찍은 순서이다.
type Burst struct {
	PhotoIDs  []string
	PrimaryID string
	// KeepIDs는 대표만 남길 때도 지우지 않는 사진이다. 대표와 함께 사용자가 고른 대표, 즐겨찾기가 들어간다.
	KeepIDs []string
}

// Bursts는 15초 안, 30m 안에서 찍은 비슷한 사진을 첫 사진부터 60초까지 묶는다. 묶이지 않은 사진은 결과에 없다.
//
// 두 사람의 사진이 시간순으로 섞일 수 있으므로 바로 앞 사진 하나가 아니라 아직 이어질 수 있는 묶음을 모두 비교한다.
// 한쪽에 위치가 없으면 거리를 확인하지 않는다. 임베딩이 없는 사진은 비슷한지 알 수 없으므로 묶지 않는다.
func Bursts(photos []BurstPhoto) []Burst {
	sorted := slices.SortedStableFunc(slices.Values(photos), func(a, b BurstPhoto) int {
		return cmp.Or(a.TakenAt.Compare(b.TakenAt), cmp.Compare(a.ID, b.ID))
	})
	var groups [][]BurstPhoto
	open := 0 // 이 번호보다 앞의 묶음은 첫 사진에서 60초가 지났다.
	for _, photo := range sorted {
		for open < len(groups) && photo.TakenAt.Sub(groups[open][0].TakenAt) > burstSpan {
			open++
		}
		joined := false
		for i := len(groups) - 1; i >= open && !joined; i-- {
			if joined = follows(groups[i][len(groups[i])-1], photo); joined {
				groups[i] = append(groups[i], photo)
			}
		}
		if !joined {
			groups = append(groups, []BurstPhoto{photo})
		}
	}
	var bursts []Burst
	for _, group := range groups {
		if len(group) < 2 {
			continue
		}
		burst := Burst{PrimaryID: primary(group)}
		for _, photo := range group {
			burst.PhotoIDs = append(burst.PhotoIDs, photo.ID)
			if photo.ID == burst.PrimaryID || photo.Locked || photo.Favorite {
				burst.KeepIDs = append(burst.KeepIDs, photo.ID)
			}
		}
		bursts = append(bursts, burst)
	}
	return bursts
}

func follows(last, next BurstPhoto) bool {
	if next.TakenAt.Sub(last.TakenAt) > burstGap {
		return false
	}
	if last.Location != nil && next.Location != nil && last.Location.MetersTo(*next.Location) > burstMeters {
		return false
	}
	return CosineDistance(last.Embedding, next.Embedding) <= burstDistance
}

// primary는 사용자가 고른 대표, 즐겨찾기, 점수 순서로 대표를 정한다. 점수가 같으면 먼저 찍은 사진이다.
//
// 점수는 0.5×선명도 순위 + 0.3×사진 점수 + 0.2×얼굴이다. 얼굴 값이 없는 사진이 하나라도 있으면
// 값이 있는 사진만 유리해지므로 그 묶음에서는 얼굴을 빼고 비교한다.
func primary(group []BurstPhoto) string {
	candidates := group
	for _, chosen := range []func(BurstPhoto) bool{
		func(p BurstPhoto) bool { return p.Locked },
		func(p BurstPhoto) bool { return p.Favorite },
	} {
		if matched := filter(group, chosen); len(matched) > 0 {
			candidates = matched
			break
		}
	}
	faces := !slices.ContainsFunc(group, func(p BurstPhoto) bool { return p.FaceScore == nil })
	best, bestScore := "", math.Inf(-1)
	for _, photo := range candidates {
		score := .5*sharpnessRank(group, photo) + .3*value(photo.AIScore)
		if faces {
			score += .2 * value(photo.FaceScore)
		}
		if score > bestScore {
			best, bestScore = photo.ID, score
		}
	}
	return best
}

// sharpnessRank는 묶음에서 가장 흐린 사진이 0, 가장 선명한 사진이 1인 순위이다. 선명도를 모르는 사진은 가장 흐린 것으로 본다.
func sharpnessRank(group []BurstPhoto, photo BurstPhoto) float64 {
	if photo.Sharpness == nil {
		return 0
	}
	lower := 0
	for _, other := range group {
		if other.Sharpness == nil && other.ID != photo.ID || other.Sharpness != nil && *other.Sharpness < *photo.Sharpness {
			lower++
		}
	}
	return float64(lower) / float64(len(group)-1)
}

func filter(photos []BurstPhoto, keep func(BurstPhoto) bool) []BurstPhoto {
	var kept []BurstPhoto
	for _, photo := range photos {
		if keep(photo) {
			kept = append(kept, photo)
		}
	}
	return kept
}

func value(score *float64) float64 {
	if score == nil {
		return 0
	}
	return *score
}

// MetersTo는 두 점의 직선거리(m)이다. 지구를 구로 보고 하버사인 식으로 계산한다.
func (p Point) MetersTo(q Point) float64 {
	const radian = math.Pi / 180
	sinLat, sinLng := math.Sin((q.Lat-p.Lat)*radian/2), math.Sin((q.Lng-p.Lng)*radian/2)
	h := sinLat*sinLat + math.Cos(p.Lat*radian)*math.Cos(q.Lat*radian)*sinLng*sinLng
	return 2 * earthMeters * math.Asin(math.Sqrt(min(h, 1)))
}
