package ws

import (
	"context"
	"net/http"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	api "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/syncer"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// SyncHandler는 GET /ws/v1/sync에 응답한다. 여행을 정하지 않고 연결하며 서버가 보내는 신호만 있다.
//
// 휴대폰은 ?deviceId=로 등록한 푸시 기기를 알린다. 연결된 동안에는 그 기기에 푸시를 보내지 않는다.
type SyncHandler struct {
	Auth           Verifier
	Hub            *SyncHub
	OriginPatterns []string
	Context        context.Context
	PushSessions   ports.PushDeviceRepository
}

func (h SyncHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	user, expiresAt, err := authenticate(r, h.Auth)
	if err != nil {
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
	ctx := conn.ctx

	id := syncer.SessionPrefix + uuid.NewString()
	client := h.Hub.join(id)
	defer h.Hub.leave(id)
	renew := func(ctx context.Context) error {
		if device == nil {
			return nil
		}
		return h.PushSessions.SetPushSession(ctx, user.Sub, *device, id, time.Now().Add(2*heartbeat))
	}
	if renew(ctx) != nil {
		return
	}
	if device != nil {
		defer func() {
			cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = h.PushSessions.DeletePushSession(cleanup, *device, id)
		}()
	}

	go discard(conn)
	ping := time.NewTicker(heartbeat)
	defer ping.Stop()
	for {
		var operation func(context.Context) error
		select {
		case <-ctx.Done():
			return
		case seq := <-client.signal:
			operation = func(ctx context.Context) error { return conn.Write(ctx, websocket.MessageText, encodeSyncChanged(seq)) }
		case <-ping.C:
			operation = func(ctx context.Context) error {
				if err := conn.Ping(ctx); err != nil {
					return err
				}
				return renew(ctx)
			}
		}
		limited, stop := context.WithTimeout(ctx, 5*time.Second)
		err := operation(limited)
		stop()
		if err != nil {
			return
		}
	}
}

// discard는 받은 메시지를 버린다. 읽고 있어야 닫기와 핑 응답이 처리된다.
func discard(conn connection) {
	defer conn.cancel()
	for {
		if _, _, err := conn.Read(conn.ctx); err != nil {
			return
		}
	}
}
