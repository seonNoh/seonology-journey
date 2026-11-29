package transit

import (
	"context"
	"errors"
	"math"
	"strconv"
	"strings"

	shared "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

var (
	ErrNotConfigured = shared.ErrNotConfigured
	ErrShortDistance = errors.New("ODsay: walking distance")
)

type RouteSearcher interface {
	SearchRoutes(context.Context, ports.TransitSearchQuery) (ports.Page[domain.TransitRoute], error)
}

type StationSearcher interface {
	SearchStations(context.Context, ports.PlaceSearchQuery) (ports.Page[domain.Station], error)
}

type CountryResolver interface {
	CountryAt(context.Context, domain.Point) (domain.CountryCode, error)
}

type CountryTransitRouterConfig struct {
	Countries                                              CountryResolver
	KoreaTransit, KoreaDrive, JapanTransit, JapanDriveWalk RouteSearcher
	KoreaWalk                                              RouteSearcher // TMAP pedestrian routes and ODsay short-distance fallback.
	KoreaStations, JapanStations                           StationSearcher
	JapanRealtime                                          *OdptRealtimeAdapter
}

func (cfg CountryTransitRouterConfig) Validate() error {
	if cfg.Countries == nil {
		return ErrNotConfigured
	}
	return nil
}

type CountryTransitRouter struct{ cfg CountryTransitRouterConfig }

var _ ports.TransitPort = (*CountryTransitRouter)(nil)

func NewCountryTransitRouter(cfg CountryTransitRouterConfig) (*CountryTransitRouter, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &CountryTransitRouter{cfg}, nil
}

func (r *CountryTransitRouter) SearchRoutes(ctx context.Context, q ports.TransitSearchQuery) (ports.Page[domain.TransitRoute], error) {
	if !q.Origin.Valid() || !q.Destination.Valid() {
		return ports.Page[domain.TransitRoute]{}, domain.ErrValidation
	}
	origin, err := r.cfg.Countries.CountryAt(ctx, q.Origin)
	if err != nil {
		return ports.Page[domain.TransitRoute]{}, err
	}
	destination, err := r.cfg.Countries.CountryAt(ctx, q.Destination)
	if err != nil {
		return ports.Page[domain.TransitRoute]{}, err
	}
	return r.SearchRoutesBetweenCountries(ctx, q, origin, destination)
}

func (r *CountryTransitRouter) SearchRoutesBetweenCountries(ctx context.Context, q ports.TransitSearchQuery, origin, destination domain.CountryCode) (ports.Page[domain.TransitRoute], error) {
	var routes ports.Page[domain.TransitRoute]
	if !q.Origin.Valid() || !q.Destination.Valid() {
		return routes, domain.ErrValidation
	}
	if origin != destination || (origin != domain.CountryKR && origin != domain.CountryJP) || (q.CountryCode != "" && q.CountryCode != origin) {
		return routes, shared.ErrUnavailable
	}
	q.CountryCode = origin
	if len(q.Modes) == 0 {
		if origin == domain.CountryKR {
			return r.koreaTransit(ctx, q, true)
		}
		return searchRoutes(ctx, r.cfg.JapanTransit, q)
	}
	var failures []error
	seen := make(map[domain.TransitMode]bool)
	var public []domain.TransitMode
	for _, mode := range q.Modes {
		if !mode.Valid() {
			return routes, domain.ErrValidation
		}
		if seen[mode] {
			continue
		}
		seen[mode] = true
		if mode != domain.TransitWalk && mode != domain.TransitCar && mode != domain.TransitTaxi {
			public = append(public, mode)
			continue
		}
		request := q
		request.Modes = []domain.TransitMode{mode}
		next := r.cfg.JapanDriveWalk
		if origin == domain.CountryKR {
			next = r.cfg.KoreaDrive
			if mode == domain.TransitWalk {
				next = r.cfg.KoreaWalk
			}
		}
		page, err := searchRoutes(ctx, next, request)
		if err != nil {
			failures = append(failures, err)
		}
		routes.Items = append(routes.Items, page.Items...)
	}
	if len(public) != 0 {
		q.Modes = public
		var page ports.Page[domain.TransitRoute]
		var err error
		if origin == domain.CountryKR {
			page, err = r.koreaTransit(ctx, q, !seen[domain.TransitWalk])
		} else {
			page, err = searchRoutes(ctx, r.cfg.JapanTransit, q)
		}
		if err != nil {
			failures = append(failures, err)
		}
		routes.Items = append(routes.Items, page.Items...)
	}
	if len(routes.Items) == 0 {
		return routes, errors.Join(failures...)
	}
	return limitRoutes(routes, q.Limit), nil
}

func (r *CountryTransitRouter) koreaTransit(ctx context.Context, q ports.TransitSearchQuery, allowWalkFallback bool) (ports.Page[domain.TransitRoute], error) {
	out, err := searchRoutes(ctx, r.cfg.KoreaTransit, q)
	if !errors.Is(err, ErrShortDistance) {
		return out, err
	}
	if !allowWalkFallback {
		return out, nil
	}
	q.Modes = []domain.TransitMode{domain.TransitWalk}
	return searchRoutes(ctx, r.cfg.KoreaWalk, q)
}

func searchRoutes(ctx context.Context, a RouteSearcher, q ports.TransitSearchQuery) (ports.Page[domain.TransitRoute], error) {
	if a == nil {
		return ports.Page[domain.TransitRoute]{}, shared.ErrUnavailable
	}
	return a.SearchRoutes(ctx, q)
}

func (r *CountryTransitRouter) SearchStations(ctx context.Context, q ports.PlaceSearchQuery) (ports.Page[domain.Station], error) {
	if q.CountryCode != nil {
		switch {
		case *q.CountryCode == domain.CountryKR && r.cfg.KoreaStations != nil:
			return r.cfg.KoreaStations.SearchStations(ctx, q)
		case *q.CountryCode == domain.CountryJP && r.cfg.JapanStations != nil:
			return r.cfg.JapanStations.SearchStations(ctx, q)
		}
	}
	return ports.Page[domain.Station]{}, shared.ErrUnavailable
}

func (r *CountryTransitRouter) GetRealtimeStatus(ctx context.Context, q ports.RealtimeStatusQuery) (ports.RealtimeStatus, error) {
	out, err := r.GetRealtimeWithAttribution(ctx, q)
	return out.RealtimeStatus, err
}

func (r *CountryTransitRouter) GetRealtimeWithAttribution(ctx context.Context, q ports.RealtimeStatusQuery) (RealtimeWithAttribution, error) {
	if q.CountryCode != domain.CountryJP || r.cfg.JapanRealtime == nil || (q.Provider != "" && q.Provider != "odpt") {
		return RealtimeWithAttribution{}, shared.ErrUnavailable
	}
	return r.cfg.JapanRealtime.GetRealtimeWithAttribution(ctx, q)
}

func limitRoutes(page ports.Page[domain.TransitRoute], limit *int) ports.Page[domain.TransitRoute] {
	if limit != nil && *limit >= 0 && *limit < len(page.Items) {
		page.Items = page.Items[:*limit]
	}
	return page
}

func singleMode(q ports.TransitSearchQuery, fallback domain.TransitMode) (domain.TransitMode, error) {
	if !q.Origin.Valid() || !q.Destination.Valid() || len(q.Modes) > 1 {
		return "", domain.ErrValidation
	}
	if len(q.Modes) == 1 {
		return q.Modes[0], nil
	}
	return fallback, nil
}

func decimal(v float64) string         { return strconv.FormatFloat(v, 'f', -1, 64) }
func pointParam(p domain.Point) string { return decimal(p.Lng) + "," + decimal(p.Lat) }
func minutes(seconds int) int          { return (seconds + 59) / 60 }

func polyline(points []domain.Point) *string {
	if len(points) == 0 {
		return nil
	}
	var line strings.Builder
	var lat, lng int64
	var previous *domain.Point
	for _, point := range points {
		if !point.Valid() || (previous != nil && *previous == point) {
			continue
		}
		y, x := int64(math.Round(point.Lat*1e5)), int64(math.Round(point.Lng*1e5))
		writeDelta(&line, y-lat)
		writeDelta(&line, x-lng)
		lat, lng = y, x
		previous = &point
	}
	return shared.Text(line.String())
}

func writeDelta(line *strings.Builder, v int64) {
	n := uint64((v << 1) ^ (v >> 63))
	for n >= 0x20 {
		line.WriteByte(byte((n&0x1f)|0x20) + 63)
		n >>= 5
	}
	line.WriteByte(byte(n) + 63)
}

func station(id, name string, p *domain.Point) *domain.Station {
	if id == "" && name == "" && p == nil {
		return nil
	}
	return &domain.Station{ID: id, Provider: "odsay", Name: name, NameLocal: shared.Text(name), CountryCode: domain.CountryKR, Geom: p}
}
