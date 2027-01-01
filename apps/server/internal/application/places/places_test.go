package places

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/place"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const placesMe, placesPartner = "sub-a", "sub-b"

// placesFake는 장소 기능의 저장소를 메모리에 둔다. 실패한 트랜잭션은 되돌린다.
type placesFake struct {
	PlaceRepo
	VisitRepo
	WishRepo
	ZoneRepo

	inTx     bool
	calls    []string
	places   map[domain.ID]SavedPlace
	merged   map[domain.ID]domain.ID
	profiles map[domain.ID]Profile
	visits   map[domain.ID]Visit
	dishes   map[domain.ID]Dish
	wishes   map[domain.ID]Wish
	zones    []Zone
	catalog  []CatalogPlace
	lookups  []place.Lookup
	area     *Area
	named    []Area
	history  History
	query    PlaceQuery
	recorded func(Signal) (Recorded, error)
	txQuery  ledger.TransactionQuery
}

func newPlacesFake() *placesFake {
	return &placesFake{places: map[domain.ID]SavedPlace{}, merged: map[domain.ID]domain.ID{}, profiles: map[domain.ID]Profile{},
		visits: map[domain.ID]Visit{}, dishes: map[domain.ID]Dish{}, wishes: map[domain.ID]Wish{}}
}

func (f *placesFake) WithinTx(ctx context.Context, run func(context.Context) error) error {
	before := f.inTx
	f.inTx = true
	err := run(ctx)
	f.inTx = before
	return err
}

func (f *placesFake) call(name string) { f.calls = append(f.calls, name) }

// save는 저장이 트랜잭션 안에서 일어나는지 확인한다.
func (f *placesFake) save(name string) error {
	f.call(name)
	if !f.inTx {
		return errors.New(name + ": 트랜잭션 밖에서 저장")
	}
	return nil
}

func (f *placesFake) Places(_ context.Context, _ string, query PlaceQuery) (ports.Page[SavedPlace], error) {
	f.query = query
	var page ports.Page[SavedPlace]
	for _, value := range f.places {
		page.Items = append(page.Items, value)
	}
	return page, nil
}

func (f *placesFake) PlacesByID(_ context.Context, _ string, ids []domain.ID) (map[domain.ID]SavedPlace, error) {
	found := map[domain.ID]SavedPlace{}
	for _, id := range ids {
		if value, ok := f.places[id]; ok {
			found[id] = value
		}
	}
	return found, nil
}

func (f *placesFake) Place(_ context.Context, _ string, id domain.ID) (SavedPlace, error) {
	if into, ok := f.merged[id]; ok {
		id = into
	}
	value, ok := f.places[id]
	if !ok {
		return value, domain.ErrNotFound
	}
	if profile, ok := f.profiles[id]; ok {
		value.Memo, value.Tags, value.ProfileVersion = profile.Memo, profile.Tags, &profile.Version
	}
	return value, nil
}

func (f *placesFake) History(context.Context, string, domain.ID, domain.Date) (History, error) {
	return f.history, nil
}

func (f *placesFake) InsertPlace(_ context.Context, _ string, in PlaceInput, code *string) (SavedPlace, error) {
	value := SavedPlace{ID: in.ID, Source: SourceUser, Name: Name{Original: in.Name}, Category: in.Category, Geom: in.Geom, AreaCode: code, GooglePlaceID: in.GooglePlaceID, Version: 1}
	f.places[in.ID] = value
	return value, f.save("insert")
}

func (f *placesFake) StartUsing(ctx context.Context, sub string, id domain.ID, google *string) (SavedPlace, error) {
	value, err := f.Place(ctx, sub, id)
	if err != nil {
		return value, err
	}
	if value.GooglePlaceID == nil {
		value.GooglePlaceID = google
	}
	f.places[value.ID] = value
	return value, f.save("use")
}

func (f *placesFake) LockProfile(_ context.Context, _ string, id domain.ID) (Profile, error) {
	if profile, ok := f.profiles[id]; ok {
		return profile, nil
	}
	return Profile{PlaceID: id}, nil
}

func (f *placesFake) SaveProfile(_ context.Context, _ string, profile Profile, expected int) (Profile, error) {
	profile.Version = expected + 1
	f.profiles[profile.PlaceID] = profile
	return profile, f.save("profile")
}

func (f *placesFake) MergePlace(_ context.Context, _ string, from, into domain.ID) error {
	f.merged[from] = into
	delete(f.places, from)
	return f.save("merge")
}

func (f *placesFake) Catalog(_ context.Context, _ string, lookup place.Lookup) ([]CatalogPlace, error) {
	f.lookups = append(f.lookups, lookup)
	return f.catalog, nil
}

func (f *placesFake) AreaAt(context.Context, domain.Point) (*Area, error) {
	f.call("area_at")
	return f.area, nil
}

func (f *placesFake) AreasNamed(context.Context, string, *domain.CountryCode) ([]Area, error) {
	return f.named, nil
}

func (f *placesFake) LockVisit(_ context.Context, _ string, id domain.ID) (Visit, error) {
	value, ok := f.visits[id]
	if !ok {
		return value, domain.ErrNotFound
	}
	return value, nil
}

func (f *placesFake) SaveVisit(_ context.Context, _ string, visit Visit, expected int) (Visit, error) {
	visit.Version = expected + 1
	f.visits[visit.ID] = visit
	return visit, f.save("visit")
}

func (f *placesFake) SaveRating(_ context.Context, sub string, id domain.ID, rating Rating) (Visit, error) {
	visit := f.visits[id]
	rating.UserSub = sub
	visit.Ratings = append(slices.DeleteFunc(slices.Clone(visit.Ratings), func(r Rating) bool { return r.UserSub == sub }), rating)
	visit.Version++
	f.visits[id] = visit
	return visit, f.save("rating")
}

func (f *placesFake) LockDish(_ context.Context, _ string, id domain.ID) (Dish, error) {
	value, ok := f.dishes[id]
	if !ok {
		return value, domain.ErrNotFound
	}
	return value, nil
}

func (f *placesFake) SaveDish(_ context.Context, _ string, dish Dish, expected int) (Dish, error) {
	dish.Version = expected + 1
	f.dishes[dish.ID] = dish
	return dish, f.save("dish")
}

func (f *placesFake) LockWish(_ context.Context, _ string, id domain.ID) (Wish, error) {
	value, ok := f.wishes[id]
	if !ok {
		return value, domain.ErrNotFound
	}
	return value, nil
}

func (f *placesFake) LockActiveWish(_ context.Context, _ string, id domain.ID) (Wish, error) {
	for _, wish := range f.wishes {
		if wish.PlaceID == id && wish.ArchivedAt == nil {
			return wish, nil
		}
	}
	return Wish{}, domain.ErrNotFound
}

func (f *placesFake) SaveWish(_ context.Context, _ string, wish Wish, expected int) (Wish, error) {
	wish.Version = expected + 1
	f.wishes[wish.ID] = wish
	return wish, f.save("wish")
}

func (f *placesFake) InsertZone(_ context.Context, sub string, in ZoneInput) (Zone, error) {
	zone := Zone{ID: in.ID, UserSub: sub, Label: in.Label, Geom: in.Geom, RadiusM: *in.RadiusM, Version: 1}
	f.zones = append(f.zones, zone)
	return zone, nil
}

func (f *placesFake) RecordVisit(_ context.Context, _ string, signal Signal) (Recorded, error) {
	return f.recorded(signal)
}

func (f *placesFake) ListTransactions(_ context.Context, sub string, query ledger.TransactionQuery) (ledger.TransactionPage, error) {
	f.txQuery = query
	return ledger.TransactionPage{Items: []ledger.Transaction{{CreatedBy: sub}}}, nil
}

type placesSigner struct{ err error }

func (s placesSigner) PresignDownload(_ context.Context, key string, _ time.Duration) (ports.SignedURL, error) {
	return ports.SignedURL{URL: "signed:" + key}, s.err
}

type placesGoogle struct {
	err      error
	photoErr error
	wait     bool
}

func (g placesGoogle) GetDetails(ctx context.Context, id, _ string) (ports.GooglePlace, error) {
	if g.wait {
		<-ctx.Done()
		return ports.GooglePlace{}, ctx.Err()
	}
	return ports.GooglePlace{ID: id, Photos: []ports.GooglePhoto{{Name: "a"}, {Name: "b"}}}, g.err
}

func (g placesGoogle) GetPhotos(_ context.Context, photos []ports.GooglePhoto, _ int) ([]ports.GooglePhoto, error) {
	return photos[:1], g.photoErr
}

type placesPepper struct {
	shop  *HotPepperShop
	err   error
	calls *int
}

func (p placesPepper) FindShop(context.Context, HotPepperQuery) (*HotPepperShop, error) {
	*p.calls++
	return p.shop, p.err
}

var placesNow = time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)

func placesService(t *testing.T, fake *placesFake, change func(*ServiceDeps)) *Service {
	t.Helper()
	deps := ServiceDeps{Tx: fake, Places: fake, Visits: fake, Wishes: fake, Zones: fake, Recorder: fake, Transactions: fake,
		Storage: placesSigner{}, Log: slog.New(slog.DiscardHandler), Now: func() time.Time { return placesNow }}
	if change != nil {
		change(&deps)
	}
	service, err := NewService(deps)
	if err != nil {
		t.Fatal(err)
	}
	return service
}

func placesTestID() domain.ID { return domain.ID(uuid.Must(uuid.NewV7())) }

func placesPtr[T any](value T) *T { return &value }

func placesSet[T any](value T) ports.PatchField[T] {
	return ports.PatchField[T]{Set: true, Value: &value}
}

var placesSapporo = domain.Point{Lat: 43.06, Lng: 141.35}

func placesNewInput() PlaceInput {
	return PlaceInput{ID: placesTestID(), Name: " 가게 ", Category: place.Cafe, Geom: placesSapporo, CountryCode: domain.CountryJP}
}

func TestPlacesCreate(t *testing.T) {
	fake := newPlacesFake()
	fake.area = &Area{Code: "01101"}
	service := placesService(t, fake, nil)
	in := placesNewInput()
	in.Memo, in.Tags, in.GooglePlaceID = placesPtr("메모"), []string{"비", "비"}, placesPtr("google-1")
	saved, err := service.CreatePlace(t.Context(), placesMe, in)
	if err != nil || saved.Name.Original != "가게" || *saved.AreaCode != "01101" || *saved.Memo != "메모" || !slices.Equal(saved.Tags, []string{"비"}) || *saved.ProfileVersion != 1 {
		t.Fatalf("%+v %v", saved, err)
	}

	// 같은 Google 번호의 장소가 있으면 새로 만들지 않고 이미 적은 메모도 지우지 않는다.
	fake.catalog, fake.calls = []CatalogPlace{{ID: in.ID, GooglePlaceID: in.GooglePlaceID}}, nil
	again := placesNewInput()
	again.GooglePlaceID, again.Memo, again.Tags = in.GooglePlaceID, placesPtr("다른 메모"), []string{"새 태그"}
	saved, err = service.CreatePlace(t.Context(), placesPartner, again)
	if err != nil || saved.ID != in.ID || *saved.Memo != "메모" || !slices.Equal(saved.Tags, []string{"비", "새 태그"}) || slices.Contains(fake.calls, "insert") {
		t.Fatalf("%+v %v %v", saved, err, fake.calls)
	}

	catalog := placesNewInput()
	catalog.CatalogID = placesPtr(placesTestID())
	if _, err := service.CreatePlace(t.Context(), placesMe, catalog); !errors.Is(err, domain.ErrValidation) {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*PlaceInput){
		"이름": func(in *PlaceInput) { in.Name = " " }, "분류": func(in *PlaceInput) { in.Category = "pub" },
		"좌표": func(in *PlaceInput) { in.Geom = domain.Point{} }, "범위": func(in *PlaceInput) { in.Geom.Lat = 91 },
		"국가": func(in *PlaceInput) { in.CountryCode = "US" }, "번호": func(in *PlaceInput) { in.ID = domain.ID{} },
		"웹사이트": func(in *PlaceInput) { in.Website = placesPtr("javascript:alert(1)") }, "태그": func(in *PlaceInput) { in.Tags = []string{""} },
	} {
		in := placesNewInput()
		change(&in)
		if _, err := service.CreatePlace(t.Context(), placesMe, in); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestPlacesListQuery(t *testing.T) {
	fake := newPlacesFake()
	fake.places[placesTestID()] = SavedPlace{CoverKey: placesPtr("cover")}
	service := placesService(t, fake, nil)
	page, err := service.ListPlaces(t.Context(), placesMe, PlaceQuery{Q: " 라멘 "})
	if err != nil || fake.query.Status != StatusAll || fake.query.Sort != SortRecent || fake.query.Q != "라멘" || *page.Items[0].CoverURL != "signed:cover" {
		t.Fatalf("%+v %+v %v", fake.query, page, err)
	}
	for name, query := range map[string]PlaceQuery{
		"거리순에 위치 없음": {Sort: SortDistance}, "모르는 정렬": {Sort: "x"}, "모르는 상태": {Status: "x"},
		"모르는 분류": {Category: placesPtr("x")}, "위치": {Near: &domain.Point{Lat: 100}},
	} {
		if _, err := service.ListPlaces(t.Context(), placesMe, query); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// 사진 주소를 만들지 못해도 목록은 반환한다.
	broken := placesService(t, fake, func(deps *ServiceDeps) { deps.Storage = placesSigner{err: errors.New("down")} })
	if page, err := broken.ListPlaces(t.Context(), placesMe, PlaceQuery{}); err != nil || page.Items[0].CoverURL != nil {
		t.Fatalf("%+v %v", page, err)
	}
	if found, err := service.PlacesByID(t.Context(), placesMe, []domain.ID{placesTestID()}); err != nil || len(found) != 0 {
		t.Fatalf("%v %v", found, err)
	}
}

func TestPlacesDetailSections(t *testing.T) {
	id, google := placesTestID(), "google-1"
	shop := &HotPepperShop{URL: "https://example.invalid"}
	for name, test := range map[string]struct {
		country domain.CountryCode
		google  GoogleDetails
		pepper  error
		// 기대값
		photos  int // -1이면 Google 구역이 없다
		shop    bool
		peppers int
	}{
		"모두 받음":             {domain.CountryJP, placesGoogle{}, nil, 1, true, 1},
		"한국은 Hot Pepper 없음": {domain.CountryKR, placesGoogle{}, nil, 1, false, 0},
		"Google 한도 초과":      {domain.CountryJP, placesGoogle{err: ports.ErrQuotaExceeded}, nil, -1, true, 1},
		"사진만 실패":            {domain.CountryJP, placesGoogle{photoErr: ports.ErrQuotaExceeded}, nil, 1, true, 1},
		"모두 실패":             {domain.CountryJP, placesGoogle{err: domain.ErrProviderUnavailable}, domain.ErrProviderUnavailable, -1, false, 1},
		"연결하지 않음":           {domain.CountryJP, nil, nil, -1, true, 1},
	} {
		t.Run(name, func(t *testing.T) {
			fake := newPlacesFake()
			fake.places[id] = SavedPlace{ID: id, Name: Name{Original: "가게"}, Category: place.Restaurant, CountryCode: test.country, GooglePlaceID: &google, CoverKey: placesPtr("cover")}
			fake.history = History{Dishes: []DishSummary{{CoverKey: placesPtr("dish")}},
				Media: []ports.MediaView{{Versioned: ports.Versioned[domain.MediaItem]{Value: domain.MediaItem{R2OriginalKey: "original", R2ThumbSMKey: placesPtr("small")}}}}}
			calls := 0
			service := placesService(t, fake, func(deps *ServiceDeps) {
				deps.Google, deps.HotPepper = test.google, placesPepper{shop: shop, err: test.pepper, calls: &calls}
			})
			detail, err := service.GetPlace(t.Context(), placesMe, id)
			if err != nil {
				t.Fatal(err)
			}
			if (detail.HotPepper != nil) != test.shop || calls != test.peppers {
				t.Errorf("Hot Pepper %v, 호출 %d", detail.HotPepper, calls)
			}
			if test.photos < 0 && detail.Google != nil || test.photos >= 0 && (detail.Google == nil || len(detail.Google.Photos) != test.photos) {
				t.Errorf("Google %+v", detail.Google)
			}
			media := detail.History.Media[0]
			if *detail.Place.CoverURL != "signed:cover" || *detail.History.Dishes[0].CoverURL != "signed:dish" || *media.OriginalURL != "signed:original" ||
				*media.ThumbSMURL != "signed:small" || media.ThumbLGURL != nil {
				t.Error("사진 주소")
			}
			if *fake.txQuery.PlaceID != id || detail.Transactions[0].CreatedBy != placesMe {
				t.Errorf("거래 조회 %+v", fake.txQuery)
			}
			if len(fake.calls) != 0 {
				t.Errorf("상세를 여는 동안 저장함: %v", fake.calls)
			}
		})
	}
	if _, err := placesService(t, newPlacesFake(), nil).GetPlace(t.Context(), placesMe, id); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal(err)
	}
}

// 외부 서비스가 답하지 않아도 정한 시간 안에 저장한 자료로 답한다.
func TestPlacesDetailTimeout(t *testing.T) {
	fake, id := newPlacesFake(), placesTestID()
	fake.places[id] = SavedPlace{ID: id, GooglePlaceID: placesPtr("google-1")}
	service := placesService(t, fake, func(deps *ServiceDeps) { deps.Google = placesGoogle{wait: true} })
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	detail := Detail{Place: fake.places[id]}
	service.placesExternal(ctx, &detail)
	if detail.Google != nil {
		t.Fatal(detail.Google)
	}
}

func TestPlacesPatchProfile(t *testing.T) {
	fake, id := newPlacesFake(), placesTestID()
	fake.places[id] = SavedPlace{ID: id}
	service := placesService(t, fake, nil)
	patch := func(in PlacePatch) (SavedPlace, error) { return service.PatchPlace(t.Context(), placesMe, id, in) }
	conflict := func(err error, version int) {
		t.Helper()
		var found domain.VersionConflictError
		if !errors.As(err, &found) || found.CurrentVersion != version {
			t.Fatalf("충돌 %d: %v", version, err)
		}
	}
	_, err := patch(PlacePatch{ProfileVersion: placesPtr(1), Memo: placesSet("a")})
	conflict(err, 0)
	if saved, err := patch(PlacePatch{Memo: placesSet("a"), Tags: &[]string{"t"}}); err != nil || *saved.Memo != "a" || *saved.ProfileVersion != 1 {
		t.Fatalf("%+v %v", saved, err)
	}
	_, err = patch(PlacePatch{Memo: placesSet("b")})
	conflict(err, 1)
	if saved, err := patch(PlacePatch{ProfileVersion: placesPtr(1), Memo: ports.PatchField[string]{Set: true}}); err != nil || saved.Memo != nil || !slices.Equal(saved.Tags, []string{"t"}) {
		t.Fatalf("%+v %v", saved, err)
	}
	if _, err := patch(PlacePatch{ProfileVersion: placesPtr(2), Tags: &[]string{strings.Repeat("가", 31)}}); !errors.Is(err, domain.ErrValidation) {
		t.Fatal(err)
	}
}

func TestPlacesMerge(t *testing.T) {
	fake, from, into := newPlacesFake(), placesTestID(), placesTestID()
	fake.places[from], fake.places[into] = SavedPlace{ID: from}, SavedPlace{ID: into}
	service := placesService(t, fake, nil)
	merge := func(id domain.ID, in PlacePatch) (SavedPlace, error) {
		return service.PatchPlace(t.Context(), placesMe, id, in)
	}
	for name, in := range map[string]PlacePatch{"자기 자신": {MergeInto: &from}, "없는 장소": {MergeInto: placesPtr(placesTestID())}, "메모와 함께": {MergeInto: &into, Memo: placesSet("a")}} {
		if _, err := merge(from, in); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for range 2 { // 같은 요청을 다시 보내도 성공한다
		if saved, err := merge(from, PlacePatch{MergeInto: &into}); err != nil || saved.ID != into {
			t.Fatalf("%+v %v", saved, err)
		}
	}
	if count := len(fake.calls); count != 1 || fake.calls[0] != "merge" {
		t.Fatalf("합치기 %v", fake.calls)
	}
	if _, err := merge(into, PlacePatch{MergeInto: &from}); !errors.Is(err, domain.ErrValidation) {
		t.Fatal(err)
	}
}

// 오류에는 요청한 주소나 이름이 들어 있을 수 있으므로 종류만 남긴다.
func TestPlacesLogsHideContent(t *testing.T) {
	var log bytes.Buffer
	fake, id := newPlacesFake(), placesTestID()
	fake.places[id] = SavedPlace{ID: id, Name: Name{Original: "SECRET-NAME"}, GooglePlaceID: placesPtr("SECRET-GOOGLE")}
	service := placesService(t, fake, func(deps *ServiceDeps) {
		deps.Log = slog.New(slog.NewTextHandler(&log, nil))
		deps.Google = placesGoogle{err: errors.New("GET https://example.invalid/SECRET-URL")}
	})
	if _, err := service.GetPlace(t.Context(), placesMe, id); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(log.String(), "SECRET") || !strings.Contains(log.String(), "google_details") {
		t.Fatal(log.String())
	}
}

func TestPlacesMember(t *testing.T) {
	before := []string{placesPartner}
	if got := placesMember(before, placesMe, true); !reflect.DeepEqual(got, []string{placesMe, placesPartner}) {
		t.Fatal(got)
	}
	if got := placesMember([]string{placesMe, placesPartner}, placesMe, false); !reflect.DeepEqual(got, before) {
		t.Fatal(got)
	}
}
