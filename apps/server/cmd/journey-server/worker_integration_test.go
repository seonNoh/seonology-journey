package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/worker"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres"
	pgkit "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
	"git.seonology.com/seonology/seonology-journey/apps/server/migrations"
)

type fakeRates struct{ rates []application.FXRate }

func (f fakeRates) Rates(context.Context, time.Time) ([]application.FXRate, error) {
	return f.rates, nil
}

type memoryStorage struct {
	ports.StoragePort
	objects map[string]string
}

func (s memoryStorage) PutObject(_ context.Context, key, _ string, body io.Reader) error {
	data, err := io.ReadAll(body)
	s.objects[key] = string(data)
	return err
}

type jobFixture struct {
	stores  []*postgres.Store
	log     *slog.Logger
	storage memoryStorage
	system  map[string]func(context.Context, domain.OutboxJob) error
}

func (f jobFixture) exec(t *testing.T, ctx context.Context, sql string, args ...any) {
	t.Helper()
	_, err := f.stores[0].DB(ctx).Exec(ctx, sql, args...)
	must(t, err)
}

func (f jobFixture) count(t *testing.T, ctx context.Context, sql string, args ...any) (n int) {
	t.Helper()
	must(t, f.stores[0].DB(ctx).QueryRow(ctx, "SELECT count(*) FROM "+sql, args...).Scan(&n))
	return n
}

func TestWorkerIntegration(t *testing.T) {
	ctx := integrationContext(t)
	dsn := startPostgres(t, ctx)
	f := jobFixture{log: slog.New(slog.NewTextHandler(io.Discard, nil)), storage: memoryStorage{objects: map[string]string{}}}
	for range 2 {
		store, err := postgres.Open(ctx, dsn, migrations.Files)
		must(t, err)
		t.Cleanup(store.Close)
		f.stores = append(f.stores, store)
	}
	f.system = application.SystemJobs{Store: postgres.System{Store: f.stores[0]}, Tx: f.stores[0], Jobs: pgkit.Jobs{Source: f.stores[0]},
		Storage: f.storage, Log: f.log, FX: fakeRates{[]application.FXRate{
			{Date: time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC), Base: "JPY", Quote: "KRW", Source: "ecb", Rate: "10"}}}}.SystemJobHandlers()
	f.exec(t, ctx, "INSERT INTO users (sub,username,display_name) VALUES ('seon','seon','Seon')")
	for _, check := range []struct {
		name string
		run  func(*testing.T, context.Context, jobFixture)
	}{
		{"예약은 파드 2개에서 한 번", checkSchedules},
		{"임대가 끝난 작업을 이어받음", checkLease},
		{"끝난 작업 정리", checkPrune},
		{"보관 기간 정리", checkCleanup},
		{"환율과 미룬 지출", checkFX},
	} {
		t.Run(check.name, func(t *testing.T) { check.run(t, ctx, f) })
	}
}

func checkSchedules(t *testing.T, ctx context.Context, f jobFixture) {
	first := postgres.Schedules{Store: f.stores[0]}
	must(t, first.AlignInitialSchedules(ctx, worker.NextRun))
	if due := f.count(t, ctx, "schedules WHERE next_run_at<=now() OR last_run_at IS NOT NULL"); due != 0 {
		t.Fatalf("aligned schedules still due: %d", due)
	}
	f.exec(t, ctx, "UPDATE schedules SET next_run_at=now()-interval '3 days' WHERE name IN ('system.cleanup','ledger.recurring')")
	var wait sync.WaitGroup
	var mu sync.Mutex
	var names []string
	for i := range 8 {
		wait.Go(func() {
			got, err := postgres.Schedules{Store: f.stores[i%2]}.EnqueueDueSchedules(ctx, []string{application.SystemCleanupJob}, worker.NextRun)
			mu.Lock()
			defer mu.Unlock()
			names = append(names, got...)
			if err != nil {
				t.Error(err)
			}
		})
	}
	wait.Wait()
	if len(names) != 1 || f.count(t, ctx, "outbox_jobs WHERE dedup_key LIKE 'schedule:system.cleanup:%'") != 1 {
		t.Fatalf("enqueued = %v", names)
	}
	// 처리 함수가 없는 예약은 작업 없이 다음 시각으로 넘어간다.
	if f.count(t, ctx, "outbox_jobs WHERE job_type='ledger.recurring'") != 0 ||
		f.count(t, ctx, "schedules WHERE name IN ('system.cleanup','ledger.recurring') AND last_run_at IS NOT NULL AND next_run_at>now()") != 2 {
		t.Fatal("schedules did not advance")
	}
	f.exec(t, ctx, "DELETE FROM outbox_jobs")
}

func checkLease(t *testing.T, ctx context.Context, f jobFixture) {
	one, two := postgres.Outbox{Store: f.stores[0]}, postgres.Outbox{Store: f.stores[1]}
	scope := ports.OutboxScope{Only: []string{"job"}}
	_, err := pgkit.Jobs{Source: f.stores[0]}.EnqueueJob(ctx, kit.Job{Type: "job"})
	must(t, err)
	claim := func(o postgres.Outbox) []domain.OutboxJob {
		t.Helper()
		jobs, err := o.Claim(ctx, time.Now().UTC().Add(time.Second), scope, 1)
		must(t, err)
		return jobs
	}
	held := claim(one)
	if len(held) != 1 || held[0].LeaseUntil == nil || len(claim(two)) != 0 {
		t.Fatalf("first claim = %+v", held)
	}
	// 연장하면 3.3.0 서버가 보는 updated_at도 함께 움직인다.
	f.exec(t, ctx, "UPDATE outbox_jobs SET lease_until=now()+interval '5 seconds',updated_at=now()-interval '115 seconds'")
	must(t, one.RenewLease(ctx, held[0].ID, held[0].Attempts, 2*time.Minute))
	if f.count(t, ctx, "outbox_jobs WHERE lease_until>now()+interval '110 seconds' AND updated_at>now()-interval '10 seconds'") != 1 {
		t.Fatal("lease was not renewed")
	}
	// 파드가 강제로 꺼지면 연장이 멈추고 2분 뒤 다른 파드가 가져간다. 늦게 돌아온 파드는 저장하지 못한다.
	f.exec(t, ctx, "UPDATE outbox_jobs SET lease_until=now()-interval '1 second',updated_at=now()-interval '121 seconds'")
	taken := claim(two)
	if len(taken) != 1 || taken[0].Attempts != 2 {
		t.Fatalf("takeover = %+v", taken)
	}
	held[0].Status = domain.OutboxDone
	if err := one.Update(ctx, held[0]); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("late update = %v", err)
	}
	if err := one.RenewLease(ctx, held[0].ID, held[0].Attempts, time.Minute); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("late renewal = %v", err)
	}
	// 3.3.0 서버가 잡은 작업은 lease_until이 없다.
	f.exec(t, ctx, "UPDATE outbox_jobs SET lease_until=NULL,updated_at=now()-interval '100 seconds'")
	if len(claim(one)) != 0 {
		t.Fatal("claimed a job the old server still holds")
	}
	// 새 서버의 지난 임대가 남은 작업을 3.3.0 서버가 이어받으면 updated_at만 새로워진다.
	f.exec(t, ctx, "UPDATE outbox_jobs SET lease_until=now()-interval '10 minutes'")
	if len(claim(one)) != 0 {
		t.Fatal("claimed a job the old server took over")
	}
	f.exec(t, ctx, "UPDATE outbox_jobs SET updated_at=now()-interval '125 seconds'")
	if len(claim(one)) != 1 {
		t.Fatal("expired job of the old server was not claimed")
	}
	f.exec(t, ctx, "DELETE FROM outbox_jobs")
}

func checkPrune(t *testing.T, ctx context.Context, f jobFixture) {
	f.exec(t, ctx, `INSERT INTO outbox_jobs (id,job_type,payload,status,updated_at) SELECT gen_random_uuid(),'job','{}',s,now()-a
		FROM unnest(ARRAY['done','dead']) s, unnest(ARRAY[interval '6 days',interval '8 days']) a`)
	_, err := postgres.Outbox{Store: f.stores[0]}.Claim(ctx, time.Now().UTC(), ports.OutboxScope{Only: []string{"job"}}, 1)
	must(t, err)
	if f.count(t, ctx, "outbox_jobs WHERE status='done'") != 1 || f.count(t, ctx, "outbox_jobs WHERE status='dead'") != 2 {
		t.Fatal("unexpected jobs after pruning")
	}
	f.exec(t, ctx, "DELETE FROM outbox_jobs")
}

func checkCleanup(t *testing.T, ctx context.Context, f jobFixture) {
	old, kept := kitID(t), kitID(t)
	f.exec(t, ctx, `INSERT INTO trips (id,title,start_date,end_date,status,created_by,updated_by,deleted_at) VALUES
		($1,'old','2026-05-01','2026-05-02','completed','seon','seon',now()-interval '31 days'),
		($2,'kept','2026-05-01','2026-05-02','completed','seon','seon',now()-interval '29 days')`, old, kept)
	photo := func(trip *domain.ID, key, sha string) {
		t.Helper()
		f.exec(t, ctx, `INSERT INTO media_items (id,trip_id,uploader_sub,media_type,r2_original_key,sha256_hex,mime_type,byte_size)
			VALUES ($1,$2,'seon','photo',$3,$4,'image/jpeg',10)`, kitID(t), trip, key, strings.Repeat(sha, 64))
	}
	photo(nil, "daily", "a")
	photo(&old, "duplicate", "a") // 여행을 지우면 daily와 해시가 겹친다.
	photo(&old, "unique", "b")
	upload := func(key, status, expires string) {
		t.Helper()
		f.exec(t, ctx, `INSERT INTO media_uploads (id,media_id,role,r2_key,mime_type,byte_size,sha256_hex,status,created_by,expires_at)
			VALUES ($1,$2,'original',$3,'image/jpeg',10,$4,$5,'seon',now()+$6::text::interval)`, kitID(t), kitID(t), key, strings.Repeat("c", 64), status, expires)
	}
	upload("abandoned", "open", "-1 hour")
	upload("unique", "open", "-1 hour") // 3.3.0 서버가 확인하여 완료 기록이 없는 업로드
	upload("fresh", "open", "1 hour")
	upload("finished", "done", "-1 hour")
	f.exec(t, ctx, "UPDATE sync_changes SET changed_at=now()-interval '91 days' WHERE seq<=2")

	must(t, f.system[application.SystemCleanupJob](ctx, domain.OutboxJob{}))

	if f.count(t, ctx, "trips WHERE id=$1", old) != 0 || f.count(t, ctx, "trips WHERE id=$1", kept) != 1 {
		t.Fatal("trip retention is wrong")
	}
	if f.count(t, ctx, "media_items WHERE r2_original_key IN ('daily','unique') AND trip_id IS NULL AND deleted_at IS NULL") != 2 ||
		f.count(t, ctx, "media_items WHERE r2_original_key='duplicate' AND deleted_at IS NOT NULL") != 1 {
		t.Fatal("photos of the removed trip are wrong")
	}
	if f.count(t, ctx, "media_uploads") != 2 || f.count(t, ctx, `outbox_jobs WHERE job_type='media.delete_objects' AND payload='["abandoned"]'`) != 1 ||
		f.count(t, ctx, "outbox_jobs WHERE job_type='media.delete_objects'") != 1 {
		t.Fatal("expired uploads are wrong")
	}
	if f.count(t, ctx, "sync_head h WHERE h.first_seq=3 AND h.first_seq=(SELECT min(seq) FROM sync_changes)") != 1 {
		t.Fatal("first_seq does not match the oldest change")
	}
	list := f.storage.objects["backup/originals.tsv"]
	if strings.Count(list, "\n") != 2 || !strings.Contains(list, "daily\t"+strings.Repeat("a", 64)+"\t10\t") {
		t.Fatalf("originals = %q", list)
	}
	f.exec(t, ctx, "UPDATE sync_changes SET changed_at=now()-interval '91 days'")
	must(t, f.system[application.SystemCleanupJob](ctx, domain.OutboxJob{}))
	if f.count(t, ctx, "sync_head WHERE first_seq=last_seq+1") != 1 {
		t.Fatal("first_seq after removing every change is wrong")
	}
}

func checkFX(t *testing.T, ctx context.Context, f jobFixture) {
	trip, expense := kitID(t), kitID(t)
	f.exec(t, ctx, `INSERT INTO trips (id,title,start_date,end_date,status,created_by,updated_by)
		VALUES ($1,'fx','2026-05-01','2026-05-05','completed','seon','seon')`, trip)
	// 5월 3일은 휴일이므로 1일의 환율을 쓴다.
	f.exec(t, ctx, `INSERT INTO expenses (id,trip_id,category,merchant_name,amount,currency,spent_at,created_by)
		VALUES ($1,$2,'meal','식당',10000,'KRW','2026-05-03T12:00:00+09:00','seon')`, expense, trip)
	for range 2 {
		must(t, f.system[application.FXFetchJob](ctx, domain.OutboxJob{}))
	}
	if f.count(t, ctx, "ledger_transactions WHERE legacy_expense_id=$1 AND base_minor_jpy=1000", expense) != 1 || f.count(t, ctx, "fx_rates") != 1 {
		t.Fatal("expense was not moved exactly once")
	}
}
