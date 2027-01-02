package media_test

import (
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

func testGroupJob(t *testing.T, a *analysis) {
	type state struct {
		group   *domain.ID
		primary bool
		version int
	}
	read := func(id domain.ID) state {
		var s state
		must(t, a.conn.QueryRow(t.Context(), "SELECT burst_group_id,is_group_primary,version FROM media_items WHERE id=$1", id).Scan(&s.group, &s.primary, &s.version))
		return s
	}
	for name, scope := range map[string]func(*testing.T) *domain.ID{
		"여행":    func(t *testing.T) *domain.ID { trip := a.trip(t); return &trip },
		"여행 없음": func(*testing.T) *domain.ID { return nil },
	} {
		t.Run(name, func(t *testing.T) {
			trip, start := scope(t), time.Date(2027, 1, 1, 23, 59, 30, 0, time.UTC)
			var ids []domain.ID
			for i := range 7 { // 0초부터 72초까지, 자정을 넘긴다.
				id := a.photo(t, trip)
				a.set(t, id, 0, "taken_at=$3,sharpness=$4", start.Add(time.Duration(i*12)*time.Second), 10-i)
				ids = append(ids, id)
			}
			a.exec(t, "UPDATE media_items SET primary_locked=true WHERE id=$1", ids[3])
			a.exec(t, "UPDATE media_items SET is_favorite=true WHERE id=$1", ids[1])
			for _, day := range []domain.Date{"2027-01-01", "2027-01-02"} {
				must(t, a.run(t, media.GroupJob, media.GroupPayload{TripID: trip, Day: day}, 1))
				for i, id := range ids {
					s := read(id)
					if i < 6 && (s.group == nil || *s.group != ids[0] || s.primary != (i == 3)) || i == 6 && (s.group != nil || !s.primary) {
						t.Errorf("%s, %d번째 사진 %+v", day, i, s)
					}
				}
			}
			if s := read(ids[0]); s.version != 2 {
				t.Errorf("결과가 같은데 버전을 올렸다: %d", s.version)
			}
			// 둘만 남기고 멀리 떨어뜨리면 묶음이 풀린다.
			a.exec(t, "UPDATE media_items SET deleted_at=now() WHERE id=ANY($1)", ids[2:])
			a.exec(t, "UPDATE media_items SET geom=ST_SetSRID(ST_MakePoint(139+n.i*0.001,35),4326)::geography FROM unnest($1::uuid[]) WITH ORDINALITY n(id,i) WHERE media_items.id=n.id", ids[:2])
			must(t, a.run(t, media.GroupJob, media.GroupPayload{TripID: trip, Day: "2027-01-01"}, 1))
			if s := read(ids[0]); s.group != nil || !s.primary {
				t.Errorf("떨어진 사진의 묶음 %+v", s)
			}
		})
	}
	t.Run("지워진 여행", func(t *testing.T) {
		missing := newID(t)
		must(t, a.run(t, media.GroupJob, media.GroupPayload{TripID: &missing, Day: "2027-01-01"}, 1))
	})
}
