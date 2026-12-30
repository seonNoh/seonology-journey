package http

import (
	"context"
	"net/http"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

func (a *API) GetUserSettings(ctx context.Context, req gen.GetUserSettingsRequestObject) (gen.GetUserSettingsResponseObject, error) {
	return HandleGetUserSettings(ctx, a.Service, req)
}

func (a *API) PatchUserSettings(ctx context.Context, req gen.PatchUserSettingsRequestObject) (gen.PatchUserSettingsResponseObject, error) {
	return HandlePatchUserSettings(ctx, a.Service, req)
}

func (a *API) RestoreTrip(ctx context.Context, req gen.RestoreTripRequestObject) (gen.RestoreTripResponseObject, error) {
	return HandleRestoreTrip(ctx, a.Service, req)
}

// HandleGetUserSettings는 GET /api/v1/me/settings이다.
func HandleGetUserSettings(ctx context.Context, service *application.Service, _ gen.GetUserSettingsRequestObject) (gen.GetUserSettingsResponseObject, error) {
	value, err := service.GetUserSettings(ctx, sub(ctx))
	if err != nil {
		return nil, err
	}
	return gen.GetUserSettings200JSONResponse(userSettingsModel(value)), nil
}

// HandlePatchUserSettings는 PATCH /api/v1/me/settings이다.
func HandlePatchUserSettings(ctx context.Context, service *application.Service, req gen.PatchUserSettingsRequestObject) (gen.PatchUserSettingsResponseObject, error) {
	request, err := saveRequest(ctx, req.Params.IdempotencyKey, http.MethodPatch, "/api/v1/me/settings", req.Body)
	if err != nil {
		return nil, err
	}
	value, err := service.PatchUserSettings(ctx, request, userSettingsPatchInput(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.PatchUserSettings200JSONResponse(userSettingsModel(value)), nil
}

// HandleRestoreTrip은 POST /api/v1/trips/{tripId}/restore이다.
func HandleRestoreTrip(ctx context.Context, service *application.Service, req gen.RestoreTripRequestObject) (gen.RestoreTripResponseObject, error) {
	id := domain.ID(req.TripId)
	request, err := saveRequest(ctx, req.Params.IdempotencyKey, http.MethodPost, "/api/v1/trips/"+id.String()+"/restore", nil)
	if err != nil {
		return nil, err
	}
	value, err := service.RestoreTrip(ctx, request, id)
	if err != nil {
		return nil, err
	}
	return gen.RestoreTrip200JSONResponse(tripDetailModel(value)), nil
}

func saveRequest(ctx context.Context, key *gen.IdempotencyKey, method, path string, body any) (kit.Request, error) {
	hash, err := kit.RequestHash(body)
	return kit.Request{UserSub: sub(ctx), Key: (*domain.ID)(key), Method: method, Path: path, Hash: hash}, err
}

func userSettingsModel(value ports.UserSettings) gen.UserSettings {
	notify := value.Notify
	if notify == nil {
		notify = map[string]bool{}
	}
	return gen.UserSettings{
		CapturePackages: nonNil(value.CapturePackages),
		HideAmounts:     value.HideAmounts,
		LedgerLock:      value.LedgerLock,
		Locale:          gen.UserSettingsLocale(value.Locale),
		NearbyEnabled:   value.NearbyEnabled,
		Notify:          notify,
		QuietFrom:       nullableValue(value.QuietFrom),
		QuietTo:         nullableValue(value.QuietTo),
		Theme:           gen.UserSettingsTheme(value.Theme),
		TrackMode:       gen.UserSettingsTrackMode(value.TrackMode),
		Version:         int32(value.Version),
	}
}

func userSettingsPatchInput(body gen.UserSettingsPatch) ports.UserSettingsPatchInput {
	return ports.UserSettingsPatchInput{
		Version:         int(body.Version),
		Locale:          (*string)(body.Locale),
		Theme:           (*string)(body.Theme),
		HideAmounts:     body.HideAmounts,
		LedgerLock:      body.LedgerLock,
		QuietFrom:       mapPatch(body.QuietFrom, identity[string]),
		QuietTo:         mapPatch(body.QuietTo, identity[string]),
		Notify:          body.Notify,
		CapturePackages: body.CapturePackages,
		NearbyEnabled:   body.NearbyEnabled,
		TrackMode:       (*string)(body.TrackMode),
	}
}
