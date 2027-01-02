package postgres

import (
	"context"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const jobTrip = `coalesce(j.trip_id, (SELECT m.trip_id FROM media_items m
	WHERE j.job_type IN ('media.extract_exif','media.process','media.verify','media.analyze','media.group','share.copy') AND to_jsonb(m.id)=j.payload))`

func (r Outbox) ListFailed(ctx context.Context, trip domain.ID, page ports.PageRequest) (ports.Page[domain.OutboxJob], error) {
	limit, cursor, err := pageParams(page)
	if err != nil {
		return ports.Page[domain.OutboxJob]{}, err
	}
	items, err := collect(ctx, r.db(ctx), scanJob, `SELECT `+outboxColumns+` FROM outbox_jobs j
		WHERE status='dead' AND `+jobTrip+`=$1 AND ($2::uuid IS NULL OR id<$2)
		ORDER BY id DESC LIMIT $3`, trip, cursor, limit+1)
	return makePage(items, limit, func(value domain.OutboxJob) domain.ID { return value.ID }), err
}

func (r Outbox) RetryFailed(ctx context.Context, trip, job domain.ID, at time.Time) error {
	return deleteRow(ctx, r.db(ctx), `UPDATE outbox_jobs j SET status='queued',attempts=0,max_attempts=6,
		next_run_at=$3,updated_at=$3,last_error=NULL WHERE id=$2 AND status='dead' AND `+jobTrip+`=$1`, trip, job, at)
}

func (r Outbox) Defer(ctx context.Context, job domain.OutboxJob, next time.Time) error {
	return deleteRow(ctx, r.db(ctx), `UPDATE outbox_jobs SET status='queued', attempts=attempts-1,
		next_run_at=$3,updated_at=$4,last_error=NULL,lease_until=NULL WHERE id=$1 AND attempts=$2 AND status='running'`,
		job.ID, job.Attempts, next, time.Now().UTC())
}
