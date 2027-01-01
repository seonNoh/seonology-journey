package place

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"time"
)

const earthMeters = 6_371_000

// Point는 WGS 84 좌표이다.
type Point struct {
	Lat, Lng float64
}

// MetersTo는 두 점의 직선거리(m)이다. 지구를 구로 보고 하버사인 식으로 계산한다.
func (p Point) MetersTo(q Point) float64 {
	lat1, lng1, lat2, lng2 := radians(p.Lat), radians(p.Lng), radians(q.Lat), radians(q.Lng)
	sinLat, sinLng := math.Sin((lat2-lat1)/2), math.Sin((lng2-lng1)/2)
	h := sinLat*sinLat + math.Cos(lat1)*math.Cos(lat2)*sinLng*sinLng
	return 2 * earthMeters * math.Asin(math.Sqrt(min(h, 1)))
}

func radians(degrees float64) float64 {
	return degrees * math.Pi / 180
}

// DriveFallback은 area_travel_times에 없는 지역까지의 편도 시간(분)이다.
func DriveFallback(meters float64) float64 {
	return 5 + meters*detour/80000*60
}

const (
	clusterMeters     = 200
	wideClusterMeters = 600
	clusterGap        = 3 * time.Hour
	movingKmh         = 20
)

// ClusterMeters는 묶음의 중심에서 벗어날 수 있는 거리이다.
// category는 사진이 들어 있는 장소의 분류이고, 모르면 빈 문자열이다.
func ClusterMeters(category string) float64 {
	switch category {
	case Park, Ski, AquariumZoo:
		return wideClusterMeters
	}
	return clusterMeters
}

// Photo는 시각과 위치가 있는 사진이다.
type Photo struct {
	ID       string
	At       time.Time
	Point    Point
	Category string // 사진이 들어 있는 장소의 분류. 공원, 스키장, 동물원은 더 넓게 묶는다
}

// Cluster는 한곳에서 찍은 사진 묶음이다.
type Cluster struct {
	PhotoIDs   []string
	Center     Point
	Start, End time.Time
	Confidence float64
}

// Clusters는 한 사람의 사진을 시간순으로 묶는다. 이동하면서 찍은 사진 1장은 버린다.
func Clusters(photos []Photo) []Cluster {
	sorted := slices.SortedStableFunc(slices.Values(photos), func(a, b Photo) int {
		return cmp.Or(a.At.Compare(b.At), cmp.Compare(a.Point.Lat, b.Point.Lat), cmp.Compare(a.Point.Lng, b.Point.Lng))
	})

	var all []Cluster
	for _, photo := range sorted {
		if len(all) > 0 {
			last := &all[len(all)-1]
			if last.Center.MetersTo(photo.Point) <= ClusterMeters(photo.Category) && photo.At.Sub(last.End) <= clusterGap {
				n := float64(len(last.PhotoIDs))
				last.Center.Lat = (last.Center.Lat*n + photo.Point.Lat) / (n + 1)
				last.Center.Lng = (last.Center.Lng*n + photo.Point.Lng) / (n + 1)
				last.End = photo.At
				last.PhotoIDs = append(last.PhotoIDs, photo.ID)
				continue
			}
		}
		all = append(all, Cluster{PhotoIDs: []string{photo.ID}, Center: photo.Point, Start: photo.At, End: photo.At})
	}

	var kept []Cluster
	for i, cluster := range all {
		if len(cluster.PhotoIDs) == 1 && movingAt(all, i) {
			continue
		}
		cluster.Center = Point{round5(cluster.Center.Lat), round5(cluster.Center.Lng)}
		cluster.Confidence = PhotoConfidence(len(cluster.PhotoIDs), cluster.End.Sub(cluster.Start))
		kept = append(kept, cluster)
	}
	return kept
}

// movingAt은 앞뒤 묶음과의 이동 속도가 모두 시속 20km 이상인지 확인한다.
func movingAt(all []Cluster, i int) bool {
	slowest := math.Inf(1)
	if i > 0 {
		slowest = min(slowest, speedKmh(all[i-1], all[i]))
	}
	if i+1 < len(all) {
		slowest = min(slowest, speedKmh(all[i], all[i+1]))
	}
	return len(all) > 1 && slowest >= movingKmh
}

func speedKmh(from, to Cluster) float64 {
	hours := max(to.Start.Sub(from.End).Seconds()/3600, 1.0/60)
	return from.Center.MetersTo(to.Center) / 1000 / hours
}

// round5는 좌표를 소수점 다섯째 자리(약 1m)로 반올림한다.
// 기준 구현의 round와 같게 정확한 십진 값으로 반올림한다.
func round5(value float64) float64 {
	rounded, _ := strconv.ParseFloat(strconv.FormatFloat(value, 'f', 5, 64), 64)
	return rounded
}

// 신호마다 정해진 방문 신뢰도
const (
	ManualConfidence       = 1.0
	ReceiptPhoneConfidence = .95 // 전화번호나 사업자 번호로 장소가 정해짐
	CardConfidence         = .9  // 카드 시각 앞뒤 60분 안에 200m 안에서 10분 이상 머무름
	ReceiptNameConfidence  = .7  // 이름 유사도 0.6 이상이고 같은 시·군·구
	ArrivalConfidence      = .7  // ArrivalDwell 이상 머무름

	// ConfirmConfidence 이상이면 확인 없이 확정한다.
	ConfirmConfidence = .9
)

// PhotoConfidence는 사진 묶음의 방문 신뢰도이다.
func PhotoConfidence(count int, span time.Duration) float64 {
	switch {
	case count >= 3 && span >= 10*time.Minute:
		return .8
	case count >= 2:
		return .6
	}
	return .4
}

// ArrivalDwell은 도착 알림을 방문으로 볼 수 있는 최소 체류 시간이다.
func ArrivalDwell(category string) time.Duration {
	switch category {
	case Restaurant, Cafe, Bakery, Bar:
		return 10 * time.Minute
	case RoadStation:
		return 5 * time.Minute
	}
	return 15 * time.Minute
}

// CombineConfidence는 같은 방문을 가리키는 서로 다른 두 신호의 신뢰도를 합친다.
func CombineConfidence(a, b float64) float64 {
	return 1 - (1-a)*(1-b)
}

// Confirmed는 방문을 확인 없이 확정할 수 있는지 확인한다.
func Confirmed(confidence float64) bool {
	return confidence >= ConfirmConfidence-1e-9 // 합친 신뢰도의 계산 오차
}

const (
	sameVisitGap  = 60 * time.Minute
	receiptMargin = 90 * time.Minute
)

// SameVisit은 같은 장소의 두 기록을 한 방문으로 합칠지 확인한다. 두 기록의 간격이 60분 이내이면 합친다.
func SameVisit(aStart, aEnd, bStart, bEnd time.Time) bool {
	return max(bStart.Sub(aEnd), aStart.Sub(bEnd)) <= sameVisitGap
}

// ReceiptCluster는 영수증을 붙일 묶음의 순서이다. 영수증 시각이 묶음의 앞뒤 90분 안에 있어야 하고,
// 여러 묶음이 맞으면 시각이 가장 가까운 묶음을 고른다. 없으면 -1이다.
func ReceiptCluster(clusters []Cluster, at time.Time) int {
	found, nearest := -1, receiptMargin+1
	for i, cluster := range clusters {
		gap := max(cluster.Start.Sub(at), at.Sub(cluster.End), 0)
		if gap < nearest {
			found, nearest = i, gap
		}
	}
	return found
}
