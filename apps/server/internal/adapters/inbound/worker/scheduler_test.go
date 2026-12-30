package worker

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

func TestNextRun(t *testing.T) {
	for _, sample := range []struct{ name, cron, zone, after, want string }{
		{"매일", "0 2 * * *", "Asia/Tokyo", "2026-12-30T01:59:59+09:00", "2026-12-30T02:00:00+09:00"},
		{"같은 시각은 다음 날", "0 2 * * *", "Asia/Tokyo", "2026-12-30T02:00:00+09:00", "2026-12-31T02:00:00+09:00"},
		{"UTC 날짜가 다른 시간대", "10 3 * * *", "Asia/Tokyo", "2026-12-30T17:00:00Z", "2026-12-31T03:10:00+09:00"},
		{"해 넘김", "0 21 * * *", "Asia/Tokyo", "2026-12-31T21:00:30+09:00", "2027-01-01T21:00:00+09:00"},
		{"시 목록", "0 7,18 * * *", "Asia/Tokyo", "2026-12-30T07:00:00+09:00", "2026-12-30T18:00:00+09:00"},
		{"시 목록의 다음 날", "0 7,18 * * *", "Asia/Tokyo", "2026-12-30T18:00:00+09:00", "2026-12-31T07:00:00+09:00"},
		{"매월 1일", "0 8 1 * *", "Asia/Tokyo", "2026-12-30T00:00:00+09:00", "2027-01-01T08:00:00+09:00"},
		{"매월 10일", "0 4 10 * *", "Asia/Tokyo", "2027-01-10T04:00:00+09:00", "2027-02-10T04:00:00+09:00"},
		{"일요일", "0 19 * * 0", "Asia/Tokyo", "2026-12-30T12:00:00+09:00", "2027-01-03T19:00:00+09:00"},
		{"일요일을 7로", "0 19 * * 7", "Asia/Tokyo", "2026-12-30T12:00:00+09:00", "2027-01-03T19:00:00+09:00"},
		{"목요일", "0 18 * * 4", "Asia/Tokyo", "2026-12-31T18:00:00+09:00", "2027-01-07T18:00:00+09:00"},
		{"1분마다", "* * * * *", "Asia/Tokyo", "2026-12-31T23:59:59.5+09:00", "2027-01-01T00:00:00+09:00"},
		{"31일이 없는 달은 건너뜀", "0 0 31 * *", "Asia/Tokyo", "2027-01-31T00:00:00+09:00", "2027-03-31T00:00:00+09:00"},
		{"윤일", "0 0 29 2 *", "Asia/Tokyo", "2026-12-30T00:00:00+09:00", "2028-02-29T00:00:00+09:00"},
		{"일과 요일은 둘 중 하나", "0 0 15 * 1", "Asia/Tokyo", "2026-12-30T00:00:00+09:00", "2027-01-04T00:00:00+09:00"},
		{"서머타임으로 없어진 시각은 건너뜀", "30 2 * * *", "America/New_York", "2027-03-13T03:00:00-05:00", "2027-03-15T02:30:00-04:00"},
		{"서머타임이 끝나도 현지 시각 유지", "0 9 * * *", "America/New_York", "2026-10-31T09:00:00-04:00", "2026-11-01T09:00:00-05:00"},
		{"자정이 없는 날", "0 5 * * *", "America/Sao_Paulo", "2018-11-03T05:00:00-03:00", "2018-11-04T05:00:00-02:00"},
	} {
		t.Run(sample.name, func(t *testing.T) {
			after, err := time.Parse(time.RFC3339Nano, sample.after)
			if err != nil {
				t.Fatal(err)
			}
			want, err := time.Parse(time.RFC3339, sample.want)
			if err != nil {
				t.Fatal(err)
			}
			got, err := NextRun(sample.cron, sample.zone, after)
			if err != nil || !got.Equal(want) || got.Location() != time.UTC {
				t.Fatalf("next = %v, %v, want %v", got, err, want.UTC())
			}
		})
	}
}

func TestNextRunRejectsInvalid(t *testing.T) {
	for _, sample := range [][2]string{
		{"", "Asia/Tokyo"}, {"0 2 * *", "Asia/Tokyo"}, {"0 2 * * * *", "Asia/Tokyo"}, {"60 2 * * *", "Asia/Tokyo"},
		{"0 24 * * *", "Asia/Tokyo"}, {"0 0 0 * *", "Asia/Tokyo"}, {"0 0 * 13 *", "Asia/Tokyo"}, {"0 0 * * 8", "Asia/Tokyo"},
		{"*/5 * * * *", "Asia/Tokyo"}, {"0 1-3 * * *", "Asia/Tokyo"}, {"0 1, * * *", "Asia/Tokyo"}, {"-1 1 * * *", "Asia/Tokyo"},
		{"0 0 30 2 *", "Asia/Tokyo"}, {"0 2 * * *", "Asia/Nowhere"},
	} {
		if at, err := NextRun(sample[0], sample[1], time.Now()); err == nil {
			t.Errorf("%q %s = %v", sample[0], sample[1], at)
		}
	}
}

type fakeSchedules struct {
	calls    []string
	at       []time.Duration
	began    time.Time
	jobTypes []string
	alignErr error
}

func (s *fakeSchedules) record(call string) {
	s.calls, s.at = append(s.calls, call), append(s.at, time.Since(s.began))
}

func (s *fakeSchedules) AlignInitialSchedules(context.Context, func(string, string, time.Time) (time.Time, error)) error {
	s.record("align")
	err := s.alignErr
	s.alignErr = nil
	return err
}

func (s *fakeSchedules) EnqueueDueSchedules(_ context.Context, jobTypes []string, next func(string, string, time.Time) (time.Time, error)) ([]string, error) {
	s.record("enqueue")
	s.jobTypes = jobTypes
	_, err := next("0 2 * * *", "Asia/Tokyo", time.Now())
	return nil, err
}

// 정렬에 실패한 채로 등록하면 배포 직후 모든 예약이 한꺼번에 실행되므로 정렬이 먼저 성공해야 한다.
func TestSchedulerAlignsBeforeEnqueue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &fakeSchedules{began: time.Now(), alignErr: errors.New("connection refused")}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() {
			Scheduler{Store: store, JobTypes: []string{"system.cleanup"}, Log: discard()}.Run(ctx)
			close(done)
		}()
		time.Sleep(65 * time.Second)
		cancel()
		<-done
		if want := []string{"align", "align", "enqueue", "enqueue"}; !slices.Equal(store.calls, want) {
			t.Fatalf("calls = %v", store.calls)
		}
		if want := []time.Duration{0, scheduleEvery, scheduleEvery, 2 * scheduleEvery}; !slices.Equal(store.at, want) {
			t.Fatalf("times = %v", store.at)
		}
		if !slices.Equal(store.jobTypes, []string{"system.cleanup"}) {
			t.Fatalf("job types = %v", store.jobTypes)
		}
	})
}
