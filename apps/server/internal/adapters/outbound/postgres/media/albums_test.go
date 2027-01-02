package media_test

import (
	"errors"
	"slices"
	"testing"

	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// albumChanges는 다른 기기에 전달되는 앨범의 변경 수이다.
func (f *libraryFixture) albumChanges(t *testing.T, id domain.ID) int {
	t.Helper()
	return libraryScan[int](t, f, "SELECT count(*) FROM sync_changes WHERE entity='album' AND entity_id=$1::uuid::text", id)
}

func (f *libraryFixture) album(t *testing.T, id domain.ID) app.Album {
	t.Helper()
	album, err := f.library.GetAlbum(t.Context(), bob, id)
	must(t, err)
	return album
}

func testLibraryAlbums(t *testing.T, f *libraryFixture) {
	ctx := t.Context()
	trip, gone := f.trip(t), f.trip(t)
	a, b, c := f.add(t, &trip, "r2_thumb_sm_key='a-sm'"), f.add(t, nil, "r2_thumb_sm_key='b-sm'"), f.add(t, nil, "")
	trashed := f.add(t, nil, "deleted_at=now()")
	id := newID(t)
	album, err := f.library.CreateAlbum(ctx, alice, app.AlbumInput{ID: id, Title: " 겨울 ", TripID: &trip, MediaIDs: []domain.ID{b, a, b}})
	must(t, err)
	if album.Title != "겨울" || album.CreatedBy != alice || album.Version != 1 || !slices.Equal(album.MediaIDs, []domain.ID{b, a}) || *album.CoverURL != "https://r2.test/b-sm" {
		t.Errorf("만든 앨범 %+v", album)
	}
	for name, in := range map[string]app.AlbumInput{"휴지통의 사진": {Title: "x", MediaIDs: []domain.ID{trashed}}, "빈 이름": {Title: " "}, "없는 여행": {Title: "x", TripID: libraryPtr(newID(t))}} {
		in.ID = newID(t)
		if _, err := f.library.CreateAlbum(ctx, alice, in); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// 두 사람이 함께 고치는 자료이므로 상대도 바꿀 수 있다.
	album, err = f.library.UpdateAlbumItems(ctx, bob, id, app.AlbumItems{Version: 1, Add: []domain.ID{c, a}, Order: []domain.ID{c, a, b}})
	must(t, err)
	if album.Version != 2 || !slices.Equal(album.MediaIDs, []domain.ID{c, a, b}) || album.CoverURL != nil {
		t.Errorf("추가하고 정렬한 앨범 %+v", album)
	}
	album, err = f.library.PatchAlbum(ctx, bob, id, app.AlbumPatch{Version: 2, Title: libraryPtr("봄"), CoverMediaID: ports.PatchField[domain.ID]{Set: true, Value: &a}})
	must(t, err)
	if album.Version != 3 || album.Title != "봄" || *album.CoverMediaID != a || *album.CoverURL != "https://r2.test/a-sm" {
		t.Errorf("표지를 정한 앨범 %+v", album)
	}
	if _, err := f.library.PatchAlbum(ctx, bob, id, app.AlbumPatch{Version: 3, CoverMediaID: ports.PatchField[domain.ID]{Set: true, Value: &trashed}}); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("앨범에 없는 표지 %v", err)
	}
	var conflict domain.VersionConflictError
	if _, err := f.library.UpdateAlbumItems(ctx, alice, id, app.AlbumItems{Version: 2, Remove: []domain.ID{a}}); !errors.As(err, &conflict) || conflict.CurrentVersion != 3 {
		t.Errorf("지난 버전 %v", err)
	}
	album, err = f.library.UpdateAlbumItems(ctx, alice, id, app.AlbumItems{Version: 3, Remove: []domain.ID{a}})
	must(t, err)
	if album.Version != 4 || album.CoverMediaID != nil || !slices.Equal(album.MediaIDs, []domain.ID{c, b}) {
		t.Errorf("표지를 뺀 앨범 %+v", album)
	}
	if n := f.albumChanges(t, id); n != 4 {
		t.Errorf("앨범의 변경 순번 %d건", n)
	}

	hidden := newID(t)
	_, err = f.library.CreateAlbum(ctx, bob, app.AlbumInput{ID: hidden, Title: "지운 여행", TripID: &gone})
	must(t, err)
	daily := newID(t)
	_, err = f.library.CreateAlbum(ctx, bob, app.AlbumInput{ID: daily, Title: "일상"})
	must(t, err)
	f.exec(t, "UPDATE trips SET deleted_at=now() WHERE id=$1", gone)
	var ids []domain.ID
	request := ports.PageRequest{Limit: libraryPtr(1)}
	for {
		page, err := f.library.ListAlbums(ctx, alice, nil, request)
		must(t, err)
		for _, album := range page.Items {
			ids = append(ids, album.ID)
		}
		if page.NextCursor == nil {
			break
		}
		request.Cursor = page.NextCursor
	}
	if !slices.Equal(ids, []domain.ID{daily, id}) {
		t.Errorf("앨범 목록 %v", ids)
	}
	page, err := f.library.ListAlbums(ctx, alice, &trip, ports.PageRequest{})
	must(t, err)
	if len(page.Items) != 1 || page.Items[0].ID != id {
		t.Errorf("여행의 앨범 %+v", page.Items)
	}
	must(t, f.library.DeleteAlbum(ctx, bob, id))
	for _, missing := range []domain.ID{id, hidden} {
		if err := f.library.DeleteAlbum(ctx, bob, missing); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("지웠거나 휴지통에 있는 앨범의 삭제 %v", err)
		}
		if _, err := f.library.UpdateAlbumItems(ctx, bob, missing, app.AlbumItems{Version: 1, Remove: []domain.ID{a}}); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("지웠거나 휴지통에 있는 앨범의 변경 %v", err)
		}
	}
	if n := libraryScan[int](t, f, "SELECT count(*) FROM media_items WHERE deleted_at IS NULL"); n != 3 {
		t.Errorf("앨범을 지운 뒤의 사진 %d장", n)
	}
}

func testLibraryAlbumRestore(t *testing.T, f *libraryFixture) {
	gone := f.trip(t)
	a, b, c := f.add(t, nil, "r2_thumb_sm_key='a-sm'"), f.add(t, nil, "r2_thumb_sm_key='b-sm'"), f.add(t, &gone, "")
	id, other := newID(t), newID(t)
	_, err := f.library.CreateAlbum(t.Context(), alice, app.AlbumInput{ID: id, Title: "앨범", MediaIDs: []domain.ID{a, b, c}})
	must(t, err)
	_, err = f.library.CreateAlbum(t.Context(), alice, app.AlbumInput{ID: other, Title: "다른 앨범", MediaIDs: []domain.ID{b}})
	must(t, err)

	f.batch(t, app.BatchInput{Action: app.BatchTrash}, a)
	trashed := f.album(t, id)
	if !slices.Equal(trashed.MediaIDs, []domain.ID{b, c}) || *trashed.CoverURL != "https://r2.test/b-sm" {
		t.Errorf("지운 뒤의 앨범 %+v", trashed)
	}
	// 휴지통에 있는 동안 순서를 바꿔도 자리를 잃지 않는다.
	moved, err := f.library.UpdateAlbumItems(t.Context(), bob, id, app.AlbumItems{Version: trashed.Version, Order: []domain.ID{c, b}})
	must(t, err)
	changes := f.albumChanges(t, id)
	if result := f.batch(t, app.BatchInput{Action: app.BatchRestore}, a); len(result.Succeeded) != 1 {
		t.Fatalf("복원 %+v", result)
	}
	restored := f.album(t, id)
	if !slices.Equal(restored.MediaIDs, []domain.ID{a, c, b}) || *restored.CoverURL != "https://r2.test/a-sm" {
		t.Errorf("되살린 뒤의 앨범 %+v", restored)
	}
	if restored.Version != moved.Version+1 || f.albumChanges(t, id) != changes+1 {
		t.Errorf("되살린 뒤의 버전 %d → %d, 변경 순번 %d → %d", moved.Version, restored.Version, changes, f.albumChanges(t, id))
	}
	if got := f.album(t, other); got.Version != 1 {
		t.Errorf("관계없는 앨범의 버전 %d", got.Version)
	}

	// 지운 여행의 사진을 꺼내도 앨범에 다시 나온다.
	f.exec(t, "UPDATE trips SET deleted_at=now() WHERE id=$1", gone)
	f.batch(t, app.BatchInput{Action: app.BatchSetTrip}, c)
	if got := f.album(t, id); !slices.Equal(got.MediaIDs, []domain.ID{a, c, b}) || got.Version != restored.Version+1 {
		t.Errorf("여행에서 꺼낸 뒤의 앨범 %+v", got)
	}
}
