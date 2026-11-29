// Boundaries from Natural Earth Admin 0 Countries 1:10m v5.1.1 (public domain).
// https://www.naturalearthdata.com/downloads/10m-cultural-vectors/
// https://www.naturalearthdata.com/about/terms-of-use/
// KR and JP only, simplified by 0.0003° with topology preserved.
package transit

import (
	"context"
	_ "embed"
	"encoding/json"
	"math"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

//go:embed countries.json
var naturalEarthData []byte

type countryPolygon struct {
	rings                    [][][2]float64
	west, south, east, north float64
}

var naturalEarth = loadCountries()

func loadCountries() map[domain.CountryCode][]countryPolygon {
	var data map[domain.CountryCode][][][][2]float64
	if err := json.Unmarshal(naturalEarthData, &data); err != nil {
		panic(err)
	}
	countries := make(map[domain.CountryCode][]countryPolygon, len(data))
	for country, polygons := range data {
		for _, rings := range polygons {
			p := countryPolygon{rings: rings, west: 180, south: 90, east: -180, north: -90}
			for _, point := range rings[0] {
				p.west, p.east = min(p.west, point[0]), max(p.east, point[0])
				p.south, p.north = min(p.south, point[1]), max(p.north, point[1])
			}
			countries[country] = append(countries[country], p)
		}
	}
	return countries
}

type NaturalEarthCountries struct{}

func (NaturalEarthCountries) CountryAt(_ context.Context, point domain.Point) (domain.CountryCode, error) {
	if !point.Valid() {
		return "", domain.ErrValidation
	}
	for _, country := range []domain.CountryCode{domain.CountryKR, domain.CountryJP} {
		for _, poly := range naturalEarth[country] {
			if poly.contains(point) {
				return country, nil
			}
		}
	}
	return "", domain.ErrProviderUnavailable
}

func (p countryPolygon) contains(point domain.Point) bool {
	if point.Lng < p.west || point.Lng > p.east || point.Lat < p.south || point.Lat > p.north || !insideRing(point, p.rings[0]) {
		return false
	}
	for _, hole := range p.rings[1:] {
		if insideRing(point, hole) {
			return false
		}
	}
	return true
}

func insideRing(p domain.Point, ring [][2]float64) bool {
	inside := false
	for i := 1; i < len(ring); i++ {
		a, b := ring[i-1], ring[i]
		cross := (p.Lng-a[0])*(b[1]-a[1]) - (p.Lat-a[1])*(b[0]-a[0])
		if math.Abs(cross) < 1e-12 && p.Lng >= min(a[0], b[0]) && p.Lng <= max(a[0], b[0]) &&
			p.Lat >= min(a[1], b[1]) && p.Lat <= max(a[1], b[1]) {
			return true
		}
		if (a[1] > p.Lat) != (b[1] > p.Lat) && p.Lng < a[0]+(b[0]-a[0])*(p.Lat-a[1])/(b[1]-a[1]) {
			inside = !inside
		}
	}
	return inside
}
