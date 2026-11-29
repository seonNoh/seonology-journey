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

type Handler struct {
	Auth           *api.Authenticator
	Hub            *Hub
	OriginPatterns []string
	Context        context.Context
	Here           ports.ContextUseCase
	Alert          func(context.Context, string, domain.ID, domain.ContextAlert) error
	PushSessions   ports.PushDeviceRepository
}

func (h Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	protocols := strings.Split(strings.Join(r.Header.Values("Sec-WebSocket-Protocol"), ","), ",")
	if len(protocols) != 2 || strings.TrimSpace(protocols[0]) != "bearer" {
		api.WriteError(w, r, domain.ErrForbidden)
		return
	}
	user, expiresAt, err := h.Auth.Verify(r.Context(), strings.TrimSpace(protocols[1]))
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
	var device *domain.ID
	if raw := r.URL.Query().Get("deviceId"); raw != "" && h.PushSessions != nil {
		id, err := domain.ParseID(raw)
		if err == nil {
			_, err = h.PushSessions.GetDevice(r.Context(), user.Sub, id)
		}
		if err != nil {
			api.WriteError(w, r, err)
			return
		}
		device = &id
	}
	if !time.Now().Before(expiresAt) {
		api.WriteError(w, r, domain.ErrForbidden)
		return
	}
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		Subprotocols: []string{"bearer"}, OriginPatterns: h.OriginPatterns,
	})
	if err != nil {
		return
	}
	defer func() { _ = conn.CloseNow() }()
	conn.SetReadLimit(4096)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	expiration := time.AfterFunc(time.Until(expiresAt), func() {
		_ = conn.Close(statusTokenExpired, "token expired")
		cancel()
	})
	defer expiration.Stop()
	stop := context.AfterFunc(h.Context, cancel)
	defer stop()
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
	go h.read(ctx, cancel, conn, trip, id, c)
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
