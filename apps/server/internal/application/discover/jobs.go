package discover

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

var _ Jobs = (*Service)(nil)

func (s *Service) JobHandlers() map[string]func(context.Context, domain.OutboxJob) error {
	return map[string]func(context.Context, domain.OutboxJob) error{WeatherJob: s.runWeather, WeekendJob: s.runWeekend}
}

// slotOf는 예약된 시각이다. 늦게 실행하거나 다시 시도해도 처음 정한 시각으로 판단한다.
func (s *Service) slotOf(job domain.OutboxJob) time.Time {
	var payload struct {
		ScheduledAt time.Time `json:"scheduled_at"`
	}
	if json.Unmarshal(job.Payload, &payload) != nil || payload.ScheduledAt.IsZero() {
		return s.local()
	}
	return payload.ScheduledAt.In(localZone)
}

// saveWeather는 일부 지역만 받았어도 저장하고, 저장한 행이 있는지와 오류를 함께 반환한다.
func (s *Service) saveWeather(ctx context.Context, on domain.Date) (bool, error) {
	if s.Forecast == nil {
		return false, nil
	}
	areas, err := s.Weathers.WeatherAreas(ctx, on)
	if err != nil || len(areas) == 0 {
		return false, err
	}
	days, failed := s.Forecast.Daily(ctx, areas)
	if len(days) == 0 {
		return false, failed
	}
	return true, errors.Join(s.Weathers.SaveWeather(ctx, days), failed)
}

// runWeather는 금요일 18:00이면 새 날씨로 이번 주말 추천도 다시 계산한다. 알림은 보내지 않는다.
func (s *Service) runWeather(ctx context.Context, job domain.OutboxJob) error {
	slot := s.slotOf(job)
	saved, err := s.saveWeather(ctx, dateOf(s.local()))
	if saved && slot.Weekday() == time.Friday && slot.Hour() >= 18 {
		_, failed := s.computeWeekend(ctx, weekendOf(slot))
		err = errors.Join(err, failed)
	}
	return err
}

// runWeekend는 같은 시각의 discover.weather보다 먼저 실행될 수 있으므로 날씨부터 받는다. 받지 못하면 저장된 예보로 계산한다.
func (s *Service) runWeekend(ctx context.Context, job domain.OutboxJob) error {
	if _, err := s.saveWeather(ctx, dateOf(s.local())); err != nil {
		s.Log.WarnContext(ctx, "discover: 주말 추천 전에 날씨를 받지 못함", "error", err)
	}
	plans, err := s.computeWeekend(ctx, weekendOf(s.slotOf(job)))
	if err != nil {
		return err
	}
	return s.notifyWeekend(ctx, plans)
}

// notifyWeekend는 사람마다 알림 1건을 보낸다. 추천한 지역이 없으면 보내지 않는다.
// 한 사람에게 실패했다고 작업을 다시 실행하면 다른 사람이 두 번 받으므로 기록만 남긴다.
func (s *Service) notifyWeekend(ctx context.Context, plans []SavedWeekend) error {
	if s.Push == nil {
		return nil
	}
	for _, plan := range plans {
		if len(plan.Areas) == 0 {
			continue
		}
		members, err := s.Candidates.Members(ctx)
		if err != nil {
			return err
		}
		for _, member := range members {
			if err := s.Push.SendPush(ctx, member.Sub, weekendMessage(member.Locale, plan)); err != nil {
				s.Log.WarnContext(ctx, "discover: 주말 추천 알림을 보내지 못함", "error", err)
			}
		}
		return nil
	}
	return nil
}

// weekendMessage는 잠금 화면에 보이므로 지역 이름을 적지 않는다.
func weekendMessage(locale string, plan SavedWeekend) ports.PushMessage {
	title, body := "이번 주말 나들이", fmt.Sprintf("가 볼 만한 지역 %d곳을 골랐습니다.", len(plan.Areas))
	if locale == "ja" {
		title, body = "今週末のおでかけ", fmt.Sprintf("おすすめの地域を%dか所選びました。", len(plan.Areas))
	}
	return ports.PushMessage{Title: title, Body: body, Data: map[string]string{"kind": PushKindWeekend,
		"saturday": string(plan.Saturday), "nights": fmt.Sprint(plan.Nights)}}
}
