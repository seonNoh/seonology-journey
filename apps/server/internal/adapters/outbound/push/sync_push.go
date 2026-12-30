package push

import (
	"context"
	"strconv"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// DataPriority는 Android가 데이터 메시지를 전달하는 순서이다.
type DataPriority string

const (
	// DataPriorityNormal은 화면에 표시하지 않는 동기화에 쓴다. 높은 순서로 보낸 메시지가 알림을 띄우지 않으면
	// FCM이 그 앱의 메시지를 낮은 순서로 바꾸므로, 출발 알림처럼 급한 메시지까지 늦어진다.
	// https://firebase.google.com/docs/cloud-messaging/android-message-priority
	DataPriorityNormal DataPriority = "normal"
	DataPriorityHigh   DataPriority = "high"
)

const (
	syncCollapseKey = "sync"
	syncMessageType = "sync.changed"
)

// DataMessage는 알림을 띄우지 않고 앱의 코드만 실행하는 메시지이다.
type DataMessage struct {
	Data map[string]string
	// CollapseKey가 같은 메시지는 기기가 꺼져 있는 동안 마지막 것만 남는다.
	CollapseKey string
	// Priority를 비우면 DataPriorityNormal이다.
	Priority DataPriority
}

// SendDataToToken은 notification 없이 data만 보낸다. 폐기된 토큰에는 domain.ErrNotFound를 반환한다.
func (a *FCMAdapter) SendDataToToken(ctx context.Context, token string, message DataMessage) (string, error) {
	switch message.Priority {
	case "":
		message.Priority = DataPriorityNormal
	case DataPriorityNormal, DataPriorityHigh:
	default:
		return "", domain.ErrValidation
	}
	if len(message.Data) == 0 {
		return "", domain.ErrValidation
	}
	android := map[string]string{"priority": string(message.Priority)}
	if message.CollapseKey != "" {
		android["collapse_key"] = message.CollapseKey
	}
	return a.send(ctx, token, message.Data, map[string]any{"android": android})
}

// SyncPushEnabled는 FCM이 설정되어 있는지 확인한다.
func (a Devices) SyncPushEnabled() bool { return a.FCM != nil }

// SendSyncPush는 휴대폰에 변경 신호를 보낸다. 내용은 /ws/v1/sync의 신호와 같다.
func (a Devices) SendSyncPush(ctx context.Context, token string, seq int64) error {
	if a.FCM == nil {
		return domain.ErrProviderUnavailable
	}
	_, err := a.FCM.SendDataToToken(ctx, token, DataMessage{CollapseKey: syncCollapseKey,
		Data: map[string]string{"type": syncMessageType, "seq": strconv.FormatInt(seq, 10)}})
	return err
}
