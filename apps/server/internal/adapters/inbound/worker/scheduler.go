package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"
)

const scheduleEvery = 30 * time.Second

// ScheduleStore는 schedules 표를 읽고 때가 된 예약의 작업을 등록한다. next는 after보다 뒤의 첫 실행 시각을 계산한다.
type ScheduleStore interface {
	// AlignInitialSchedules는 한 번도 실행하지 않았는데 이미 때가 된 예약을 다음 시각으로 옮긴다.
	// 초기 자료의 시각이 모두 적용 시각이므로, 옮기지 않으면 배포 직후 모든 예약이 한꺼번에 실행된다.
	AlignInitialSchedules(ctx context.Context, next func(cron, timezone string, after time.Time) (time.Time, error)) error
	// EnqueueDueSchedules는 때가 된 예약의 작업을 한 번만 등록하고 다음 시각을 저장한다.
	// jobTypes에 없는 예약은 작업을 만들지 않고 시각만 옮긴다. 반환값은 작업을 등록한 예약의 이름이다.
	EnqueueDueSchedules(ctx context.Context, jobTypes []string, next func(cron, timezone string, after time.Time) (time.Time, error)) ([]string, error)
}

// Scheduler는 30초마다 때가 된 예약을 작업으로 등록한다. 파드마다 실행해도 예약마다 한 번만 등록된다.
type Scheduler struct {
	Store ScheduleStore
	// JobTypes는 처리 함수가 있는 작업 종류이다. 예약의 이름이 작업 종류이다.
	JobTypes []string
	Log      *slog.Logger
}

func (s Scheduler) Run(ctx context.Context) {
	ticker := time.NewTicker(scheduleEvery)
	defer ticker.Stop()
	aligned := false
	for ctx.Err() == nil {
		if !aligned {
			err := s.Store.AlignInitialSchedules(ctx, NextRun)
			aligned = err == nil
			s.report(ctx, "schedule alignment failed", err)
		}
		if aligned {
			names, err := s.Store.EnqueueDueSchedules(ctx, s.JobTypes, NextRun)
			for _, name := range names {
				s.Log.Info("scheduled job enqueued", "job_type", name)
			}
			s.report(ctx, "schedule enqueue failed", err)
		}
		select {
		case <-ctx.Done():
		case <-ticker.C:
		}
	}
}

func (s Scheduler) report(ctx context.Context, message string, err error) {
	if err != nil && ctx.Err() == nil {
		s.Log.Error(message, "error", err)
	}
}

// NextRun은 after보다 뒤에 오는 첫 실행 시각이다. cron은 「분 시 일 월 요일」이고 *, 숫자, 쉼표 목록만 쓴다.
//
// 일과 요일을 모두 정하면 cron의 관례대로 둘 중 하나만 맞아도 실행한다. 요일의 0과 7은 일요일이다.
// 서머타임으로 없어진 시각은 건너뛰고, 두 번 오는 시각은 두 번 실행한다. 일본 시간에는 서머타임이 없다.
func NextRun(cron, timezone string, after time.Time) (time.Time, error) {
	schedule, err := parseCron(cron)
	if err != nil {
		return time.Time{}, err
	}
	zone, err := time.LoadLocation(timezone)
	if err != nil {
		return time.Time{}, fmt.Errorf("예약 시간대 %q: %w", timezone, err)
	}
	at := after.In(zone).Truncate(time.Minute).Add(time.Minute)
	for limit := at.AddDate(5, 0, 0); at.Before(limit); {
		switch {
		case !schedule.day(at):
			day := time.Date(at.Year(), at.Month(), at.Day()+1, 0, 0, 0, 0, zone)
			if !day.After(at) { // 자정이 없는 날에는 time.Date가 전날 시각을 준다.
				day = at.Add(time.Hour)
			}
			at = day
		case !schedule.hours.has(at.Hour()):
			at = at.Add(time.Duration(60-at.Minute()) * time.Minute)
		case !schedule.minutes.has(at.Minute()):
			at = at.Add(time.Minute)
		default:
			return at.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("예약 시각이 오지 않는 cron: %q", cron)
}

type cronField uint64

func (f cronField) has(value int) bool { return f&(1<<value) != 0 }

type cronSchedule struct {
	minutes, hours, days, months, weekdays cronField
	anyDay, anyWeekday                     bool
}

func (s cronSchedule) day(at time.Time) bool {
	if !s.months.has(int(at.Month())) {
		return false
	}
	day, weekday := s.days.has(at.Day()), s.weekdays.has(int(at.Weekday()))
	if s.anyDay || s.anyWeekday {
		return day && weekday
	}
	return day || weekday
}

func parseCron(cron string) (cronSchedule, error) {
	fields := strings.Fields(cron)
	if len(fields) != 5 {
		return cronSchedule{}, fmt.Errorf("cron은 다섯 칸이어야 합니다: %q", cron)
	}
	var s cronSchedule
	var errs [5]error
	s.minutes, errs[0] = parseCronField(fields[0], 0, 59)
	s.hours, errs[1] = parseCronField(fields[1], 0, 23)
	s.days, errs[2] = parseCronField(fields[2], 1, 31)
	s.months, errs[3] = parseCronField(fields[3], 1, 12)
	s.weekdays, errs[4] = parseCronField(fields[4], 0, 7)
	if s.weekdays.has(7) {
		s.weekdays |= 1
	}
	s.anyDay, s.anyWeekday = fields[2] == "*", fields[4] == "*"
	return s, errors.Join(errs[:]...)
}

func parseCronField(field string, low, high int) (cronField, error) {
	var bits cronField
	if field == "*" {
		for value := low; value <= high; value++ {
			bits |= 1 << value
		}
		return bits, nil
	}
	for part := range strings.SplitSeq(field, ",") {
		value, err := strconv.Atoi(part)
		if err != nil || value < low || value > high {
			return 0, fmt.Errorf("cron 값 %q는 %d부터 %d까지의 숫자여야 합니다", part, low, high)
		}
		bits |= 1 << value
	}
	return bits, nil
}
