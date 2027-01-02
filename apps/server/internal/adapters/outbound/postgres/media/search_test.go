package media_test

import (
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	pgmedia "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

func testSearch(t *testing.T, a *analysis) {
	ctx := t.Context()
	var collate, ctype string
	must(t, a.conn.QueryRow(ctx, "SELECT datcollate,datctype FROM pg_database WHERE datname=current_database()").Scan(&collate, &ctype))
	if collate != "C" || ctype != "C" {
		t.Fatalf("로캘 %s %s", collate, ctype)
	}
	trip, other := a.trip(t), a.trip(t)
	// 다른 여행의 2,000장이 검색어와 더 가깝다. 기본 설정의 HNSW는 이 사진만 읽고 멈춘다.
	a.exec(t, `INSERT INTO media_items (id,trip_id,uploader_sub,media_type,r2_original_key,sha256_hex,mime_type,byte_size,taken_on,embedding)
		SELECT journey_uuidv7(),CASE WHEN n<=2000 THEN $1::uuid ELSE $2::uuid END,$3,'photo','bulk/'||n,encode(sha256(n::text::bytea),'hex'),'image/jpeg',1,'2027-01-01',
			('['||cos(n*0.0005)||','||sin(n*0.0005)||','||0.1*sin(n)||repeat(',0',1021)||']')::vector
		FROM generate_series(1,2300) n`, other, trip, alice)
	snow, station, place := a.photo(t, &trip), a.photo(t, &trip), a.photo(t, &trip)
	far := a.photo(t, &trip)
	a.set(t, snow, 1, "ai_caption='눈 덮인 강 옆의 마을',ai_tags='{겨울}',taken_on='2027-01-02'")
	a.set(t, station, 1, "ai_caption='역 앞 광장',ai_tags='{札幌駅,駅}',taken_on='2027-01-02'")
	a.set(t, place, 1, "place_label='Otaru Canal',taken_on='2027-01-02'")
	a.set(t, far, 3, "ai_caption='멀리 있는 등대'")
	a.exec(t, "ANALYZE media_items")
	a.models.text = direction(0)
	inTrip := ports.MediaListQuery{TripID: &trip}

	t.Run("한글과 일본어", func(t *testing.T) {
		for text, want := range map[string]domain.ID{"눈 덮인 강": snow, "札幌駅": station, "OTARU": place} {
			if page := a.search(t, text, inTrip); page.Items[0].MediaID != want {
				t.Errorf("%q의 1위 %v, want %v", text, page.Items[0].MediaID, want)
			}
		}
	})
	t.Run("여행 안에서 100장", func(t *testing.T) {
		limit, seen := 40, map[domain.ID]bool{}
		query := inTrip
		query.Limit = &limit
		for {
			page := a.search(t, "등대", query)
			for _, hit := range page.Items {
				if seen[hit.MediaID] {
					t.Errorf("겹친 사진 %v", hit.MediaID)
				}
				seen[hit.MediaID] = true
			}
			if page.NextCursor == nil {
				break
			}
			query.Cursor = page.NextCursor
		}
		ids := make([]domain.ID, 0, len(seen))
		for id := range seen {
			ids = append(ids, id)
		}
		var inside int
		must(t, a.conn.QueryRow(ctx, "SELECT count(*) FROM media_items WHERE id=ANY($1) AND trip_id=$2", ids, trip).Scan(&inside))
		if len(seen) != 101 || inside != 101 { // 벡터 100장과, 벡터에서는 100위 밖인 글자 1장
			t.Errorf("찾은 사진 %d장, 여행 안 %d장", len(seen), inside)
		}
	})
	t.Run("날짜", func(t *testing.T) {
		day := domain.Date("2027-01-02")
		if page := a.search(t, "札幌駅", ports.MediaListQuery{From: &day, To: &day, TripID: &trip}); len(page.Items) != 3 || page.Items[0].MediaID != station {
			t.Errorf("날짜로 거른 결과 %+v", page.Items)
		}
	})
	t.Run("임베딩 장애", func(t *testing.T) {
		limit := 1
		query := inTrip
		query.Limit = &limit
		first := a.search(t, "札幌駅", query)
		a.models.textErr = domain.ErrProviderUnavailable
		defer func() { a.models.textErr = nil }()
		if page := a.search(t, "札幌駅", inTrip); len(page.Items) != 1 || page.Items[0].MediaID != station || page.NextCursor != nil {
			t.Errorf("글자 검색 %+v", page)
		}
		text := "札幌駅"
		query.Cursor, query.Query = first.NextCursor, &text
		if _, err := a.analyzer.Search(ctx, alice, query); !errors.Is(err, domain.ErrProviderUnavailable) {
			t.Errorf("방법이 바뀐 다음 쪽 %v", err)
		}
	})
	t.Run("모든 조건", func(t *testing.T) {
		id, yes, day := newID(t), true, domain.Date("2027-01-02")
		kind, scene, text := domain.MediaVideo, domain.SceneFood, "없음"
		for _, deleted := range []bool{false, true} {
			page := a.search(t, "札幌駅", ports.MediaListQuery{TripID: &id, DayID: &id, CardID: &id, VisitID: &id, AlbumID: &id, MediaType: &kind, Scene: &scene,
				Place: &text, AITag: &text, Favorite: &yes, CollapseBursts: &yes, NeedsPlayback: &yes, From: &day, To: &day, Deleted: &deleted})
			if len(page.Items) != 0 {
				t.Errorf("결과 %+v", page.Items)
			}
		}
	})
	t.Run("색인", func(t *testing.T) {
		a.exec(t, `INSERT INTO media_embeddings (media_id,frame_ms,embedding) SELECT id,0,embedding FROM media_items WHERE r2_original_key LIKE 'bulk/%'`)
		a.exec(t, "ANALYZE media_items; ANALYZE media_embeddings")
		for name, tc := range map[string]struct {
			trip     domain.ID
			settings string
			indexes  []string
		}{
			"사진이 많은 여행": {other, "SET LOCAL enable_seqscan = off", []string{"media_items_embedding_hnsw on media_items m_1 (actual rows=100 "}},
			// 여행의 사진이 적으면 여행 색인으로 모두 읽어 정렬하는 편이 빠르다. 그 계획을 막고 HNSW도 100장을 채우는지 확인한다.
			"사진이 적은 여행": {trip, "SET LOCAL enable_seqscan = off; SET LOCAL enable_bitmapscan = off; SET LOCAL enable_sort = off",
				[]string{"media_items_embedding_hnsw on media_items m_1 (actual rows=100 ", "media_embeddings_hnsw on media_embeddings e (actual rows="}},
		} {
			t.Run(name, func(t *testing.T) {
				plan := a.explain(t, ports.MediaListQuery{TripID: &tc.trip}, tc.settings)
				t.Log("\n" + plan)
				for _, index := range tc.indexes {
					if !strings.Contains(plan, index) {
						t.Errorf("%q가 없다", index)
					}
				}
			})
		}
	})
}

var vectorText = regexp.MustCompile(`'\[[^]]*\]'`)

// explain은 검색을 실제로 실행한 계획이다. 벡터는 줄인다.
func (a *analysis) explain(t *testing.T, filter ports.MediaListQuery, settings string) string {
	t.Helper()
	ctx, embedding := t.Context(), direction(0)
	sql, args := pgmedia.SearchSQL(media.SearchRequest{Filter: filter, Words: []string{"札幌駅"}, Embedding: &embedding})
	tx, err := a.conn.Begin(ctx)
	must(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, pgmedia.SearchSettings+"; "+settings)
	must(t, err)
	rows, err := tx.Query(ctx, "EXPLAIN (ANALYZE, COSTS OFF, TIMING OFF, SUMMARY OFF) "+sql, args...)
	must(t, err)
	lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
	must(t, err)
	return vectorText.ReplaceAllString(strings.Join(lines, "\n"), "'[...]'")
}
