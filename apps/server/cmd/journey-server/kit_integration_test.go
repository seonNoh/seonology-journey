package main

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres"
	pgkit "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/migrations"
)

type roundTrips struct{ queries, batches atomic.Int32 }

func (r *roundTrips) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	r.queries.Add(1)
	return ctx
}
func (r *roundTrips) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}
func (r *roundTrips) TraceBatchStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceBatchStartData) context.Context {
	r.batches.Add(1)
	return ctx
}
func (r *roundTrips) TraceBatchQuery(context.Context, *pgx.Conn, pgx.TraceBatchQueryData) {}
func (r *roundTrips) TraceBatchEnd(context.Context, *pgx.Conn, pgx.TraceBatchEndData)     {}

// kitFixture는 파드 2개처럼 저장소를 2개 열고, 관찰용 연결을 따로 둔다.
type kitFixture struct {
	stores []*postgres.Store
	watch  *pgx.Conn
	tracer *roundTrips
}

func (f kitFixture) kit(i int) kit.Kit { return pgkit.New(f.stores[i%len(f.stores)]) }

func (f kitFixture) count(t *testing.T, ctx context.Context, sql string, args ...any) int {
	t.Helper()
	var n int
	must(t, f.watch.QueryRow(ctx, sql, args...).Scan(&n))
	return n
}

func (f kitFixture) lastSeq(t *testing.T, ctx context.Context) int {
	t.Helper()
	return f.count(t, ctx, "SELECT last_seq FROM sync_head")
}

func kitID(t *testing.T) domain.ID {
	t.Helper()
	id, err := uuid.NewV7()
	must(t, err)
	return domain.ID(id)
}

func kitTrip(id domain.ID, title string) domain.Trip {
	at := time.Now().UTC().Truncate(time.Microsecond)
	return domain.Trip{ID: id, Title: title, StartDate: "2026-12-30", EndDate: "2026-12-31", Countries: []string{"JP"}, Regions: []string{}, Tags: []string{},
		Timezone: "Asia/Tokyo", Status: domain.TripPlanning, CreatedBy: "admin-1", UpdatedBy: "admin-1", Version: 1, CreatedAt: at, UpdatedAt: at}
}

func kitRequest(t *testing.T, body any) kit.Request {
	t.Helper()
	key := kitID(t)
	hash, err := kit.RequestHash(body)
	must(t, err)
	return kit.Request{UserSub: "admin-1", Key: &key, Method: "POST", Path: "/api/v1/trips", Hash: hash}
}

func TestKitIntegration(t *testing.T) {
	ctx := integrationContext(t)
	dsn := startPostgres(t, ctx)
	f := kitFixture{tracer: new(roundTrips)}
	first, err := postgres.OpenWithTracer(ctx, dsn, migrations.Files, f.tracer)
	must(t, err)
	t.Cleanup(first.Close)
	second, err := postgres.Open(ctx, dsn, migrations.Files)
	must(t, err)
	t.Cleanup(second.Close)
	f.stores = []*postgres.Store{first, second}
	f.watch, err = pgx.Connect(ctx, dsn)
	must(t, err)
	t.Cleanup(func() { _ = f.watch.Close(context.Background()) })
	for sub, name := range map[string]domain.Username{"admin-1": domain.UserSeon, "admin-2": domain.UserKkogu} {
		must(t, postgres.Users{Store: first}.Upsert(ctx, domain.User{Sub: sub, Username: name, DisplayName: string(name),
			Role: domain.RoleJourneyAdmin, HomeTZ: "Asia/Seoul", CreatedAt: time.Now().UTC()}))
	}

	t.Run("SameKeySavesOnce", func(t *testing.T) { checkSameKey(t, ctx, f) })
	t.Run("MismatchAndRollback", func(t *testing.T) { checkMismatchAndRollback(t, ctx, f) })
	t.Run("SkipStoreResponse", func(t *testing.T) { checkSkipStoreResponse(t, ctx, f) })
	t.Run("VersionConflict", func(t *testing.T) { checkVersionConflict(t, ctx, f) })
	t.Run("Jobs", func(t *testing.T) { checkJobs(t, ctx, f) })
	t.Run("ConcurrentSequence", func(t *testing.T) { checkSequence(t, ctx, f) })
	t.Run("SequenceFollowsCommitOrder", func(t *testing.T) { checkCommitOrder(t, ctx, f) })
	t.Run("Visibility", func(t *testing.T) { checkVisibility(t, ctx, f) })
	t.Run("ListenChannels", func(t *testing.T) { checkListenChannels(t, ctx, f) })
	t.Run("StoreHooks", func(t *testing.T) { checkStoreHooks(t, ctx, f) })
}

// 앞 요청이 커밋하기 전에 나머지 9건이 모두 키를 기다리는 상태를 만든 뒤 진행한다.
func checkSameKey(t *testing.T, ctx context.Context, f kitFixture) {
	const requests = 10
	trip := kitTrip(kitID(t), "same key")
	request := kitRequest(t, trip)
	before := f.lastSeq(t, ctx)
	var runs, replayed atomic.Int32
	results := make([]kit.Response[domain.Trip], requests)
	var group sync.WaitGroup
	for i := range requests {
		group.Go(func() {
			k := f.kit(i)
			trips := postgres.Trips{Store: f.stores[i%len(f.stores)]}
			result, err := kit.Save(ctx, k, request, func(ctx context.Context) (kit.Response[domain.Trip], error) {
				runs.Add(1)
				if err := trips.Create(ctx, trip); err != nil {
					return kit.Response[domain.Trip]{}, err
				}
				if _, err := k.Jobs.EnqueueJob(ctx, kit.Job{Type: "test.same_key", Payload: trip.ID}); err != nil {
					return kit.Response[domain.Trip]{}, err
				}
				if err := waitForKeyWaiters(ctx, f, requests-1); err != nil {
					return kit.Response[domain.Trip]{}, err
				}
				saved, err := trips.Get(ctx, trip.ID)
				return kit.Response[domain.Trip]{Status: 201, Body: saved}, err
			})
			if err != nil {
				t.Errorf("request %d: %v", i, err)
				return
			}
			if result.Replayed {
				replayed.Add(1)
			}
			results[i] = result
		})
	}
	group.Wait()
	if t.Failed() {
		return
	}
	if runs.Load() != 1 || replayed.Load() != requests-1 {
		t.Fatalf("runs %d, replayed %d", runs.Load(), replayed.Load())
	}
	want, err := json.Marshal(results[0].Body)
	must(t, err)
	for i, result := range results {
		body, err := json.Marshal(result.Body)
		must(t, err)
		if result.Status != 201 || string(body) != string(want) || result.Body.ID != trip.ID {
			t.Fatalf("response %d = %d %s, want %s", i, result.Status, body, want)
		}
	}
	if n := f.count(t, ctx, "SELECT count(*) FROM trips WHERE title='same key'"); n != 1 {
		t.Fatalf("trips = %d", n)
	}
	if n := f.count(t, ctx, "SELECT count(*) FROM idempotency_keys WHERE user_sub=$1 AND key=$2 AND status_code=201 AND response IS NOT NULL", request.UserSub, request.Key); n != 1 {
		t.Fatalf("idempotency keys = %d", n)
	}
	if n := f.count(t, ctx, "SELECT count(*) FROM outbox_jobs WHERE job_type='test.same_key'"); n != 1 {
		t.Fatalf("jobs = %d", n)
	}
	if after := f.lastSeq(t, ctx); after != before+1 {
		t.Fatalf("sequence moved from %d to %d", before, after)
	}
}

func waitForKeyWaiters(ctx context.Context, f kitFixture, want int) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	for {
		var waiting int
		if err := f.watch.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname=current_database()
			AND wait_event_type='Lock' AND query LIKE 'INSERT INTO idempotency_keys%'`).Scan(&waiting); err != nil {
			return err
		}
		if waiting == want {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
}

func checkMismatchAndRollback(t *testing.T, ctx context.Context, f kitFixture) {
	k, trips := f.kit(0), postgres.Trips{Store: f.stores[0]}
	trip := kitTrip(kitID(t), "rollback")
	request := kitRequest(t, trip)
	failed := errors.New("failed after saving")
	save := func(request kit.Request, fail error) (kit.Response[domain.ID], error) {
		return kit.Save(ctx, k, request, func(ctx context.Context) (kit.Response[domain.ID], error) {
			if err := trips.Create(ctx, trip); err != nil {
				return kit.Response[domain.ID]{}, err
			}
			if _, err := k.Jobs.EnqueueJob(ctx, kit.Job{Type: "test.rollback"}); err != nil {
				return kit.Response[domain.ID]{}, err
			}
			return kit.Response[domain.ID]{Status: 201, Body: trip.ID}, fail
		})
	}
	saved := func() int {
		return f.count(t, ctx, `SELECT (SELECT count(*) FROM trips WHERE id=$1) + (SELECT count(*) FROM idempotency_keys WHERE key=$2)
			+ (SELECT count(*) FROM outbox_jobs WHERE job_type='test.rollback')`, trip.ID, request.Key)
	}
	before := f.lastSeq(t, ctx)
	if _, err := save(request, failed); !errors.Is(err, failed) {
		t.Fatal(err)
	}
	if n := saved(); n != 0 || f.lastSeq(t, ctx) != before {
		t.Fatalf("rolled back rows = %d, sequence %d", n, f.lastSeq(t, ctx))
	}
	result, err := save(request, nil)
	must(t, err)
	if result.Replayed || result.Body != trip.ID || saved() != 3 {
		t.Fatalf("retry = %+v, rows %d", result, saved())
	}
	changed := kitRequest(t, "different body")
	changed.Key = request.Key
	if _, err := save(changed, nil); !errors.Is(err, domain.ErrIdempotencyMismatch) {
		t.Fatal(err)
	}
	moved := request
	moved.Path += "/other"
	if _, err := save(moved, nil); !errors.Is(err, domain.ErrIdempotencyMismatch) {
		t.Fatal(err)
	}
	result, err = save(request, nil)
	must(t, err)
	if !result.Replayed || result.Status != 201 || result.Body != trip.ID || saved() != 3 {
		t.Fatalf("replay = %+v, rows %d", result, saved())
	}
	// 앱 1.15.1은 키를 보내지 않는다. 같은 자료를 다시 보내면 기존과 같이 중복 오류이다.
	if _, err := save(kit.Request{}, nil); !errors.Is(err, domain.ErrAlreadyExists) {
		t.Fatal(err)
	}
}

func checkSkipStoreResponse(t *testing.T, ctx context.Context, f kitFixture) {
	request := kitRequest(t, "signed")
	run := func(context.Context) (kit.Response[string], error) {
		return kit.Response[string]{Status: 200, Body: "signed-1"}, nil
	}
	rebuild := kit.SkipStoreResponse(func(context.Context) (string, error) { return "signed-2", nil })
	for i, want := range []string{"signed-1", "signed-2"} {
		result, err := kit.Save(ctx, f.kit(i), request, run, rebuild)
		must(t, err)
		if result.Body != want || result.Status != 200 || result.Replayed != (i == 1) {
			t.Fatalf("response %d = %+v", i, result)
		}
	}
	if n := f.count(t, ctx, "SELECT count(*) FROM idempotency_keys WHERE key=$1 AND status_code=200 AND response IS NULL", request.Key); n != 1 {
		t.Fatal("signed response was stored")
	}
}

func checkVersionConflict(t *testing.T, ctx context.Context, f kitFixture) {
	trips := postgres.Trips{Store: f.stores[0]}
	trip := kitTrip(kitID(t), "version")
	must(t, trips.Create(ctx, trip))
	request := kitRequest(t, "version")
	update := func(id domain.ID, version int) (kit.Response[domain.Trip], error) {
		return kit.Save(ctx, f.kit(0), request, func(ctx context.Context) (kit.Response[domain.Trip], error) {
			changed := trip
			changed.ID = id
			saved, err := trips.Update(ctx, changed, version)
			return kit.Response[domain.Trip]{Status: 200, Body: saved}, err
		})
	}
	_, err := update(trip.ID, 9)
	assertConflict(t, err, 1)
	if _, err := update(kitID(t), 1); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal(err)
	}
	result, err := update(trip.ID, 1)
	must(t, err)
	if result.Replayed || result.Body.Version != 2 {
		t.Fatalf("update after conflict = %+v", result)
	}
}

func checkJobs(t *testing.T, ctx context.Context, f kitFixture) {
	k, owner := f.kit(0), "admin-1"
	runAt := time.Now().UTC().Add(24 * time.Hour).Truncate(time.Microsecond)
	job := kit.Job{Type: "test.job", DedupKey: "test.job:1", Payload: map[string]int{"n": 1}, OwnerSub: &owner, RunAt: runAt, MaxAttempts: 2}
	for i, want := range []bool{true, false} {
		added, err := k.Jobs.EnqueueJob(ctx, job)
		must(t, err)
		if added != want {
			t.Fatalf("enqueue %d = %t", i, added)
		}
	}
	for range 2 {
		added, err := k.Jobs.EnqueueJob(ctx, kit.Job{Type: "test.job"})
		must(t, err)
		if !added {
			t.Fatal("job without a key was not added")
		}
	}
	if n := f.count(t, ctx, `SELECT count(*) FROM outbox_jobs WHERE dedup_key='test.job:1' AND owner_sub='admin-1' AND next_run_at=$1
		AND max_attempts=2 AND status='queued' AND payload='{"n":1}'`, runAt); n != 1 {
		t.Fatal("delayed job was stored incorrectly")
	}
	if n := f.count(t, ctx, `SELECT count(*) FROM outbox_jobs WHERE job_type='test.job' AND dedup_key IS NULL AND next_run_at<=now()
		AND max_attempts=6 AND owner_sub IS NULL`); n != 2 {
		t.Fatalf("immediate jobs = %d", n)
	}
}

// 저장이 진행되는 동안 다른 연결이 커서를 옮기며 읽는다. 순번과 커밋 순서가 다르거나 빈 번호가 있으면
// 읽은 순번이 이어지지 않는다.
func checkSequence(t *testing.T, ctx context.Context, f kitFixture) {
	const saves = 100
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	base := f.lastSeq(t, ctx)
	ids := make([]domain.ID, saves)
	for i := range ids {
		ids[i] = kitID(t)
	}
	start := make(chan struct{})
	var group sync.WaitGroup
	for i, id := range ids {
		request := kitRequest(t, i)
		group.Go(func() {
			<-start
			store := f.stores[i%len(f.stores)]
			_, err := kit.Save(ctx, f.kit(i), request, func(ctx context.Context) (kit.Response[domain.ID], error) {
				if err := (postgres.Trips{Store: store}).Create(ctx, kitTrip(id, "sequence")); err != nil {
					return kit.Response[domain.ID]{}, err
				}
				// 넣은 순서와 커밋하는 순서를 섞는다.
				_, err := store.DB(ctx).Exec(ctx, "SELECT pg_sleep($1)", float64(i*7%10)/200)
				return kit.Response[domain.ID]{Status: 201, Body: id}, err
			})
			if err != nil {
				t.Errorf("save %d: %v", i, err)
			}
		})
	}
	done := make(chan struct{})
	go func() { group.Wait(); close(done) }()
	close(start)

	var seen []domain.ID
	reads, cursor := 0, base
	for finished := false; ; {
		rows, err := f.watch.Query(ctx, "SELECT seq,entity_id FROM sync_changes WHERE seq>$1 ORDER BY seq", cursor)
		must(t, err)
		if rows.Next() {
			reads++
			for ok := true; ok; ok = rows.Next() {
				var seq int
				var entity string
				must(t, rows.Scan(&seq, &entity))
				if seq != cursor+1 {
					t.Fatalf("sequence %d follows %d", seq, cursor)
				}
				cursor = seq
				id, err := domain.ParseID(entity)
				must(t, err)
				seen = append(seen, id)
			}
		}
		rows.Close()
		must(t, rows.Err())
		if finished {
			break
		}
		select {
		case <-done:
			finished = true // 마지막 커밋까지 한 번 더 읽는다.
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(2 * time.Millisecond):
		}
	}
	if t.Failed() {
		return
	}
	if len(seen) != saves || cursor != base+saves || f.lastSeq(t, ctx) != cursor {
		t.Fatalf("read %d changes up to %d from %d", len(seen), cursor, base)
	}
	if reads < 2 {
		t.Fatalf("all changes appeared in %d read", reads)
	}
	for _, id := range ids {
		if !slices.Contains(seen, id) {
			t.Fatalf("change for %s is missing", id)
		}
	}
	t.Logf("%d changes in %d reads", len(seen), reads)
}

// 먼저 저장한 트랜잭션이 나중에 커밋하면 순번도 나중이다.
func checkCommitOrder(t *testing.T, ctx context.Context, f kitFixture) {
	slow, fast := kitTrip(kitID(t), "slow"), kitTrip(kitID(t), "fast")
	base := f.lastSeq(t, ctx)
	must(t, f.stores[0].WithinTx(ctx, func(outer context.Context) error {
		if err := (postgres.Trips{Store: f.stores[0]}).Create(outer, slow); err != nil {
			return err
		}
		return postgres.Trips{Store: f.stores[1]}.Create(ctx, fast)
	}))
	for seq, id := range []domain.ID{fast.ID, slow.ID} {
		if n := f.count(t, ctx, "SELECT count(*) FROM sync_changes WHERE seq=$1 AND entity_id=$2", base+seq+1, id.String()); n != 1 {
			t.Fatalf("sequence %d is not %s", base+seq+1, id)
		}
	}
}

func checkVisibility(t *testing.T, ctx context.Context, f kitFixture) {
	mine, theirs := kitID(t), kitID(t)
	shared := kitTrip(kitID(t), "shared")
	base := f.lastSeq(t, ctx)
	must(t, postgres.Trips{Store: f.stores[0]}.Create(ctx, shared))
	for id, sub := range map[domain.ID]string{mine: "admin-1", theirs: "admin-2"} {
		_, err := f.watch.Exec(ctx, "INSERT INTO notifications (id,user_sub,kind,dedup_key) VALUES ($1,$2,'test',$3)", id, sub, id.String())
		must(t, err)
	}
	read := func(sql string, args ...any) []string {
		rows, err := f.stores[0].DB(ctx).Query(ctx, sql, args...)
		must(t, err)
		ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
		must(t, err)
		slices.Sort(ids)
		return ids
	}
	sorted := func(ids ...domain.ID) []string {
		values := make([]string, 0, len(ids))
		for _, id := range ids {
			values = append(values, id.String())
		}
		slices.Sort(values)
		return values
	}
	for sub, own := range map[string]domain.ID{"admin-1": mine, "admin-2": theirs} {
		if got := read("SELECT n.id::text FROM notifications n WHERE "+pgkit.VisibleClause("n", 1), sub); !slices.Equal(got, sorted(own)) {
			t.Errorf("%s notifications = %v", sub, got)
		}
		// 변경 목록에는 공동 행과 비공개 행이 함께 있다.
		got := read("SELECT entity_id FROM sync_changes WHERE seq>$2 AND "+pgkit.VisibleClause("", 1), sub, base)
		if !slices.Equal(got, sorted(own, shared.ID)) {
			t.Errorf("%s changes = %v", sub, got)
		}
	}
}

func checkListenChannels(t *testing.T, ctx context.Context, f kitFixture) {
	type notice struct{ channel, payload string }
	store := f.stores[1]
	listen, stop := context.WithCancel(ctx)
	defer stop()
	ready, received, done := make(chan struct{}), make(chan notice, 10), make(chan error, 1)
	go func() {
		done <- store.ListenChannels(listen, []string{postgres.TripEventsChannel, postgres.SyncChannel}, func() { close(ready) },
			func(channel, payload string) { received <- notice{channel, payload} })
	}()
	expect := func(want notice) {
		t.Helper()
		select {
		case got := <-received:
			if got != want {
				t.Fatalf("notice = %+v, want %+v", got, want)
			}
		case err := <-done:
			t.Fatal(err)
		case <-time.After(30 * time.Second):
			t.Fatalf("no notice, want %+v", want)
		}
	}
	select {
	case <-ready:
	case err := <-done:
		t.Fatal(err)
	}
	if used := store.PoolStat().AcquiredConns(); used != 1 {
		t.Fatalf("listening uses %d connections", used)
	}
	must(t, f.stores[0].Publish(ctx, "presence"))
	expect(notice{postgres.TripEventsChannel, "presence"})
	must(t, postgres.Trips{Store: f.stores[0]}.Create(ctx, kitTrip(kitID(t), "listen")))
	expect(notice{postgres.SyncChannel, ""})
	must(t, f.stores[0].PublishEvent(ctx, `{"n": 1}`))
	expect(notice{postgres.TripEventsChannel, `{"n": 1}`})
	stop()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if used := store.PoolStat().AcquiredConns(); used != 0 {
		t.Fatalf("%d connections remain after listening", used)
	}
	// 풀로 돌아간 연결은 알림을 더 받지 않는다.
	must(t, store.WithinTx(ctx, func(ctx context.Context) error {
		var channels int
		err := store.DB(ctx).QueryRow(ctx, "SELECT count(*) FROM pg_listening_channels()").Scan(&channels)
		if err == nil && channels != 0 {
			t.Errorf("pooled connection still listens to %d channels", channels)
		}
		return err
	}))
}

func checkStoreHooks(t *testing.T, ctx context.Context, f kitFixture) {
	store := f.stores[0]
	if limit := store.PoolStat().MaxConns(); limit != 10 {
		t.Fatalf("max connections = %d", limit)
	}
	if open := store.PoolStat().TotalConns(); open < 2 {
		t.Fatalf("open connections = %d", open)
	}
	queries, batches := f.tracer.queries.Load(), f.tracer.batches.Load()
	batch := &pgx.Batch{}
	batch.Queue("SELECT 1")
	batch.Queue("SELECT 2")
	must(t, store.DB(ctx).SendBatch(ctx, batch).Close())
	var one int
	must(t, store.DB(ctx).QueryRow(ctx, "SELECT 1").Scan(&one))
	if q, b := f.tracer.queries.Load()-queries, f.tracer.batches.Load()-batches; q != 1 || b != 1 {
		t.Fatalf("traced %d queries, %d batches", q, b)
	}

	trip := kitTrip(kitID(t), "trash")
	must(t, postgres.Trips{Store: store}.Create(ctx, trip))
	lock := func(run func(context.Context, domain.ID) error) error {
		return store.WithinTx(ctx, func(ctx context.Context) error { return run(ctx, trip.ID) })
	}
	must(t, lock(store.LockTrip))
	_, err := f.watch.Exec(ctx, "UPDATE trips SET deleted_at=now(),version=version+1 WHERE id=$1", trip.ID)
	must(t, err)
	if err := lock(store.LockTrip); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal(err)
	}
	must(t, lock(store.LockTripIncludingDeleted))
	if err := store.LockTrip(ctx, trip.ID); err == nil {
		t.Fatal("locked a trip without a transaction")
	}
}
