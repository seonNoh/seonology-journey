package transit

import (
	"context"
	"net/http"
	"net/url"
	"time"

	shared "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type KakaoMobilityConfig struct {
	HTTP   shared.HTTP
	APIKey string
}

func (cfg KakaoMobilityConfig) Validate() error {
	if cfg.APIKey == "" || (cfg.HTTP.BaseURL != "" && !shared.HTTPURL(cfg.HTTP.BaseURL)) {
		return ErrNotConfigured
	}
	return nil
}

type KakaoMobilityAdapter struct {
	cfg   KakaoMobilityConfig
	cache shared.Cache
}

func NewKakaoMobilityAdapter(cfg KakaoMobilityConfig, cache shared.Cache) (*KakaoMobilityAdapter, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	cfg.HTTP = cfg.HTTP.WithDefault("https://apis-navi.kakaomobility.com")
	return &KakaoMobilityAdapter{cfg, cache}, nil
}

type KakaoRoute struct {
	domain.TransitRoute
	TaxiFare, TollFare *domain.Amount
}

func (a *KakaoMobilityAdapter) SearchRoutes(ctx context.Context, q ports.TransitSearchQuery) (ports.Page[domain.TransitRoute], error) {
	out, err := a.SearchRoutesWithFares(ctx, q)
	page := ports.Page[domain.TransitRoute]{Items: make([]domain.TransitRoute, 0, len(out))}
	for _, route := range out {
		page.Items = append(page.Items, route.TransitRoute)
	}
	return limitRoutes(page, q.Limit), err
}

func (a *KakaoMobilityAdapter) SearchRoutesWithFares(ctx context.Context, q ports.TransitSearchQuery) ([]KakaoRoute, error) {
	mode, err := singleMode(q, domain.TransitCar)
	if err != nil {
		return nil, err
	}
	if q.CountryCode != domain.CountryKR || (mode != domain.TransitCar && mode != domain.TransitTaxi) {
		return nil, shared.ErrUnavailable
	}
	params := url.Values{"origin": {pointParam(q.Origin)}, "destination": {pointParam(q.Destination)}, "summary": {"false"}}
	path := "/v1/directions"
	var departure *time.Time
	if q.DepartureAt != nil {
		value := q.DepartureAt.In(kst).Truncate(time.Minute)
		if value.After(a.cache.Time()) {
			path = "/v1/future/directions"
			params.Set("departure_time", value.Format("200601021504"))
			departure = &value
		}
	}
	key := struct {
		Query string
		Mode  domain.TransitMode
	}{params.Encode(), mode}
	return shared.Cached(ctx, a.cache, "kakao_mobility", "directions", key, 15*time.Minute, func() ([]KakaoRoute, error) {
		var out struct {
			Routes []struct {
				ResultCode *int `json:"result_code"`
				Summary    struct {
					Duration int
					Distance *int
					Fare     struct{ Taxi, Toll *int64 }
				}
				Sections []struct {
					Duration int
					Roads    []struct{ Vertexes []float64 }
				}
			}
		}
		err := a.cfg.HTTP.Request(ctx, http.MethodGet, path, params, http.Header{"Authorization": {"KakaoAK " + a.cfg.APIKey}, "Content-Type": {"application/json"}}, nil, &out)
		if err != nil {
			return nil, err
		}
		routes := make([]KakaoRoute, 0, len(out.Routes))
		for _, route := range out.Routes {
			if route.ResultCode == nil || *route.ResultCode != 0 {
				continue
			}
			result := KakaoRoute{TransitRoute: domain.TransitRoute{Provider: "kakao_mobility", DistanceM: route.Summary.Distance, DurationMin: shared.Ptr(minutes(route.Summary.Duration))}}
			if departure != nil {
				result.StartAt = departure
				result.EndAt = shared.Ptr(departure.Add(time.Duration(route.Summary.Duration) * time.Second))
			}
			if route.Summary.Fare.Taxi != nil {
				result.TaxiFare = shared.Ptr(domain.Amount(*route.Summary.Fare.Taxi * 100))
			}
			if route.Summary.Fare.Toll != nil {
				result.TollFare = shared.Ptr(domain.Amount(*route.Summary.Fare.Toll * 100))
			}
			if result.TaxiFare != nil || result.TollFare != nil {
				result.Currency = shared.Ptr(domain.CurrencyKRW)
			}
			var points []domain.Point
			for _, section := range route.Sections {
				var segment []domain.Point
				for _, road := range section.Roads {
					if len(road.Vertexes)%2 != 0 {
						return nil, shared.ErrUnavailable
					}
					for i := 0; i < len(road.Vertexes); i += 2 {
						segment = append(segment, domain.Point{Lng: road.Vertexes[i], Lat: road.Vertexes[i+1]})
					}
				}
				points = append(points, segment...)
				result.Segments = append(result.Segments, domain.TransitSegment{Mode: mode, DurationMin: shared.Ptr(minutes(section.Duration)), Polyline: polyline(segment)})
			}
			result.Polyline = polyline(points)
			routes = append(routes, result)
		}
		return routes, nil
	})
}

type GoogleRoutesDriveWalkConfig struct {
	HTTP   shared.HTTP
	APIKey string
}

func (cfg GoogleRoutesDriveWalkConfig) Validate() error {
	if cfg.APIKey == "" || (cfg.HTTP.BaseURL != "" && !shared.HTTPURL(cfg.HTTP.BaseURL)) {
		return ErrNotConfigured
	}
	return nil
}

type GoogleRoutesDriveWalkAdapter struct{ cfg GoogleRoutesDriveWalkConfig }

func NewGoogleRoutesDriveWalkAdapter(cfg GoogleRoutesDriveWalkConfig) (*GoogleRoutesDriveWalkAdapter, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	cfg.HTTP = cfg.HTTP.WithDefault("https://routes.googleapis.com")
	return &GoogleRoutesDriveWalkAdapter{cfg}, nil
}

type routePolyline struct{ EncodedPolyline string }
type routeStep struct {
	StaticDuration string
	Polyline       routePolyline
}

func (a *GoogleRoutesDriveWalkAdapter) SearchRoutes(ctx context.Context, q ports.TransitSearchQuery) (ports.Page[domain.TransitRoute], error) {
	var page ports.Page[domain.TransitRoute]
	mode, err := singleMode(q, domain.TransitCar)
	if err != nil {
		return page, err
	}
	if q.CountryCode != domain.CountryJP {
		return page, shared.ErrUnavailable
	}
	var travelMode string
	switch mode {
	case domain.TransitWalk:
		travelMode = "WALK"
	case domain.TransitCar, domain.TransitTaxi:
		travelMode = "DRIVE"
	default:
		return page, shared.ErrUnavailable
	}
	waypoint := func(p domain.Point) any {
		return map[string]any{"location": map[string]any{"latLng": map[string]float64{"latitude": p.Lat, "longitude": p.Lng}}}
	}
	input := map[string]any{"origin": waypoint(q.Origin), "destination": waypoint(q.Destination), "travelMode": travelMode}
	if travelMode == "DRIVE" {
		input["routingPreference"] = "TRAFFIC_AWARE"
		if q.DepartureAt != nil {
			input["departureTime"] = q.DepartureAt.UTC()
		}
	}
	headers := http.Header{"X-Goog-Api-Key": {a.cfg.APIKey}, "X-Goog-Fieldmask": {"routes.duration,routes.distanceMeters,routes.polyline.encodedPolyline,routes.legs.steps.staticDuration,routes.legs.steps.polyline.encodedPolyline"}}
	var out struct {
		Routes []struct {
			Duration       string
			DistanceMeters *int
			Polyline       routePolyline
			Legs           []struct{ Steps []routeStep }
		}
	}
	if err := a.cfg.HTTP.Request(ctx, http.MethodPost, "/directions/v2:computeRoutes", nil, headers, input, &out); err != nil {
		return page, err
	}
	page.Items = make([]domain.TransitRoute, 0, len(out.Routes))
	for _, route := range out.Routes {
		result := domain.TransitRoute{Provider: "google_routes", DistanceM: route.DistanceMeters, Polyline: shared.Text(route.Polyline.EncodedPolyline), DurationMin: durationMinutes(route.Duration)}
		for _, leg := range route.Legs {
			for _, step := range leg.Steps {
				result.Segments = append(result.Segments, domain.TransitSegment{Mode: mode, DurationMin: durationMinutes(step.StaticDuration), Polyline: shared.Text(step.Polyline.EncodedPolyline)})
			}
		}
		if len(result.Segments) == 0 {
			result.Segments = []domain.TransitSegment{{Mode: mode, DurationMin: result.DurationMin, Polyline: result.Polyline}}
		}
		page.Items = append(page.Items, result)
	}
	return limitRoutes(page, q.Limit), nil
}

func durationMinutes(value string) *int {
	d, err := time.ParseDuration(value)
	if err != nil || d < 0 {
		return nil
	}
	return shared.Ptr(int(d/time.Minute) + boolInt(d%time.Minute > 0))
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
