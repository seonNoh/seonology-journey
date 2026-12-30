package ws

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/syncer"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type fakeHead struct {
	seq   atomic.Int64
	reads atomic.Int32
	fail  atomic.Int32
}

func (f *fakeHead) read(context.Context) (int64, error) {
	f.reads.Add(1)
	if f.fail.Load() > 0 {
		f.fail.Add(-1)
		return 0, errors.New("database unavailable")
	}
	return f.seq.Load(), nil
}

func discardLog() *slog.Logger { return slog.New(slog.DiscardHandler) }

func received(client *syncClient) []int64 {
	var result []int64
	for {
		select {
		case seq := <-client.signal:
			result = append(result, seq)
		default:
			return result
		}
	}
}

func expect(t *testing.T, client *syncClient, want ...int64) {
	t.Helper()
	got := received(client)
	if len(got) != len(want) || len(want) == 1 && got[0] != want[0] {
		t.Fatalf("signals %v, want %v", got, want)
	}
}

func TestSyncHubMergesChangesWithinWindow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		head, pushes := new(fakeHead), new(atomic.Int32)
		hub := NewSyncHub(SyncConfig{LastSeq: head.read, Log: discardLog(),
			Push: func(context.Context) error { pushes.Add(1); return nil }})
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go hub.Run(ctx)

		client := hub.join("one")
		head.seq.Store(100)
		hub.NotifyReconnect()
		time.Sleep(syncWindow + time.Millisecond)
		synctest.Wait()
		expect(t, client, 100)
		if pushes.Load() != 0 {
			t.Fatal("the first subscription must not wake phones")
		}

		// 50ms 간격의 변경 4건은 신호 하나이고, 순번은 마지막 값이다.
		reads := head.reads.Load()
		for seq := int64(101); seq <= 104; seq++ {
			head.seq.Store(seq)
			hub.NotifyChanged()
			time.Sleep(50 * time.Millisecond)
		}
		synctest.Wait()
		expect(t, client, 104)
		if head.reads.Load() != reads+1 || pushes.Load() != 1 {
			t.Fatalf("reads %d pushes %d", head.reads.Load()-reads, pushes.Load())
		}

		// 저장이 계속 이어져도 신호가 밀리지 않는다.
		count := 0
		for i := range 40 {
			head.seq.Store(int64(105 + i))
			hub.NotifyChanged()
			time.Sleep(50 * time.Millisecond)
			synctest.Wait()
			count += len(received(client))
		}
		if count < 8 || count > 10 {
			t.Fatalf("2 seconds of changes produced %d signals", count)
		}
	})
}

func TestSyncHubReconnectAndRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		head, pushes, pushFailures := new(fakeHead), new(atomic.Int32), new(atomic.Int32)
		hub := NewSyncHub(SyncConfig{LastSeq: head.read, Log: discardLog(), Push: func(context.Context) error {
			if pushFailures.Load() > 0 {
				pushFailures.Add(-1)
				return errors.New("queue unavailable")
			}
			pushes.Add(1)
			return nil
		}})
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go hub.Run(ctx)
		settle := func(wait time.Duration) { time.Sleep(wait); synctest.Wait() }

		client := hub.join("one")
		head.seq.Store(10)
		hub.NotifyReconnect()
		settle(time.Second)
		expect(t, client, 10)

		// 순번이 그대로여도 다시 구독하면 한 번 보내고, 휴대폰은 깨우지 않는다.
		hub.NotifyReconnect()
		settle(time.Second)
		expect(t, client, 10)
		if pushes.Load() != 0 {
			t.Fatal("unchanged sequence woke phones")
		}

		// 끊긴 동안의 변경은 알림 없이 순번으로 알아낸다.
		head.seq.Store(15)
		hub.NotifyReconnect()
		settle(time.Second)
		expect(t, client, 15)
		if pushes.Load() != 1 {
			t.Fatalf("missed changes: %d pushes", pushes.Load())
		}

		// 순번을 읽지 못하면 새 알림이 없어도 다시 읽는다.
		head.seq.Store(16)
		head.fail.Store(2)
		hub.NotifyChanged()
		settle(500 * time.Millisecond)
		expect(t, client)
		settle(5 * time.Second)
		expect(t, client, 16)

		// 푸시 등록만 실패하면 신호를 다시 보내지 않고 등록만 다시 한다.
		before := pushes.Load()
		pushFailures.Store(1)
		head.seq.Store(17)
		hub.NotifyChanged()
		settle(5 * time.Second)
		expect(t, client, 17)
		if pushes.Load() != before+1 {
			t.Fatalf("push retried %d times", pushes.Load()-before)
		}

		// 나간 기기에는 보내지 않는다.
		hub.leave("one")
		head.seq.Store(18)
		hub.NotifyChanged()
		settle(time.Second)
		expect(t, client)
	})
}

type fakeVerifier struct {
	err     error
	expires time.Time
}

func (f fakeVerifier) Verify(_ context.Context, token string) (domain.User, time.Time, error) {
	if token != "valid" {
		return domain.User{}, time.Time{}, domain.ErrUnauthorized
	}
	return domain.User{Sub: "sub-seon", Username: domain.UserSeon}, f.expires, f.err
}

// fakeDevices는 시험에서 부르는 함수만 구현한다.
type fakeDevices struct {
	ports.PushDeviceRepository
	owned    domain.ID
	mu       sync.Mutex
	sessions map[string]bool
}

func (f *fakeDevices) GetDevice(_ context.Context, sub string, id domain.ID) (ports.PushDevice, error) {
	if sub != "sub-seon" || id != f.owned {
		return ports.PushDevice{}, domain.ErrNotFound
	}
	return ports.PushDevice{ID: id}, nil
}

func (f *fakeDevices) SetPushSession(_ context.Context, _ string, _ domain.ID, session string, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sessions[session] = true
	return nil
}

func (f *fakeDevices) DeletePushSession(_ context.Context, _ domain.ID, session string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.sessions, session)
	return nil
}

func (f *fakeDevices) list() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var result []string
	for session := range f.sessions {
		result = append(result, session)
	}
	return result
}

func eventually(t *testing.T, what string, check func() bool) {
	t.Helper()
	for range 500 {
		if check() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal(what)
}

func testID(t *testing.T, last string) domain.ID {
	t.Helper()
	id, err := domain.ParseID("01890000-0000-7000-8000-00000000000" + last)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func syncServer(t *testing.T, handler http.Handler) string {
	t.Helper()
	mux := http.NewServeMux()
	mux.Handle("GET /ws/v1/sync", handler)
	mux.Handle("GET /ws/v1/trips/{tripId}", handler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return "ws" + strings.TrimPrefix(server.URL, "http")
}

func dialStatus(t *testing.T, url string, options *websocket.DialOptions) int {
	t.Helper()
	conn, response, err := websocket.Dial(t.Context(), url, options)
	if err == nil {
		_ = conn.CloseNow()
	}
	if response == nil {
		t.Fatalf("no response: %v", err)
	}
	return response.StatusCode
}

func TestHandshakeSeparatesUnauthorizedAndForbidden(t *testing.T) {
	later := time.Now().Add(time.Hour)
	devices := &fakeDevices{owned: testID(t, "1"), sessions: map[string]bool{}}
	hub := NewSyncHub(SyncConfig{LastSeq: new(fakeHead).read, Log: discardLog()})
	for _, test := range []struct {
		name      string
		verifier  fakeVerifier
		protocols []string
		origin    string
		query     string
		want      int
	}{
		{name: "no token", verifier: fakeVerifier{expires: later}, want: 401},
		{name: "no scheme", verifier: fakeVerifier{expires: later}, protocols: []string{"valid"}, want: 401},
		{name: "invalid token", verifier: fakeVerifier{expires: later}, protocols: []string{"bearer", "broken"}, want: 401},
		{name: "expired after verification", verifier: fakeVerifier{expires: time.Now().Add(-time.Second)}, protocols: []string{"bearer", "valid"}, want: 401},
		{name: "other account", verifier: fakeVerifier{err: domain.ErrForbidden}, protocols: []string{"bearer", "valid"}, want: 403},
		{name: "key server down", verifier: fakeVerifier{err: domain.ErrProviderUnavailable}, protocols: []string{"bearer", "valid"}, want: 503},
		{name: "other origin", verifier: fakeVerifier{expires: later}, protocols: []string{"bearer", "valid"}, origin: "https://other.example", want: 403},
		{name: "other device", verifier: fakeVerifier{expires: later}, protocols: []string{"bearer", "valid"}, query: "?deviceId=" + testID(t, "2").String(), want: 404},
		{name: "accepted", verifier: fakeVerifier{expires: later}, protocols: []string{"bearer", "valid"}, origin: "https://journey.example", want: 101},
	} {
		t.Run(test.name, func(t *testing.T) {
			options := &websocket.DialOptions{Subprotocols: test.protocols, HTTPHeader: http.Header{}}
			if test.origin != "" {
				options.HTTPHeader.Set("Origin", test.origin)
			}
			base := syncServer(t, SyncHandler{Auth: test.verifier, Hub: hub, OriginPatterns: []string{"journey.example"}, Context: t.Context(), PushSessions: devices})
			if got := dialStatus(t, base+"/ws/v1/sync"+test.query, options); got != test.want {
				t.Fatalf("sync status %d, want %d", got, test.want)
			}
			if test.want != 401 {
				return
			}
			trips := NewHub(nil, liveTrip{}, discardLog(), nil)
			base = syncServer(t, Handler{Auth: test.verifier, Hub: trips, Context: t.Context()})
			if got := dialStatus(t, base+"/ws/v1/trips/"+testID(t, "3").String(), options); got != 401 {
				t.Fatalf("trip status %d, want 401", got)
			}
		})
	}
}

type liveTrip struct{ ports.TripRepository }

func (liveTrip) Get(_ context.Context, id domain.ID) (domain.Trip, error) {
	return domain.Trip{ID: id}, nil
}

func TestSyncHandlerSendsSignalAndTracksDevice(t *testing.T) {
	head, active := new(fakeHead), new(atomic.Int32)
	devices := &fakeDevices{owned: testID(t, "1"), sessions: map[string]bool{}}
	hub := NewSyncHub(SyncConfig{LastSeq: head.read, Log: discardLog(), Active: func(delta int) { active.Add(int32(delta)) }})
	go hub.Run(t.Context())
	base := syncServer(t, SyncHandler{Auth: fakeVerifier{expires: time.Now().Add(time.Hour)}, Hub: hub, Context: t.Context(), PushSessions: devices})

	conn, _, err := websocket.Dial(t.Context(), base+"/ws/v1/sync?deviceId="+devices.owned.String(), &websocket.DialOptions{Subprotocols: []string{"bearer", "valid"}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.CloseNow() }()
	eventually(t, "session was not registered", func() bool { return len(devices.list()) == 1 && active.Load() == 1 })
	if session := devices.list()[0]; !strings.HasPrefix(session, syncer.SessionPrefix) {
		t.Fatalf("session %q", session)
	}

	head.seq.Store(1234)
	hub.NotifyChanged()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	kind, body, err := conn.Read(ctx)
	if err != nil || kind != websocket.MessageText || string(body) != `{"type":"sync.changed","data":{"seq":1234}}` || !json.Valid(body) {
		t.Fatalf("signal %q %v", body, err)
	}

	_ = conn.Close(websocket.StatusNormalClosure, "")
	eventually(t, "session was not removed", func() bool { return len(devices.list()) == 0 && active.Load() == 0 })
}

func TestSyncHandlerClosesExpiredToken(t *testing.T) {
	hub := NewSyncHub(SyncConfig{LastSeq: new(fakeHead).read, Log: discardLog()})
	base := syncServer(t, SyncHandler{Auth: fakeVerifier{expires: time.Now().Add(300 * time.Millisecond)}, Hub: hub, Context: t.Context()})
	conn, _, err := websocket.Dial(t.Context(), base+"/ws/v1/sync", &websocket.DialOptions{Subprotocols: []string{"bearer", "valid"}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.CloseNow() }()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if _, _, err := conn.Read(ctx); websocket.CloseStatus(err) != statusTokenExpired {
		t.Fatalf("close status %d: %v", websocket.CloseStatus(err), err)
	}
}

type fakeChannels struct {
	channels []string
	events   [][2]string
}

func (*fakeChannels) Publish(context.Context, string) error      { return nil }
func (*fakeChannels) PublishEvent(context.Context, string) error { return nil }
func (f *fakeChannels) ListenChannels(_ context.Context, channels []string, ready func(), receive func(channel, payload string)) error {
	f.channels = channels
	ready()
	for _, event := range f.events {
		receive(event[0], event[1])
	}
	return errors.New("connection lost")
}

func TestSharedBusSplitsChannels(t *testing.T) {
	hub := NewSyncHub(SyncConfig{LastSeq: new(fakeHead).read, Log: discardLog()})
	store := &fakeChannels{events: [][2]string{{"trips", "a"}, {"sync", ""}, {"trips", "b"}}}
	bus := SharedBus{Store: store, Sync: hub, TripChannel: "trips", SyncChannel: "sync"}
	ready, payloads := 0, ""
	for range 2 {
		if err := bus.Listen(t.Context(), func() { ready++ }, func(payload string) { payloads += payload }); err == nil {
			t.Fatal("connection error was hidden")
		}
		if !hub.resend || !hub.changed {
			t.Fatalf("resend %v changed %v", hub.resend, hub.changed)
		}
		hub.resend, hub.changed = false, false
	}
	if ready != 2 || payloads != "abab" || strings.Join(store.channels, ",") != "trips,sync" {
		t.Fatalf("ready %d payloads %q channels %v", ready, payloads, store.channels)
	}
}
