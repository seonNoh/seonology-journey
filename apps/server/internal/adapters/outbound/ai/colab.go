package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"time"

	shared "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// AlbumJobFormat is the input and result format of the registered Colab job type.
type AlbumJobFormat interface {
	Params(ports.AlbumCurationRequest) (map[string]any, error)
	Result(json.RawMessage, []json.RawMessage) (ports.AlbumCurationResult, error)
}

type ColabBatchConfig struct {
	HTTP        shared.HTTP
	JobType     string
	BearerToken string
	Format      AlbumJobFormat
	CacheTTL    time.Duration
}

func (cfg ColabBatchConfig) Validate() error {
	if !shared.HTTPURL(cfg.HTTP.BaseURL) || cfg.JobType == "" || cfg.Format == nil {
		return ErrNotConfigured
	}
	if cfg.CacheTTL < 0 {
		return domain.ErrValidation
	}
	return nil
}

type ColabBatchAdapter struct {
	cfg   ColabBatchConfig
	cache shared.Cache
}

var _ ports.BatchCurationPort = (*ColabBatchAdapter)(nil)

func NewColabBatchAdapter(cfg ColabBatchConfig, cache shared.Cache) (*ColabBatchAdapter, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	cfg.HTTP = cfg.HTTP.WithDefault("")
	return &ColabBatchAdapter{cfg, cache}, nil
}

func (a *ColabBatchAdapter) headers() http.Header {
	if a.cfg.BearerToken == "" {
		return nil
	}
	return http.Header{"Authorization": {"Bearer " + a.cfg.BearerToken}}
}

type colabJob struct {
	ID        string            `json:"job_id"`
	Type      string            `json:"job_type"`
	Status    string            `json:"status"`
	Result    json.RawMessage   `json:"result"`
	Artifacts []json.RawMessage `json:"artifacts"`
}

func (a *ColabBatchAdapter) SubmitAlbumCuration(ctx context.Context, r ports.AlbumCurationRequest) (string, error) {
	if !r.TripID.Valid() || len(r.Photos) == 0 {
		return "", domain.ErrValidation
	}
	params, err := a.cfg.Format.Params(r)
	if err != nil {
		return "", err
	}
	var job colabJob
	input := map[string]any{"job_type": a.cfg.JobType, "params": params}
	if err := a.cfg.HTTP.Request(ctx, http.MethodPost, "/v1/jobs", nil, a.headers(), input, &job); err != nil {
		return "", err
	}
	if job.ID == "" || job.Type != a.cfg.JobType || job.Status != "queued" {
		return "", shared.ErrUnavailable
	}
	return job.ID, nil
}

func (a *ColabBatchAdapter) GetJobResult(ctx context.Context, id string) (ports.AlbumCurationResult, error) {
	if id == "" {
		return ports.AlbumCurationResult{}, domain.ErrValidation
	}
	return shared.CachedUntil(ctx, a.cache, "colab_jobs", "result", [2]string{a.cfg.JobType, id},
		func(r ports.AlbumCurationResult, now time.Time) time.Time {
			if r.Status == domain.OutboxDone || r.Status == domain.OutboxDead {
				return now.Add(a.cfg.CacheTTL)
			}
			return now
		}, func() (ports.AlbumCurationResult, error) {
			var result ports.AlbumCurationResult
			var job colabJob
			err := a.cfg.HTTP.Request(ctx, http.MethodGet, "/v1/jobs/"+url.PathEscape(id), nil, a.headers(), nil, &job)
			if shared.Status(err) == http.StatusNotFound {
				return result, domain.ErrNotFound
			}
			if err != nil {
				return result, err
			}
			if job.ID != id || job.Type != a.cfg.JobType {
				return result, shared.ErrUnavailable
			}
			switch job.Status {
			case "queued":
				result.Status = domain.OutboxQueued
			case "running":
				result.Status = domain.OutboxRunning
			case "succeeded":
				result, err = a.cfg.Format.Result(job.Result, job.Artifacts)
				if err != nil {
					return ports.AlbumCurationResult{}, err
				}
				result.Status = domain.OutboxDone
			case "failed", "cancelled", "skipped":
				result.Status = domain.OutboxDead
			default:
				return result, shared.ErrUnavailable
			}
			return result, nil
		})
}
