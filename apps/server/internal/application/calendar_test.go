package application

import (
	"context"
	"crypto/rand"
	"errors"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type fakeCalendarConnections struct {
	ports.CalendarConnectionRepository
	connection domain.CalendarConnection
}

func (f *fakeCalendarConnections) Get(context.Context, string) (domain.CalendarConnection, error) {
	return f.connection, nil
}

type fakeCalendarPort struct {
	ports.CalendarPort
	pages map[string]ports.Page[domain.CalendarListEntry]
	calls int
}

func (f *fakeCalendarPort) ListCalendars(_ context.Context, _ ports.CalendarCredentials, page ports.PageRequest) (ports.Page[domain.CalendarListEntry], error) {
	f.calls++
	cursor := ""
	if page.Cursor != nil {
		cursor = *page.Cursor
	}
	return f.pages[cursor], nil
}

type fakeTx struct{}

func (fakeTx) WithinTx(ctx context.Context, run func(context.Context) error) error { return run(ctx) }

type fakeCalendarJobs struct {
	CalendarJobs
	saved *ports.CalendarPatchInput
}

func (*fakeCalendarJobs) LockCalendarTransitions(context.Context) error { return nil }
func (*fakeCalendarJobs) ListCalendarEvents(context.Context, string) ([]ports.CalendarTransitionEvent, error) {
	return nil, nil
}

func (f *fakeCalendarJobs) UpdateCalendarSettings(_ context.Context, sub string, in ports.CalendarPatchInput, at time.Time) (domain.CalendarConnection, error) {
	f.saved = &in
	return domain.CalendarConnection{UserSub: sub, TargetCalendarID: *in.TargetCalendarID, SyncEnabled: true, UpdatedAt: at}, nil
}

func text(v string) *string { return &v }

func calendarTestService(t *testing.T, pages map[string]ports.Page[domain.CalendarListEntry]) (*Service, *fakeCalendarPort, *fakeCalendarJobs) {
	t.Helper()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	s := &Service{Config: Config{CalendarEncryptionKey: key}}
	aead, err := s.calendarCipher()
	if err != nil {
		t.Fatal(err)
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		t.Fatal(err)
	}
	token := aead.Seal(nonce, nonce, []byte("refresh-token"), []byte("sub-a"))
	port := &fakeCalendarPort{pages: pages}
	jobs := &fakeCalendarJobs{}
	s.CalendarConnections = &fakeCalendarConnections{connection: domain.CalendarConnection{UserSub: "sub-a", GoogleEmail: "a@example.com", TargetCalendarID: "primary", EncryptedToken: token}}
	s.CalendarJobs = jobs
	s.Tx = fakeTx{}
	s.Calendar = port
	return s, port, jobs
}

func TestPatchGoogleCalendarTarget(t *testing.T) {
	pages := map[string]ports.Page[domain.CalendarListEntry]{
		"": {Items: []domain.CalendarListEntry{
			{ID: "a@example.com", Primary: true, AccessRole: text("owner")},
			{ID: "holidays@group.v.calendar.google.com", AccessRole: text("reader")},
		}, NextCursor: text("p2")},
		"p2": {Items: []domain.CalendarListEntry{
			{ID: "shared@group.calendar.google.com", AccessRole: text("writer")},
		}},
	}
	cases := []struct {
		name   string
		target string
		want   error
		calls  int
	}{
		{name: "primary alias skips lookup", target: "primary", calls: 0},
		{name: "own calendar on first page", target: "a@example.com", calls: 1},
		{name: "writable calendar on second page", target: "shared@group.calendar.google.com", calls: 2},
		{name: "read-only calendar", target: "holidays@group.v.calendar.google.com", want: domain.ErrForbidden, calls: 1},
		{name: "other user's calendar", target: "b@example.com", want: domain.ErrValidation, calls: 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, port, jobs := calendarTestService(t, pages)
			_, err := s.PatchGoogleCalendar(context.Background(), "sub-a", ports.CalendarPatchInput{TargetCalendarID: text(tc.target)})
			if !errors.Is(err, tc.want) || (tc.want == nil && err != nil) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if port.calls != tc.calls {
				t.Fatalf("ListCalendars calls = %d, want %d", port.calls, tc.calls)
			}
			if saved := jobs.saved != nil; saved != (tc.want == nil) {
				t.Fatalf("saved = %t, want %t", saved, tc.want == nil)
			}
		})
	}
}

func TestPatchGoogleCalendarSyncOnlySkipsLookup(t *testing.T) {
	s, port, _ := calendarTestService(t, nil)
	enabled := false
	s.CalendarJobs = &syncOnlyJobs{}
	if _, err := s.PatchGoogleCalendar(context.Background(), "sub-a", ports.CalendarPatchInput{SyncEnabled: &enabled}); err != nil {
		t.Fatal(err)
	}
	if port.calls != 0 {
		t.Fatalf("ListCalendars calls = %d, want 0", port.calls)
	}
}

type syncOnlyJobs struct{ fakeCalendarJobs }

func (syncOnlyJobs) UpdateCalendarSettings(_ context.Context, sub string, _ ports.CalendarPatchInput, at time.Time) (domain.CalendarConnection, error) {
	return domain.CalendarConnection{UserSub: sub, GoogleEmail: "a@example.com", TargetCalendarID: "primary", UpdatedAt: at}, nil
}
