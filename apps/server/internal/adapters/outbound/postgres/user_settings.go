package postgres

import (
	"context"
	"encoding/json"
	"errors"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type UserSettings struct{ *Store }

var _ ports.UserSettingsRepository = UserSettings{}

func scanUserSettings(row scanner) (ports.UserSettings, error) {
	value := ports.UserSettings{UserPreferences: ports.DefaultUserPreferences()}
	var raw []byte
	if err := row.Scan(&raw, &value.Version); err != nil {
		return value, databaseError(err)
	}
	return value, json.Unmarshal(raw, &value.UserPreferences)
}

func (r UserSettings) Get(ctx context.Context, userSub string) (ports.UserSettings, error) {
	value, err := scanUserSettings(r.db(ctx).QueryRow(ctx, "SELECT settings,version FROM user_settings WHERE user_sub=$1", userSub))
	if errors.Is(err, domain.ErrNotFound) {
		return ports.UserSettings{UserPreferences: ports.DefaultUserPreferences(), Version: 1}, nil
	}
	return value, err
}

// Save는 행이 없는 사용자를 버전 1로 본다. 그래서 첫 저장은 버전 2로 시작한다.
func (r UserSettings) Save(ctx context.Context, userSub string, settings ports.UserPreferences, expectedVersion int) (ports.UserSettings, error) {
	raw, err := json.Marshal(settings)
	if err != nil {
		return ports.UserSettings{}, err
	}
	if expectedVersion == 1 {
		return updateVersion(ctx, r.db(ctx), scanUserSettings, `INSERT INTO user_settings (user_sub,settings,version) VALUES ($1,$2,2)
			ON CONFLICT (user_sub) DO UPDATE SET settings=excluded.settings,version=user_settings.version+1,updated_at=now()
			WHERE user_settings.version=1 RETURNING settings,version`,
			"SELECT version FROM user_settings WHERE user_sub=$1", userSub, raw)
	}
	return updateVersion(ctx, r.db(ctx), scanUserSettings, `UPDATE user_settings SET settings=$2,version=version+1,updated_at=now()
		WHERE user_sub=$1 AND version=$3 RETURNING settings,version`,
		"SELECT version FROM user_settings WHERE user_sub=$1", userSub, raw, expectedVersion)
}
