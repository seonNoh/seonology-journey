package media_test

import (
	"errors"
	"slices"
	"testing"

	pgmedia "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/media"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

func testLibraryCleanup(t *testing.T, f *libraryFixture) {
	trip, other, burst := f.trip(t), f.trip(t), newID(t)
	ready := ",dhash=$2::text::bit(64)"
	zero, near := uint64(0), uint64(0b111)
	bits := func(hash uint64) string { return *pgmedia.HashBits(&hash) }
	primary := f.add(t, &trip, "taken_at='2027-01-01T01:00:00Z',burst_group_id=$2", burst)
	rest := f.add(t, &trip, "taken_at='2027-01-01T01:00:01Z',burst_group_id=$2,is_group_primary=false,byte_size=70", burst)
	heic := f.add(t, &trip, "taken_at='2027-01-01T02:00:00Z',width_px=4000,height_px=3000"+ready, bits(zero))
	jpeg := f.add(t, &trip, "taken_at='2027-01-01T02:00:01Z',width_px=2000,height_px=1500,byte_size=30"+ready, bits(near))
	large := "media_type='video',mime_type='video/mp4',byte_size=600000000,taken_at=$2::text::timestamptz"
	older, newer := f.add(t, &other, large, "2027-01-02T00:00:00Z"), f.add(t, &trip, large, "2027-01-03T00:00:00Z")
	f.add(t, &trip, large+",is_favorite=true", "2027-01-03T00:00:00Z")
	f.add(t, &trip, large+",deleted_at=now()", "2027-01-03T00:00:00Z")
	f.add(t, &trip, large+",original_state='skipped'", "2027-01-03T00:00:00Z") // 서버에 원본이 없다.

	list := func(tripID *domain.ID) (groups []app.CleanupGroup) {
		request := ports.PageRequest{Limit: libraryPtr(1)}
		for {
			page, err := f.library.ListCleanup(t.Context(), bob, tripID, request)
			must(t, err)
			groups = append(groups, page.Items...)
			if page.NextCursor == nil {
				return groups
			}
			request.Cursor = page.NextCursor
		}
	}
	type group struct {
		kind  app.CleanupKind
		items []domain.ID
		keep  []domain.ID
		size  int64
	}
	all := []group{{app.CleanupBurst, []domain.ID{primary, rest}, []domain.ID{primary}, 70}, {app.CleanupDuplicate, []domain.ID{heic, jpeg}, []domain.ID{heic}, 30},
		{app.CleanupLargeVideo, []domain.ID{newer}, nil, 600_000_000}, {app.CleanupLargeVideo, []domain.ID{older}, nil, 600_000_000}}
	for name, c := range map[string]struct {
		trip *domain.ID
		want []group
	}{"전체": {nil, all}, "여행": {&trip, all[:3]}, "다른 여행": {&other, all[3:]}} {
		got := list(c.trip)
		if len(got) != len(c.want) {
			t.Errorf("%s: 묶음 %d개, want %d", name, len(got), len(c.want))
			continue
		}
		for i, want := range c.want {
			ids := []domain.ID{}
			for _, item := range got[i].Items {
				ids = append(ids, item.Value.ID)
			}
			if got[i].Kind != want.kind || !slices.Equal(ids, want.items) || !slices.Equal(got[i].KeepIDs, want.keep) || got[i].ByteSize != want.size {
				t.Errorf("%s의 %d번째 묶음 %s %v, 남김 %v, 크기 %d", name, i, got[i].Kind, ids, got[i].KeepIDs, got[i].ByteSize)
			}
		}
	}
	// 보던 묶음을 정리해도 다음 쪽이 이어진다.
	page, err := f.library.ListCleanup(t.Context(), bob, nil, ports.PageRequest{Limit: libraryPtr(1)})
	must(t, err)
	f.batch(t, app.BatchInput{Action: app.BatchTrash}, rest)
	page, err = f.library.ListCleanup(t.Context(), bob, nil, ports.PageRequest{Limit: libraryPtr(1), Cursor: page.NextCursor})
	must(t, err)
	if len(page.Items) != 1 || page.Items[0].Kind != app.CleanupDuplicate {
		t.Errorf("정리한 뒤의 다음 쪽 %+v", page.Items)
	}
	for _, request := range []ports.PageRequest{{Limit: libraryPtr(101)}, {Cursor: libraryPtr("x")}} {
		if _, err := f.library.ListCleanup(t.Context(), bob, nil, request); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("잘못된 쪽 %v", err)
		}
	}
}
