package media

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/place"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// TrackStore는 이동 경로의 저장소이다.
type TrackStore struct{ kit.Source }

var _ app.TrackStore = TrackStore{}

func (s TrackStore) LockTrip(ctx context.Context, tripID domain.ID) error {
	var found bool
	err := s.DB(ctx).QueryRow(ctx, "SELECT true FROM trips WHERE id=$1 AND deleted_at IS NULL FOR SHARE", tripID).Scan(&found)
	return kit.DatabaseError(err)
}

func (s TrackStore) PrivateZones(ctx context.Context, userSub string) ([]place.Zone, error) {
	rows, err := s.DB(ctx).Query(ctx, "SELECT ST_Y(geom::geometry),ST_X(geom::geometry),radius_m::float8 FROM private_zones WHERE user_sub=$1", userSub)
	if err != nil {
		return nil, kit.DatabaseError(err)
	}
	zones, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (place.Zone, error) {
		var zone place.Zone
		err := row.Scan(&zone.Center.Lat, &zone.Center.Lng, &zone.RadiusM)
		return zone, err
	})
	return zones, kit.DatabaseError(err)
}

// InsertTracks는 시작 시각의 여행지 날짜로 날짜를 연결한다.
func (s TrackStore) InsertTracks(ctx context.Context, userSub string, tripID domain.ID, tracks []app.TrackInput) error {
	ids, modes, lines := make([]domain.ID, len(tracks)), make([]string, len(tracks)), make([]string, len(tracks))
	started, ended, meters := make([]time.Time, len(tracks)), make([]time.Time, len(tracks)), make([]int, len(tracks))
	for i, track := range tracks {
		ids[i], modes[i], lines[i], started[i], ended[i], meters[i] = track.ID, track.Mode, track.Polyline, track.StartedAt, track.EndedAt, track.DistanceM
	}
	_, err := s.DB(ctx).Exec(ctx, `INSERT INTO trip_tracks (id,trip_id,day_id,user_sub,mode,started_at,ended_at,geom,distance_m)
		SELECT v.id,t.id,d.id,$2,v.mode,v.started_at,v.ended_at,ST_LineFromEncodedPolyline(v.line,5)::geography,v.distance_m
		FROM unnest($3::uuid[],$4::text[],$5::text[],$6::timestamptz[],$7::timestamptz[],$8::int[]) AS v(id,mode,line,started_at,ended_at,distance_m)
			JOIN trips t ON t.id=$1
			LEFT JOIN trip_days d ON d.trip_id=t.id AND d.travel_date=(v.started_at AT TIME ZONE t.timezone)::date
		ORDER BY v.started_at,v.id
		ON CONFLICT DO NOTHING`, tripID, userSub, ids, modes, lines, started, ended, meters)
	return kit.DatabaseError(err)
}

func (s TrackStore) ListTracks(ctx context.Context, tripID domain.ID, page ports.PageRequest) (ports.Page[app.Track], error) {
	limit, cursor, err := kit.CursorParams[kit.TimeCursor](page)
	if err != nil {
		return ports.Page[app.Track]{}, err
	}
	var after *time.Time
	var afterID *domain.ID
	if cursor != nil {
		at := cursor.Time()
		after, afterID = &at, &cursor.ID
	}
	db := s.DB(ctx)
	var found bool
	if err := db.QueryRow(ctx, "SELECT true FROM trips WHERE id=$1 AND deleted_at IS NULL", tripID).Scan(&found); err != nil {
		return ports.Page[app.Track]{}, kit.DatabaseError(err)
	}
	rows, err := db.Query(ctx, "SELECT "+TrackColumns+` FROM trip_tracks t
		WHERE t.trip_id=$1 AND ($2::timestamptz IS NULL OR (t.started_at,t.id)>($2,$3::uuid))
		ORDER BY t.started_at,t.id LIMIT $4`, tripID, after, afterID, limit+1)
	if err != nil {
		return ports.Page[app.Track]{}, kit.DatabaseError(err)
	}
	tracks, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (app.Track, error) { return ScanTrack(row) })
	if err != nil {
		return ports.Page[app.Track]{}, kit.DatabaseError(err)
	}
	return kit.MakeCursorPage(tracks, limit, func(track app.Track) kit.TimeCursor { return kit.NewTimeCursor(track.StartedAt, track.ID) })
}
