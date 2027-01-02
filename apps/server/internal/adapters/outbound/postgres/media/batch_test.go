package media_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

func (f *libraryFixture) batch(t *testing.T, in app.BatchInput, ids ...domain.ID) app.BatchResult {
	t.Helper()
	for _, id := range ids {
		in.Items = append(in.Items, app.VersionedID{ID: id, Version: libraryScan[int](t, f, "SELECT version FROM media_items WHERE id=$1", id)})
	}
	result, err := f.library.BatchMedia(t.Context(), bob, in)
	must(t, err)
	return result
}

func testLibraryBatch(t *testing.T, f *libraryFixture) {
	trip := f.trip(t)
	a, b, stale, trashed := f.add(t, &trip, ""), f.add(t, nil, ""), f.add(t, nil, "version=4"), f.add(t, nil, "deleted_at=now()")
	f.exec(t, "UPDATE trips SET cover_media_id=$2 WHERE id=$1", trip, a)
	unknown := newID(t)
	before := libraryScan[int](t, f, "SELECT version FROM trips WHERE id=$1", trip)
	items := []app.VersionedID{{ID: a, Version: 1}, {ID: stale, Version: 3}, {ID: trashed, Version: 1}, {ID: unknown, Version: 1}, {ID: b, Version: 1}}
	for _, action := range []app.BatchAction{app.BatchFavorite, app.BatchTrash} {
		result, err := f.library.BatchMedia(t.Context(), alice, app.BatchInput{Action: action, Items: items})
		must(t, err)
		if !slices.Equal(result.Succeeded, []domain.ID{a, b}) || !slices.Equal(result.Missing, []domain.ID{trashed, unknown}) ||
			!slices.Equal(result.Conflicts, []app.BatchConflict{{VersionedID: app.VersionedID{ID: stale, Version: 4}, Reason: app.ConflictVersion}}) {
			t.Errorf("%s: %+v", action, result)
		}
		items[0].Version, items[4].Version = 2, 2
	}
	if n := libraryScan[int](t, f, "SELECT count(*) FROM media_items WHERE is_favorite AND deleted_at IS NOT NULL AND version=3"); n != 2 {
		t.Errorf("바뀐 사진 %d장", n)
	}
	if libraryScan[*domain.ID](t, f, "SELECT cover_media_id FROM trips WHERE id=$1", trip) != nil ||
		libraryScan[int](t, f, "SELECT version FROM trips WHERE id=$1", trip) != before+1 {
		t.Error("지운 사진이 여행의 표지로 남았다")
	}
	if result := f.batch(t, app.BatchInput{Action: app.BatchRestore}, a, b, stale); len(result.Succeeded) != 2 || !slices.Equal(result.Missing, []domain.ID{stale}) {
		t.Errorf("복원 %+v", result)
	}
	// DELETE /media/{id}
	must(t, f.library.TrashMedia(t.Context(), alice, b))
	for _, id := range []domain.ID{b, unknown} {
		if err := f.library.TrashMedia(t.Context(), alice, id); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("휴지통에 있거나 없는 사진의 삭제 %v", err)
		}
	}
	// 여행이 없는 같은 파일이 새로 생겼으면 되살리지 않는다.
	f.add(t, nil, "sha256_hex=(SELECT sha256_hex FROM media_items WHERE id=$2)", b)
	result := f.batch(t, app.BatchInput{Action: app.BatchRestore}, b, trashed)
	if !slices.Equal(result.Succeeded, []domain.ID{trashed}) || len(result.Conflicts) != 1 || result.Conflicts[0].Reason != app.ConflictDuplicate {
		t.Errorf("같은 파일이 있는 복원 %+v", result)
	}
}

func testLibraryBatchSetTrip(t *testing.T, f *libraryFixture) {
	from, to, gone := f.trip(t), f.trip(t), f.trip(t)
	day := func(trip domain.ID, number int, date string) domain.ID {
		id := newID(t)
		f.exec(t, "INSERT INTO trip_days (id,trip_id,day_number,travel_date) VALUES ($1,$2,$3,$4::text::date)", id, trip, number, date)
		return id
	}
	old, newYear, second := day(from, 1, "2027-01-01"), day(to, 1, "2027-01-01"), day(to, 2, "2027-01-02")
	visit := newID(t)
	f.exec(t, `INSERT INTO place_visits (id,state,source,arrived_at,timezone,visited_on,place_name) VALUES ($1,'confirmed','manual',now(),'Asia/Tokyo','2027-01-01','가게')`, visit)
	moved := f.add(t, &from, "day_id=$2,visit_id=$3,taken_at='2027-01-01T00:00:00Z',taken_on='2027-01-01',burst_group_id=$4,is_group_primary=false", old, visit, newID(t))
	// taken_on을 채우기 전의 사진은 여행의 시간대로 날짜를 정한다. 도쿄는 이미 2일이다.
	untagged := f.add(t, &from, "taken_at='2027-01-01T16:00:00Z'")
	timeless := f.add(t, nil, "")
	inTrash := f.add(t, &gone, "taken_on='2027-01-02'")
	same := f.add(t, &from, "day_id=$2", old)
	original := f.add(t, &to, "")
	f.exec(t, "UPDATE media_items SET sha256_hex=(SELECT sha256_hex FROM media_items WHERE id=$2) WHERE id=$1", same, original)
	f.exec(t, "UPDATE trips SET cover_media_id=$2 WHERE id=$1", from, moved)
	f.exec(t, "UPDATE trips SET deleted_at=now() WHERE id=$1", gone)
	already := f.add(t, &to, "day_id=$2", newYear)

	// 충돌한 사진을 가운데에 두어 앞뒤가 모두 저장되는지 확인한다.
	result := f.batch(t, app.BatchInput{Action: app.BatchSetTrip, TripID: &to}, moved, same, untagged, timeless, inTrash, already)
	if !slices.Equal(result.Succeeded, []domain.ID{moved, untagged, timeless, inTrash, already}) || len(result.Missing) != 0 ||
		!slices.Equal(result.Conflicts, []app.BatchConflict{{VersionedID: app.VersionedID{ID: same, Version: 1}, Reason: app.ConflictDuplicate}}) {
		t.Fatalf("결과 %+v", result)
	}
	for id, want := range map[domain.ID]*domain.ID{moved: &newYear, untagged: &second, timeless: nil, inTrash: &second, already: &newYear} {
		var trip, dayID *domain.ID
		must(t, f.conn.QueryRow(t.Context(), "SELECT trip_id,day_id FROM media_items WHERE id=$1", id).Scan(&trip, &dayID))
		if *trip != to || (dayID == nil) != (want == nil) || want != nil && *dayID != *want {
			t.Errorf("옮긴 사진의 여행 %v, 날짜 %v, want %v", trip, dayID, want)
		}
	}
	if !libraryScan[bool](t, f, "SELECT visit_id IS NULL AND card_id IS NULL AND burst_group_id IS NULL AND is_group_primary AND version=2 FROM media_items WHERE id=$1", moved) {
		t.Error("앞 여행의 연결이 남았다")
	}
	if !libraryScan[bool](t, f, "SELECT trip_id=$2 AND day_id=$3 AND version=1 FROM media_items WHERE id=$1", same, from, old) {
		t.Error("충돌한 사진이 바뀌었다")
	}
	if libraryScan[int](t, f, "SELECT version FROM media_items WHERE id=$1", already) != 1 {
		t.Error("이미 그 여행에 있는 사진의 버전이 올랐다")
	}
	if libraryScan[*domain.ID](t, f, "SELECT cover_media_id FROM trips WHERE id=$1", from) != nil {
		t.Error("옮긴 사진이 앞 여행의 표지로 남았다")
	}
	if result := f.batch(t, app.BatchInput{Action: app.BatchSetTrip}, moved); len(result.Succeeded) != 1 ||
		!libraryScan[bool](t, f, "SELECT trip_id IS NULL AND day_id IS NULL FROM media_items WHERE id=$1", moved) {
		t.Errorf("여행에서 빼기 %+v", result)
	}
	for _, trip := range []domain.ID{gone, newID(t)} {
		if _, err := f.library.BatchMedia(t.Context(), alice, app.BatchInput{Action: app.BatchSetTrip, TripID: &trip, Items: []app.VersionedID{{ID: moved, Version: 3}}}); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("휴지통에 있거나 없는 여행 %v", err)
		}
	}
	// 휴지통에 있는 여행의 사진도 되살릴 수 있다.
	hidden := f.add(t, &gone, "deleted_at=now()")
	if result := f.batch(t, app.BatchInput{Action: app.BatchRestore}, hidden); len(result.Succeeded) != 1 {
		t.Errorf("휴지통 여행의 사진 복원 %+v", result)
	}
}

func testLibraryBatchLinks(t *testing.T, f *libraryFixture) {
	trip, burst, place, visit := f.trip(t), newID(t), newID(t), newID(t)
	f.exec(t, "INSERT INTO places (id,name,category,country_code,source,source_id,geom,created_by) VALUES ($1,'가게','restaurant','JP','user',$1::uuid::text,ST_SetSRID(ST_MakePoint(141,43),4326)::geography,$2)", place, alice)
	f.exec(t, `INSERT INTO place_visits (id,place_id,state,source,arrived_at,timezone,visited_on,place_name) VALUES ($1,$2,'confirmed','manual',now(),'Asia/Tokyo','2027-01-01','가게')`, visit, place)
	set := "burst_group_id=$2,taken_at='2027-01-01T00:00:00Z',geom=ST_SetSRID(ST_MakePoint(141,43),4326)::geography,is_group_primary="
	first, second := f.add(t, &trip, set+"true,primary_locked=true", burst), f.add(t, &trip, set+"false", burst)
	if result := f.batch(t, app.BatchInput{Action: app.BatchSetPrimary}, second); len(result.Succeeded) != 1 ||
		!libraryScan[bool](t, f, "SELECT is_group_primary AND primary_locked FROM media_items WHERE id=$1", second) ||
		libraryScan[bool](t, f, "SELECT is_group_primary OR primary_locked OR version<>2 FROM media_items WHERE id=$1", first) {
		t.Errorf("대표 변경 %+v", result)
	}
	if result := f.batch(t, app.BatchInput{Action: app.BatchSetVisit, VisitID: &visit}, first); len(result.Succeeded) != 1 ||
		!libraryScan[bool](t, f, "SELECT visit_id=$2 AND place_id=$3 FROM media_items WHERE id=$1", first, visit, place) {
		t.Errorf("방문 연결 %+v", result)
	}
	if result := f.batch(t, app.BatchInput{Action: app.BatchSetVisit}, first); len(result.Succeeded) != 1 ||
		!libraryScan[bool](t, f, "SELECT visit_id IS NULL AND place_id IS NULL FROM media_items WHERE id=$1", first) {
		t.Errorf("방문 연결 해제 %+v", result)
	}
	if groups, visits := f.jobs(t, app.GroupJob), f.jobs(t, "visit.cluster"); groups != 1 || visits != 0 {
		t.Errorf("대표를 바꾼 뒤의 묶음 작업 %d건, 방문 작업 %d건", groups, visits)
	}
	f.exec(t, "DELETE FROM outbox_jobs")
	// 대표를 지우면 남은 사진의 대표를 다시 골라야 한다. 1분 안의 같은 날짜는 작업 하나이다.
	f.batch(t, app.BatchInput{Action: app.BatchTrash}, second)
	if groups, visits := f.jobs(t, app.GroupJob), f.jobs(t, "visit.cluster"); groups != 1 || visits != 0 {
		t.Errorf("대표를 지운 뒤의 묶음 작업 %d건, 방문 작업 %d건", groups, visits)
	}
	f.batch(t, app.BatchInput{Action: app.BatchRestore}, second)
	if groups, visits := f.jobs(t, app.GroupJob), f.jobs(t, "visit.cluster"); groups != 1 || visits != 1 {
		t.Errorf("되살린 뒤의 묶음 작업 %d건, 방문 작업 %d건", groups, visits)
	}
	f.batch(t, app.BatchInput{Action: app.BatchSetTrip}, first, second)
	if groups, visits := f.jobs(t, app.GroupJob), f.jobs(t, "visit.cluster"); groups != 2 || visits != 1 {
		t.Errorf("옮긴 뒤의 묶음 작업 %d건, 방문 작업 %d건", groups, visits)
	}
}

func testLibraryBatchLimit(t *testing.T, f *libraryFixture) {
	trip := f.trip(t)
	items := make([]app.VersionedID, app.MaxBatch)
	for i := range items {
		items[i] = app.VersionedID{ID: newID(t), Version: 1}
	}
	ids := make([]domain.ID, len(items))
	for i, item := range items {
		ids[i] = item.ID
	}
	f.exec(t, `INSERT INTO media_items (id,uploader_sub,media_type,r2_original_key,sha256_hex,mime_type,byte_size)
		SELECT id,$2,'photo',id::text,encode(sha256(id::text::bytea),'hex'),'image/jpeg',1 FROM unnest($1::uuid[]) id`, ids, alice)
	start := time.Now()
	result, err := f.library.BatchMedia(t.Context(), alice, app.BatchInput{Action: app.BatchSetTrip, TripID: &trip, Items: items})
	must(t, err)
	if len(result.Succeeded) != app.MaxBatch {
		t.Errorf("옮긴 사진 %d장", len(result.Succeeded))
	}
	t.Logf("%d장을 옮긴 시간 %s", app.MaxBatch, time.Since(start).Round(time.Millisecond))
}
