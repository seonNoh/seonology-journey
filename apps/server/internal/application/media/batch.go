package media

import (
	"context"
	"errors"
	"fmt"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// BatchStore는 사진의 상태를 바꾼다. 모두 트랜잭션 안에서 부른다.
type BatchStore interface {
	// LockTrips는 사진들의 여행과 target을 번호 순서로 잠근다. 여행을 먼저 잠가야 여행 삭제와 서로 기다리지 않는다.
	LockTrips(ctx context.Context, mediaIDs []domain.ID, target *domain.ID) error
	// TripLive와 VisitLive는 휴지통에 없는지 확인한다.
	TripLive(ctx context.Context, id domain.ID) (bool, error)
	VisitLive(ctx context.Context, id domain.ID) (bool, error)
	// LockMedia는 휴지통의 사진과 휴지통에 있는 여행의 사진도 잠그고 반환한다.
	LockMedia(ctx context.Context, ids []domain.ID) ([]LockedMedia, error)
	// ApplyBatch는 저장점 안에서 사진 하나를 바꾼다. 같은 파일이 이미 있으면 그 사진의 변경만 되돌리고 domain.ErrAlreadyExists이다.
	ApplyBatch(ctx context.Context, id domain.ID, in BatchInput) error
	// TouchAlbumsOf는 이 사진들이 든 앨범의 version을 올린다.
	TouchAlbumsOf(ctx context.Context, mediaIDs []domain.ID) error
}

// LockedMedia는 일괄 처리에 필요한 값이다.
type LockedMedia struct {
	ID          domain.ID
	Version     int
	Deleted     bool
	TripID      *domain.ID
	TripDeleted bool
	UploaderSub string
	TakenAt     *time.Time
	Located     bool
	InBurst     bool
}

func (in BatchInput) validate() error {
	switch in.Action {
	case BatchTrash, BatchRestore, BatchFavorite, BatchUnfavorite, BatchSetTrip, BatchSetVisit, BatchSetPrimary:
	default:
		return fmt.Errorf("%w: 사진 처리", domain.ErrValidation)
	}
	if len(in.Items) == 0 || len(in.Items) > MaxBatch {
		return fmt.Errorf("%w: 사진 수", domain.ErrValidation)
	}
	seen := make(map[domain.ID]bool, len(in.Items))
	for _, item := range in.Items {
		if !item.ID.Valid() || seen[item.ID] {
			return fmt.Errorf("%w: 중복된 사진", domain.ErrValidation)
		}
		seen[item.ID] = true
	}
	return nil
}

func (l *Library) BatchMedia(ctx context.Context, _ string, in BatchInput) (BatchResult, error) {
	if err := in.validate(); err != nil {
		return BatchResult{}, err
	}
	ids := make([]domain.ID, len(in.Items))
	for i, item := range in.Items {
		ids[i] = item.ID
	}
	var result BatchResult
	err := l.Tx.WithinTx(ctx, func(ctx context.Context) error {
		result = BatchResult{}
		current, err := l.lockBatch(ctx, ids, in)
		if err != nil {
			return err
		}
		var changed []LockedMedia
		for _, item := range in.Items {
			media, ok := current[item.ID]
			if !ok || media.Deleted != (in.Action == BatchRestore) {
				result.Missing = append(result.Missing, item.ID)
				continue
			}
			conflict := BatchConflict{VersionedID: VersionedID{ID: item.ID, Version: media.Version}, Reason: ConflictVersion}
			if media.Version != item.Version {
				result.Conflicts = append(result.Conflicts, conflict)
				continue
			}
			if in.Action == BatchSetTrip && equalID(media.TripID, in.TripID) {
				result.Succeeded = append(result.Succeeded, item.ID)
				continue
			}
			if err := l.Store.ApplyBatch(ctx, item.ID, in); errors.Is(err, domain.ErrAlreadyExists) {
				conflict.Reason = ConflictDuplicate
				result.Conflicts = append(result.Conflicts, conflict)
				continue
			} else if err != nil {
				return err
			}
			changed = append(changed, media)
			result.Succeeded = append(result.Succeeded, item.ID)
		}
		return l.afterBatch(ctx, in, changed)
	})
	if err != nil {
		return BatchResult{}, err
	}
	return result, nil
}

func (l *Library) lockBatch(ctx context.Context, ids []domain.ID, in BatchInput) (map[domain.ID]LockedMedia, error) {
	var target *domain.ID
	if in.Action == BatchSetTrip {
		target = in.TripID
	}
	if err := l.Store.LockTrips(ctx, ids, target); err != nil {
		return nil, err
	}
	check := func(id *domain.ID, live func(context.Context, domain.ID) (bool, error), name string) error {
		if id == nil {
			return nil
		}
		ok, err := live(ctx, *id)
		if err == nil && !ok {
			err = fmt.Errorf("%w: %s", domain.ErrValidation, name)
		}
		return err
	}
	if err := check(target, l.Store.TripLive, "여행"); err != nil {
		return nil, err
	}
	if in.Action == BatchSetVisit {
		if err := check(in.VisitID, l.Store.VisitLive, "방문"); err != nil {
			return nil, err
		}
	}
	locked, err := l.Store.LockMedia(ctx, ids)
	if err != nil {
		return nil, err
	}
	current := make(map[domain.ID]LockedMedia, len(locked))
	for _, item := range locked {
		current[item.ID] = item
	}
	return current, nil
}

// afterBatch는 바뀐 사진의 앨범을 다른 기기에 알리고, 묶음과 방문을 다시 계산하는 작업을 등록한다.
func (l *Library) afterBatch(ctx context.Context, in BatchInput, changed []LockedMedia) error {
	var shown []domain.ID // 앨범에 다시 나타나는 사진
	jobs := make(map[string]kit.Job)
	now := l.Now()
	for _, media := range changed {
		if in.Action == BatchRestore || in.Action == BatchSetTrip && media.TripDeleted {
			shown = append(shown, media.ID)
		}
		if media.TakenAt == nil {
			continue
		}
		var add []kit.Job
		switch in.Action {
		case BatchTrash:
			// 대표를 지우면 남은 사진에서 다시 고른다.
			if media.InBurst {
				add = append(add, NewGroupJob(media.TripID, *media.TakenAt, now))
			}
		case BatchRestore:
			add = append(add, NewGroupJob(media.TripID, *media.TakenAt, now))
			// 방문 작업은 휴지통의 사진을 건너뛰므로 되살린 뒤에 다시 연결한다.
			if media.Located {
				add = append(add, places.NewVisitClusterJob(media.UploaderSub, *media.TakenAt, now))
			}
		case BatchSetPrimary:
			add = append(add, NewGroupJob(media.TripID, *media.TakenAt, now))
		case BatchSetTrip:
			add = append(add, NewGroupJob(in.TripID, *media.TakenAt, now))
			if media.InBurst {
				add = append(add, NewGroupJob(media.TripID, *media.TakenAt, now))
			}
			if media.Located {
				add = append(add, places.NewVisitClusterJob(media.UploaderSub, *media.TakenAt, now))
			}
		}
		for _, job := range add {
			jobs[job.DedupKey] = job
		}
	}
	if len(shown) > 0 {
		if err := l.Store.TouchAlbumsOf(ctx, shown); err != nil {
			return err
		}
	}
	for _, job := range jobs {
		if _, err := l.Jobs.EnqueueJob(ctx, job); err != nil {
			return err
		}
	}
	return nil
}

func (l *Library) TrashMedia(ctx context.Context, _ string, id domain.ID) error {
	return l.Tx.WithinTx(ctx, func(ctx context.Context) error {
		in := BatchInput{Action: BatchTrash}
		current, err := l.lockBatch(ctx, []domain.ID{id}, in)
		if err != nil {
			return err
		}
		media, ok := current[id]
		if !ok || media.Deleted || media.TripDeleted {
			return domain.ErrNotFound
		}
		if err := l.Store.ApplyBatch(ctx, id, in); err != nil {
			return err
		}
		return l.afterBatch(ctx, in, []LockedMedia{media})
	})
}

func equalID(a, b *domain.ID) bool {
	return a == b || a != nil && b != nil && *a == *b
}
