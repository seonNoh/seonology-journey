// Package places는 장소, 방문, 찜, 기록 제외 구역의 PostgreSQL 저장소이다.
//
// 장소와 방문은 두 사람이 함께 본다. 거래와 영수증을 읽는 SQL에는 모두 kit.VisibleClause를 넣는다.
package places

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/place"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// Store는 PlaceRepo, VisitRepo, WishRepo, ZoneRepo를 구현한다.
type Store struct{ kit.Source }

var _ app.PlaceRepo = Store{}

const (
	placesHistoryVisits = 50
	placesHistoryDishes = 300
	placesHistoryMedia  = 60
)

const (
	placesConfirmed  = "v.place_id=p.id AND v.state='confirmed' AND v.deleted_at IS NULL"
	placesActiveWish = "w.place_id=p.id AND w.archived_at IS NULL AND w.deleted_at IS NULL"
	placesPoint      = "ST_SetSRID(ST_MakePoint($%d::float8,$%d::float8),4326)::geography"
	// placesLiveMedia는 사진과 그 여행이 모두 휴지통에 없는 조건이다.
	placesLiveMedia = "m.deleted_at IS NULL AND (m.trip_id IS NULL OR EXISTS (SELECT 1 FROM trips WHERE trips.id=m.trip_id AND trips.deleted_at IS NULL))"
	placesAverage   = "(SELECT avg(r.stars)::float8 FROM visit_ratings r JOIN place_visits v ON v.id=r.visit_id WHERE " + placesConfirmed + ")"
)

// placesSurvivor는 $1의 장소가 합쳐졌으면 끝까지 따라가 남은 장소의 번호이다.
const placesSurvivor = `(WITH RECURSIVE chain AS (
		SELECT id,merged_into,0 AS depth FROM places WHERE id=$1
		UNION ALL SELECT n.id,n.merged_into,c.depth+1 FROM places n JOIN chain c ON n.id=c.merged_into WHERE c.depth<10
	) SELECT id FROM chain WHERE merged_into IS NULL LIMIT 1)`

// placesVisitSpent는 방문 v에 연결된 지출이다. viewer는 조회하는 사람의 자리이다. 연결된 거래가 없으면 NULL이다.
func placesVisitSpent(viewer int) string {
	return "(SELECT sum(" + placesSigned + ")::bigint FROM ledger_transactions t WHERE t.visit_id=v.id AND " + placesSpending(viewer) + ")"
}

// placesSigned는 환불을 뺀 엔 금액이다.
const placesSigned = "CASE WHEN t.type='refund' THEN -t.base_minor_jpy ELSE t.base_minor_jpy END"

// placesSpending은 조회하는 사람이 볼 수 있는 지출이다. 가계부의 합계와 같은 조건이다.
func placesSpending(viewer int) string {
	return "t.type IN ('expense','refund') AND t.status<>'voided' AND t.deleted_at IS NULL AND " + kit.VisibleClause("t", viewer)
}

// placesColumns는 장소 p와 두 사람이 남긴 기록의 요약이다. placesScan과 순서가 같다. distance는 거리를 계산하는 식이다.
func placesColumns(viewer int, distance string) string {
	return `p.id,p.source,p.name,p.name_ko,p.name_ja,f.alias,p.category,f.cuisine,p.country_code,p.area_code,a.name,p.address,p.phone,p.website,
		p.opening_hours,p.indoor,ST_Y(p.geom::geometry),ST_X(p.geom::geometry),p.google_place_id,f.memo,coalesce(f.tags,'{}'),
		coalesce((SELECT m.r2_thumb_sm_key FROM media_items m WHERE m.id=f.cover_media_id AND ` + placesLiveMedia + `),
			(SELECT m.r2_thumb_sm_key FROM media_items m WHERE m.place_id=p.id AND m.media_type<>'voucher' AND m.r2_thumb_sm_key IS NOT NULL AND ` + placesLiveMedia + `
				ORDER BY m.is_favorite DESC,m.taken_at DESC NULLS LAST,m.id DESC LIMIT 1)),
		coalesce(f.hidden,false),(SELECT count(*) FROM place_visits v WHERE ` + placesConfirmed + `)::int,
		(SELECT max(v.visited_on)::text FROM place_visits v WHERE ` + placesConfirmed + `),` + placesAverage + `,
		ARRAY(SELECT latest.user_sub FROM (SELECT DISTINCT ON (r.user_sub) r.user_sub,r.again FROM visit_ratings r JOIN place_visits v ON v.id=r.visit_id
			WHERE ` + placesConfirmed + ` AND r.again IS NOT NULL ORDER BY r.user_sub,v.arrived_at DESC,v.id DESC) latest WHERE latest.again=1 ORDER BY 1),
		EXISTS (SELECT 1 FROM wish_places w WHERE ` + placesActiveWish + `),
		coalesce((SELECT percentile_cont(0.5) WITHIN GROUP (ORDER BY spent.jpy::float8/spent.people) FROM (
			SELECT ` + placesVisitSpent(viewer) + ` AS jpy,greatest(cardinality(v.visitors),1) AS people FROM place_visits v WHERE ` + placesConfirmed + `) spent
			WHERE spent.jpy IS NOT NULL)::bigint,p.spend_per_person_jpy),
		` + distance + `,p.version,f.version`
}

const placesFrom = " FROM places p LEFT JOIN place_profiles f ON f.place_id=p.id LEFT JOIN areas a ON a.code=p.area_code "

func placesScan(row pgx.Row) (app.SavedPlace, error) {
	var v app.SavedPlace
	err := row.Scan(&v.ID, &v.Source, &v.Name.Original, &v.Name.Ko, &v.Name.Ja, &v.Alias, &v.Category, &v.Cuisine, &v.CountryCode, &v.AreaCode, &v.AreaName,
		&v.Address, &v.Phone, &v.Website, &v.OpeningHours, &v.Indoor, &v.Geom.Lat, &v.Geom.Lng, &v.GooglePlaceID, &v.Memo, &v.Tags, &v.CoverKey, &v.Hidden,
		&v.VisitCount, &v.LastVisitedOn, &v.AverageStars, &v.AgainBy, &v.Wished, &v.SpendPerPersonJPY, &v.DistanceM, &v.Version, &v.ProfileVersion)
	return v, kit.DatabaseError(err)
}

// placesCursor는 정렬 값과 번호이다. 정렬이 다른 목록의 커서는 거절한다.
type placesCursor struct {
	Sort   app.Sort  `json:"s"`
	Number float64   `json:"v"`
	Text   string    `json:"t,omitempty"`
	ID     domain.ID `json:"i"`
}

func (c placesCursor) Valid() bool { return c.Sort != "" && c.ID.Valid() }

type placesRanked struct {
	app.SavedPlace
	number float64
	text   string
}

func (s Store) Places(ctx context.Context, userSub string, query app.PlaceQuery) (ports.Page[app.SavedPlace], error) {
	limit, cursor, err := kit.CursorParams[placesCursor](query.PageRequest)
	if err != nil {
		return ports.Page[app.SavedPlace]{}, err
	}
	if cursor != nil && cursor.Sort != query.Sort {
		return ports.Page[app.SavedPlace]{}, fmt.Errorf("%w: 커서", domain.ErrValidation)
	}
	sql, args := placesListSQL(userSub, query, limit, cursor)
	rows, err := s.DB(ctx).Query(ctx, sql, args...)
	items, err := placesCollect(rows, err, func(row pgx.Row) (placesRanked, error) {
		var item placesRanked
		var err error
		item.SavedPlace, err = placesScan(placesExtra{row, []any{&item.number, &item.text}})
		return item, err
	})
	if err != nil {
		return ports.Page[app.SavedPlace]{}, err
	}
	page, err := kit.MakeCursorPage(items, limit, func(v placesRanked) placesCursor {
		return placesCursor{Sort: query.Sort, Number: v.number, Text: v.text, ID: v.ID}
	})
	if err != nil {
		return ports.Page[app.SavedPlace]{}, err
	}
	result := ports.Page[app.SavedPlace]{NextCursor: page.NextCursor, Items: make([]app.SavedPlace, len(page.Items))}
	for i, item := range page.Items {
		result.Items[i] = item.SavedPlace
	}
	return result, nil
}

// placesExtra는 뒤에 붙은 열을 함께 읽는다.
type placesExtra struct {
	pgx.Row
	targets []any
}

func (r placesExtra) Scan(targets ...any) error { return r.Row.Scan(append(targets, r.targets...)...) }

// placesListSQL은 한 쪽의 번호를 먼저 고른 뒤 그 장소만 요약한다. 정렬 값이 같으면 번호로 순서를 정한다.
func placesListSQL(userSub string, query app.PlaceQuery, limit int, cursor *placesCursor) (string, []any) {
	c := placesWhere{args: []any{limit + 1, userSub}}
	visited := "SELECT place_id FROM place_visits WHERE state='confirmed' AND deleted_at IS NULL AND place_id IS NOT NULL"
	wished := "SELECT place_id FROM wish_places WHERE archived_at IS NULL AND deleted_at IS NULL"
	c.parts = []string{"p.merged_into IS NULL"}
	switch query.Status {
	case app.StatusVisited:
		c.parts = append(c.parts, "p.id IN ("+visited+")")
	case app.StatusWished:
		c.parts = append(c.parts, "p.id IN ("+wished+")")
	default: // in_use에는 색인이 없어 장소 자료 전체를 읽게 되므로 쓰는 표에서 모은다
		c.parts = append(c.parts, "p.id IN ("+visited+" UNION "+wished+` UNION SELECT id FROM places WHERE source='user'
			UNION SELECT k.place_id FROM plan_cards k JOIN trips ON trips.id=k.trip_id AND trips.deleted_at IS NULL WHERE k.place_id IS NOT NULL AND k.deleted_at IS NULL)`)
	}
	if query.Category != nil {
		c.add("p.category=?", *query.Category)
	}
	if query.AreaCode != nil {
		c.add("p.area_code=?", *query.AreaCode)
	}
	if query.TripID != nil {
		c.add(`(EXISTS (SELECT 1 FROM place_visits v WHERE v.place_id=p.id AND v.trip_id=? AND v.state<>'rejected' AND v.deleted_at IS NULL)
			OR EXISTS (SELECT 1 FROM wish_places w WHERE `+placesActiveWish+` AND w.trip_id=?) OR EXISTS (SELECT 1 FROM plan_cards k WHERE k.place_id=p.id AND k.trip_id=? AND k.deleted_at IS NULL))`, *query.TripID)
	}
	if query.Q != "" {
		c.add(`((p.name || ' ' || coalesce(p.name_ko, '') || ' ' || coalesce(p.name_ja, '')) ILIKE ?
			OR EXISTS (SELECT 1 FROM place_profiles q WHERE q.place_id=p.id AND q.alias ILIKE ?)
			OR EXISTS (SELECT 1 FROM visit_dishes d JOIN place_visits v ON v.id=d.visit_id
				WHERE v.place_id=p.id AND v.deleted_at IS NULL AND (d.name || ' ' || coalesce(d.name_ko,'')) ILIKE ?))`, placesLike(query.Q))
	}
	distance := "NULL::int"
	meters := ""
	if query.Near != nil {
		c.args = append(c.args, query.Near.Lng, query.Near.Lat)
		meters = "ST_Distance(p.geom," + fmt.Sprintf(placesPoint, len(c.args)-1, len(c.args)) + ")"
		distance = "round(" + meters + ")::int"
	}
	number, text, direction, after := "0::float8", "''", "DESC", "<"
	switch query.Sort {
	case app.SortStars:
		number = "coalesce(" + placesAverage + ",0)"
	case app.SortVisits:
		number = "(SELECT count(*) FROM place_visits v WHERE " + placesConfirmed + ")::float8"
	case app.SortDistance:
		number, direction, after = meters, "ASC", ">"
	case app.SortName:
		text, direction, after = "p.name", "ASC", ">"
	default:
		number = `(extract(epoch FROM coalesce(greatest((SELECT max(v.arrived_at) FROM place_visits v WHERE ` + placesConfirmed + `),
			(SELECT max(w.created_at) FROM wish_places w WHERE ` + placesActiveWish + `)),p.created_at))*1000000)::float8`
	}
	from := "SELECT p.id,(" + number + ") AS number,(" + text + ")::text AS label FROM places p WHERE " + strings.Join(c.parts, " AND ")
	key := "k.number"
	if query.Sort == app.SortName {
		key = "k.label"
	}
	page := ""
	if cursor != nil {
		var value any = cursor.Number
		kind := "::float8"
		if query.Sort == app.SortName {
			value, kind = cursor.Text, "::text"
		}
		c.args = append(c.args, value, cursor.ID)
		page = fmt.Sprintf(" WHERE (%s,k.id)%s($%d%s,$%d::uuid)", key, after, len(c.args)-1, kind, len(c.args))
	}
	order := " ORDER BY " + key + " " + direction + ",k.id " + direction
	return "WITH found AS MATERIALIZED (" + from + "), k AS MATERIALIZED (SELECT * FROM found k" + page + order + " LIMIT $1) SELECT " +
		placesColumns(2, distance) + ",k.number,k.label" + placesFrom + "JOIN k ON k.id=p.id" + order, c.args
}

func (s Store) PlacesByID(ctx context.Context, userSub string, ids []domain.ID) (map[domain.ID]app.SavedPlace, error) {
	result := make(map[domain.ID]app.SavedPlace, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	rows, err := s.DB(ctx).Query(ctx, "SELECT "+placesColumns(2, "NULL::int")+placesFrom+"WHERE p.id=ANY($1::uuid[]) AND p.merged_into IS NULL", ids, userSub)
	items, err := placesCollect(rows, err, placesScan)
	for _, item := range items {
		result[item.ID] = item
	}
	return result, err
}

func (s Store) Place(ctx context.Context, userSub string, id domain.ID) (app.SavedPlace, error) {
	return placesScan(s.DB(ctx).QueryRow(ctx, "SELECT "+placesColumns(2, "NULL::int")+placesFrom+"WHERE p.id="+placesSurvivor, id, userSub))
}

func (s Store) InsertPlace(ctx context.Context, userSub string, in app.PlaceInput, areaCode *string) (app.SavedPlace, error) {
	var phoneNorm *string
	if in.Phone != nil {
		if value := place.NormalizePhone(*in.Phone, string(in.CountryCode)); value != "" {
			phoneNorm = &value
		}
	}
	if _, err := s.DB(ctx).Exec(ctx, `INSERT INTO places (id,source,source_id,name,category,country_code,area_code,address,phone,phone_norm,website,geom,
			google_place_id,google_checked_at,in_use,created_by)
		VALUES ($1::uuid,'user',$1::uuid::text,$2,$3,$4,$5,$6,$7,$8,$9,ST_SetSRID(ST_MakePoint($10::float8,$11::float8),4326)::geography,
			$12::text,CASE WHEN $12::text IS NOT NULL THEN now() END,true,$13)`,
		in.ID, in.Name, in.Category, in.CountryCode, areaCode, in.Address, in.Phone, phoneNorm, in.Website, in.Geom.Lng, in.Geom.Lat, in.GooglePlaceID, userSub); err != nil {
		return app.SavedPlace{}, kit.DatabaseError(err)
	}
	return s.Place(ctx, userSub, in.ID)
}

// placesUse는 바꿀 것이 없으면 version을 올리지 않는다.
const placesUse = `UPDATE places SET in_use=true,google_place_id=coalesce(google_place_id,$2::text),
		google_checked_at=CASE WHEN google_place_id IS NULL AND $2::text IS NOT NULL THEN now() ELSE google_checked_at END,version=version+1,updated_at=now()
	WHERE id=` + placesSurvivor + ` AND (NOT in_use OR google_place_id IS NULL AND $2::text IS NOT NULL)`

func (s Store) StartUsing(ctx context.Context, userSub string, id domain.ID, googlePlaceID *string) (app.SavedPlace, error) {
	if _, err := s.DB(ctx).Exec(ctx, placesUse, id, googlePlaceID); err != nil {
		return app.SavedPlace{}, kit.DatabaseError(err)
	}
	return s.Place(ctx, userSub, id)
}

const placesProfileColumns = "place_id,alias,memo,tags,cuisine,cover_media_id,hidden,version"

func placesScanProfile(row pgx.Row) (app.Profile, error) {
	var v app.Profile
	err := row.Scan(&v.PlaceID, &v.Alias, &v.Memo, &v.Tags, &v.Cuisine, &v.CoverMediaID, &v.Hidden, &v.Version)
	return v, kit.DatabaseError(err)
}

// LockProfile은 메모가 없을 때도 두 사람이 동시에 만들지 않도록 장소를 잠근다.
func (s Store) LockProfile(ctx context.Context, _ string, placeID domain.ID) (app.Profile, error) {
	db := s.DB(ctx)
	var id domain.ID
	if err := db.QueryRow(ctx, "SELECT id FROM places WHERE id=$1 FOR NO KEY UPDATE", placeID).Scan(&id); err != nil {
		return app.Profile{}, kit.DatabaseError(err)
	}
	profile, err := placesScanProfile(db.QueryRow(ctx, "SELECT "+placesProfileColumns+" FROM place_profiles WHERE place_id=$1 FOR UPDATE", placeID))
	if errors.Is(err, domain.ErrNotFound) {
		return app.Profile{PlaceID: placeID}, nil
	}
	return profile, err
}

func (s Store) SaveProfile(ctx context.Context, userSub string, v app.Profile, expected int) (app.Profile, error) {
	if v.Tags == nil {
		v.Tags = []string{}
	}
	args := []any{v.PlaceID, v.Alias, v.Memo, v.Tags, v.Cuisine, v.CoverMediaID, v.Hidden, userSub}
	if expected == 0 {
		return placesScanProfile(s.DB(ctx).QueryRow(ctx, `INSERT INTO place_profiles (place_id,alias,memo,tags,cuisine,cover_media_id,hidden,updated_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING `+placesProfileColumns, args...))
	}
	return kit.UpdateVersion(ctx, s.DB(ctx), placesScanProfile, `UPDATE place_profiles SET alias=$2,memo=$3,tags=$4,cuisine=$5,cover_media_id=$6,hidden=$7,
		updated_by=$8,version=version+1,updated_at=now() WHERE place_id=$1 AND version=$9 RETURNING `+placesProfileColumns,
		"SELECT version FROM place_profiles WHERE place_id=$1", append(args, expected)...)
}

// placesMergeSQL의 $1은 없어질 장소, $2는 남을 장소이다. 카드와 사진의 응답에는 장소 번호가 없으므로 version을 올리지 않는다.
// 올리면 오프라인에서 고친 카드가 충돌한다.
var placesMergeSQL = []string{
	"UPDATE place_visits SET place_id=$2,version=version+1,updated_at=now() WHERE place_id=$1",
	// 두 장소를 모두 찜했으면 남을 찜에 합치고 나머지는 휴지통으로 옮긴다. 한 장소의 찜은 하나만 둘 수 있다.
	`UPDATE wish_places w SET liked_by=ARRAY(SELECT DISTINCT unnest(w.liked_by || o.liked_by) ORDER BY 1),tags=ARRAY(SELECT DISTINCT unnest(w.tags || o.tags) ORDER BY 1),
		reason=coalesce(w.reason,o.reason),source_url=coalesce(w.source_url,o.source_url),trip_id=coalesce(w.trip_id,o.trip_id),version=w.version+1,updated_at=now()
		FROM wish_places o WHERE w.place_id=$2 AND o.place_id=$1 AND w.archived_at IS NULL AND w.deleted_at IS NULL AND o.archived_at IS NULL AND o.deleted_at IS NULL`,
	`UPDATE wish_places SET deleted_at=now(),version=version+1,updated_at=now() WHERE place_id=$1 AND archived_at IS NULL AND deleted_at IS NULL
		AND EXISTS (SELECT 1 FROM wish_places o WHERE o.place_id=$2 AND o.archived_at IS NULL AND o.deleted_at IS NULL)`,
	"UPDATE wish_places SET place_id=$2,version=version+1,updated_at=now() WHERE place_id=$1",
	"UPDATE plan_cards SET place_id=$2 WHERE place_id=$1",
	"UPDATE ledger_transactions SET place_id=$2,version=version+1,updated_at=now() WHERE place_id=$1",
	"UPDATE merchants SET place_id=$2,version=version+1,updated_at=now() WHERE place_id=$1",
	"UPDATE media_items SET place_id=$2 WHERE place_id=$1",
	"UPDATE search_documents SET place_id=$2 WHERE place_id=$1",
	`INSERT INTO place_dismissals (user_sub,place_id,until_on) SELECT user_sub,$2::uuid,until_on FROM place_dismissals WHERE place_id=$1
		ON CONFLICT (user_sub,place_id) DO UPDATE SET until_on=greatest(place_dismissals.until_on,excluded.until_on)`,
	// 메모는 두 글을 모두 남긴다. 나머지 칸은 남을 장소의 값을 먼저 쓴다.
	`INSERT INTO place_profiles (place_id,alias,memo,tags,cuisine,cover_media_id,hidden,updated_by)
		SELECT $2::uuid,alias,memo,tags,cuisine,cover_media_id,false,$3 FROM place_profiles WHERE place_id=$1
		ON CONFLICT (place_id) DO UPDATE SET alias=coalesce(place_profiles.alias,excluded.alias),
			memo=CASE WHEN place_profiles.memo=excluded.memo THEN place_profiles.memo ELSE nullif(concat_ws(E'\n',place_profiles.memo,excluded.memo),'') END,
			tags=ARRAY(SELECT DISTINCT unnest(place_profiles.tags || excluded.tags) ORDER BY 1),cuisine=coalesce(place_profiles.cuisine,excluded.cuisine),
			cover_media_id=coalesce(place_profiles.cover_media_id,excluded.cover_media_id),updated_by=excluded.updated_by,
			version=place_profiles.version+1,updated_at=now()`,
	`UPDATE places p SET in_use=p.in_use OR o.in_use,google_place_id=coalesce(p.google_place_id,o.google_place_id),
		google_checked_at=CASE WHEN p.google_place_id IS NULL THEN o.google_checked_at ELSE p.google_checked_at END,
		phone=coalesce(p.phone,o.phone),phone_norm=CASE WHEN p.phone IS NULL THEN o.phone_norm ELSE p.phone_norm END,
		version=p.version+1,updated_at=now() FROM places o WHERE p.id=$2 AND o.id=$1`,
	"UPDATE places SET merged_into=$2,version=version+1,updated_at=now() WHERE id=$1 OR merged_into=$1",
}

// MergePlace는 상대의 비공개 거래도 옮긴다. 옮기지 않으면 없어진 장소를 가리키는 거래가 남는다.
func (s Store) MergePlace(ctx context.Context, userSub string, from, into domain.ID) error {
	db := s.DB(ctx)
	rows, err := db.Query(ctx, "SELECT id,merged_into IS NOT NULL FROM places WHERE id=ANY($1::uuid[]) ORDER BY id FOR UPDATE", []domain.ID{from, into})
	if err != nil {
		return kit.DatabaseError(err)
	}
	merged := make(map[domain.ID]bool, 2)
	var id domain.ID
	var gone bool
	if _, err := pgx.ForEachRow(rows, []any{&id, &gone}, func() error {
		merged[id] = gone
		return nil
	}); err != nil {
		return kit.DatabaseError(err)
	}
	if gone, ok := merged[from]; !ok || gone {
		return domain.ErrNotFound
	}
	if gone, ok := merged[into]; !ok || gone || from == into {
		return domain.ErrValidation
	}
	batch := new(pgx.Batch)
	for _, sql := range placesMergeSQL {
		if strings.Contains(sql, "$3") {
			batch.Queue(sql, from, into, userSub)
		} else {
			batch.Queue(sql, from, into)
		}
	}
	for _, table := range []string{"place_profiles", "place_dismissals", "recommendations"} {
		batch.Queue("DELETE FROM "+table+" WHERE place_id=$1", from)
	}
	return placesRun(ctx, db, batch)
}

// History는 한 장소의 기록을 한 묶음으로 읽는다.
func (s Store) History(ctx context.Context, userSub string, id domain.ID, today domain.Date) (app.History, error) {
	var history app.History
	var dishes []placesDishRow
	batch := new(pgx.Batch)
	stats := &history.Stats
	batch.Queue(placesStatsSQL, id, userSub, string(today)).QueryRow(func(row pgx.Row) error {
		var last *string
		var minor *int64
		err := row.Scan(&stats.VisitCount, &stats.LastVisitedOn, &stats.DaysSince, &stats.SpentJPY, &stats.AverageJPY, &stats.PerPersonJPY, &minor, &last)
		if minor != nil && last != nil {
			stats.LastTotal = &money.Money{Minor: *minor, Currency: *last}
		}
		return err
	})
	placesQueue(batch, &stats.Stars, func(row pgx.Row) (app.PersonStars, error) {
		var v app.PersonStars
		err := row.Scan(&v.UserSub, &v.Average, &v.Again)
		return v, err
	}, `SELECT r.user_sub,avg(r.stars)::float8,(array_agg(r.again ORDER BY v.arrived_at DESC,v.id DESC) FILTER (WHERE r.again IS NOT NULL))[1]::int
		FROM visit_ratings r JOIN place_visits v ON v.id=r.visit_id WHERE v.place_id=$1 AND v.state='confirmed' AND v.deleted_at IS NULL
		GROUP BY r.user_sub ORDER BY r.user_sub`, id)
	placesQueue(batch, &history.Visits, visitsScan, "SELECT "+visitsColumns(2)+` FROM place_visits v WHERE v.place_id=$1 AND v.state<>'rejected' AND v.deleted_at IS NULL
		ORDER BY v.arrived_at DESC,v.id DESC LIMIT `+strconv.Itoa(placesHistoryVisits), id, userSub)
	placesQueue(batch, &dishes, placesScanDishRow, `SELECT d.name,d.name_ko,d.price_minor,d.currency,d.liked_by,d.disliked_by,d.comment,
			(SELECT m.r2_thumb_sm_key FROM media_items m WHERE m.id=d.media_id AND `+placesLiveMedia+`)
		FROM visit_dishes d JOIN place_visits v ON v.id=d.visit_id WHERE v.place_id=$1 AND v.state='confirmed' AND v.deleted_at IS NULL
		ORDER BY v.arrived_at DESC,v.id DESC,d.id LIMIT `+strconv.Itoa(placesHistoryDishes), id)
	placesQueue(batch, &history.Media, placesScanMedia, "SELECT "+placesMediaColumns+` FROM media_items m
		WHERE (m.place_id=$1 OR m.visit_id IN (SELECT v.id FROM place_visits v WHERE v.place_id=$1 AND v.state<>'rejected' AND v.deleted_at IS NULL)) AND m.media_type<>'voucher' AND `+placesLiveMedia+`
		ORDER BY m.taken_at DESC NULLS LAST,m.id DESC LIMIT `+strconv.Itoa(placesHistoryMedia), id)
	var wishes []app.Wish
	placesQueue(batch, &wishes, wishesScan, "SELECT "+wishesColumns+" FROM wish_places w WHERE w.place_id=$1 AND w.archived_at IS NULL AND w.deleted_at IS NULL", id)
	if err := s.DB(ctx).SendBatch(ctx, batch).Close(); err != nil {
		return app.History{}, kit.DatabaseError(err)
	}
	history.Dishes = placesDishSummaries(dishes)
	if len(wishes) > 0 {
		history.Wish = &wishes[0]
	}
	return history, nil
}

// placesStatsSQL은 $1 장소, $2 조회하는 사람, $3 오늘이다.
// 한 번의 금액은 방문마다, 방문에 연결하지 않은 거래는 날짜마다 더한다. 1인 금액은 함께 간 사람을 아는 방문으로만 계산한다.
var placesStatsSQL = `WITH spending AS (
		SELECT t.id,t.visit_id,t.type,t.booked_on,t.occurred_at,t.total_minor,t.currency,` + placesSigned + ` AS jpy
		FROM ledger_transactions t WHERE t.place_id=$1 AND ` + placesSpending(2) + `
	), meals AS (
		SELECT s.visit_id,sum(s.jpy) AS jpy FROM spending s GROUP BY s.visit_id,CASE WHEN s.visit_id IS NULL THEN s.booked_on END
	), visits AS (
		SELECT count(*)::int AS total,max(v.visited_on) AS last_on FROM place_visits v WHERE v.place_id=$1 AND v.state='confirmed' AND v.deleted_at IS NULL
	), latest AS (SELECT s.total_minor,s.currency FROM spending s WHERE s.type='expense' ORDER BY s.occurred_at DESC,s.id DESC LIMIT 1)
	SELECT visits.total,visits.last_on::text,$3::text::date-visits.last_on,
		(SELECT coalesce(sum(jpy),0)::bigint FROM spending),
		(SELECT round(avg(jpy))::bigint FROM meals WHERE jpy>0),
		(SELECT percentile_cont(0.5) WITHIN GROUP (ORDER BY e.jpy::float8/greatest(cardinality(v.visitors),1))
			FROM meals e JOIN place_visits v ON v.id=e.visit_id WHERE e.jpy>0 AND v.deleted_at IS NULL)::bigint,
		latest.total_minor,latest.currency FROM visits LEFT JOIN latest ON true`

type placesDishRow struct {
	name       string
	nameKo     *string
	priceMinor *int64
	currency   *string
	likedBy    []string
	dislikedBy []string
	comment    *string
	coverKey   *string
}

func placesScanDishRow(row pgx.Row) (placesDishRow, error) {
	var v placesDishRow
	err := row.Scan(&v.name, &v.nameKo, &v.priceMinor, &v.currency, &v.likedBy, &v.dislikedBy, &v.comment, &v.coverKey)
	return v, err
}

// placesDishSummaries는 최근 순서로 받은 메뉴를 이름으로 합친다. 평가는 사람마다 가장 최근 것만 남기고 많이 먹은 순서로 반환한다.
func placesDishSummaries(rows []placesDishRow) []app.DishSummary {
	var result []app.DishSummary
	index := make(map[string]int, len(rows))
	judged := make(map[string]map[string]bool, len(rows))
	for _, row := range rows {
		key := cmp.Or(place.NormalizeName(row.name), strings.TrimSpace(row.name))
		at, ok := index[key]
		if !ok {
			at = len(result)
			index[key], judged[key] = at, make(map[string]bool)
			result = append(result, app.DishSummary{Name: row.name})
		}
		item := &result[at]
		item.Times++
		item.NameKo = cmp.Or(item.NameKo, row.nameKo)
		item.Comment = cmp.Or(item.Comment, row.comment)
		item.CoverKey = cmp.Or(item.CoverKey, row.coverKey)
		if item.LastPrice == nil && row.priceMinor != nil && row.currency != nil {
			item.LastPrice = &money.Money{Minor: *row.priceMinor, Currency: *row.currency}
		}
		for _, side := range []struct {
			subs   []string
			target *[]string
		}{{row.likedBy, &item.LikedBy}, {row.dislikedBy, &item.DislikedBy}} {
			for _, sub := range side.subs {
				if !judged[key][sub] {
					judged[key][sub] = true
					*side.target = append(*side.target, sub)
				}
			}
		}
	}
	slices.SortStableFunc(result, func(a, b app.DishSummary) int { return cmp.Compare(b.Times, a.Times) })
	return result
}

const placesMediaColumns = `m.id,m.trip_id,m.day_id,m.card_id,m.uploader_sub,m.media_type,m.r2_original_key,m.r2_thumb_sm_key,m.r2_thumb_lg_key,m.sha256_hex,
	m.mime_type,m.byte_size,m.width_px,m.height_px,m.taken_at,m.taken_tz,ST_Y(m.geom::geometry),ST_X(m.geom::geometry),m.place_label,m.camera_make_model,
	m.ai_status,m.ai_tags,m.ai_scene,m.ai_caption,m.ai_score,m.burst_group_id,m.is_group_primary,m.is_favorite,m.created_at,m.version`

func placesScanMedia(row pgx.Row) (ports.MediaView, error) {
	var v domain.MediaItem
	var lat, lng *float64
	err := row.Scan(&v.ID, &v.TripID, &v.DayID, &v.CardID, &v.UploaderSub, &v.MediaType, &v.R2OriginalKey, &v.R2ThumbSMKey, &v.R2ThumbLGKey, &v.SHA256Hex,
		&v.MIMEType, &v.ByteSize, &v.WidthPx, &v.HeightPx, &v.TakenAt, &v.TakenTZ, &lat, &lng, &v.PlaceLabel, &v.CameraMakeModel,
		&v.AIStatus, &v.AITags, &v.AIScene, &v.AICaption, &v.AIScore, &v.BurstGroupID, &v.IsGroupPrimary, &v.IsFavorite, &v.CreatedAt, &v.Version)
	v.Geom = placesPointOf(lat, lng)
	return ports.MediaView{Versioned: ports.Versioned[domain.MediaItem]{Value: v, Version: v.Version}}, err
}

const placesCatalogLimit = 30

// placesCatalogSQL은 $1 전화번호, $2 Google 장소 번호, $3 이름, $4 시·군·구, $5 좌표가 있는지, $6 경도, $7 위도이다.
// 이름의 순서만 정하고 기준은 domain/place가 다시 확인한다. 좌표와 시·군·구를 모두 모르면 이름의 색인으로 전체에서 찾는다.
var placesCatalogSQL = `WITH usable AS NOT MATERIALIZED (
		SELECT p.*,f.alias,greatest(similarity(p.name,$3::text),similarity(coalesce(p.name_ko,''),$3::text),similarity(coalesce(p.name_ja,''),$3::text),
			similarity(coalesce(f.alias,''),$3::text)) AS alike
		FROM places p LEFT JOIN place_profiles f ON f.place_id=p.id WHERE p.merged_into IS NULL AND (p.missing_since IS NULL OR p.in_use)
	), found AS (
		(SELECT id FROM usable WHERE phone_norm=ANY($1::text[]) LIMIT ` + placesCatalogCount + `)
		UNION (SELECT id FROM usable WHERE $2::text<>'' AND google_place_id=$2::text LIMIT ` + placesCatalogCount + `)
		UNION (SELECT id FROM usable WHERE $3::text<>'' AND $5::boolean AND ST_DWithin(geom,ST_SetSRID(ST_MakePoint($6::float8,$7::float8),4326)::geography,150)
			ORDER BY alike DESC,id LIMIT ` + placesCatalogCount + `)
		UNION (SELECT id FROM usable WHERE $3::text<>'' AND $4::text<>'' AND area_code=$4::text ORDER BY alike DESC,id LIMIT ` + placesCatalogCount + `)
		UNION (SELECT id FROM usable WHERE $3::text<>'' AND $4::text='' AND NOT $5::boolean AND ` + placesNames + ` %> $3::text
			ORDER BY alike DESC,in_use DESC,id LIMIT ` + placesCatalogCount + `)
		UNION (SELECT q.place_id FROM place_profiles q JOIN usable ON usable.id=q.place_id
			WHERE $3::text<>'' AND $4::text='' AND NOT $5::boolean AND q.alias %> $3::text LIMIT ` + placesCatalogCount + `)
	) SELECT ` + placesCatalogColumns + `,CASE WHEN $5::boolean THEN
			round(ST_Distance(p.geom,ST_SetSRID(ST_MakePoint($6::float8,$7::float8),4326)::geography))::int END
	FROM found JOIN places p ON p.id=found.id LEFT JOIN place_profiles f ON f.place_id=p.id ORDER BY p.in_use DESC,p.id`

// placesNames는 places_name_trgm 색인의 식과 같아야 한다. usable의 열 이름을 쓴다.
const placesNames = "(name || ' ' || coalesce(name_ko, '') || ' ' || coalesce(name_ja, ''))"

var placesCatalogCount = strconv.Itoa(placesCatalogLimit)

const placesCatalogColumns = `p.id,p.source,p.name,p.name_ko,p.name_ja,f.alias,p.category,p.country_code,p.area_code,p.address,p.phone,
	ST_Y(p.geom::geometry),ST_X(p.geom::geometry),p.google_place_id,p.in_use`

func placesScanCatalog(row pgx.Row) (app.CatalogPlace, error) {
	var v app.CatalogPlace
	err := row.Scan(&v.ID, &v.Source, &v.Name.Original, &v.Name.Ko, &v.Name.Ja, &v.Alias, &v.Category, &v.CountryCode, &v.AreaCode, &v.Address, &v.Phone,
		&v.Geom.Lat, &v.Geom.Lng, &v.GooglePlaceID, &v.InUse, &v.DistanceM)
	return v, kit.DatabaseError(err)
}

func (s Store) Catalog(ctx context.Context, _ string, lookup place.Lookup) ([]app.CatalogPlace, error) {
	phones := place.PhoneKeys(lookup.Phone, lookup.Country)
	if phones == nil {
		phones = []string{}
	}
	at := place.Point{}
	if lookup.Point != nil {
		at = *lookup.Point
	}
	rows, err := s.DB(ctx).Query(ctx, placesCatalogSQL, phones, lookup.GooglePlaceID, lookup.Name, lookup.AreaCode, lookup.Point != nil, at.Lng, at.Lat)
	return placesCollect(rows, err, placesScanCatalog)
}

const placesAreaColumns = "a.code,a.country_code,a.name,a.name_ko,a.prefecture,ST_Y(a.centroid::geometry),ST_X(a.centroid::geometry)"

func placesScanArea(row pgx.Row) (app.Area, error) {
	var v app.Area
	err := row.Scan(&v.Code, &v.CountryCode, &v.Name, &v.NameKo, &v.Prefecture, &v.Centroid.Lat, &v.Centroid.Lng)
	return v, kit.DatabaseError(err)
}

// AreaAt의 0.01도는 500m보다 넓은 상자이다. area_parts의 색인으로 가까운 조각만 읽는다.
func (s Store) AreaAt(ctx context.Context, at domain.Point) (*app.Area, error) {
	area, err := placesScanArea(s.DB(ctx).QueryRow(ctx, `WITH h AS (SELECT ST_SetSRID(ST_MakePoint($1::float8,$2::float8),4326) AS g)
		SELECT `+placesAreaColumns+` FROM h JOIN area_parts s ON s.geom && ST_Expand(h.g,0.01) JOIN areas a ON a.code=s.code
		WHERE ST_Covers(s.geom,h.g) OR ST_DWithin(s.geom::geography,h.g::geography,500)
		ORDER BY ST_Covers(s.geom,h.g) DESC,ST_Distance(s.geom::geography,h.g::geography),a.code LIMIT 1`, at.Lng, at.Lat))
	if errors.Is(err, domain.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &area, nil
}

// AreasNamed는 시·군·구의 이름이 글에 들어 있는 곳을 먼저, 이름이 글로 시작하는 곳을 다음으로 본다.
// 「서울 중구」와 「부산 중구」는 도도부현 이름의 앞 두 글자로 구분한다. 가장 잘 맞는 지역만 반환한다.
func (s Store) AreasNamed(ctx context.Context, text string, country *domain.CountryCode) ([]app.Area, error) {
	text = strings.Join(strings.Fields(text), "")
	if len([]rune(text)) < 2 {
		return nil, nil
	}
	rows, err := s.DB(ctx).Query(ctx, `WITH scored AS (
			SELECT a.code,CASE WHEN strpos($1::text,a.name)>0 OR strpos($1::text,a.name_ko)>0 THEN 4
				WHEN starts_with(a.name,$1::text) OR starts_with(a.name_ko,$1::text) THEN 2 ELSE 0 END
				+CASE WHEN strpos($1::text,left(a.prefecture,2))>0 THEN 1 ELSE 0 END AS score
			FROM areas a WHERE $2::text IS NULL OR a.country_code=$2::text
		) SELECT `+placesAreaColumns+` FROM scored JOIN areas a ON a.code=scored.code
		WHERE scored.score>0 AND scored.score=(SELECT max(score) FROM scored) ORDER BY a.code`, text, country)
	return placesCollect(rows, err, placesScanArea)
}

// 아래는 이 저장소의 places, visits, wishes, zones가 함께 쓰는 함수이다.

func placesCollect[T any](rows pgx.Rows, err error, scan func(pgx.Row) (T, error)) ([]T, error) {
	if err != nil {
		return nil, kit.DatabaseError(err)
	}
	values, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (T, error) { return scan(row) })
	return values, kit.DatabaseError(err)
}

// placesQueue는 묶음의 결과를 target에 모은다.
func placesQueue[T any](batch *pgx.Batch, target *[]T, scan func(pgx.Row) (T, error), sql string, args ...any) {
	batch.Queue(sql, args...).Query(func(rows pgx.Rows) error {
		var err error
		*target, err = placesCollect(rows, nil, scan)
		return err
	})
}

func placesRun(ctx context.Context, db kit.Queryer, batch *pgx.Batch) error {
	return kit.DatabaseError(db.SendBatch(ctx, batch).Close())
}

// placesExec는 바뀐 행이 없으면 domain.ErrNotFound이다.
func placesExec(ctx context.Context, db kit.Queryer, sql string, args ...any) error {
	tag, err := db.Exec(ctx, sql, args...)
	if err == nil && tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return kit.DatabaseError(err)
}

// placesWhere는 조건과 인자를 함께 모은다. add의 물음표는 모두 새 인자의 자리로 바뀐다.
type placesWhere struct {
	parts []string
	args  []any
}

func (c *placesWhere) add(clause string, value any) {
	c.args = append(c.args, value)
	c.parts = append(c.parts, strings.ReplaceAll(clause, "?", "$"+strconv.Itoa(len(c.args))))
}

// before는 내림차순 목록에서 커서 뒤의 행만 남긴다.
func (c *placesWhere) before(columns string, at time.Time, id domain.ID) {
	c.args = append(c.args, at, id)
	c.parts = append(c.parts, fmt.Sprintf("(%s)<($%d::timestamptz,$%d::uuid)", columns, len(c.args)-1, len(c.args)))
}

func placesLike(value string) string {
	return "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(value) + "%"
}

func placesPointOf(lat, lng *float64) *domain.Point {
	if lat == nil || lng == nil {
		return nil
	}
	return &domain.Point{Lat: *lat, Lng: *lng}
}

// placesCoordinates는 좌표가 없으면 NULL을 넣는다. ST_MakePoint(NULL, NULL)은 NULL이다.
func placesCoordinates(at *domain.Point) (lng, lat *float64) {
	if at == nil {
		return nil, nil
	}
	return &at.Lng, &at.Lat
}
