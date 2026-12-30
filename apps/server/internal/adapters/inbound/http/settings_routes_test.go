package http

import (
	"context"
	"encoding/json"
	"testing"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type settingsStore struct{ value ports.UserSettings }

func (s *settingsStore) WithinTx(ctx context.Context, run func(context.Context) error) error {
	return run(ctx)
}
func (s *settingsStore) Get(context.Context, string) (ports.UserSettings, error) { return s.value, nil }
func (s *settingsStore) Save(_ context.Context, sub string, value ports.UserPreferences, version int) (ports.UserSettings, error) {
	if sub != "admin" {
		return s.value, domain.ErrForbidden
	}
	s.value = ports.UserSettings{UserPreferences: value, Version: version + 1}
	return s.value, nil
}

func TestUserSettingsHandlers(t *testing.T) {
	store := &settingsStore{value: ports.UserSettings{UserPreferences: ports.DefaultUserPreferences(), Version: 1}}
	service := &application.Service{Repositories: application.Repositories{Settings: store, Kit: kit.Kit{Tx: store}}}
	ctx := context.WithValue(context.Background(), userKey{}, domain.User{Sub: "admin"})
	check := func(response any, err error, want string) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(response)
		if err != nil || string(raw) != want {
			t.Fatalf("response = %s (%v), want %s", raw, err, want)
		}
	}
	response, err := HandleGetUserSettings(ctx, service, gen.GetUserSettingsRequestObject{})
	check(response, err, `{"capture_packages":[],"hide_amounts":false,"ledger_lock":false,"locale":"ko","nearby_enabled":false,"notify":{},"quiet_from":null,"quiet_to":null,"theme":"system","track_mode":"off","version":1}`)
	for body, want := range map[string]string{
		`{"version":1,"theme":"dark","quiet_from":"22:00","notify":{"budget":true}}`: `{"capture_packages":[],"hide_amounts":false,"ledger_lock":false,"locale":"ko","nearby_enabled":false,"notify":{"budget":true},"quiet_from":"22:00","quiet_to":null,"theme":"dark","track_mode":"off","version":2}`,
	} {
		var patch gen.UserSettingsPatch
		if err := json.Unmarshal([]byte(body), &patch); err != nil {
			t.Fatal(err)
		}
		saved, err := HandlePatchUserSettings(ctx, service, gen.PatchUserSettingsRequestObject{Body: &patch})
		check(saved, err, want)
	}
}
