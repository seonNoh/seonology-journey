package application

import (
	"context"
	"math"
	"strings"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// CardLegsEnqueuer는 카드 변경에 맞춰 card.legs 작업을 등록한다. 카드 저장소가 함께 구현하면 쓰고, 아니면 아무것도 하지 않는다.
type CardLegsEnqueuer interface {
	// EnqueueCardLegs는 카드를 바꾸는 트랜잭션 안에서 불린다. 만들 때는 before가, 지울 때는 after가 nil이다.
	// 순서를 바꾸면 카드마다 불리므로 같은 여행의 작업은 구현에서 합친다.
	EnqueueCardLegs(ctx context.Context, before, after *domain.PlanCard) error
}

func (s *Service) queueCardLegs(ctx context.Context, before, after *domain.PlanCard) error {
	if jobs, ok := s.Cards.(CardLegsEnqueuer); ok {
		return jobs.EnqueueCardLegs(ctx, before, after)
	}
	return nil
}

func (s *Service) ListPlanCards(ctx context.Context, _ string, tripID domain.ID, query ports.CardListQuery) (ports.Page[domain.PlanCard], error) {
	if _, err := s.Trips.Get(ctx, tripID); err != nil {
		return ports.Page[domain.PlanCard]{}, err
	}
	if query.Category != nil && !query.Category.Valid() {
		return ports.Page[domain.PlanCard]{}, domain.ErrValidation
	}
	if err := s.checkDay(ctx, tripID, query.DayID); err != nil {
		return ports.Page[domain.PlanCard]{}, err
	}
	return s.Cards.List(ctx, tripID, query)
}

func (s *Service) CreatePlanCard(ctx context.Context, sub string, tripID domain.ID, in ports.CardCreateInput) (domain.PlanCard, error) {
	var card domain.PlanCard
	id, err := newID()
	if err != nil {
		return card, err
	}
	err = s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := s.TripLocker.LockTrip(ctx, tripID); err != nil {
			return err
		}
		trip, err := s.Trips.Get(ctx, tripID)
		if err != nil {
			return err
		}
		stamp := now()
		status := domain.CardPlanned
		if in.Category == domain.CategoryVisitCandidate {
			status = domain.CardCandidate
		}
		currency := "JPY"
		card = domain.PlanCard{ID: id, TripID: tripID, DayID: in.DayID, Category: in.Category, Status: option(in.Status, status),
			Title: in.Title, Subtitle: in.Subtitle, StartAt: in.StartAt, EndAt: in.EndAt, Timezone: option(in.Timezone, trip.Timezone),
			AllDay: option(in.AllDay, false), SortOrder: option(in.SortOrder, 1000), CountryCode: in.CountryCode, PlaceName: in.PlaceName,
			PlaceNameLocal: in.PlaceNameLocal, Address: in.Address, Phone: in.Phone, Geom: in.Geom, GeofenceRadiusM: option(in.GeofenceRadiusM, 350),
			ExternalProvider: in.ExternalProvider, ExternalPlaceID: in.ExternalPlaceID, CostAmount: in.CostAmount, CostCurrency: &currency,
			BookingRef: in.BookingRef, Notes: in.Notes, CalendarSyncOn: option(in.CalendarSyncOn, true), AlarmMinutes: in.AlarmMinutes,
			Details: in.Details, CreatedBy: sub, UpdatedBy: sub, Version: 1, CreatedAt: stamp, UpdatedAt: stamp}
		setOptional(&card.CostCurrency, in.CostCurrency)
		if card.AlarmMinutes == nil {
			card.AlarmMinutes = defaultAlarms(card)
		}
		card = snapshotRoute(card)
		if err := s.validateCard(ctx, card); err != nil {
			return err
		}
		if err := s.Cards.Create(ctx, card); err != nil {
			return err
		}
		if err := s.queueCalendar(ctx, card, false); err != nil {
			return err
		}
		if err := s.queueCardLegs(ctx, nil, &card); err != nil {
			return err
		}
		return s.cardEvent(ctx, sub, card, domain.CardCreated)
	})
	return card, err
}

func defaultAlarms(card domain.PlanCard) []int {
	switch card.Category {
	case domain.CategoryTransit:
		if details, ok := card.Details.(*domain.TransitDetails); ok && details != nil && details.Mode != nil {
			switch *details.Mode {
			case domain.TransitFlight:
				return []int{180}
			case domain.TransitRail, domain.TransitShinkansen, domain.TransitSubway:
				return []int{60}
			}
		}
	case domain.CategoryLodging:
		return []int{60}
	case domain.CategorySchedule, domain.CategoryDining:
		return []int{30}
	}
	return []int{}
}

func (s *Service) validateCard(ctx context.Context, card domain.PlanCard) error {
	if strings.TrimSpace(card.Title) == "" || !finite(card.SortOrder) || card.GeofenceRadiusM < 1 ||
		(card.StartAt != nil && card.EndAt != nil && card.EndAt.Before(*card.StartAt)) ||
		(card.CostCurrency != nil && !domain.Currency(*card.CostCurrency).Valid()) {
		return domain.ErrValidation
	}
	if _, err := time.LoadLocation(card.Timezone); err != nil || card.Timezone == "" || card.Timezone == "Local" {
		return domain.ErrValidation
	}
	for _, alarm := range card.AlarmMinutes {
		if alarm < 0 {
			return domain.ErrValidation
		}
	}
	if err := card.Validate(); err != nil {
		return err
	}
	return s.checkDay(ctx, card.TripID, card.DayID)
}

func finite(value float64) bool { return !math.IsNaN(value) && !math.IsInf(value, 0) }

func (s *Service) PatchPlanCard(ctx context.Context, sub string, id domain.ID, in ports.CardPatchInput) (domain.PlanCard, error) {
	var result domain.PlanCard
	err := s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		card, err := s.lockCardTrip(ctx, id)
		if err != nil {
			return err
		}
		if err := checkVersion(card.Version, in.Version); err != nil {
			return err
		}
		previous := card
		card.Category = option(in.Category, card.Category)
		card.Status = option(in.Status, card.Status)
		card.Title = option(in.Title, card.Title)
		card.Timezone = option(in.Timezone, card.Timezone)
		card.AllDay = option(in.AllDay, card.AllDay)
		card.SortOrder = option(in.SortOrder, card.SortOrder)
		card.GeofenceRadiusM = option(in.GeofenceRadiusM, card.GeofenceRadiusM)
		card.CalendarSyncOn = option(in.CalendarSyncOn, card.CalendarSyncOn)
		card.AlarmMinutes = option(in.AlarmMinutes, card.AlarmMinutes)
		if in.Details != nil {
			card.Details = in.Details
		}
		setOptional(&card.DayID, in.DayID)
		setOptional(&card.Subtitle, in.Subtitle)
		setOptional(&card.StartAt, in.StartAt)
		setOptional(&card.EndAt, in.EndAt)
		setOptional(&card.CountryCode, in.CountryCode)
		setOptional(&card.PlaceName, in.PlaceName)
		setOptional(&card.PlaceNameLocal, in.PlaceNameLocal)
		setOptional(&card.Address, in.Address)
		setOptional(&card.Phone, in.Phone)
		setOptional(&card.Geom, in.Geom)
		setOptional(&card.ExternalProvider, in.ExternalProvider)
		setOptional(&card.ExternalPlaceID, in.ExternalPlaceID)
		card = snapshotRoute(card)
		setOptional(&card.CostAmount, in.CostAmount)
		setOptional(&card.CostCurrency, in.CostCurrency)
		setOptional(&card.BookingRef, in.BookingRef)
		setOptional(&card.Notes, in.Notes)
		result, err = s.updateCard(ctx, sub, previous, card, domain.CardUpdated)
		return err
	})
	return result, err
}

func (s *Service) lockCardTrip(ctx context.Context, id domain.ID) (domain.PlanCard, error) {
	card, err := s.Cards.Get(ctx, id)
	if err != nil {
		return card, err
	}
	if err := s.TripLocker.LockTrip(ctx, card.TripID); err != nil {
		return card, err
	}
	return s.Cards.Get(ctx, id)
}

func (s *Service) updateCard(ctx context.Context, sub string, previous, card domain.PlanCard, action domain.CardAction) (domain.PlanCard, error) {
	card.UpdatedBy, card.UpdatedAt = sub, now()
	if err := s.validateCard(ctx, card); err != nil {
		return card, err
	}
	updated, err := s.Cards.Update(ctx, card, previous.Version)
	if err != nil {
		return updated, err
	}
	disabled := previous.CalendarSyncOn && previous.StartAt != nil && (!updated.CalendarSyncOn || updated.StartAt == nil)
	if err := s.queueCalendar(ctx, updated, disabled); err != nil {
		return updated, err
	}
	if err := s.queueCardLegs(ctx, &previous, &updated); err != nil {
		return updated, err
	}
	return updated, s.cardEvent(ctx, sub, updated, action)
}

func (s *Service) DeletePlanCard(ctx context.Context, sub string, id domain.ID) error {
	return s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		card, err := s.lockCardTrip(ctx, id)
		if err != nil {
			return err
		}
		if err := s.queueCalendar(ctx, card, true); err != nil {
			return err
		}
		if err := s.Cards.Delete(ctx, id); err != nil {
			return err
		}
		if err := s.queueCardLegs(ctx, &card, nil); err != nil {
			return err
		}
		return s.cardEvent(ctx, sub, card, domain.CardDeleted)
	})
}

func (s *Service) ReorderPlanCards(ctx context.Context, sub string, tripID domain.ID, items []ports.CardReorderItem) error {
	if len(items) == 0 {
		return domain.ErrValidation
	}
	return s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := s.TripLocker.LockTrip(ctx, tripID); err != nil {
			return err
		}
		seen := make(map[domain.ID]bool, len(items))
		for _, item := range items {
			if seen[item.CardID] {
				return domain.ErrValidation
			}
			seen[item.CardID] = true
			card, err := s.Cards.Get(ctx, item.CardID)
			if err != nil {
				return err
			}
			if card.TripID != tripID {
				return domain.ErrNotFound
			}
			if err := checkVersion(card.Version, item.Version); err != nil {
				return err
			}
			previous := card
			setOptional(&card.DayID, item.DayID)
			setOptional(&card.StartAt, item.StartAt)
			card.SortOrder = option(item.SortOrder, card.SortOrder)
			if _, err := s.updateCard(ctx, sub, previous, card, domain.CardReordered); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Service) cardEvent(ctx context.Context, sub string, card domain.PlanCard, action domain.CardAction) error {
	user, err := s.Users.Get(ctx, sub)
	if err != nil {
		return err
	}
	return s.broadcast(ctx, card.TripID, domain.EventCardChanged,
		domain.CardChanged{Action: action, Card: card, Version: card.Version, Actor: user.Username})
}

func snapshotRoute(card domain.PlanCard) domain.PlanCard {
	details, ok := card.Details.(*domain.TransitDetails)
	if !ok || details == nil || card.ExternalProvider == nil {
		return card
	}
	switch *card.ExternalProvider {
	case "tmap", "tmap_pedestrian", "google_routes":
		snapshot := *details
		if snapshot.DurationMin == nil && snapshot.WalkingDurationMin == nil {
			total := 0
			for _, segment := range snapshot.Segments {
				total += option(segment.DurationMin, 0)
			}
			if total > 0 {
				snapshot.DurationMin = &total
			}
		}
		snapshot.Polyline = nil
		snapshot.Segments = nil
		card.Details = &snapshot
	}
	return card
}
