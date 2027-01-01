package application

import (
	"context"
	"errors"
	"testing"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type storedCards struct{ memCards }

func (r storedCards) Create(_ context.Context, card domain.PlanCard) error {
	r.cards[card.ID] = card
	return nil
}

func (r storedCards) Update(_ context.Context, card domain.PlanCard, _ int) (domain.PlanCard, error) {
	card.Version++
	r.cards[card.ID] = card
	return card, nil
}

func (r storedCards) Delete(_ context.Context, id domain.ID) error {
	delete(r.cards, id)
	return nil
}

type legCards struct {
	storedCards
	changes *[][2]*domain.PlanCard
	err     *error
}

func (r legCards) EnqueueCardLegs(_ context.Context, before, after *domain.PlanCard) error {
	*r.changes = append(*r.changes, [2]*domain.PlanCard{before, after})
	return *r.err
}

type anyUser struct{ ports.UserRepository }

func (anyUser) Get(context.Context, string) (domain.User, error) { return domain.User{}, nil }

func TestCardLegsHook(t *testing.T) {
	s, m, _ := defectService(t)
	s.Users = anyUser{}
	var changes [][2]*domain.PlanCard
	var failure error
	off := false
	create := ports.CardCreateInput{Category: domain.CategorySchedule, Title: "Card", Details: &domain.ScheduleDetails{}, CalendarSyncOn: &off}
	ctx := t.Context()

	s.Cards = storedCards{memCards{memory: m}}
	_, err := s.CreatePlanCard(ctx, "admin", m.trip.ID, create)
	noError(t, err)

	s.Cards = legCards{storedCards{memCards{memory: m}}, &changes, &failure}
	card, err := s.CreatePlanCard(ctx, "admin", m.trip.ID, create)
	noError(t, err)
	point := &domain.Point{Lat: 35, Lng: 139}
	updated, err := s.PatchPlanCard(ctx, "admin", card.ID, ports.CardPatchInput{Version: 1, Geom: ports.PatchField[domain.Point]{Set: true, Value: point}})
	noError(t, err)
	order := 2000.0
	noError(t, s.ReorderPlanCards(ctx, "admin", m.trip.ID, []ports.CardReorderItem{{CardID: card.ID, Version: updated.Version, SortOrder: &order}}))
	noError(t, s.DeletePlanCard(ctx, "admin", card.ID))
	if len(changes) != 4 {
		t.Fatalf("changes = %d", len(changes))
	}
	if changes[0][0] != nil || changes[0][1].ID != card.ID || changes[1][0].Geom != nil || *changes[1][1].Geom != *point ||
		changes[2][0].SortOrder != 1000 || changes[2][1].SortOrder != 2000 || changes[3][0].ID != card.ID || changes[3][1] != nil {
		t.Fatalf("changes = %+v", changes)
	}
	failure = errors.New("enqueue")
	if _, err := s.CreatePlanCard(ctx, "admin", m.trip.ID, create); !errors.Is(err, failure) {
		t.Fatalf("enqueue failure: %v", err)
	}
}
