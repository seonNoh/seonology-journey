// Package notices는 가계 알림을 알림함에 저장하고 기기로 보낸다.
//
// 같은 DedupKey의 알림은 한 사람에게 한 번만 저장하므로 작업을 다시 실행해도 횟수가 늘지 않는다.
// 조용한 시간의 알림은 끝나는 시각에, 자동 확정은 10분마다 하나로 묶어 보낸다.
// 푸시 문구에는 금액과 가게 이름을 넣지 않는다. 그 값은 Params로 알림함에만 저장한다.
package notices

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// PushJob은 알림 한 건이나 한 묶음을 기기로 보내는 작업이다.
const PushJob = "push.notify"

const (
	// PushTimeout은 PushJob의 제한 시간이다.
	PushTimeout = 20 * time.Second
	// bundleGrace는 묶는 시간이 끝나는 순간에 저장 중이던 알림을 기다리는 시간이다.
	bundleGrace = 5 * time.Second
	autoBundle  = 10 * time.Minute
)

// Kind는 알림의 종류이다. 푸시의 data.kind와 user_settings.notify의 키도 같은 값을 쓴다.
type Kind string

const (
	KindBudgetThreshold  Kind = "budget_threshold"
	KindBudgetForecast   Kind = "budget_forecast"
	KindRecurringDue     Kind = "recurring_due"
	KindCardStatementDue Kind = "card_statement_due"
	KindWarrantyExpiring Kind = "warranty_expiring"
	KindTripDailySpend   Kind = "trip_daily_spend"
	KindReviewCaptures   Kind = "review_captures"
	KindAutoConfirmed    Kind = "auto_confirmed"
	KindWeeklySummary    Kind = "weekly_summary"
	KindMonthlyReport    Kind = "monthly_report"

	// KindDigest는 종류가 다른 알림을 묶은 푸시의 data.kind이다. 알림함에는 저장하지 않는다.
	KindDigest Kind = "digest"
)

// Notice는 한 사람에게 보낼 알림이다. 볼 수 있는 자료로만 만들고, 두 사람에게 보낼 때는 사람마다 따로 만든다.
type Notice struct {
	UserSub string
	Kind    Kind
	// DedupKey는 그 사람에게 한 번만 보낼 단위이다. 종류를 앞에 붙인다. 예: budget_threshold:2027-01:<분류>:80
	DedupKey string
	// Params는 화면이 문장을 만들 때 쓰는 값이다.
	Params map[string]string
	// Link는 눌렀을 때 열 화면의 경로이다. 예: /ledger/cards
	Link string
}

// LogValue는 Params의 금액과 가게 이름이 로그에 남지 않게 한다.
func (n Notice) LogValue() slog.Value { return slog.StringValue(string(n.Kind)) }

// Saved는 저장된 알림이다.
type Saved struct {
	ID domain.ID
	Notice
	CreatedAt time.Time
}

// Selection은 한 번에 보낼 알림이다. ID가 있으면 그 알림만, 없으면 From부터 Until 전까지 저장한 알림이다.
type Selection struct {
	ID    *domain.ID
	Kind  Kind // 비우면 모든 종류
	From  time.Time
	Until time.Time
	Muted []Kind // 푸시를 끈 종류
}

type Repo interface {
	// Insert는 새로 저장하면 true를, 같은 사람의 같은 DedupKey가 있으면 false를 반환한다.
	Insert(ctx context.Context, notice Saved) (bool, error)
	// Claim은 아직 보내지 않았고 읽지도 않은 알림에 보낸 시각을 적고 오래된 순서로 반환한다. 두 파드가 같은 알림을 받지 않는다.
	Claim(ctx context.Context, userSub string, selection Selection, at time.Time) ([]Saved, error)
	// Release는 보내지 못한 알림의 보낸 시각을 지운다.
	Release(ctx context.Context, userSub string, ids []domain.ID) error
}

type Settings interface {
	Get(ctx context.Context, userSub string) (ports.UserSettings, error)
}

// Devices는 ports.PushDeviceRepository의 일부이다.
type Devices interface {
	ListDevices(ctx context.Context, userSub string) ([]domain.ID, error)
	GetDevice(ctx context.Context, userSub string, id domain.ID) (ports.PushDevice, error)
	DeleteDevice(ctx context.Context, userSub string, id domain.ID) error
}

// Sender는 ports.PushDelivery의 일부이다.
type Sender interface {
	PushDevice(ctx context.Context, device ports.PushDevice, message ports.PushMessage) error
}

type Service struct {
	Tx       ports.TxManager
	Repo     Repo
	Jobs     kit.JobQueue
	Settings Settings
	Devices  Devices
	// Sender가 nil이면 알림함에만 저장한다.
	Sender Sender
	Log    *slog.Logger // nil이면 slog.Default()
	// Now는 시험에서만 바꾼다. nil이면 time.Now이다.
	Now func() time.Time
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) log() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.Default()
}

// pushPayload는 PushJob의 내용이다.
type pushPayload struct {
	UserSub string     `json:"user_sub"`
	ID      *domain.ID `json:"id,omitempty"`
	Kind    Kind       `json:"kind,omitempty"`
	From    time.Time  `json:"from,omitzero"`
	Until   time.Time  `json:"until,omitzero"`
}

// Notify는 알림을 저장하고 보낼 작업을 등록한다. 이미 저장한 알림이면 아무것도 하지 않고 false를 반환한다.
// 바깥에 트랜잭션이 있으면 이어 쓴다. 외부 서비스는 부르지 않는다.
func (s *Service) Notify(ctx context.Context, notice Notice) (bool, error) {
	if notice.UserSub == "" || notice.DedupKey == "" || messages[notice.Kind] == nil {
		return false, fmt.Errorf("%w: 알림", domain.ErrValidation)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return false, err
	}
	saved := Saved{ID: domain.ID(id), Notice: notice, CreatedAt: s.now()}
	added := false
	err = s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if added, err = s.Repo.Insert(ctx, saved); err != nil || !added || s.Sender == nil {
			return err
		}
		settings, err := s.Settings.Get(ctx, notice.UserSub)
		if err != nil || muted(settings, notice.Kind) {
			return err
		}
		_, err = s.Jobs.EnqueueJob(ctx, pushJob(saved, settings))
		return err
	})
	return added && err == nil, err
}

func muted(settings ports.UserSettings, kind Kind) bool {
	on, set := settings.Notify[string(kind)]
	return set && !on
}

// pushJob은 보낼 시각과 묶음을 정한다. 묶음의 키는 모든 파드에서 같아서 한 번만 등록된다.
func pushJob(notice Saved, settings ports.UserSettings) kit.Job {
	owner, at := notice.UserSub, notice.CreatedAt
	job := kit.Job{Type: PushJob, OwnerSub: &owner}
	if from, until, quiet := quietTime(at, settings); quiet {
		job.DedupKey = PushJob + ":" + owner + ":quiet:" + until.UTC().Format(time.RFC3339)
		job.Payload, job.RunAt = pushPayload{UserSub: owner, From: from, Until: until}, until.Add(bundleGrace)
		return job
	}
	if notice.Kind == KindAutoConfirmed {
		from := at.UTC().Truncate(autoBundle)
		until := from.Add(autoBundle)
		job.DedupKey = PushJob + ":" + owner + ":" + string(notice.Kind) + ":" + until.Format(time.RFC3339)
		job.Payload, job.RunAt = pushPayload{UserSub: owner, Kind: notice.Kind, From: from, Until: until}, until.Add(bundleGrace)
		return job
	}
	job.DedupKey = PushJob + ":" + notice.ID.String()
	job.Payload = pushPayload{UserSub: owner, ID: &notice.ID}
	return job
}

var homeLocation = time.FixedZone("Asia/Tokyo", 9*60*60)

// quietTime은 at이 들어 있는 조용한 시간의 시작과 끝이다. 두 사람의 집 시간대로 계산하며 자정을 넘길 수 있다.
func quietTime(at time.Time, settings ports.UserSettings) (from, until time.Time, quiet bool) {
	if settings.QuietFrom == nil || settings.QuietTo == nil {
		return from, until, false
	}
	start, err := time.Parse("15:04", *settings.QuietFrom)
	if err != nil {
		return from, until, false
	}
	end, err := time.Parse("15:04", *settings.QuietTo)
	if err != nil || end.Equal(start) {
		return from, until, false
	}
	at = at.In(homeLocation)
	day := time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, homeLocation)
	clock := func(day, value time.Time) time.Time {
		return day.Add(time.Duration(value.Hour())*time.Hour + time.Duration(value.Minute())*time.Minute)
	}
	from, until = clock(day, start), clock(day, end)
	if until.Before(from) {
		if at.Before(until) {
			from = clock(day.AddDate(0, 0, -1), start)
		} else {
			until = clock(day.AddDate(0, 0, 1), end)
		}
	}
	return from, until, !at.Before(from) && at.Before(until)
}

// JobHandlers는 작업 종류별 처리 함수이다.
func (s *Service) JobHandlers() map[string]func(context.Context, domain.OutboxJob) error {
	return map[string]func(context.Context, domain.OutboxJob) error{PushJob: s.push}
}

// push는 보낸 시각을 먼저 적고 보낸다. 중간에 멈추면 다시 보내지 않으며 그 알림은 알림함에 남아 있다.
// 모든 기기에 보내지 못했을 때만 보낸 시각을 지우고 다시 시도한다.
func (s *Service) push(ctx context.Context, job domain.OutboxJob) error {
	var payload pushPayload
	if err := json.Unmarshal(job.Payload, &payload); err != nil || payload.UserSub == "" {
		return fmt.Errorf("%w: %s 작업", domain.ErrValidation, PushJob)
	}
	settings, err := s.Settings.Get(ctx, payload.UserSub)
	if err != nil || s.Sender == nil {
		return err
	}
	if _, until, quiet := quietTime(s.now(), settings); quiet {
		// 설정이 바뀌었거나 재시도하는 동안 조용한 시간이 되었다.
		_, err := s.Jobs.EnqueueJob(ctx, kit.Job{Type: PushJob, DedupKey: PushJob + ":" + job.ID.String() + ":" + until.UTC().Format(time.RFC3339),
			Payload: payload, OwnerSub: &payload.UserSub, RunAt: until.Add(bundleGrace)})
		return err
	}
	selection := Selection{ID: payload.ID, Kind: payload.Kind, From: payload.From, Until: payload.Until}
	for kind, on := range settings.Notify {
		if !on {
			selection.Muted = append(selection.Muted, Kind(kind))
		}
	}
	notices, err := s.Repo.Claim(ctx, payload.UserSub, selection, s.now())
	if err != nil || len(notices) == 0 {
		return err
	}
	sendErr := s.send(ctx, payload.UserSub, message(settings.Locale, notices))
	if sendErr == nil {
		return nil
	}
	ids := make([]domain.ID, len(notices))
	for i, notice := range notices {
		ids[i] = notice.ID
	}
	release, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return errors.Join(sendErr, s.Repo.Release(release, payload.UserSub, ids))
}

// send는 한 기기라도 받았으면 성공이다. 다시 보내면 이미 받은 기기에 같은 알림이 또 나온다.
func (s *Service) send(ctx context.Context, userSub string, message ports.PushMessage) error {
	ids, err := s.Devices.ListDevices(ctx, userSub)
	if err != nil {
		return err
	}
	delivered := 0
	var failed []error
	for _, id := range ids {
		device, err := s.Devices.GetDevice(ctx, userSub, id)
		if err == nil {
			err = s.Sender.PushDevice(ctx, device, message)
			if errors.Is(err, domain.ErrNotFound) { // 등록이 만료된 기기
				err = s.Devices.DeleteDevice(ctx, userSub, id)
			} else if err == nil {
				delivered++
			}
		}
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			failed = append(failed, err)
		}
	}
	if err := errors.Join(failed...); err != nil && delivered == 0 {
		return err
	}
	if len(failed) > 0 {
		s.log().WarnContext(ctx, "일부 기기에 알림을 보내지 못함", "failed", len(failed), "delivered", delivered)
	}
	return nil
}
