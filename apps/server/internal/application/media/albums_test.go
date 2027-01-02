package media

import (
	"errors"
	"testing"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

func TestArrangeAlbum(t *testing.T) {
	ids := func(values ...byte) []domain.ID {
		list := []domain.ID{}
		for _, n := range values {
			list = append(list, libraryID(n))
		}
		return list
	}
	// 9는 맨 앞, 8은 1의 뒤에 있는 휴지통의 사진이다.
	entries := []AlbumEntry{{libraryID(9), true}, {libraryID(1), false}, {libraryID(8), true}, {libraryID(2), false}, {libraryID(3), false}}
	for _, c := range []struct {
		name string
		in   AlbumItems
		want []byte
	}{
		{"추가", AlbumItems{Add: ids(4, 2)}, []byte{9, 1, 8, 2, 3, 4}},
		{"제거", AlbumItems{Remove: ids(1, 8, 7)}, []byte{9, 2, 3}},
		{"빼고 다시 넣기", AlbumItems{Remove: ids(1), Add: ids(1)}, []byte{9, 8, 2, 3, 1}},
		{"정렬", AlbumItems{Order: ids(3, 1, 2)}, []byte{9, 3, 1, 8, 2}},
		{"함께", AlbumItems{Remove: ids(2), Add: ids(4), Order: ids(4, 3, 1)}, []byte{9, 4, 3, 1, 8}},
	} {
		got, err := arrangeAlbum(entries, c.in)
		if err != nil || !sameIDs(got, c.want...) {
			t.Errorf("%s: %v %v, want %v", c.name, got, err, c.want)
		}
	}
	for name, order := range map[string][]domain.ID{"빠짐": ids(1, 2), "없는 사진": ids(1, 2, 3, 4), "중복": ids(1, 2, 2), "휴지통의 사진": ids(1, 2, 3, 8), "빈 순서": ids()} {
		if _, err := arrangeAlbum(entries, AlbumItems{Order: order}); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAlbumTitle(t *testing.T) {
	if got, err := albumTitle("  겨울 "); got != "겨울" || err != nil {
		t.Errorf("%q %v", got, err)
	}
	if _, err := albumTitle(" \n"); !errors.Is(err, domain.ErrValidation) {
		t.Error(err)
	}
}
