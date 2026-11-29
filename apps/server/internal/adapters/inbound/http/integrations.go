package http

import (
	"context"
	"strings"

	"golang.org/x/text/language"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

func requestLanguage(header *string) string {
	if header != nil {
		tags, _, err := language.ParseAcceptLanguage(*header)
		if err == nil {
			for _, tag := range tags {
				base, confidence := tag.Base()
				if confidence == language.Exact && (base.String() == "ko" || base.String() == "ja") {
					return base.String()
				}
			}
		}
	}
	return "ko"
}

func (a *API) AuthorizeGoogleCalendar(ctx context.Context, _ gen.AuthorizeGoogleCalendarRequestObject) (gen.AuthorizeGoogleCalendarResponseObject, error) {
	location, err := a.Service.OAuth.Authorize(ctx, sub(ctx))
	if err != nil {
		return nil, err
	}
	return gen.AuthorizeGoogleCalendar200JSONResponse{AuthorizationUrl: location}, nil
}

func (a *API) ListFailedJobs(ctx context.Context, req gen.ListFailedJobsRequestObject) (gen.ListFailedJobsResponseObject, error) {
	page, err := a.Service.ListFailedJobs(ctx, domain.ID(req.TripId), ports.PageRequest{Cursor: req.Params.Cursor, Limit: req.Params.Limit})
	if err != nil {
		return nil, err
	}
	return gen.ListFailedJobs200JSONResponse{Items: mapItems(page.Items, failedJobModel), NextCursor: nullableValue(page.NextCursor)}, nil
}

func failedJobModel(job domain.OutboxJob) gen.FailedJob {
	reason := "JOB_FAILED"
	if job.LastError != nil {
		switch *job.LastError {
		case "PROVIDER_UNAVAILABLE", "RATE_LIMITED", "DEADLINE_EXCEEDED", "VALIDATION_FAILED", "WORKER_LEASE_EXPIRED":
			reason = *job.LastError
		}
	}
	return gen.FailedJob{Id: gen.ID(job.ID), JobType: job.JobType, Reason: gen.FailedJobReason(reason), Attempts: job.Attempts, UpdatedAt: job.UpdatedAt}
}

func (a *API) RetryFailedJob(ctx context.Context, req gen.RetryFailedJobRequestObject) (gen.RetryFailedJobResponseObject, error) {
	if err := a.Service.RetryFailedJob(ctx, domain.ID(req.TripId), domain.ID(req.JobId)); err != nil {
		return nil, err
	}
	return gen.RetryFailedJob202Response{}, nil
}

func (a *API) ListTripHighlights(ctx context.Context, req gen.ListTripHighlightsRequestObject) (gen.ListTripHighlightsResponseObject, error) {
	items, err := a.Service.ListHighlights(ctx, domain.ID(req.TripId))
	if err != nil {
		return nil, err
	}
	return gen.ListTripHighlights200JSONResponse(mapItems(items, mediaItemModel)), nil
}

func (a *API) RegisterPushDevice(ctx context.Context, req gen.RegisterPushDeviceRequestObject) (gen.RegisterPushDeviceResponseObject, error) {
	in := req.Body
	device := ports.PushDevice{Provider: string(in.Provider)}
	switch device.Provider {
	case ports.PushFCM:
		if in.Token == nil || in.Endpoint != nil || in.P256dh != nil || in.Auth != nil {
			return nil, domain.ErrValidation
		}
		device.Endpoint = strings.TrimSpace(*in.Token)
	case ports.PushWeb:
		if in.Token != nil || in.Endpoint == nil || in.P256dh == nil || in.Auth == nil {
			return nil, domain.ErrValidation
		}
		device.Endpoint, device.P256DH, device.Auth = *in.Endpoint, *in.P256dh, *in.Auth
	default:
		return nil, domain.ErrValidation
	}
	id, err := a.Service.RegisterPushDevice(ctx, sub(ctx), device)
	if err != nil {
		return nil, err
	}
	return gen.RegisterPushDevice201JSONResponse{DeviceId: gen.ID(id)}, nil
}

func (a *API) DeletePushDevice(ctx context.Context, req gen.DeletePushDeviceRequestObject) (gen.DeletePushDeviceResponseObject, error) {
	if err := a.Service.DeletePushDevice(ctx, sub(ctx), domain.ID(req.DeviceId)); err != nil {
		return nil, err
	}
	return gen.DeletePushDevice204Response{}, nil
}

func (a *API) GetVAPIDPublicKey(context.Context, gen.GetVAPIDPublicKeyRequestObject) (gen.GetVAPIDPublicKeyResponseObject, error) {
	key, err := a.Service.Push.VAPIDPublicKey()
	if err != nil {
		return nil, err
	}
	return gen.GetVAPIDPublicKey200JSONResponse{PublicKey: key}, nil
}
