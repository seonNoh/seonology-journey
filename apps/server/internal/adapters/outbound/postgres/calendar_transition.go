package postgres

import (
	"context"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

func (r CalendarConnections) LockCalendarTransitions(ctx context.Context) error {
	return execute(ctx, r.db(ctx), "SELECT pg_advisory_xact_lock(hashtextextended('journey.calendar.transitions', 0))")
}

func (r CalendarConnections) ListCalendarEvents(ctx context.Context, target string) ([]ports.CalendarTransitionEvent, error) {
	return collect(ctx, r.db(ctx), func(row scanner) (ports.CalendarTransitionEvent, error) {
		var result ports.CalendarTransitionEvent
		m := &result.Mapping
		err := row.Scan(&result.TripID, &m.CardID, &m.CalendarID, &m.GoogleEventID, &m.ETag, &m.LastSyncedVer, &m.LastSyncedAt)
		return result, databaseError(err)
	}, `SELECT m.trip_id,m.card_id,m.calendar_id,m.google_event_id,m.etag,m.last_synced_ver,m.last_synced_at
		FROM calendar_event_mappings m WHERE m.calendar_id=$1 ORDER BY m.card_id`, target)
}

func (r CalendarConnections) CalendarTransitionPending(ctx context.Context, batch domain.ID) (bool, error) {
	var pending bool
	err := r.db(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM outbox_jobs
		WHERE job_type='calendar.move_event' AND payload->>'TransitionID'=$1 AND status<>'done')`, batch.String()).Scan(&pending)
	return pending, databaseError(err)
}

func (r CalendarConnections) LockCalendarSync(ctx context.Context) error {
	return execute(ctx, r.db(ctx), "SELECT pg_advisory_xact_lock_shared(hashtextextended('journey.calendar.transitions', 0))")
}

func (r CalendarConnections) ListCalendarConnections(ctx context.Context) ([]domain.CalendarConnection, error) {
	return collect(ctx, r.db(ctx), scanConnection, "SELECT "+connectionColumns+" FROM calendar_connections ORDER BY user_sub")
}
