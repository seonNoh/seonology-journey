package transit

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	shared "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const (
	tmapProvider = "tmap"
	tmapRouteTTL = 24 * time.Hour
)

type TmapPedestrianConfig struct {
	HTTP   shared.HTTP
	AppKey string
}

func (cfg TmapPedestrianConfig) Validate() error {
	if strings.TrimSpace(cfg.AppKey) == "" || (cfg.HTTP.BaseURL != "" && !shared.HTTPURL(cfg.HTTP.BaseURL)) {
		return ErrNotConfigured
	}
	return nil
}

// TmapWalkingSummary contains the fields that may be written to a card.
type TmapWalkingSummary struct {
	DurationSeconds int `json:"duration_seconds"`
	DistanceMeters  int `json:"distance_meters"`
}

// TmapPedestrianRoute includes the shape for live display and the expiring provider cache.
type TmapPedestrianRoute struct {
	Summary  TmapWalkingSummary `json:"summary"`
	Polyline *string            `json:"polyline"`
}

type TmapPedestrianAdapter struct {
	cfg   TmapPedestrianConfig
	cache shared.Cache
}

var _ RouteSearcher = (*TmapPedestrianAdapter)(nil)

func NewTmapPedestrianAdapter(cfg TmapPedestrianConfig, cache shared.Cache) (*TmapPedestrianAdapter, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if cache.Repository == nil {
		return nil, ErrNotConfigured
	}
	cfg.HTTP = cfg.HTTP.WithDefault("https://apis.openapi.sk.com")
	return &TmapPedestrianAdapter{cfg: cfg, cache: cache}, nil
}

func (a *TmapPedestrianAdapter) SearchRoutes(ctx context.Context, q ports.TransitSearchQuery) (ports.Page[domain.TransitRoute], error) {
	var page ports.Page[domain.TransitRoute]
	route, err := a.SearchWalkingRoute(ctx, q)
	if err != nil {
		return page, err
	}
	duration := minutes(route.Summary.DurationSeconds)
	page.Items = []domain.TransitRoute{{
		Provider:    tmapProvider,
		DurationMin: &duration,
		DistanceM:   &route.Summary.DistanceMeters,
		Polyline:    route.Polyline,
		Segments:    []domain.TransitSegment{{Mode: domain.TransitWalk, DurationMin: &duration}},
	}}
	return limitRoutes(page, q.Limit), nil
}

func (a *TmapPedestrianAdapter) SearchWalkingRoute(ctx context.Context, q ports.TransitSearchQuery) (TmapPedestrianRoute, error) {
	mode, err := singleMode(q, domain.TransitWalk)
	if err != nil {
		return TmapPedestrianRoute{}, err
	}
	if q.CountryCode != domain.CountryKR || mode != domain.TransitWalk {
		return TmapPedestrianRoute{}, shared.ErrUnavailable
	}
	key := [2]domain.Point{q.Origin, q.Destination}
	return shared.Cached(ctx, a.cache, tmapProvider, "pedestrian", key, tmapRouteTTL, func() (TmapPedestrianRoute, error) {
		const wgs84 = "WGS84GEO"
		input := tmapPedestrianRequest{
			StartX: q.Origin.Lng, StartY: q.Origin.Lat, EndX: q.Destination.Lng, EndY: q.Destination.Lat,
			StartName: url.PathEscape("출발"), EndName: url.PathEscape("도착"),
			RequestCoordType: wgs84, ResponseCoordType: wgs84,
		}
		headers := make(http.Header)
		headers.Set("appKey", a.cfg.AppKey)
		headers.Set("Accept", "application/json")
		raw, err := a.cfg.HTTP.Do(ctx, http.MethodPost, "/tmap/routes/pedestrian", url.Values{"version": {"1"}}, headers, input)
		if err != nil {
			return TmapPedestrianRoute{}, err
		}
		return decodeTmapPedestrianRoute(raw)
	})
}

type tmapPedestrianRequest struct {
	StartX            float64 `json:"startX"`
	StartY            float64 `json:"startY"`
	EndX              float64 `json:"endX"`
	EndY              float64 `json:"endY"`
	StartName         string  `json:"startName"`
	EndName           string  `json:"endName"`
	RequestCoordType  string  `json:"reqCoordType"`
	ResponseCoordType string  `json:"resCoordType"`
}

func decodeTmapPedestrianRoute(raw []byte) (TmapPedestrianRoute, error) {
	var response struct {
		Type     string `json:"type"`
		Features []struct {
			Geometry struct {
				Type        string          `json:"type"`
				Coordinates json.RawMessage `json:"coordinates"`
			} `json:"geometry"`
			Properties struct {
				PointType     string `json:"pointType"`
				TotalTime     *int   `json:"totalTime"`
				TotalDistance *int   `json:"totalDistance"`
				LineIndex     int    `json:"lineIndex"`
			} `json:"properties"`
		} `json:"features"`
	}
	if err := json.Unmarshal(raw, &response); err != nil || response.Type != "FeatureCollection" {
		return TmapPedestrianRoute{}, shared.ErrUnavailable
	}
	type line struct {
		index       int
		coordinates json.RawMessage
	}
	var lines []line
	var summary *TmapWalkingSummary
	for _, feature := range response.Features {
		props := feature.Properties
		switch feature.Geometry.Type {
		case "Point":
			if props.PointType == "SP" && props.TotalTime != nil && props.TotalDistance != nil &&
				*props.TotalTime >= 0 && *props.TotalDistance >= 0 {
				summary = &TmapWalkingSummary{DurationSeconds: *props.TotalTime, DistanceMeters: *props.TotalDistance}
			}
		case "LineString":
			lines = append(lines, line{index: props.LineIndex, coordinates: feature.Geometry.Coordinates})
		}
	}
	if summary == nil {
		return TmapPedestrianRoute{}, shared.ErrUnavailable
	}
	sort.SliceStable(lines, func(i, j int) bool { return lines[i].index < lines[j].index })
	var points []domain.Point
	for _, segment := range lines {
		var coordinates [][]float64
		if err := json.Unmarshal(segment.coordinates, &coordinates); err != nil || len(coordinates) < 2 {
			return TmapPedestrianRoute{}, shared.ErrUnavailable
		}
		for _, coords := range coordinates {
			if len(coords) != 2 {
				return TmapPedestrianRoute{}, shared.ErrUnavailable
			}
			point := domain.Point{Lat: coords[1], Lng: coords[0]}
			if !point.Valid() {
				return TmapPedestrianRoute{}, shared.ErrUnavailable
			}
			points = append(points, point)
		}
	}
	if len(points) < 2 {
		return TmapPedestrianRoute{}, shared.ErrUnavailable
	}
	return TmapPedestrianRoute{Summary: *summary, Polyline: polyline(points)}, nil
}
