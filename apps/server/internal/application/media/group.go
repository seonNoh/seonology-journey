package media

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	mediafile "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/media"
)

const (
	// groupMargin만큼 앞뒤 날짜의 사진도 읽어 자정을 넘긴 묶음을 나누지 않는다.
	groupMargin = time.Hour
	// groupGap보다 오래 쉬면 그 앞뒤의 사진은 같은 묶음이 될 수 없다. mediafile.Bursts의 간격과 같다.
	groupGap = 15 * time.Second
)

// GroupMark는 한 사진의 묶음이다. 묶이지 않은 사진은 GroupID가 nil이고 Primary가 true이다.
type GroupMark struct {
	ID      domain.ID
	Version int
	GroupID *domain.ID
	Primary bool
}

// GroupStore는 연속 사진의 저장소이다.
type GroupStore interface {
	// LockGroup은 같은 여행의 계산이 동시에 실행되지 않게 잠근다. 여행이 지워졌으면 domain.ErrNotFound이다.
	LockGroup(ctx context.Context, tripID *domain.ID) error
	// GroupPhotos는 from부터 to 전까지 찍은 사진을 시간순으로 읽는다. 휴지통의 사진은 뺀다. Embedding도 채운다.
	GroupPhotos(ctx context.Context, tripID *domain.ID, from, to time.Time) ([]domain.MediaItem, error)
	// SaveGroups는 읽은 뒤에 바뀐 사진이 있으면 domain.ErrJobPending이다.
	SaveGroups(ctx context.Context, marks []GroupMark) error
}

// group은 하루의 사진을 처음부터 다시 묶는다. 여러 번 실행해도 결과가 같다.
func (a *Analyzer) group(ctx context.Context, job domain.OutboxJob) error {
	var payload GroupPayload
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		return domain.ErrValidation
	}
	from, err := time.Parse(time.DateOnly, string(payload.Day))
	if err != nil {
		return domain.ErrValidation
	}
	to := from.AddDate(0, 0, 1)
	return a.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := a.Groups.LockGroup(ctx, payload.TripID); errors.Is(err, domain.ErrNotFound) {
			return nil
		} else if err != nil {
			return err
		}
		photos, err := a.Groups.GroupPhotos(ctx, payload.TripID, from.Add(-groupMargin), to.Add(groupMargin))
		if err != nil {
			return err
		}
		marks, err := groupMarks(connected(photos, from, to))
		if err != nil || len(marks) == 0 {
			return err
		}
		return a.Groups.SaveGroups(ctx, marks)
	})
}

// connected는 from부터 to 전까지의 사진과, 그 사진에 끊기지 않고 이어지는 앞뒤 사진만 남긴다.
// 잘린 중간부터 묶으면 이웃한 날짜의 작업과 결과가 달라진다.
func connected(photos []domain.MediaItem, from, to time.Time) []domain.MediaItem {
	start, end := len(photos), 0
	for i, photo := range photos {
		if !photo.TakenAt.Before(from) && photo.TakenAt.Before(to) {
			start, end = min(start, i), i+1
		}
	}
	if end == 0 {
		return nil
	}
	for start > 0 && photos[start].TakenAt.Sub(*photos[start-1].TakenAt) <= groupGap {
		start--
	}
	for end < len(photos) && photos[end].TakenAt.Sub(*photos[end-1].TakenAt) <= groupGap {
		end++
	}
	return photos[start:end]
}

// groupMarks는 지금과 달라지는 사진만 반환한다. 묶음의 번호는 가장 먼저 찍은 사진의 번호이다.
func groupMarks(items []domain.MediaItem) ([]GroupMark, error) {
	photos := make([]mediafile.BurstPhoto, 0, len(items))
	for _, item := range items {
		if photo, ok := BurstPhoto(item); ok {
			photos = append(photos, photo)
		}
	}
	type place struct {
		group   domain.ID
		primary bool
	}
	grouped := make(map[string]place)
	for _, burst := range mediafile.Bursts(photos) {
		group, err := domain.ParseID(burst.PhotoIDs[0])
		if err != nil {
			return nil, err
		}
		for _, id := range burst.PhotoIDs {
			grouped[id] = place{group, id == burst.PrimaryID}
		}
	}
	var marks []GroupMark
	for _, item := range items {
		mark := GroupMark{ID: item.ID, Version: item.Version, Primary: true}
		if found, ok := grouped[item.ID.String()]; ok {
			// 사용자가 고른 대표는 한 묶음에 둘이 모여도 내리지 않는다.
			mark.GroupID, mark.Primary = &found.group, found.primary || item.PrimaryLocked
		}
		if !sameID(mark.GroupID, item.BurstGroupID) || mark.Primary != item.IsGroupPrimary {
			marks = append(marks, mark)
		}
	}
	return marks, nil
}
