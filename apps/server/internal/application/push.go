package application

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const contextPushJob = "push.context_alert"

type contextPush struct {
	UserSub  string
	DeviceID domain.ID
	Message  ports.PushMessage
}

func (s *Service) RegisterPushDevice(ctx context.Context, sub string, device ports.PushDevice) (domain.ID, error) {
	if err := s.Push.ValidateDevice(device); err != nil {
		return domain.ID{}, err
	}
	id, err := newID()
	if err != nil {
		return id, err
	}
	device.ID = id
	return s.PushDevices.SaveDevice(ctx, sub, device)
}

func (s *Service) DeletePushDevice(ctx context.Context, sub string, id domain.ID) error {
	return s.PushDevices.DeleteDevice(ctx, sub, id)
}

func (s *Service) QueueContextAlert(ctx context.Context, sub string, trip domain.ID, alert domain.ContextAlert) error {
	var card domain.PlanCard
	var kind, summary string
	switch {
	case alert.Departure != nil:
		card, kind, summary = alert.Departure.Card, "departure", "출발 시간이 가까워졌습니다."
	case alert.NearbyCard != nil:
		card, kind, summary = alert.NearbyCard.Card, "nearby", "예정된 방문 장소에 가까워졌습니다."
	default:
		return nil
	}
	period := strconv.FormatInt(now().Unix()/300, 10)
	if kind == "nearby" {
		date, err := s.localDate(ctx, trip)
		if err != nil {
			return err
		}
		period = date
	}
	devices, err := s.PushDevices.ListDevices(ctx, sub)
	if err != nil {
		return err
	}
	for _, device := range devices {
		key := "push:" + device.String() + ":" + card.ID.String() + ":" + kind + ":" + period
		value := contextPush{UserSub: sub, DeviceID: device, Message: ports.PushMessage{Title: card.Title, Body: summary,
			Data: map[string]string{"type": string(domain.EventContextAlert), "tripId": trip.String(), "cardId": card.ID.String()}}}
		if err := s.enqueue(ctx, &trip, contextPushJob, &key, value); err != nil {
			return err
		}
	}
	return nil
}

// localDate는 여행 시간대의 오늘 날짜이다. 같은 장소의 알림을 하루 한 번만 보낼 때 쓴다.
func (s *Service) localDate(ctx context.Context, tripID domain.ID) (string, error) {
	trip, err := s.Trips.Get(ctx, tripID)
	if err != nil {
		return "", err
	}
	location, err := time.LoadLocation(trip.Timezone)
	if err != nil {
		return "", err
	}
	return now().In(location).Format(time.DateOnly), nil
}

func (s *Service) runContextPush(ctx context.Context, job domain.OutboxJob) error {
	var event contextPush
	if err := json.Unmarshal(job.Payload, &event); err != nil {
		return domain.ErrValidation
	}
	device, err := s.PushDevices.GetDevice(ctx, event.UserSub, event.DeviceID)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	online, err := s.PushDevices.DeviceOnline(ctx, device.ID, now())
	if err != nil || online {
		return err
	}
	err = s.recordProvider(device.Provider, s.Push.PushDevice(ctx, device, event.Message))
	if errors.Is(err, domain.ErrNotFound) {
		err = s.DeletePushDevice(ctx, event.UserSub, device.ID)
		if errors.Is(err, domain.ErrNotFound) {
			return nil
		}
	}
	return err
}
