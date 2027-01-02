package main

import (
	"context"
	"log/slog"
	"maps"
	"time"

	api "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/ai"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/jmap"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres"
	pghousehold "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/household"
	pgkit "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	pgledger "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/ledger"
	pgmail "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/mailimport"
	pgnotices "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/notices"
	pgreceipts "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/receipts"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/push"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/statistics"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/household"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/mailimport"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/notices"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/receipts"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// stage6Deps는 6단계 서비스가 함께 쓰는 앞 단계의 서비스이다.
type stage6Deps struct {
	Config    config
	Store     *postgres.Store
	Jobs      pgkit.Jobs
	Ledger    *ledger.Service
	Repo      pgledger.Repository
	Receipts  *receipts.Service
	Cards     *application.Service
	Providers application.Providers
	Log       *slog.Logger
}

// stage6Services는 가계 현황, 정기 지출, 자동 수집이다.
type stage6Services struct {
	notices   *notices.Service
	plans     *ledger.Plans
	planned   ledger.PlannedService
	captures  *ledger.Captures
	imports   *ledger.Imports
	alerts    *ledger.Alerts
	household *household.Service
	mail      *mailimport.Service
	bookings  *receipts.Bookings
}

// newStage6는 가계부의 저장과 영수증의 자동 확정에도 6단계의 동작을 연결한다. 요청과 작업을 받기 전에 한 번만 부른다.
func newStage6(d stage6Deps) stage6Services {
	cfg, books := d.Config, d.Ledger
	var s stage6Services
	s.notices = &notices.Service{Tx: d.Store, Repo: pgnotices.Store{Source: d.Store}, Jobs: d.Jobs, Settings: d.Cards.Settings,
		Devices: d.Cards.PushDevices, Sender: noticeSender(d.Providers.Push), Log: d.Log}
	d.Receipts.Notifier = s.notices

	s.plans = &ledger.Plans{Ledger: books, Repo: d.Repo, Jobs: d.Jobs, Log: d.Log}
	s.planned = ledger.PlannedService{Service: books, Plans: s.plans}
	s.captures = &ledger.Captures{Ledger: books, Repo: d.Repo, Savepoints: d.Store, Jobs: d.Jobs, Cipher: cfg.LedgerSecret, Hasher: cfg.LedgerSecret,
		Notifier: s.notices, Log: d.Log}
	books.Installments = s.plans
	books.TransactionSaved = s.captures.TransactionSaved
	// 구매를 비공개로 바꾸면 영수증의 방문뿐 아니라 수수료 거래도 함께 가린다.
	books.AudienceChanged = audienceHooks(receiptVisits{receipts: pgreceipts.Store{Source: d.Store}, jobs: d.Jobs}.audienceChanged,
		s.plans.InstallmentAudienceChanged)

	s.imports = &ledger.Imports{Ledger: books, Repo: d.Repo, Jobs: d.Jobs, Cipher: cfg.LedgerSecret,
		Sink: s.captures, Previewer: s.captures, Matcher: s.captures, Log: d.Log}
	s.alerts = &ledger.Alerts{Ledger: books, Summary: s.planned, Repo: d.Repo, Upcoming: s.plans, Notifier: s.notices, Log: d.Log}
	s.household = &household.Service{Ledger: s.planned, Repo: pghousehold.Repository{Source: d.Store}, Upcoming: s.plans, Goals: s.plans,
		Providers: statisticsProviders(cfg), Log: d.Log}

	s.mail = &mailimport.Service{Config: cfg.Mail, Tx: d.Store, Repo: pgmail.Store{Source: d.Store}, Jobs: d.Jobs,
		Cipher: cfg.LedgerSecret, Hasher: cfg.LedgerSecret, Captures: s.captures, Scans: d.Receipts, Files: d.Providers.Storage, Log: d.Log}
	// 설정이 없으면 인터페이스를 비워 둔다. nil 포인터를 넣으면 nil과 같지 않아 설정이 없는 서버가 메일을 읽으려고 한다.
	if cfg.Mail.Enabled() {
		if mailbox, err := jmap.New(cfg.Mail, nil); err == nil {
			s.mail.Mailbox = mailbox
		} else {
			d.Log.Warn("mailbox unavailable")
		}
	}
	if reader, err := ai.NewLiteLLMMailReader(liteLLM(cfg)); err == nil {
		s.mail.Reader = reader
	}
	s.bookings = &receipts.Bookings{Tx: d.Store, Repo: pgreceipts.Store{Source: d.Store}, Cards: d.Cards, Read: d.Cards.Cards, Trips: d.Store}
	return s
}

// route는 API에 6단계의 기능을 넣는다. 월 요약은 남은 정기 지출까지 예상에 넣는 PlannedService로 바꾼다.
func (s stage6Services) route(server *api.API) {
	server.Ledger, server.Plans, server.Captures, server.Imports = s.planned, s.plans, s.captures, s.imports
	server.Household, server.Mail, server.Bookings = s.household, s.mail, s.bookings
}

type jobHandlers = map[string]func(context.Context, domain.OutboxJob) error

func (s stage6Services) jobs() []jobHandlers {
	return []jobHandlers{s.notices.JobHandlers(), s.plans.JobHandlers(), s.captures.JobHandlers(), s.imports.JobHandlers(),
		s.alerts.JobHandlers(), s.household.JobHandlers(), s.mail.JobHandlers()}
}

// jobLimit은 이 파드에서 동시에 실행할 수와 제한 시간이다.
type jobLimit struct {
	concurrency int
	timeout     time.Duration
}

var stage6Limits = map[string]jobLimit{
	ledger.RecurringJob:    {1, 2 * time.Minute},
	ledger.StatementsJob:   {1, 2 * time.Minute},
	ledger.SnapshotJob:     {1, 2 * time.Minute},
	ledger.BudgetCheckJob:  {1, 2 * time.Minute},
	ledger.WeeklyJob:       {1, 2 * time.Minute},
	ledger.MonthlyJob:      {1, 2 * time.Minute},
	household.BenchmarkJob: {1, 2 * time.Minute},
	ledger.TripSpendJob:    {1, time.Minute},
	ledger.ImportJob:       {1, 5 * time.Minute},
	ledger.CaptureMatchJob: {4, 20 * time.Second},
	notices.PushJob:        {4, notices.PushTimeout},
	mailimport.PollJob:     {1, 50 * time.Second},
	mailimport.ImportJob:   {1, time.Minute},
}

// limitJobs는 앞 단계의 값에 6단계의 값을 더한다.
func limitJobs(concurrency map[string]int, timeouts map[string]time.Duration) (map[string]int, map[string]time.Duration) {
	concurrency, timeouts = maps.Clone(concurrency), maps.Clone(timeouts)
	for kind, limit := range stage6Limits {
		concurrency[kind], timeouts[kind] = limit.concurrency, limit.timeout
	}
	return concurrency, timeouts
}

// noticeSender는 푸시 설정이 하나도 없으면 nil이다. 그때는 알림함에만 저장하고 보내는 작업을 등록하지 않는다.
func noticeSender(delivery ports.PushDelivery) notices.Sender {
	if devices, ok := delivery.(push.Devices); delivery == nil || ok && devices.FCM == nil && devices.Web == nil {
		return nil
	}
	return delivery
}

// statisticsProviders에는 키가 있는 통계만 넣는다. 없는 통계는 503으로 답하고 작업은 건너뛴다.
func statisticsProviders(cfg config) map[household.Source]household.Provider {
	const timeout = 30 * time.Second
	providers := map[household.Source]household.Provider{}
	if cfg.EStatAppID != "" {
		http := cfg.ProviderEnv.http("ESTAT")
		http.Timeout = timeout
		providers[household.SourceEStat] = statistics.NewEStat(http, cfg.EStatAppID)
	}
	if cfg.KosisAPIKey != "" {
		http := cfg.ProviderEnv.http("KOSIS")
		http.Timeout = timeout
		providers[household.SourceKosis] = statistics.NewKosis(http, cfg.KosisAPIKey)
	}
	return providers
}

// audienceHooks는 공개 범위가 바뀐 거래를 순서대로 넘긴다. 하나라도 실패하면 공개 범위도 바꾸지 않는다.
func audienceHooks(hooks ...func(context.Context, string, ledger.Transaction) error) func(context.Context, string, ledger.Transaction) error {
	return func(ctx context.Context, userSub string, saved ledger.Transaction) error {
		for _, hook := range hooks {
			if err := hook(ctx, userSub, saved); err != nil {
				return err
			}
		}
		return nil
	}
}
