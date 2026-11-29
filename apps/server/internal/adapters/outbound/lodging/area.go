package lodging

import (
	"context"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/transit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type PlaceAreaResolver struct {
	Places    ports.PlacesPort
	Countries transit.CountryResolver
}

func (r PlaceAreaResolver) ResolveRakutenArea(ctx context.Context, query ports.PlaceSearchQuery) (RakutenArea, error) {
	if r.Places == nil {
		return RakutenArea{}, ErrNotConfigured
	}
	country, limit := domain.CountryJP, 5
	query.CountryCode, query.Cursor, query.Limit = &country, nil, &limit
	page, err := r.Places.SearchPlaces(ctx, query)
	if err != nil {
		return RakutenArea{}, err
	}
	for _, place := range page.Items {
		if place.Geom == nil {
			continue
		}
		if code, err := r.Countries.CountryAt(ctx, *place.Geom); err == nil && code == country {
			radius := 3.0
			return RakutenArea{Center: place.Geom, RadiusKM: &radius}, nil
		}
	}
	return RakutenArea{}, domain.ErrNotFound
}
