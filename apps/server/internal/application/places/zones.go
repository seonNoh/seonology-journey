package places

import (
	"context"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

var _ ZoneUseCases = (*Service)(nil)

const (
	zonesDefaultRadius = 200
	zonesMinRadius     = 50
	zonesMaxRadius     = 2000
	zonesLabelLimit    = 50
)

func (s *Service) ListZones(ctx context.Context, userSub string) ([]Zone, error) {
	return s.Zones.Zones(ctx, userSub)
}

func (s *Service) CreateZone(ctx context.Context, userSub string, in ZoneInput) (Zone, error) {
	var err error
	if !in.ID.Valid() {
		return Zone{}, placesInvalid("구역 번호")
	}
	if in.Label, err = placesText(in.Label, "구역 이름", zonesLabelLimit); err != nil {
		return Zone{}, err
	}
	if !placesPoint(in.Geom) {
		return Zone{}, placesInvalid("좌표")
	}
	if in.RadiusM == nil {
		radius := zonesDefaultRadius
		in.RadiusM = &radius
	}
	if *in.RadiusM < zonesMinRadius || *in.RadiusM > zonesMaxRadius {
		return Zone{}, placesInvalid("반경")
	}
	return s.Zones.InsertZone(ctx, userSub, in)
}

func (s *Service) DeleteZone(ctx context.Context, userSub string, id domain.ID) error {
	return s.Zones.DeleteZone(ctx, userSub, id)
}
