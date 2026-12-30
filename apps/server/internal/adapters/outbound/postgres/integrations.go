package postgres

import (
	"context"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type Users struct{ *Store }
type CalendarConnections struct{ *Store }
type CalendarMappings struct{ *Store }
type Cache struct{ *Store }
type Outbox struct{ *Store }

var (
	_ ports.UserRepository               = Users{}
	_ ports.CalendarConnectionRepository = CalendarConnections{}
	_ ports.CalendarMappingRepository    = CalendarMappings{}
	_ ports.ProviderCacheRepository      = Cache{}
	_ ports.OutboxRepository             = Outbox{}
)

func (r Users) Get(ctx context.Context, sub string) (domain.User, error) {
	var u domain.User
	err := r.db(ctx).QueryRow(ctx, `SELECT sub,username,display_name,role,home_tz,created_at,last_login_at
		FROM users WHERE sub=$1`, sub).Scan(&u.Sub, &u.Username, &u.DisplayName, &u.Role, &u.HomeTZ, &u.CreatedAt, &u.LastLoginAt)
	return u, databaseError(err)
}

func (r Users) Upsert(ctx context.Context, u domain.User) error {
	return execute(ctx, r.db(ctx), `INSERT INTO users (sub,username,display_name,role,home_tz,created_at,last_login_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7) ON CONFLICT (sub) DO UPDATE SET
			display_name=excluded.display_name,last_login_at=excluded.last_login_at`,
		u.Sub, u.Username, u.DisplayName, u.Role, u.HomeTZ, u.CreatedAt, u.LastLoginAt)
}

func scanConnection(row scanner) (domain.CalendarConnection, error) {
	var c domain.CalendarConnection
	err := row.Scan(&c.UserSub, &c.GoogleEmail, &c.TargetCalendarID, &c.EncryptedToken, &c.SyncEnabled, &c.UpdatedAt, &c.TransitionID)
	return c, databaseError(err)
}

const connectionColumns = "user_sub,google_email,target_calendar_id,encrypted_token,sync_enabled,updated_at,transition_id"

func (r CalendarConnections) Get(ctx context.Context, sub string) (domain.CalendarConnection, error) {
	return scanConnection(r.db(ctx).QueryRow(ctx, "SELECT "+connectionColumns+" FROM calendar_connections WHERE user_sub=$1", sub))
}

func (r CalendarConnections) ListEnabled(ctx context.Context) ([]domain.CalendarConnection, error) {
	return collect(ctx, r.db(ctx), scanConnection, "SELECT "+connectionColumns+" FROM calendar_connections WHERE sync_enabled ORDER BY user_sub")
}

func (r CalendarConnections) Upsert(ctx context.Context, c domain.CalendarConnection) error {
	return execute(ctx, r.db(ctx), `INSERT INTO calendar_connections (`+connectionColumns+`) VALUES ($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (user_sub) DO UPDATE SET google_email=excluded.google_email,
		target_calendar_id=excluded.target_calendar_id,encrypted_token=excluded.encrypted_token,
		sync_enabled=excluded.sync_enabled,updated_at=excluded.updated_at,transition_id=excluded.transition_id`,
		c.UserSub, c.GoogleEmail, c.TargetCalendarID, c.EncryptedToken, c.SyncEnabled, c.UpdatedAt, c.TransitionID)
}

func (r CalendarConnections) Delete(ctx context.Context, sub string) error {
	return deleteRow(ctx, r.db(ctx), "DELETE FROM calendar_connections WHERE user_sub=$1", sub)
}

const mappingColumns = "card_id,calendar_id,google_event_id,etag,last_synced_ver,last_synced_at"

func scanMapping(row scanner) (domain.CalendarEventMapping, error) {
	var m domain.CalendarEventMapping
	err := row.Scan(&m.CardID, &m.CalendarID, &m.GoogleEventID, &m.ETag, &m.LastSyncedVer, &m.LastSyncedAt)
	return m, databaseError(err)
}

func (r CalendarMappings) Get(ctx context.Context, cardID domain.ID, calendarID string) (domain.CalendarEventMapping, error) {
	return scanMapping(r.db(ctx).QueryRow(ctx, "SELECT "+mappingColumns+" FROM calendar_event_mappings WHERE card_id=$1 AND calendar_id=$2", cardID, calendarID))
}

func (r CalendarMappings) ListByCard(ctx context.Context, cardID domain.ID) ([]domain.CalendarEventMapping, error) {
	return collect(ctx, r.db(ctx), scanMapping, "SELECT "+mappingColumns+" FROM calendar_event_mappings WHERE card_id=$1 ORDER BY calendar_id", cardID)
}

func (r CalendarMappings) Upsert(ctx context.Context, m domain.CalendarEventMapping) error {
	return execute(ctx, r.db(ctx), `INSERT INTO calendar_event_mappings (`+mappingColumns+`,trip_id)
		SELECT $1,$2,$3,$4,$5,$6,trip_id FROM plan_cards WHERE id=$1 AND deleted_at IS NULL
		ON CONFLICT (card_id,calendar_id) DO UPDATE SET google_event_id=excluded.google_event_id,etag=excluded.etag,
		last_synced_ver=excluded.last_synced_ver,last_synced_at=excluded.last_synced_at
		WHERE calendar_event_mappings.last_synced_ver<=excluded.last_synced_ver`,
		m.CardID, m.CalendarID, m.GoogleEventID, m.ETag, m.LastSyncedVer, m.LastSyncedAt)
}

func (r CalendarMappings) Delete(ctx context.Context, cardID domain.ID, calendarID string) error {
	return deleteRow(ctx, r.db(ctx), "DELETE FROM calendar_event_mappings WHERE card_id=$1 AND calendar_id=$2", cardID, calendarID)
}

func (r Cache) Get(ctx context.Context, key string, now time.Time) (domain.ProviderCache, error) {
	var entry domain.ProviderCache
	err := r.db(ctx).QueryRow(ctx, `SELECT cache_key,provider,payload,expires_at FROM provider_cache
		WHERE cache_key=$1 AND expires_at>$2`, key, now).Scan(&entry.CacheKey, &entry.Provider, &entry.Payload, &entry.ExpiresAt)
	return entry, databaseError(err)
}

func (r Cache) Upsert(ctx context.Context, entry domain.ProviderCache) error {
	return execute(ctx, r.db(ctx), `INSERT INTO provider_cache (cache_key,provider,payload,expires_at) VALUES ($1,$2,$3,$4)
		ON CONFLICT (cache_key) DO UPDATE SET provider=excluded.provider,payload=excluded.payload,expires_at=excluded.expires_at`,
		entry.CacheKey, entry.Provider, entry.Payload, entry.ExpiresAt)
}

const outboxColumns = "id,job_type,dedup_key,payload,status,attempts,max_attempts,next_run_at,last_error,created_at,updated_at,trip_id,lease_until,owner_sub,progress"

func scanJob(row scanner) (domain.OutboxJob, error) {
	var j domain.OutboxJob
	err := row.Scan(&j.ID, &j.JobType, &j.DedupKey, &j.Payload, &j.Status, &j.Attempts, &j.MaxAttempts, &j.NextRunAt, &j.LastError, &j.CreatedAt, &j.UpdatedAt, &j.TripID,
		&j.LeaseUntil, &j.OwnerSub, &j.Progress)
	return j, databaseError(err)
}

func (r Outbox) Enqueue(ctx context.Context, j domain.OutboxJob) error {
	return execute(ctx, r.db(ctx), `INSERT INTO outbox_jobs (`+outboxColumns+`) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)
		ON CONFLICT (dedup_key) DO NOTHING`, j.ID, j.JobType, j.DedupKey, j.Payload, j.Status, j.Attempts, j.MaxAttempts, j.NextRunAt, j.LastError, j.CreatedAt, j.UpdatedAt, j.TripID,
		j.LeaseUntil, j.OwnerSub, j.Progress)
}

// 다른 파드가 이어받아도 되는 실행 중인 작업. 3.3.0 서버는 lease_until을 쓰지 않으므로 비어 있거나 앞선 시도의 지난 값이 남는다.
const leaseExpired = "status='running' AND " +
	"greatest(coalesce(lease_until,updated_at+interval '2 minutes'),updated_at+interval '2 minutes')<$1::timestamptz"

// Claim은 범위에 드는 작업을 2분 동안 맡는다. 보관 기간이 지난 캐시와 끝난 작업도 조금씩 지운다. 실패로 끝난 작업은 남긴다.
func (r Outbox) Claim(ctx context.Context, now time.Time, scope ports.OutboxScope, limit int) ([]domain.OutboxJob, error) {
	if limit < 1 || limit > 10 {
		return nil, domain.ErrValidation
	}
	return collect(ctx, r.db(ctx), scanJob, `WITH expired_cache AS (
		DELETE FROM provider_cache WHERE cache_key IN (
			SELECT cache_key FROM provider_cache WHERE expires_at<=$1 ORDER BY expires_at LIMIT 100 FOR UPDATE SKIP LOCKED
		)
	), pruned_events AS (
		DELETE FROM outbox_jobs WHERE id IN (
			SELECT id FROM outbox_jobs WHERE status='done' AND job_type='realtime.event' AND updated_at<$1::timestamptz-interval '1 hour'
			LIMIT 100 FOR UPDATE SKIP LOCKED
		)
	), pruned AS (
		DELETE FROM outbox_jobs WHERE id IN (
			SELECT id FROM outbox_jobs WHERE status='done' AND job_type<>'realtime.event' AND updated_at<$1::timestamptz-interval '7 days'
			LIMIT 500 FOR UPDATE SKIP LOCKED
		)
	), expired AS (
		UPDATE outbox_jobs SET status='dead',lease_until=NULL,updated_at=$1,last_error='WORKER_LEASE_EXPIRED'
		WHERE id IN (
			SELECT id FROM outbox_jobs WHERE `+leaseExpired+` AND attempts>=max_attempts AND
				(cardinality($3::text[])=0 OR job_type=ANY($3::text[])) AND NOT job_type=ANY($4::text[])
			LIMIT 10 FOR UPDATE SKIP LOCKED
		)
	), selected AS (
		SELECT id FROM outbox_jobs candidate WHERE attempts<max_attempts AND
			(cardinality($3::text[])=0 OR job_type=ANY($3::text[])) AND NOT job_type=ANY($4::text[]) AND
			NOT (job_type='media.analyze' AND EXISTS (
				SELECT 1 FROM outbox_jobs exif
				WHERE exif.dedup_key='media.extract_exif:' || (candidate.payload#>>'{}')
					AND exif.job_type='media.extract_exif' AND exif.status<>'done'
			)) AND
			((status='queued' AND next_run_at<=$1) OR (`+leaseExpired+`))
		ORDER BY next_run_at,id LIMIT $2 FOR UPDATE SKIP LOCKED
	), claimed AS (
		UPDATE outbox_jobs SET status='running',attempts=attempts+1,updated_at=$1,lease_until=$1::timestamptz+interval '2 minutes'
		WHERE id IN (SELECT id FROM selected) RETURNING `+outboxColumns+`
	)
	SELECT `+outboxColumns+` FROM claimed`, now, limit, nonNil(scope.Only), nonNil(scope.Except))
}

// RenewLease는 이 시도가 아직 실행 중일 때만 임대를 연장한다. 다른 파드가 가져갔거나 끝났으면 ErrNotFound이다.
// 3.3.0 서버는 updated_at만 보고 작업을 회수하므로 두 시각을 함께 옮긴다.
func (r Outbox) RenewLease(ctx context.Context, id domain.ID, attempts int, leaseFor time.Duration) error {
	return deleteRow(ctx, r.db(ctx), `UPDATE outbox_jobs SET lease_until=now()+$3::interval,updated_at=now()
		WHERE id=$1 AND attempts=$2 AND status='running'`, id, attempts, leaseFor)
}

// nonNil은 nil 슬라이스가 NULL 배열로 전달되어 범위 조건이 거짓이 되지 않게 빈 배열로 바꾼다.
func nonNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func (r Outbox) Update(ctx context.Context, j domain.OutboxJob) error {
	return deleteRow(ctx, r.db(ctx), `UPDATE outbox_jobs SET status=$3,next_run_at=$4,last_error=$5,updated_at=$6,lease_until=NULL
		WHERE id=$1 AND attempts=$2 AND status='running'`, j.ID, j.Attempts, j.Status, j.NextRunAt, j.LastError, j.UpdatedAt)
}

func (r Outbox) Counts(ctx context.Context) (queued, dead int, err error) {
	err = r.db(ctx).QueryRow(ctx, `SELECT count(*) FILTER (WHERE status='queued'), count(*) FILTER (WHERE status='dead') FROM outbox_jobs`).Scan(&queued, &dead)
	return queued, dead, databaseError(err)
}

func (r CalendarConnections) UpdateCalendarSettings(ctx context.Context, sub string, input ports.CalendarPatchInput, updatedAt time.Time) (domain.CalendarConnection, error) {
	return scanConnection(r.db(ctx).QueryRow(ctx, `UPDATE calendar_connections SET
		target_calendar_id=coalesce($2,target_calendar_id),sync_enabled=coalesce($3,sync_enabled),updated_at=$4
		WHERE user_sub=$1 RETURNING `+connectionColumns, sub, input.TargetCalendarID, input.SyncEnabled, updatedAt))
}

func (r CalendarConnections) LockCalendarCard(ctx context.Context, cardID domain.ID) error {
	return execute(ctx, r.db(ctx), "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", cardID.String())
}
