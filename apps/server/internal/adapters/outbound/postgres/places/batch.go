package places

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	pgkit "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/place"
)

// SignalStore는 방문 신호, 영수증의 방문, 카드의 좌표와 이동을 읽고 쓴다.
type SignalStore struct{ pgkit.Source }

var _ app.SignalRepo = SignalStore{}

// sigVisitLock은 방문을 저장하는 트랜잭션을 한 줄로 세우는 잠금 번호이다.
// 두 사람의 신호가 한 방문으로 합쳐지므로 사람이나 장소별로 나누지 않는다.
const sigVisitLock int64 = 0x4a5649534954

func (s SignalStore) sigTx(ctx context.Context) (pgkit.Queryer, error) {
	db := s.DB(ctx)
	if _, ok := db.(pgx.Tx); !ok {
		return nil, errors.New("visit signal requires a transaction")
	}
	return db, nil
}

func (s SignalStore) sigLock(ctx context.Context) (pgkit.Queryer, error) {
	db, err := s.sigTx(ctx)
	if err != nil {
		return nil, err
	}
	_, err = db.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", sigVisitLock)
	return db, pgkit.DatabaseError(err)
}

// sigVisitColumns는 방문의 기본 칸이다. 평가, 메뉴, 사진 수는 VisitRepo가 읽는다.
// 합쳐진 장소는 남은 장소의 번호로 읽고, real인 신뢰도는 반올림해 0.9가 0.8999로 읽히지 않게 한다.
const sigVisitColumns = `v.id, coalesce((SELECT p.merged_into FROM places p WHERE p.id = v.place_id), v.place_id), v.place_name,
	v.trip_id, v.day_id, v.card_id, v.state, v.source, v.arrived_at, v.left_at, v.timezone, v.visited_on::text, v.area_code,
	ST_Y(v.geom::geometry), ST_X(v.geom::geometry), round(v.confidence::numeric, 4)::float8, v.visitors, v.candidates, v.note, v.dedup_key,
	v.created_by, v.version, v.created_at, v.updated_at`

func sigScanVisit(row pgx.CollectableRow) (app.Visit, error) {
	var visit app.Visit
	var lat, lng *float64
	var candidates []byte
	if err := row.Scan(&visit.ID, &visit.PlaceID, &visit.PlaceName, &visit.TripID, &visit.DayID, &visit.CardID, &visit.State, &visit.Source,
		&visit.ArrivedAt, &visit.LeftAt, &visit.Timezone, &visit.VisitedOn, &visit.AreaCode, &lat, &lng, &visit.Confidence, &visit.Visitors,
		&candidates, &visit.Note, &visit.DedupKey, &visit.CreatedBy, &visit.Version, &visit.CreatedAt, &visit.UpdatedAt); err != nil {
		return app.Visit{}, err
	}
	visit.Geom = sigPoint(lat, lng)
	return visit, json.Unmarshal(candidates, &visit.Candidates)
}

func sigPoint(lat, lng *float64) *domain.Point {
	if lat == nil || lng == nil {
		return nil
	}
	return &domain.Point{Lat: *lat, Lng: *lng}
}

func sigCollect[T any](ctx context.Context, db pgkit.Queryer, scan pgx.RowToFunc[T], sql string, args ...any) ([]T, error) {
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return nil, pgkit.DatabaseError(err)
	}
	items, err := pgx.CollectRows(rows, scan)
	return items, pgkit.DatabaseError(err)
}

// sigMergeSQL은 visited_on의 색인으로 범위를 줄인 뒤 시각과 장소를 비교한다.
const sigMergeSQL = `SELECT ` + sigVisitColumns + `
FROM place_visits v
WHERE v.deleted_at IS NULL AND v.visited_on BETWEEN $2::timestamptz::date - 7 AND $3::timestamptz::date + 2
	AND v.arrived_at <= $3 AND coalesce(v.left_at, v.arrived_at) >= $2
	AND (v.place_id IN (SELECT p.id FROM places p WHERE p.id = $1::uuid OR p.merged_into = $1::uuid)
		OR (($1::uuid IS NULL OR v.place_id IS NULL) AND $4::float8 IS NOT NULL
			AND ST_DWithin(v.geom, ST_SetSRID(ST_MakePoint($5::float8, $4::float8), 4326)::geography, $6::float8)))
ORDER BY abs(extract(epoch FROM v.arrived_at - ($2::timestamptz + ($3::timestamptz - $2::timestamptz) / 2))), v.id
FOR UPDATE OF v`

// LockMergeTargets는 장소가 같은 방문과, 장소를 정하지 못한 150m 안의 방문을 함께 반환한다.
func (s SignalStore) LockMergeTargets(ctx context.Context, _ string, query app.MergeQuery) ([]app.Visit, error) {
	db, err := s.sigLock(ctx)
	if err != nil {
		return nil, err
	}
	var lat, lng *float64
	if query.Geom != nil {
		lat, lng = &query.Geom.Lat, &query.Geom.Lng
	}
	return sigCollect(ctx, db, sigScanVisit, sigMergeSQL, query.PlaceID, query.From, query.To, lat, lng, float64(place.SignalMeters))
}

const sigKeySQL = `SELECT ` + sigVisitColumns + `, v.deleted_at IS NOT NULL FROM place_visits v WHERE v.dedup_key = ANY($1::text[])`

// sigKeyedRow는 마지막 칸의 휴지통 여부를 따로 읽는다.
type sigKeyedRow struct {
	pgx.CollectableRow
	deleted *bool
}

func (r sigKeyedRow) Scan(targets ...any) error {
	return r.CollectableRow.Scan(append(targets, r.deleted)...)
}

// VisitsByKey는 키가 없어도 잠금을 잡는다. 방문을 저장하는 트랜잭션이 가장 먼저 부르므로 그 뒤의 조회가 모두 최신이다.
func (s SignalStore) VisitsByKey(ctx context.Context, _ string, keys []string) (map[string]*app.Visit, error) {
	db, err := s.sigLock(ctx)
	if err != nil {
		return nil, err
	}
	found := make(map[string]*app.Visit)
	if len(keys) == 0 {
		return found, nil
	}
	_, err = sigCollect(ctx, db, func(row pgx.CollectableRow) (struct{}, error) {
		var deleted bool
		visit, err := sigScanVisit(sigKeyedRow{row, &deleted})
		if err != nil {
			return struct{}{}, err
		}
		if found[*visit.DedupKey] = &visit; deleted {
			found[*visit.DedupKey] = nil
		}
		return struct{}{}, nil
	}, sigKeySQL, keys)
	return found, err
}

// sigLinkSQL은 방문의 장소도 사진에 저장한다. 합쳐진 장소는 남은 장소로 바꾼다.
const sigLinkSQL = `UPDATE media_items SET visit_id = $1, place_id = (SELECT coalesce(p.merged_into, p.id)
		FROM place_visits v JOIN places p ON p.id = v.place_id WHERE v.id = $1 AND v.state <> 'rejected'),
	version = version + 1, updated_at = now()
WHERE id = ANY($2::uuid[]) AND uploader_sub = $3 AND visit_id IS NULL AND deleted_at IS NULL`

func (s SignalStore) LinkMedia(ctx context.Context, userSub string, visitID domain.ID, mediaIDs []domain.ID) error {
	_, err := s.DB(ctx).Exec(ctx, sigLinkSQL, visitID, mediaIDs, userSub)
	return pgkit.DatabaseError(err)
}

const sigLocationSQL = `INSERT INTO location_points (user_sub, recorded_at, geom, accuracy_m, source)
SELECT $1, t.at, ST_SetSRID(ST_MakePoint(t.lng, t.lat), 4326)::geography, t.accuracy, t.source
FROM unnest($2::timestamptz[], $3::float8[], $4::float8[], $5::float8[], $6::text[]) AS t(at, lat, lng, accuracy, source)
ON CONFLICT (user_sub, recorded_at) DO NOTHING`

func (s SignalStore) SaveLocations(ctx context.Context, userSub string, points []app.LocationPoint) error {
	times := make([]time.Time, len(points))
	lats, lngs := make([]float64, len(points)), make([]float64, len(points))
	accuracies := make([]*float64, len(points))
	sources := make([]string, len(points))
	for i, point := range points {
		times[i], lats[i], lngs[i], accuracies[i], sources[i] = point.RecordedAt, point.At.Lat, point.At.Lng, point.AccuracyM, string(point.Source)
	}
	_, err := s.DB(ctx).Exec(ctx, sigLocationSQL, userSub, times, lats, lngs, accuracies, sources)
	return pgkit.DatabaseError(err)
}
