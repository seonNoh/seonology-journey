package postgres

import (
	"context"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type PushDevices struct{ *Store }

func (r PushDevices) SaveDevice(ctx context.Context, sub string, d ports.PushDevice) (domain.ID, error) {
	var id domain.ID
	err := r.db(ctx).QueryRow(ctx, `INSERT INTO push_devices (id,user_sub,provider,endpoint,p256dh,auth)
		VALUES ($1,$2,$3,$4,nullif($5,''),nullif($6,'')) ON CONFLICT (provider,endpoint)
		DO UPDATE SET p256dh=excluded.p256dh,auth=excluded.auth
		WHERE push_devices.user_sub=excluded.user_sub RETURNING id`, d.ID, sub, d.Provider, d.Endpoint, d.P256DH, d.Auth).Scan(&id)
	return id, databaseError(err)
}

func (r PushDevices) DeleteDevice(ctx context.Context, sub string, id domain.ID) error {
	return deleteRow(ctx, r.db(ctx), "DELETE FROM push_devices WHERE id=$1 AND user_sub=$2", id, sub)
}

func (r PushDevices) GetDevice(ctx context.Context, sub string, id domain.ID) (ports.PushDevice, error) {
	device := ports.PushDevice{ID: id}
	err := r.db(ctx).QueryRow(ctx, `SELECT provider,endpoint,coalesce(p256dh,''),coalesce(auth,'')
		FROM push_devices WHERE id=$1 AND user_sub=$2`, id, sub).Scan(&device.Provider, &device.Endpoint, &device.P256DH, &device.Auth)
	return device, databaseError(err)
}

func (r PushDevices) ListDevices(ctx context.Context, sub string) ([]domain.ID, error) {
	return collect(ctx, r.db(ctx), func(row scanner) (domain.ID, error) {
		var id domain.ID
		return id, databaseError(row.Scan(&id))
	}, "SELECT id FROM push_devices WHERE user_sub=$1 ORDER BY id", sub)
}

func (r PushDevices) DeviceOnline(ctx context.Context, id domain.ID, at time.Time) (bool, error) {
	var online bool
	err := r.db(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM push_device_sessions
		WHERE device_id=$1 AND expires_at>$2)`, id, at).Scan(&online)
	return online, databaseError(err)
}

func (r PushDevices) SetPushSession(ctx context.Context, sub string, id domain.ID, session string, expiry time.Time) error {
	return deleteRow(ctx, r.db(ctx), `WITH expired AS (
		DELETE FROM push_device_sessions WHERE device_id=$1 AND expires_at<=now() AND session_id<>$3
	) INSERT INTO push_device_sessions (device_id,session_id,expires_at)
		SELECT id,$3,$4 FROM push_devices WHERE id=$1 AND user_sub=$2
		ON CONFLICT (device_id,session_id) DO UPDATE SET expires_at=excluded.expires_at`, id, sub, session, expiry)
}

func (r PushDevices) DeletePushSession(ctx context.Context, id domain.ID, session string) error {
	return execute(ctx, r.db(ctx), "DELETE FROM push_device_sessions WHERE device_id=$1 AND session_id=$2", id, session)
}
