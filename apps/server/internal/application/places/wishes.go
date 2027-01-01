package places

import (
	"context"
	"errors"
	"slices"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

var _ WishUseCases = (*Service)(nil)

func (s *Service) ListWishes(ctx context.Context, userSub string, query WishQuery) (ports.Page[Wish], error) {
	return s.Wishes.Wishes(ctx, userSub, query)
}

func (s *Service) CreateWish(ctx context.Context, userSub string, in WishInput) (Wish, error) {
	if !in.ID.Valid() {
		return Wish{}, placesInvalid("찜 번호")
	}
	var err error
	if in.Reason, err = placesOptionalText(in.Reason, "이유", placesMemoLimit); err != nil {
		return Wish{}, err
	}
	if in.SourceURL, err = placesWebURL(in.SourceURL, "원문 주소"); err != nil {
		return Wish{}, err
	}
	if in.Tags, err = placesTags(in.Tags); err != nil {
		return Wish{}, err
	}
	var saved Wish
	err = s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		target, err := s.Places.Place(ctx, userSub, in.PlaceID) // 합쳐진 장소이면 남은 장소를 찜한다
		if errors.Is(err, domain.ErrNotFound) {
			return placesInvalid("장소")
		} else if err != nil {
			return err
		}
		wish, err := s.Wishes.LockActiveWish(ctx, userSub, target.ID)
		if errors.Is(err, domain.ErrNotFound) {
			saved, err = s.Wishes.SaveWish(ctx, userSub, Wish{ID: in.ID, PlaceID: target.ID, TripID: in.TripID, AddedBy: userSub, LikedBy: []string{userSub},
				Reason: in.Reason, SourceURL: in.SourceURL, Tags: in.Tags, NotifyNearby: true}, 0)
			return err
		} else if err != nil {
			return err
		}
		if slices.Contains(wish.LikedBy, userSub) {
			saved = wish
			return nil
		}
		wish.LikedBy = placesMember(wish.LikedBy, userSub, true)
		if wish.Reason == nil {
			wish.Reason = in.Reason
		}
		if wish.SourceURL == nil {
			wish.SourceURL = in.SourceURL
		}
		if wish.TripID == nil {
			wish.TripID = in.TripID
		}
		saved, err = s.Wishes.SaveWish(ctx, userSub, wish, wish.Version)
		return err
	})
	return saved, err
}

func (s *Service) PatchWish(ctx context.Context, userSub string, id domain.ID, in WishPatch) (Wish, error) {
	var saved Wish
	err := s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		wish, err := s.Wishes.LockWish(ctx, userSub, id)
		if err != nil {
			return err
		}
		if err := kit.CheckVersion(wish.Version, in.Version); err != nil {
			return err
		}
		placesPatch(&wish.TripID, in.TripID)
		if err := placesPatchText(&wish.Reason, in.Reason, "이유", placesMemoLimit); err != nil {
			return err
		}
		if in.Liked != nil {
			wish.LikedBy = placesMember(wish.LikedBy, userSub, *in.Liked)
		}
		if in.Tags != nil {
			if wish.Tags, err = placesTags(*in.Tags); err != nil {
				return err
			}
		}
		if in.NotifyNearby != nil {
			wish.NotifyNearby = *in.NotifyNearby
		}
		if in.Archived != nil && *in.Archived != (wish.ArchivedAt != nil) {
			wish.ArchivedAt = nil
			if *in.Archived {
				now := s.Now()
				wish.ArchivedAt = &now
			}
		}
		saved, err = s.Wishes.SaveWish(ctx, userSub, wish, in.Version)
		return err
	})
	return saved, err
}

func (s *Service) DeleteWish(ctx context.Context, userSub string, id domain.ID) error {
	return s.Tx.WithinTx(ctx, func(ctx context.Context) error { return s.Wishes.DeleteWish(ctx, userSub, id) })
}
