package places

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/place"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type resolveFakes struct {
	links     map[string]ResolvedLink
	linkErr   error
	opened    []string
	mentions  []Mention
	extractEr error
	texts     []string
	google    []domain.Place
	googleErr error
	queries   []string
}

func (f *resolveFakes) ResolveLink(_ context.Context, link string) (ResolvedLink, error) {
	f.opened = append(f.opened, link)
	if found, ok := f.links[link]; ok {
		return found, nil
	}
	if f.linkErr != nil {
		return ResolvedLink{}, f.linkErr
	}
	return ResolvedLink{}, domain.ErrValidation
}

func (f *resolveFakes) ExtractPlaces(_ context.Context, text string) ([]Mention, error) {
	f.texts = append(f.texts, text)
	return f.mentions, f.extractEr
}

func (f *resolveFakes) SearchPlaces(_ context.Context, query ports.PlaceSearchQuery) (ports.Page[domain.Place], error) {
	f.queries = append(f.queries, query.Query)
	return ports.Page[domain.Place]{Items: f.google}, f.googleErr
}

func resolveService(t *testing.T, fake *placesFake, outside *resolveFakes) *Service {
	return placesService(t, fake, func(deps *ServiceDeps) { deps.Links, deps.Extractor, deps.Search = outside, outside, outside })
}

func resolveRow(name, area string, at domain.Point) CatalogPlace {
	return CatalogPlace{ID: placesTestID(), Source: SourceOverture, Name: Name{Original: name}, Category: place.Restaurant, CountryCode: domain.CountryJP, AreaCode: &area, Geom: at}
}

const resolveShort = "https://maps.app.goo.gl/abc"

func TestResolveInput(t *testing.T) {
	outside := &resolveFakes{}
	service := resolveService(t, newPlacesFake(), outside)
	for name, in := range map[string]ResolveInput{
		"화면 캡처": {ImageUploadID: placesPtr(placesTestID()), Text: placesPtr("가게")}, "빈 요청": {}, "빈 글": {Text: placesPtr(" ")},
		"좌표": {Text: placesPtr("가게"), Near: &domain.Point{Lat: 91}}, "국가": {Text: placesPtr("가게"), Country: placesPtr(domain.CountryCode("US"))},
		"긴 글": {Text: placesPtr(strings.Repeat("가", 5001))}, "지도가 아닌 주소": {URL: placesPtr("https://example.invalid/")}, "글에 주소뿐": {Text: placesPtr("https://example.invalid/")},
	} {
		if _, err := service.ResolvePlaces(t.Context(), placesMe, in); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(outside.texts) != 0 || len(outside.queries) != 0 {
		t.Fatalf("잘못된 요청으로 외부 호출: %+v", outside)
	}
}

func TestResolvePhone(t *testing.T) {
	fake, outside := newPlacesFake(), &resolveFakes{}
	row := resolveRow("スープカレー", "01101", placesSapporo)
	row.Phone = placesPtr("+81 11-231-0000")
	fake.catalog = []CatalogPlace{row, resolveRow("다른 가게", "01101", placesSapporo)}
	found, err := resolveService(t, fake, outside).ResolvePlaces(t.Context(), placesMe, ResolveInput{Text: placesPtr("スープカレー\nTEL 011-231-0000")})
	if err != nil || len(found) != 1 || *found[0].CatalogID != row.ID || found[0].Confidence != .95 {
		t.Fatalf("%+v %v", found, err)
	}
	if len(outside.texts)+len(outside.queries)+len(outside.opened) != 0 {
		t.Fatalf("번호로 찾았는데 외부 호출: %+v", outside)
	}
}

func TestResolvePhonePattern(t *testing.T) {
	for text, want := range map[string][]string{
		"TEL: 011-231-0000": {"011-231-0000"}, "02-123-4567": {"02-123-4567"}, "+82 10 1234 5678": {"+82 10 1234 5678"}, "（011）231-0000": {"011）231-0000"},
		"0112310000": {"0112310000"}, "2027-01-01 12:00": nil, "1,200円": nil, "1234567890123456": nil, "가게 3-5-12": nil,
	} {
		if _, got := resolvePhones(text); !slices.Equal(got, want) {
			t.Errorf("%q = %q", text, got)
		}
	}
	if rest, _ := resolvePhones("스프카레 전화 011-231-0000"); rest != "스프카레" {
		t.Errorf("%q", rest)
	}
}

// Google 링크의 값만으로 답하고 LLM과 이름 검색을 부르지 않는다. 링크의 좌표로 시·군·구도 정하지 않는다.
func TestResolveGoogleLink(t *testing.T) {
	fake := newPlacesFake()
	outside := &resolveFakes{links: map[string]ResolvedLink{resolveShort: {Name: placesPtr("スープカレー"), At: &placesSapporo, GooglePlaceID: placesPtr("google-1")}}}
	service := resolveService(t, fake, outside)
	in := ResolveInput{URL: placesPtr(resolveShort), Text: placesPtr("맛있는 곳\n" + resolveShort)}
	found, err := service.ResolvePlaces(t.Context(), placesMe, in)
	if err != nil || len(found) != 1 || found[0].CatalogID != nil || *found[0].GooglePlaceID != "google-1" || found[0].Name.Original != "スープカレー" {
		t.Fatalf("%+v %v", found, err)
	}
	row := resolveRow("スープカレー 本店", "01101", placesSapporo)
	fake.catalog = []CatalogPlace{row}
	if found, err = service.ResolvePlaces(t.Context(), placesMe, in); err != nil || len(found) != 1 || *found[0].CatalogID != row.ID {
		t.Fatalf("%+v %v", found, err)
	}
	if len(outside.texts)+len(outside.queries) != 0 || slices.Contains(fake.calls, "area_at") || len(outside.opened) != 2 {
		t.Fatalf("%+v %v", outside, fake.calls)
	}
	for _, lookup := range fake.lookups {
		if lookup.AreaCode != "" {
			t.Fatalf("Google 좌표로 시·군·구를 정함: %+v", lookup)
		}
	}
}

// 네이버 지도와 카카오맵은 이름만 읽으므로 저장한 장소에서 먼저 찾고 없을 때만 Google을 쓴다.
func TestResolveNameOnlyLink(t *testing.T) {
	fake := newPlacesFake()
	outside := &resolveFakes{links: map[string]ResolvedLink{resolveShort: {Name: placesPtr("우진해장국")}}, google: []domain.Place{{ID: "google-2", Name: "우진해장국", Geom: &placesSapporo}}}
	service := resolveService(t, fake, outside)
	in := ResolveInput{URL: placesPtr(resolveShort), Country: placesPtr(domain.CountryKR)}
	found, err := service.ResolvePlaces(t.Context(), placesMe, in)
	if err != nil || len(found) != 1 || *found[0].GooglePlaceID != "google-2" || found[0].CatalogID != nil || len(outside.queries) != 1 || len(outside.texts) != 0 {
		t.Fatalf("%+v %v %+v", found, err, outside)
	}
	row := resolveRow("우진해장국", "KR-50110", placesSapporo)
	row.CountryCode = domain.CountryKR
	fake.catalog = []CatalogPlace{row}
	if found, err = service.ResolvePlaces(t.Context(), placesMe, in); err != nil || len(found) != 1 || *found[0].CatalogID != row.ID || found[0].Confidence != .7 || len(outside.queries) != 1 {
		t.Fatalf("%+v %v %+v", found, err, outside)
	}
}

func TestResolveText(t *testing.T) {
	fake := newPlacesFake()
	near := resolveRow("スープカレー イエロー", "01101", placesSapporo)
	fake.catalog, fake.named = []CatalogPlace{near}, []Area{{Code: "01101"}}
	outside := &resolveFakes{mentions: []Mention{{Name: "スープカレーイエロー", Area: placesPtr("札幌市中央区")}, {Name: "없는 가게", Area: placesPtr("札幌市中央区")}},
		google: []domain.Place{{ID: "google-3", Name: "없는 가게"}}}
	text := "삿포로 여행 첫날\nスープカレーイエロー 최고\nhttps://www.instagram.com/p/abc/"
	found, err := resolveService(t, fake, outside).ResolvePlaces(t.Context(), placesMe, ResolveInput{Text: &text})
	if err != nil || len(found) != 2 || *found[0].CatalogID != near.ID || *found[0].SourceText != "スープカレーイエロー" || *found[1].GooglePlaceID != "google-3" {
		t.Fatalf("%+v %v", found, err)
	}
	if len(outside.texts) != 1 || strings.Contains(outside.texts[0], "http") || !slices.Equal(outside.queries, []string{"없는 가게 札幌市中央区"}) {
		t.Fatalf("%+v", outside)
	}
}

// 저장한 장소에서 이름을 찾으면 LLM을 부르지 않는다.
func TestResolvePlainName(t *testing.T) {
	fake, outside := newPlacesFake(), &resolveFakes{}
	fake.area = &Area{Code: "01101", Name: "札幌市中央区"}
	fake.catalog = []CatalogPlace{resolveRow("スープカレー", "01101", placesSapporo)}
	service := resolveService(t, fake, outside)
	in := ResolveInput{Text: placesPtr("スープカレー"), Near: &domain.Point{Lat: 43.1, Lng: 141.35}}
	if found, err := service.ResolvePlaces(t.Context(), placesMe, in); err != nil || len(found) != 1 || found[0].Confidence != 1 || len(outside.texts) != 0 {
		t.Fatalf("%+v %v", found, err)
	}
	// 지금 위치는 외부로 보내지 않고 시·군·구의 이름만 쓴다.
	fake.catalog = nil
	if _, err := service.ResolvePlaces(t.Context(), placesMe, in); err != nil || !slices.Equal(outside.queries, []string{"スープカレー 札幌市中央区"}) {
		t.Fatalf("%v %+v", err, outside.queries)
	}
}

func TestResolveWithoutProviders(t *testing.T) {
	fake := newPlacesFake()
	service := placesService(t, fake, nil)
	if found, err := service.ResolvePlaces(t.Context(), placesMe, ResolveInput{Text: placesPtr("가게")}); err != nil || len(found) != 0 {
		t.Fatalf("%+v %v", found, err)
	}
	quota := &resolveFakes{googleErr: ports.ErrQuotaExceeded}
	if found, err := resolveService(t, fake, quota).ResolvePlaces(t.Context(), placesMe, ResolveInput{Text: placesPtr("가게")}); err != nil || len(found) != 0 || len(quota.queries) != 1 {
		t.Fatalf("%+v %v", found, err)
	}
	down := &resolveFakes{linkErr: domain.ErrProviderUnavailable, extractEr: domain.ErrProviderUnavailable}
	if _, err := resolveService(t, fake, down).ResolvePlaces(t.Context(), placesMe, ResolveInput{URL: placesPtr(resolveShort)}); !errors.Is(err, domain.ErrProviderUnavailable) {
		t.Fatal(err)
	}
	if _, err := resolveService(t, fake, down).ResolvePlaces(t.Context(), placesMe, ResolveInput{Text: placesPtr("첫 줄\n둘째 줄")}); !errors.Is(err, domain.ErrProviderUnavailable) || len(down.queries) != 0 {
		t.Fatalf("%v %+v", err, down.queries)
	}
}

// 글 하나로 하루 한도를 다 쓰지 않는다.
func TestResolveGoogleBudget(t *testing.T) {
	outside := &resolveFakes{}
	for _, name := range []string{"하나", "둘둘", "셋셋", "넷넷", "다섯", "여섯"} {
		outside.mentions = append(outside.mentions, Mention{Name: name})
	}
	if _, err := resolveService(t, newPlacesFake(), outside).ResolvePlaces(t.Context(), placesMe, ResolveInput{Text: placesPtr("글\n글")}); err != nil || len(outside.queries) != resolveMaxGoogle {
		t.Fatalf("%v %v", err, outside.queries)
	}
}
