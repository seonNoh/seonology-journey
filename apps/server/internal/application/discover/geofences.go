package discover

import (
	"context"
	"slices"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/place"
)

// geofenceRules의 순서는 등록할 수 있는 수가 모자랄 때의 우선순위이다.
var geofenceRules = []struct {
	kind       GeofenceKind
	count      int
	radius     int
	transition Transition
	dwell      bool
}{
	{GeofenceToday, 30, 150, TransitionEnter, false},
	{GeofenceWish, 30, 200, TransitionEnter, false},
	{GeofenceRevisit, 20, 150, TransitionEnter, true}, // 도착과 머무름을 구역 하나로 등록한다
	{GeofenceRoadStation, 15, 200, TransitionDwell, true},
}

const (
	// 안드로이드의 앱당 100개에서 이동 감지 1개와 여유 4개를 뺀 수이다.
	maxGeofences    = 95
	refreshRadiusM  = 5_000
	frequentlyVisit = 3
)

// PlanGeofences는 가까운 곳의 알림 구역이다. 이동 감지 구역은 RefreshRadiusM으로 앱이 만든다.
func (s *Service) PlanGeofences(ctx context.Context, userSub string, in GeofenceInput) (GeofencePlan, error) {
	if !in.At.Valid() {
		return GeofencePlan{}, discoverInvalid("위치")
	}
	limit := maxGeofences
	if in.Limit != nil {
		if *in.Limit < 1 {
			return GeofencePlan{}, discoverInvalid("구역 수")
		}
		limit = min(limit, *in.Limit)
	}
	limits := make(map[GeofenceKind]int, len(geofenceRules))
	for _, rule := range geofenceRules {
		limits[rule.kind] = rule.count
	}
	now := s.local()
	candidates, err := s.Candidates.GeofenceCandidates(ctx, userSub, in.At, dateOf(now), limits)
	if err != nil {
		return GeofencePlan{}, err
	}
	// 오늘 일정은 자정에 바뀐다.
	plan := GeofencePlan{Items: []GeofenceItem{}, RefreshRadiusM: refreshRadiusM,
		ExpiresAt: time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, localZone)}
	for _, rule := range geofenceRules {
		count := 0
		for _, c := range candidates {
			if c.Kind != rule.kind || count == rule.count || len(plan.Items) == limit {
				continue
			}
			count++
			item := GeofenceItem{ID: string(c.Kind) + ":" + c.RefID.String() + ":" + string(rule.transition), Kind: c.Kind, RefID: c.RefID,
				Name: c.Name, Geom: c.Geom, RadiusM: rule.radius, Transition: rule.transition}
			if rule.dwell {
				minutes := int(place.ArrivalDwell(c.Category) / time.Minute)
				item.DwellMinutes = &minutes
			}
			plan.Items = append(plan.Items, item)
		}
	}
	return plan, nil
}

// WorthReturning은 다녀온 곳을 「다시 갈 곳과 자주 가는 곳」의 알림 구역에 넣을지 판정한다. 저장소가 후보를 고를 때 쓴다.
func (c Candidate) WorthReturning(on domain.Date) bool {
	today := dayOf(on)
	h := c.history(today, seasonOf(c.Category, c.Geom, today))
	h.Wished = false
	novelty, ok := h.Novelty()
	return ok && (c.Visits >= frequentlyVisit || novelty > place.RevisitThreshold)
}

// VisitedAreas는 일본과 한국만 지원한다.
func (s *Service) VisitedAreas(ctx context.Context, userSub string, country domain.CountryCode) (VisitedAreas, error) {
	if !slices.Contains([]domain.CountryCode{domain.CountryJP, domain.CountryKR}, country) {
		return VisitedAreas{}, discoverInvalid("국가")
	}
	result, err := s.Candidates.VisitedAreas(ctx, userSub, country)
	result.Country, result.BoundariesURL = country, s.BoundariesURL
	return result, err
}
