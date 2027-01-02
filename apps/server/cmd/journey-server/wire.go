package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"slices"
	"sync"
	"time"
	_ "time/tzdata"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	api "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/worker"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/ws"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/calendar"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/fx"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres"
	pgdiscover "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/discover"
	pgkit "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	pgledger "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/ledger"
	pgmedia "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/media"
	pgplaces "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/places"
	pgreceipts "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/receipts"
	pgreview "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/review"
	pgshare "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/share"
	pgsync "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/syncer"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/discover"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media/convert"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/receipts"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/review"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/share"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/syncer"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	mediafile "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
	"git.seonology.com/seonology/seonology-journey/apps/server/migrations"
)

func run(ctx context.Context, cfg config, log *slog.Logger, override func(*application.Providers)) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	startup, stopStartup := context.WithTimeout(ctx, 90*time.Second)
	defer stopStartup()
	store, err := postgres.OpenWithTracer(startup, cfg.DatabaseURL, migrations.Files, postgres.RoundTripTracer{})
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
		Highlights: postgres.Highlights{Store: store}, Settings: postgres.UserSettings{Store: store}, Kit: pgkit.New(store),
	}
	outbox := postgres.Outbox{Store: store}
	registry.MustRegister(requests, latency, connections, external, cache, confirm, &outboxMetrics{store: outbox})
	roundTrips, jobDuration := api.NewRoundTripHistogram(), api.NewJobDurationHistogram()
	registry.MustRegister(roundTrips, jobDuration, postgres.NewPoolMetricsCollector(store.PoolStat), postgres.NewJobOldestWaitCollector(store.OldestJobWaits))
	jobs := pgkit.Jobs{Source: store}
	repositories.Cards = cardsWithLegs{Cards: postgres.Cards{Store: store}, jobs: jobs}
	changes := &syncer.Service{Repository: pgsync.Repository{Source: store}, Phones: pgsync.Phones{Source: store}, Jobs: jobs}
	syncHub := ws.NewSyncHub(ws.SyncConfig{LastSeq: changes.LastSeq, Push: changes.QueuePush, Log: log, Active: func(delta int) { connections.Add(float64(delta)) }})
	bus := ws.SharedBus{Store: store, Sync: syncHub, TripChannel: postgres.TripEventsChannel, SyncChannel: postgres.SyncChannel}
	hub := ws.NewHub(bus, repositories.Trips, log, func(delta int) { connections.Add(float64(delta)) })
	unavailable := unavailableProvider{}
	providers := application.Providers{Transit: unavailable, Lodging: unavailable, Places: unavailable, Parser: unavailable,
		Embedding: unavailable, Curation: unavailable, Calendar: unavailable, OAuth: unavailable, Storage: unavailable, Events: hub}
	if cfg.ProviderEnv == nil {
		cfg.ProviderEnv = providerEnv
	}
	placeAPIs := configureProviders(cfg, store, &providers, func(provider, outcome string) { cache.WithLabelValues(provider, outcome).Inc() })
	if override != nil {
		override(&providers)
	}
	observeProvider := func(provider, outcome string) { external.WithLabelValues(provider, outcome).Inc() }
	rates := fx.NewFrankfurter(cfg.ProviderEnv.http("FRANKFURTER"))
	ledgerRepo := pgledger.Repository{Source: store}
	ledgerService := &ledger.Service{Tx: store, Settings: ledgerRepo, Accounts: ledgerRepo, Categories: ledgerRepo, Merchants: ledgerRepo,
		Rules: ledgerRepo, Transactions: ledgerRepo, Budgets: ledgerRepo, Summaries: ledgerRepo, Settlements: ledgerRepo,
		Rates: ledgerRepo, History: ledgerRepo, Provider: ledger.NewFXProvider(rates.Rates)}
	repositories.ExpenseLedger = pgledger.Expenses{Repository: ledgerRepo, Ledger: ledgerService, Legacy: repositories.Expenses}
	service := &application.Service{
		Repositories: repositories, Providers: providers, Presence: hub,
		Config: application.Config{UploadMIME: cfg.UploadMIME, UploadLimit: cfg.UploadLimit, CalendarRedirectURI: calendar.RedirectURI,
			CalendarEncryptionKey: cfg.CalendarEncryptionKey,
			ObserveProvider:       observeProvider,
			ObserveConfirm:        func(stage string, elapsed time.Duration) { confirm.WithLabelValues(stage).Observe(elapsed.Seconds()) }},
	}
	receiptStore, matchStore := pgreceipts.Store{Source: store}, pgreceipts.MatchStore{Source: store}
	receiptService := &receipts.Service{Tx: store, Jobs: jobs, Repo: receiptStore, Trips: receiptStore, Matches: matchStore, Ledger: ledgerService,
		Merchants: ledgerRepo, Storage: providers.Storage, Recognizer: newReceiptRecognizer(cfg.ProviderEnv), Bookings: service, Log: log}
	matcher := &receipts.Matcher{Tx: store, Jobs: jobs, Receipts: receiptStore, Targets: matchStore, Transactions: ledgerRepo, Ledger: ledgerService}
	placeStore, signals := pgplaces.Store{Source: store}, pgplaces.SignalStore{Source: store}
	stage6 := newStage6(stage6Deps{Config: cfg, Store: store, Jobs: jobs, Ledger: ledgerService, Repo: ledgerRepo, Receipts: receiptService,
		Cards: service, Providers: providers, Log: log})
	recorder, err := places.NewRecorder(places.RecorderDeps{Tx: store, Jobs: jobs, Places: placeStore, Visits: placeStore, Zones: placeStore,
		Signals: signals, Receipts: signals, Coordinates: signals, Legs: signals, Ledger: ledgerService, Search: placeAPIs.Search, Log: log})
	if err != nil {
		return err
	}
	placeService, err := places.NewService(places.ServiceDeps{Tx: store, Places: placeStore, Visits: placeStore, Wishes: placeStore, Zones: placeStore,
		Recorder: recorder, Transactions: ledgerService, Storage: providers.Storage, Search: placeAPIs.Search, Google: placeAPIs.Details,
		HotPepper: placeAPIs.HotPepper, Links: placeAPIs.Links, Extractor: placeAPIs.Extractor, Log: log})
	if err != nil {
		return err
	}
	discoverStore := pgdiscover.Store{Source: store}
	discoverDeps := discover.ServiceDeps{Tx: store, Candidates: discoverStore, Recommendations: discoverStore, Weathers: discoverStore,
		Areas: placeStore, Places: placeService, BoundariesURL: cfg.BoundariesURL, Forecast: placeAPIs.Forecast, Snow: placeAPIs.Snow,
		Google: placeAPIs.Nearby, Routes: placeAPIs.Routes, Log: log}
	if providers.Push != nil {
		discoverDeps.Push = userPush{devices: repositories.PushDevices, sender: providers.Push}
	}
	discoverService, err := discover.NewService(discoverDeps)
	if err != nil {
		return err
	}
	converter, err := convert.New()
	if errors.Is(err, domain.ErrProviderUnavailable) { // libvips가 없는 개발 환경
		log.Warn("photo converter unavailable")
		converter, err = unavailable, nil
	}
	if err != nil {
		return errors.New("photo converter startup failed")
	}
	mediaStorage, ok := providers.Storage.(ports.MediaStoragePort)
	if !ok {
		mediaStorage = unavailable
	}
	analysis := pgmedia.AnalyzeStore{Source: store}
	analyzer := &media.Analyzer{Tx: store, Jobs: jobs, Store: analysis, Groups: analysis, Searches: analysis, Storage: mediaStorage,
		Vision: providers.Vision, Embedding: providers.Embedding, Frames: media.FFmpeg{}, Log: log, ObserveProvider: observeProvider}
	library, err := media.NewLibrary(media.LibraryDeps{Tx: store, Jobs: jobs, Store: pgmedia.LibraryStore{Source: store}, Storage: mediaStorage,
		Search: analyzer, Log: log})
	if err != nil {
		return err
	}
	uploads := &media.Uploads{Tx: store, Store: pgmedia.Uploads{Source: store}, Jobs: jobs, Storage: mediaStorage, Details: library,
		MIMETypes: cfg.UploadMIME, VideoLimit: cfg.MediaLimit, Log: log}
	mediaProcessor := &media.Processor{Tx: store, Jobs: jobs, Store: pgmedia.ProcessStore{Source: store}, Cards: postgres.Cards{Store: store},
		Areas: placeStore, Storage: mediaStorage, Converter: converter, Log: log, ObserveProvider: observeProvider}
	shares, err := share.NewService(share.Deps{Tx: store, Repo: pgshare.Store{Source: store}, Storage: mediaStorage, Converter: converter,
		ShareBaseURL: cfg.ShareBaseURL, APIBaseURL: cfg.APIBaseURL, Log: log})
	if err != nil {
		return err
	}
	registry.MustRegister(api.NewModelCostCollector(func(ctx context.Context) (string, error) {
		return receiptStore.ModelCostSince(ctx, monthStart(time.Now()))
	}))
	// 구독이 시작되면 변경 신호가 바로 올 수 있으므로 먼저 채운다.
	changes.Storage = providers.Storage
	changes.Sender, _ = providers.Push.(syncer.PushSender)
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
	system := application.SystemJobs{Store: postgres.System{Store: store}, Tx: store, Jobs: jobs, Storage: providers.Storage,
		FX: rates, Log: log, ObserveProvider: observeProvider}
	for _, group := range append([]jobHandlers{
		system.SystemJobHandlers(), receiptService.JobHandlers(), matcher.JobHandlers(), recorder.JobHandlers(), discoverService.JobHandlers(),
		mediaProcessor.JobHandlers(),
		analyzer.JobHandlers(), // service.Jobs()의 media.analyze를 바꾼다.
		shares.JobHandlers(),
	}, stage6.jobs()...) {
		for kind, handler := range group {
			handlers[kind] = handler
		}
	}
	handlers[syncer.PushJob] = changes.RunPush
	concurrency, timeouts := limitJobs(
		map[string]int{media.ProcessJob: 1, media.VerifyJob: 1, media.AnalyzeJob: 1, media.GroupJob: 1, share.CopyJob: 1, receipts.ParseJob: 2, receipts.MatchJob: 4,
			places.VisitClusterJob: 1, places.CardLegsJob: 2},
		map[string]time.Duration{media.ProcessJob: media.ProcessTimeout, media.VerifyJob: media.VerifyTimeout,
			media.AnalyzeJob: media.AnalyzeTimeout, media.GroupJob: media.GroupTimeout, share.CopyJob: share.CopyTimeout,
			application.SystemCleanupJob: 10 * time.Minute,
			receipts.ParseJob:            280 * time.Second, receipts.MatchJob: 20 * time.Second,
			places.VisitReceiptJob: time.Minute, places.VisitClusterJob: time.Minute, places.CardLegsJob: 30 * time.Second,
			places.TripCoordinatesJob: time.Minute, discover.WeatherJob: time.Minute, discover.WeekendJob: 2 * time.Minute})
	processor := worker.Worker{Outbox: repositories.Outbox, Handlers: handlers, Log: log, Defer: outbox.Defer, Concurrency: concurrency, Timeouts: timeouts,
		ObserveJob: api.ObserveJobDuration(jobDuration)}
	scheduler := worker.Scheduler{Store: postgres.Schedules{Store: store}, JobTypes: slices.Collect(maps.Keys(handlers)), Log: log}

	auth := &api.Authenticator{Issuer: cfg.Issuer, Audience: cfg.Audience, ClientIDs: cfg.ClientIDs, AdminSubs: cfg.AdminSubs, Users: repositories.Users,
		JWKS: &api.KeySet{URL: cfg.JWKSURL, Client: &http.Client{Timeout: 8 * time.Second}}}
	routes := &api.API{Service: service, Sync: changes, Receipts: receiptService,
		Review: &review.Service{Repository: pgreview.Repository{Source: store}, Storage: providers.Storage},
		Places: placeService, Batches: recorder, Discover: discoverService,
		Uploads: uploads, Library: library, Albums: library, Shares: shares,
		Tracks: &media.Tracks{Tx: store, Store: pgmedia.TrackStore{Source: store}},
		Ready:  store.Ping, ReadyLog: log}
	stage6.route(routes)
	handler := routes.Handler()
	mux := http.NewServeMux()
	mux.Handle("GET /ws/v1/trips/{tripId}", ws.Handler{Auth: auth, Hub: hub, OriginPatterns: cfg.WSOriginPatterns, Context: ctx, Here: service, Alert: service.QueueContextAlert, PushSessions: repositories.PushDevices})
	mux.Handle("GET /ws/v1/sync", ws.SyncHandler{Auth: auth, Hub: syncHub, OriginPatterns: cfg.WSOriginPatterns, Context: ctx, PushSessions: repositories.PushDevices})
	api.PublicRoutes{Shares: shares, Limits: api.NewPublicLimiter(), Log: log}.Register(mux) // 로그인 없이 받는 두 경로
	mux.Handle("/", auth.RequireJourneyAdmin(handler))
	middleware := api.Middleware{Origins: cfg.Origins, JSONLimit: cfg.JSONLimit, MultipartLimit: cfg.UploadLimit + (64 << 10),
		Log: log, Requests: requests, Latency: latency, WithRoundTripCounter: postgres.WithRoundTripCounter,
		ObserveRoundTrips: func(method, route string, trips int) { api.ObserveRoundTrips(roundTrips, method, route, trips) }}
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
	wait.Go(func() { scheduler.Run(ctx) })
	wait.Go(func() { syncHub.Run(ctx) })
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

var homeLocation = time.FixedZone("Asia/Tokyo", 9*60*60)

// monthStart는 모델 비용을 더하기 시작하는 시각이다. 가계부와 같이 도쿄 시간의 1일 0시이다.
func monthStart(at time.Time) time.Time {
	at = at.In(homeLocation)
	return time.Date(at.Year(), at.Month(), 1, 0, 0, 0, 0, homeLocation)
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

// 5단계의 업로드와 공유는 providers.Storage를 ports.MediaStoragePort로 바꿔 쓴다. R2 설정이 없어도 바꿀 수 있어야 한다.
var _ ports.MediaStoragePort = unavailableProvider{}

func (unavailableProvider) PresignObject(context.Context, ports.ObjectDownload) (ports.SignedURL, error) {
	return ports.SignedURL{}, domain.ErrProviderUnavailable
}

func (unavailableProvider) HeadObject(context.Context, string) (ports.ObjectInfo, error) {
	return ports.ObjectInfo{}, domain.ErrProviderUnavailable
}

func (unavailableProvider) OpenObject(context.Context, string, *ports.ByteRange) (ports.ObjectStream, error) {
	return ports.ObjectStream{}, domain.ErrProviderUnavailable
}

func (unavailableProvider) CreateMultipart(context.Context, string, string) (string, error) {
	return "", domain.ErrProviderUnavailable
}

func (unavailableProvider) PresignPart(context.Context, ports.PartUpload) (ports.SignedURL, error) {
	return ports.SignedURL{}, domain.ErrProviderUnavailable
}

func (unavailableProvider) ListParts(context.Context, string, string) ([]ports.ObjectPart, error) {
	return nil, domain.ErrProviderUnavailable
}

func (unavailableProvider) CompleteMultipart(context.Context, string, string, []ports.ObjectPart) error {
	return domain.ErrProviderUnavailable
}

func (unavailableProvider) AbortMultipart(context.Context, string, string) error {
	return domain.ErrProviderUnavailable
}

func (unavailableProvider) Thumbnails(context.Context, string, mediafile.Format) (media.Thumbnails, error) {
	return media.Thumbnails{}, domain.ErrProviderUnavailable
}

func (unavailableProvider) ShareCopy(context.Context, string, mediafile.Format) (media.Image, error) {
	return media.Image{}, domain.ErrProviderUnavailable
}

func (unavailableProvider) Exchange(context.Context, string, ports.CalendarConnectInput) (string, string, error) {
	return "", "", domain.ErrProviderUnavailable
}

func (unavailableProvider) Authorize(context.Context, string) (string, error) {
	return "", domain.ErrProviderUnavailable
}
