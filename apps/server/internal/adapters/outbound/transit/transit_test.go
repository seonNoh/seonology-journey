package transit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	shared "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider/providertest"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

func testRouteQ(country domain.CountryCode, modes ...domain.TransitMode) ports.TransitSearchQuery {
	return ports.TransitSearchQuery{CountryCode: country, Origin: domain.Point{Lat: 37.534863, Lng: 126.902682},
		Destination: domain.Point{Lat: 37.549942, Lng: 126.914543}, Modes: modes}
}

func TestODsayOfficialRouteAndCache(t *testing.T) {
	// The published example abbreviates remaining subPath entries.
	raw := bytes.ReplaceAll(providertest.Fixture(t, "odsay-2.json"), []byte(",\n\t\t\t…(중략)..."), nil)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		query := r.URL.Query()
		if r.Method != "GET" || query.Get("apiKey") != "fixture+key" || query.Get("lang") != "0" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		switch r.URL.Path {
		case "/v1/api/searchPubTransPathT":
			if query.Get("SX") != "126.902682" || query.Get("EY") != "37.549942" || query.Get("SearchPathType") != "1" {
				t.Error("route coordinates or mode")
			}
			providertest.Write(w, raw)
		case "/v1/api/loadLane":
			if query.Get("mapObject") != "0:0@2:2:237:238" {
				t.Error("unexpected mapObject")
			}
			providertest.Write(w, []byte(`{"result":{"lane":[{"section":[{"graphPos":[{"x":126.902682,"y":37.534863},{"x":126.914543,"y":37.549942}]}]}]}}`))
		default:
			t.Error("unexpected ODsay operation")
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	repo := &providertest.Repository{}
	a, err := NewODsayTransitAdapter(ODsayTransitConfig{HTTP: shared.HTTP{BaseURL: server.URL}, APIKey: "fixture+key"}, shared.Cache{Repository: repo})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		out, err := a.SearchRoutesWithDetails(context.Background(), testRouteQ(domain.CountryKR, domain.TransitSubway))
		if err != nil || len(out) != 1 {
			t.Fatalf("request %d: %v, %v", i, out, err)
		}
		route := out[0]
		if route.DurationMin == nil || *route.DurationMin != 9 || route.Polyline == nil || route.TotalFare == nil || *route.TotalFare != 125000 ||
			route.ICCardFare != nil || len(route.ViaStops) != 1 || len(route.ViaStops[0]) != 2 || route.Segments[0].DepStation.Name != "당산" {
			t.Fatalf("unexpected route %#v", route)
		}
	}
	if calls.Load() != 2 || len(repo.Entries()) != 2 {
		t.Fatalf("calls=%d cache=%d", calls.Load(), len(repo.Entries()))
	}
}

func TestODsayIntercityConnectors(t *testing.T) {
	var operations atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		operations.Add(1)
		if strings.HasSuffix(r.URL.Path, "loadLane") {
			providertest.Write(w, []byte(`{"result":{"lane":[{"section":[{"graphPos":[{"x":126.9,"y":37.5},{"x":127,"y":37.6}]}]}]}}`))
			return
		}
		if q.Get("SearchType") != "0" {
			providertest.Write(w, []byte(`{"result":{"searchType":1,"path":[{"info":{"totalTime":120,"transitCount":1,"totalPayment":20000},"subPath":[{"trafficType":4,"sectionTime":120,"startName":"서울역","startX":126.97,"startY":37.55,"endName":"대전역","endX":127.43,"endY":36.33}]}]}}`))
			return
		}
		if (q.Get("EX") != "126.97" || q.Get("SX") != "126.902682") && (q.Get("SX") != "127.43" || q.Get("EY") != "37.549942") {
			t.Error("connector endpoints")
		}
		providertest.Write(w, []byte(`{"result":{"searchType":0,"path":[{"info":{"mapObj":"test","totalTime":10,"busTransitCount":1,"payment":1000},"subPath":[{"trafficType":2,"sectionTime":10}]}]}}`))
	}))
	defer server.Close()
	a, err := NewODsayTransitAdapter(ODsayTransitConfig{HTTP: shared.HTTP{BaseURL: server.URL}, APIKey: "fixture"}, shared.Cache{})
	if err != nil {
		t.Fatal(err)
	}
	out, err := a.SearchRoutesWithDetails(context.Background(), testRouteQ(domain.CountryKR, domain.TransitRail))
	if err != nil || len(out) != 1 {
		t.Fatalf("connectors: %#v %v", out, err)
	}
	r := out[0]
	if len(r.Segments) != 3 || *r.DurationMin != 140 || *r.TransferCount != 2 || *r.TotalFare != 2200000 ||
		r.Segments[0].Mode != domain.TransitBus || r.Segments[1].Mode != domain.TransitRail || r.Segments[2].Mode != domain.TransitBus || operations.Load() != 5 {
		t.Fatalf("route=%#v requests=%v", r, operations.Load())
	}
}

func TestODsayQuotaAndErrors(t *testing.T) {
	var count atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		providertest.Write(w, []byte(`{"error":{"code":"-98","message":"fixture"}}`))
	}))
	defer server.Close()
	now := time.Date(2026, time.November, 29, 14, 59, 0, 0, time.UTC)
	a, err := NewODsayTransitAdapter(ODsayTransitConfig{HTTP: shared.HTTP{BaseURL: server.URL}, APIKey: "fixture"}, shared.Cache{Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	q := testRouteQ(domain.CountryKR)
	for i := 0; i < 30; i++ {
		if _, err := a.SearchRoutes(context.Background(), q); !errors.Is(err, ErrShortDistance) {
			t.Fatalf("request %d: %v", i, err)
		}
	}
	if _, err := a.SearchRoutes(context.Background(), q); !errors.Is(err, shared.ErrRateLimited) || count.Load() != 30 {
		t.Fatalf("after quota: %v, count %d", err, count.Load())
	}
	now = now.Add(time.Minute)
	if _, err := a.SearchRoutes(context.Background(), q); !errors.Is(err, ErrShortDistance) || count.Load() != 31 {
		t.Fatalf("new day %v", err)
	}
}

func TestKakaoOfficialResponse(t *testing.T) {
	raw := regexp.MustCompile(`(?m)^[ 	]*(?:// 코드 생략|\.\.\.)[ 	]*
`).ReplaceAll(providertest.Fixture(t, "kakao-mobility-2.json"), nil)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Method != "GET" || r.URL.Path != "/v1/directions" || q.Get("origin") != "126.902682,37.534863" ||
			q.Get("destination") != "126.914543,37.549942" || q.Get("summary") != "false" || r.Header.Get("Authorization") != "KakaoAK fixture" {
			t.Error("unexpected Kakao request")
		}
		providertest.Write(w, raw)
	}))
	defer server.Close()
	a, err := NewKakaoMobilityAdapter(KakaoMobilityConfig{HTTP: shared.HTTP{BaseURL: server.URL}, APIKey: "fixture"}, shared.Cache{})
	if err != nil {
		t.Fatal(err)
	}
	out, err := a.SearchRoutesWithFares(context.Background(), testRouteQ(domain.CountryKR, domain.TransitTaxi))
	if err != nil || len(out) != 1 {
		t.Fatalf("kakao: %#v %v", out, err)
	}
	if out[0].Polyline == nil || *out[0].Polyline == "" || out[0].TaxiFare == nil || out[0].ICCardFare != nil || out[0].Segments[0].Mode != domain.TransitTaxi {
		t.Fatalf("route=%#v", out[0])
	}
}

func TestGoogleRoutesOfficialResponse(t *testing.T) {
	raw := providertest.Fixture(t, "google-routes-2.json")
	for _, screen := range []struct {
		mode domain.TransitMode
		want string
	}{{domain.TransitCar, "DRIVE"}, {domain.TransitWalk, "WALK"}} {
		t.Run(screen.want, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.URL.Path != "/directions/v2:computeRoutes" || r.Header.Get("X-Goog-Api-Key") != "fixture" || !strings.Contains(r.Header.Get("X-Goog-FieldMask"), "routes.duration") {
					t.Error("unexpected routes request")
				}
				var input map[string]any
				if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
					t.Error(err)
				}
				if input["travelMode"] != screen.want || (screen.want == "WALK" && input["routingPreference"] != nil) {
					t.Errorf("mode %v", input)
				}
				providertest.Write(w, raw)
			}))
			defer server.Close()
			a, err := NewGoogleRoutesDriveWalkAdapter(GoogleRoutesDriveWalkConfig{HTTP: shared.HTTP{BaseURL: server.URL}, APIKey: "fixture"})
			if err != nil {
				t.Fatal(err)
			}
			out, err := a.SearchRoutes(context.Background(), testRouteQ(domain.CountryJP, screen.mode))
			if err != nil || len(out.Items) != 1 || *out.Items[0].DurationMin != 3 || *out.Items[0].Polyline != "ipkcFfichVnP@j@BLoFVwM{E?" || out.Items[0].Segments[0].Mode != screen.mode {
				t.Fatalf("routes %#v, %v", out, err)
			}
			if _, err := a.SearchRoutes(context.Background(), testRouteQ(domain.CountryKR, screen.mode)); !errors.Is(err, shared.ErrUnavailable) {
				t.Fatalf("KR: %v", err)
			}
		})
	}
}

func TestODPTAttributionAndExpiry(t *testing.T) {
	raw := providertest.Fixture(t, "odpt-5.json")
	train := providertest.Fixture(t, "odpt-7.json")
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		q := r.URL.Query()
		if r.Method != "GET" || q.Get("odpt:operator") != "odpt.Operator:Toei" || q.Get("odpt:railway") != "odpt.Railway:Toei.Asakusa" || q.Has("acl:consumerKey") {
			t.Error("unexpected ODPT request")
		}
		switch r.URL.Path {
		case "/odpt:TrainInformation":
			providertest.Write(w, raw)
		case "/odpt:Train":
			providertest.Write(w, train)
		default:
			t.Error("unexpected ODPT resource")
		}
	}))
	defer server.Close()
	now, err := time.Parse(time.RFC3339, "2026-11-29T19:08:50+09:00")
	if err != nil {
		t.Fatal(err)
	}
	cache := &providertest.Repository{}
	a, err := NewOdptRealtimeAdapter(OdptRealtimeConfig{PublicBaseURL: server.URL, SupportContact: "https://example.test/support"}, shared.Cache{Repository: cache, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	q := ports.RealtimeStatusQuery{CountryCode: domain.CountryJP, Operator: "Toei", LineName: "Asakusa"}
	out, err := a.GetRealtimeWithAttribution(context.Background(), q)
	if err != nil || out.Source != ODPTSource || out.LicenseURL != ODPTLicenseCCBY || out.DelayStatus == "" || out.GeneratedAt.Minute() != 5 || !out.UpdatedAt.Equal(out.GeneratedAt) {
		t.Fatalf("%#v %v", out, err)
	}
	if entries := cache.Entries(); len(entries) != 1 || !entries[0].ExpiresAt.Equal(out.ValidUntil) {
		t.Fatal("ODPT expiration must honor dct:valid")
	}
	q.TrainOrFlightNo = "1984K"
	out, err = a.GetRealtimeWithAttribution(context.Background(), q)
	if err != nil || out.DelaySeconds == nil || *out.DelaySeconds != 0 {
		t.Fatalf("%#v %v", out, err)
	}
	q.Operator = "jre-is"
	if _, err := a.GetRealtimeWithAttribution(context.Background(), q); !errors.Is(err, shared.ErrUnavailable) || calls.Load() != 2 {
		t.Fatalf("restricted operator %v", err)
	}
}

type resolveCountry func(context.Context, domain.Point) (domain.CountryCode, error)

func (r resolveCountry) CountryAt(ctx context.Context, p domain.Point) (domain.CountryCode, error) {
	return r(ctx, p)
}

type findRoutes func(context.Context, ports.TransitSearchQuery) (ports.Page[domain.TransitRoute], error)

func (f findRoutes) SearchRoutes(ctx context.Context, q ports.TransitSearchQuery) (ports.Page[domain.TransitRoute], error) {
	return f(ctx, q)
}

func TestCountryTransitRouterBoundaries(t *testing.T) {
	fixture := providertest.Fixture(t, "tmap-pedestrian-9.json")
	for _, tc := range []struct {
		name       string
		start, end float64
		mode       domain.TransitMode
		hint       domain.CountryCode
		want       string
		short      bool
		mixedWalk  bool
	}{
		{"korea car", 129, 129.9999, domain.TransitCar, domain.CountryKR, "kakao", false, false},
		{"japan walk", 130, 140, domain.TransitWalk, domain.CountryJP, "google", false, false},
		{"country edge", 129.9999, 130, domain.TransitCar, "", "", false, false},
		{"reverse crossing", 130, 129.9999, domain.TransitCar, "", "", false, false},
		{"hint mismatch", 129, 129, domain.TransitCar, domain.CountryJP, "", false, false},
		{"japan public", 140, 140, domain.TransitRail, "", "", false, false},
		{"japan default", 140, 140, "", "", "", false, false},
		{"korea walk", 129, 129, domain.TransitWalk, "", "tmap", false, false},
		{"korea short", 129, 129, domain.TransitSubway, "", "tmap", true, false},
		{"korea default short", 129, 129, "", "", "tmap", true, false},
		{"korea short with explicit walk", 129, 129, domain.TransitSubway, "", "tmap", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := func(provider string) findRoutes {
				return func(_ context.Context, _ ports.TransitSearchQuery) (ports.Page[domain.TransitRoute], error) {
					return ports.Page[domain.TransitRoute]{Items: []domain.TransitRoute{{Provider: provider}}}, nil
				}
			}
			cfg := CountryTransitRouterConfig{Countries: resolveCountry(func(_ context.Context, p domain.Point) (domain.CountryCode, error) {
				if p.Lng < 130 {
					return domain.CountryKR, nil
				}
				return domain.CountryJP, nil
			}), KoreaTransit: fake("odsay"), KoreaDrive: fake("kakao"), JapanDriveWalk: fake("google")}
			var tmapCalls, odsayCalls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/tmap/routes/pedestrian":
					tmapCalls.Add(1)
					providertest.Write(w, fixture)
				case "/v1/api/searchPubTransPathT":
					odsayCalls.Add(1)
					providertest.Write(w, []byte(`{"error":{"code":"-98"}}`))
				default:
					t.Errorf("unexpected request path %s", r.URL.Path)
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer server.Close()
			walk, err := NewTmapPedestrianAdapter(TmapPedestrianConfig{HTTP: shared.HTTP{BaseURL: server.URL}, AppKey: "fixture"}, shared.Cache{Repository: &providertest.Repository{}})
			if err != nil {
				t.Fatal(err)
			}
			cfg.KoreaWalk = walk
			if tc.short {
				cfg.KoreaTransit, err = NewODsayTransitAdapter(ODsayTransitConfig{HTTP: shared.HTTP{BaseURL: server.URL}, APIKey: "fixture"}, shared.Cache{})
				if err != nil {
					t.Fatal(err)
				}
			}
			r, err := NewCountryTransitRouter(cfg)
			if err != nil {
				t.Fatal(err)
			}
			var modes []domain.TransitMode
			if tc.mode != "" {
				modes = append(modes, tc.mode)
			}
			if tc.mixedWalk {
				modes = append(modes, domain.TransitWalk)
			}
			out, err := r.SearchRoutes(t.Context(), ports.TransitSearchQuery{CountryCode: tc.hint, Origin: domain.Point{Lng: tc.start}, Destination: domain.Point{Lng: tc.end}, Modes: modes})
			wantTmap, wantODsay := int32(0), int32(0)
			if tc.want == "tmap" {
				wantTmap = 1
			}
			if tc.short {
				wantODsay = 1
			}
			if tmapCalls.Load() != wantTmap || odsayCalls.Load() != wantODsay {
				t.Fatalf("requests: TMAP=%d, ODsay=%d", tmapCalls.Load(), odsayCalls.Load())
			}
			if tc.want == "" {
				if !errors.Is(err, shared.ErrUnavailable) {
					t.Fatalf("expected unavailable, got %v", err)
				}
				return
			}
			if err != nil || len(out.Items) != 1 || out.Items[0].Provider != tc.want {
				t.Fatalf("%#v %v", out, err)
			}
		})
	}
}

func TestTransitSupplierHTTPFailures(t *testing.T) {
	for _, tc := range []struct {
		status int
		want   error
	}{{401, shared.ErrUnavailable}, {403, shared.ErrUnavailable}, {429, shared.ErrRateLimited}, {502, shared.ErrUnavailable}} {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "odpt:TrainInformation") && r.URL.Query().Get("acl:consumerKey") != "fixture" {
					t.Error("missing ODPT consumer key")
				}
				http.Error(w, "Invalid acl:consumerKey.", tc.status)
			}))
			defer server.Close()
			cfg := shared.HTTP{BaseURL: server.URL}
			odsay, err := NewODsayTransitAdapter(ODsayTransitConfig{HTTP: cfg, APIKey: "fixture"}, shared.Cache{})
			if err != nil {
				t.Fatal(err)
			}
			kakao, err := NewKakaoMobilityAdapter(KakaoMobilityConfig{HTTP: cfg, APIKey: "fixture"}, shared.Cache{})
			if err != nil {
				t.Fatal(err)
			}
			google, err := NewGoogleRoutesDriveWalkAdapter(GoogleRoutesDriveWalkConfig{HTTP: cfg, APIKey: "fixture"})
			if err != nil {
				t.Fatal(err)
			}
			odpt, err := NewOdptRealtimeAdapter(OdptRealtimeConfig{HTTP: cfg, ConsumerKey: "fixture", SupportContact: "https://example.test/support"}, shared.Cache{})
			if err != nil {
				t.Fatal(err)
			}
			_, odsayErr := odsay.SearchRoutes(t.Context(), testRouteQ(domain.CountryKR))
			_, kakaoErr := kakao.SearchRoutes(t.Context(), testRouteQ(domain.CountryKR, domain.TransitCar))
			_, googleErr := google.SearchRoutes(t.Context(), testRouteQ(domain.CountryJP, domain.TransitWalk))
			_, odptErr := odpt.GetRealtimeWithAttribution(t.Context(), ports.RealtimeStatusQuery{CountryCode: domain.CountryJP, Operator: "TokyoMetro"})
			for _, err := range []error{odsayErr, kakaoErr, googleErr, odptErr} {
				if !errors.Is(err, tc.want) {
					t.Errorf("got %v want %v", err, tc.want)
				}
			}
		})
	}
}

func TestKakaoScheduledDeparture(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/future/directions" || r.URL.Query().Get("departure_time") != "202612020900" {
			t.Error("future path and departure time")
		}
		providertest.Write(w, []byte(`{"routes":[{"result_code":0,"summary":{"duration":800},"sections":[]}]}`))
	}))
	defer server.Close()
	departure := time.Date(2026, time.December, 2, 0, 0, 0, 0, time.UTC)
	a, err := NewKakaoMobilityAdapter(KakaoMobilityConfig{APIKey: "fixture", HTTP: shared.HTTP{BaseURL: server.URL}}, shared.Cache{
		Now: func() time.Time { return departure.Add(-time.Hour) },
	})
	if err != nil {
		t.Fatal(err)
	}
	q := testRouteQ(domain.CountryKR, domain.TransitCar)
	q.DepartureAt = &departure
	out, err := a.SearchRoutes(t.Context(), q)
	if err != nil || len(out.Items) != 1 || !out.Items[0].EndAt.Equal(departure.Add(800*time.Second)) {
		t.Fatalf("future route %#v: %v", out, err)
	}
}
