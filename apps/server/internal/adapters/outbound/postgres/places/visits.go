package places

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

var _ app.VisitRepo = Store{}

// visitsColumns는 방문 v와 평가, 메뉴, 사진 수, 지출이다. 지출에는 viewer가 볼 수 있는 거래만 더한다. visitsScan과 순서가 같다.
// JSON의 키는 app.Rating과 app.Dish의 필드 이름이다.
func visitsColumns(viewer int) string {
	return `v.id,v.place_id,v.place_name,v.trip_id,v.day_id,v.card_id,v.state,v.source,v.arrived_at,v.left_at,v.timezone,v.visited_on::text,v.area_code,
		ST_Y(v.geom::geometry),ST_X(v.geom::geometry),v.confidence::float8,v.visitors,v.candidates,v.note,v.dedup_key,
		coalesce((SELECT jsonb_agg(jsonb_build_object('UserSub',r.user_sub,'Stars',r.stars,'Again',r.again,'Comment',r.comment) ORDER BY r.user_sub)
			FROM visit_ratings r WHERE r.visit_id=v.id),'[]'),
		coalesce((SELECT jsonb_agg(jsonb_build_object('ID',d.id,'VisitID',d.visit_id,'Name',d.name,'NameKo',d.name_ko,
				'Price',CASE WHEN d.price_minor IS NOT NULL AND d.currency IS NOT NULL THEN jsonb_build_object('minor',d.price_minor,'currency',d.currency) END,
				'LikedBy',d.liked_by,'DislikedBy',d.disliked_by,'Comment',d.comment,'MediaID',d.media_id,'ReceiptItemID',d.receipt_item_id,'Version',d.version) ORDER BY d.id)
			FROM visit_dishes d WHERE d.visit_id=v.id),'[]'),
		(SELECT count(*) FROM media_items m WHERE m.visit_id=v.id AND ` + placesLiveMedia + `)::int,
		` + placesVisitSpent(viewer) + `,v.created_by,v.version,v.created_at,v.updated_at`
}

func visitsScan(row pgx.Row) (app.Visit, error) {
	var v app.Visit
	var lat, lng *float64
	var candidates, ratings, dishes []byte
	if err := row.Scan(&v.ID, &v.PlaceID, &v.PlaceName, &v.TripID, &v.DayID, &v.CardID, &v.State, &v.Source, &v.ArrivedAt, &v.LeftAt, &v.Timezone, &v.VisitedOn,
		&v.AreaCode, &lat, &lng, &v.Confidence, &v.Visitors, &candidates, &v.Note, &v.DedupKey, &ratings, &dishes, &v.MediaCount, &v.SpentJPY, &v.CreatedBy,
		&v.Version, &v.CreatedAt, &v.UpdatedAt); err != nil {
		return app.Visit{}, kit.DatabaseError(err)
	}
	v.Geom = placesPointOf(lat, lng)
	return v, errors.Join(json.Unmarshal(candidates, &v.Candidates), json.Unmarshal(ratings, &v.Ratings), json.Unmarshal(dishes, &v.Dishes))
}

func (s Store) Visits(ctx context.Context, userSub string, query app.VisitQuery) (ports.Page[app.Visit], error) {
	limit, cursor, err := kit.CursorParams[kit.TimeCursor](query.PageRequest)
	if err != nil {
		return ports.Page[app.Visit]{}, err
	}
	sql, args := visitsListSQL(userSub, query, limit, cursor)
	rows, err := s.DB(ctx).Query(ctx, sql, args...)
	items, err := placesCollect(rows, err, visitsScan)
	if err != nil {
		return ports.Page[app.Visit]{}, err
	}
	return kit.MakeCursorPage(items, limit, func(v app.Visit) kit.TimeCursor { return kit.NewTimeCursor(v.ArrivedAt, v.ID) })
}

func visitsListSQL(userSub string, query app.VisitQuery, limit int, cursor *kit.TimeCursor) (string, []any) {
	c := placesWhere{args: []any{limit + 1, userSub}, parts: []string{"v.deleted_at IS NULL"}}
	if query.State != nil {
		c.add("v.state=?", *query.State)
	}
	if query.PlaceID != nil {
		c.add("v.place_id=?", *query.PlaceID)
	}
	if query.TripID != nil {
		c.add("v.trip_id=?", *query.TripID)
	}
	if query.From != nil {
		c.add("v.visited_on>=?::text::date", string(*query.From))
	}
	if query.To != nil {
		c.add("v.visited_on<=?::text::date", string(*query.To))
	}
	if cursor != nil {
		c.before("v.arrived_at,v.id", cursor.Time(), cursor.ID)
	}
	return "SELECT " + visitsColumns(2) + " FROM place_visits v WHERE " + strings.Join(c.parts, " AND ") + " ORDER BY v.arrived_at DESC,v.id DESC LIMIT $1", c.args
}

func (s Store) Visit(ctx context.Context, userSub string, id domain.ID) (app.Visit, error) {
	return visitsScan(s.DB(ctx).QueryRow(ctx, "SELECT "+visitsColumns(2)+" FROM place_visits v WHERE v.id=$1 AND v.deleted_at IS NULL", id, userSub))
}

func (s Store) LockVisit(ctx context.Context, userSub string, id domain.ID) (app.Visit, error) {
	return visitsScan(s.DB(ctx).QueryRow(ctx, "SELECT "+visitsColumns(2)+" FROM place_visits v WHERE v.id=$1 AND v.deleted_at IS NULL FOR UPDATE OF v", id, userSub))
}

// SaveVisit은 DayID가 비어 있으면 여행과 방문한 날짜로 정한다. 확정한 방문이면 장소를 휴대폰에도 보내도록 in_use를 켠다.
func (s Store) SaveVisit(ctx context.Context, userSub string, v app.Visit, expected int) (app.Visit, error) {
	db := s.DB(ctx)
	if err := s.visitsCheckPeople(ctx, userSub, v.Visitors); err != nil {
		return app.Visit{}, err
	}
	if v.Candidates == nil {
		v.Candidates = []app.Candidate{}
	}
	if v.Visitors == nil {
		v.Visitors = []string{}
	}
	candidates, err := json.Marshal(v.Candidates)
	if err != nil {
		return app.Visit{}, err
	}
	lng, lat := placesCoordinates(v.Geom)
	args := []any{v.ID, userSub, v.PlaceID, v.TripID, v.DayID, v.CardID, v.State, v.ArrivedAt, v.LeftAt, v.Timezone, string(v.VisitedOn), v.PlaceName,
		v.AreaCode, lng, lat, v.Confidence, v.Visitors, candidates, v.Note, v.DedupKey, v.Source}
	var saved app.Visit
	if expected == 0 {
		saved, err = visitsScan(db.QueryRow(ctx, `INSERT INTO place_visits AS v (id,created_by,place_id,trip_id,day_id,card_id,state,arrived_at,left_at,timezone,
				visited_on,place_name,area_code,geom,confidence,visitors,candidates,note,dedup_key,source)
			VALUES ($1,$2::text,$3,$4::uuid,coalesce($5::uuid,(SELECT d.id FROM trip_days d WHERE d.trip_id=$4::uuid AND d.travel_date=$11::text::date)),$6,$7,$8,$9,$10,
				$11::text::date,$12,$13,ST_SetSRID(ST_MakePoint($14::float8,$15::float8),4326)::geography,$16,$17,$18,$19,$20,$21) RETURNING `+visitsColumns(2),
			args...))
	} else {
		saved, err = kit.UpdateVersion(ctx, db, visitsScan, `UPDATE place_visits v SET place_id=$3,trip_id=$4::uuid,
				day_id=coalesce($5::uuid,(SELECT d.id FROM trip_days d WHERE d.trip_id=$4::uuid AND d.travel_date=$11::text::date)),card_id=$6,state=$7,arrived_at=$8,
				left_at=$9,timezone=$10,visited_on=$11::text::date,place_name=$12,area_code=$13,geom=ST_SetSRID(ST_MakePoint($14::float8,$15::float8),4326)::geography,
				confidence=$16,visitors=$17,candidates=$18,note=$19,dedup_key=$20,source=$21,version=version+1,updated_at=now()
			WHERE v.id=$1 AND v.version=$22 AND v.deleted_at IS NULL RETURNING `+visitsColumns(2),
			"SELECT version FROM place_visits WHERE id=$1 AND deleted_at IS NULL", append(args, expected)...)
	}
	if err == nil && expected > 0 {
		err = visitsMovePhotos(ctx, db, saved)
	}
	if err != nil || saved.State != app.VisitConfirmed || saved.PlaceID == nil {
		return saved, err
	}
	_, err = db.Exec(ctx, placesUse, *saved.PlaceID, nil)
	return saved, kit.DatabaseError(err)
}

// visitsMovePhotos는 방문의 장소가 바뀌면 연결한 사진의 장소도 바꾼다. 가지 않았다고 한 방문의 사진은 장소를 비운다.
func visitsMovePhotos(ctx context.Context, db kit.Queryer, v app.Visit) error {
	place := v.PlaceID
	if v.State == app.VisitRejected {
		place = nil
	}
	_, err := db.Exec(ctx, `UPDATE media_items SET place_id=$2::uuid,version=version+1,updated_at=now()
		WHERE visit_id=$1 AND place_id IS DISTINCT FROM $2::uuid`, v.ID, place)
	return kit.DatabaseError(err)
}

// visitsCheckPeople은 배열에 외래 키를 둘 수 없어 대신 확인한다. 요청한 사람뿐이면 묻지 않는다.
func (s Store) visitsCheckPeople(ctx context.Context, userSub string, subs []string) error {
	if !slices.ContainsFunc(subs, func(sub string) bool { return sub != userSub }) {
		return nil
	}
	var known bool
	if err := s.DB(ctx).QueryRow(ctx, "SELECT $1::text[] <@ ARRAY(SELECT sub FROM users)", subs).Scan(&known); err != nil {
		return kit.DatabaseError(err)
	}
	if !known {
		return domain.ErrValidation
	}
	return nil
}

// DeleteVisit은 상대의 비공개 거래도 연결을 끊는다. 거래의 내용은 바꾸거나 반환하지 않는다.
func (s Store) DeleteVisit(ctx context.Context, _ string, id domain.ID) error {
	db := s.DB(ctx)
	if err := placesExec(ctx, db, "UPDATE place_visits SET deleted_at=now(),version=version+1,updated_at=now() WHERE id=$1 AND deleted_at IS NULL", id); err != nil {
		return err
	}
	batch := new(pgx.Batch)
	batch.Queue("UPDATE media_items SET visit_id=NULL,place_id=NULL,version=version+1,updated_at=now() WHERE visit_id=$1", id)
	batch.Queue("UPDATE ledger_transactions SET visit_id=NULL,version=version+1,updated_at=now() WHERE visit_id=$1", id)
	return placesRun(ctx, db, batch)
}

// SaveRating은 평가가 모두 비었으면 행을 지운다. 방문의 version을 올려야 상대의 기기에 전달된다.
func (s Store) SaveRating(ctx context.Context, userSub string, visitID domain.ID, rating app.Rating) (app.Visit, error) {
	db := s.DB(ctx)
	var err error
	if rating.Stars == nil && rating.Again == nil && rating.Comment == nil {
		_, err = db.Exec(ctx, "DELETE FROM visit_ratings WHERE visit_id=$1 AND user_sub=$2", visitID, userSub)
	} else {
		_, err = db.Exec(ctx, `INSERT INTO visit_ratings (visit_id,user_sub,stars,again,comment) VALUES ($1,$2,$3,$4,$5)
			ON CONFLICT (visit_id,user_sub) DO UPDATE SET stars=excluded.stars,again=excluded.again,comment=excluded.comment,updated_at=now()`,
			visitID, userSub, rating.Stars, rating.Again, rating.Comment)
	}
	if err != nil {
		return app.Visit{}, kit.DatabaseError(err)
	}
	return visitsScan(db.QueryRow(ctx, "UPDATE place_visits v SET version=version+1,updated_at=now() WHERE v.id=$1 AND v.deleted_at IS NULL RETURNING "+visitsColumns(2),
		visitID, userSub))
}

const visitsDishColumns = "d.id,d.visit_id,d.name,d.name_ko,d.price_minor,d.currency,d.liked_by,d.disliked_by,d.comment,d.media_id,d.receipt_item_id,d.version"

func visitsScanDish(row pgx.Row) (app.Dish, error) {
	var v app.Dish
	var minor *int64
	var currency *string
	err := row.Scan(&v.ID, &v.VisitID, &v.Name, &v.NameKo, &minor, &currency, &v.LikedBy, &v.DislikedBy, &v.Comment, &v.MediaID, &v.ReceiptItemID, &v.Version)
	if minor != nil && currency != nil {
		v.Price = &money.Money{Minor: *minor, Currency: *currency}
	}
	return v, kit.DatabaseError(err)
}

func (s Store) LockDish(ctx context.Context, _ string, id domain.ID) (app.Dish, error) {
	return visitsScanDish(s.DB(ctx).QueryRow(ctx, "SELECT "+visitsDishColumns+` FROM visit_dishes d JOIN place_visits v ON v.id=d.visit_id
		WHERE d.id=$1 AND v.deleted_at IS NULL FOR UPDATE OF d`, id))
}

// visitsSharedItem은 영수증과 거래가 모두 두 사람에게 공개된 항목인지 확인한다.
const visitsSharedItem = `SELECT EXISTS (SELECT 1 FROM receipt_items i JOIN receipts r ON r.id=i.receipt_id WHERE i.id=$1 AND r.deleted_at IS NULL AND r.visible_to IS NULL
	AND NOT EXISTS (SELECT 1 FROM ledger_transactions t WHERE t.id=r.transaction_id AND t.visible_to IS NOT NULL))`

// SaveDish는 비공개 영수증의 항목을 연결하지 못하게 한다. 메뉴의 이름과 가격은 상대에게도 보이므로 내 영수증도 거절한다.
func (s Store) SaveDish(ctx context.Context, _ string, v app.Dish, expected int) (app.Dish, error) {
	db := s.DB(ctx)
	var minor *int64
	var currency *string
	if v.Price != nil {
		minor, currency = &v.Price.Minor, &v.Price.Currency
	}
	if v.LikedBy == nil {
		v.LikedBy = []string{}
	}
	if v.DislikedBy == nil {
		v.DislikedBy = []string{}
	}
	args := []any{v.ID, v.Name, v.NameKo, minor, currency, v.LikedBy, v.DislikedBy, v.Comment, v.MediaID}
	if expected > 0 {
		return kit.UpdateVersion(ctx, db, visitsScanDish, `UPDATE visit_dishes d SET name=$2,name_ko=$3,price_minor=$4,currency=$5,liked_by=$6,disliked_by=$7,
			comment=$8,media_id=$9,version=version+1,updated_at=now() WHERE d.id=$1 AND d.version=$10 RETURNING `+visitsDishColumns,
			"SELECT version FROM visit_dishes WHERE id=$1", append(args, expected)...)
	}
	if v.ReceiptItemID != nil {
		var shared bool
		if err := db.QueryRow(ctx, visitsSharedItem, *v.ReceiptItemID).Scan(&shared); err != nil {
			return app.Dish{}, kit.DatabaseError(err)
		}
		if !shared {
			return app.Dish{}, domain.ErrValidation
		}
	}
	return visitsScanDish(db.QueryRow(ctx, `INSERT INTO visit_dishes AS d (id,name,name_ko,price_minor,currency,liked_by,disliked_by,comment,media_id,visit_id,receipt_item_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING `+visitsDishColumns, append(args, v.VisitID, v.ReceiptItemID)...))
}

func (s Store) DeleteDish(ctx context.Context, _ string, id domain.ID) error {
	return placesExec(ctx, s.DB(ctx), "DELETE FROM visit_dishes d USING place_visits v WHERE d.id=$1 AND v.id=d.visit_id AND v.deleted_at IS NULL", id)
}
