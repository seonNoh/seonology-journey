package ws

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"
)

const (
	// syncWindow 동안의 변경은 신호 하나로 묶는다.
	syncWindow = 200 * time.Millisecond
	// syncRetry는 순번을 읽지 못했을 때 다시 읽기까지의 시간이다.
	syncRetry = time.Second
)

const eventSyncChanged = "sync.changed"

// SyncConfig는 SyncHub가 쓰는 함수이다.
type SyncConfig struct {
	// LastSeq는 마지막 변경 순번을 읽는다.
	LastSeq func(context.Context) (int64, error)
	// Push는 연결이 끊긴 휴대폰에 보낼 신호를 등록한다. nil이면 등록하지 않는다.
	Push func(context.Context) error
	Log  *slog.Logger
	// Active는 연결 수가 바뀔 때 부른다. nil일 수 있다.
	Active func(int)
}

// SyncHub는 자료가 바뀌었다는 신호를 이 파드에 연결된 모든 기기에 보낸다.
//
// 신호에는 순번만 있고, 기기는 신호를 받으면 /sync/changes에서 자기가 볼 수 있는 변경을 받는다.
type SyncHub struct {
	config SyncConfig
	wake   chan struct{}

	mu      sync.Mutex
	changed bool // journey_sync 알림을 받음
	resend  bool // 다시 구독함. 끊긴 동안의 알림은 오지 않으므로 순번이 같아도 보낸다.
	last    int64
	clients map[string]*syncClient
}

type syncClient struct {
	// signal에는 아직 보내지 않은 마지막 순번 하나만 있다.
	signal chan int64
}

// NewSyncHub는 신호를 보내는 허브를 만든다. Run을 실행해야 신호가 나간다.
func NewSyncHub(config SyncConfig) *SyncHub {
	return &SyncHub{config: config, wake: make(chan struct{}, 1), clients: make(map[string]*syncClient)}
}

// NotifyChanged는 journey_sync 알림을 받을 때 부른다. 기다리지 않는다.
func (h *SyncHub) NotifyChanged() { h.request(&h.changed) }

// NotifyReconnect는 journey_sync를 구독할 때마다 부른다. 연결된 기기에 현재 순번을 한 번 보낸다.
func (h *SyncHub) NotifyReconnect() { h.request(&h.resend) }

func (h *SyncHub) request(flag *bool) {
	h.mu.Lock()
	*flag = true
	h.mu.Unlock()
	h.poke()
}

func (h *SyncHub) poke() {
	select {
	case h.wake <- struct{}{}:
	default:
	}
}

// Run은 ctx가 끝날 때까지 신호를 보낸다.
//
// 첫 알림부터 syncWindow를 기다린 뒤 순번을 한 번 읽는다. 알림이 올 때마다 다시 기다리면
// 저장이 이어지는 동안 신호가 나가지 않으므로 기다리는 시간을 늘리지 않는다.
func (h *SyncHub) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-h.wake:
		}
		if !sleep(ctx, syncWindow) {
			return
		}
		if !h.flush(ctx) {
			if !sleep(ctx, syncRetry) {
				return
			}
			h.poke()
		}
	}
}

func sleep(ctx context.Context, wait time.Duration) bool {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// flush는 순번을 읽어 신호를 보낸다. 실패하면 다시 할 일을 남겨 두고 false를 반환한다.
func (h *SyncHub) flush(ctx context.Context) bool {
	// 요청을 먼저 거둔 뒤에 읽는다. 읽는 동안 온 알림은 다음 차례에 처리한다.
	h.mu.Lock()
	changed, resend := h.changed, h.resend
	h.changed, h.resend = false, false
	h.mu.Unlock()
	if !changed && !resend {
		return true
	}
	read, cancel := context.WithTimeout(ctx, 5*time.Second)
	seq, err := h.config.LastSeq(read)
	cancel()
	if err != nil {
		return h.postpone(ctx, "sync sequence read failed", changed, resend)
	}

	h.mu.Lock()
	moved := seq > h.last
	// 파드가 시작할 때의 첫 구독은 놓친 변경이 아니므로 휴대폰을 깨우지 않는다.
	push := changed || moved && h.last > 0
	h.last = max(h.last, seq)
	if moved || resend {
		for _, client := range h.clients {
			client.offer(seq)
		}
	}
	h.mu.Unlock()

	if push && h.config.Push != nil {
		write, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if err := h.config.Push(write); err != nil {
			return h.postpone(ctx, "sync push enqueue failed", true, false)
		}
	}
	return true
}

func (h *SyncHub) postpone(ctx context.Context, reason string, changed, resend bool) bool {
	h.mu.Lock()
	h.changed, h.resend = h.changed || changed, h.resend || resend
	h.mu.Unlock()
	if ctx.Err() == nil {
		h.config.Log.Warn(reason)
	}
	return false
}

// offer는 보내지 않은 순번을 새 순번으로 바꾼다. SyncHub.mu를 잡고 부른다.
func (c *syncClient) offer(seq int64) {
	select {
	case <-c.signal:
	default:
	}
	c.signal <- seq
}

func (h *SyncHub) join(id string) *syncClient {
	client := &syncClient{signal: make(chan int64, 1)}
	h.mu.Lock()
	h.clients[id] = client
	h.mu.Unlock()
	if h.config.Active != nil {
		h.config.Active(1)
	}
	return client
}

func (h *SyncHub) leave(id string) {
	h.mu.Lock()
	_, ok := h.clients[id]
	delete(h.clients, id)
	h.mu.Unlock()
	if ok && h.config.Active != nil {
		h.config.Active(-1)
	}
}

func encodeSyncChanged(seq int64) []byte {
	type data struct {
		Seq int64 `json:"seq"`
	}
	raw, _ := json.Marshal(struct {
		Type string `json:"type"`
		Data data   `json:"data"`
	}{eventSyncChanged, data{seq}})
	return raw
}

// SharedBus는 여행 이벤트와 변경 신호를 DB 연결 하나로 받는 Bus이다. Hub.Start가 끊긴 구독을 다시 연결한다.
type SharedBus struct {
	Store interface {
		Publish(context.Context, string) error
		PublishEvent(context.Context, string) error
		ListenChannels(ctx context.Context, channels []string, ready func(), receive func(channel, payload string)) error
	}
	Sync                     *SyncHub
	TripChannel, SyncChannel string
}

var _ Bus = SharedBus{}

func (b SharedBus) Publish(ctx context.Context, payload string) error {
	return b.Store.Publish(ctx, payload)
}

func (b SharedBus) PublishEvent(ctx context.Context, payload string) error {
	return b.Store.PublishEvent(ctx, payload)
}

// Listen은 구독할 때마다 SyncHub에 알린다. 끊긴 동안의 알림은 다시 오지 않기 때문이다.
func (b SharedBus) Listen(ctx context.Context, ready func(), receive func(string)) error {
	return b.Store.ListenChannels(ctx, []string{b.TripChannel, b.SyncChannel}, func() {
		b.Sync.NotifyReconnect()
		ready()
	}, func(channel, payload string) {
		if channel == b.SyncChannel {
			b.Sync.NotifyChanged()
			return
		}
		receive(payload)
	})
}
