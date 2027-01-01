package lodging

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places"
	shared "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider/providertest"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

func TestMergeLodgingBoundary(t *testing.T) {
	for _, tc := range []struct {
		name   string
		meters float64
		phone  *string
		want   int
	}{
		{"79 meters", 79, shared.Ptr("０３－１２３４－５６７８"), 1},
		{"80 meters", 80, shared.Ptr("03 1234 5678"), 1},
		{"81 meters", 81, shared.Ptr("03-1234-5678"), 2},
		{"missing phone", 79, nil, 2},
		{"different phone", 79, shared.Ptr("03-8765-4321"), 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			country := domain.CountryJP
			google := domain.LodgingCandidate{Place: domain.Place{ID: "google", Provider: places.GoogleProvider, Name: "Hotel", CountryCode: country,
				Geom: &domain.Point{Lat: 0, Lng: 0}, Phone: shared.Ptr("+81 (3) 1234-5678")}}
			rakuten := domain.LodgingCandidate{Place: domain.Place{ID: "rakuten", Provider: RakutenProvider, NameLocal: shared.Ptr("ホテル"), CountryCode: country,
				Geom: &domain.Point{Lat: tc.meters * 180 / (math.Pi * 6371008.8), Lng: 0}, Phone: tc.phone}, Details: &domain.LodgingDetails{CheckInTime: shared.Ptr("15:00")}}
			out := mergeCandidates([]domain.LodgingCandidate{google, rakuten})
			if len(out) != tc.want {
				t.Fatalf("got %d, want %d", len(out), tc.want)
			}
			if tc.want == 1 && (out[0].Name != "Hotel" || *out[0].NameLocal != "ホテル" || *out[0].Details.CheckInTime != "15:00") {
				t.Fatalf("merge %#v", out[0])
			}
			if tc.want == 1 && (out[0].Provider != RakutenProvider || out[0].ID != "rakuten" || *out[0].Geom != *rakuten.Geom) {
				t.Fatalf("라쿠텐 번호에 다른 공급자의 좌표가 붙었습니다: %s %s", out[0].Provider, out[0].ID)
			}
		})
	}
}

func TestTourAPILanguagesAndDetail(t *testing.T) {
	for _, tc := range []struct{ locale, service, id, key, provider string }{
		{"ko", "KorService2", "32", "k+/%", TourProvider}, {"ja", "JpnService2", "80", "j+/%", TourJapaneseProvider},
	} {
		t.Run(tc.locale, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				q := r.URL.Query()
				if !strings.HasPrefix(r.URL.Path, "/B551011/"+tc.service+"/") || r.Method != "GET" || q.Get("serviceKey") != tc.key ||
					q.Get("MobileOS") != "ETC" || q.Get("MobileApp") != "Journey" || q.Get("_type") != "json" {
					t.Error("TourAPI endpoint or common parameters")
				}
				var item string
				switch {
				case strings.HasSuffix(r.URL.Path, "/searchKeyword2"):
					if q.Get("contentTypeId") != tc.id || q.Get("keyword") != "서울 숙소" {
						t.Error("TourAPI search parameters")
					}
					item = `{"contentid":"142785","title":"서울 숙소","mapx":"126.978","mapy":"37.5665","tel":"02-1234-5678"}`
				case strings.HasSuffix(r.URL.Path, "/detailCommon2"):
					if q.Get("contentId") != "142785" {
						t.Error("TourAPI detail ID")
					}
					item = `{"contentid":"142785","title":"서울 숙소","tel":"02-1234-5678","overview":"소개","firstimage":"https://example.test/h.jpg"}`
				case strings.HasSuffix(r.URL.Path, "/detailIntro2"):
					if q.Get("contentId") != "142785" || q.Get("contentTypeId") != tc.id {
						t.Error("TourAPI intro parameters")
					}
					item = `{"checkintime":"15:00","checkouttime":"11:00","parkinglodging":"주차 가능","subfacility":"수영장","foodplace":"식당"}`
				default:
					t.Error("unexpected TourAPI operation")
				}
				providertest.Write(w, []byte(`{"response":{"header":{"resultCode":"0000"},"body":{"items":{"item":[`+item+`]},"pageNo":1,"numOfRows":1,"totalCount":2}}}`))
			}))
			defer server.Close()
			repo := &providertest.Repository{}
			a, err := NewKoreaTourLodgingAdapter(KoreaTourLodgingConfig{HTTP: shared.HTTP{BaseURL: server.URL}, KoreanKey: "k+/%", JapaneseKey: "j+/%", LanguageCode: tc.locale, CacheTTL: time.Minute}, shared.Cache{Repository: repo})
			if err != nil {
				t.Fatal(err)
			}
			page, err := a.SearchLodging(context.Background(), ports.PlaceSearchQuery{Query: "서울 숙소"})
			if err != nil || len(page.Items) != 1 || page.Items[0].Provider != tc.provider || page.Items[0].Geom.Lat != 37.5665 || *page.NextCursor != "2" {
				t.Fatalf("search: %#v %v", page, err)
			}
			metadata, err := a.GetLodgingMetadata(context.Background(), ports.ProviderRef{Provider: tc.provider, ID: "142785"})
			if err != nil || metadata.Overview != "소개" || metadata.Parking != "주차 가능" || *metadata.Details.CheckInTime != "15:00" ||
				*metadata.Details.CheckOutTime != "11:00" || len(metadata.PhotoRefs) != 1 || len(repo.Entries()) != 3 {
				t.Fatalf("detail: %#v %v", metadata, err)
			}
		})
	}
}

func TestTourAPIGatewayXML(t *testing.T) {
	raw := providertest.Fixture(t, "korea-tourapi-2.xml")
	for _, tc := range []struct {
		name   string
		body   string
		status int
		want   error
	}{
		{"credentials", string(raw), 200, shared.ErrUnavailable},
		{"quota", `<OpenAPI_ServiceResponse><cmmMsgHeader><returnReasonCode>22</returnReasonCode></cmmMsgHeader></OpenAPI_ServiceResponse>`, 403, shared.ErrRateLimited},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				providertest.Write(w, []byte(tc.body))
			}))
			defer server.Close()
			a, err := NewKoreaTourLodgingAdapter(KoreaTourLodgingConfig{HTTP: shared.HTTP{BaseURL: server.URL}, KoreanKey: "fixture"}, shared.Cache{})
			if err != nil {
				t.Fatal(err)
			}
			_, err = a.SearchLodging(context.Background(), ports.PlaceSearchQuery{})
			if !errors.Is(err, tc.want) {
				t.Fatalf("error %v", err)
			}
		})
	}
}

const rakutenFixture = `{"pagingInfo":{"page":1,"pageCount":2},"hotels":[{"hotel":[{"hotelBasicInfo":{"hotelNo":123456,"hotelName":"旅館","telephoneNo":"03-1234-5678","latitude":35.68,"longitude":139.76,"nearestStation":"東京","access":"東京駅から徒歩５分"}},{"hotelDetailInfo":{"checkinTime":"15:00","checkoutTime":"10:00","lastCheckinTime":"23:00"}},{"hotelFacilitiesInfo":{"aboutBath":"大浴場あり、露天風呂なし","breakfastPlace":["食堂"]}}]}]}`

func TestRakutenSearchDetailAndErrors(t *testing.T) {
	for _, tc := range []struct {
		name, operation, fixture string
		status                   int
		want                     error
	}{
		{"list", "SimpleHotelSearch", "", 200, nil},
		{"detail", "HotelDetailSearch", "", 200, nil},
		{"auth", "HotelDetailSearch", "rakuten-travel-5.json", 400, shared.ErrUnavailable},
		{"empty", "HotelDetailSearch", "rakuten-travel-6.json", 404, domain.ErrNotFound},
		{"quota", "HotelDetailSearch", "rakuten-travel-7.json", 429, shared.ErrRateLimited},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := []byte(rakutenFixture)
			if tc.fixture != "" {
				body = providertest.Fixture(t, tc.fixture)
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				q := r.URL.Query()
				if r.Method != "GET" || r.URL.Path != "/engine/api/Travel/"+tc.operation+"/20170426" || q.Get("applicationId") != "fixture-app" ||
					q.Get("accessKey") != "fixture-key" || q.Get("datumType") != "1" || q.Get("responseType") != "large" || q.Get("formatVersion") != "2" {
					t.Error("Rakuten request")
				}
				if tc.operation == "SimpleHotelSearch" && (q.Get("largeClassCode") != "japan" || q.Get("middleClassCode") != "tokyo") {
					t.Error("Rakuten area")
				}
				if tc.operation == "HotelDetailSearch" && q.Get("hotelNo") != "123456" {
					t.Error("Rakuten hotel ID")
				}
				w.WriteHeader(tc.status)
				providertest.Write(w, body)
			}))
			defer server.Close()
			a, err := NewRakutenTravelAdapter(RakutenTravelConfig{HTTP: shared.HTTP{BaseURL: server.URL}, ApplicationID: "fixture-app", AccessKey: "fixture-key"}, shared.Cache{})
			if err != nil {
				t.Fatal(err)
			}
			if tc.operation == "SimpleHotelSearch" {
				page, err := a.SearchLodgingByArea(context.Background(), ports.PageRequest{}, RakutenArea{MiddleClassCode: "tokyo"})
				if err != nil || len(page.Items) != 1 || page.Items[0].Geom.Lat != 35.68 || *page.NextCursor != "2" {
					t.Fatalf("page %#v %v", page, err)
				}
				return
			}
			out, err := a.GetLodgingMetadata(context.Background(), ports.ProviderRef{Provider: RakutenProvider, ID: "123456"})
			if !errors.Is(err, tc.want) {
				t.Fatalf("expected %v got %v", tc.want, err)
			}
			if err == nil && (out.LastCheckIn != "23:00" || out.WalkingMinutes == nil || *out.WalkingMinutes != 5 ||
				out.PublicBath == nil || !*out.PublicBath || out.OpenAirBath == nil || *out.OpenAirBath || *out.Details.CheckOutTime != "10:00") {
				t.Fatalf("metadata %#v", out)
			}
		})
	}
}

func TestGooglePlacesLodgingRequest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/places:searchText" || r.Header.Get("X-Goog-Api-Key") != "fixture" || !strings.Contains(r.Header.Get("X-Goog-FieldMask"), "places.internationalPhoneNumber") {
			t.Error("places request")
		}
		var body map[string]any
		if json.NewDecoder(r.Body).Decode(&body) != nil || body["includedType"] != "lodging" || body["languageCode"] != "ja" || body["regionCode"] != "JP" {
			t.Error("lodging filters")
		}
		providertest.Write(w, []byte(`{"places":[{"id":"place-id","types":["japanese_inn","lodging"],"displayName":{"text":"旅館","languageCode":"ja"},"internationalPhoneNumber":"+81 3 1234 5678","rating":4.5,"location":{"latitude":35.68,"longitude":139.76},"photos":[{"name":"places/place-id/photos/photo"}]}]}`))
	}))
	defer server.Close()
	google, err := places.NewGooglePlacesAdapter(places.GooglePlacesConfig{HTTP: shared.HTTP{BaseURL: server.URL}, APIKey: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	a, err := NewGooglePlacesLodgingAdapter(GooglePlacesLodgingConfig{LanguageCode: "ja"}, google)
	if err != nil {
		t.Fatal(err)
	}
	page, err := a.SearchLodging(context.Background(), ports.PlaceSearchQuery{Query: "東京　ホテル", CountryCode: shared.Ptr(domain.CountryJP)})
	if err != nil || len(page.Items) != 1 || *page.Items[0].NameLocal != "旅館" || *page.Items[0].Rating != 4.5 || len(page.Items[0].PhotoRefs) != 1 {
		t.Fatalf("page %#v %v", page, err)
	}
}
