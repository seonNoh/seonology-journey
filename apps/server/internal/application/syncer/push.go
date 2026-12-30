package syncer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// PushJob은 연결이 끊긴 휴대폰에 변경 신호를 보내는 작업이다.
const PushJob = "push.sync"

const (
	// pushWindow 동안의 변경은 휴대폰마다 신호 하나로 묶는다. FCM은 collapse_key가 있는 메시지를
	// 앱과 기기마다 20건까지 바로 보내고 그 뒤에는 3분에 1건씩 늦춘다.
	// https://firebase.google.com/docs/cloud-messaging/throttling-and-quotas
	pushWindow = time.Minute
	// pushSlack은 파드 사이의 시계 차이이다. 구간이 끝나자마자 보내면 시계가 느린 파드가
	// 이미 끝난 작업에 변경을 묶어 신호가 빠질 수 있다.
	pushSlack = 2 * time.Second
)

// SessionPrefix는 push_device_sessions에서 /ws/v1/sync의 접속을 여행 화면의 접속과 구분한다.
const SessionPrefix = "sync:"

// Phone은 변경 신호를 받을 휴대폰이다.
type Phone struct {
	Token string
	// Connected는 /ws/v1/sync에 연결되어 있어 신호를 이미 받는 상태이다.
	Connected bool
}

// PhoneRepository는 FCM에 등록된 휴대폰을 다룬다.
type PhoneRepository interface {
	PhoneIDs(ctx context.Context) ([]domain.ID, error)
	// Phone은 등록이 지워졌으면 domain.ErrNotFound를 반환한다.
	Phone(ctx context.Context, id domain.ID, at time.Time) (Phone, error)
	// ForgetPhone은 token으로 등록된 휴대폰을 지운다. 그사이 토큰이 바뀌었으면 그대로 둔다.
	ForgetPhone(ctx context.Context, id domain.ID, token string) error
}

// PushSender는 화면에 표시하지 않는 메시지로 변경 신호를 보낸다. 폐기된 토큰에는 domain.ErrNotFound를 반환한다.
type PushSender interface {
	SyncPushEnabled() bool
	SendSyncPush(ctx context.Context, token string, seq int64) error
}

type pushPayload struct {
	DeviceID domain.ID `json:"deviceId"`
}

// QueuePush는 휴대폰마다 신호 작업을 등록한다. 파드마다 불러도 한 구간의 작업은 휴대폰마다 하나이다.
// 연결 여부는 보낼 때 확인한다. 등록할 때 연결되어 있던 휴대폰이 신호를 받기 전에 끊길 수 있기 때문이다.
func (s *Service) QueuePush(ctx context.Context) error {
	if s.Phones == nil || s.Jobs == nil || s.Sender == nil || !s.Sender.SyncPushEnabled() {
		return nil
	}
	window := s.clock().UnixNano() / int64(pushWindow)
	if s.queuedWindow.Load() == window {
		return nil
	}
	phones, err := s.Phones.PhoneIDs(ctx)
	if err != nil {
		return err
	}
	runAt := time.Unix(0, (window+1)*int64(pushWindow)).UTC().Add(pushSlack)
	for _, id := range phones {
		if _, err := s.Jobs.EnqueueJob(ctx, kit.Job{Type: PushJob, RunAt: runAt, Payload: pushPayload{DeviceID: id},
			DedupKey: PushJob + ":" + id.String() + ":" + strconv.FormatInt(window, 10)}); err != nil {
			return err
		}
	}
	s.queuedWindow.Store(window)
	return nil
}

// RunPush는 PushJob을 처리한다.
func (s *Service) RunPush(ctx context.Context, job domain.OutboxJob) error {
	var payload pushPayload
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		return fmt.Errorf("%w: 작업", domain.ErrValidation)
	}
	if s.Phones == nil || s.Sender == nil {
		return domain.ErrProviderUnavailable
	}
	phone, err := s.Phones.Phone(ctx, payload.DeviceID, s.clock())
	if errors.Is(err, domain.ErrNotFound) || err == nil && phone.Connected {
		return nil
	}
	if err != nil {
		return err
	}
	head, err := s.Repository.Head(ctx)
	if err != nil {
		return err
	}
	err = s.Sender.SendSyncPush(ctx, phone.Token, head.Last)
	if errors.Is(err, domain.ErrNotFound) {
		return s.Phones.ForgetPhone(ctx, payload.DeviceID, phone.Token)
	}
	return err
}

func (s *Service) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now().UTC()
}
