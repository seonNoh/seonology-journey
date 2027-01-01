package application

import (
	"context"
	"errors"
	"math"
	"strings"
	"sync"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

func (s *Service) observe(provider, outcome string) {
	if s.ObserveProvider != nil {
		s.ObserveProvider(provider, outcome)
	}
}

func providerError(err error) error {
	if err == nil || errors.Is(err, domain.ErrValidation) || errors.Is(err, domain.ErrRateLimited) ||
		errors.Is(err, domain.ErrNotFound) || errors.Is(err, domain.ErrForbidden) {
		return err
	}
	return domain.ErrProviderUnavailable
}

func (s *Service) SearchTransitRoutes(ctx context.Context, q ports.TransitSearchQuery) (ports.Page[domain.TransitRoute], error) {
	if q.CountryCode != domain.CountryKR && q.CountryCode != domain.CountryJP || !q.Origin.Valid() || !q.Destination.Valid() {
		return ports.Page[domain.TransitRoute]{}, domain.ErrValidation
	}
	for _, mode := range q.Modes {
		if !mode.Valid() {
			return ports.Page[domain.TransitRoute]{}, domain.ErrValidation
		}
	}
	result, err := providerCall(ctx, s, "transit.routes", func(ctx context.Context) (ports.Page[domain.TransitRoute], error) {
		return s.Transit.SearchRoutes(ctx, q)
	})
	return result, providerError(err)
}

func validPlaceSearch(q ports.PlaceSearchQuery) bool {
	return strings.TrimSpace(q.Query) != "" && (q.CountryCode == nil || q.CountryCode.Valid())
}

func (s *Service) SearchStations(ctx context.Context, q ports.PlaceSearchQuery) (ports.Page[domain.Station], error) {
	if !validPlaceSearch(q) {
		return ports.Page[domain.Station]{}, domain.ErrValidation
	}
	result, err := providerCall(ctx, s, "transit.stations", func(ctx context.Context) (ports.Page[domain.Station], error) {
		return s.Transit.SearchStations(ctx, q)
	})
	return result, providerError(err)
}

func (s *Service) SearchLodging(ctx context.Context, q ports.PlaceSearchQuery) (ports.Page[domain.LodgingCandidate], error) {
	if !validPlaceSearch(q) {
		return ports.Page[domain.LodgingCandidate]{}, domain.ErrValidation
	}
	result, err := providerCall(ctx, s, "lodging", func(ctx context.Context) (ports.Page[domain.LodgingCandidate], error) {
		return s.Lodging.SearchLodging(ctx, q)
	})
	return result, providerError(err)
}

func (s *Service) SearchPlaces(ctx context.Context, q ports.PlaceSearchQuery) (ports.Page[domain.Place], error) {
	if !validPlaceSearch(q) {
		return ports.Page[domain.Place]{}, domain.ErrValidation
	}
	result, err := providerCall(ctx, s, "places", func(ctx context.Context) (ports.Page[domain.Place], error) { return s.Places.SearchPlaces(ctx, q) })
	return result, providerError(err)
}

func (s *Service) GetHereContext(ctx context.Context, _ string, tripID domain.ID, point domain.Point) (domain.HereContext, error) {
	result := domain.HereContext{NearbyCards: []domain.NearbyCard{}}
	if !point.Valid() {
		return result, domain.ErrValidation
	}
	trip, err := s.Trips.Get(ctx, tripID)
	if err != nil {
		return result, err
	}
	if trip.Status != domain.TripOngoing {
		return result, nil
	}
	local, err := time.LoadLocation(trip.Timezone)
	if err != nil {
		return result, err
	}
	at := now()
	days, err := s.Days.ListByTrip(ctx, tripID)
	if err != nil {
		return result, err
	}
	var today *domain.ID
	for _, day := range days {
		if string(day.TravelDate) == at.In(local).Format(time.DateOnly) {
			today = &day.ID
			break
		}
	}
	nearby, err := s.Cards.ListNearby(ctx, tripID, ports.NearbyCardQuery{Point: point})
	if err != nil {
		return result, err
	}
	for _, item := range nearby {
		card := item.Card
		onDay := today != nil && card.DayID != nil && *today == *card.DayID
		if card.Status != domain.CardCompleted && card.Status != domain.CardSkipped &&
			(onDay || card.Category == domain.CategoryVisitCandidate) && item.DistanceM <= float64(card.GeofenceRadiusM) {
			result.NearbyCards = append(result.NearbyCards, item)
		}
		if result.ReservationBriefing == nil && onDay && item.DistanceM <= 200 &&
			(card.Category == domain.CategoryLodging || (card.Category == domain.CategoryDining && card.BookingRef != nil)) {
			briefing, err := s.reservation(ctx, tripID, card)
			if err != nil {
				return result, err
			}
			result.ReservationBriefing = &briefing
		}
	}
	query := ports.CardListQuery{}
	var next *domain.PlanCard
	for {
		page, err := s.Cards.List(ctx, tripID, query)
		if err != nil {
			return result, err
		}
		for _, card := range page.Items {
			if card.StartAt == nil || card.StartAt.Before(at.Add(30*time.Minute)) || card.StartAt.After(at.Add(90*time.Minute)) ||
				card.Status == domain.CardCompleted || card.Status == domain.CardSkipped ||
				(card.Category != domain.CategoryTransit && (card.Category != domain.CategorySchedule || card.BookingRef == nil)) {
				continue
			}
			if next == nil || card.StartAt.Before(*next.StartAt) {
				next = &card
			}
		}
		if page.NextCursor == nil {
			break
		}
		query.Cursor = page.NextCursor
	}
	if next != nil {
		departure := &domain.DepartureContext{Card: *next, LeaveAt: *next.StartAt}
		if next.Geom != nil && next.CountryCode != nil {
			route, err := s.departureRoute(ctx, *next, point)
			if err == nil && route != nil {
				departure.Route = route
				if route.DurationMin != nil {
					departure.LeaveAt = next.StartAt.Add(-time.Duration(*route.DurationMin) * time.Minute)
				}
			}
		}
		result.NextDeparture = departure
	}
	return result, nil
}

const (
	routeReuseTime   = 5 * time.Minute
	routeReuseMeters = 200
	kakaoRoutes      = "kakao_mobility"
)

type cachedRoute struct {
	cardVersion int
	origin      domain.Point
	at          time.Time
	route       *domain.TransitRoute
}

// routeCache는 카드마다 마지막으로 찾은 경로를 보관한다.
type routeCache struct {
	mu    sync.RWMutex
	items map[domain.ID]cachedRoute
}

// find는 카드가 그대로이고 5분, 200m 안에서 다시 찾는 경우에만 앞의 결과를 준다.
func (c *routeCache) find(card domain.PlanCard, origin domain.Point, at time.Time) (*domain.TransitRoute, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	entry, ok := c.items[card.ID]
	if !ok || entry.cardVersion != card.Version || at.Sub(entry.at) > routeReuseTime || distanceMeters(entry.origin, origin) > routeReuseMeters {
		return nil, false
	}
	return entry.route, true
}

func (c *routeCache) save(card domain.PlanCard, origin domain.Point, at time.Time, route *domain.TransitRoute) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for id, entry := range c.items {
		if at.Sub(entry.at) > routeReuseTime {
			delete(c.items, id)
		}
	}
	if c.items == nil {
		c.items = make(map[domain.ID]cachedRoute)
	}
	c.items[card.ID] = cachedRoute{cardVersion: card.Version, origin: origin, at: at, route: route}
}

// departureRoute는 카드까지 가는 첫 번째 경로이다. 경로가 없으면 nil이다.
func (s *Service) departureRoute(ctx context.Context, card domain.PlanCard, origin domain.Point) (*domain.TransitRoute, error) {
	if route, ok := s.routes.find(card, origin, now()); ok {
		return route, nil
	}
	routes, err := s.SearchTransitRoutes(ctx, ports.TransitSearchQuery{CountryCode: *card.CountryCode, Origin: origin, Destination: *card.Geom, Traffic: true})
	if err != nil {
		return nil, err
	}
	var route *domain.TransitRoute
	if len(routes.Items) > 0 {
		route = &routes.Items[0]
	}
	// 카카오 약관에 따라 카카오 경로는 메모리에도 남기지 않는다.
	if route == nil || route.Provider != kakaoRoutes {
		s.routes.save(card, origin, now(), route)
	}
	return route, nil
}

// distanceMeters는 두 지점 사이의 하버사인 거리이다.
func distanceMeters(a, b domain.Point) float64 {
	const earthRadius, radian = 6371000, math.Pi / 180
	lat, lng := math.Sin((b.Lat-a.Lat)*radian/2), math.Sin((b.Lng-a.Lng)*radian/2)
	h := lat*lat + math.Cos(a.Lat*radian)*math.Cos(b.Lat*radian)*lng*lng
	return 2 * earthRadius * math.Asin(math.Sqrt(min(1, h)))
}

func (s *Service) reservation(ctx context.Context, tripID domain.ID, card domain.PlanCard) (domain.ReservationBriefing, error) {
	result := domain.ReservationBriefing{Card: card, VoucherMediaIDs: []domain.ID{}}
	kind := domain.MediaVoucher
	query := ports.MediaListQuery{TripID: &tripID, CardID: &card.ID, MediaType: &kind}
	for {
		page, err := s.Media.List(ctx, query, nil)
		if err != nil {
			return result, err
		}
		for _, item := range page.Items {
			result.VoucherMediaIDs = append(result.VoucherMediaIDs, item.ID)
		}
		if page.NextCursor == nil {
			return result, nil
		}
		query.Cursor = page.NextCursor
	}
}
