package transit

import (
	"context"
	"net/http"
	"net/url"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places"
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
	// 카카오 약관에 따라 경로를 저장하지 않는다.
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
	err = a.cfg.HTTP.Request(ctx, http.MethodGet, path, params, http.Header{"Authorization": {"KakaoAK " + a.cfg.APIKey}, "Content-Type": {"application/json"}}, nil, &out)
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
}

type GoogleRoutesDriveWalkConfig struct {
	HTTP   shared.HTTP
	APIKey string
	// Budget은 여러 곳 이동 시간의 하루 한도이다. nil이면 세지 않는다.
	Budget *places.GoogleBudget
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

func googleWaypoint(p domain.Point) map[string]any {
	return map[string]any{"location": map[string]any{"latLng": map[string]float64{"latitude": p.Lat, "longitude": p.Lng}}}
}

func googleTravelMode(mode domain.TransitMode) (string, error) {
	switch mode {
	case domain.TransitWalk:
		return "WALK", nil
	case domain.TransitCar, domain.TransitTaxi:
		return "DRIVE", nil
	default:
		return "", shared.ErrUnavailable
	}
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
	travelMode, err := googleTravelMode(mode)
	if err != nil {
		return page, err
	}
	input := map[string]any{"origin": googleWaypoint(q.Origin), "destination": googleWaypoint(q.Destination), "travelMode": travelMode}
	if travelMode == "DRIVE" {
		input["routingPreference"] = "TRAFFIC_UNAWARE"
		if q.Traffic {
			input["routingPreference"] = "TRAFFIC_AWARE"
			// Google은 출발 시각을 교통 반영 요청에만 쓰라고 안내하고, 운전 경로에 지난 시각을 받지 않는다.
			if q.DepartureAt != nil && q.DepartureAt.After(time.Now()) {
				input["departureTime"] = q.DepartureAt.UTC()
			}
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

// maxMatrixDestinations는 한 번에 물을 수 있는 도착지 수이다.
const maxMatrixDestinations = 20

// ComputeRouteMatrix는 도착지 순서대로 이동 시간을 돌려준다. 교통을 반영하지 않는 등급으로 묻고, 결과는 저장하지 않는다.
// 하루 한도는 요청 수가 아니라 도착지 수만큼 줄어든다.
func (a *GoogleRoutesDriveWalkAdapter) ComputeRouteMatrix(ctx context.Context, q ports.RouteMatrixQuery) ([]ports.RouteMatrixElement, error) {
	if !q.Origin.Valid() || len(q.Destinations) == 0 || len(q.Destinations) > maxMatrixDestinations {
		return nil, domain.ErrValidation
	}
	destinations := make([]any, len(q.Destinations))
	for i, point := range q.Destinations {
		if !point.Valid() {
			return nil, domain.ErrValidation
		}
		destinations[i] = map[string]any{"waypoint": googleWaypoint(point)}
	}
	if q.CountryCode != domain.CountryJP {
		return nil, shared.ErrUnavailable
	}
	travelMode, err := googleTravelMode(q.Mode)
	if err != nil {
		return nil, err
	}
	if err := a.cfg.Budget.Take(ctx, places.GoogleMatrix, len(destinations)); err != nil {
		return nil, err
	}
	input := map[string]any{"origins": []any{map[string]any{"waypoint": googleWaypoint(q.Origin)}}, "destinations": destinations, "travelMode": travelMode}
	if travelMode == "DRIVE" {
		input["routingPreference"] = "TRAFFIC_UNAWARE"
	}
	// status를 빼면 실패한 도착지도 정상으로 보인다.
	headers := http.Header{"X-Goog-Api-Key": {a.cfg.APIKey}, "X-Goog-Fieldmask": {"originIndex,destinationIndex,status,condition,distanceMeters,duration"}}
	var out []struct {
		DestinationIndex int
		Status           struct{ Code int }
		Condition        string
		DistanceMeters   int
		Duration         string
	}
	if err := a.cfg.HTTP.Request(ctx, http.MethodPost, "/distanceMatrix/v2:computeRouteMatrix", nil, headers, input, &out); err != nil {
		return nil, err
	}
	result := make([]ports.RouteMatrixElement, len(destinations))
	for _, item := range out {
		if item.DestinationIndex < 0 || item.DestinationIndex >= len(result) {
			return nil, shared.ErrUnavailable
		}
		if item.Status.Code != 0 || item.Condition != "ROUTE_EXISTS" {
			continue
		}
		result[item.DestinationIndex] = ports.RouteMatrixElement{DurationMin: durationMinutes(item.Duration), DistanceM: shared.Ptr(item.DistanceMeters)}
	}
	return result, nil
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
