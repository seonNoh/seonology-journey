package application

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"path"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type inTxKey struct{}

func inTx(ctx context.Context) bool { return ctx.Value(inTxKey{}) != nil }

// memory는 결함 시험에 필요한 저장소 동작만 흉내 낸다. 트랜잭션은 표시만 하고 되돌리지 않는다.
type memory struct {
	trip     domain.Trip
	days     []domain.TripDay
	cards    map[domain.ID]domain.PlanCard
	media    map[domain.ID]domain.MediaItem
	uploads  []ports.MediaUpload
	done     []domain.ID
	jobs     []domain.OutboxJob
	keys     map[string]bool
	mappings map[domain.ID]domain.CalendarEventMapping
	settings *ports.UserSettings
	links    []domain.CalendarConnection
	locks    int
}

func (m *memory) WithinTx(ctx context.Context, run func(context.Context) error) error {
	return run(context.WithValue(ctx, inTxKey{}, true))
}
func (m *memory) LockTrip(ctx context.Context, id domain.ID) error {
	if !inTx(ctx) {
		return errors.New("lock outside a transaction")
	}
	if id != m.trip.ID || m.trip.DeletedAt != nil {
		return domain.ErrNotFound
	}
	m.locks++
	return nil
}

type memTrips struct {
	ports.TripRepository
	*memory
}

func (r memTrips) Get(ctx context.Context, id domain.ID) (domain.Trip, error) {
	if r.trip.DeletedAt != nil {
		return domain.Trip{}, domain.ErrNotFound
	}
	return r.GetIncludingDeleted(ctx, id)
}
func (r memTrips) GetIncludingDeleted(_ context.Context, id domain.ID) (domain.Trip, error) {
	if id != r.trip.ID {
		return domain.Trip{}, domain.ErrNotFound
	}
	return r.trip, nil
}
func (r memTrips) Update(_ context.Context, trip domain.Trip, version int) (domain.Trip, error) {
	if version != r.trip.Version {
		return trip, domain.VersionConflictError{CurrentVersion: r.trip.Version}
	}
	trip.Version++
	r.trip = trip
	return trip, nil
}
func (r memTrips) Delete(context.Context, domain.ID) error {
	at := now()
	r.trip.DeletedAt = &at
	r.trip.Version++
	return nil
}
func (r memTrips) Restore(_ context.Context, _ domain.ID, sub string, after time.Time) (domain.Trip, error) {
	if r.trip.DeletedAt == nil || !r.trip.DeletedAt.After(after) {
		return domain.Trip{}, domain.ErrNotFound
	}
	r.trip.DeletedAt, r.trip.UpdatedBy = nil, sub
	r.trip.Version++
	return r.trip, nil
}
func (r memTrips) ClearCover(ctx context.Context, media domain.ID) error {
	if !inTx(ctx) {
		return errors.New("cover changed outside the transaction")
	}
	if r.trip.CoverMediaID != nil && *r.trip.CoverMediaID == media {
		r.trip.CoverMediaID = nil
		r.trip.Version++
	}
	return nil
}

type memDays struct {
	ports.DayRepository
	*memory
}

func (r memDays) ListByTrip(context.Context, domain.ID) ([]domain.TripDay, error) {
	return slices.Clone(r.days), nil
}
func (r memDays) CreateMany(_ context.Context, days []domain.TripDay) error {
	for _, day := range days {
		for _, old := range r.days {
			if old.DayNumber == day.DayNumber || old.TravelDate == day.TravelDate {
				return domain.ErrAlreadyExists
			}
		}
		r.days = append(r.days, day)
	}
	return nil
}
func (r memDays) DeleteEmptyOutside(_ context.Context, _ domain.ID, start, end domain.Date) error {
	r.days = slices.DeleteFunc(r.days, func(day domain.TripDay) bool {
		for _, card := range r.cards {
			if card.DayID != nil && *card.DayID == day.ID {
				return false
			}
		}
		return day.TravelDate < start || day.TravelDate > end
	})
	return nil
}
func (r memDays) Renumber(context.Context, domain.ID) error {
	slices.SortFunc(r.days, func(a, b domain.TripDay) int { return strings.Compare(string(a.TravelDate), string(b.TravelDate)) })
	for i := range r.days {
		r.days[i].DayNumber = i + 1
	}
	return nil
}

type memCards struct {
	ports.CardRepository
	*memory
}

// Get은 여행이 휴지통에 있어도 카드를 돌려준다. 캘린더 작업이 여행의 상태를 스스로 확인하는지 보기 위해서이다.
func (r memCards) Get(_ context.Context, id domain.ID) (domain.PlanCard, error) {
	card, ok := r.cards[id]
	if !ok || card.DeletedAt != nil {
		return domain.PlanCard{}, domain.ErrNotFound
	}
	return card, nil
}
func (r memCards) List(context.Context, domain.ID, ports.CardListQuery) (ports.Page[domain.PlanCard], error) {
	var page ports.Page[domain.PlanCard]
	for _, card := range r.cards {
		if card.DeletedAt == nil {
			page.Items = append(page.Items, card)
		}
	}
	return page, nil
}
func (r memCards) BumpVersions(context.Context, domain.ID) error {
	for id, card := range r.cards {
		if card.DeletedAt == nil {
			card.Version++
			r.cards[id] = card
		}
	}
	return nil
}
func (r memCards) ListNearby(context.Context, domain.ID, ports.NearbyCardQuery) ([]domain.NearbyCard, error) {
	return nil, nil
}

type memMedia struct {
	ports.MediaRepository
	*memory
}

func (r memMedia) Get(_ context.Context, id domain.ID) (domain.MediaItem, error) {
	item, ok := r.media[id]
	if !ok || item.DeletedAt != nil {
		return domain.MediaItem{}, domain.ErrNotFound
	}
	return item, nil
}
func (r memMedia) GetByTripSHA256(_ context.Context, _ domain.ID, hash string) (domain.MediaItem, error) {
	for _, item := range r.media {
		if item.SHA256Hex == hash {
			return item, nil
		}
	}
	return domain.MediaItem{}, domain.ErrNotFound
}
func (r memMedia) List(context.Context, ports.MediaListQuery, *domain.Embedding) (ports.Page[domain.MediaItem], error) {
	var page ports.Page[domain.MediaItem]
	for _, item := range r.media {
		page.Items = append(page.Items, item)
	}
	return page, nil
}
func (r memMedia) Create(_ context.Context, item domain.MediaItem) error {
	r.media[item.ID] = item
	return nil
}
func (r memMedia) Update(_ context.Context, item domain.MediaItem) error {
	r.media[item.ID] = item
	return nil
}
func (r memMedia) Delete(_ context.Context, id domain.ID) error {
	item := r.media[id]
	at := now()
	item.DeletedAt = &at
	r.media[id] = item
	return nil
}
func (r memMedia) Restore(_ context.Context, id domain.ID) (domain.MediaItem, error) {
	item, ok := r.media[id]
	if !ok || item.DeletedAt == nil {
		return item, domain.ErrNotFound
	}
	item.DeletedAt = nil
	item.Version++
	r.media[id] = item
	return item, nil
}
func (r memMedia) SaveMetadata(ctx context.Context, item domain.MediaItem) error {
	return r.Update(ctx, item)
}
func (r memMedia) ObjectInUse(_ context.Context, key string) (bool, error) {
	for _, item := range r.media {
		if item.R2OriginalKey == key {
			return true, nil
		}
	}
	return false, nil
}
func (r memMedia) CreateUploads(_ context.Context, uploads []ports.MediaUpload) error {
	r.uploads = append(r.uploads, uploads...)
	return nil
}
func (r memMedia) CompleteUploads(_ context.Context, id domain.ID) error {
	r.done = append(r.done, id)
	return nil
}

type memOutbox struct {
	ports.OutboxRepository
	*memory
}

func (r memOutbox) Enqueue(_ context.Context, job domain.OutboxJob) error {
	if job.DedupKey != nil {
		if r.keys[*job.DedupKey] {
			return nil
		}
		r.keys[*job.DedupKey] = true
	}
	r.jobs = append(r.jobs, job)
	return nil
}

func (m *memory) EnqueueJob(ctx context.Context, job kit.Job) (bool, error) {
	before := len(m.jobs)
	err := memOutbox{memory: m}.Enqueue(ctx, domain.OutboxJob{JobType: job.Type, DedupKey: &job.DedupKey, OwnerSub: job.OwnerSub})
	return len(m.jobs) > before, err
}

type memCalendar struct {
	CalendarJobs
	ports.CalendarConnectionRepository
	*memory
}

func (memCalendar) LockCalendarTransitions(context.Context) error { return nil }
func (memCalendar) LockCalendarSync(context.Context) error        { return nil }
func (memCalendar) LockCalendarCard(ctx context.Context, _ domain.ID) error {
	if !inTx(ctx) {
		return errors.New("card lock outside a transaction")
	}
	return nil
}
func (r memCalendar) ListCalendarConnections(context.Context) ([]domain.CalendarConnection, error) {
	return slices.Clone(r.links), nil
}
func (r memCalendar) ListEnabled(context.Context) ([]domain.CalendarConnection, error) {
	return slices.Clone(r.links), nil
}
func (r memCalendar) Get(_ context.Context, sub string) (domain.CalendarConnection, error) {
	for _, link := range r.links {
		if link.UserSub == sub {
			return link, nil
		}
	}
	return domain.CalendarConnection{}, domain.ErrNotFound
}

type memMappings struct {
	ports.CalendarMappingRepository
	*memory
}

func (r memMappings) Get(_ context.Context, card domain.ID, calendar string) (domain.CalendarEventMapping, error) {
	mapping, ok := r.mappings[card]
	if !ok || mapping.CalendarID != calendar {
		return domain.CalendarEventMapping{}, domain.ErrNotFound
	}
	return mapping, nil
}
func (r memMappings) ListByCard(_ context.Context, card domain.ID) ([]domain.CalendarEventMapping, error) {
	if mapping, ok := r.mappings[card]; ok {
		return []domain.CalendarEventMapping{mapping}, nil
	}
	return nil, nil
}
func (r memMappings) Upsert(ctx context.Context, mapping domain.CalendarEventMapping) error {
	if !inTx(ctx) {
		return errors.New("mapping saved outside a transaction")
	}
	if old, ok := r.mappings[mapping.CardID]; !ok || old.LastSyncedVer <= mapping.LastSyncedVer {
		r.mappings[mapping.CardID] = mapping
	}
	return nil
}
func (r memMappings) Delete(_ context.Context, card domain.ID, _ string) error {
	delete(r.mappings, card)
	return nil
}

type memSettings struct{ *memory }

func (r memSettings) Get(context.Context, string) (ports.UserSettings, error) {
	if r.settings == nil {
		return ports.UserSettings{UserPreferences: ports.DefaultUserPreferences(), Version: 1}, nil
	}
	return *r.settings, nil
}
func (r memSettings) Save(_ context.Context, _ string, value ports.UserPreferences, version int) (ports.UserSettings, error) {
	r.settings = &ports.UserSettings{UserPreferences: value, Version: version + 1}
	return *r.settings, nil
}

// googleFake는 트랜잭션 안에서 부르면 시험을 실패시키고, 부른 순서를 남긴다.
type googleFake struct {
	ports.CalendarPort
	t      *testing.T
	calls  []string
	during func()
}

func (g *googleFake) call(ctx context.Context, name string) {
	g.t.Helper()
	if inTx(ctx) {
		g.t.Errorf("%s was called inside a transaction", name)
	}
	g.calls = append(g.calls, name)
	if during := g.during; during != nil {
		g.during = nil
		during()
	}
}
func (g *googleFake) UpsertCardEvent(ctx context.Context, request ports.CalendarEventRequest) (domain.CalendarEventMapping, error) {
	g.call(ctx, fmt.Sprintf("upsert %s v%d known=%t", request.CalendarID, request.Card.Version, request.Mapping != nil))
	etag := "etag"
	return domain.CalendarEventMapping{GoogleEventID: "event", ETag: &etag}, nil
}
func (g *googleFake) DeleteCardEvent(ctx context.Context, _ ports.CalendarCredentials, mapping domain.CalendarEventMapping) error {
	g.call(ctx, "delete "+mapping.CalendarID)
	return nil
}
func (g *googleFake) ListCalendars(ctx context.Context, _ ports.CalendarCredentials, _ ports.PageRequest) (ports.Page[domain.CalendarListEntry], error) {
	g.call(ctx, "list")
	return ports.Page[domain.CalendarListEntry]{Items: []domain.CalendarListEntry{{ID: "shared", AccessRole: text("writer")}}}, nil
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func identity(t *testing.T) domain.ID {
	t.Helper()
	id, err := newID()
	noError(t, err)
	return id
}

func noError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func defectService(t *testing.T) (*Service, *memory, *googleFake) {
	t.Helper()
	m := &memory{cards: map[domain.ID]domain.PlanCard{}, media: map[domain.ID]domain.MediaItem{}, keys: map[string]bool{},
		mappings: map[domain.ID]domain.CalendarEventMapping{}}
	m.trip = domain.Trip{ID: identity(t), Title: "Trip", StartDate: "2026-11-02", EndDate: "2026-11-04", Timezone: "Asia/Tokyo",
		Status: domain.TripPlanning, Version: 1}
	days, err := missingDays(m.trip, nil)
	noError(t, err)
	m.days = days
	google := &googleFake{t: t}
	encryption := make([]byte, 32)
	_, err = rand.Read(encryption)
	noError(t, err)
	s := &Service{Config: Config{CalendarEncryptionKey: encryption, UploadLimit: 1 << 20, UploadMIME: map[string]bool{"image/jpeg": true, "video/mp4": true, "application/pdf": true}}}
	calendar := memCalendar{memory: m}
	s.Repositories = Repositories{Trips: memTrips{memory: m}, Days: memDays{memory: m}, Cards: memCards{memory: m}, Media: memMedia{memory: m},
		Outbox: memOutbox{memory: m}, CalendarJobs: calendar, CalendarConnections: calendar, CalendarMappings: memMappings{memory: m},
		Settings: memSettings{m}, Tx: m, TripLocker: m, Kit: kit.Kit{Tx: m, Jobs: m}}
	s.Calendar = google
	aead, err := s.calendarCipher()
	noError(t, err)
	nonce := make([]byte, aead.NonceSize())
	m.links = []domain.CalendarConnection{{UserSub: "admin", GoogleEmail: "a@example.test", TargetCalendarID: "primary", SyncEnabled: true,
		EncryptedToken: aead.Seal(nonce, nonce, []byte("token"), []byte("admin"))}}
	return s, m, google
}

func addCard(t *testing.T, m *memory, day *domain.ID) domain.PlanCard {
	t.Helper()
	at := now()
	card := domain.PlanCard{ID: identity(t), TripID: m.trip.ID, DayID: day, Title: "Card", CalendarSyncOn: true, StartAt: &at, Version: 1}
	m.cards[card.ID] = card
	return card
}

func dates(days []domain.TripDay) string {
	var out []string
	for _, day := range days {
		out = append(out, fmt.Sprintf("%d=%s", day.DayNumber, day.TravelDate))
	}
	return strings.Join(out, " ")
}

func TestPatchTripPeriod(t *testing.T) {
	start, end := domain.Date("2026-11-01"), domain.Date("2026-11-02")
	for _, tc := range []struct {
		name       string
		start, end *domain.Date
		card       bool
		trashed    bool
		want       string
	}{
		{name: "earlier start is numbered first", start: &start, want: "1=2026-11-01 2=2026-11-02 3=2026-11-03 4=2026-11-04"},
		{name: "empty days are removed", end: &end, want: "1=2026-11-02"},
		{name: "a day with a card stays", end: &end, card: true, want: "1=2026-11-02 2=2026-11-04"},
		{name: "a day with a trashed card stays", end: &end, card: true, trashed: true, want: "1=2026-11-02 2=2026-11-04"},
		{name: "both ends move", start: &start, end: &end, want: "1=2026-11-01 2=2026-11-02"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, m, _ := defectService(t)
			if tc.card {
				card := addCard(t, m, &m.days[2].ID)
				if tc.trashed {
					at := now()
					card.DeletedAt = &at
					m.cards[card.ID] = card
				}
			}
			_, err := s.PatchTrip(context.Background(), "admin", m.trip.ID, ports.TripPatchInput{Version: 1, StartDate: tc.start, EndDate: tc.end})
			noError(t, err)
			if got := dates(m.days); got != tc.want {
				t.Fatalf("days = %s, want %s", got, tc.want)
			}
			if m.locks != 1 {
				t.Fatalf("trip locks = %d", m.locks)
			}
		})
	}
}

func (m *memory) jobKeys() []string {
	var keys []string
	for _, job := range m.jobs {
		keys = append(keys, option(job.DedupKey, "-"))
	}
	return keys
}

// runCalendarJobs는 등록된 캘린더 작업을 모두 실행하고 비운다. 끝난 작업의 키는 남는다.
func runCalendarJobs(t *testing.T, s *Service, m *memory) {
	t.Helper()
	jobs := m.jobs
	m.jobs = nil
	for _, job := range jobs {
		if job.JobType == calendarSyncJob {
			noError(t, s.runCalendar(context.Background(), job))
		}
	}
}

func TestTripTrashAndCalendar(t *testing.T) {
	s, m, google := defectService(t)
	card := addCard(t, m, nil)
	pending := domain.MediaItem{ID: identity(t), TripID: &m.trip.ID, MediaType: domain.MediaPhoto, AIStatus: domain.AIPending}
	m.media[pending.ID] = pending
	ctx := context.Background()
	noError(t, s.queueCalendar(ctx, card, false))
	runCalendarJobs(t, s, m)
	request := kit.Request{UserSub: "admin"}
	for round := range 2 {
		google.calls = nil
		noError(t, s.DeleteTrip(ctx, "admin", m.trip.ID))
		if _, err := s.GetTrip(ctx, "admin", m.trip.ID); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("trashed trip: %v", err)
		}
		runCalendarJobs(t, s, m)
		if want := []string{"delete primary"}; !slices.Equal(google.calls, want) || len(m.mappings) != 0 {
			t.Fatalf("round %d delete calls = %v, mappings = %d", round, google.calls, len(m.mappings))
		}
		google.calls = nil
		detail, err := s.RestoreTrip(ctx, request, m.trip.ID)
		noError(t, err)
		if detail.Trip.DeletedAt != nil || len(detail.Days) != 3 {
			t.Fatalf("restored = %+v", detail)
		}
		if key := fmt.Sprintf("media.analyze:%s:%d", pending.ID, m.trip.Version); !slices.Contains(m.jobKeys(), key) {
			t.Fatalf("pending analysis was not queued: %v", m.jobKeys())
		}
		runCalendarJobs(t, s, m)
		if len(google.calls) != 1 || !strings.HasPrefix(google.calls[0], "upsert primary") || len(m.mappings) != 1 {
			t.Fatalf("round %d restore calls = %v, mappings = %d", round, google.calls, len(m.mappings))
		}
	}
	if got := m.cards[card.ID].Version; got != 5 {
		t.Fatalf("card version = %d, want 5", got)
	}
	if _, err := s.RestoreTrip(ctx, request, m.trip.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("restoring a live trip: %v", err)
	}
	old := now().Add(-tripTrashRetention - time.Minute)
	m.trip.DeletedAt = &old
	if _, err := s.RestoreTrip(ctx, request, m.trip.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("restoring after 30 days: %v", err)
	}
}

func TestCalendarChangesDuringRequest(t *testing.T) {
	transition := domain.ID{}
	for _, tc := range []struct {
		name     string
		change   func(*memory, domain.ID)
		want     error
		calls    []string
		mappings int
		jobs     int
	}{
		{name: "nothing changes", change: func(*memory, domain.ID) {}, calls: []string{"upsert primary v1 known=false"}, mappings: 1},
		{name: "card is edited", change: func(m *memory, id domain.ID) {
			card := m.cards[id]
			card.Version = 2
			m.cards[id] = card
		}, calls: []string{"upsert primary v1 known=false", "upsert primary v2 known=true"}, mappings: 1},
		{name: "card is deleted", change: func(m *memory, id domain.ID) { delete(m.cards, id) },
			calls: []string{"upsert primary v1 known=false"}, jobs: 1},
		{name: "trip is trashed", change: func(m *memory, _ domain.ID) { at := now(); m.trip.DeletedAt = &at },
			calls: []string{"upsert primary v1 known=false"}, jobs: 1},
		{name: "calendar transition starts", change: func(m *memory, _ domain.ID) { m.links[0].TransitionID = &transition },
			calls: []string{"upsert primary v1 known=false", "delete primary"}, want: domain.ErrJobPending},
		{name: "target calendar changes", change: func(m *memory, _ domain.ID) { m.links[0].TargetCalendarID = "shared" },
			calls: []string{"upsert primary v1 known=false", "delete primary"}, want: domain.ErrJobPending},
		{name: "calendar is disconnected", change: func(m *memory, _ domain.ID) { m.links = nil },
			calls: []string{"upsert primary v1 known=false", "delete primary"}, want: domain.ErrJobPending},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, m, google := defectService(t)
			card := addCard(t, m, nil)
			google.during = func() { tc.change(m, card.ID) }
			if err := s.synchronizeCard(context.Background(), calendarJob{CardID: card.ID}); !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if !slices.Equal(google.calls, tc.calls) || len(m.mappings) != tc.mappings || len(m.jobs) != tc.jobs {
				t.Fatalf("calls = %v, mappings = %d, jobs = %d", google.calls, len(m.mappings), len(m.jobs))
			}
			if tc.jobs == 0 {
				return
			}
			google.calls = nil
			runCalendarJobs(t, s, m)
			if !slices.Equal(google.calls, []string{"delete primary"}) {
				t.Fatalf("follow-up calls = %v", google.calls)
			}
		})
	}
}

func TestCalendarRemovalRace(t *testing.T) {
	s, m, google := defectService(t)
	card := addCard(t, m, nil)
	ctx := context.Background()
	noError(t, s.synchronizeCard(ctx, calendarJob{CardID: card.ID}))
	card.CalendarSyncOn, card.Version = false, 2
	m.cards[card.ID] = card
	google.during = func() {
		card.CalendarSyncOn, card.Version = true, 3
		m.cards[card.ID] = card
	}
	google.calls = nil
	noError(t, s.synchronizeCard(ctx, calendarJob{CardID: card.ID, Remove: true}))
	runCalendarJobs(t, s, m)
	if want := []string{"delete primary", "upsert primary v3 known=false"}; !slices.Equal(google.calls, want) || len(m.mappings) != 1 {
		t.Fatalf("calls = %v, mappings = %d", google.calls, len(m.mappings))
	}
}

func TestCalendarMoveOutsideTransaction(t *testing.T) {
	s, m, google := defectService(t)
	card := addCard(t, m, nil)
	ctx := context.Background()
	noError(t, s.synchronizeCard(ctx, calendarJob{CardID: card.ID}))
	transition := identity(t)
	mapping := m.mappings[card.ID]
	m.links[0].TargetCalendarID, m.links[0].TransitionID = "shared", &transition
	google.calls = nil
	m.jobs = nil
	noError(t, s.enqueue(ctx, nil, calendarMoveEventJob, nil, calendarMoveEvent{
		calendarTransition: calendarTransition{TransitionID: transition, UserSub: "admin"}, Mapping: mapping}))
	noError(t, s.runCalendarMoveEvent(ctx, m.jobs[0]))
	if want := []string{"delete a@example.test", "upsert shared v1 known=false"}; !slices.Equal(google.calls, want) {
		t.Fatalf("calls = %v", google.calls)
	}
	if m.mappings[card.ID].CalendarID != "shared" {
		t.Fatalf("mapping = %+v", m.mappings[card.ID])
	}
}

func TestCalendarListOutsideTransaction(t *testing.T) {
	s, _, google := defectService(t)
	// 저장 단계까지 가면 가짜 저장소에 없는 함수를 부르므로, 목록에 없는 캘린더로 확인 단계만 본다.
	_, err := s.PatchGoogleCalendar(context.Background(), "admin", ports.CalendarPatchInput{TargetCalendarID: text("missing")})
	if !errors.Is(err, domain.ErrValidation) || !slices.Equal(google.calls, []string{"list"}) {
		t.Fatalf("err = %v, calls = %v", err, google.calls)
	}
}

func TestDeleteMediaClearsCover(t *testing.T) {
	s, m, _ := defectService(t)
	item := domain.MediaItem{ID: identity(t), TripID: &m.trip.ID, R2OriginalKey: "original", SHA256Hex: strings.Repeat("a", 64)}
	m.media[item.ID] = item
	m.trip.CoverMediaID = &item.ID
	ctx := context.Background()
	noError(t, s.DeleteMedia(ctx, "admin", item.ID))
	if m.trip.CoverMediaID != nil || m.trip.Version != 2 || m.media[item.ID].DeletedAt == nil || len(m.jobs) != 0 {
		t.Fatalf("trip = %+v, media = %+v, jobs = %d", m.trip, m.media[item.ID], len(m.jobs))
	}
	_, err := s.PatchTrip(ctx, "admin", m.trip.ID, ports.TripPatchInput{Version: 2, Title: text("Edited")})
	noError(t, err)
}

// 휴지통에 있는 사진을 다시 올리면 되살려 돌려준다. 그대로 돌려주면 올린 사진이 보이지 않는다.
func TestReuploadRestoresTrashedMedia(t *testing.T) {
	s, m, _ := defectService(t)
	s.Storage = &uploadStorage{}
	takenAt := time.Date(2026, 11, 29, 1, 0, 0, 0, time.UTC)
	item := domain.MediaItem{ID: identity(t), TripID: &m.trip.ID, R2OriginalKey: "original", SHA256Hex: strings.Repeat("a", 64),
		TakenAt: &takenAt, Geom: &domain.Point{Lat: 35.5, Lng: 139.5}}
	m.media[item.ID] = item
	noError(t, s.DeleteMedia(t.Context(), "admin", item.ID))
	result, err := s.PresignMediaUpload(t.Context(), "admin", m.trip.ID, ports.PresignMediaInput{
		MediaUploadInput: ports.MediaUploadInput{MediaType: domain.MediaPhoto, MIMEType: "image/jpeg", ByteSize: 10, SHA256Hex: item.SHA256Hex}})
	noError(t, err)
	if result.Upload != nil || result.Media == nil || result.Media.Value.ID != item.ID || m.media[item.ID].DeletedAt != nil {
		t.Fatalf("result = %+v, media = %+v", result, m.media[item.ID])
	}
	// 휴지통에 있는 동안 건너뛴 묶음과 방문을 다시 계산한다.
	var kinds []string
	for _, job := range m.jobs {
		kinds = append(kinds, job.JobType)
	}
	if slices.Sort(kinds); !slices.Equal(kinds, []string{"media.group", "visit.cluster"}) {
		t.Fatalf("jobs = %v", kinds)
	}
}

// cleanupStorage는 지운 키와 취소한 전송을 남긴다.
type cleanupStorage struct {
	ports.MediaStoragePort
	t     *testing.T
	calls []string
	abort error
}

func (s *cleanupStorage) call(ctx context.Context, name string) {
	if inTx(ctx) {
		s.t.Errorf("%s was called inside a transaction", name)
	}
	s.calls = append(s.calls, name)
}
func (s *cleanupStorage) DeleteObject(ctx context.Context, key string) error {
	s.call(ctx, "delete "+key)
	return nil
}
func (s *cleanupStorage) AbortMultipart(ctx context.Context, key, upload string) error {
	s.call(ctx, "abort "+key+" "+upload)
	return s.abort
}
func (s *cleanupStorage) PutObject(ctx context.Context, key, _ string, _ io.Reader) error {
	s.call(ctx, "put "+path.Base(key))
	return nil
}

func TestDeleteObjectsKeepsReusedFiles(t *testing.T) {
	s, m, _ := defectService(t)
	storage := &cleanupStorage{t: t}
	s.Storage = storage
	id := identity(t)
	m.media[id] = domain.MediaItem{ID: id, R2OriginalKey: "used"}
	noError(t, s.runDelete(t.Context(), domain.OutboxJob{Payload: []byte(`["used","free"]`)}))
	if !slices.Equal(storage.calls, []string{"delete free"}) {
		t.Fatalf("calls = %v", storage.calls)
	}
}

func TestAbortUploads(t *testing.T) {
	s, _, _ := defectService(t)
	storage := &cleanupStorage{t: t, abort: ports.ErrNoSuchUpload}
	s.Storage = storage
	job := domain.OutboxJob{Payload: []byte(`[{"key":"a","upload_id":"1"},{"key":"b","upload_id":"2"}]`)}
	noError(t, s.runAbort(t.Context(), job))
	if !slices.Equal(storage.calls, []string{"abort a 1", "abort b 2"}) {
		t.Fatalf("calls = %v", storage.calls)
	}
	storage.abort = domain.ErrProviderUnavailable
	if err := s.runAbort(t.Context(), job); !errors.Is(err, domain.ErrProviderUnavailable) {
		t.Fatal(err)
	}
}

// 예약표 원본은 업로드로 먼저 기록하고 트랜잭션 밖에서 저장한다.
func TestVoucherStoredOutsideTransaction(t *testing.T) {
	s, m, _ := defectService(t)
	storage := &cleanupStorage{t: t}
	s.Storage = storage
	in := ports.MediaUploadInput{MediaType: domain.MediaVoucher, SHA256Hex: strings.Repeat("b", 64), MIMEType: "application/pdf", ByteSize: 1}
	first, err := s.saveVoucher(t.Context(), "admin", m.trip.ID, in, "pdf", []byte("x"))
	noError(t, err)
	again, err := s.saveVoucher(t.Context(), "admin", m.trip.ID, in, "pdf", []byte("x"))
	noError(t, err)
	if first != again || !slices.Equal(storage.calls, []string{"put original.pdf"}) || len(m.uploads) != 1 || !slices.Equal(m.done, []domain.ID{first}) {
		t.Fatalf("ids = %s %s, calls = %v, uploads = %d, done = %v", first, again, storage.calls, len(m.uploads), m.done)
	}
}

// uploadStorage는 원본을 읽을 때 entered로 알리고 release가 닫힐 때까지 기다린다.
type uploadStorage struct {
	ports.StoragePort
	content []byte
	entered chan time.Time
	release chan struct{}
}

func (s *uploadStorage) PresignUpload(_ context.Context, request ports.ObjectUpload) (ports.SignedURL, error) {
	return ports.SignedURL{URL: "https://storage.test/" + request.Key}, nil
}
func (s *uploadStorage) PresignDownload(_ context.Context, key string, _ time.Duration) (ports.SignedURL, error) {
	return ports.SignedURL{URL: "https://storage.test/" + key}, nil
}
func (s *uploadStorage) GetObjectContent(ctx context.Context, _ string, _ *ports.ByteRange, _ int64) (ports.ObjectContent, error) {
	deadline, _ := ctx.Deadline()
	s.entered <- deadline
	<-s.release
	return ports.ObjectContent{Bytes: s.content}, nil
}

type silentEvents struct{ ports.NotificationPort }

func (silentEvents) BroadcastTripEvent(context.Context, domain.ID, domain.TripEvent) error {
	return nil
}

func TestUploadRecords(t *testing.T) {
	s, m, _ := defectService(t)
	s.Storage = &uploadStorage{}
	hash := strings.Repeat("a", 64)
	ctx := context.Background()
	before := now()
	result, err := s.PresignMediaUpload(ctx, "admin", m.trip.ID, ports.PresignMediaInput{
		MediaUploadInput: ports.MediaUploadInput{MediaType: domain.MediaVideo, MIMEType: "video/mp4", ByteSize: 10, SHA256Hex: hash},
		Poster:           &ports.PosterUploadInput{MIMEType: "image/jpeg", ByteSize: 5}})
	noError(t, err)
	if len(m.uploads) != 2 || m.uploads[0].Role != "original" || m.uploads[1].Role != "poster" || m.uploads[0].ID == m.uploads[1].ID {
		t.Fatalf("uploads = %+v", m.uploads)
	}
	for _, upload := range m.uploads {
		if upload.MediaID != result.Upload.MediaID || upload.CreatedBy != "admin" || len(upload.SHA256Hex) != 64 || upload.ByteSize < 1 ||
			upload.ExpiresAt.Before(before.Add(72*time.Hour)) || upload.ExpiresAt.After(now().Add(72*time.Hour)) {
			t.Fatalf("upload = %+v", upload)
		}
	}
	if m.uploads[0].ObjectKey != result.Upload.ObjectKey || m.uploads[1].ObjectKey != result.Upload.Poster.ObjectKey {
		t.Fatal("recorded keys differ from the signed keys")
	}
}

func TestConfirmRunsOneAtATime(t *testing.T) {
	s, m, _ := defectService(t)
	s.Events = silentEvents{}
	content := []byte("%PDF-1.7\n")
	storage := &uploadStorage{content: content, entered: make(chan time.Time, 2), release: make(chan struct{})}
	s.Storage = storage
	hold, err := s.acquireConfirm(context.Background())
	noError(t, err)
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.acquireConfirm(canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled wait: %v", err)
	}
	id := identity(t)
	done := make(chan error, 1)
	go func() {
		_, err := s.ConfirmMediaUpload(context.Background(), "admin", m.trip.ID, ports.ConfirmMediaInput{MediaID: id,
			ObjectKey: mediaPrefix(m.trip.ID, id) + "/original.pdf", MediaUploadInput: ports.MediaUploadInput{MediaType: domain.MediaVoucher,
				MIMEType: "application/pdf", ByteSize: int64(len(content)), SHA256Hex: sha256Hex(content)}})
		done <- err
	}()
	select {
	case <-storage.entered:
		t.Fatal("the second confirmation read the object while the first was running")
	case <-time.After(150 * time.Millisecond):
	}
	released := time.Now()
	hold()
	if deadline := <-storage.entered; deadline.Before(released.Add(8 * time.Second)) {
		t.Fatalf("waiting used up the time limit: %s left", deadline.Sub(released))
	}
	close(storage.release)
	noError(t, <-done)
	if !slices.Equal(m.done, []domain.ID{id}) {
		t.Fatalf("completed uploads = %v", m.done)
	}
	free, err := s.acquireConfirm(context.Background())
	noError(t, err)
	free()
}

func TestMediaJobKeys(t *testing.T) {
	s, m, _ := defectService(t)
	item := domain.MediaItem{ID: identity(t), TripID: &m.trip.ID, MediaType: domain.MediaPhoto, MIMEType: "image/heic"}
	m.media[item.ID] = item
	ctx := context.Background()
	noError(t, s.enqueue(ctx, nil, mediaExtractExifJob, nil, item.ID))
	job := m.jobs[0]
	m.jobs = nil
	noError(t, s.runExtractExif(ctx, job))
	if want := []string{"media.analyze:" + item.ID.String()}; !slices.Equal(m.jobKeys(), want) {
		t.Fatalf("keys = %v, want %v", m.jobKeys(), want)
	}
	if got := mediaJobKey(mediaExtractExifJob, item.ID); got != "media.extract_exif:"+item.ID.String() {
		t.Fatal(got)
	}
}

// 촬영 시각과 위치가 모두 있는 사진만 방문을 만드는 작업을 등록한다.
func TestPhotoVisitJobs(t *testing.T) {
	taken, point := time.Date(2026, 11, 3, 3, 0, 0, 0, time.UTC), domain.Point{Lat: 35.1, Lng: 139.2}
	for name, test := range map[string]struct {
		taken *time.Time
		geom  *domain.Point
		want  int
	}{"시각과 위치": {&taken, &point, 1}, "위치 없음": {&taken, nil, 0}, "시각 없음": {nil, &point, 0}} {
		t.Run(name, func(t *testing.T) {
			s, m, _ := defectService(t)
			item := domain.MediaItem{ID: identity(t), TripID: &m.trip.ID, UploaderSub: "admin", MediaType: domain.MediaPhoto, MIMEType: "image/heic",
				TakenAt: test.taken, Geom: test.geom, CardID: &domain.ID{1}}
			m.media[item.ID] = item
			noError(t, s.enqueue(t.Context(), nil, mediaExtractExifJob, nil, item.ID))
			noError(t, s.runExtractExif(t.Context(), m.jobs[0]))
			var found []domain.OutboxJob
			for _, job := range m.jobs {
				if job.JobType == places.VisitClusterJob {
					found = append(found, job)
				}
			}
			if len(found) != test.want {
				t.Fatalf("keys = %v", m.jobKeys())
			}
			if test.want == 1 && (*found[0].OwnerSub != "admin" || !strings.HasPrefix(*found[0].DedupKey, "visit.cluster:admin:2026-11-03:")) {
				t.Fatalf("job = %s", *found[0].DedupKey)
			}
		})
	}
}

type fakePushDevices struct {
	ports.PushDeviceRepository
	ids []domain.ID
}

func (f fakePushDevices) ListDevices(context.Context, string) ([]domain.ID, error) { return f.ids, nil }

func TestContextAlertKeys(t *testing.T) {
	s, m, _ := defectService(t)
	device := identity(t)
	s.PushDevices = fakePushDevices{ids: []domain.ID{device}}
	card := addCard(t, m, nil)
	m.trip.Timezone = "Pacific/Kiritimati"
	location, err := time.LoadLocation(m.trip.Timezone)
	noError(t, err)
	ctx := context.Background()
	nearby := domain.ContextAlert{NearbyCard: &domain.NearbyCard{Card: card}}
	date := now().In(location).Format(time.DateOnly)
	for range 3 {
		noError(t, s.QueueContextAlert(ctx, "admin", m.trip.ID, nearby))
	}
	prefix := "push:" + device.String() + ":" + card.ID.String()
	if want := []string{prefix + ":nearby:" + date}; !slices.Equal(m.jobKeys(), want) {
		t.Fatalf("keys = %v, want %v", m.jobKeys(), want)
	}
	m.jobs = nil
	noError(t, s.QueueContextAlert(ctx, "admin", m.trip.ID, domain.ContextAlert{Departure: &domain.DepartureContext{Card: card}}))
	if keys := m.jobKeys(); len(keys) != 1 || !strings.HasPrefix(keys[0], prefix+":departure:") || len(strings.TrimPrefix(keys[0], prefix+":departure:")) != 7 {
		t.Fatalf("departure keys = %v", keys)
	}
}

type countingTransit struct {
	ports.TransitPort
	calls int
	err   error
}

func (c *countingTransit) SearchRoutes(context.Context, ports.TransitSearchQuery) (ports.Page[domain.TransitRoute], error) {
	c.calls++
	minutes := c.calls
	return ports.Page[domain.TransitRoute]{Items: []domain.TransitRoute{{DurationMin: &minutes}}}, c.err
}

func TestDepartureRouteReuse(t *testing.T) {
	s, m, _ := defectService(t)
	transit := &countingTransit{}
	s.Transit = transit
	country, origin := domain.CountryJP, domain.Point{Lat: 35, Lng: 139}
	card := addCard(t, m, nil)
	card.CountryCode, card.Geom = &country, &domain.Point{Lat: 35.1, Lng: 139.1}
	const meter = 1 / 111195.0
	find := func(want int, card domain.PlanCard, origin domain.Point) {
		t.Helper()
		route, err := s.departureRoute(context.Background(), card, origin)
		noError(t, err)
		if transit.calls != want || *route.DurationMin != want {
			t.Fatalf("calls = %d, route = %d, want %d", transit.calls, *route.DurationMin, want)
		}
	}
	find(1, card, origin)
	find(1, card, domain.Point{Lat: 35 + 190*meter, Lng: 139})
	find(2, card, domain.Point{Lat: 35 + 210*meter, Lng: 139})
	card.Version++
	find(3, card, domain.Point{Lat: 35 + 210*meter, Lng: 139})
	entry := s.routes.items[card.ID]
	entry.at = entry.at.Add(-routeReuseTime - time.Second)
	s.routes.items[card.ID] = entry
	find(4, card, domain.Point{Lat: 35 + 210*meter, Lng: 139})
	other := addCard(t, m, nil)
	other.CountryCode, other.Geom = card.CountryCode, card.Geom
	find(5, other, origin)
	transit.err = domain.ErrRateLimited
	if _, err := s.departureRoute(context.Background(), other, domain.Point{Lat: 36, Lng: 139}); err == nil {
		t.Fatal("provider error was hidden")
	}
	if got := distanceMeters(domain.Point{Lat: 35, Lng: 139}, domain.Point{Lat: 36, Lng: 139}); math.Abs(got-111195) > 1 {
		t.Fatalf("one degree of latitude = %f", got)
	}
}

func TestUserSettings(t *testing.T) {
	s, m, _ := defectService(t)
	ctx := context.Background()
	value, err := s.GetUserSettings(ctx, "admin")
	noError(t, err)
	if value.Version != 1 || value.Locale != "ko" || value.Theme != "system" || value.TrackMode != "off" || value.Notify == nil || value.CapturePackages == nil {
		t.Fatalf("defaults = %+v", value)
	}
	request := kit.Request{UserSub: "admin"}
	hide := true
	value, err = s.PatchUserSettings(ctx, request, ports.UserSettingsPatchInput{Version: 1, Locale: text("ja"), HideAmounts: &hide,
		QuietFrom: ports.PatchField[string]{Set: true, Value: text("22:00")}})
	noError(t, err)
	if value.Version != 2 || value.Locale != "ja" || !value.HideAmounts || option(value.QuietFrom, "") != "22:00" || value.Theme != "system" {
		t.Fatalf("saved = %+v", value)
	}
	var conflict domain.VersionConflictError
	if _, err := s.PatchUserSettings(ctx, request, ports.UserSettingsPatchInput{Version: 1}); !errors.As(err, &conflict) || conflict.CurrentVersion != 2 {
		t.Fatalf("stale version: %v", err)
	}
	for name, in := range map[string]ports.UserSettingsPatchInput{
		"locale": {Version: 2, Locale: text("en")}, "theme": {Version: 2, Theme: text("blue")}, "track mode": {Version: 2, TrackMode: text("always")},
		"quiet time": {Version: 2, QuietTo: ports.PatchField[string]{Set: true, Value: text("7:00")}}, "version": {},
	} {
		if _, err := s.PatchUserSettings(ctx, request, in); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
	value, err = s.PatchUserSettings(ctx, request, ports.UserSettingsPatchInput{Version: 2, QuietFrom: ports.PatchField[string]{Set: true}})
	noError(t, err)
	if value.QuietFrom != nil || value.Version != 3 || m.settings.Locale != "ja" {
		t.Fatalf("cleared = %+v", value)
	}
}

type memKeys struct {
	saved map[domain.ID]kit.StoredResponse
}

func (k memKeys) Reserve(_ context.Context, request kit.Request) (*kit.StoredResponse, error) {
	if stored, ok := k.saved[*request.Key]; ok {
		return &stored, nil
	}
	k.saved[*request.Key] = kit.StoredResponse{Method: request.Method, Path: request.Path, Hash: request.Hash}
	return nil, nil
}
func (k memKeys) Complete(_ context.Context, _ string, key domain.ID, status int, body []byte) error {
	stored := k.saved[key]
	stored.Status, stored.Body = &status, body
	k.saved[key] = stored
	return nil
}

func TestRestoreTripReplay(t *testing.T) {
	s, m, _ := defectService(t)
	s.Kit.Idempotency = memKeys{map[domain.ID]kit.StoredResponse{}}
	ctx := context.Background()
	noError(t, s.DeleteTrip(ctx, "admin", m.trip.ID))
	key := identity(t)
	request := kit.Request{UserSub: "admin", Key: &key, Method: "POST", Path: "/restore", Hash: []byte{1}}
	first, err := s.RestoreTrip(ctx, request, m.trip.ID)
	noError(t, err)
	again, err := s.RestoreTrip(ctx, request, m.trip.ID)
	noError(t, err)
	if !reflect.DeepEqual(first, again) || m.trip.Version != 3 || len(again.Days) != 3 {
		t.Fatalf("first = %+v, again = %+v", first, again)
	}
}
