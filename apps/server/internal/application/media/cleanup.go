package media

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	mediafile "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const (
	// LargeVideoBytes부터 「큰 동영상」이다.
	LargeVideoBytes = 500_000_000
	// blurryShare는 여행마다 「확인할 사진」으로 보는 선명도 하위 비율의 역수이다.
	blurryShare = 20

	defaultCleanupLimit, maxCleanupLimit = 50, 100
)

type CleanupReader interface {
	// CleanupPhotos는 예약표와 처리하지 못한 파일을 뺀 사진과 동영상이다.
	CleanupPhotos(ctx context.Context, tripID *domain.ID) ([]CleanupPhoto, error)
}

// CleanupPhoto는 정리할 사진을 고르는 데 쓰는 값이다.
type CleanupPhoto struct {
	ID      domain.ID
	TripID  *domain.ID
	Type    domain.MediaType
	TakenAt *time.Time
	// SortAt은 촬영 시각이고, 없으면 등록 시각이다.
	SortAt    time.Time
	ByteSize  int64 // 서버에 있는 원본의 크기. 원본이 없으면 0
	Pixels    int64
	DHash     *uint64
	Sharpness *float32
	BurstID   *domain.ID
	Primary   bool
	Locked    bool
	Favorite  bool
}

func (p CleanupPhoto) chosen() bool { return p.Locked || p.Favorite }

var cleanupOrder = []CleanupKind{CleanupBurst, CleanupDuplicate, CleanupBlurry, CleanupLargeVideo}

// cleanupPlan은 사진의 상세를 읽기 전의 묶음이다.
type cleanupPlan struct {
	kind     CleanupKind
	photos   []CleanupPhoto
	keep     []domain.ID
	byteSize int64
}

// cleanupCursor는 마지막 묶음의 위치이다. 묶음을 정리해 없어져도 다음 쪽이 이어진다.
type cleanupCursor struct {
	Kind int       `json:"k"`
	At   int64     `json:"t"`
	ID   domain.ID `json:"i"`
}

func (p cleanupPlan) position() cleanupCursor {
	return cleanupCursor{Kind: slices.Index(cleanupOrder, p.kind), At: p.photos[0].SortAt.UnixMicro(), ID: p.photos[0].ID}
}

// compare는 종류, 최근 순서, 번호 순서이다.
func (c cleanupCursor) compare(other cleanupCursor) int {
	return cmp.Or(cmp.Compare(c.Kind, other.Kind), cmp.Compare(other.At, c.At), compareID(c.ID, other.ID))
}

func compareID(a, b domain.ID) int { return slices.Compare(a[:], b[:]) }

func (l *Library) ListCleanup(ctx context.Context, _ string, tripID *domain.ID, page ports.PageRequest) (ports.Page[CleanupGroup], error) {
	var result ports.Page[CleanupGroup]
	limit := defaultCleanupLimit
	if page.Limit != nil {
		limit = *page.Limit
	}
	if limit < 1 || limit > maxCleanupLimit {
		return result, fmt.Errorf("%w: 항목 수", domain.ErrValidation)
	}
	var after *cleanupCursor
	if page.Cursor != nil {
		after = new(cleanupCursor)
		raw, err := base64.RawURLEncoding.DecodeString(*page.Cursor)
		if err == nil {
			err = json.Unmarshal(raw, after)
		}
		if err != nil || !after.ID.Valid() {
			return result, fmt.Errorf("%w: 커서", domain.ErrValidation)
		}
	}
	photos, err := l.Store.CleanupPhotos(ctx, tripID)
	if err != nil {
		return result, err
	}
	plans := planCleanup(photos)
	if after != nil {
		plans = slices.DeleteFunc(plans, func(plan cleanupPlan) bool { return plan.position().compare(*after) <= 0 })
	}
	if len(plans) > limit {
		plans = plans[:limit]
		raw, err := json.Marshal(plans[limit-1].position())
		if err != nil {
			return result, err
		}
		cursor := base64.RawURLEncoding.EncodeToString(raw)
		result.NextCursor = &cursor
	}
	result.Items, err = l.cleanupGroups(ctx, plans)
	return result, err
}

func (l *Library) cleanupGroups(ctx context.Context, plans []cleanupPlan) ([]CleanupGroup, error) {
	var ids []domain.ID
	for _, plan := range plans {
		for _, photo := range plan.photos {
			ids = append(ids, photo.ID)
		}
	}
	items, err := l.Store.MediaByID(ctx, ids, false)
	if err != nil {
		return nil, err
	}
	views, err := l.views(ctx, items)
	if err != nil {
		return nil, err
	}
	found := make(map[domain.ID]ports.MediaView, len(views))
	for _, view := range views {
		found[view.Value.ID] = view
	}
	groups := make([]CleanupGroup, 0, len(plans))
	for _, plan := range plans {
		group := CleanupGroup{Kind: plan.kind, KeepIDs: plan.keep, ByteSize: plan.byteSize}
		for _, photo := range plan.photos {
			view, ok := found[photo.ID]
			if !ok { // 묶음을 고른 뒤에 지워졌다. 남은 사진만으로는 묶음이 맞지 않으므로 통째로 뺀다.
				group.Items = nil
				break
			}
			group.Items = append(group.Items, view)
		}
		if group.Items != nil {
			groups = append(groups, group)
		}
	}
	return groups, nil
}

// planCleanup은 연속 사진, 같은 사진, 흔들린 사진, 큰 동영상의 순서로 한 사진을 한 묶음에만 넣는다.
// 연속 사진과 같은 사진의 묶음에는 남길 사진도 들어 있고, 나머지 두 종류에는 지워도 되는 사진만 들어 있다.
func planCleanup(photos []CleanupPhoto) []cleanupPlan {
	photos = slices.SortedFunc(slices.Values(photos), func(a, b CleanupPhoto) int {
		return cmp.Or(a.SortAt.Compare(b.SortAt), compareID(a.ID, b.ID))
	})
	used := make(map[domain.ID]bool)
	var plans []cleanupPlan
	add := func(kind CleanupKind, group []CleanupPhoto, keep []domain.ID) {
		plan := cleanupPlan{kind: kind, photos: group, keep: keep}
		for _, photo := range group {
			used[photo.ID] = true
			if !slices.Contains(keep, photo.ID) {
				plan.byteSize += photo.ByteSize
			}
		}
		if len(keep) < len(group) {
			plans = append(plans, plan)
		}
	}
	for _, group := range burstGroups(photos) {
		add(CleanupBurst, group, keepOf(group, func(p CleanupPhoto) bool { return p.Primary || p.chosen() },
			func(a, b CleanupPhoto) int { return cmp.Compare(sharpnessOf(b), sharpnessOf(a)) }))
	}
	for _, group := range sameShots(photos, used) {
		add(CleanupDuplicate, group, keepOf(group, CleanupPhoto.chosen, func(a, b CleanupPhoto) int {
			return cmp.Or(cmp.Compare(b.Pixels, a.Pixels), cmp.Compare(b.ByteSize, a.ByteSize))
		}))
	}
	for _, group := range blurryPhotos(photos, used) {
		add(CleanupBlurry, group, nil)
	}
	for _, group := range largeVideos(photos) {
		add(CleanupLargeVideo, group, nil)
	}
	slices.SortFunc(plans, func(a, b cleanupPlan) int { return a.position().compare(b.position()) })
	return plans
}

// keepOf는 남길 사진이다. keep에 맞는 사진이 없으면 better에서 가장 앞선 사진 하나를 남긴다.
func keepOf(group []CleanupPhoto, keep func(CleanupPhoto) bool, better func(a, b CleanupPhoto) int) []domain.ID {
	var ids []domain.ID
	for _, photo := range group {
		if keep(photo) {
			ids = append(ids, photo.ID)
		}
	}
	if ids == nil {
		ids = []domain.ID{slices.MinFunc(group, better).ID}
	}
	return ids
}

func burstGroups(photos []CleanupPhoto) [][]CleanupPhoto {
	members := make(map[domain.ID][]CleanupPhoto)
	var order []domain.ID
	for _, photo := range photos {
		if photo.Type != domain.MediaPhoto || photo.BurstID == nil {
			continue
		}
		if members[*photo.BurstID] == nil {
			order = append(order, *photo.BurstID)
		}
		members[*photo.BurstID] = append(members[*photo.BurstID], photo)
	}
	var groups [][]CleanupPhoto
	for _, id := range order {
		if len(members[id]) > 1 {
			groups = append(groups, members[id])
		}
	}
	return groups
}

// sameShots는 같은 여행에서 형식만 다른 사진을 묶는다. 비슷한 사진이 꼬리를 물어 이어지지 않도록 묶음의 첫 사진과 비교한다.
func sameShots(photos []CleanupPhoto, used map[domain.ID]bool) [][]CleanupPhoto {
	var groups [][]CleanupPhoto
	open := 0
	for _, photo := range photos {
		if photo.Type != domain.MediaPhoto || photo.TakenAt == nil || photo.DHash == nil || used[photo.ID] {
			continue
		}
		for open < len(groups) && photo.TakenAt.Sub(*groups[open][0].TakenAt) > mediafile.SameShotGap {
			open++
		}
		joined := false
		for i := open; i < len(groups) && !joined; i++ {
			first := groups[i][0]
			joined = equalID(first.TripID, photo.TripID) && mediafile.SameShot(*first.DHash, *photo.DHash, *first.TakenAt, *photo.TakenAt)
			if joined {
				groups[i] = append(groups[i], photo)
			}
		}
		if !joined {
			groups = append(groups, []CleanupPhoto{photo})
		}
	}
	return slices.DeleteFunc(groups, func(group []CleanupPhoto) bool { return len(group) < 2 })
}

// blurryPhotos는 여행마다 선명도 하위 5%에 든 사진 가운데 아직 묶이지 않은 사진이다. 20장보다 적은 여행에는 없다.
func blurryPhotos(photos []CleanupPhoto, used map[domain.ID]bool) [][]CleanupPhoto {
	trips := make(map[domain.ID][]CleanupPhoto)
	for _, photo := range photos {
		if photo.Type == domain.MediaPhoto && photo.TripID != nil && photo.Sharpness != nil {
			trips[*photo.TripID] = append(trips[*photo.TripID], photo)
		}
	}
	var groups [][]CleanupPhoto
	for _, trip := range trips {
		blurry := make(map[domain.ID]bool)
		ranked := slices.SortedStableFunc(slices.Values(trip), func(a, b CleanupPhoto) int { return cmp.Compare(*a.Sharpness, *b.Sharpness) })
		for _, photo := range ranked[:len(ranked)/blurryShare] {
			blurry[photo.ID] = !photo.chosen() && !used[photo.ID]
		}
		if group := slices.DeleteFunc(trip, func(photo CleanupPhoto) bool { return !blurry[photo.ID] }); len(group) > 0 {
			groups = append(groups, group)
		}
	}
	return groups
}

// largeVideos는 여행마다 큰 동영상을 모은다. 여행이 없는 동영상은 따로 모은다.
func largeVideos(photos []CleanupPhoto) [][]CleanupPhoto {
	trips := make(map[domain.ID][]CleanupPhoto)
	for _, photo := range photos {
		if photo.Type != domain.MediaVideo || photo.ByteSize < LargeVideoBytes || photo.chosen() {
			continue
		}
		var trip domain.ID
		if photo.TripID != nil {
			trip = *photo.TripID
		}
		trips[trip] = append(trips[trip], photo)
	}
	return slices.Collect(maps.Values(trips))
}

func sharpnessOf(photo CleanupPhoto) float32 {
	if photo.Sharpness == nil {
		return -1
	}
	return *photo.Sharpness
}
