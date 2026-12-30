package ws

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"

	api "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const statusTokenExpired websocket.StatusCode = 4401

// Verifier는 토큰을 확인하고 만료 시각을 반환한다. *api.Authenticator가 구현한다.
type Verifier interface {
	Verify(ctx context.Context, token string) (domain.User, time.Time, error)
}

type Handler struct {
	Auth           Verifier
	Hub            *Hub
	OriginPatterns []string
	Context        context.Context
	Here           ports.ContextUseCase
	Alert          func(context.Context, string, domain.ID, domain.ContextAlert) error
	PushSessions   ports.PushDeviceRepository
}

// authenticate는 Sec-WebSocket-Protocol: bearer, <토큰>을 확인한다. 토큰이 없거나 형식이 다르면
// domain.ErrUnauthorized이다. 나머지 오류는 Verifier가 정한 구분을 그대로 쓴다.
func authenticate(r *http.Request, auth Verifier) (domain.User, time.Time, error) {
	protocols := strings.Split(strings.Join(r.Header.Values("Sec-WebSocket-Protocol"), ","), ",")
	if len(protocols) != 2 || strings.TrimSpace(protocols[0]) != "bearer" || strings.TrimSpace(protocols[1]) == "" {
		return domain.User{}, time.Time{}, domain.ErrUnauthorized
	}
	return auth.Verify(r.Context(), strings.TrimSpace(protocols[1]))
}

// requestedDevice는 deviceId로 지정한 푸시 기기를 확인한다. 지정하지 않았으면 nil이다.
func requestedDevice(r *http.Request, sessions ports.PushDeviceRepository, sub string) (*domain.ID, error) {
	raw := r.URL.Query().Get("deviceId")
	if raw == "" || sessions == nil {
		return nil, nil
	}
	id, err := domain.ParseID(raw)
	if err != nil {
		return nil, err
	}
	if _, err := sessions.GetDevice(r.Context(), sub, id); err != nil {
		return nil, err
	}
	return &id, nil
}

// connection은 열린 연결이다. ctx는 토큰이 만료되거나 서버가 멈추거나 cancel을 부르면 끝난다.
type connection struct {
	*websocket.Conn
	ctx    context.Context
	cancel context.CancelFunc
	// release는 연결을 닫고 타이머를 멈춘다. 처리가 끝나면 부른다.
	release func()
}

// accept는 연결을 열고, 토큰이 만료되면 4401로 닫는다. 연결을 열지 못하면 응답까지 보낸 뒤 false를 반환한다.
func accept(w http.ResponseWriter, r *http.Request, origins []string, expiresAt time.Time, server context.Context) (connection, bool) {
	if !time.Now().Before(expiresAt) {
		api.WriteError(w, r, domain.ErrUnauthorized)
		return connection{}, false
	}
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		Subprotocols: []string{"bearer"}, OriginPatterns: origins,
	})
	if err != nil {
		return connection{}, false
	}
	conn.SetReadLimit(4096)
	ctx, cancel := context.WithCancel(r.Context())
	expiration := time.AfterFunc(time.Until(expiresAt), func() {
		_ = conn.Close(statusTokenExpired, "token expired")
		cancel()
	})
	stop := context.AfterFunc(server, cancel)
	return connection{Conn: conn, ctx: ctx, cancel: cancel, release: func() {
		stop()
		expiration.Stop()
		cancel()
		_ = conn.CloseNow()
	}}, true
}

func (h Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	user, expiresAt, err := authenticate(r, h.Auth)
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	trip, err := domain.ParseID(r.PathValue("tripId"))
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	if _, err := h.Hub.trips.Get(r.Context(), trip); err != nil {
		api.WriteError(w, r, err)
		return
	}
	device, err := requestedDevice(r, h.PushSessions, user.Sub)
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	conn, ok := accept(w, r, h.OriginPatterns, expiresAt, h.Context)
	if !ok {
		return
	}
	defer conn.release()
	ctx, cancel := conn.ctx, conn.cancel
	c := &client{user: user, events: make(chan []byte, 64), cancel: cancel}
	id, err := h.Hub.join(ctx, trip, c)
	if err != nil {
		return
	}
	if device != nil {
		if err := h.PushSessions.SetPushSession(ctx, user.Sub, *device, id, time.Now().Add(2*heartbeat)); err != nil {
			h.Hub.remove(trip, id)
			return
		}
		defer func() {
			cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = h.PushSessions.DeletePushSession(cleanup, *device, id)
		}()
	}
	defer func() {
		h.Hub.remove(trip, id)
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := h.Hub.sendPresence(cleanup, trip, user.Username); err != nil {
			h.Hub.log.Warn("presence disconnect failed")
		}
	}()
	go h.read(ctx, cancel, conn.Conn, trip, id, c)
	ping := time.NewTicker(heartbeat)
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case event := <-c.events:
			write, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := conn.Write(write, websocket.MessageText, event)
			cancel()
			if err != nil {
				return
			}
		case <-ping.C:
			pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := conn.Ping(pingCtx)
			if err == nil && device != nil {
				err = h.PushSessions.SetPushSession(pingCtx, user.Sub, *device, id, time.Now().Add(2*heartbeat))
			}
			cancel()
			if err != nil {
				return
			}
		}
	}
}

func (h Handler) read(ctx context.Context, cancel context.CancelFunc, conn *websocket.Conn, trip domain.ID, id string, c *client) {
	var lastContext time.Time
	var priorAlerts map[domain.ID]bool
	defer cancel()
	for {
		kind, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		var event gen.LocationPresenceEvent
		if kind != websocket.MessageText || json.Unmarshal(data, &event) != nil || event.Type != gen.PresenceLocation {
			continue
		}
		p := event.Data
		location := domain.LocationPresence{Point: domain.Point{Lat: p.Lat, Lng: p.Lng},
			AccuracyM: p.AccuracyM, RecordedAt: p.RecordedAt}
		if battery, err := p.BatteryPct.Get(); err == nil {
			location.BatteryPct = &battery
		}
		if !validLocation(location) {
			continue
		}
		op, stop := context.WithTimeout(ctx, 5*time.Second)
		err = h.Hub.updateLocation(op, trip, id, location)
		stop()
		if err != nil {
			if ctx.Err() == nil {
				h.Hub.log.Warn("presence update failed")
			}
			continue
		}
		if h.Here != nil && time.Since(lastContext) >= heartbeat {
			lastContext = time.Now()
			priorAlerts = h.contextAlerts(ctx, trip, c, location.Point, priorAlerts)
		}
	}
}

func (h Handler) contextAlerts(ctx context.Context, trip domain.ID, c *client, point domain.Point, prior map[domain.ID]bool) map[domain.ID]bool {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	result, err := h.Here.GetHereContext(ctx, c.user.Sub, trip, point)
	if err != nil {
		return prior
	}
	current := make(map[domain.ID]bool)
	send := func(id domain.ID, alert domain.ContextAlert) {
		current[id] = true
		if prior[id] {
			return
		}
		data, err := api.EncodeEvent(domain.TripEvent{Type: domain.EventContextAlert, Data: alert, SentAt: time.Now().UTC()})
		if err == nil {
			h.Hub.deliver(c, data)
		}
		if h.Alert != nil && h.Alert(ctx, c.user.Sub, trip, alert) != nil {
			h.Hub.log.Warn("context push enqueue failed")
		}
	}
	if result.NextDeparture != nil {
		send(result.NextDeparture.Card.ID, domain.ContextAlert{Departure: result.NextDeparture})
	}
	for _, nearby := range result.NearbyCards {
		if current[nearby.Card.ID] {
			continue
		}
		send(nearby.Card.ID, domain.ContextAlert{NearbyCard: &nearby})
	}
	return current
}
