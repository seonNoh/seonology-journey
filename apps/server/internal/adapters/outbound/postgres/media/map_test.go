package media_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	pgkit "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	pgmedia "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/media"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

func testLibraryClusters(t *testing.T, f *libraryFixture) {
	trip := f.trip(t)
	// 일본 중부에 3,000장을 고르게 둔다.
	f.exec(t, `INSERT INTO media_items (id,trip_id,uploader_sub,media_type,r2_original_key,sha256_hex,mime_type,byte_size,taken_on,geom)
		SELECT journey_uuidv7(),$1,$2,'photo','map/'||n,encode(sha256(n::text::bytea),'hex'),'image/jpeg',1,date '2027-01-01'+n%2,
			ST_SetSRID(ST_MakePoint(138.01+n%60*0.049,34.01+n/60*0.059),4326)::geography FROM generate_series(0,2999) n`, trip, alice)
	at := "geom=ST_SetSRID(ST_MakePoint($2,$3),4326)::geography"
	f.add(t, nil, at+",media_type='voucher'", 139.0, 35.0)
	f.add(t, nil, at+",deleted_at=now()", 139.0, 35.0)
	paris := f.add(t, nil, at, 2.35, 48.85)
	f.add(t, nil, "") // 위치를 모르는 사진
	f.exec(t, "ANALYZE media_items")

	count := func(query app.ClusterQuery) (photos int, clusters []app.Cluster) {
		t.Helper()
		clusters, err := f.library.ListClusters(t.Context(), bob, query)
		must(t, err)
		for _, cluster := range clusters {
			photos += cluster.Count
		}
		return photos, clusters
	}
	japan := app.ClusterQuery{West: 138, South: 34, East: 141, North: 37, Zoom: 8}
	world := app.ClusterQuery{West: -180, South: -85, East: 180, North: 85}
	if n, clusters := count(japan); n != 3000 || len(clusters) < 2 {
		t.Errorf("일본의 사진 %d장, 칸 %d개", n, len(clusters))
	}
	for _, zoom := range []int{0, 3, 20} {
		world.Zoom = zoom
		n, clusters := count(world)
		if n != 3001 {
			t.Errorf("배율 %d, 전 세계의 사진 %d장", zoom, n)
		}
		t.Logf("배율 %d: 사진 %d장, 칸 %d개", zoom, n, len(clusters))
	}
	world.Zoom = 3
	world.TripID = &trip
	if n, _ := count(world); n != 3000 {
		t.Errorf("여행의 사진 %d장", n)
	}
	first := domain.Date("2027-01-01")
	world.From, world.To = &first, &first
	if n, _ := count(world); n != 1500 {
		t.Errorf("하루의 사진 %d장", n)
	}

	// 처리하지 않은 사진만 있는 칸은 썸네일이 없고, 한 장이라도 있으면 그 사진이 대표이다.
	europe := app.ClusterQuery{West: 0, South: 40, East: 10, North: 50, Zoom: 5}
	_, clusters := count(europe)
	if len(clusters) != 1 || clusters[0].MediaID != paris || clusters[0].ThumbURL != nil || fmt.Sprintf("%.2f %.2f", clusters[0].Center.Lat, clusters[0].Center.Lng) != "48.85 2.35" {
		t.Errorf("처리하지 않은 칸 %+v", clusters)
	}
	ready := f.add(t, nil, at, 2.35, 48.85)
	f.exec(t, "UPDATE media_items SET is_favorite=true WHERE id=$1", paris)
	f.exec(t, "INSERT INTO media_variants (media_id,kind,r2_key,mime_type,byte_size) VALUES ($1,'sm','paris-sm','image/webp',1)", ready)
	if _, clusters = count(europe); len(clusters) != 1 || clusters[0].Count != 2 || clusters[0].MediaID != ready || *clusters[0].ThumbURL != "https://r2.test/paris-sm" {
		t.Errorf("썸네일이 있는 칸 %+v", clusters)
	}

	// 실제로 실행한 SQL의 계획을 본다.
	sent := &sentQuery{Source: f.db}
	_, err := pgmedia.LibraryStore{Source: sent}.ListClusters(t.Context(), japan)
	must(t, err)
	if plan := f.explain(t, sent.sql, sent.args...); !strings.Contains(plan, "media_items_geometry_gix") {
		t.Errorf("색인을 쓰지 않는다\n%s", plan)
	} else {
		t.Logf("실행 계획\n%s", plan)
	}
}

// sentQuery는 마지막으로 보낸 조회를 기억한다.
type sentQuery struct {
	pgkit.Source
	sql  string
	args []any
}

type sentQueryer struct {
	pgkit.Queryer
	sent *sentQuery
}

func (s *sentQuery) DB(ctx context.Context) pgkit.Queryer { return sentQueryer{s.Source.DB(ctx), s} }

func (q sentQueryer) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	q.sent.sql, q.sent.args = sql, args
	return q.Queryer.Query(ctx, sql, args...)
}
