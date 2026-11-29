package application

import (
	"context"
	"strings"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

func (s *Service) ListTrips(ctx context.Context, _ string, query ports.TripListQuery) (ports.Page[domain.Trip], error) {
	if query.Status != nil && !query.Status.Valid() {
		return ports.Page[domain.Trip]{}, domain.ErrValidation
	}
	return s.Trips.List(ctx, query)
}

func (s *Service) GetTrip(ctx context.Context, _ string, id domain.ID) (ports.TripDetail, error) {
	trip, err := s.Trips.Get(ctx, id)
	if err != nil {
		return ports.TripDetail{}, err
	}
	days, err := s.Days.ListByTrip(ctx, id)
	return ports.TripDetail{Trip: trip, Days: versionedDays(days)}, err
}

func (s *Service) CreateTrip(ctx context.Context, sub string, in ports.TripCreateInput) (ports.TripDetail, error) {
	var result ports.TripDetail
	id, err := newID()
	if err != nil {
		return result, err
	}
	stamp := now()
	trip := domain.Trip{ID: id, Title: in.Title, Summary: in.Summary, Countries: in.Countries,
		Regions: in.Regions, StartDate: in.StartDate, EndDate: in.EndDate, Timezone: option(in.Timezone, "Asia/Tokyo"),
		Status: option(in.Status, domain.TripPlanning), BudgetKRW: in.BudgetKRW, BudgetJPY: in.BudgetJPY,
		LiveShareOn: option(in.LiveShareOn, false), Tags: in.Tags, CreatedBy: sub, UpdatedBy: sub,
		Version: 1, CreatedAt: stamp, UpdatedAt: stamp}
	if trip.Countries == nil {
		trip.Countries = []string{"JP"}
	}
	if in.CoverMediaID != nil {
		return result, domain.ErrValidation
	}
	if err := validateTrip(trip); err != nil {
		return result, err
	}
	start, _ := time.Parse(time.DateOnly, string(trip.StartDate))
	end, _ := time.Parse(time.DateOnly, string(trip.EndDate))
	days := make([]domain.TripDay, 0)
	for date := start; !date.After(end); date = date.AddDate(0, 0, 1) {
		dayID, err := newID()
		if err != nil {
			return result, err
		}
		days = append(days, domain.TripDay{ID: dayID, TripID: id, DayNumber: len(days) + 1, TravelDate: domain.Date(date.Format(time.DateOnly)), Version: 1})
	}
	err = s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := s.Trips.Create(ctx, trip); err != nil {
			return err
		}
		if err := s.Days.CreateMany(ctx, days); err != nil {
			return err
		}
		if trip.Status == domain.TripCompleted {
			return s.queueCuration(ctx, trip)
		}
		return nil
	})
	return ports.TripDetail{Trip: trip, Days: versionedDays(days)}, err
}

func versionedDays(days []domain.TripDay) []ports.Versioned[domain.TripDay] {
	items := make([]ports.Versioned[domain.TripDay], 0, len(days))
	for _, day := range days {
		items = append(items, wrapVersion(day, day.Version))
	}
	return items
}

func validateTrip(trip domain.Trip) error {
	if strings.TrimSpace(trip.Title) == "" {
		return domain.ErrValidation
	}
	if _, err := time.LoadLocation(trip.Timezone); err != nil || trip.Timezone == "" || trip.Timezone == "Local" {
		return domain.ErrValidation
	}
	return trip.Validate()
}

func (s *Service) PatchTrip(ctx context.Context, sub string, id domain.ID, in ports.TripPatchInput) (domain.Trip, error) {
	var result domain.Trip
	err := s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		trip, err := s.Trips.Get(ctx, id)
		if err != nil {
			return err
		}
		if err := checkVersion(trip.Version, in.Version); err != nil {
			return err
		}
		previousStatus := trip.Status
		trip.Title = option(in.Title, trip.Title)
		trip.Countries = option(in.Countries, trip.Countries)
		trip.Regions = option(in.Regions, trip.Regions)
		trip.StartDate = option(in.StartDate, trip.StartDate)
		trip.EndDate = option(in.EndDate, trip.EndDate)
		trip.Timezone = option(in.Timezone, trip.Timezone)
		trip.Status = option(in.Status, trip.Status)
		trip.LiveShareOn = option(in.LiveShareOn, trip.LiveShareOn)
		trip.Tags = option(in.Tags, trip.Tags)
		setOptional(&trip.Summary, in.Summary)
		setOptional(&trip.CoverMediaID, in.CoverMediaID)
		setOptional(&trip.BudgetKRW, in.BudgetKRW)
		setOptional(&trip.BudgetJPY, in.BudgetJPY)
		trip.UpdatedAt, trip.UpdatedBy = now(), sub
		if err := validateTrip(trip); err != nil {
			return err
		}
		if err := s.checkMedia(ctx, id, trip.CoverMediaID); err != nil {
			return err
		}
		result, err = s.Trips.Update(ctx, trip, in.Version)
		if err != nil {
			return err
		}
		if previousStatus != domain.TripCompleted && result.Status == domain.TripCompleted {
			return s.queueCuration(ctx, result)
		}
		return nil
	})
	return result, err
}

func (s *Service) DeleteTrip(ctx context.Context, _ string, id domain.ID) error {
	return s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := s.TripLocker.LockTrip(ctx, id); err != nil {
			return err
		}
		query := ports.CardListQuery{}
		for {
			cards, err := s.Cards.List(ctx, id, query)
			if err != nil {
				return err
			}
			for _, card := range cards.Items {
				if err := s.queueCalendar(ctx, card, true); err != nil {
					return err
				}
			}
			if cards.NextCursor == nil {
				break
			}
			query.Cursor = cards.NextCursor
		}
		return s.Trips.Delete(ctx, id)
	})
}

func (s *Service) GetTripDay(ctx context.Context, _ string, tripID, dayID domain.ID) (ports.Versioned[domain.TripDay], error) {
	day, err := s.Days.Get(ctx, tripID, dayID)
	return wrapVersion(day, day.Version), err
}

func (s *Service) PatchTripDay(ctx context.Context, _ string, tripID, dayID domain.ID, in ports.DayPatchInput) (ports.Versioned[domain.TripDay], error) {
	day, err := s.Days.Get(ctx, tripID, dayID)
	if err != nil {
		return wrapVersion(day, day.Version), err
	}
	if err := checkVersion(day.Version, in.Version); err != nil {
		return wrapVersion(day, day.Version), err
	}
	setOptional(&day.RegionLabel, in.RegionLabel)
	setOptional(&day.DailyNote, in.DailyNote)
	if err := s.Days.Update(ctx, day); err != nil {
		return wrapVersion(day, day.Version), err
	}
	day.Version++
	return wrapVersion(day, day.Version), nil
}
