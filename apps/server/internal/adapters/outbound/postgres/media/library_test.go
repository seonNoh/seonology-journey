package media_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	pgkit "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	pgmedia "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/media"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// libraryStorage는 키를 주소로 돌려주고, 백업은 backup에 시작한 것으로 한다.
type libraryStorage struct{ backup time.Time }

func (*libraryStorage) PresignObject(_ context.Context, request ports.ObjectDownload) (ports.SignedURL, error) {
	return ports.SignedURL{URL: "https://r2.test/" + request.Key}, nil
}

func (s *libraryStorage) GetObjectBytes(context.Context, string, *ports.ByteRange) ([]byte, error) {
	return []byte(s.backup.Format(time.RFC3339)), nil
}

type libraryFixture struct {
	*fixture
	library *app.Library
	storage *libraryStorage
	now     time.Time
}

// TestLibrary는 데이터베이스 하나에서 차례로 실행한다. 하위 시험마다 사진을 모두 지우고 시작한다.
func TestLibrary(t *testing.T) {
	f := &libraryFixture{fixture: open(t), storage: new(libraryStorage), now: time.Now()}
	for _, test := range []struct {
		name string
		run  func(*testing.T, *libraryFixture)
	}{
		{"목록과 날짜", testLibraryLists}, {"상세", testLibraryDetail}, {"일괄 처리", testLibraryBatch}, {"여행 옮기기", testLibraryBatchSetTrip},
		{"묶음과 방문", testLibraryBatchLinks}, {"500장", testLibraryBatchLimit}, {"앨범", testLibraryAlbums}, {"휴지통 복원과 앨범", testLibraryAlbumRestore},
		{"지도", testLibraryClusters}, {"정리할 사진", testLibraryCleanup},
	} {
		t.Run(test.name, func(t *testing.T) {
			f.exec(t, "DELETE FROM albums; DELETE FROM outbox_jobs; DELETE FROM ledger_transactions; DELETE FROM media_items; DELETE FROM place_visits; DELETE FROM trips")
			var err error
			// 백업 표식을 기억하므로 시험마다 새로 만든다.
			f.library, err = app.NewLibrary(app.LibraryDeps{Tx: f.db, Jobs: pgkit.Jobs{Source: f.db}, Store: pgmedia.LibraryStore{Source: f.db},
				Storage: f.storage, Now: func() time.Time { return f.now }})
			must(t, err)
			test.run(t, f)
		})
	}
}

// add는 사진을 넣고 열을 바꾼다. set은 UPDATE의 SET 절이다.
func (f *libraryFixture) add(t *testing.T, tripID *domain.ID, set string, args ...any) domain.ID {
	t.Helper()
	id := f.photo(t, tripID)
	if set != "" {
		f.exec(t, "UPDATE media_items SET "+set+" WHERE id=$1", append([]any{id}, args...)...)
	}
	return id
}

func libraryScan[T any](t *testing.T, f *libraryFixture, sql string, args ...any) T {
	t.Helper()
	var value T
	must(t, f.conn.QueryRow(t.Context(), sql, args...).Scan(&value))
	return value
}

func (f *libraryFixture) list(t *testing.T, query ports.MediaListQuery) []domain.ID {
	t.Helper()
	ids := []domain.ID{}
	for {
		page, err := f.library.ListMedia(t.Context(), alice, query)
		must(t, err)
		for _, view := range page.Items {
			ids = append(ids, view.Value.ID)
		}
		if page.NextCursor == nil {
			return ids
		}
		query.Cursor = page.NextCursor
	}
}

func libraryPtr[T any](value T) *T { return &value }

func testLibraryLists(t *testing.T, f *libraryFixture) {
	trip, gone := f.trip(t), f.trip(t)
	visit := newID(t)
	f.exec(t, `INSERT INTO place_visits (id,state,source,arrived_at,timezone,visited_on,place_name) VALUES ($1,'confirmed','manual',now(),'Asia/Tokyo','2027-01-01','가게')`, visit)
	// 촬영 시각이 같은 사진이 쪽의 경계에 걸려도 빠지거나 겹치지 않아야 한다.
	first := f.add(t, &trip, "taken_at='2027-01-01T10:00:00Z',taken_on='2027-01-01',visit_id=$2,is_favorite=true", visit)
	second := f.add(t, &trip, "taken_at='2027-01-01T10:00:00Z',taken_on='2027-01-01'")
	third := f.add(t, nil, "taken_at='2027-01-02T16:00:00Z',taken_on='2027-01-03'")
	plain := f.add(t, nil, "") // 등록한 날짜는 도쿄 시각으로 2027-01-01이다.
	trashed := f.add(t, &trip, "deleted_at=now(),taken_at='2027-01-02T00:00:00Z',taken_on='2027-01-02'")
	f.add(t, &gone, "taken_on='2027-01-02'")
	f.exec(t, "UPDATE trips SET deleted_at=now() WHERE id=$1", gone)
	video := func(mime, set string) domain.ID {
		return f.add(t, nil, "media_type='video',taken_at='2026-12-01T00:00:00Z',taken_on='2026-12-01',mime_type=$2"+set, mime)
	}
	mov, hevc, unknown := video("video/quicktime", ""), video("video/mp4", `,exif_raw='{"codec":"hevc"}'`), video("video/mp4", "")
	h264, done := video("video/mp4", `,exif_raw='{"codec":"h264"}'`), video("video/quicktime", "")
	waiting, broken, web := video("video/quicktime", ",original_state='pending'"), video("video/quicktime", ",processing_status='failed'"), video("video/webm", "")
	f.exec(t, "INSERT INTO media_variants (media_id,kind,r2_key,mime_type,byte_size) VALUES ($1,'playback','playback-key','video/mp4',1),($1,'share','share-key','image/jpeg',1)", done)
	album := newID(t)
	f.exec(t, "INSERT INTO albums (id,title,created_by) VALUES ($1,'앨범',$2)", album, bob)
	f.exec(t, "INSERT INTO album_items (album_id,media_id,position) VALUES ($1,$2,0.5),($1,$3,1.25),($1,$4,1.25),($1,$5,2)", album, second, third, first, trashed)

	videos := []domain.ID{mov, hevc, unknown, h264, done, waiting, broken, web}
	all := append([]domain.ID{third, first, second, plain}, videos...)
	day := func(value string) *domain.Date { return libraryPtr(domain.Date(value)) }
	yes := libraryPtr(true)
	two := ports.PageRequest{Limit: libraryPtr(2)}
	for name, c := range map[string]struct {
		query ports.MediaListQuery
		want  []domain.ID
	}{
		"전체":      {ports.MediaListQuery{PageRequest: two}, all},
		"여행":      {ports.MediaListQuery{TripID: &trip}, []domain.ID{first, second}},
		"방문":      {ports.MediaListQuery{VisitID: &visit}, []domain.ID{first}},
		"즐겨찾기":    {ports.MediaListQuery{Favorite: yes}, []domain.ID{first}},
		"휴지통":     {ports.MediaListQuery{Deleted: yes}, []domain.ID{trashed}},
		"날짜":      {ports.MediaListQuery{From: day("2027-01-01"), To: day("2027-01-01")}, []domain.ID{first, second, plain}},
		"시작 날짜":   {ports.MediaListQuery{From: day("2027-01-02")}, []domain.ID{third}},
		"끝 날짜":    {ports.MediaListQuery{To: day("2026-12-01")}, videos},
		"앨범 순서":   {ports.MediaListQuery{AlbumID: &album, PageRequest: ports.PageRequest{Limit: libraryPtr(1)}}, []domain.ID{second, first, third}},
		"앨범과 여행":  {ports.MediaListQuery{AlbumID: &album, TripID: &trip}, []domain.ID{second, first}},
		"없는 앨범":   {ports.MediaListQuery{AlbumID: libraryPtr(newID(t))}, []domain.ID{}},
		"재생본이 필요": {ports.MediaListQuery{NeedsPlayback: yes, PageRequest: two}, []domain.ID{mov, hevc, unknown}},
	} {
		if got := f.list(t, c.query); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
		if name == "앨범 순서" {
			continue
		}
		dates, err := f.library.ListDates(t.Context(), alice, c.query)
		must(t, err)
		total := 0
		for i, date := range dates {
			if total += date.Count; i > 0 && dates[i-1].Date <= date.Date {
				t.Errorf("%s: 날짜 순서 %v", name, dates)
			}
		}
		if total != len(c.want) {
			t.Errorf("%s: 날짜별 합계 %d, want %d", name, total, len(c.want))
		}
	}
	dates, err := f.library.ListDates(t.Context(), alice, ports.MediaListQuery{})
	must(t, err)
	if want := []app.DateCount{{Date: "2027-01-03", Count: 1}, {Date: "2027-01-01", Count: 3}, {Date: "2026-12-01", Count: 8}}; !slices.Equal(dates, want) {
		t.Errorf("날짜 %v, want %v", dates, want)
	}
	for name, page := range map[string]ports.PageRequest{"101개": {Limit: libraryPtr(101)}, "0개": {Limit: libraryPtr(0)}, "잘못된 커서": {Cursor: libraryPtr("x")}} {
		for _, query := range []ports.MediaListQuery{{PageRequest: page}, {PageRequest: page, AlbumID: &album}} {
			if _, err := f.library.ListMedia(t.Context(), alice, query); !errors.Is(err, domain.ErrValidation) {
				t.Errorf("%s: %v", name, err)
			}
		}
	}
	detail, err := f.library.GetMedia(t.Context(), alice, done)
	must(t, err)
	if len(detail.Variants) != 1 || detail.Variants[0].Kind != domain.VariantPlayback {
		t.Errorf("공유용 사본이 섞인 파생 파일 %+v", detail.Variants)
	}
}

// transaction은 photo를 붙인 거래이다.
func (f *libraryFixture) transaction(t *testing.T, photo domain.ID, owner, visibility string) domain.ID {
	t.Helper()
	id := newID(t)
	f.exec(t, `INSERT INTO ledger_transactions (id,type,occurred_at,occurred_tz,booked_on,total_minor,currency,base_minor_jpy,visibility,created_by)
		VALUES ($1,'expense',now(),'Asia/Tokyo','2027-01-01',100,'JPY',100,$2,$3)`, id, visibility, owner)
	f.exec(t, "INSERT INTO ledger_attachments (transaction_id,media_id) VALUES ($1,$2)", id, photo)
	return id
}

func testLibraryDetail(t *testing.T, f *libraryFixture) {
	f.storage.backup = f.now.Add(-time.Hour).Truncate(time.Second)
	trip, burst := f.trip(t), newID(t)
	in := "burst_group_id=$2,taken_at='2027-01-01T00:00:0%dZ'"
	photo := f.add(t, &trip, fmt.Sprintf(in, 2), burst)
	earlier, trashed := f.add(t, &trip, fmt.Sprintf(in, 1), burst), f.add(t, &trip, fmt.Sprintf(in, 3)+",deleted_at=now()", burst)
	f.exec(t, "INSERT INTO media_embeddings (media_id,frame_ms,embedding) SELECT $1,ms,array_fill(0.1,ARRAY[1024])::vector FROM unnest(ARRAY[20000,10000]) ms", photo)
	shared, secret, theirs := f.transaction(t, photo, alice, "shared"), f.transaction(t, photo, alice, "private"), f.transaction(t, photo, bob, "private")
	deleted := f.transaction(t, photo, alice, "shared")
	f.exec(t, "UPDATE ledger_transactions SET deleted_at=now() WHERE id=$1", deleted)
	for user, want := range map[string][]domain.ID{alice: {secret, shared}, bob: {theirs, shared}} {
		detail, err := f.library.GetMedia(t.Context(), user, photo)
		must(t, err)
		if !slices.Equal(detail.TransactionIDs, want) {
			t.Errorf("%s의 거래 %v, want %v", user, detail.TransactionIDs, want)
		}
		if !slices.Equal(detail.BurstIDs, []domain.ID{earlier, photo}) || !slices.Equal(detail.ScenesMs, []int{10000, 20000}) {
			t.Errorf("묶음 %v, 장면 %v", detail.BurstIDs, detail.ScenesMs)
		}
	}
	detail, err := f.library.GetMedia(t.Context(), bob, trashed)
	must(t, err)
	if detail.Value.DeletedAt == nil || !slices.Equal(detail.BurstIDs, []domain.ID{earlier, photo, trashed}) {
		t.Errorf("휴지통의 사진 %+v", detail)
	}
	if _, err := f.library.GetMedia(t.Context(), bob, newID(t)); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("없는 사진 %v", err)
	}

	// 백업을 시작하기 전에 저장과 대조를 마친 원본에만 값이 있어야 한다.
	old, late := f.storage.backup.Add(-time.Minute), f.storage.backup.Add(time.Minute)
	stored := func(at time.Time, set string) domain.ID {
		return f.add(t, nil, "created_at=$2,updated_at=$3"+set, old, at)
	}
	uploading, verifying := stored(old, ""), stored(old, "")
	f.exec(t, `INSERT INTO media_uploads (id,media_id,role,r2_key,mime_type,byte_size,sha256_hex,status,created_by,expires_at)
		VALUES ($1,$2,'original','again','image/jpeg',1,repeat('0',64),'open',$3,now())`, newID(t), uploading, alice)
	f.exec(t, "INSERT INTO outbox_jobs (id,job_type,payload,status) VALUES ($1,'media.verify',to_jsonb($2::uuid),'queued')", newID(t), verifying)
	for name, c := range map[string]struct {
		id   domain.ID
		want bool
	}{"백업 전": {stored(old, ""), true}, "백업 뒤": {stored(late, ""), false}, "원본 대기": {stored(old, ",original_state='pending'"), false},
		"원본 없음": {stored(old, ",original_state='skipped'"), false}, "처리 실패": {stored(old, ",processing_status='failed'"), false},
		"다시 올리는 중": {uploading, false}, "대조하는 중": {verifying, false}} {
		detail, err := f.library.GetMedia(t.Context(), alice, c.id)
		must(t, err)
		if (detail.BackedUpAt != nil) != c.want || c.want && !detail.BackedUpAt.Equal(f.storage.backup) {
			t.Errorf("%s: %v", name, detail.BackedUpAt)
		}
	}
}

func (f *libraryFixture) jobs(t *testing.T, kind string) int {
	t.Helper()
	return libraryScan[int](t, f, "SELECT count(*) FROM outbox_jobs WHERE job_type=$1", kind)
}

// explain은 순차 탐색을 끈 실행 계획이다.
func (f *libraryFixture) explain(t *testing.T, sql string, args ...any) string {
	t.Helper()
	tx, err := f.conn.Begin(t.Context())
	must(t, err)
	defer func() { _ = tx.Rollback(context.Background()) }()
	_, err = tx.Exec(t.Context(), "SET LOCAL enable_seqscan=off")
	must(t, err)
	rows, err := tx.Query(t.Context(), "EXPLAIN "+sql, args...)
	must(t, err)
	var plan strings.Builder
	for rows.Next() {
		var line string
		must(t, rows.Scan(&line))
		plan.WriteString(line + "\n")
	}
	must(t, rows.Err())
	return plan.String()
}
