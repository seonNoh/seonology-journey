package places

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

var _ app.ZoneRepo = Store{}

const zonesColumns = "z.id,z.user_sub,z.label,ST_Y(z.geom::geometry),ST_X(z.geom::geometry),z.radius_m,z.version"

func zonesScan(row pgx.Row) (app.Zone, error) {
	var v app.Zone
	err := row.Scan(&v.ID, &v.UserSub, &v.Label, &v.Geom.Lat, &v.Geom.Lng, &v.RadiusM, &v.Version)
	return v, kit.DatabaseError(err)
}

func (s Store) Zones(ctx context.Context, userSub string) ([]app.Zone, error) {
	rows, err := s.DB(ctx).Query(ctx, "SELECT "+zonesColumns+" FROM private_zones z WHERE z.user_sub=$1 ORDER BY z.label,z.id", userSub)
	return placesCollect(rows, err, zonesScan)
}

func (s Store) InsertZone(ctx context.Context, userSub string, in app.ZoneInput) (app.Zone, error) {
	if in.RadiusM == nil {
		return app.Zone{}, domain.ErrValidation
	}
	return zonesScan(s.DB(ctx).QueryRow(ctx, `INSERT INTO private_zones AS z (id,user_sub,label,geom,radius_m)
		VALUES ($1,$2,$3,ST_SetSRID(ST_MakePoint($4::float8,$5::float8),4326)::geography,$6) RETURNING `+zonesColumns,
		in.ID, userSub, in.Label, in.Geom.Lng, in.Geom.Lat, *in.RadiusM))
}

func (s Store) DeleteZone(ctx context.Context, userSub string, id domain.ID) error {
	return placesExec(ctx, s.DB(ctx), "DELETE FROM private_zones WHERE id=$1 AND user_sub=$2", id, userSub)
}

func (s Store) InZones(ctx context.Context, userSub string, points []domain.Point) ([]bool, error) {
	if len(points) == 0 {
		return nil, nil
	}
	lng, lat := make([]float64, len(points)), make([]float64, len(points))
	for i, point := range points {
		lng[i], lat[i] = point.Lng, point.Lat
	}
	rows, err := s.DB(ctx).Query(ctx, `SELECT EXISTS (SELECT 1 FROM private_zones z WHERE z.user_sub=$1
			AND ST_DWithin(z.geom,ST_SetSRID(ST_MakePoint(h.lng,h.lat),4326)::geography,z.radius_m))
		FROM unnest($2::float8[],$3::float8[]) WITH ORDINALITY AS h(lng,lat,n) ORDER BY h.n`, userSub, lng, lat)
	inside, err := placesCollect(rows, err, func(row pgx.Row) (bool, error) {
		var value bool
		err := row.Scan(&value)
		return value, err
	})
	if err == nil && len(inside) != len(points) {
		err = fmt.Errorf("기록 제외 구역: 좌표 %d개의 결과가 %d개", len(points), len(inside))
	}
	return inside, err
}
