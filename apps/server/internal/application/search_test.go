package application

import (
	"context"
	"testing"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type recordingTransit struct {
	ports.TransitPort
	provider string
	queries  []ports.TransitSearchQuery
}

func (r *recordingTransit) SearchRoutes(_ context.Context, q ports.TransitSearchQuery) (ports.Page[domain.TransitRoute], error) {
	r.queries = append(r.queries, q)
	return ports.Page[domain.TransitRoute]{Items: []domain.TransitRoute{{Provider: r.provider}}}, nil
}

func TestDepartureRouteTrafficAndKakao(t *testing.T) {
	country, origin := domain.CountryKR, domain.Point{Lat: 37.5, Lng: 127}
	for _, tc := range []struct {
		provider string
		calls    int
	}{{"kakao_mobility", 2}, {"odsay", 1}} {
		s, m, _ := defectService(t)
		transit := &recordingTransit{provider: tc.provider}
		s.Transit = transit
		card := addCard(t, m, nil)
		card.CountryCode, card.Geom = &country, &domain.Point{Lat: 37.6, Lng: 127.1}
		for range 2 {
			route, err := s.departureRoute(t.Context(), card, origin)
			noError(t, err)
			if route.Provider != tc.provider {
				t.Fatalf("route = %+v", route)
			}
		}
		if len(transit.queries) != tc.calls || !transit.queries[0].Traffic || (tc.calls == 2) != (len(s.routes.items) == 0) {
			t.Errorf("%s: calls=%d traffic=%t stored=%d", tc.provider, len(transit.queries), transit.queries[0].Traffic, len(s.routes.items))
		}
	}
	s, _, _ := defectService(t)
	transit := &recordingTransit{}
	s.Transit = transit
	_, err := s.SearchTransitRoutes(t.Context(), ports.TransitSearchQuery{CountryCode: country, Origin: origin, Destination: origin})
	noError(t, err)
	if transit.queries[0].Traffic {
		t.Fatal("search requested live traffic")
	}
}
