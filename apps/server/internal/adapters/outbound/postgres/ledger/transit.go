// 교통카드 역 이름의 SQL.

package ledger

import (
	"context"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
)

// stationsSQL은 이름을 적은 모든 역과, 내 기록에 있지만 이름이 없는 역이다. $1은 조회하는 사람이다.
var stationsSQL = `SELECT s.region::int,s.line::int,s.station::int,s.name FROM transit_station_codes s
	UNION ALL
	SELECT DISTINCT v.region,v.line,v.station,NULL::text FROM ledger_captures c
		CROSS JOIN LATERAL (VALUES (c.parsed->'from'),(c.parsed->'to')) AS p(code)
		CROSS JOIN LATERAL (SELECT (p.code->>'region')::int AS region,(p.code->>'line')::int AS line,(p.code->>'station')::int AS station) v
	WHERE c.source='nfc' AND jsonb_typeof(p.code)='object' AND ` + kit.VisibleClause("c", 1) + `
		AND NOT EXISTS (SELECT 1 FROM transit_station_codes s WHERE s.region=v.region AND s.line=v.line AND s.station=v.station)
	ORDER BY 1,2,3`

func (r Repository) TransitStations(ctx context.Context, userSub string) ([]app.TransitStation, error) {
	rows, err := r.DB(ctx).Query(ctx, stationsSQL, userSub)
	return collect(rows, err, func(row pgx.Row) (app.TransitStation, error) {
		var v app.TransitStation
		return v, row.Scan(&v.Region, &v.Line, &v.Station, &v.Name)
	})
}

// SaveTransitStation은 이름이 바뀌면 그 역이 있는 두 사람의 기록도 version을 올린다. 역 이름의 표에는 변경 순번이 없다.
func (r Repository) SaveTransitStation(ctx context.Context, _ string, v app.TransitStation) error {
	db := r.DB(ctx)
	tag, err := db.Exec(ctx, `INSERT INTO transit_station_codes AS s (region,line,station,name) VALUES ($1,$2,$3,$4)
		ON CONFLICT (region,line,station) DO UPDATE SET name=excluded.name WHERE s.name<>excluded.name`, v.Region, v.Line, v.Station, v.Name)
	if err != nil || tag.RowsAffected() == 0 {
		return kit.DatabaseError(err)
	}
	_, err = db.Exec(ctx, `WITH locked AS (SELECT c.id FROM ledger_captures c WHERE c.source='nfc'
			AND (c.parsed->'from' @> jsonb_build_object('region',$1::int,'line',$2::int,'station',$3::int)
				OR c.parsed->'to' @> jsonb_build_object('region',$1::int,'line',$2::int,'station',$3::int)) ORDER BY c.id FOR UPDATE)
		UPDATE ledger_captures c SET version=c.version+1,updated_at=now() FROM locked WHERE c.id=locked.id`, v.Region, v.Line, v.Station)
	return kit.DatabaseError(err)
}
