package application

import (
	"context"
	"encoding/json"
	"errors"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

const calendarMoveEventJob = "calendar.move_event"
const calendarFinishJob = "calendar.finish_transition"

type calendarTransition struct {
	TransitionID domain.ID
	UserSub      string
	Disconnect   bool
}

type calendarMoveEvent struct {
	calendarTransition
	Mapping domain.CalendarEventMapping
}

func (s *Service) queueCalendarTransition(ctx context.Context, previous, next domain.CalendarConnection, disconnect bool) error {
	events, err := s.CalendarJobs.ListCalendarEvents(ctx, calendarID(previous))
	if err != nil {
		return err
	}
	if len(events) == 0 {
		if disconnect {
			return s.CalendarConnections.Delete(ctx, next.UserSub)
		}
		return nil
	}
	id, err := newID()
	if err != nil {
		return err
	}
	next.TransitionID = &id
	if err := s.CalendarConnections.Upsert(ctx, next); err != nil {
		return err
	}
	batch := calendarTransition{TransitionID: id, UserSub: next.UserSub, Disconnect: disconnect}
	for _, event := range events {
		if err := s.enqueue(ctx, &event.TripID, calendarMoveEventJob, nil, calendarMoveEvent{calendarTransition: batch, Mapping: event.Mapping}); err != nil {
			return err
		}
	}
	return s.enqueue(ctx, nil, calendarFinishJob, nil, batch)
}

func (s *Service) runCalendarMoveEvent(ctx context.Context, job domain.OutboxJob) error {
	var event calendarMoveEvent
	if err := json.Unmarshal(job.Payload, &event); err != nil {
		return domain.ErrValidation
	}
	mapping := event.Mapping
	var connection domain.CalendarConnection
	var active bool
	err := s.withinCalendarTx(ctx, mapping.CardID, func(ctx context.Context) error {
		var err error
		connection, active, err = s.calendarTransitionConnection(ctx, event.calendarTransition)
		return err
	})
	if err != nil || !active {
		return err
	}
	old := connection
	old.TargetCalendarID = mapping.CalendarID
	if err := s.deleteGoogleEvent(ctx, old, mapping); err != nil {
		return err
	}
	var step *calendarStep
	err = s.withinCalendarTx(ctx, mapping.CardID, func(ctx context.Context) error {
		connection, active, err := s.calendarTransitionConnection(ctx, event.calendarTransition)
		if err != nil || !active {
			return err
		}
		if err := s.dropMapping(ctx, mapping); err != nil || event.Disconnect || !connection.SyncEnabled {
			return err
		}
		card, wanted, err := s.calendarCard(ctx, mapping.CardID)
		if err != nil || !wanted {
			return err
		}
		step, err = s.planUpsert(ctx, card, connection, false)
		return err
	})
	if err != nil || step == nil {
		return err
	}
	return s.upsertCalendarEvent(ctx, *step)
}

func (s *Service) runCalendarFinish(ctx context.Context, job domain.OutboxJob) error {
	var batch calendarTransition
	if err := json.Unmarshal(job.Payload, &batch); err != nil {
		return domain.ErrValidation
	}
	return s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		connection, active, err := s.calendarTransitionConnection(ctx, batch)
		if err != nil || !active {
			return err
		}
		pending, err := s.CalendarJobs.CalendarTransitionPending(ctx, batch.TransitionID)
		if err != nil {
			return err
		}
		if pending {
			return domain.ErrJobPending
		}
		if batch.Disconnect {
			return s.CalendarConnections.Delete(ctx, batch.UserSub)
		}
		connection.TransitionID = nil
		return s.CalendarConnections.Upsert(ctx, connection)
	})
}

func (s *Service) calendarTransitionConnection(ctx context.Context, batch calendarTransition) (domain.CalendarConnection, bool, error) {
	var c domain.CalendarConnection
	if err := s.CalendarJobs.LockCalendarSync(ctx); err != nil {
		return c, false, err
	}
	c, err := s.CalendarConnections.Get(ctx, batch.UserSub)
	if errors.Is(err, domain.ErrNotFound) {
		return c, false, nil
	}
	return c, err == nil && c.TransitionID != nil && *c.TransitionID == batch.TransitionID, err
}
