package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres"
	pgdiscover "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/discover"
	pgkit "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	pgledger "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/ledger"
	pgplaces "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/discover"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/place"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
	"git.seonology.com/seonology/seonology-journey/apps/server/migrations"
)

const (
	areaWest, areaEast = "01101", "01102" // 경도 141.1에서 맞닿은 두 지역
	undecidedArea      = "所属未定地"
)

// undecidedCodes는 국토수치정보에서 소속이 정해지지 않은 지역이다.
var undecidedCodes = []string{"12000", "13000", "23000", "30000", "40000", "46000", "47000"}

// fakeSearch는 Google 이름 검색이다.
type fakeSearch struct {
	answer func(query string) []domain.Place
}

func (s *fakeSearch) SearchPlaces(_ context.Context, query ports.PlaceSearchQuery) (ports.Page[domain.Place], error) {
	if s.answer == nil {
		return ports.Page[domain.Place]{}, nil
	}
	return ports.Page[domain.Place]{Items: s.answer(query.Query)}, nil
}

// placeFixture는 운영과 같은 서버와, 작업을 바로 실행할 수 있게 같은 DB에 연결한 저장소이다.
type placeFixture struct {
	*bookFixture
	places   pgplaces.Store
	search   *fakeSearch
	recorder *places.Recorder
	discover *discover.Service
}

func newPlaceFixture(t *testing.T) *placeFixture {
	t.Helper()
	f := &placeFixture{bookFixture: newBookFixture(t), search: &fakeSearch{}}
	var err error
	f.store, err = postgres.Open(f.alice.ctx, f.db.Config().ConnString(), migrations.Files)
	must(t, err)
	t.Cleanup(f.store.Close)
	f.places = pgplaces.Store{Source: f.store}
	signals, repo := pgplaces.SignalStore{Source: f.store}, pgledger.Repository{Source: f.store}
	books := &ledger.Service{Tx: f.store, Settings: repo, Accounts: repo, Categories: repo, Merchants: repo, Rules: repo, Transactions: repo, Rates: repo}
	f.recorder, err = places.NewRecorder(places.RecorderDeps{Tx: f.store, Jobs: pgkit.Jobs{Source: f.store}, Places: f.places, Visits: f.places, Zones: f.places,
		Signals: signals, Receipts: signals, Coordinates: signals, Legs: signals, Ledger: books, Search: f.search})
	must(t, err)
	lookup, err := places.NewService(places.ServiceDeps{Tx: f.store, Places: f.places, Visits: f.places, Wishes: f.places, Zones: f.places,
		Recorder: f.recorder, Transactions: books})
	must(t, err)
	store := pgdiscover.Store{Source: f.store}
	f.discover, err = discover.NewService(discover.ServiceDeps{Tx: f.store, Candidates: store, Recommendations: store, Weathers: store,
		Areas: f.places, Places: lookup, BoundariesURL: "https://journey.example/areas/", Forecast: sunny{}})
	must(t, err)

	f.area(t, areaWest, "JP", "札幌市中央区", "石狩振興局", 141, 141.1)
	f.area(t, areaEast, "JP", "札幌市北区", "空知総合振興局", 141.1, 141.2)
	f.area(t, "KR-11010", "KR", "종로구", "서울특별시", 126, 126.1)
	for i, code := range undecidedCodes {
		f.area(t, code, "JP", undecidedArea, "根室振興局", 145+float64(i), 145.1+float64(i))
	}
	return f
}

// area는 북위 43도에서 43.1도까지의 네모난 지역이다.
func (f *placeFixture) area(t *testing.T, code, country, name, subregion string, west, east float64) {
	t.Helper()
	f.exec(t, `INSERT INTO areas (code,country_code,name,prefecture,subregion,centroid,revision)
		VALUES ($1,$2,$3,'北海道',$4,ST_SetSRID(ST_MakePoint(($5::float8+$6::float8)/2,43.05),4326)::geography,'test')`, code, country, name, subregion, west, east)
	f.exec(t, "INSERT INTO area_parts (code,part,geom) VALUES ($1,1,ST_MakeEnvelope($2,43,$3,43.1,4326))", code, west, east)
}

// with는 하위 시험의 t로 바꾼 사본이다.
func (f *placeFixture) with(t *testing.T) *placeFixture {
	copied := *f
	copied.bookFixture = f.bookFixture.with(t)
	return &copied
}

// spot은 서로 1.1km 떨어진 곳이다. 시험마다 다른 번호를 써서 방문이 합쳐지지 않게 한다.
func spot(n int) domain.Point { return domain.Point{Lat: 43.005 + .01*float64(n), Lng: 141.05} }

func north(at domain.Point, meters float64) domain.Point {
	return domain.Point{Lat: at.Lat + meters/111_195, Lng: at.Lng}
}

func geom(at domain.Point) object { return object{"lat": at.Lat, "lng": at.Lng} }

// noon은 days일 전 정오이다.
func (f *placeFixture) noon(days int) time.Time {
	day := f.now.AddDate(0, 0, -days)
	return time.Date(day.Year(), day.Month(), day.Day(), 12, 0, 0, 0, homeLocation)
}

// catalog는 importer와 같은 방법으로 번호를 만들어 장소 자료를 넣는다.
func (f *placeFixture) catalog(t *testing.T, source, name, category string, at domain.Point, phone string) string {
	t.Helper()
	area, err := f.places.AreaAt(f.alice.ctx, at)
	must(t, err)
	var code *string
	if area != nil {
		code = &area.Code
	}
	var id string
	must(t, f.db.QueryRow(f.alice.ctx, `INSERT INTO places (id,source,source_id,name,category,confidence,country_code,area_code,phone,phone_norm,geom)
		VALUES (journey_uuidv7(),$1,gen_random_uuid()::text,$2,$3,0.9,'JP',$4,nullif($5,''),nullif($6,''),ST_SetSRID(ST_MakePoint($7,$8),4326)::geography) RETURNING id::text`,
		source, name, category, code, phone, place.NormalizePhone(phone, "JP"), at.Lng, at.Lat).Scan(&id))
	return id
}

func (f *placeFixture) savePlace(api apiClient, name string, at domain.Point, changes ...object) gen.SavedPlace {
	api.t.Helper()
	var saved gen.SavedPlace
	api.request("POST", "/api/v1/places", merged(object{"id": newFixtureID(api.t), "name": name, "category": "cafe", "country_code": "JP", "geom": geom(at)}, changes...), 201, &saved)
	return saved
}

func (f *placeFixture) signal(t *testing.T, source string, at time.Time, changes ...object) object {
	t.Helper()
	return merged(object{"id": newFixtureID(t), "source": source, "arrived_at": at, "timezone": "Asia/Tokyo"}, changes...)
}

func (f *placeFixture) saveVisit(api apiClient, body object) gen.Visit {
	api.t.Helper()
	var visit gen.Visit
	api.request("POST", "/api/v1/visits", body, 201, &visit)
	return visit
}

func (f *placeFixture) visits(api apiClient, query string) []gen.Visit {
	api.t.Helper()
	var page gen.VisitPage
	api.request("GET", "/api/v1/visits?limit=100&"+query, nil, 200, &page)
	return page.Items
}

func (f *placeFixture) detail(api apiClient, id string) gen.PlaceDetail {
	api.t.Helper()
	var detail gen.PlaceDetail
	api.request("GET", "/api/v1/places/"+id, nil, 200, &detail)
	return detail
}

// run은 작업 하나를 기다리지 않고 실행한다.
func (f *placeFixture) run(t *testing.T, kind, sub string, payload any) {
	t.Helper()
	raw, err := json.Marshal(payload)
	must(t, err)
	handler := f.recorder.JobHandlers()[kind]
	if handler == nil {
		handler = f.discover.JobHandlers()[kind]
	}
	must(t, handler(f.alice.ctx, domain.OutboxJob{JobType: kind, OwnerSub: &sub, Payload: raw}))
}

func (f *placeFixture) cluster(t *testing.T, sub string, at time.Time) {
	t.Helper()
	f.run(t, places.VisitClusterJob, sub, places.ClusterPayload{Day: domain.Date(at.UTC().Format(time.DateOnly))})
}

// photo는 EXIF를 읽은 뒤의 사진이다.
func (f *placeFixture) photo(t *testing.T, sub string, at domain.Point, taken time.Time) string {
	t.Helper()
	id := newFixtureID(t)
	sum := sha256.Sum256([]byte(id))
	f.exec(t, `INSERT INTO media_items (id,uploader_sub,media_type,r2_original_key,sha256_hex,mime_type,byte_size,geom,taken_at,taken_tz)
		VALUES ($1::uuid,$2,'photo','media/'||$1::text,$3,'image/jpeg',10,ST_SetSRID(ST_MakePoint($4,$5),4326)::geography,$6,'Asia/Tokyo')`,
		id, sub, hex.EncodeToString(sum[:]), at.Lng, at.Lat, taken)
	return id
}

func (f *placeFixture) card(api apiClient, trip tripFixture, title string, changes ...object) gen.PlanCard {
	api.t.Helper()
	var card gen.PlanCard
	api.request("POST", "/api/v1/trips/"+trip.Trip.ID+"/cards", merged(object{"category": "schedule", "title": title, "day_id": trip.Days[0].ID,
		"details": object{"category": "schedule"}}, changes...), 201, &card)
	return card
}

// together는 두 사람의 요청을 동시에 보내고 상태 코드를 정렬해 반환한다.
func (f *placeFixture) together(t *testing.T, n int, send func(api apiClient, i int) (int, []byte)) []int {
	t.Helper()
	statuses := make([]int, n)
	var group sync.WaitGroup
	for i := range n {
		api := []apiClient{f.alice, f.bob}[i%2]
		group.Go(func() { statuses[i], _ = send(api, i) })
	}
	group.Wait()
	slices.Sort(statuses)
	return statuses
}

func TestPlacesIntegration(t *testing.T) {
	f := newPlaceFixture(t)
	for _, check := range []struct {
		name string
		run  func(*testing.T, *placeFixture)
	}{
		{"시·군·구", checkAreas},
		{"장소와 메모", checkPlaceRecords},
		{"찜과 구역", checkWishesAndZones},
		{"방문과 메뉴", checkVisitRecords},
		{"정렬과 커서", checkPlaceSorts},
		{"장소 합치기", checkPlaceMerge},
		{"구역 제외", checkPrivateSignals},
		{"동시에 온 신호", checkConcurrentSignals},
		{"사진과 머문 기록", checkPhotoVisits},
		{"영수증의 방문", checkReceiptVisits},
		{"카드의 좌표", checkCardCoordinates},
		{"카드 사이 이동", checkCardLegs},
		{"추천", checkRecommendations},
	} {
		t.Run(check.name, func(t *testing.T) { check.run(t, f.with(t)) })
	}
	if n := f.count(t, "places WHERE substr(id::text,15,1)<>'7'"); n != 0 {
		t.Errorf("UUIDv7이 아닌 장소 번호 %d건", n)
	}
	if dead := f.count(t, "outbox_jobs WHERE status='dead'"); dead != 0 {
		t.Errorf("실패한 작업 %d건", dead)
	}
}

func checkAreas(t *testing.T, f *placeFixture) {
	for name, test := range map[string]struct {
		at   domain.Point
		want string
	}{
		"안":             {domain.Point{Lat: 43.05, Lng: 141.05}, areaWest},
		"옆 지역":          {domain.Point{Lat: 43.05, Lng: 141.1001}, areaEast},
		"맞닿은 경계":        {domain.Point{Lat: 43.05, Lng: 141.1}, areaWest},
		"300m 떨어진 바다":   {domain.Point{Lat: 43.05, Lng: 141 - .00369}, areaWest},
		"600m 떨어진 바다":   {domain.Point{Lat: 43.05, Lng: 141 - .00738}, ""},
		"모든 지역에서 먼 바다":  {domain.Point{Lat: 30, Lng: 150}, ""},
		"소속이 정해지지 않은 곳": {domain.Point{Lat: 43.05, Lng: 145.05}, undecidedCodes[0]},
	} {
		area, err := f.places.AreaAt(f.alice.ctx, test.at)
		must(t, err)
		if got := ""; area != nil {
			got = area.Code
			if got != test.want {
				t.Errorf("%s: %s, 원하는 값 %q", name, got, test.want)
			}
		} else if test.want != "" {
			t.Errorf("%s: 지역 없음, 원하는 값 %s", name, test.want)
		}
	}
	japan := domain.CountryJP
	for text, want := range map[string][]string{"札幌市北区のカフェ": {areaEast}, "札幌市": {areaWest, areaEast}, "종로구": nil, "x": nil} {
		found, err := f.places.AreasNamed(f.alice.ctx, text, &japan)
		must(t, err)
		var codes []string
		for _, area := range found {
			codes = append(codes, area.Code)
		}
		if !slices.Equal(codes, want) {
			t.Errorf("「%s」의 지역 %v, 원하는 값 %v", text, codes, want)
		}
	}
}

func checkPlaceRecords(t *testing.T, f *placeFixture) {
	saved := f.savePlace(f.alice, "ひかり珈琲", spot(0), object{"google_place_id": "g-1", "memo": "창가 자리", "tags": []string{"조용함"}, "phone": "011-111-2222"})
	path := "/api/v1/places/" + saved.Id.String()
	if value(saved.AreaCode) != areaWest || value(saved.AreaName) != "札幌市中央区" || saved.Source != "user" || value(saved.ProfileVersion) != 1 || value(saved.Memo) != "창가 자리" {
		t.Errorf("저장한 장소 %+v", saved)
	}
	// 같은 Google 장소를 다시 저장하면 기존 장소를 쓰고 메모를 덮어쓰지 않는다.
	again := f.savePlace(f.bob, "다른 이름", spot(0), object{"google_place_id": "g-1", "memo": "덮어쓸 메모", "tags": []string{"디저트"}})
	if again.Id != saved.Id || value(again.Memo) != "창가 자리" || again.Name.Original != "ひかり珈琲" || len(again.Tags) != 2 {
		t.Errorf("같은 Google 장소 %+v", again)
	}
	version := value(again.ProfileVersion)
	f.bob.request("PATCH", path, object{"alias": "x"}, 409, nil)
	f.bob.request("PATCH", path, object{"profile_version": version, "name": "x"}, 400, nil)
	var patched gen.SavedPlace
	f.bob.request("PATCH", path, object{"profile_version": version, "alias": "히카리", "memo": nil}, 200, &patched)
	if value(patched.Alias) != "히카리" || !patched.Memo.IsNull() || value(patched.ProfileVersion) != version+1 {
		t.Errorf("고친 메모 %+v", patched)
	}
	f.alice.request("PATCH", path, object{"profile_version": version, "alias": "늦은 수정"}, 409, nil)
	for _, query := range []string{"q=" + url.QueryEscape("히카리"), "q=" + url.QueryEscape("ひかり"), "category=cafe&area=" + areaWest} {
		var page gen.SavedPlacePage
		f.alice.request("GET", "/api/v1/places?status=all&"+query, nil, 200, &page)
		if !slices.ContainsFunc(page.Items, func(item gen.SavedPlace) bool { return item.Id == saved.Id }) {
			t.Errorf("%s로 찾지 못했습니다", query)
		}
	}

	// 장소 자료의 번호는 DB의 journey_uuidv7()이 만들며, 쓰기 시작하면 두 사람의 기기에도 간다.
	shop := f.catalog(t, "overture", "みなみ食堂", "restaurant", north(spot(0), 400), "011-333-4444")
	_, cursor := syncAll(f.bob, "")
	if used := f.savePlace(f.alice, "みなみ食堂", north(spot(0), 400), object{"catalog_id": shop}); used.Id.String() != shop || used.Source != "overture" || value(used.Attribution) == "" {
		t.Errorf("장소 자료 %+v", used)
	}
	changes, _ := syncAll(f.bob, cursor)
	if !slices.ContainsFunc(changes, func(c gen.SyncChange) bool { return c.Entity == "place" && c.Id == shop && c.Op == "upsert" }) {
		t.Error("쓰기 시작한 장소가 동기화되지 않습니다")
	}
	statuses := f.together(t, 2, func(api apiClient, i int) (int, []byte) {
		return api.send(t, "PATCH", "/api/v1/places/"+shop, object{"memo": fmt.Sprint("메모 ", i)}, http.Header{})
	})
	if !slices.Equal(statuses, []int{200, 409}) || f.count(t, "place_profiles WHERE place_id=$1", shop) != 1 {
		t.Errorf("동시에 쓴 메모 %v", statuses)
	}
	for _, body := range []object{{"text": "011-333-4444"}, {"text": "みなみ食堂", "near": geom(spot(0))}} {
		var found struct{ Items []gen.PlaceCandidate }
		status, raw := f.alice.send(t, "POST", "/api/v1/places:resolve", body, http.Header{})
		if status != 200 || json.Unmarshal(raw, &found) != nil {
			t.Errorf("장소 찾기 %d: %s", status, raw)
		} else if body["near"] == nil && (len(found.Items) != 1 || value(found.Items[0].CatalogId).String() != shop) {
			t.Errorf("전화번호로 찾은 장소 %+v", found.Items)
		}
	}
	f.alice.request("GET", "/api/v1/places/"+newFixtureID(t), nil, 404, nil)
}

func checkWishesAndZones(t *testing.T, f *placeFixture) {
	id := f.catalog(t, "overture", "みどり公園", "park", spot(1), "")
	statuses := f.together(t, 2, func(api apiClient, _ int) (int, []byte) {
		return api.send(t, "POST", "/api/v1/wishes", object{"id": newFixtureID(t), "place_id": id, "tags": []string{"봄"}}, http.Header{})
	})
	var page gen.WishPlacePage
	f.alice.request("GET", "/api/v1/wishes?limit=100", nil, 200, &page)
	if !slices.Equal(statuses, []int{201, 201}) || len(page.Items) != 1 || len(page.Items[0].LikedBy) != 2 || page.Items[0].PlaceId.String() != id {
		t.Fatalf("동시에 찜한 장소 %v, %+v", statuses, page.Items)
	}
	wish := page.Items[0]
	path := "/api/v1/wishes/" + wish.Id.String()
	f.bob.request("PATCH", path, object{"version": wish.Version + 1, "liked": false}, 409, nil)
	f.bob.request("PATCH", path, object{"version": wish.Version, "liked": false, "reason": "벚꽃"}, 200, &wish)
	if !slices.Equal(wish.LikedBy, []string{"admin-1"}) || value(wish.Reason) != "벚꽃" {
		t.Errorf("고친 찜 %+v", wish)
	}
	f.alice.request("PATCH", path, object{"version": wish.Version, "archived": true}, 200, &wish)
	for query, want := range map[string]int{"": 0, "archived=true": 1} {
		f.alice.request("GET", "/api/v1/wishes?"+query, nil, 200, &page)
		if len(page.Items) != want {
			t.Errorf("%q의 찜 %d건", query, len(page.Items))
		}
	}
	// 보관한 뒤에 다시 찜하면 새 찜이 된다.
	var second gen.WishPlace
	f.bob.request("POST", "/api/v1/wishes", object{"id": newFixtureID(t), "place_id": id}, 201, &second)
	if second.Id == wish.Id || !f.detail(f.alice, id).Place.Wished {
		t.Errorf("다시 찜한 장소 %+v", second)
	}
	f.bob.request("DELETE", "/api/v1/wishes/"+second.Id.String(), nil, 204, nil)
	f.bob.request("DELETE", "/api/v1/wishes/"+second.Id.String(), nil, 404, nil)

	var zone gen.PrivateZone
	_, cursor := syncAll(f.bob, "")
	f.alice.request("POST", "/api/v1/private-zones", object{"id": newFixtureID(t), "label": "앨리스의 구역", "geom": geom(spot(1))}, 201, &zone)
	zones := func(api apiClient) int {
		var page gen.PrivateZonePage
		api.request("GET", "/api/v1/private-zones", nil, 200, &page)
		return len(page.Items)
	}
	if zone.RadiusM != 200 || zones(f.alice) != 1 || zones(f.bob) != 0 {
		t.Errorf("구역 %d건, %d건", zones(f.alice), zones(f.bob))
	}
	f.alice.request("POST", "/api/v1/private-zones", object{"id": newFixtureID(t), "label": "x", "geom": geom(spot(1)), "radius_m": 49}, 400, nil)
	f.bob.request("DELETE", "/api/v1/private-zones/"+zone.Id.String(), nil, 404, nil)
	f.alice.request("DELETE", "/api/v1/private-zones/"+zone.Id.String(), nil, 204, nil)
	if changes, _ := syncAll(f.bob, cursor); len(changes) != 0 {
		t.Errorf("상대의 구역 때문에 온 변경 %+v", changes)
	}
}

func checkVisitRecords(t *testing.T, f *placeFixture) {
	home := f.savePlace(f.alice, "もり食堂", spot(2))
	id := home.Id.String()
	visit := f.saveVisit(f.alice, f.signal(t, "manual", f.noon(3), object{"place_id": id, "note": "점심"}))
	if visit.State != "confirmed" || value(visit.AreaCode) != areaWest || visit.VisitedOn.String() != f.noon(3).Format(time.DateOnly) || !slices.Equal(visit.Visitors, []string{"admin-1"}) {
		t.Errorf("직접 적은 방문 %+v", visit)
	}
	path := "/api/v1/visits/" + visit.Id.String()
	for i, api := range []apiClient{f.alice, f.bob} {
		api.request("PUT", path+"/rating", object{"stars": 4 + i, "again": 1}, 200, &visit)
	}
	if detail := f.detail(f.bob, id); len(visit.Ratings) != 2 || value(detail.Place.AverageStars) != 4.5 || len(detail.Place.AgainBy) != 2 || detail.Stats.VisitCount != 1 {
		t.Errorf("평가 %+v, 장소 %+v", visit.Ratings, detail.Place)
	}
	f.bob.request("PATCH", path, object{"version": visit.Version - 1, "note": "x"}, 409, nil)
	f.bob.request("PATCH", path, object{"version": visit.Version, "visitors": []string{"admin-1", "admin-2"}, "left_at": f.noon(3).Add(time.Hour)}, 200, &visit)
	var dish gen.VisitDish
	f.alice.request("POST", path+"/dishes", object{"id": newFixtureID(t), "name": "ざるそば", "price": amount(900, "JPY")}, 201, &dish)
	dishPath := "/api/v1/dishes/" + dish.Id.String()
	f.bob.request("PATCH", dishPath, object{"version": dish.Version, "verdict": 1}, 200, &dish)
	if !slices.Equal(dish.LikedBy, []string{"admin-2"}) || value(dish.Price).Minor != 900 {
		t.Errorf("메뉴 %+v", dish)
	}
	day := f.noon(3).Format(time.DateOnly)
	for query, want := range map[string]int{"place=" + id: 1, "place=" + id + "&from=" + day + "&to=" + day: 1, "place=" + id + "&state=suggested": 0,
		"place=" + id + "&from=" + f.noon(2).Format(time.DateOnly): 0} {
		if got := f.visits(f.bob, query); len(got) != want || want == 1 && len(got[0].Dishes) != 1 {
			t.Errorf("%s의 방문 %+v", query, got)
		}
	}
	for range 3 { // 60분 안이 아니므로 모두 다른 방문이다
		f.saveVisit(f.bob, f.signal(t, "manual", f.noon(10+len(f.visits(f.bob, "place="+id))), object{"place_id": id}))
	}
	var seen []string
	for cursor := ""; ; {
		var page gen.VisitPage
		f.alice.request("GET", "/api/v1/visits?limit=1&place="+id+cursorQuery(cursor), nil, 200, &page)
		for _, item := range page.Items {
			seen = append(seen, item.Id.String())
		}
		if cursor = value(page.NextCursor); cursor == "" {
			break
		}
	}
	if slices.Sort(seen); len(slices.Compact(seen)) != 4 {
		t.Errorf("쪽마다 읽은 방문 %d건", len(seen))
	}
	_, cursor := syncAll(f.bob, "")
	f.alice.request("DELETE", path, nil, 204, nil)
	f.alice.request("DELETE", path, nil, 404, nil)
	f.alice.request("PATCH", dishPath, object{"version": dish.Version, "verdict": -1}, 404, nil)
	changes, _ := syncAll(f.bob, cursor)
	if !slices.ContainsFunc(changes, func(c gen.SyncChange) bool {
		return c.Entity == "visit" && c.Id == visit.Id.String() && c.Op == "delete"
	}) {
		t.Errorf("지운 방문의 변경 %+v", changes)
	}
	fresh, _ := syncAll(f.bob, "")
	if slices.ContainsFunc(fresh, func(c gen.SyncChange) bool { return c.Id == dish.Id.String() || c.Id == visit.Id.String() }) {
		t.Error("처음 받기에 지운 방문이나 그 방문의 메뉴가 있습니다")
	}
}

func cursorQuery(cursor string) string {
	if cursor == "" {
		return ""
	}
	return "&cursor=" + url.QueryEscape(cursor)
}

// 같은 값이 많은 목록을 두 건씩 읽어도 빠지거나 겹치는 장소가 없어야 한다.
func checkPlaceSorts(t *testing.T, f *placeFixture) {
	for i := range 7 {
		saved := f.savePlace(f.alice, []string{"いろは", "いろは", "にほへ"}[i%3], north(spot(3), float64(300*(i/2))), object{"category": "museum"})
		for n := range i % 3 {
			visit := f.saveVisit(f.alice, f.signal(t, "manual", f.noon(20+n), object{"place_id": saved.Id}))
			f.alice.request("PUT", "/api/v1/visits/"+visit.Id.String()+"/rating", object{"stars": 3 + i%2}, 200, nil)
		}
	}
	list := func(query string, limit int) (ids []string, items []gen.SavedPlace) {
		for cursor := ""; ; {
			var page gen.SavedPlacePage
			f.bob.request("GET", fmt.Sprintf("/api/v1/places?status=all&category=museum&limit=%d&%s%s", limit, query, cursorQuery(cursor)), nil, 200, &page)
			for _, item := range page.Items {
				ids, items = append(ids, item.Id.String()), append(items, item)
			}
			if cursor = value(page.NextCursor); cursor == "" {
				return ids, items
			}
		}
	}
	here := fmt.Sprintf("&lat=%f&lng=%f", spot(3).Lat, spot(3).Lng)
	ordered := map[string]func(a, b gen.SavedPlace) bool{
		"sort=recent":          func(a, b gen.SavedPlace) bool { return true },
		"sort=stars":           func(a, b gen.SavedPlace) bool { return value(a.AverageStars) >= value(b.AverageStars) },
		"sort=visits":          func(a, b gen.SavedPlace) bool { return a.VisitCount >= b.VisitCount },
		"sort=distance" + here: func(a, b gen.SavedPlace) bool { return value(a.DistanceM) <= value(b.DistanceM) },
		"sort=name":            func(a, b gen.SavedPlace) bool { return a.Name.Original <= b.Name.Original },
	}
	for query, inOrder := range ordered {
		whole, items := list(query, 100)
		pages, _ := list(query, 2)
		if len(whole) != 7 || !slices.Equal(whole, pages) {
			t.Errorf("%s: 한 번에 %d건, 두 건씩 %d건", query, len(whole), len(pages))
		}
		for i := 1; i < len(items); i++ {
			if !inOrder(items[i-1], items[i]) {
				t.Errorf("%s: %d번째의 순서가 다릅니다", query, i)
			}
		}
	}
	var page gen.SavedPlacePage
	f.bob.request("GET", "/api/v1/places?status=all&category=museum&limit=2&sort=stars", nil, 200, &page)
	f.bob.request("GET", "/api/v1/places?status=all&limit=2&sort=name&cursor="+url.QueryEscape(value(page.NextCursor)), nil, 400, nil)
	f.bob.request("GET", "/api/v1/places?sort=distance", nil, 400, nil)
}

func checkPlaceMerge(t *testing.T, f *placeFixture) {
	from := f.savePlace(f.alice, "かえで館", spot(4), object{"memo": "앨리스의 메모", "tags": []string{"가"}})
	into := f.savePlace(f.bob, "カエデ館", north(spot(4), 20), object{"memo": "밥의 메모", "tags": []string{"나"}})
	old, kept := from.Id.String(), into.Id.String()
	f.alice.request("POST", "/api/v1/wishes", object{"id": newFixtureID(t), "place_id": old}, 201, nil)
	f.bob.request("POST", "/api/v1/wishes", object{"id": newFixtureID(t), "place_id": kept}, 201, nil)
	visit := f.saveVisit(f.alice, f.signal(t, "manual", f.noon(4), object{"place_id": old}))
	cash := f.account(f.bob, "합치기 현금", "cash", "JPY")
	create(f.bob, f.expense(t, cash.Id, "food.eatout", 1300, "JPY", object{"place_id": old}))
	create(f.bob, f.expense(t, cash.Id, "food.eatout", 54321, "JPY", object{"place_id": old, "visibility": "private"}))
	_, cursor := syncAll(f.alice, "")

	var saved gen.SavedPlace
	f.alice.request("PATCH", "/api/v1/places/"+old, object{"merge_into": kept}, 200, &saved)
	if saved.Id != into.Id || saved.VisitCount != 1 || !saved.Wished || len(saved.Tags) != 2 || !strings.Contains(value(saved.Memo), "앨리스의 메모") || !strings.Contains(value(saved.Memo), "밥의 메모") {
		t.Errorf("합친 장소 %+v", saved)
	}
	for _, table := range []string{"place_visits", "ledger_transactions", "place_profiles", "wish_places WHERE deleted_at IS NULL AND"} {
		if !strings.Contains(table, "WHERE") {
			table += " WHERE"
		}
		if n := f.count(t, table+" place_id=$1", old); n != 0 {
			t.Errorf("%s에 없어진 장소를 가리키는 행 %d건", table, n)
		}
	}
	if n := f.count(t, "wish_places WHERE place_id=$1 AND deleted_at IS NULL AND cardinality(liked_by)=2", kept); n != 1 {
		t.Errorf("합친 찜 %d건", n)
	}
	// 이전 번호로 열어도 남은 장소가 나오고, 금액은 볼 수 있는 거래만 더한다.
	for api, want := range map[*apiClient]int64{&f.alice: 1300, &f.bob: 1300 + 54321} {
		detail := f.detail(*api, old)
		if detail.Place.Id != into.Id || detail.Stats.SpentMinorJpy != want || len(detail.Visits) != 1 || detail.Visits[0].Id != visit.Id {
			t.Errorf("합친 뒤의 상세: 장소 %s, 지출 %d, 원하는 값 %d", detail.Place.Id, detail.Stats.SpentMinorJpy, want)
		}
	}
	changes, _ := syncAll(f.alice, cursor)
	if !slices.ContainsFunc(changes, func(c gen.SyncChange) bool { return c.Entity == "place" && c.Id == old && c.Op == "delete" }) {
		t.Errorf("없어진 장소의 변경이 없습니다: %+v", changes)
	}
	f.alice.request("PATCH", "/api/v1/places/"+old, object{"merge_into": kept}, 200, nil) // 같은 요청을 다시 보내도 결과가 같다
	f.alice.request("PATCH", "/api/v1/places/"+kept, object{"merge_into": old}, 400, nil)
}

// 직접 적은 방문을 뺀 네 경로에서 기록 제외 구역 안의 신호를 저장하지 않는다.
func checkPrivateSignals(t *testing.T, f *placeFixture) {
	inside, outside := north(spot(5), 50), north(spot(5), 400)
	f.alice.request("POST", "/api/v1/private-zones", object{"id": newFixtureID(t), "label": "집", "geom": geom(spot(5)), "radius_m": 200}, 201, nil)
	home := f.catalog(t, "overture", "구역 안의 가게", "cafe", inside, "011-500-0001")
	shop := f.catalog(t, "overture", "구역 밖의 가게", "cafe", outside, "011-500-0002")
	near := func(api apiClient) int { return len(f.visits(api, "place="+home)) }

	// 1. 방문 한 건. 좌표가 구역 밖이어도 장소가 구역 안이면 저장하지 않는다.
	f.alice.request("POST", "/api/v1/visits", f.signal(t, "geofence", f.noon(5), object{"geom": geom(inside), "left_at": f.noon(5).Add(time.Hour)}), 400, nil)
	f.alice.request("POST", "/api/v1/visits", f.signal(t, "geofence", f.noon(5), object{"place_id": home, "geom": geom(outside)}), 400, nil)
	// 2. 묶음. 같은 중복 방지 키를 다시 보내면 늘지 않고, 지운 방문도 다시 생기지 않는다.
	batch := object{"visits": []object{
		f.signal(t, "timeline", f.noon(6), object{"geom": geom(inside), "dedup_key": "t-1", "confidence": .8, "place_name": "안"}),
		f.signal(t, "timeline", f.noon(6), object{"geom": geom(outside), "place_id": shop, "dedup_key": "t-2", "confidence": .8}),
	}}
	for i, want := range []gen.VisitBatchResult{{Created: 1, SkippedPrivate: 1}, {Duplicates: 1, SkippedPrivate: 1}, {Duplicates: 1, SkippedPrivate: 1}} {
		var got gen.VisitBatchResult
		f.alice.request("POST", "/api/v1/visits:batch", batch, 200, &got)
		if got != want {
			t.Errorf("%d번째 묶음 %+v, 원하는 값 %+v", i+1, got, want)
		}
		if i == 1 {
			f.alice.request("DELETE", "/api/v1/visits/"+f.visits(f.alice, "place="+shop)[0].Id.String(), nil, 204, nil)
		}
	}
	// 3. 위치. 구역 안의 점은 저장하지 않는다.
	point := func(at domain.Point, minute int) object {
		return object{"location": geom(at), "recorded_at": f.noon(5).Add(time.Duration(minute) * time.Minute), "source": "fused", "accuracy_m": 12.5}
	}
	for range 2 {
		f.alice.request("POST", "/api/v1/locations:batch", object{"points": []object{point(inside, 0), point(outside, 1), point(inside, 2)}}, 204, nil)
	}
	if n := f.count(t, "location_points WHERE user_sub='admin-1'"); n != 1 {
		t.Errorf("저장한 위치 %d건", n)
	}
	// 4. 사진 묶음
	for i := range 3 {
		f.photo(t, "admin-1", inside, f.noon(5).Add(time.Duration(10*i)*time.Minute))
	}
	f.cluster(t, "admin-1", f.noon(5))
	if near(f.alice) != 0 || near(f.bob) != 0 {
		t.Errorf("구역 안의 방문 %d건", near(f.alice))
	}
	// 직접 적은 방문은 저장한다. 구역은 만든 사람에게만 적용된다.
	f.saveVisit(f.alice, f.signal(t, "manual", f.noon(7), object{"place_id": home}))
	f.saveVisit(f.bob, f.signal(t, "geofence", f.noon(8), object{"place_id": home, "geom": geom(inside), "left_at": f.noon(8).Add(time.Hour)}))
	if near(f.alice) != 2 {
		t.Errorf("저장할 방문 2건 가운데 %d건", near(f.alice))
	}
}

func checkConcurrentSignals(t *testing.T, f *placeFixture) {
	id := f.catalog(t, "overture", "함께 간 가게", "cafe", spot(6), "")
	statuses := f.together(t, 8, func(api apiClient, i int) (int, []byte) {
		return api.send(t, "POST", "/api/v1/visits", f.signal(t, "geofence", f.noon(9).Add(time.Duration(i)*time.Minute), object{"geom": geom(north(spot(6), float64(i))),
			"place_id": id, "left_at": f.noon(9).Add(time.Hour)}), http.Header{})
	})
	found := f.visits(f.alice, "place="+id)
	if slices.ContainsFunc(statuses, func(status int) bool { return status != 201 }) || len(found) != 1 || len(found[0].Visitors) != 2 {
		t.Errorf("응답 %v, 방문 %+v", statuses, found)
	}
}

func checkPhotoVisits(t *testing.T, f *placeFixture) {
	shop := f.catalog(t, "overture", "사진을 찍은 가게", "cafe", spot(7), "")
	for i := range 3 {
		f.photo(t, "admin-1", north(spot(7), 10), f.noon(11).Add(time.Duration(10*i)*time.Minute))
	}
	f.cluster(t, "admin-1", f.noon(11))
	first := f.visits(f.bob, "place="+shop)
	if len(first) != 1 || first[0].Source != "photo" || first[0].MediaCount != 3 || value(first[0].AreaCode) != areaWest {
		t.Fatalf("사진의 방문 %+v", first)
	}
	f.cluster(t, "admin-1", f.noon(11))
	if again := f.visits(f.bob, "place="+shop); !reflect.DeepEqual(again, first) {
		t.Errorf("다시 실행한 뒤의 방문 %+v", again)
	}

	// 가까운 장소가 여러 곳이면 후보를 남기고 확인함에 보인다. 후보의 번호는 동기화에서도 읽을 수 있어야 한다.
	other := domain.Point{Lat: spot(7).Lat, Lng: 141.07}
	candidates := []string{f.catalog(t, "overture", "왼쪽 가게", "restaurant", other, ""), f.catalog(t, "osm", "오른쪽 가게", "restaurant", north(other, 15), "")}
	_, cursor := syncAll(f.bob, "")
	for i := range 3 {
		f.photo(t, "admin-1", north(other, 8), f.noon(12).Add(time.Duration(10*i)*time.Minute))
	}
	f.cluster(t, "admin-1", f.noon(12))
	day := f.noon(12).Format(time.DateOnly)
	found := f.visits(f.bob, "state=suggested&from="+day+"&to="+day)
	if len(found) != 1 || !found[0].PlaceId.IsNull() || len(found[0].Candidates) != 2 {
		t.Fatalf("후보가 있는 방문 %+v", found)
	}
	for _, candidate := range found[0].Candidates {
		if !slices.Contains(candidates, value(candidate.CatalogId).String()) {
			t.Errorf("후보 %+v", candidate)
		}
	}
	changes, _ := syncAll(f.bob, cursor)
	if !slices.ContainsFunc(changes, func(c gen.SyncChange) bool {
		return c.Entity == "visit" && c.Id == found[0].Id.String() && c.Op == "upsert"
	}) {
		t.Error("후보가 있는 방문이 동기화되지 않습니다")
	}
	var review gen.ReviewPage
	f.bob.request("GET", "/api/v1/review?kind=visit&limit=100", nil, 200, &review)
	if review.Counts["visit"] == 0 || !slices.ContainsFunc(review.Items, func(item gen.ReviewItem) bool { return item.Id == found[0].Id }) {
		t.Errorf("확인함의 방문 %+v", review)
	}
	var visit gen.Visit
	f.bob.request("PATCH", "/api/v1/visits/"+found[0].Id.String(), object{"version": found[0].Version, "place_id": candidates[0], "state": "confirmed"}, 200, &visit)
	if visit.State != "confirmed" || value(visit.PlaceId).String() != candidates[0] {
		t.Errorf("고른 장소 %+v", visit)
	}

	// 일정의 시각에 그 자리에 머문 기록
	trip := f.trip(f.noon(13).Format(time.DateOnly), f.noon(13).Format(time.DateOnly))
	at := domain.Point{Lat: spot(7).Lat, Lng: 141.03}
	card := f.card(f.alice, trip, "전망대", object{"geom": geom(at), "start_at": f.noon(13), "end_at": f.noon(13).Add(time.Hour)})
	points := []object{}
	for minute := 0; minute <= 30; minute += 5 {
		points = append(points, object{"location": geom(north(at, float64(minute))), "recorded_at": f.noon(13).Add(time.Duration(minute) * time.Minute), "source": "fused"})
	}
	f.bob.request("POST", "/api/v1/locations:batch", object{"points": points}, 204, nil)
	f.cluster(t, "admin-2", f.noon(13))
	stay := f.visits(f.alice, "trip="+trip.Trip.ID)
	if len(stay) != 1 || stay[0].Source != "card" || value(stay[0].CardId) != card.Id || !slices.Equal(stay[0].Visitors, []string{"admin-2"}) {
		t.Errorf("일정에 머문 방문 %+v", stay)
	}
}

// 영수증을 확정하면 방문이 생기고, 영수증이 상대에게 보이지 않게 되거나 없어지면 방문도 지운다.
func checkReceiptVisits(t *testing.T, f *placeFixture) {
	cash := f.account(f.alice, "영수증 현금", "cash", "JPY")
	for i, test := range []struct {
		name   string
		change func(receipt gen.ReceiptConfirmResult)
		again  func(receipt gen.ReceiptConfirmResult)
		kept   bool // 공용 거래가 가계부에 남는다
	}{
		{name: "영수증을 비공개로 전환", change: func(r gen.ReceiptConfirmResult) {
			f.alice.request("PATCH", "/api/v1/receipts/"+r.Receipt.Id.String(), object{"version": r.Receipt.Version, "visibility": "private"}, 200, nil)
		}},
		{name: "거래를 비공개로 전환", change: func(r gen.ReceiptConfirmResult) {
			patch(f.alice, f.transaction(f.alice, r.Transaction.Id), object{"visibility": "private"})
		}, again: func(r gen.ReceiptConfirmResult) {
			patch(f.alice, f.transaction(f.alice, r.Transaction.Id), object{"visibility": "shared"})
		}},
		{name: "영수증 거절", change: func(r gen.ReceiptConfirmResult) {
			current := f.receipt(f.alice, r.Receipt.Id.String())
			f.alice.request("POST", "/api/v1/receipts/"+r.Receipt.Id.String()+"/reject", object{"version": current.Version}, 200, nil)
		}},
		{name: "스캔 삭제", kept: true, change: func(r gen.ReceiptConfirmResult) {
			f.alice.request("DELETE", "/api/v1/receipt-scans/"+r.Receipt.ScanId.String(), nil, 204, nil)
		}},
	} {
		phone, total := fmt.Sprintf("011-700-000%d", i), int64(820+i)
		at := domain.Point{Lat: 43.02 + .01*float64(i), Lng: 141.15}
		shop := f.catalog(t, "overture", fmt.Sprintf("レシート食堂%d", i), "restaurant", at, phone)
		receipt := f.scanned(f.alice, 60+i, f.printedReceipt(fmt.Sprintf("レシート食堂%d", i), total, object{"tel": phone}))
		if n := len(f.visits(f.bob, "place="+shop)); n != 0 {
			t.Errorf("%s: 확정하기 전의 방문 %d건", test.name, n)
		}
		result := f.confirm(f.alice, receipt, object{"account_id": cash.Id})
		appears := func(want int) {
			t.Helper()
			eventually(t, func() bool {
				return len(f.visits(f.bob, "place="+shop)) == want && len(f.visits(f.alice, "place="+shop)) == want
			})
		}
		appears(1)
		visit := f.visits(f.bob, "place="+shop)[0]
		if visit.Source != "receipt" || value(visit.SpentMinorJpy) != total || f.detail(f.bob, shop).Stats.SpentMinorJpy != total {
			t.Errorf("%s: 영수증의 방문 %+v", test.name, visit)
		}
		if linked := f.transaction(f.bob, result.Transaction.Id); value(linked.PlaceId).String() != shop || value(linked.VisitId) != visit.Id {
			t.Errorf("%s: 거래에 적은 장소 %v, 방문 %v", test.name, linked.PlaceId, linked.VisitId)
		}
		_, cursor := syncAll(f.bob, "")
		test.change(result)
		appears(0)
		spent, rows := int64(0), 0
		if test.kept {
			spent, rows = total, 1
			if left := f.transaction(f.bob, result.Transaction.Id); value(left.PlaceId).String() != shop || !left.VisitId.IsNull() {
				t.Errorf("%s: 남은 거래의 장소 %v, 방문 %v", test.name, left.PlaceId, left.VisitId)
			}
		}
		if detail := f.detail(f.bob, shop); detail.Stats.SpentMinorJpy != spent || len(detail.Transactions) != rows || len(detail.Visits) != 0 {
			t.Errorf("%s: 상대가 보는 장소의 지출 %d, 거래 %d건", test.name, detail.Stats.SpentMinorJpy, len(detail.Transactions))
		}
		changes, _ := syncAll(f.bob, cursor)
		if !slices.ContainsFunc(changes, func(c gen.SyncChange) bool {
			return c.Entity == "visit" && c.Id == visit.Id.String() && c.Op == "delete"
		}) {
			t.Errorf("%s: 지운 방문의 변경이 없습니다", test.name)
		}
		if test.again != nil {
			test.again(result)
			appears(1)
		}
	}
	f.model.taken(t)
}

func (f *placeFixture) transaction(api apiClient, id gen.ID) gen.Transaction {
	api.t.Helper()
	var tx gen.Transaction
	api.request("GET", "/api/v1/ledger/transactions/"+id.String(), nil, 200, &tx)
	return tx
}

func checkCardCoordinates(t *testing.T, f *placeFixture) {
	trip := f.trip(f.today(), f.today())
	at := spot(8)
	onsen := f.catalog(t, "overture", "ゆのはな温泉", "onsen", at, "011-800-0001")
	stored := f.card(f.alice, trip, "온천", object{"place_name": "ゆのはな温泉", "phone": "011-800-0001", "country_code": "JP"})
	expired := f.card(f.alice, trip, "사라진 가게", object{"place_name": "きえた店", "geom": geom(at), "country_code": "JP"})
	recent := f.card(f.alice, trip, "새 가게", object{"place_name": "あたらしい店", "geom": geom(at), "country_code": "JP"})
	searched := f.card(f.alice, trip, "검색한 가게", object{"place_name": "けんさく亭", "country_code": "JP"})
	edited := f.card(f.alice, trip, "그사이에 고친 가게", object{"place_name": "へんこう亭", "country_code": "JP"})
	manual := f.card(f.alice, trip, "직접 찍은 곳", object{"geom": geom(at)})
	old := f.now.Add(-31 * 24 * time.Hour)
	f.exec(t, "UPDATE plan_cards SET coord_source='google',coord_fetched_at=$2 WHERE id=$1", expired.Id.String(), old)
	f.exec(t, "UPDATE plan_cards SET coord_source='google',coord_fetched_at=$2 WHERE id=$1", recent.Id.String(), f.now.Add(-28*24*time.Hour))
	near := north(at, 300)
	f.search.answer = func(query string) []domain.Place {
		switch {
		case strings.Contains(query, "けんさく亭"):
			return []domain.Place{{ID: "g-search", Name: "けんさく亭", Geom: &near}}
		case strings.Contains(query, "へんこう亭"):
			f.exec(t, "UPDATE plan_cards SET title='고침',version=version+1 WHERE id=$1", edited.Id.String())
			return []domain.Place{{ID: "g-edit", Name: "へんこう亭", Geom: &near}}
		}
		return nil
	}
	f.run(t, places.TripCoordinatesJob, "admin-1", object{})
	f.search.answer = nil

	type row struct {
		source, place *string
		located       bool
		fetched       *time.Time
		version       int
	}
	read := func(card gen.PlanCard) (r row) {
		must(t, f.db.QueryRow(f.alice.ctx, "SELECT coord_source,place_id::text,geom IS NOT NULL,coord_fetched_at,version FROM plan_cards WHERE id=$1", card.Id.String()).
			Scan(&r.source, &r.place, &r.located, &r.fetched, &r.version))
		return r
	}
	if r := read(stored); !r.located || *r.source != "overture" || *r.place != onsen || f.count(t, "places WHERE id=$1 AND in_use", onsen) != 1 {
		t.Errorf("저장한 장소로 찾은 카드 %+v", r)
	}
	if r := read(expired); r.located || r.source != nil || r.fetched == nil || !r.fetched.Equal(old.Truncate(time.Microsecond)) {
		t.Errorf("기한이 지난 카드 %+v", r)
	}
	if r := read(recent); !r.located || *r.source != "google" || r.version != int(recent.Version) {
		t.Errorf("기한이 남은 카드 %+v", r)
	}
	if r := read(searched); !r.located || *r.source != "google" || r.fetched == nil || time.Since(*r.fetched) > time.Hour {
		t.Errorf("Google에서 찾은 카드 %+v", r)
	}
	if r := read(edited); r.located || r.version != int(edited.Version)+1 {
		t.Errorf("그사이에 고친 카드 %+v", r)
	}
	if r := read(manual); !r.located || r.version != int(manual.Version) {
		t.Errorf("직접 찍은 카드 %+v", r)
	}
	var review gen.ReviewPage
	f.bob.request("GET", "/api/v1/review?kind=card_place&limit=100", nil, 200, &review)
	ids := make([]gen.ID, len(review.Items))
	for i, item := range review.Items {
		ids[i] = item.Id
	}
	if !slices.Contains(ids, expired.Id) || slices.Contains(ids, stored.Id) || slices.Contains(ids, edited.Id) || review.Counts["card_place"] != len(ids) {
		t.Errorf("확인함의 카드 %v, 건수 %d", ids, review.Counts["card_place"])
	}
	// 앱은 카드의 좌표 출처로 알림 구역을 만들지 정하므로 동기화에도 들어간다.
	changes, _ := syncAll(f.bob, "")
	index := slices.IndexFunc(changes, func(c gen.SyncChange) bool { return c.Id == searched.Id.String() })
	if index < 0 || (*changes[index].Data)["coord_source"] != "google" {
		t.Error("동기화한 카드에 좌표의 출처가 없습니다")
	}
}

func checkCardLegs(t *testing.T, f *placeFixture) {
	trip := f.trip(f.today(), f.today())
	var cards []gen.PlanCard
	for i, at := range []domain.Point{spot(1), north(spot(1), 800), north(spot(1), 9000)} {
		cards = append(cards, f.card(f.alice, trip, fmt.Sprint("일정 ", i), object{"geom": geom(at), "sort_order": 1000 * (i + 1)}))
	}
	f.card(f.alice, trip, "장소 없는 일정")
	queued := "outbox_jobs WHERE job_type='card.legs' AND trip_id=$1 AND status='queued'"
	if n := f.count(t, queued, trip.Trip.ID); n < 1 || n > 2 { // 1분 동안의 변경은 작업 하나가 된다
		t.Errorf("등록한 작업 %d건", n)
	}
	f.exec(t, "UPDATE outbox_jobs SET next_run_at=now() WHERE job_type='card.legs' AND trip_id=$1", trip.Trip.ID)
	legs := func(source string) int {
		return f.count(t, "card_legs l JOIN plan_cards c ON c.id=l.from_card_id WHERE c.trip_id=$1 AND l.source=$2", trip.Trip.ID, source)
	}
	eventually(t, func() bool { return legs("estimate") == 2 })
	if n := f.count(t, "card_legs WHERE from_card_id=$1 AND to_card_id=$2 AND mode='walk' AND distance_m BETWEEN 750 AND 850", cards[0].Id.String(), cards[1].Id.String()); n != 1 {
		t.Error("가까운 카드 사이는 걷기여야 합니다")
	}
	f.exec(t, "INSERT INTO card_legs (from_card_id,to_card_id,mode,minutes,source) VALUES ($1,$2,'transit',20,'user')", cards[1].Id.String(), cards[2].Id.String())
	f.alice.request("DELETE", "/api/v1/cards/"+cards[0].Id.String(), nil, 204, nil)
	id, err := domain.ParseID(trip.Trip.ID)
	must(t, err)
	f.run(t, places.CardLegsJob, "admin-1", places.LegsPayload{TripID: id})
	if legs("estimate") != 1 || legs("user") != 1 {
		t.Errorf("다시 계산한 이동 %d건, 직접 적은 이동 %d건", legs("estimate"), legs("user"))
	}
}

// sunny는 모든 지역이 맑은 예보이다.
type sunny struct{}

func (sunny) Daily(_ context.Context, areas []discover.AreaPoint) ([]discover.Weather, error) {
	var days []discover.Weather
	for _, area := range areas {
		for day := range 8 {
			code, rain, high, low := 1, 0, 20., 14.
			days = append(days, discover.Weather{AreaCode: area.Code, On: domain.Date(time.Now().In(homeLocation).AddDate(0, 0, day).Format(time.DateOnly)),
				Code: &code, RainProb: &rain, TempMax: &high, TempMin: &low})
		}
	}
	return days, nil
}

func (sunny) Hourly(context.Context, discover.AreaPoint) ([]discover.HourWeather, error) {
	return nil, nil
}

func checkRecommendations(t *testing.T, f *placeFixture) {
	ctx, store := f.alice.ctx, pgdiscover.Store{Source: f.store}
	east := func(n int) domain.Point { return domain.Point{Lat: 43.005 + .01*float64(n), Lng: 141.17} }
	view, park := f.catalog(t, "overture", "ひがし展望台", "viewpoint", east(1), ""), f.catalog(t, "overture", "ひがし公園", "park", east(2), "")
	station, twin := f.catalog(t, "road_station", "道の駅ひがし", "road_station", east(3), ""), f.catalog(t, "osm", "道の駅 ひがし", "road_station", north(east(3), 30), "")
	lost := f.catalog(t, "overture", "はなれ島", "viewpoint", domain.Point{Lat: 43.05, Lng: 145.05}, "")

	// 같은 휴게소가 두 출처에 있어도 국토교통성 목록의 행만 다녀오면 된다.
	stamped := func() *bool {
		areas, err := store.WeekendCandidates(ctx, []string{"road_station", "viewpoint"})
		must(t, err)
		for _, area := range areas {
			if slices.Contains(undecidedCodes, area.Code) {
				t.Errorf("소속이 정해지지 않은 지역 %s이 후보에 있습니다", area.Code)
			}
		}
		at := slices.IndexFunc(areas, func(a discover.AreaCandidate) bool { return a.Code == areaEast })
		if at < 0 {
			t.Fatal("후보에 지역이 없습니다")
		}
		return areas[at].Stamped
	}
	if got := stamped(); got == nil || *got {
		t.Error("들르지 않은 휴게소를 다녀온 것으로 봅니다")
	}
	f.saveVisit(f.alice, f.signal(t, "manual", f.noon(14), object{"place_id": station}))
	if got := stamped(); got == nil || !*got {
		t.Error("같은 휴게소의 OSM 행 때문에 다녀오지 않은 것으로 봅니다")
	}
	all, err := store.WeekendCandidates(ctx, nil)
	must(t, err)
	if len(all) != 3 {
		t.Errorf("모든 지역 %d곳, 원하는 값 3곳", len(all))
	}

	f.saveVisit(f.alice, f.signal(t, "manual", f.noon(14), object{"place_id": lost}))
	var visited gen.VisitedAreas
	f.bob.request("GET", "/api/v1/areas/visited?country=JP", nil, 200, &visited)
	if visited.Total != 2 || visited.Visited != 2 || visited.BoundariesUrl != "https://journey.seonology.com/areas/" ||
		slices.ContainsFunc(visited.Areas, func(a gen.VisitedArea) bool { return a.Name.Original == undecidedArea }) {
		t.Errorf("다녀온 지역 %+v", visited)
	}

	nearby := func(api apiClient) (ids []string) {
		var result gen.NearbyResult
		api.request("POST", "/api/v1/discover/nearby", object{"location": geom(east(1)), "mode": "car"}, 200, &result)
		for _, item := range slices.Concat(result.Revisit, result.Wished, result.New) {
			ids = append(ids, item.Place.Id.String())
		}
		return ids
	}
	f.bob.request("POST", "/api/v1/wishes", object{"id": newFixtureID(t), "place_id": park}, 201, nil)
	if got := nearby(f.alice); !slices.Contains(got, view) || !slices.Contains(got, park) {
		t.Errorf("지금 갈 만한 곳 %v", got)
	}
	f.alice.request("POST", "/api/v1/discover/recommendations/"+view+"/dismiss", nil, 204, nil)
	if slices.Contains(nearby(f.alice), view) || !slices.Contains(nearby(f.bob), view) {
		t.Error("추천에서 뺀 장소는 뺀 사람에게만 적용되어야 합니다")
	}

	fences := func(api apiClient) (ids []string) {
		var plan gen.GeofencePlan
		api.request("POST", "/api/v1/discover/geofences", object{"location": geom(east(1))}, 200, &plan)
		for _, item := range plan.Items {
			ids = append(ids, item.RefId.String())
		}
		return ids
	}
	today := time.Now().In(homeLocation).Format(time.DateOnly) // 알림 구역은 요청한 시각의 날짜를 쓴다
	trip := f.trip(today, today)
	google := f.card(f.alice, trip, "Google 좌표", object{"geom": geom(east(4)), "external_provider": "google_places", "external_place_id": "g-card"})
	own := f.card(f.alice, trip, "직접 찍은 좌표", object{"geom": geom(east(5))})
	if got := fences(f.alice); !slices.Contains(got, park) || !slices.Contains(got, twin) || !slices.Contains(got, own.Id.String()) || slices.Contains(got, google.Id.String()) {
		t.Errorf("알림 구역 %v", got)
	}
	f.alice.request("POST", "/api/v1/private-zones", object{"id": newFixtureID(t), "label": "회사", "geom": geom(east(2))}, 201, nil)
	if slices.Contains(fences(f.alice), park) || !slices.Contains(fences(f.bob), park) {
		t.Error("기록 제외 구역의 장소는 만든 사람의 알림에서만 빠져야 합니다")
	}
	f.bob.request("GET", "/api/v1/discover/revisit?limit=1", nil, 200, new(gen.RevisitPage))

	// 추천을 계산하기 전에는 비어 있고, 작업이 끝나면 두 사람에게 같은 지역이 보인다.
	weekend := func(api apiClient, nights int) (plan gen.WeekendPlan) {
		api.request("GET", fmt.Sprintf("/api/v1/discover/weekend?nights=%d", nights), nil, 200, &plan)
		return plan
	}
	if plan := weekend(f.alice, 0); len(plan.Areas) != 0 {
		t.Errorf("계산하기 전의 주말 추천 %+v", plan.Areas)
	}
	f.exec(t, "UPDATE household_settings SET home_geom=ST_SetSRID(ST_MakePoint(141.05,43.05),4326)::geography WHERE id=1")
	f.run(t, discover.WeatherJob, "admin-1", object{})
	if n := f.count(t, "area_weather"); n == 0 || f.count(t, "area_weather WHERE area_code=ANY($1)", undecidedCodes) != 0 {
		t.Errorf("저장한 날씨 %d건", n)
	}
	for range 2 {
		f.run(t, discover.WeekendJob, "admin-1", object{"scheduled_at": time.Now()})
	}
	for _, api := range []apiClient{f.alice, f.bob} {
		plan := weekend(api, 0)
		if !slices.ContainsFunc(plan.Areas, func(a gen.AreaRecommendation) bool { return a.AreaCode == areaEast && len(a.Places) > 0 }) {
			t.Errorf("주말 추천 %+v", plan)
		}
		weekend(api, 1)
	}
}
