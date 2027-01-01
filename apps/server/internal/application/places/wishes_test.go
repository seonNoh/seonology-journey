package places

import (
	"errors"
	"slices"
	"testing"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

func TestWishesShareOneRow(t *testing.T) {
	fake, old, target := newPlacesFake(), placesTestID(), placesTestID()
	fake.places[target], fake.merged[old] = SavedPlace{ID: target}, target
	service := placesService(t, fake, nil)
	first, err := service.CreateWish(t.Context(), placesMe, WishInput{ID: placesTestID(), PlaceID: old, SourceURL: placesPtr("https://example.invalid/p/1")})
	if err != nil || first.PlaceID != target || !first.NotifyNearby || first.AddedBy != placesMe || !slices.Equal(first.LikedBy, []string{placesMe}) {
		t.Fatalf("%+v %v", first, err)
	}
	second, err := service.CreateWish(t.Context(), placesPartner, WishInput{ID: placesTestID(), PlaceID: target, Reason: placesPtr("같이 가기")})
	if err != nil || second.ID != first.ID || second.AddedBy != placesMe || !slices.Equal(second.LikedBy, []string{placesMe, placesPartner}) || *second.Reason != "같이 가기" {
		t.Fatalf("%+v %v", second, err)
	}
	saves := len(fake.calls)
	if again, err := service.CreateWish(t.Context(), placesMe, WishInput{ID: placesTestID(), PlaceID: target}); err != nil || again.Version != second.Version || len(fake.calls) != saves {
		t.Fatalf("%+v %v", again, err)
	}
	for name, in := range map[string]WishInput{"없는 장소": {PlaceID: placesTestID()}, "주소": {PlaceID: target, SourceURL: placesPtr("file:///etc/passwd")}} {
		in.ID = placesTestID()
		if _, err := service.CreateWish(t.Context(), placesMe, in); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestWishesPatch(t *testing.T) {
	fake, id := newPlacesFake(), placesTestID()
	fake.wishes[id] = Wish{ID: id, LikedBy: []string{placesMe, placesPartner}, NotifyNearby: true, Version: 1}
	service := placesService(t, fake, nil)
	got, err := service.PatchWish(t.Context(), placesMe, id, WishPatch{Version: 1, Liked: placesPtr(false), Archived: placesPtr(true), NotifyNearby: placesPtr(false)})
	if err != nil || !slices.Equal(got.LikedBy, []string{placesPartner}) || got.ArchivedAt == nil || got.NotifyNearby {
		t.Fatalf("%+v %v", got, err)
	}
	if got, err = service.PatchWish(t.Context(), placesMe, id, WishPatch{Version: 2, Archived: placesPtr(false)}); err != nil || got.ArchivedAt != nil {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := service.PatchWish(t.Context(), placesMe, id, WishPatch{Version: 1}); !errors.Is(err, domain.ErrVersionConflict) {
		t.Fatal(err)
	}
}
