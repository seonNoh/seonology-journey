package application

import (
	"context"
	"fmt"
	"strings"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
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
	days, err := missingDays(trip, nil)
	if err != nil {
		return result, err
	}
	err = s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := s.Trips.Create(ctx, trip); err != nil {
			return err
		}
		if err := s.Days.CreateMany(ctx, days); err != nil {
			return err
		}
		if err := s.syncBudgets(ctx, trip); err != nil {
			return err
		}
		if trip.Status == domain.TripCompleted {
			return s.queueCuration(ctx, trip)
		}
		return nil
	})
	return ports.TripDetail{Trip: trip, Days: versionedDays(days)}, err
}

// syncBudgets는 여행의 두 예산 칸을 새 예산에 반영한다. 여행을 저장한 트랜잭션에서 부른다.
func (s *Service) syncBudgets(ctx context.Context, trip domain.Trip) error {
	if s.ExpenseLedger == nil {
		return nil
	}
	return s.ExpenseLedger.SyncTripBudgets(ctx, trip.ID, trip.BudgetJPY, trip.BudgetKRW)
}

// missingDays는 여행 기간에 있지만 existing에 없는 일차를 날짜 순서로 만든다. 번호는 있는 번호 뒤에 이어 붙인다.
func missingDays(trip domain.Trip, existing []domain.TripDay) ([]domain.TripDay, error) {
	number := 0
	seen := make(map[domain.Date]bool, len(existing))
	for _, day := range existing {
		seen[day.TravelDate] = true
		number = max(number, day.DayNumber)
	}
	start, err := time.Parse(time.DateOnly, string(trip.StartDate))
	if err != nil {
		return nil, domain.ErrValidation
	}
	end, err := time.Parse(time.DateOnly, string(trip.EndDate))
	if err != nil {
		return nil, domain.ErrValidation
	}
	days := make([]domain.TripDay, 0)
	for at := start; !at.After(end); at = at.AddDate(0, 0, 1) {
		date := domain.Date(at.Format(time.DateOnly))
		if seen[date] {
			continue
		}
		id, err := newID()
		if err != nil {
			return nil, err
		}
		number++
		days = append(days, domain.TripDay{ID: id, TripID: trip.ID, DayNumber: number, TravelDate: date, Version: 1})
	}
	return days, nil
}

// changePeriod는 바뀐 기간에 맞춰 일차를 더하고, 기간 밖의 일차는 카드가 없는 것만 지운다. 여행을 잠근 뒤에 부른다.
func (s *Service) changePeriod(ctx context.Context, trip domain.Trip) error {
	if err := s.Days.DeleteEmptyOutside(ctx, trip.ID, trip.StartDate, trip.EndDate); err != nil {
		return err
	}
	existing, err := s.Days.ListByTrip(ctx, trip.ID)
	if err != nil {
		return err
	}
	days, err := missingDays(trip, existing)
	if err != nil {
		return err
	}
	if err := s.Days.CreateMany(ctx, days); err != nil {
		return err
	}
	return s.Days.Renumber(ctx, trip.ID)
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
		if err := s.TripLocker.LockTrip(ctx, id); err != nil {
			return err
		}
		trip, err := s.Trips.Get(ctx, id)
		if err != nil {
			return err
		}
		if err := checkVersion(trip.Version, in.Version); err != nil {
			return err
		}
		previous := trip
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
		if in.BudgetJPY.Set || in.BudgetKRW.Set {
			if err := s.syncBudgets(ctx, result); err != nil {
				return err
			}
		}
		if previous.StartDate != result.StartDate || previous.EndDate != result.EndDate {
			if err := s.changePeriod(ctx, result); err != nil {
				return err
			}
		}
		if previous.Status != domain.TripCompleted && result.Status == domain.TripCompleted {
			return s.queueCuration(ctx, result)
		}
		return nil
	})
	return result, err
}

// tripTrashRetention은 휴지통에 옮긴 여행을 되살릴 수 있는 기간이다. 이 기간이 지나면 system.cleanup이 지운다.
const tripTrashRetention = 30 * 24 * time.Hour

// DeleteTrip은 여행을 휴지통으로 옮기고 카드의 캘린더 일정을 지운다.
func (s *Service) DeleteTrip(ctx context.Context, _ string, id domain.ID) error {
	return s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := s.TripLocker.LockTrip(ctx, id); err != nil {
			return err
		}
		if err := s.requeueCards(ctx, id, true); err != nil {
			return err
		}
		return s.Trips.Delete(ctx, id)
	})
}

// RestoreTrip은 휴지통의 여행을 되살리고 카드를 캘린더에 다시 등록한다.
func (s *Service) RestoreTrip(ctx context.Context, request kit.Request, id domain.ID) (ports.TripDetail, error) {
	response, err := kit.Save(ctx, s.Kit, request, func(ctx context.Context) (kit.Response[ports.TripDetail], error) {
		var result kit.Response[ports.TripDetail]
		trip, err := s.Trips.Restore(ctx, id, request.UserSub, now().Add(-tripTrashRetention))
		if err != nil {
			return result, err
		}
		if err := s.requeueCards(ctx, id, false); err != nil {
			return result, err
		}
		if err := s.requeueAnalysis(ctx, trip); err != nil {
			return result, err
		}
		days, err := s.Days.ListByTrip(ctx, id)
		result.Status, result.Body = 200, ports.TripDetail{Trip: trip, Days: versionedDays(days)}
		return result, err
	})
	return response.Body, err
}

// requeueCards는 카드의 버전을 올리고 캘린더 작업을 등록한다. 작업 키에 카드 버전이 들어가므로
// 버전을 올리지 않으면 삭제와 복구를 되풀이할 때 앞에서 끝난 작업의 키에 막힌다.
func (s *Service) requeueCards(ctx context.Context, tripID domain.ID, remove bool) error {
	if err := s.Cards.BumpVersions(ctx, tripID); err != nil {
		return err
	}
	query := ports.CardListQuery{}
	for {
		page, err := s.Cards.List(ctx, tripID, query)
		if err != nil {
			return err
		}
		for _, card := range page.Items {
			if err := s.queueCalendar(ctx, card, remove); err != nil {
				return err
			}
		}
		if page.NextCursor == nil {
			return nil
		}
		query.Cursor = page.NextCursor
	}
}

// requeueAnalysis는 여행이 휴지통에 있는 동안 건너뛴 사진 분석을 다시 등록한다.
// 건너뛴 작업의 키가 남아 있으므로 여행 버전을 붙인 키를 쓴다.
func (s *Service) requeueAnalysis(ctx context.Context, trip domain.Trip) error {
	kind := domain.MediaPhoto
	query := ports.MediaListQuery{TripID: &trip.ID, MediaType: &kind}
	for {
		page, err := s.Media.List(ctx, query, nil)
		if err != nil {
			return err
		}
		for _, item := range page.Items {
			if item.AIStatus != domain.AIPending {
				continue
			}
			key := fmt.Sprintf("%s:%s:%d", MediaAnalysisJob, item.ID, trip.Version)
			if err := s.enqueue(ctx, &trip.ID, MediaAnalysisJob, &key, item.ID); err != nil {
				return err
			}
		}
		if page.NextCursor == nil {
			return nil
		}
		query.Cursor = page.NextCursor
	}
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
