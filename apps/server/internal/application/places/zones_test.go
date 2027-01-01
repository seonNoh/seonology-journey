package places

import (
	"errors"
	"testing"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

func TestZonesRadius(t *testing.T) {
	service := placesService(t, newPlacesFake(), nil)
	create := func(radius *int) (Zone, error) {
		return service.CreateZone(t.Context(), placesMe, ZoneInput{ID: placesTestID(), Label: " 구역 ", Geom: placesSapporo, RadiusM: radius})
	}
	if zone, err := create(nil); err != nil || zone.RadiusM != 200 || zone.Label != "구역" || zone.UserSub != placesMe {
		t.Fatalf("%+v %v", zone, err)
	}
	for radius, ok := range map[int]bool{49: false, 50: true, 2000: true, 2001: false} {
		if _, err := create(&radius); (err == nil) != ok || !ok && !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%d: %v", radius, err)
		}
	}
	if _, err := service.CreateZone(t.Context(), placesMe, ZoneInput{ID: placesTestID(), Label: "구역"}); !errors.Is(err, domain.ErrValidation) {
		t.Fatal(err)
	}
}
