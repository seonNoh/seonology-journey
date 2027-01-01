package syncer

import (
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/syncer"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
)

// 장소, 방문, 메뉴, 찜은 두 사람이 함께 보는 행이므로 거래와 영수증의 금액을 읽지 않는다.

const (
	// placeAlive는 두 사람이 쓰는 장소만 남긴다. 나머지 장소 자료는 서버에만 둔다.
	// 합쳐진 장소는 in_use가 켜진 채 merged_into만 채워지므로, 여기서 빼야 기기의 사본이 삭제된다.
	placeAlive = "r.in_use AND r.merged_into IS NULL"

	// latestRatings는 사람마다 가장 최근의 평가이다. 추천의 후보 조회와 같은 기준이다.
	latestRatings = `(SELECT DISTINCT ON (vr.user_sub) vr.user_sub,vr.stars,vr.again
		FROM visit_ratings vr JOIN place_visits pv ON pv.id=vr.visit_id
		WHERE pv.place_id=r.id AND pv.state='confirmed' AND pv.deleted_at IS NULL
		ORDER BY vr.user_sub,pv.arrived_at DESC)`
	confirmedVisits = " FROM place_visits pv WHERE pv.place_id=r.id AND pv.state='confirmed' AND pv.deleted_at IS NULL)"
	// shownMedia는 휴지통에 없는 사진이다. 여행이 휴지통에 있으면 사진도 보이지 않는다.
	shownMedia = " FROM media_items m LEFT JOIN trips mt ON mt.id=m.trip_id WHERE m.deleted_at IS NULL AND mt.deleted_at IS NULL AND "
)

var placeSource = source{
	from: "places r LEFT JOIN place_profiles f ON f.place_id=r.id", alive: placeAlive, key: "r.id", keyType: "uuid",
	columns: prefixed("id,source,name,name_ko,name_ja,category,country_code,area_code,address,phone,website,opening_hours,indoor,google_place_id,spend_per_person_jpy,version") +
		`,ST_Y(r.geom::geometry),ST_X(r.geom::geometry),f.alias,f.cuisine,f.memo,coalesce(f.tags,'{}'),coalesce(f.hidden,false),f.version,
	(SELECT a.name FROM areas a WHERE a.code=r.area_code),
	(SELECT coalesce(m.r2_thumb_sm_key,m.r2_thumb_lg_key)` + shownMedia + `m.id=f.cover_media_id),
	(SELECT count(*)::integer` + confirmedVisits + `,
	(SELECT max(pv.visited_on)::text` + confirmedVisits + `,
	(SELECT avg(x.stars)::float8 FROM ` + latestRatings + ` x),
	(SELECT coalesce(array_agg(x.user_sub ORDER BY x.user_sub),'{}') FROM ` + latestRatings + ` x WHERE x.again=1),
	EXISTS (SELECT 1 FROM wish_places w WHERE w.place_id=r.id AND w.archived_at IS NULL AND w.deleted_at IS NULL)`,
	scan: scanPlace,
}

func scanPlace(row pgx.Row) (string, app.Item, error) {
	var v places.SavedPlace
	err := row.Scan(&v.ID, &v.Source, &v.Name.Original, &v.Name.Ko, &v.Name.Ja, &v.Category, &v.CountryCode, &v.AreaCode, &v.Address, &v.Phone,
		&v.Website, &v.OpeningHours, &v.Indoor, &v.GooglePlaceID, &v.SpendPerPersonJPY, &v.Version, &v.Geom.Lat, &v.Geom.Lng,
		&v.Alias, &v.Cuisine, &v.Memo, &v.Tags, &v.Hidden, &v.ProfileVersion, &v.AreaName, &v.CoverKey, &v.VisitCount, &v.LastVisitedOn,
		&v.AverageStars, &v.AgainBy, &v.Wished)
	return v.ID.String(), app.Item{Version: v.Version, Data: v}, err
}

var profileSource = source{
	from: "place_profiles r", alive: "true", key: "r.place_id", keyType: "uuid",
	columns: prefixed("place_id,alias,memo,tags,cuisine,cover_media_id,hidden,version"),
	scan:    scanProfile,
}

func scanProfile(row pgx.Row) (string, app.Item, error) {
	var v places.Profile
	err := row.Scan(&v.PlaceID, &v.Alias, &v.Memo, &v.Tags, &v.Cuisine, &v.CoverMediaID, &v.Hidden, &v.Version)
	return v.PlaceID.String(), app.Item{Version: v.Version, Data: v}, err
}

// visitSource는 지출을 읽지 않는다. 지출은 보는 사람마다 다른데 방문의 변경은 두 사람에게 같이 가므로,
// 넣으면 상대의 개인 지출이 드러나거나 거래가 바뀌어도 이전 금액이 남는다.
var visitSource = source{
	from: "place_visits r", alive: rowAlive, key: "r.id", keyType: "uuid",
	columns: prefixed("id,place_id,place_name,trip_id,day_id,card_id,state,source,arrived_at,left_at,timezone,visited_on::text,area_code,confidence,visitors,candidates,note,created_by,version,created_at,updated_at") +
		`,ST_Y(r.geom::geometry),ST_X(r.geom::geometry),
	(SELECT jsonb_agg(jsonb_build_object('user_sub',vr.user_sub,'stars',vr.stars,'again',vr.again,'comment',vr.comment) ORDER BY vr.user_sub)
		FROM visit_ratings vr WHERE vr.visit_id=r.id),
	(SELECT jsonb_agg(jsonb_build_object('id',d.id,'visit_id',d.visit_id,'receipt_item_id',d.receipt_item_id,'name',d.name,'name_ko',d.name_ko,
			'price_minor',d.price_minor,'currency',d.currency,'liked_by',d.liked_by,'disliked_by',d.disliked_by,'comment',d.comment,
			'media_id',d.media_id,'version',d.version) ORDER BY d.id)
		FROM visit_dishes d WHERE d.visit_id=r.id),
	(SELECT count(*)::integer` + shownMedia + `m.visit_id=r.id)`,
	scan: scanVisit,
}

func scanVisit(row pgx.Row) (string, app.Item, error) {
	var v places.Visit
	var lat, lng *float64
	var candidates, ratings, dishes []byte
	if err := row.Scan(&v.ID, &v.PlaceID, &v.PlaceName, &v.TripID, &v.DayID, &v.CardID, &v.State, &v.Source, &v.ArrivedAt, &v.LeftAt, &v.Timezone,
		&v.VisitedOn, &v.AreaCode, &v.Confidence, &v.Visitors, &candidates, &v.Note, &v.CreatedBy, &v.Version, &v.CreatedAt, &v.UpdatedAt,
		&lat, &lng, &ratings, &dishes, &v.MediaCount); err != nil {
		return "", app.Item{}, err
	}
	v.Geom = point(lat, lng)
	if err := json.Unmarshal(candidates, &v.Candidates); err != nil {
		return "", app.Item{}, fmt.Errorf("visit candidates: %w", err)
	}
	var err error
	if v.Ratings, err = visitRatings(ratings); err != nil {
		return "", app.Item{}, err
	}
	v.Dishes, err = visitDishes(dishes)
	return v.ID.String(), app.Item{Version: v.Version, Data: v}, err
}

// ratingJSON과 dishJSON은 visitSource의 하위 조회가 만드는 값이다.
type ratingJSON struct {
	UserSub string  `json:"user_sub"`
	Stars   *int    `json:"stars"`
	Again   *int    `json:"again"`
	Comment *string `json:"comment"`
}

type dishJSON struct {
	ID            domain.ID  `json:"id"`
	VisitID       domain.ID  `json:"visit_id"`
	ReceiptItemID *domain.ID `json:"receipt_item_id"`
	Name          string     `json:"name"`
	NameKo        *string    `json:"name_ko"`
	PriceMinor    *int64     `json:"price_minor"`
	Currency      *string    `json:"currency"`
	LikedBy       []string   `json:"liked_by"`
	DislikedBy    []string   `json:"disliked_by"`
	Comment       *string    `json:"comment"`
	MediaID       *domain.ID `json:"media_id"`
	Version       int        `json:"version"`
}

func visitRatings(raw []byte) ([]places.Rating, error) {
	if raw == nil {
		return nil, nil
	}
	var rows []ratingJSON
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, fmt.Errorf("visit ratings: %w", err)
	}
	ratings := make([]places.Rating, len(rows))
	for i, row := range rows {
		ratings[i] = places.Rating(row)
	}
	return ratings, nil
}

func visitDishes(raw []byte) ([]places.Dish, error) {
	if raw == nil {
		return nil, nil
	}
	var rows []dishJSON
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, fmt.Errorf("visit dishes: %w", err)
	}
	dishes := make([]places.Dish, len(rows))
	for i, row := range rows {
		dishes[i] = places.Dish{ID: row.ID, VisitID: row.VisitID, Name: row.Name, NameKo: row.NameKo, Price: price(row.PriceMinor, row.Currency),
			LikedBy: row.LikedBy, DislikedBy: row.DislikedBy, Comment: row.Comment, MediaID: row.MediaID, ReceiptItemID: row.ReceiptItemID, Version: row.Version}
	}
	return dishes, nil
}

// dishSource는 부모 방문의 별칭으로 v를 쓴다. 방문을 휴지통으로 옮겨도 메뉴의 행은 그대로이다.
var dishSource = source{
	from: "visit_dishes r JOIN place_visits v ON v.id=r.visit_id", alive: "v.deleted_at IS NULL", key: "r.id", keyType: "uuid",
	columns: prefixed("id,visit_id,receipt_item_id,name,name_ko,price_minor,currency,liked_by,disliked_by,comment,media_id,version"),
	scan:    scanDish,
}

func scanDish(row pgx.Row) (string, app.Item, error) {
	var v places.Dish
	var minor *int64
	var currency *string
	err := row.Scan(&v.ID, &v.VisitID, &v.ReceiptItemID, &v.Name, &v.NameKo, &minor, &currency, &v.LikedBy, &v.DislikedBy, &v.Comment, &v.MediaID, &v.Version)
	v.Price = price(minor, currency)
	return v.ID.String(), app.Item{Version: v.Version, Data: v}, err
}

func price(minor *int64, currency *string) *money.Money {
	if minor == nil || currency == nil {
		return nil
	}
	return &money.Money{Minor: *minor, Currency: *currency}
}

var wishSource = source{
	from: "wish_places r", alive: rowAlive, key: "r.id", keyType: "uuid",
	columns: prefixed("id,place_id,trip_id,added_by,liked_by,reason,source_url,tags,notify_nearby,archived_at,version,created_at"),
	scan:    scanWish,
}

func scanWish(row pgx.Row) (string, app.Item, error) {
	var v places.Wish
	err := row.Scan(&v.ID, &v.PlaceID, &v.TripID, &v.AddedBy, &v.LikedBy, &v.Reason, &v.SourceURL, &v.Tags, &v.NotifyNearby, &v.ArchivedAt, &v.Version, &v.CreatedAt)
	return v.ID.String(), app.Item{Version: v.Version, Data: v}, err
}

// zoneSource는 만든 사람의 구역만 읽는다. private_zones와 그 변경 순번에는 visible_to가 항상 있다.
var zoneSource = source{
	from: "private_zones r", alive: "true", key: "r.id", keyType: "uuid", scoped: true,
	columns: prefixed("id,user_sub,label,radius_m,version") + ",ST_Y(r.geom::geometry),ST_X(r.geom::geometry)",
	scan:    scanZone,
}

func scanZone(row pgx.Row) (string, app.Item, error) {
	var v places.Zone
	err := row.Scan(&v.ID, &v.UserSub, &v.Label, &v.RadiusM, &v.Version, &v.Geom.Lat, &v.Geom.Lng)
	return v.ID.String(), app.Item{Version: v.Version, Data: v}, err
}
