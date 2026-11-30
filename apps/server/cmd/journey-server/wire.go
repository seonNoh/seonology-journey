package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"
	_ "time/tzdata"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	api "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/worker"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/ws"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/calendar"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
	"git.seonology.com/seonology/seonology-journey/apps/server/migrations"
)

func run(ctx context.Context, cfg config, log *slog.Logger, override func(*application.Providers)) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	startup, stopStartup := context.WithTimeout(ctx, 90*time.Second)
	defer stopStartup()
	store, err := postgres.Open(startup, cfg.DatabaseURL, migrations.Files)
	if err != nil {
		return errors.New("database startup failed")
	}
	defer store.Close()

	registry := prometheus.NewRegistry()
	requests := prometheus.NewCounterVec(prometheus.CounterOpts{Name: "journey_http_requests_total", Help: "HTTP responses by status."}, []string{"method", "route", "status"})
	latency := prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "journey_http_request_duration_seconds", Help: "HTTP request duration.",
		Buckets: []float64{.005, .01, .025, .05, .1, .15, .2, .3, .5, 1, 2, 5, 8}}, []string{"method", "route"})
	connections := prometheus.NewGauge(prometheus.GaugeOpts{Name: "journey_websocket_connections", Help: "Active WebSocket connections on this replica."})
	external := prometheus.NewCounterVec(prometheus.CounterOpts{Name: "journey_provider_calls_total", Help: "External provider requests by outcome."}, []string{"provider", "outcome"})
	cache := prometheus.NewCounterVec(prometheus.CounterOpts{Name: "journey_provider_cache_requests_total", Help: "Provider cache lookups by outcome."}, []string{"provider", "outcome"})
	confirm := prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "journey_media_confirm_stage_duration_seconds", Help: "Media confirmation stage duration.",
		Buckets: []float64{.0001, .001, .005, .01, .025, .05, .1, .15, .2, .3, .5, 1, 2, 5, 8}}, []string{"stage"})
	repositories := application.Repositories{
		Users: postgres.Users{Store: store}, Trips: postgres.Trips{Store: store}, Days: postgres.Days{Store: store}, Cards: postgres.Cards{Store: store},
		Media: postgres.Media{Store: store}, Expenses: postgres.Expenses{Store: store}, Checklists: postgres.Checklists{Store: store},
		CalendarConnections: postgres.CalendarConnections{Store: store}, CalendarMappings: postgres.CalendarMappings{Store: store},
		CalendarJobs: postgres.CalendarConnections{Store: store}, Cache: postgres.Cache{Store: store}, Outbox: postgres.Outbox{Store: store}, Tx: store, TripLocker: store,
		PhotoMatcher: postgres.Cards{Store: store}, BurstMatcher: postgres.Media{Store: store},
		JobFailures: postgres.Outbox{Store: store}, PushDevices: postgres.PushDevices{Store: store},
		Highlights: postgres.Highlights{Store: store},
	}
	outbox := postgres.Outbox{Store: store}
	registry.MustRegister(requests, latency, connections, external, cache, confirm, &outboxMetrics{store: outbox})
	hub := ws.NewHub(store, repositories.Trips, log, func(delta int) { connections.Add(float64(delta)) })
	unavailable := unavailableProvider{}
	providers := application.Providers{Transit: unavailable, Lodging: unavailable, Places: unavailable, Parser: unavailable,
		Embedding: unavailable, Curation: unavailable, Calendar: unavailable, OAuth: unavailable, Storage: unavailable, Events: hub}
	if cfg.ProviderEnv == nil {
		cfg.ProviderEnv = providerEnv
	}
	configureProviders(cfg, store, &providers, func(provider, outcome string) { cache.WithLabelValues(provider, outcome).Inc() })
	if override != nil {
		override(&providers)
	}
	service := &application.Service{
		Repositories: repositories, Providers: providers, Presence: hub,
		Config: application.Config{UploadMIME: cfg.UploadMIME, UploadLimit: cfg.UploadLimit, CalendarRedirectURI: calendar.RedirectURI,
			CalendarEncryptionKey: cfg.CalendarEncryptionKey,
			ObserveProvider:       func(provider, outcome string) { external.WithLabelValues(provider, outcome).Inc() },
			ObserveConfirm:        func(stage string, elapsed time.Duration) { confirm.WithLabelValues(stage).Observe(elapsed.Seconds()) }},
	}
	ready := hub.Start(ctx)
	select {
	case <-ready:
	case <-startup.Done():
		cancel()
		return errors.New("trip event listener startup failed")
	}
	handlers := make(map[string]worker.Handler)
	for kind, handler := range service.Jobs() {
		handlers[kind] = handler
	}
	processor := worker.Worker{Outbox: repositories.Outbox, Handlers: handlers, Log: log, Defer: outbox.Defer,
		Serial: []string{application.MediaAnalysisJob}, Timeouts: map[string]time.Duration{application.MediaAnalysisJob: 100 * time.Second}}

	auth := &api.Authenticator{Issuer: cfg.Issuer, Audience: cfg.Audience, ClientIDs: cfg.ClientIDs, AdminSubs: cfg.AdminSubs, Users: repositories.Users,
		JWKS: &api.KeySet{URL: cfg.JWKSURL, Client: &http.Client{Timeout: 8 * time.Second}}}
	handler := (&api.API{Service: service, Ready: store.Ping}).Handler()
	mux := http.NewServeMux()
	mux.Handle("GET /ws/v1/trips/{tripId}", ws.Handler{Auth: auth, Hub: hub, OriginPatterns: cfg.WSOriginPatterns, Context: ctx, Here: service, Alert: service.QueueContextAlert, PushSessions: repositories.PushDevices})
	mux.Handle("/", auth.RequireJourneyAdmin(handler))
	middleware := api.Middleware{Origins: cfg.Origins, JSONLimit: cfg.JSONLimit, MultipartLimit: cfg.UploadLimit + (64 << 10),
		Log: log, Requests: requests, Latency: latency}
	web := &http.Server{Addr: cfg.HTTPAddr, Handler: middleware.Wrap(mux), ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout: 30 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second}
	metricsMux := http.NewServeMux()
	metricsMux.Handle("GET /metrics", promhttp.HandlerFor(registry, promhttp.HandlerOpts{}))
	metrics := &http.Server{Addr: cfg.MetricsAddr, Handler: metricsMux, ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second}
	listen := net.ListenConfig{}
	webListener, err := listen.Listen(ctx, "tcp", web.Addr)
	if err != nil {
		cancel()
		return errors.New("HTTP listener failed")
	}
	defer func() { _ = webListener.Close() }()
	metricsListener, err := listen.Listen(ctx, "tcp", metrics.Addr)
	if err != nil {
		cancel()
		return errors.New("metrics listener failed")
	}
	defer func() { _ = metricsListener.Close() }()

	stopped := make(chan error, 2)
	go func() { stopped <- web.Serve(webListener) }()
	go func() { stopped <- metrics.Serve(metricsListener) }()
	var wait sync.WaitGroup
	wait.Go(func() { processor.Run(ctx) })
	select {
	case <-ctx.Done():
	case err = <-stopped:
	}
	cancel()
	shutdown, stop := context.WithTimeout(context.Background(), 10*time.Second)
	defer stop()
	_ = web.Shutdown(shutdown)
	_ = metrics.Shutdown(shutdown)
	wait.Wait()
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		return errors.New("listener stopped unexpectedly")
	}
	return nil
}

type outboxMetrics struct{ store postgres.Outbox }

var outboxSize = prometheus.NewDesc("journey_outbox_jobs", "Current outbox job count.", []string{"status"}, nil)

func (m *outboxMetrics) Describe(ch chan<- *prometheus.Desc) { ch <- outboxSize }

func (m *outboxMetrics) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	queued, dead, err := m.store.Counts(ctx)
	if err != nil {
		ch <- prometheus.NewInvalidMetric(outboxSize, errors.New("outbox counts unavailable"))
		return
	}
	ch <- prometheus.MustNewConstMetric(outboxSize, prometheus.GaugeValue, float64(queued), "queued")
	ch <- prometheus.MustNewConstMetric(outboxSize, prometheus.GaugeValue, float64(dead), "dead")
}

type unavailableProvider struct{}

func (unavailableProvider) SearchRoutes(_ context.Context, _ ports.TransitSearchQuery) (ports.Page[domain.TransitRoute], error) {
	var zero ports.Page[domain.TransitRoute]
	return zero, domain.ErrProviderUnavailable
}

func (unavailableProvider) SearchStations(_ context.Context, _ ports.PlaceSearchQuery) (ports.Page[domain.Station], error) {
	var zero ports.Page[domain.Station]
	return zero, domain.ErrProviderUnavailable
}

func (unavailableProvider) GetRealtimeStatus(_ context.Context, _ ports.RealtimeStatusQuery) (ports.RealtimeStatus, error) {
	var zero ports.RealtimeStatus
	return zero, domain.ErrProviderUnavailable
}

func (unavailableProvider) SearchLodging(_ context.Context, _ ports.PlaceSearchQuery) (ports.Page[domain.LodgingCandidate], error) {
	var zero ports.Page[domain.LodgingCandidate]
	return zero, domain.ErrProviderUnavailable
}

func (unavailableProvider) GetLodgingDetail(_ context.Context, _ ports.ProviderRef) (domain.LodgingCandidate, error) {
	var zero domain.LodgingCandidate
	return zero, domain.ErrProviderUnavailable
}

func (unavailableProvider) SearchPlaces(_ context.Context, _ ports.PlaceSearchQuery) (ports.Page[domain.Place], error) {
	var zero ports.Page[domain.Place]
	return zero, domain.ErrProviderUnavailable
}

func (unavailableProvider) ParseTravelVoucher(_ context.Context, _ ports.Document) (domain.VoucherDraft, error) {
	var zero domain.VoucherDraft
	return zero, domain.ErrProviderUnavailable
}

func (unavailableProvider) EmbedImage(_ context.Context, _ ports.Document) (domain.Embedding, error) {
	var zero domain.Embedding
	return zero, domain.ErrProviderUnavailable
}

func (unavailableProvider) EmbedText(_ context.Context, _ string) (domain.Embedding, error) {
	var zero domain.Embedding
	return zero, domain.ErrProviderUnavailable
}

func (unavailableProvider) SubmitAlbumCuration(_ context.Context, _ ports.AlbumCurationRequest) (string, error) {
	return "", domain.ErrProviderUnavailable
}

func (unavailableProvider) GetJobResult(_ context.Context, _ string) (ports.AlbumCurationResult, error) {
	var zero ports.AlbumCurationResult
	return zero, domain.ErrProviderUnavailable
}

func (unavailableProvider) UpsertCardEvent(_ context.Context, _ ports.CalendarEventRequest) (domain.CalendarEventMapping, error) {
	var zero domain.CalendarEventMapping
	return zero, domain.ErrProviderUnavailable
}

func (unavailableProvider) DeleteCardEvent(_ context.Context, _ ports.CalendarCredentials, _ domain.CalendarEventMapping) error {
	return domain.ErrProviderUnavailable
}

func (unavailableProvider) ListCalendars(_ context.Context, _ ports.CalendarCredentials, _ ports.PageRequest) (ports.Page[domain.CalendarListEntry], error) {
	var zero ports.Page[domain.CalendarListEntry]
	return zero, domain.ErrProviderUnavailable
}

func (unavailableProvider) PresignUpload(_ context.Context, _ ports.ObjectUpload) (ports.SignedURL, error) {
	var zero ports.SignedURL
	return zero, domain.ErrProviderUnavailable
}

func (unavailableProvider) PresignDownload(_ context.Context, _ string, _ time.Duration) (ports.SignedURL, error) {
	var zero ports.SignedURL
	return zero, domain.ErrProviderUnavailable
}

func (unavailableProvider) GetObjectBytes(_ context.Context, _ string, _ *ports.ByteRange) ([]byte, error) {
	var zero []byte
	return zero, domain.ErrProviderUnavailable
}

func (unavailableProvider) GetObjectContent(context.Context, string, *ports.ByteRange, int64) (ports.ObjectContent, error) {
	return ports.ObjectContent{}, domain.ErrProviderUnavailable
}

func (unavailableProvider) PutObject(_ context.Context, _ string, _ string, _ io.Reader) error {
	return domain.ErrProviderUnavailable
}

func (unavailableProvider) DeleteObject(_ context.Context, _ string) error {
	return domain.ErrProviderUnavailable
}

func (unavailableProvider) Exchange(context.Context, string, ports.CalendarConnectInput) (string, string, error) {
	return "", "", domain.ErrProviderUnavailable
}

func (unavailableProvider) Authorize(context.Context, string) (string, error) {
	return "", domain.ErrProviderUnavailable
}
