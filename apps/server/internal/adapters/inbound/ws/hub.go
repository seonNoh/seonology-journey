package ws

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"

	api "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const heartbeat = 30 * time.Second

type Bus interface {
	Publish(context.Context, string) error
	PublishEvent(context.Context, string) error
	Listen(context.Context, func(), func(string)) error
}

type Hub struct {
	bus    Bus
	trips  ports.TripRepository
	log    *slog.Logger
	node   string
	active func(int)
	mu     sync.Mutex
	rooms  map[domain.ID]map[string]*client
	peers  map[peerKey]domain.PartnerPresence
}

type client struct {
	user     domain.User
	events   chan []byte
	location *domain.LocationPresence
	cancel   context.CancelFunc
}

type peerKey struct {
	node string
	trip domain.ID
	user domain.Username
}

type message struct {
	Node     string                  `json:"node"`
	TripID   domain.ID               `json:"tripId"`
	Event    json.RawMessage         `json:"event,omitempty"`
	Presence *domain.PartnerPresence `json:"presence,omitempty"`
}

func NewHub(bus Bus, trips ports.TripRepository, log *slog.Logger, active func(int)) *Hub {
	return &Hub{bus: bus, trips: trips, log: log, node: uuid.NewString(), active: active,
		rooms: make(map[domain.ID]map[string]*client), peers: make(map[peerKey]domain.PartnerPresence)}
}

var _ ports.NotificationPort = (*Hub)(nil)

func (h *Hub) Start(ctx context.Context) <-chan struct{} {
	ready := make(chan struct{})
	var once sync.Once
	go func() {
		for ctx.Err() == nil {
			err := h.bus.Listen(ctx, func() { once.Do(func() { close(ready) }) }, h.receive)
			if err != nil && ctx.Err() == nil {
				h.log.Warn("trip event subscription disconnected")
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
		}
	}()
	go h.refreshPresence(ctx)
	return ready
}

func (h *Hub) BroadcastTripEvent(ctx context.Context, trip domain.ID, event domain.TripEvent) error {
	if !event.Valid() {
		return domain.ErrValidation
	}
	data, err := api.EncodeEvent(event)
	if err != nil {
		return err
	}
	return h.publish(ctx, message{Node: h.node, TripID: trip, Event: data})
}

func (h *Hub) SendPush(context.Context, string, ports.PushMessage) error {
	return domain.ErrProviderUnavailable
}

func (h *Hub) publish(ctx context.Context, event message) error {
	raw, err := json.Marshal(event)
	if err != nil {
		return err
	}
	if len(event.Event) > 0 {
		return h.bus.PublishEvent(ctx, string(raw))
	}
	return h.bus.Publish(ctx, string(raw))
}

func (h *Hub) receive(raw string) {
	var item message
	if err := json.Unmarshal([]byte(raw), &item); err != nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if item.Presence != nil {
		h.receivePresence(item)
		return
	}
	if len(item.Event) == 0 {
		return
	}
	for _, c := range h.rooms[item.TripID] {
		h.deliver(c, item.Event)
	}
}

func (h *Hub) receivePresence(item message) {
	p := *item.Presence
	if !p.Username.Valid() {
		return
	}
	key := peerKey{node: item.Node, trip: item.TripID, user: p.Username}
	if p.Online {
		h.peers[key] = p
	} else {
		delete(h.peers, key)
	}
	h.notifyPartner(item.TripID, p.Username, p.UpdatedAt)
}

func (h *Hub) notifyPartner(trip domain.ID, user domain.Username, at time.Time) {
	p := h.lookupPartner(&trip, user, at)
	data, err := api.EncodeEvent(domain.TripEvent{Type: domain.EventPresencePartner, Data: p, SentAt: at})
	if err != nil {
		return
	}
	for _, c := range h.rooms[trip] {
		if c.user.Username != user {
			h.deliver(c, data)
		}
	}
}

func (h *Hub) deliver(c *client, event []byte) {
	select {
	case c.events <- event:
	default:
		c.cancel()
	}
}

func (h *Hub) Partner(viewer domain.Username) domain.PartnerPresence {
	h.mu.Lock()
	defer h.mu.Unlock()
	result := h.lookupPartner(nil, otherUser(viewer), time.Now().UTC())
	result.Location = nil
	return result
}

func otherUser(viewer domain.Username) domain.Username {
	if viewer == domain.UserSeon {
		return domain.UserKkogu
	}
	return domain.UserSeon
}

func (h *Hub) lookupPartner(trip *domain.ID, user domain.Username, at time.Time) domain.PartnerPresence {
	best := domain.PartnerPresence{Username: user, UpdatedAt: at}
	for key, p := range h.peers {
		if key.user != user || (trip != nil && key.trip != *trip) || at.Sub(p.UpdatedAt) > 3*heartbeat {
			continue
		}
		if !best.Online || (p.Location != nil && (best.Location == nil || p.Location.RecordedAt.After(best.Location.RecordedAt))) {
			best = p
		}
	}
	return best
}

func (h *Hub) join(ctx context.Context, trip domain.ID, c *client) (string, error) {
	id := uuid.NewString()
	h.mu.Lock()
	if h.rooms[trip] == nil {
		h.rooms[trip] = make(map[string]*client)
	}
	h.rooms[trip][id] = c
	if h.active != nil {
		h.active(1)
	}
	at := time.Now().UTC()
	partner := h.lookupPartner(&trip, otherUser(c.user.Username), at)
	h.mu.Unlock()
	data, err := api.EncodeEvent(domain.TripEvent{Type: domain.EventPresencePartner, Data: partner, SentAt: at})
	if err == nil {
		h.deliver(c, data)
	}
	if err := h.sendPresence(ctx, trip, c.user.Username); err != nil {
		h.remove(trip, id)
		return "", err
	}
	return id, nil
}

func (h *Hub) remove(trip domain.ID, id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.rooms[trip][id] != nil && h.active != nil {
		h.active(-1)
	}
	delete(h.rooms[trip], id)
	if len(h.rooms[trip]) == 0 {
		delete(h.rooms, trip)
	}
}

func (h *Hub) updateLocation(ctx context.Context, trip domain.ID, id string, location domain.LocationPresence) error {

	h.mu.Lock()
	client := h.rooms[trip][id]
	h.mu.Unlock()
	if client == nil {
		return nil
	}
	value, err := h.trips.Get(ctx, trip)
	if err != nil {
		return err
	}
	if !value.LiveShareOn || value.Status != domain.TripOngoing {
		return nil
	}
	h.mu.Lock()
	if client.location != nil && !location.RecordedAt.After(client.location.RecordedAt) {
		h.mu.Unlock()
		return nil
	}
	client.location = &location
	h.mu.Unlock()
	return h.sendPresence(ctx, trip, client.user.Username)
}

func (h *Hub) sendPresence(ctx context.Context, trip domain.ID, user domain.Username) error {
	value, err := h.trips.Get(ctx, trip)
	share := err == nil && value.LiveShareOn && value.Status == domain.TripOngoing
	h.mu.Lock()
	p := domain.PartnerPresence{Username: user, UpdatedAt: time.Now().UTC()}
	for _, c := range h.rooms[trip] {
		if c.user.Username != user {
			continue
		}
		p.Online = true
		if !share {
			c.location = nil
		}
		if c.location != nil && (p.Location == nil || c.location.RecordedAt.After(p.Location.RecordedAt)) {
			p.Location = c.location
		}
	}
	h.mu.Unlock()
	return h.publish(ctx, message{Node: h.node, TripID: trip, Presence: &p})
}

func (h *Hub) refreshPresence(ctx context.Context) {
	ticker := time.NewTicker(heartbeat)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			h.mu.Lock()
			var active []peerKey
			for trip, room := range h.rooms {
				users := map[domain.Username]bool{}
				for _, c := range room {
					users[c.user.Username] = true
				}
				for user := range users {
					active = append(active, peerKey{trip: trip, user: user})
				}
			}
			for key, p := range h.peers {
				if now.Sub(p.UpdatedAt) > 3*heartbeat {
					delete(h.peers, key)
					h.notifyPartner(key.trip, key.user, now.UTC())
				}
			}
			h.mu.Unlock()
			for _, key := range active {
				operation, cancel := context.WithTimeout(ctx, 5*time.Second)
				if err := h.sendPresence(operation, key.trip, key.user); err != nil {
					h.log.Warn("presence refresh failed")
				}
				cancel()
			}
		}
	}
}

func validLocation(location domain.LocationPresence) bool {
	return location.Valid() && location.AccuracyM >= 0 && location.AccuracyM <= 100 &&
		(location.BatteryPct == nil || *location.BatteryPct >= 0 && *location.BatteryPct <= 100) && !location.RecordedAt.IsZero()
}
