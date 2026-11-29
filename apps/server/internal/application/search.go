package application

import (
	"context"
	"errors"
	"strings"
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
			routes, err := s.SearchTransitRoutes(ctx, ports.TransitSearchQuery{CountryCode: *next.CountryCode, Origin: point, Destination: *next.Geom})
			if err == nil && len(routes.Items) > 0 {
				route := routes.Items[0]
				departure.Route = &route
				if route.DurationMin != nil {
					departure.LeaveAt = next.StartAt.Add(-time.Duration(*route.DurationMin) * time.Minute)
				}
			}
		}
		result.NextDeparture = departure
	}
	return result, nil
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
