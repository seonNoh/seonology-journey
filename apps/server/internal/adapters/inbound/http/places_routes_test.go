package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const placeTestID = "01941f29-7c00-7000-8000-000000000001"

// fakePlaces는 받은 입력을 기록하고, 읽을 때마다 다른 사진 주소를 준다.
type fakePlaces struct {
	calls  []string
	inputs []any
	signed int
	err    error
}

func (f *fakePlaces) call(name, userSub string, input any) error {
	f.calls, f.inputs = append(f.calls, name+" "+userSub), append(f.inputs, input)
	return f.err
}

func (f *fakePlaces) place() places.SavedPlace {
	f.signed++
	id, _ := domain.ParseID(placeTestID)
	cover, key := fmt.Sprintf("https://storage.invalid/a?X-Amz-Signature=%d", f.signed), "media/SECRET"
	return places.SavedPlace{ID: id, Source: places.SourceOverture, Name: places.Name{Original: "가게"}, CoverURL: &cover, CoverKey: &key, Version: 3}
}

func (f *fakePlaces) visit() places.Visit {
	key := "SECRET-KEY"
	return places.Visit{PlaceName: "가게", VisitedOn: "2027-01-01", DedupKey: &key, Ratings: []places.Rating{{UserSub: "sub-a"}}}
}

func (f *fakePlaces) PlacesByID(_ context.Context, _ string, ids []domain.ID) (map[domain.ID]places.SavedPlace, error) {
	return map[domain.ID]places.SavedPlace{ids[0]: f.place()}, nil
}
func (f *fakePlaces) ListPlaces(_ context.Context, userSub string, query places.PlaceQuery) (ports.Page[places.SavedPlace], error) {
	return ports.Page[places.SavedPlace]{Items: []places.SavedPlace{f.place()}}, f.call("ListPlaces", userSub, query)
}
func (f *fakePlaces) CreatePlace(_ context.Context, userSub string, in places.PlaceInput) (places.SavedPlace, error) {
	return f.place(), f.call("CreatePlace", userSub, in)
}
func (f *fakePlaces) GetPlace(_ context.Context, userSub string, id domain.ID) (places.Detail, error) {
	return places.Detail{Place: f.place()}, f.call("GetPlace", userSub, id)
}
func (f *fakePlaces) PatchPlace(_ context.Context, userSub string, _ domain.ID, in places.PlacePatch) (places.SavedPlace, error) {
	return f.place(), f.call("PatchPlace", userSub, in)
}
func (f *fakePlaces) ResolvePlaces(_ context.Context, userSub string, in places.ResolveInput) ([]places.Candidate, error) {
	return []places.Candidate{{Name: places.Name{Original: "가게"}, Confidence: .5}}, f.call("ResolvePlaces", userSub, in)
}
func (f *fakePlaces) ListVisits(_ context.Context, userSub string, query places.VisitQuery) (ports.Page[places.Visit], error) {
	return ports.Page[places.Visit]{Items: []places.Visit{f.visit()}}, f.call("ListVisits", userSub, query)
}
func (f *fakePlaces) CreateVisit(_ context.Context, userSub string, in places.VisitInput) (places.Visit, error) {
	return f.visit(), f.call("CreateVisit", userSub, in)
}
func (f *fakePlaces) PatchVisit(_ context.Context, userSub string, _ domain.ID, in places.VisitPatch) (places.Visit, error) {
	return f.visit(), f.call("PatchVisit", userSub, in)
}
func (f *fakePlaces) DeleteVisit(_ context.Context, userSub string, id domain.ID) error {
	return f.call("DeleteVisit", userSub, id)
}
func (f *fakePlaces) RateVisit(_ context.Context, userSub string, _ domain.ID, rating places.Rating) (places.Visit, error) {
	return f.visit(), f.call("RateVisit", userSub, rating)
}
func (f *fakePlaces) AddDish(_ context.Context, userSub string, _ domain.ID, in places.DishInput) (places.Dish, error) {
	return places.Dish{Name: in.Name}, f.call("AddDish", userSub, in)
}
func (f *fakePlaces) PatchDish(_ context.Context, userSub string, _ domain.ID, in places.DishPatch) (places.Dish, error) {
	return places.Dish{}, f.call("PatchDish", userSub, in)
}
func (f *fakePlaces) DeleteDish(_ context.Context, userSub string, id domain.ID) error {
	return f.call("DeleteDish", userSub, id)
}
func (f *fakePlaces) ListWishes(_ context.Context, userSub string, query places.WishQuery) (ports.Page[places.Wish], error) {
	return ports.Page[places.Wish]{Items: []places.Wish{{}}}, f.call("ListWishes", userSub, query)
}
func (f *fakePlaces) CreateWish(_ context.Context, userSub string, in places.WishInput) (places.Wish, error) {
	return places.Wish{}, f.call("CreateWish", userSub, in)
}
func (f *fakePlaces) PatchWish(_ context.Context, userSub string, _ domain.ID, in places.WishPatch) (places.Wish, error) {
	return places.Wish{}, f.call("PatchWish", userSub, in)
}
func (f *fakePlaces) DeleteWish(_ context.Context, userSub string, id domain.ID) error {
	return f.call("DeleteWish", userSub, id)
}
func (f *fakePlaces) ListZones(_ context.Context, userSub string) ([]places.Zone, error) {
	return []places.Zone{{Label: "집"}}, f.call("ListZones", userSub, nil)
}
func (f *fakePlaces) CreateZone(_ context.Context, userSub string, in places.ZoneInput) (places.Zone, error) {
	return places.Zone{Label: in.Label}, f.call("CreateZone", userSub, in)
}
func (f *fakePlaces) DeleteZone(_ context.Context, userSub string, id domain.ID) error {
	return f.call("DeleteZone", userSub, id)
}

type placeRouteCase struct {
	name string
	call func(context.Context, *API, *fakePlaces) (any, error)
}

func placeBody[T any](t *testing.T, raw string) *T {
	t.Helper()
	var body T
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		t.Fatal(err)
	}
	return &body
}

// placeRead와 placeSave는 응답 형식이 서로 다른 함수를 한 표에 넣는다.
func placeRead[Q, R any](name string, handle func(context.Context, places.UseCases, Q) (R, error), req Q) placeRouteCase {
	return placeRouteCase{name, func(ctx context.Context, _ *API, fake *fakePlaces) (any, error) { return handle(ctx, fake, req) }}
}

func placeSave[Q, R any](name string, handle func(context.Context, *API, places.UseCases, Q) (R, error), req Q) placeRouteCase {
	return placeRouteCase{name, func(ctx context.Context, a *API, fake *fakePlaces) (any, error) { return handle(ctx, a, fake, req) }}
}

func placeReads(t *testing.T) []placeRouteCase {
	return []placeRouteCase{
		placeRead("ListPlaces", HandleListPlaces, gen.ListPlacesRequestObject{}),
		placeRead("GetPlace", HandleGetPlace, gen.GetPlaceRequestObject{}),
		placeRead("ResolvePlaces", HandleResolvePlaces, gen.ResolvePlacesRequestObject{Body: placeBody[gen.ResolvePlacesJSONRequestBody](t, `{"text":"가게","near":{"lat":1.5,"lng":2.5}}`)}),
		placeRead("ListVisits", HandleListVisits, gen.ListVisitsRequestObject{}),
		placeRead("ListWishes", HandleListWishes, gen.ListWishesRequestObject{}),
		placeRead("ListZones", HandleListPrivateZones, gen.ListPrivateZonesRequestObject{}),
	}
}

func placeSaves(t *testing.T) []placeRouteCase {
	id := `"id":"` + placeTestID + `"`
	return []placeRouteCase{
		placeSave("CreatePlace", HandleCreatePlace, gen.CreatePlaceRequestObject{Body: placeBody[gen.CreatePlaceJSONRequestBody](t, `{`+id+`,"name":"가게","category":"cafe","country_code":"JP","geom":{"lat":1.5,"lng":2.5}}`)}),
		placeSave("PatchPlace", HandlePatchPlace, gen.PatchPlaceRequestObject{Body: placeBody[gen.PatchPlaceJSONRequestBody](t, `{"profile_version":2,"memo":null,"alias":"별칭"}`)}),
		placeSave("CreateVisit", HandleCreateVisit, gen.CreateVisitRequestObject{Body: placeBody[gen.CreateVisitJSONRequestBody](t, `{`+id+`,"source":"manual","arrived_at":"2027-01-01T03:00:00Z","timezone":"Asia/Tokyo"}`)}),
		placeSave("PatchVisit", HandlePatchVisit, gen.PatchVisitRequestObject{Body: placeBody[gen.PatchVisitJSONRequestBody](t, `{"version":2,"place_id":null}`)}),
		placeSave("DeleteVisit", HandleDeleteVisit, gen.DeleteVisitRequestObject{}),
		placeSave("RateVisit", HandleRateVisit, gen.RateVisitRequestObject{Body: placeBody[gen.RateVisitJSONRequestBody](t, `{"stars":5,"again":-1}`)}),
		placeSave("AddDish", HandleAddVisitDish, gen.AddVisitDishRequestObject{Body: placeBody[gen.AddVisitDishJSONRequestBody](t, `{`+id+`,"name":"라멘","price":{"minor":900,"currency":"JPY"}}`)}),
		placeSave("PatchDish", HandlePatchVisitDish, gen.PatchVisitDishRequestObject{Body: placeBody[gen.PatchVisitDishJSONRequestBody](t, `{"version":2,"verdict":-1}`)}),
		placeSave("DeleteDish", HandleDeleteVisitDish, gen.DeleteVisitDishRequestObject{}),
		placeSave("CreateWish", HandleCreateWish, gen.CreateWishRequestObject{Body: placeBody[gen.CreateWishJSONRequestBody](t, `{`+id+`,"place_id":"`+placeTestID+`"}`)}),
		placeSave("PatchWish", HandlePatchWish, gen.PatchWishRequestObject{Body: placeBody[gen.PatchWishJSONRequestBody](t, `{"version":2,"liked":false}`)}),
		placeSave("DeleteWish", HandleDeleteWish, gen.DeleteWishRequestObject{}),
		placeSave("CreateZone", HandleCreatePrivateZone, gen.CreatePrivateZoneRequestObject{Body: placeBody[gen.CreatePrivateZoneJSONRequestBody](t, `{`+id+`,"label":"집","geom":{"lat":1.5,"lng":2.5}}`)}),
		placeSave("DeleteZone", HandleDeletePrivateZone, gen.DeletePrivateZoneRequestObject{}),
	}
}

func placeContext(t *testing.T) (context.Context, *API, *savedKeys) {
	keys := &savedKeys{rows: map[domain.ID]kit.StoredResponse{}}
	key, _ := domain.ParseID(receiptTestKey)
	ctx := context.WithValue(t.Context(), userKey{}, domain.User{Sub: "sub-a"})
	ctx = context.WithValue(ctx, saveKey{}, kit.Request{Key: &key, Method: "POST", Path: "/places", Hash: []byte("h")})
	return ctx, &API{Service: &application.Service{Repositories: application.Repositories{Kit: kit.Kit{Tx: keys, Idempotency: keys}}}}, keys
}

func TestPlaceRoutes(t *testing.T) {
	reads, saves := placeReads(t), placeSaves(t)
	if len(reads)+len(saves) != 20 {
		t.Fatalf("요청 %d개", len(reads)+len(saves))
	}
	for i, test := range append(reads, saves...) {
		t.Run(test.name, func(t *testing.T) {
			ctx, api, keys := placeContext(t)
			fake := &fakePlaces{}
			var bodies []string
			for range 2 {
				response, err := test.call(ctx, api, fake)
				if err != nil {
					t.Fatal(err)
				}
				raw, err := json.Marshal(response)
				if err != nil || strings.Contains(string(raw), "SECRET") || strings.Contains(string(raw), `:null,"next_cursor"`) {
					t.Fatalf("%s %v", raw, err)
				}
				bodies = append(bodies, string(raw))
			}
			if fake.calls[0] != test.name+" sub-a" {
				t.Fatal(fake.calls)
			}
			// 저장 요청만 같은 키로 다시 와도 한 번 처리한다.
			if save := i >= len(reads); save != (len(fake.calls) == 1) || save != (len(keys.rows) == 1) {
				t.Errorf("부른 횟수 %d, 저장한 키 %d", len(fake.calls), len(keys.rows))
			}
			for _, row := range keys.rows {
				if strings.Contains(string(row.Body), "X-Amz-") {
					t.Errorf("만료되는 주소를 저장함: %s", row.Body)
				}
			}
			if test.name == "CreatePlace" || test.name == "PatchPlace" {
				if bodies[0] == bodies[1] || !strings.Contains(bodies[1], "X-Amz-Signature") {
					t.Errorf("주소를 새로 발급하지 않음: %v", bodies)
				}
			}

			ctx, api, keys = placeContext(t)
			if _, err := test.call(ctx, api, &fakePlaces{err: domain.ErrNotFound}); !errors.Is(err, domain.ErrNotFound) || len(keys.rows) != 0 {
				t.Errorf("오류 %v, 저장한 키 %d", err, len(keys.rows))
			}
		})
	}
}

func TestPlaceRouteInputs(t *testing.T) {
	inputs := map[string]any{}
	for _, test := range append(placeReads(t), placeSaves(t)...) {
		ctx, api, _ := placeContext(t)
		fake := &fakePlaces{}
		if _, err := test.call(ctx, api, fake); err != nil {
			t.Fatal(err)
		}
		inputs[test.name] = fake.inputs[0]
	}
	patch := inputs["PatchPlace"].(places.PlacePatch)
	if *patch.ProfileVersion != 2 || !patch.Memo.Set || patch.Memo.Value != nil || *patch.Alias.Value != "별칭" || patch.Cuisine.Set || patch.Tags != nil {
		t.Errorf("%+v", patch)
	}
	if visit := inputs["PatchVisit"].(places.VisitPatch); visit.Version != 2 || !visit.PlaceID.Set || visit.PlaceID.Value != nil || visit.Note.Set {
		t.Errorf("%+v", visit)
	}
	if rating := inputs["RateVisit"].(places.Rating); *rating.Stars != 5 || *rating.Again != -1 || rating.Comment != nil {
		t.Errorf("%+v", rating)
	}
	if dish := inputs["AddDish"].(places.DishInput); dish.Price.Minor != 900 || dish.Price.Currency != "JPY" {
		t.Errorf("%+v", dish)
	}
	if dish := inputs["PatchDish"].(places.DishPatch); *dish.Verdict.Value != -1 || dish.Comment.Set {
		t.Errorf("%+v", dish)
	}
	if wish := inputs["PatchWish"].(places.WishPatch); *wish.Liked || wish.Archived != nil {
		t.Errorf("%+v", wish)
	}
	if zone := inputs["CreateZone"].(places.ZoneInput); zone.RadiusM != nil || zone.Geom != (domain.Point{Lat: 1.5, Lng: 2.5}) {
		t.Errorf("%+v", zone)
	}
	if resolve := inputs["ResolvePlaces"].(places.ResolveInput); *resolve.Text != "가게" || resolve.URL != nil || *resolve.Near != (domain.Point{Lat: 1.5, Lng: 2.5}) {
		t.Errorf("%+v", resolve)
	}
}

// 이름, 분류, 위치에는 충돌을 확인할 버전이 없다.
func TestPlaceRoutesRejectInput(t *testing.T) {
	ctx, api, _ := placeContext(t)
	fake := &fakePlaces{}
	for _, raw := range []string{`{"name":"새 이름"}`, `{"category":"cafe"}`, `{"geom":{"lat":1.5,"lng":2.5}}`} {
		if _, err := HandlePatchPlace(ctx, api, fake, gen.PatchPlaceRequestObject{Body: placeBody[gen.PatchPlaceJSONRequestBody](t, raw)}); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v", raw, err)
		}
	}
	lat := 1.5
	if _, err := HandleListPlaces(ctx, fake, gen.ListPlacesRequestObject{Params: gen.ListPlacesParams{Lat: &lat}}); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("경도가 없음: %v", err)
	}
	if len(fake.calls) != 0 {
		t.Error(fake.calls)
	}
}

func TestPlaceDetailOmitsProviders(t *testing.T) {
	raw, err := json.Marshal(placeDetailModel(places.Detail{}))
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"google":`, `"hotpepper":`} {
		if strings.Contains(string(raw), key) {
			t.Errorf("받지 못한 %s 구역을 보냄", key)
		}
	}
	open, closed := true, false
	rating, maps := 4.5, "https://maps.invalid/"
	google := googleDetailModel(ports.GooglePlace{Rating: &rating, MapsURL: &maps, RegularHours: &ports.GoogleHours{OpenNow: &open, WeekdayDescriptions: []string{"평소"}},
		CurrentHours: &ports.GoogleHours{OpenNow: &closed, WeekdayDescriptions: []string{"이번 주"}}})
	if google.OpenNow.MustGet() || google.OpeningHours[0] != "이번 주" || google.GoogleMapsUri != maps || google.Rating.MustGet() != 4.5 {
		t.Errorf("%+v", google)
	}
}
