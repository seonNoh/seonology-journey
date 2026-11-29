package transit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"
	"unicode/utf8"

	shared "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const odsayProvider = "odsay"

var kst = time.FixedZone("KST", 9*3600)

type ODsayQuota interface {
	Take(ctx context.Context, day string, limit int) error
}

type ODsayTransitConfig struct {
	HTTP   shared.HTTP
	APIKey string
	Quota  ODsayQuota
	Walk   RouteSearcher
}

func (cfg ODsayTransitConfig) Validate() error {
	if cfg.APIKey == "" || (cfg.HTTP.BaseURL != "" && !shared.HTTPURL(cfg.HTTP.BaseURL)) {
		return ErrNotConfigured
	}
	return nil
}

type ODsayTransitAdapter struct {
	cfg   ODsayTransitConfig
	cache shared.Cache
}

func NewODsayTransitAdapter(cfg ODsayTransitConfig, cache shared.Cache) (*ODsayTransitAdapter, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	cfg.HTTP = cfg.HTTP.WithDefault("https://api.odsay.com")
	if cfg.Quota == nil {
		cfg.Quota = &localODsayQuota{}
	}
	return &ODsayTransitAdapter{cfg, cache}, nil
}

type localODsayQuota struct {
	mu    sync.Mutex
	day   string
	calls int
}

func (q *localODsayQuota) Take(ctx context.Context, day string, limit int) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if day > q.day {
		q.day = day
		q.calls = 0
	}
	if q.calls >= limit {
		return shared.ErrRateLimited
	}
	q.calls++
	return nil
}

func odsayRequest[T any](ctx context.Context, a *ODsayTransitAdapter, operation string, params url.Values, ttl time.Duration) (T, error) {
	return shared.Cached(ctx, a.cache, odsayProvider, operation, params.Encode(), ttl, func() (T, error) {
		var out struct {
			Error  json.RawMessage
			Result T
		}
		if err := a.cfg.Quota.Take(ctx, a.cache.Time().In(kst).Format(time.DateOnly), 30); err != nil {
			return out.Result, err
		}
		params.Set("apiKey", a.cfg.APIKey)
		params.Set("output", "json")
		params.Set("lang", "0")
		err := a.cfg.HTTP.Request(ctx, http.MethodGet, "/v1/api/"+operation, params, nil, nil, &out)
		if err != nil {
			return out.Result, err
		}
		return out.Result, odsayError(out.Error)
	})
}

func odsayError(raw json.RawMessage) error {
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil
	}
	type fault struct{ Code scalar }
	var faults []fault
	if raw[0] == '{' {
		var f fault
		if json.Unmarshal(raw, &f) != nil {
			return shared.ErrUnavailable
		}
		faults = []fault{f}
	} else if json.Unmarshal(raw, &faults) != nil {
		return shared.ErrUnavailable
	}
	for _, f := range faults {
		switch f.Code {
		case "-98":
			return ErrShortDistance
		case "-99", "3", "4", "5":
			return domain.ErrNotFound
		case "-8", "-9":
			return domain.ErrValidation
		default:
			return shared.ErrUnavailable
		}
	}
	return nil
}

type scalar string

func (n *scalar) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '"' {
		var value string
		if err := json.Unmarshal(data, &value); err != nil {
			return err
		}
		*n = scalar(value)
	} else if !bytes.Equal(data, []byte("null")) {
		*n = scalar(data)
	}
	return nil
}
func (n scalar) point(y scalar) *domain.Point {
	xv, xe := strconv.ParseFloat(string(n), 64)
	yv, ye := strconv.ParseFloat(string(y), 64)
	p := domain.Point{Lng: xv, Lat: yv}
	if xe != nil || ye != nil || !p.Valid() {
		return nil
	}
	return &p
}

type odsayStop struct {
	StationID   scalar
	StationName string
	X, Y        scalar
}
type odsayLane struct{ Name, BusNo string }
type odsayLanes []odsayLane

func (l *odsayLanes) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '{' {
		var lane odsayLane
		if err := json.Unmarshal(data, &lane); err != nil {
			return err
		}
		*l = []odsayLane{lane}
		return nil
	}
	var lanes []odsayLane
	if err := json.Unmarshal(data, &lanes); err != nil {
		return err
	}
	*l = lanes
	return nil
}

type odsayPath struct {
	Info struct {
		MapObj                                            string
		TotalTime                                         int
		TotalDistance                                     *float64
		Payment, TotalPayment                             *int64
		BusTransitCount, SubwayTransitCount, TransitCount int
	}
	SubPath []struct {
		TrafficType, SectionTime                   int
		StartID, EndID, StartX, StartY, EndX, EndY scalar
		StartName, EndName                         string
		Payment                                    *int64
		Lane                                       odsayLanes
		PassStopList                               struct{ Stations []odsayStop }
	}
}
type odsayPathResponse struct {
	SearchType int
	Path       []odsayPath
}
type odsayLaneResponse struct {
	Lane []struct {
		Section []struct{ GraphPos []struct{ X, Y scalar } }
	}
}

type ODsayRoute struct {
	domain.TransitRoute
	TotalFare          *domain.Amount
	SegmentFares       []*domain.Amount
	ViaStops           [][]domain.Station
	ConnectorPolylines [2]*string
}

type odsayMappedRoute struct {
	ODsayRoute
	points    []domain.Point
	boardings int
}

func (a *ODsayTransitAdapter) SearchRoutes(ctx context.Context, q ports.TransitSearchQuery) (ports.Page[domain.TransitRoute], error) {
	items, err := a.SearchRoutesWithDetails(ctx, q)
	page := ports.Page[domain.TransitRoute]{Items: make([]domain.TransitRoute, 0, len(items))}
	for _, route := range items {
		page.Items = append(page.Items, route.TransitRoute)
	}
	return page, err
}

func (a *ODsayTransitAdapter) SearchRoutesWithDetails(ctx context.Context, q ports.TransitSearchQuery) ([]ODsayRoute, error) {
	if q.CountryCode != domain.CountryKR {
		return nil, shared.ErrUnavailable
	}
	if !q.Origin.Valid() || !q.Destination.Valid() {
		return nil, domain.ErrValidation
	}
	result, err := a.path(ctx, q.Origin, q.Destination, "", q.Modes)
	if errors.Is(err, domain.ErrNotFound) {
		return []ODsayRoute{}, nil
	}
	if err != nil {
		return nil, err
	}
	var out []ODsayRoute
	for _, p := range result.Path {
		intercity := result.SearchType == 1 || result.SearchType == 2
		mapped, err := a.mapRoute(ctx, p, intercity)
		if err != nil {
			return nil, err
		}
		if !hasRequestedMode(mapped.Segments, q.Modes) {
			continue
		}
		if intercity {
			mapped, err = a.connect(ctx, q, mapped)
			if err != nil {
				return nil, err
			}
		}
		out = append(out, mapped.ODsayRoute)
		if q.Limit != nil && *q.Limit > 0 && len(out) >= *q.Limit {
			break
		}
	}
	return out, nil
}

func hasRequestedMode(segments []domain.TransitSegment, modes []domain.TransitMode) bool {
	if len(modes) == 0 {
		return true
	}
	for _, seg := range segments {
		for _, mode := range modes {
			if seg.Mode == mode {
				return true
			}
		}
	}
	return false
}

func (a *ODsayTransitAdapter) path(ctx context.Context, start, end domain.Point, searchType string, modes []domain.TransitMode) (odsayPathResponse, error) {
	params := url.Values{"SX": {decimal(start.Lng)}, "SY": {decimal(start.Lat)}, "EX": {decimal(end.Lng)}, "EY": {decimal(end.Lat)}}
	if searchType != "" {
		params.Set("SearchType", searchType)
	}
	if len(modes) == 1 {
		switch modes[0] {
		case domain.TransitSubway:
			params.Set("SearchPathType", "1")
		}
	}
	return odsayRequest[odsayPathResponse](ctx, a, "searchPubTransPathT", params, 30*time.Minute)
}

func (a *ODsayTransitAdapter) mapRoute(ctx context.Context, p odsayPath, intercity bool) (odsayMappedRoute, error) {
	out := odsayMappedRoute{ODsayRoute: ODsayRoute{TransitRoute: domain.TransitRoute{Provider: odsayProvider, DurationMin: shared.Ptr(p.Info.TotalTime)}}}
	if meters := p.Info.TotalDistance; meters != nil && *meters >= 0 && *meters <= math.MaxInt32 {
		out.DistanceM = shared.Ptr(int(math.Round(*meters)))
	}
	fare := p.Info.Payment
	out.boardings = p.Info.BusTransitCount + p.Info.SubwayTransitCount
	if intercity {
		fare = p.Info.TotalPayment
		out.boardings = p.Info.TransitCount
	}
	if fare != nil {
		out.TotalFare = shared.Ptr(domain.Amount(*fare * 100))
		out.Currency = shared.Ptr(domain.CurrencyKRW)
	}
	for _, s := range p.SubPath {
		mode := odsayMode(s.TrafficType)
		if mode == "" {
			return out, shared.ErrUnavailable
		}
		seg := domain.TransitSegment{Mode: mode, DurationMin: shared.Ptr(s.SectionTime),
			DepStation: station(string(s.StartID), s.StartName, s.StartX.point(s.StartY)), ArrStation: station(string(s.EndID), s.EndName, s.EndX.point(s.EndY))}
		if len(s.Lane) > 0 {
			seg.LineName = shared.Text(s.Lane[0].Name)
			if seg.LineName == nil {
				seg.LineName = shared.Text(s.Lane[0].BusNo)
			}
		}
		var stops []domain.Station
		for _, stop := range s.PassStopList.Stations {
			if value := station(string(stop.StationID), stop.StationName, stop.X.point(stop.Y)); value != nil {
				stops = append(stops, *value)
			}
		}
		out.ViaStops = append(out.ViaStops, stops)
		out.Segments = append(out.Segments, seg)
		var segmentFare *domain.Amount
		if s.Payment != nil {
			segmentFare = shared.Ptr(domain.Amount(*s.Payment * 100))
		}
		out.SegmentFares = append(out.SegmentFares, segmentFare)
	}
	out.TransferCount = shared.Ptr(max(0, out.boardings-1))
	if p.Info.MapObj != "" {
		res, err := odsayRequest[odsayLaneResponse](ctx, a, "loadLane", url.Values{"mapObject": {"0:0@" + p.Info.MapObj}}, 30*time.Minute)
		if err != nil {
			return out, err
		}
		for _, lane := range res.Lane {
			for _, section := range lane.Section {
				for _, pos := range section.GraphPos {
					if pt := pos.X.point(pos.Y); pt != nil {
						out.points = append(out.points, *pt)
					}
				}
			}
		}
		out.Polyline = polyline(out.points)
	}
	return out, nil
}

func odsayMode(trafficType int) domain.TransitMode {
	switch trafficType {
	case 1:
		return domain.TransitSubway
	case 2, 5, 6:
		return domain.TransitBus
	case 3:
		return domain.TransitWalk
	case 4:
		return domain.TransitRail
	case 7:
		return domain.TransitFlight
	default:
		return ""
	}
}

func (a *ODsayTransitAdapter) connect(ctx context.Context, q ports.TransitSearchQuery, middle odsayMappedRoute) (odsayMappedRoute, error) {
	if len(middle.Segments) == 0 {
		return middle, shared.ErrUnavailable
	}
	start, end := middle.Segments[0].DepStation, middle.Segments[len(middle.Segments)-1].ArrStation
	if start == nil || end == nil || start.Geom == nil || end.Geom == nil {
		return middle, shared.ErrUnavailable
	}
	before, err := a.connector(ctx, q, q.Origin, *start.Geom)
	if err != nil {
		return middle, err
	}
	after, err := a.connector(ctx, q, *end.Geom, q.Destination)
	if err != nil {
		return middle, err
	}
	middle.Segments = append(append(before.Segments, middle.Segments...), after.Segments...)
	middle.ViaStops = append(append(before.ViaStops, middle.ViaStops...), after.ViaStops...)
	middle.SegmentFares = append(append(before.SegmentFares, middle.SegmentFares...), after.SegmentFares...)
	middle.TransferCount = shared.Ptr(max(0, before.boardings+middle.boardings+after.boardings-1))
	middle.DurationMin = sumValues(before.DurationMin, middle.DurationMin, after.DurationMin)
	middle.TotalFare = sumValues(before.TotalFare, middle.TotalFare, after.TotalFare)
	// ODsay does not supply geometry for the intercity part. Keep each local shape
	// on its own segment so a line is not drawn straight between cities.
	middle.DistanceM = sumValues(before.DistanceM, middle.DistanceM, after.DistanceM)
	middle.Polyline = nil
	middle.ConnectorPolylines = [2]*string{before.Polyline, after.Polyline}
	return middle, nil
}

func sumValues[T ~int | ~int64](values ...*T) *T {
	var result *T
	for _, v := range values {
		if v == nil {
			return nil
		}
		if result == nil {
			result = new(T)
		}
		*result += *v
	}
	return result
}

func (a *ODsayTransitAdapter) connector(ctx context.Context, q ports.TransitSearchQuery, start, end domain.Point) (odsayMappedRoute, error) {
	if start == end {
		return odsayMappedRoute{ODsayRoute: ODsayRoute{TransitRoute: domain.TransitRoute{DurationMin: shared.Ptr(0), DistanceM: shared.Ptr(0)}, TotalFare: shared.Ptr(domain.Amount(0))}}, nil
	}
	res, err := a.path(ctx, start, end, "0", nil)
	if errors.Is(err, ErrShortDistance) {
		q.Origin, q.Destination, q.Modes = start, end, []domain.TransitMode{domain.TransitWalk}
		out, err := searchRoutes(ctx, a.cfg.Walk, q)
		if err != nil {
			return odsayMappedRoute{}, err
		}
		if len(out.Items) == 0 {
			return odsayMappedRoute{}, shared.ErrUnavailable
		}
		return odsayMappedRoute{ODsayRoute: ODsayRoute{TransitRoute: out.Items[0], TotalFare: shared.Ptr(domain.Amount(0)), ViaStops: make([][]domain.Station, len(out.Items[0].Segments)), SegmentFares: make([]*domain.Amount, len(out.Items[0].Segments))}}, nil
	}
	if err != nil {
		return odsayMappedRoute{}, err
	}
	if res.SearchType != 0 || len(res.Path) == 0 {
		return odsayMappedRoute{}, shared.ErrUnavailable
	}
	out, err := a.mapRoute(ctx, res.Path[0], false)
	if err == nil && out.Polyline != nil && len(out.Segments) == 1 {
		out.Segments[0].Polyline = out.Polyline
	}
	return out, err
}

func (a *ODsayTransitAdapter) SearchStations(ctx context.Context, q ports.PlaceSearchQuery) (ports.Page[domain.Station], error) {
	var page ports.Page[domain.Station]
	if utf8.RuneCountInString(q.Query) < 2 {
		return page, domain.ErrValidation
	}
	if q.CountryCode != nil && *q.CountryCode != domain.CountryKR {
		return page, shared.ErrUnavailable
	}
	params := url.Values{"stationName": {q.Query}, "stationClass": {"1:2:3:4:5:6:7"}}
	if q.Limit != nil {
		params.Set("displayCnt", strconv.Itoa(*q.Limit))
	}
	if q.Cursor != nil {
		params.Set("startNO", *q.Cursor)
	}
	type response struct {
		Station    []odsayStop
		TotalCount int
	}
	out, err := odsayRequest[response](ctx, a, "searchStation", params, 24*time.Hour)
	if errors.Is(err, domain.ErrNotFound) {
		return page, nil
	}
	if err != nil {
		return page, err
	}
	for _, s := range out.Station {
		if value := station(string(s.StationID), s.StationName, s.X.point(s.Y)); value != nil {
			page.Items = append(page.Items, *value)
		}
	}
	start := 1
	if q.Cursor != nil {
		if n, e := strconv.Atoi(*q.Cursor); e == nil && n > 0 {
			start = n
		}
	}
	if len(page.Items) > 0 && start+len(page.Items) <= out.TotalCount {
		page.NextCursor = shared.Ptr(strconv.Itoa(start + len(page.Items)))
	}
	return page, nil
}
