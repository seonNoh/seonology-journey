package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/worker"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
	"git.seonology.com/seonology/seonology-journey/apps/server/migrations"
)

func TestRepositoryIntegration(t *testing.T) {
	ctx := integrationContext(t)
	dsn := startPostgres(t, ctx)
	stores := make([]*postgres.Store, 2)
	migrationErrors := make([]error, len(stores))
	var wg sync.WaitGroup
	for index := range stores {
		wg.Go(func() { stores[index], migrationErrors[index] = postgres.Open(ctx, dsn, migrations.Files) })
	}
	wg.Wait()
	for index, err := range migrationErrors {
		must(t, err)
		t.Cleanup(stores[index].Close)
	}
	conn, err := pgx.Connect(ctx, dsn)
	must(t, err)
	defer func() { _ = conn.Close(ctx) }()
	var count int
	var owner bool
	must(t, conn.QueryRow(ctx, "SELECT count(*) FROM journey_schema_migrations").Scan(&count))
	must(t, conn.QueryRow(ctx, "SELECT rolsuper FROM pg_roles WHERE rolname=current_user").Scan(&owner))
	if count != 18 || owner {
		t.Fatalf("migration count %d, superuser %t", count, owner)
	}
	r := stores[0]
	identity := func() domain.ID {
		v, err := uuid.NewV7()
		must(t, err)
		return domain.ID(v)
	}
	stamp := time.Now().UTC().Truncate(time.Microsecond)
	user := domain.User{Sub: "admin-1", Username: domain.UserSeon, DisplayName: "Seon", Role: domain.RoleJourneyAdmin, HomeTZ: "Asia/Seoul", CreatedAt: stamp}
	users := postgres.Users{Store: r}
	must(t, users.Upsert(ctx, user))
	loadedUser, err := users.Get(ctx, user.Sub)
	must(t, err)
	if loadedUser.Username != user.Username {
		t.Fatal(loadedUser.Username)
	}
	user.DisplayName = "New name"
	must(t, users.Upsert(ctx, user))

	trip := domain.Trip{ID: identity(), Title: "S1", StartDate: "2026-11-29", EndDate: "2026-11-29", Countries: []string{"JP"},
		Timezone: "Asia/Tokyo", Status: domain.TripPlanning, CreatedBy: user.Sub, UpdatedBy: user.Sub, CreatedAt: stamp, UpdatedAt: stamp}
	trips := postgres.Trips{Store: r}
	must(t, trips.Create(ctx, trip))
	loadedTrip, err := trips.Get(ctx, trip.ID)
	must(t, err)
	if loadedTrip.Version != 1 || loadedTrip.StartDate != trip.StartDate {
		t.Fatalf("trip = %+v", loadedTrip)
	}
	tripPage, err := trips.List(ctx, ports.TripListQuery{Status: &trip.Status})
	must(t, err)
	if len(tripPage.Items) != 1 {
		t.Fatal("trip list missing row")
	}
	loadedTrip, err = trips.Update(ctx, loadedTrip, 1)
	must(t, err)
	assertConflict(t, func() error { _, err := trips.Update(ctx, trip, 1); return err }(), 2)

	day := domain.TripDay{ID: identity(), TripID: trip.ID, DayNumber: 1, TravelDate: trip.StartDate}
	days := postgres.Days{Store: r}
	must(t, days.CreateMany(ctx, []domain.TripDay{day}))
	day, err = days.Get(ctx, trip.ID, day.ID)
	must(t, err)
	must(t, err)
	dayList, err := days.ListByTrip(ctx, trip.ID)
	must(t, err)
	if len(dayList) != 1 || day.Version != 1 {
		t.Fatalf("day list = %+v", dayList)
	}
	must(t, days.Update(ctx, day))
	assertConflict(t, days.Update(ctx, day), 2)

	cards := postgres.Cards{Store: r}
	card := domain.PlanCard{ID: identity(), TripID: trip.ID, DayID: &day.ID, Title: "Schedule", Category: domain.CategorySchedule,
		Status: domain.CardConfirmed, StartAt: &stamp, Timezone: trip.Timezone, SortOrder: 1000, GeofenceRadiusM: 350,
		Geom: &domain.Point{Lat: 35.5, Lng: 139.5}, Details: &domain.ScheduleDetails{}, CreatedBy: user.Sub, UpdatedBy: user.Sub, CreatedAt: stamp, UpdatedAt: stamp}
	must(t, cards.Create(ctx, card))
	card, err = cards.Get(ctx, card.ID)
	must(t, err)
	if card.Geom == nil || *card.Geom != (domain.Point{Lat: 35.5, Lng: 139.5}) {
		t.Fatalf("card location = %+v", card.Geom)
	}
	cardList, err := cards.List(ctx, trip.ID, ports.CardListQuery{DayID: &day.ID})
	must(t, err)
	if len(cardList.Items) != 1 {
		t.Fatal("card list missing row")
	}
	near, err := cards.ListNearby(ctx, trip.ID, ports.NearbyCardQuery{Point: domain.Point{Lat: 35.5001, Lng: 139.5}, At: stamp, RadiusM: 500})
	must(t, err)
	far, err := cards.ListNearby(ctx, trip.ID, ports.NearbyCardQuery{Point: domain.Point{Lat: 36.5, Lng: 139.5}, At: stamp, RadiusM: 500})
	must(t, err)
	if len(near) != 1 || near[0].DistanceM < 10 || near[0].DistanceM > 12 || len(far) != 0 {
		t.Fatalf("geography near=%+v far=%+v", near, far)
	}
	for _, point := range []*domain.Point{card.Geom, nil} {
		match, err := cards.MatchPhoto(ctx, trip.ID, stamp, point)
		must(t, err)
		if match != card.ID {
			t.Fatal("incorrect photo match")
		}
	}
	_, err = cards.Update(ctx, card, 1)
	must(t, err)
	assertConflict(t, func() error { _, err := cards.Update(ctx, card, 1); return err }(), 2)

	mediaRepo := postgres.Media{Store: r}
	embedding := domain.Embedding{1}
	media := domain.MediaItem{ID: identity(), TripID: &trip.ID, DayID: &day.ID, CardID: &card.ID, UploaderSub: user.Sub, MediaType: domain.MediaPhoto,
		R2OriginalKey: "media.jpg", SHA256Hex: strings.Repeat("a", 64), MIMEType: "image/jpeg", ByteSize: 123, AIStatus: domain.AIDone,
		IsGroupPrimary: true, Embedding: &embedding, TakenAt: &stamp, CreatedAt: stamp}
	must(t, mediaRepo.Create(ctx, media))
	media, err = mediaRepo.GetByTripSHA256(ctx, trip.ID, media.SHA256Hex)
	must(t, err)
	if media.Embedding == nil || *media.Embedding != embedding || media.Version != 1 {
		t.Fatal("media data mismatch")
	}
	must(t, mediaRepo.Update(ctx, media))
	assertConflict(t, mediaRepo.Update(ctx, media), 2)
	media2 := media
	media2.ID, media2.R2OriginalKey, media2.SHA256Hex = identity(), "media2.jpg", strings.Repeat("b", 64)
	must(t, mediaRepo.Create(ctx, media2))
	nearbyMedia, err := mediaRepo.BurstNeighbors(ctx, media)
	must(t, err)
	if len(nearbyMedia) != 1 || nearbyMedia[0].ID != media2.ID {
		t.Fatal("burst match missing")
	}
	limit := 1
	first, err := mediaRepo.List(ctx, ports.MediaListQuery{TripID: &trip.ID, PageRequest: ports.PageRequest{Limit: &limit}}, &embedding)
	must(t, err)
	if len(first.Items) != 1 || first.NextCursor == nil {
		t.Fatal("vector result missing or unpaginated")
	}
	second, err := mediaRepo.List(ctx, ports.MediaListQuery{TripID: &trip.ID, PageRequest: ports.PageRequest{Limit: &limit, Cursor: first.NextCursor}}, &embedding)
	must(t, err)
	if len(second.Items) != 1 || second.Items[0].ID == first.Items[0].ID {
		t.Fatal("invalid vector pagination")
	}
	_, err = mediaRepo.Get(ctx, media.ID)
	must(t, err)

	expenses := postgres.Expenses{Store: r}
	expense := domain.Expense{ID: identity(), TripID: trip.ID, DayID: &day.ID, CardID: &card.ID, ReceiptMediaID: &media.ID,
		Category: "food", MerchantName: "Merchant", Amount: 35099, Currency: domain.CurrencyJPY, PaymentMethod: "card", SpentAt: stamp, CreatedBy: user.Sub}
	must(t, expenses.Create(ctx, expense))
	expense, err = expenses.Get(ctx, expense.ID)
	must(t, err)
	amounts, err := expenses.Totals(ctx, trip.ID)
	must(t, err)
	if expense.Amount != 35099 || amounts.JPY != expense.Amount || amounts.KRW != 0 {
		t.Fatal("amount round trip mismatch")
	}
	expenseList, err := expenses.List(ctx, trip.ID, ports.PageRequest{})
	must(t, err)
	if len(expenseList.Items) != 1 {
		t.Fatal("expense list missing row")
	}
	must(t, expenses.Update(ctx, expense))
	assertConflict(t, expenses.Update(ctx, expense), 2)
	must(t, expenses.Delete(ctx, expense.ID))

	checklists := postgres.Checklists{Store: r}
	check := domain.Checklist{ID: identity(), TripID: trip.ID, GroupName: domain.ChecklistTodo, Title: "Check", UpdatedAt: stamp}
	must(t, checklists.Create(ctx, check))
	check, err = checklists.Get(ctx, check.ID)
	must(t, err)
	checkList, err := checklists.List(ctx, trip.ID, ports.ChecklistListQuery{Group: &check.GroupName})
	must(t, err)
	if len(checkList.Items) != 1 {
		t.Fatal("checklist missing row")
	}
	must(t, checklists.Update(ctx, check))
	assertConflict(t, checklists.Update(ctx, check), 2)
	must(t, checklists.Delete(ctx, check.ID))

	connections := postgres.CalendarConnections{Store: r}
	calendar := domain.CalendarConnection{UserSub: user.Sub, GoogleEmail: "test@example.test", TargetCalendarID: "primary", EncryptedToken: []byte{0, 1, 2},
		SyncEnabled: true, UpdatedAt: stamp}
	must(t, connections.Upsert(ctx, calendar))
	_, err = connections.Get(ctx, user.Sub)
	must(t, err)
	calendars, err := connections.ListEnabled(ctx)
	must(t, err)
	if len(calendars) != 1 {
		t.Fatal("calendar connection missing")
	}
	target, enabled := "shared", false
	updatedCalendar, err := connections.UpdateCalendarSettings(ctx, user.Sub, ports.CalendarPatchInput{
		TargetCalendarID: &target, SyncEnabled: &enabled,
	}, stamp.Add(time.Second))
	must(t, err)
	if updatedCalendar.TargetCalendarID != target || updatedCalendar.SyncEnabled {
		t.Fatalf("calendar settings = %+v", updatedCalendar)
	}
	must(t, r.WithinTx(ctx, func(ctx context.Context) error { return connections.LockCalendarCard(ctx, card.ID) }))
	must(t, connections.Delete(ctx, user.Sub))

	mappings := postgres.CalendarMappings{Store: r}
	mapping := domain.CalendarEventMapping{CardID: card.ID, CalendarID: "test", GoogleEventID: "event", LastSyncedVer: 2, LastSyncedAt: stamp}
	must(t, mappings.Upsert(ctx, mapping))
	_, err = mappings.Get(ctx, card.ID, mapping.CalendarID)
	must(t, err)
	matches, err := mappings.ListByCard(ctx, card.ID)
	must(t, err)
	if len(matches) != 1 {
		t.Fatal("calendar mapping missing")
	}
	must(t, mappings.Delete(ctx, card.ID, mapping.CalendarID))

	cache := postgres.Cache{Store: r}
	must(t, cache.Upsert(ctx, domain.ProviderCache{CacheKey: "test", Provider: "test", Payload: []byte("{}"), ExpiresAt: stamp.Add(time.Minute)}))
	_, err = cache.Get(ctx, "test", stamp)
	must(t, err)
	_, err = cache.Get(ctx, "test", stamp.Add(time.Minute))
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("expired cache entry returned")
	}

	checkOutbox(t, ctx, stores, identity, stamp)
	must(t, mediaRepo.Delete(ctx, media2.ID))
	must(t, mediaRepo.Delete(ctx, media.ID))
	must(t, cards.Delete(ctx, card.ID))
	must(t, trips.Delete(ctx, loadedTrip.ID))
	checkStage6Stores(t, ctx, conn, stores)
}

func checkOutbox(t *testing.T, ctx context.Context, stores []*postgres.Store, identity func() domain.ID, stamp time.Time) {
	t.Helper()
	primary := postgres.Outbox{Store: stores[0]}
	secondary := postgres.Outbox{Store: stores[1]}
	job := func(i int) domain.OutboxJob {
		key := fmt.Sprintf("test:%d", i)
		return domain.OutboxJob{ID: identity(), JobType: "test", DedupKey: &key, Payload: []byte("{}"),
			Status: domain.OutboxQueued, MaxAttempts: 5, NextRunAt: stamp, CreatedAt: stamp, UpdatedAt: stamp}
	}
	failed := errors.New("rollback")
	err := stores[0].WithinTx(ctx, func(ctx context.Context) error {
		if err := primary.Enqueue(ctx, job(-1)); err != nil {
			return err
		}
		return failed
	})
	if !errors.Is(err, failed) {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		must(t, primary.Enqueue(ctx, job(i)))
	}
	must(t, primary.Enqueue(ctx, job(0)))
	queued, dead, err := primary.Counts(ctx)
	must(t, err)
	if queued != 20 || dead != 0 {
		t.Fatalf("initial queue %d, dead %d", queued, dead)
	}

	locked, release := make(chan struct{}), make(chan struct{})
	var first []domain.OutboxJob
	done := make(chan error, 1)
	go func() {
		done <- stores[0].WithinTx(ctx, func(ctx context.Context) error {
			var err error
			first, err = primary.Claim(ctx, stamp, ports.OutboxScope{}, 10)
			close(locked)
			if err != nil {
				return err
			}
			<-release
			return nil
		})
	}()
	select {
	case <-locked:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	// The second worker must claim while the first transaction still holds locks.
	wait, cancel := context.WithTimeout(ctx, 3*time.Second)
	second, err := secondary.Claim(wait, stamp, ports.OutboxScope{}, 10)
	cancel()
	close(release)
	must(t, <-done)
	must(t, err)
	if len(first) != 10 || len(second) != 10 {
		t.Fatalf("claims = %d / %d", len(first), len(second))
	}
	seen := make(map[domain.ID]bool)
	for _, j := range append(first, second...) {
		if seen[j.ID] || j.Status != domain.OutboxRunning || j.Attempts != 1 {
			t.Fatalf("invalid claim %+v", j)
		}
		seen[j.ID] = true
		j.Status = domain.OutboxDone
		must(t, primary.Update(ctx, j))
	}
	none, err := primary.Claim(ctx, stamp, ports.OutboxScope{}, 10)
	must(t, err)
	if len(none) != 0 {
		t.Fatal("completed item reclaimed")
	}
	slow := job(100)
	slow.JobType = "slow"
	must(t, primary.Enqueue(ctx, slow))
	must(t, primary.Enqueue(ctx, job(101)))
	except, err := primary.Claim(ctx, stamp, ports.OutboxScope{Except: []string{"slow"}}, 10)
	must(t, err)
	only, err := secondary.Claim(ctx, stamp, ports.OutboxScope{Only: []string{"slow"}}, 10)
	must(t, err)
	if len(except) != 1 || except[0].JobType != "test" || len(only) != 1 || only[0].JobType != "slow" {
		t.Fatalf("scoped claims = %+v / %+v", except, only)
	}
	for _, j := range append(except, only...) {
		j.Status = domain.OutboxDone
		must(t, primary.Update(ctx, j))
	}
	for i := 20; i < 40; i++ {
		must(t, primary.Enqueue(ctx, job(i)))
	}
	runWorkers(t, ctx, primary, secondary)
}

func runWorkers(t *testing.T, ctx context.Context, primary, secondary postgres.Outbox) {
	t.Helper()
	ctx, cancel := context.WithCancel(ctx)
	gate := make(chan struct{})
	var wait sync.WaitGroup
	defer func() { cancel(); close(gate); wait.Wait() }()
	type processed struct {
		worker int
		id     domain.ID
	}
	items := make(chan processed, 20)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	for index, repo := range []postgres.Outbox{primary, secondary} {
		handler := func(ctx context.Context, j domain.OutboxJob) error {
			items <- processed{worker: index, id: j.ID}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-gate:
				return nil
			}
		}
		w := worker.Worker{Outbox: repo, Handlers: map[string]worker.Handler{"test": handler}, Concurrency: map[string]int{"test": 10}, Log: log}
		wait.Go(func() { w.Run(ctx) })
	}
	seen := map[domain.ID]bool{}
	byWorker := [2]int{}
	timeout := time.After(5 * time.Second)
	for range 20 {
		select {
		case item := <-items:
			if seen[item.id] {
				t.Fatal("both workers processed one job")
			}
			seen[item.id] = true
			byWorker[item.worker]++
		case <-timeout:
			t.Fatalf("workers reported %d jobs", len(seen))
		}
	}
	if byWorker != [2]int{10, 10} {
		t.Fatalf("worker distribution = %v", byWorker)
	}
}

func assertConflict(t *testing.T, err error, version int) {
	t.Helper()
	var conflict domain.VersionConflictError
	if !errors.As(err, &conflict) || conflict.CurrentVersion != version {
		t.Fatalf("expected conflict at version %d, got %v", version, err)
	}
}
