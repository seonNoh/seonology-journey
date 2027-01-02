package media

import (
	"context"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
)

// clusterSQL은 media_items_geometry_gix를 쓰도록 geometry로 비교한다. geography의 &&는 전 세계 범위에서 한 장도 찾지 못한다.
// 칸은 256픽셀 타일의 4분의 1인 64픽셀이다.
var clusterSQL = `SELECT count(*),(array_agg(p.id ORDER BY p.key IS NULL,p.is_favorite DESC,p.ai_score DESC NULLS LAST,p.id))[1],
		(array_agg(p.key ORDER BY p.key IS NULL,p.is_favorite DESC,p.ai_score DESC NULLS LAST,p.id))[1],
		ST_Y(ST_Centroid(ST_Collect(p.point))),ST_X(ST_Centroid(ST_Collect(p.point)))
	FROM (SELECT m.id,m.is_favorite,m.ai_score,m.geom::geometry AS point,` + smallKey + ` AS key FROM media_items m
		WHERE m.geom::geometry && ST_MakeEnvelope($1,$2,$3,$4,4326) AND m.media_type<>'voucher' AND ` + Live("m") + `
			AND ($6::uuid IS NULL OR m.trip_id=$6)
			AND ($7::text IS NULL OR ` + DayOf("m") + `>=$7::text::date) AND ($8::text IS NULL OR ` + DayOf("m") + `<=$8::text::date)) p
	GROUP BY ST_SnapToGrid(p.point,360.0/2^$5::int/4) ORDER BY 1 DESC,2`

func (s LibraryStore) ListClusters(ctx context.Context, query app.ClusterQuery) ([]app.ClusterRow, error) {
	rows, err := s.DB(ctx).Query(ctx, clusterSQL, query.West, query.South, query.East, query.North, query.Zoom, query.TripID, query.From, query.To)
	if err != nil {
		return nil, kit.DatabaseError(err)
	}
	clusters, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (app.ClusterRow, error) {
		var value app.ClusterRow
		err := row.Scan(&value.Count, &value.MediaID, &value.ThumbKey, &value.Center.Lat, &value.Center.Lng)
		return value, err
	})
	return clusters, kit.DatabaseError(err)
}
