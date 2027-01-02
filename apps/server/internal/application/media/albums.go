package media

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const maxAlbumTitle = 200

// AlbumStore는 앨범의 저장소이다. 여행이 휴지통에 있는 앨범은 없는 앨범으로 본다.
type AlbumStore interface {
	ListAlbums(ctx context.Context, tripID *domain.ID, page ports.PageRequest) (ports.Page[Album], error)
	GetAlbum(ctx context.Context, id domain.ID) (Album, error)
	CreateAlbum(ctx context.Context, userSub string, in AlbumInput) error
	// PatchAlbum은 버전이 다르면 domain.VersionConflictError이다.
	PatchAlbum(ctx context.Context, id domain.ID, in AlbumPatch) error
	DeleteAlbum(ctx context.Context, id domain.ID) error
	// LockAlbum은 version을 반환한다.
	LockAlbum(ctx context.Context, id domain.ID) (int, error)
	// AlbumEntries는 보이지 않는 사진까지 앨범 순서로 반환한다.
	AlbumEntries(ctx context.Context, id domain.ID) ([]AlbumEntry, error)
	// SaveAlbumEntries는 앨범의 사진을 ids로 바꾸고 version을 올린다. 빠진 사진이 표지이면 표지를 비운다.
	SaveAlbumEntries(ctx context.Context, id domain.ID, ids []domain.ID) error
	// MissingMedia는 없거나 휴지통에 있는 사진의 수이다.
	MissingMedia(ctx context.Context, ids []domain.ID) (int, error)
	TripLive(ctx context.Context, id domain.ID) (bool, error)
}

// AlbumEntry의 Hidden은 사진이나 그 여행이 휴지통에 있어 보이지 않는 사진이다. 되살리면 같은 자리에 다시 나온다.
type AlbumEntry struct {
	MediaID domain.ID
	Hidden  bool
}

func albumTitle(title string) (string, error) {
	title = strings.TrimSpace(title)
	if title == "" || utf8.RuneCountInString(title) > maxAlbumTitle {
		return "", fmt.Errorf("%w: 앨범 이름", domain.ErrValidation)
	}
	return title, nil
}

func (l *Library) signAlbum(ctx context.Context, album Album) (Album, error) {
	var err error
	album.CoverURL, err = l.thumbURL(ctx, album.CoverKey)
	return album, err
}

func (l *Library) ListAlbums(ctx context.Context, _ string, tripID *domain.ID, page ports.PageRequest) (ports.Page[Album], error) {
	albums, err := l.Store.ListAlbums(ctx, tripID, page)
	if err != nil {
		return albums, err
	}
	for i, album := range albums.Items {
		if albums.Items[i], err = l.signAlbum(ctx, album); err != nil {
			return ports.Page[Album]{}, err
		}
	}
	return albums, nil
}

func (l *Library) GetAlbum(ctx context.Context, _ string, id domain.ID) (Album, error) {
	album, err := l.Store.GetAlbum(ctx, id)
	if err != nil {
		return album, err
	}
	return l.signAlbum(ctx, album)
}

func (l *Library) CreateAlbum(ctx context.Context, userSub string, in AlbumInput) (Album, error) {
	var err error
	if in.Title, err = albumTitle(in.Title); err != nil {
		return Album{}, err
	}
	in.MediaIDs = uniqueIDs(in.MediaIDs)
	return l.changeAlbum(ctx, userSub, in.ID, func(ctx context.Context) error {
		if in.TripID != nil {
			live, err := l.Store.TripLive(ctx, *in.TripID)
			if err != nil {
				return err
			}
			if !live {
				return fmt.Errorf("%w: 여행", domain.ErrValidation)
			}
		}
		if err := l.checkAlbumMedia(ctx, in.MediaIDs); err != nil {
			return err
		}
		return l.Store.CreateAlbum(ctx, userSub, in)
	})
}

func (l *Library) PatchAlbum(ctx context.Context, userSub string, id domain.ID, in AlbumPatch) (Album, error) {
	if in.Version < 1 {
		return Album{}, fmt.Errorf("%w: 버전", domain.ErrValidation)
	}
	if in.Title != nil {
		title, err := albumTitle(*in.Title)
		if err != nil {
			return Album{}, err
		}
		in.Title = &title
	}
	return l.changeAlbum(ctx, userSub, id, func(ctx context.Context) error {
		if err := l.checkAlbumVersion(ctx, id, in.Version); err != nil {
			return err
		}
		if cover := in.CoverMediaID.Value; cover != nil {
			entries, err := l.Store.AlbumEntries(ctx, id)
			if err != nil {
				return err
			}
			found := false
			for _, entry := range entries {
				found = found || entry.MediaID == *cover && !entry.Hidden
			}
			if !found {
				return fmt.Errorf("%w: 앨범에 없는 표지", domain.ErrValidation)
			}
		}
		return l.Store.PatchAlbum(ctx, id, in)
	})
}

func (l *Library) DeleteAlbum(ctx context.Context, _ string, id domain.ID) error {
	return l.Store.DeleteAlbum(ctx, id)
}

func (l *Library) UpdateAlbumItems(ctx context.Context, userSub string, id domain.ID, in AlbumItems) (Album, error) {
	if in.Version < 1 || len(in.Add) == 0 && len(in.Remove) == 0 && in.Order == nil {
		return Album{}, fmt.Errorf("%w: 앨범 사진", domain.ErrValidation)
	}
	in.Add = uniqueIDs(in.Add)
	return l.changeAlbum(ctx, userSub, id, func(ctx context.Context) error {
		if err := l.checkAlbumVersion(ctx, id, in.Version); err != nil {
			return err
		}
		if err := l.checkAlbumMedia(ctx, in.Add); err != nil {
			return err
		}
		entries, err := l.Store.AlbumEntries(ctx, id)
		if err != nil {
			return err
		}
		ids, err := arrangeAlbum(entries, in)
		if err != nil {
			return err
		}
		return l.Store.SaveAlbumEntries(ctx, id, ids)
	})
}

func (l *Library) changeAlbum(ctx context.Context, userSub string, id domain.ID, change func(context.Context) error) (Album, error) {
	var album Album
	err := l.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := change(ctx); err != nil {
			return err
		}
		var err error
		album, err = l.GetAlbum(ctx, userSub, id)
		return err
	})
	if err != nil {
		return Album{}, err
	}
	return album, nil
}

func (l *Library) checkAlbumVersion(ctx context.Context, id domain.ID, version int) error {
	current, err := l.Store.LockAlbum(ctx, id)
	if err == nil && current != version {
		err = domain.VersionConflictError{CurrentVersion: current}
	}
	return err
}

func (l *Library) checkAlbumMedia(ctx context.Context, ids []domain.ID) error {
	if len(ids) == 0 {
		return nil
	}
	missing, err := l.Store.MissingMedia(ctx, ids)
	if err == nil && missing > 0 {
		err = fmt.Errorf("%w: 없는 사진 %d장", domain.ErrValidation, missing)
	}
	return err
}

// arrangeAlbum은 Remove, Add, Order를 차례로 적용한 앨범의 순서이다.
// 보이지 않는 사진은 Order에 없으므로 바로 앞에 있던 보이는 사진을 따라간다.
func arrangeAlbum(entries []AlbumEntry, in AlbumItems) ([]domain.ID, error) {
	remove := make(map[domain.ID]bool, len(in.Remove))
	for _, id := range in.Remove {
		remove[id] = true
	}
	kept := make([]AlbumEntry, 0, len(entries)+len(in.Add))
	present := make(map[domain.ID]bool, len(entries)+len(in.Add))
	for _, entry := range entries {
		if !remove[entry.MediaID] {
			kept, present[entry.MediaID] = append(kept, entry), true
		}
	}
	for _, id := range in.Add {
		if !present[id] {
			kept, present[id] = append(kept, AlbumEntry{MediaID: id}), true
		}
	}
	ids := make([]domain.ID, 0, len(kept))
	if in.Order == nil {
		for _, entry := range kept {
			ids = append(ids, entry.MediaID)
		}
		return ids, nil
	}
	following := make(map[domain.ID][]domain.ID) // 보이는 사진과 그 뒤를 따르는 보이지 않는 사진
	visible := 0
	var anchor domain.ID
	for _, entry := range kept {
		switch {
		case !entry.Hidden:
			anchor = entry.MediaID
			following[anchor] = nil
			visible++
		case visible == 0:
			ids = append(ids, entry.MediaID)
		default:
			following[anchor] = append(following[anchor], entry.MediaID)
		}
	}
	for _, id := range in.Order {
		hidden, ok := following[id]
		if !ok {
			return nil, fmt.Errorf("%w: 앨범 순서", domain.ErrValidation)
		}
		ids = append(append(ids, id), hidden...)
		delete(following, id) // 두 번 나오면 거절한다.
	}
	if len(following) != 0 {
		return nil, fmt.Errorf("%w: 앨범 순서에 빠진 사진 %d장", domain.ErrValidation, len(following))
	}
	return ids, nil
}

func uniqueIDs(ids []domain.ID) []domain.ID {
	seen := make(map[domain.ID]bool, len(ids))
	unique := make([]domain.ID, 0, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			unique = append(unique, id)
		}
	}
	return unique
}
