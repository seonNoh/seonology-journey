package notices

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type row struct {
	Saved
	sent, read bool
}

// fake는 저장소, 작업 대기열, 설정, 기기, 발송을 메모리로 흉내 낸다.
type fake struct {
	rows     []*row
	jobs     []kit.Job
	settings ports.UserSettings
	devices  []domain.ID
	fail     map[domain.ID]error
	sent     []ports.PushMessage
}

func (*fake) WithinTx(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }

func (f *fake) Insert(_ context.Context, notice Saved) (bool, error) {
	for _, row := range f.rows {
		if row.UserSub == notice.UserSub && row.DedupKey == notice.DedupKey {
			return false, nil
		}
	}
	f.rows = append(f.rows, &row{Saved: notice})
	return true, nil
}

func (f *fake) Claim(_ context.Context, userSub string, selection Selection, _ time.Time) ([]Saved, error) {
	var items []Saved
	for _, row := range f.rows {
		in := selection.ID != nil && row.ID == *selection.ID || selection.ID == nil && !row.CreatedAt.Before(selection.From) &&
			row.CreatedAt.Before(selection.Until) && (selection.Kind == "" || selection.Kind == row.Kind)
		if in && row.UserSub == userSub && !row.sent && !row.read && !slices.Contains(selection.Muted, row.Kind) {
			row.sent = true
			items = append(items, row.Saved)
		}
	}
	return items, nil
}

func (f *fake) Release(_ context.Context, _ string, ids []domain.ID) error {
	for _, row := range f.rows {
		if slices.Contains(ids, row.ID) {
			row.sent = false
		}
	}
	return nil
}

func (f *fake) EnqueueJob(_ context.Context, job kit.Job) (bool, error) {
	for _, old := range f.jobs {
		if old.DedupKey == job.DedupKey {
			return false, nil
		}
	}
	f.jobs = append(f.jobs, job)
	return true, nil
}

func (f *fake) Get(context.Context, string) (ports.UserSettings, error) { return f.settings, nil }

func (f *fake) ListDevices(context.Context, string) ([]domain.ID, error) { return f.devices, nil }

func (f *fake) GetDevice(_ context.Context, _ string, id domain.ID) (ports.PushDevice, error) {
	return ports.PushDevice{ID: id}, nil
}

func (f *fake) DeleteDevice(_ context.Context, _ string, id domain.ID) error {
	f.devices = slices.DeleteFunc(slices.Clone(f.devices), func(other domain.ID) bool { return other == id })
	return nil
}

func (f *fake) PushDevice(_ context.Context, device ports.PushDevice, message ports.PushMessage) error {
	if err := f.fail[device.ID]; err != nil {
		return err
	}
	f.sent = append(f.sent, message)
	return nil
}

func newFake(devices int) *fake {
	f := &fake{fail: map[domain.ID]error{}}
	for range devices {
		f.devices = append(f.devices, domain.ID(uuid.New()))
	}
	return f
}

func (f *fake) service(now *time.Time) *Service {
	return &Service{Tx: f, Repo: f, Jobs: f, Settings: f, Devices: f, Sender: f, Log: slog.New(slog.DiscardHandler), Now: func() time.Time { return *now }}
}

// run은 now까지 실행할 수 있는 작업을 실행하고 실패한 작업은 남긴다.
func (f *fake) run(t *testing.T, s *Service, now time.Time) error {
	t.Helper()
	jobs := f.jobs
	f.jobs = nil
	var failed error
	for _, job := range jobs {
		if job.RunAt.After(now) {
			f.jobs = append(f.jobs, job)
			continue
		}
		raw, err := json.Marshal(job.Payload)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.JobHandlers()[PushJob](context.Background(), domain.OutboxJob{ID: domain.ID(uuid.New()), JobType: job.Type, Payload: raw}); err != nil {
			f.jobs, failed = append(f.jobs, job), err
		}
	}
	return failed
}

func tokyo(t *testing.T, value string) time.Time {
	t.Helper()
	at, err := time.ParseInLocation("2006-01-02 15:04", value, homeLocation)
	if err != nil {
		t.Fatal(err)
	}
	return at
}

func quietSettings(from, to string) ports.UserSettings {
	return ports.UserSettings{UserPreferences: ports.UserPreferences{Locale: "ko", QuietFrom: &from, QuietTo: &to}}
}

func notice(kind Kind, key string) Notice {
	return Notice{UserSub: "one", Kind: kind, DedupKey: string(kind) + ":" + key, Link: "/ledger", Params: map[string]string{"amount": "123456", "merchant": "시험 상점"}}
}

func mustNotify(t *testing.T, s *Service, in Notice, want bool) {
	t.Helper()
	if added, err := s.Notify(context.Background(), in); err != nil || added != want {
		t.Fatalf("%s: %v, %v", in.DedupKey, added, err)
	}
}

func TestQuietTime(t *testing.T) {
	for name, c := range map[string]struct{ from, to, at, start, end string }{
		"밤, 자정 전": {"22:00", "07:30", "2027-01-02 23:10", "2027-01-02 22:00", "2027-01-03 07:30"},
		"밤, 자정 뒤": {"22:00", "07:30", "2027-01-03 03:00", "2027-01-02 22:00", "2027-01-03 07:30"},
		"시작하는 순간": {"22:00", "07:30", "2027-01-02 22:00", "2027-01-02 22:00", "2027-01-03 07:30"},
		"끝나는 순간":  {"22:00", "07:30", "2027-01-03 07:30", "", ""},
		"낮":       {"22:00", "07:30", "2027-01-02 12:00", "", ""},
		"하루 안":    {"13:00", "15:00", "2027-01-02 14:59", "2027-01-02 13:00", "2027-01-02 15:00"},
		"하루 안의 밖": {"13:00", "15:00", "2027-01-02 15:00", "", ""},
		"같은 시각":   {"08:00", "08:00", "2027-01-02 08:00", "", ""},
		"잘못된 시각":  {"25:00", "08:00", "2027-01-02 07:00", "", ""},
		"자정에 끝":   {"22:00", "00:00", "2027-01-02 23:00", "2027-01-02 22:00", "2027-01-03 00:00"},
	} {
		t.Run(name, func(t *testing.T) {
			// 서버의 시간대와 관계없이 집 시간대로 계산한다.
			from, until, quiet := quietTime(tokyo(t, c.at).UTC(), quietSettings(c.from, c.to))
			if quiet != (c.start != "") {
				t.Fatalf("조용한 시간 %v", quiet)
			}
			if quiet && (!from.Equal(tokyo(t, c.start)) || !until.Equal(tokyo(t, c.end))) {
				t.Errorf("%s부터 %s까지", from, until)
			}
		})
	}
	if _, _, quiet := quietTime(time.Now(), ports.UserSettings{}); quiet {
		t.Error("설정이 없는데 조용한 시간이다")
	}
}

func TestNotifyOnce(t *testing.T) {
	now := tokyo(t, "2027-01-02 12:00")
	f := newFake(2)
	s := f.service(&now)
	mustNotify(t, s, notice(KindBudgetThreshold, "a"), true)
	mustNotify(t, s, notice(KindBudgetThreshold, "a"), false)
	other := notice(KindBudgetThreshold, "a")
	other.UserSub = "two"
	mustNotify(t, s, other, true)
	if len(f.rows) != 2 || len(f.jobs) != 2 {
		t.Fatalf("알림 %d건, 작업 %d건", len(f.rows), len(f.jobs))
	}
	f.jobs = append(f.jobs, f.jobs[0]) // 같은 작업을 다시 실행해도 한 번만 보낸다.
	if err := f.run(t, s, now); err != nil || len(f.sent) != 4 {
		t.Fatalf("푸시 %d건, %v", len(f.sent), err)
	}
	for _, bad := range []Notice{{}, {UserSub: "one", Kind: "unknown", DedupKey: "a"}, {UserSub: "one", Kind: KindDigest, DedupKey: "a"}, {UserSub: "one", Kind: KindBudgetForecast}} {
		if _, err := s.Notify(context.Background(), bad); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
}

func TestQuietBundle(t *testing.T) {
	now := tokyo(t, "2027-01-02 23:00")
	f := newFake(1)
	f.settings = quietSettings("22:00", "07:00")
	s := f.service(&now)
	mustNotify(t, s, notice(KindRecurringDue, "a"), true)
	now = tokyo(t, "2027-01-03 06:59")
	mustNotify(t, s, notice(KindCardStatementDue, "b"), true)
	if len(f.jobs) != 1 || !f.jobs[0].RunAt.Equal(tokyo(t, "2027-01-03 07:00").Add(bundleGrace)) {
		t.Fatalf("작업 %+v", f.jobs)
	}
	if err := f.run(t, s, now); err != nil || len(f.sent) != 0 {
		t.Fatalf("조용한 시간에 %d건을 보냈다: %v", len(f.sent), err)
	}
	now = f.jobs[0].RunAt
	if err := f.run(t, s, now); err != nil || len(f.sent) != 1 {
		t.Fatalf("푸시 %d건, %v", len(f.sent), err)
	}
	if data := f.sent[0].Data; data["kind"] != string(KindDigest) || data["count"] != "2" || data["link"] != "/ledger" {
		t.Errorf("데이터 %v", data)
	}
}

func TestAutoConfirmedBundle(t *testing.T) {
	now := tokyo(t, "2027-01-02 12:01")
	f := newFake(1)
	s := f.service(&now)
	mustNotify(t, s, notice(KindAutoConfirmed, "a"), true)
	now = tokyo(t, "2027-01-02 12:09")
	mustNotify(t, s, notice(KindAutoConfirmed, "b"), true)
	mustNotify(t, s, notice(KindWeeklySummary, "c"), true) // 다른 종류는 묶음에 넣지 않는다.
	now = tokyo(t, "2027-01-02 12:10")
	mustNotify(t, s, notice(KindAutoConfirmed, "d"), true)
	if len(f.jobs) != 3 {
		t.Fatalf("작업 %d건", len(f.jobs))
	}
	now = now.Add(bundleGrace)
	if err := f.run(t, s, now); err != nil || len(f.sent) != 2 || len(f.jobs) != 1 {
		t.Fatalf("푸시 %d건, 남은 작업 %d건, %v", len(f.sent), len(f.jobs), err)
	}
	counts := []string{f.sent[0].Data["count"], f.sent[1].Data["count"]}
	slices.Sort(counts)
	if !slices.Equal(counts, []string{"", "2"}) {
		t.Errorf("묶은 수 %v", counts)
	}
}

func TestPushSkips(t *testing.T) {
	now := tokyo(t, "2027-01-02 12:00")
	t.Run("끈 종류", func(t *testing.T) {
		f := newFake(1)
		f.settings.Notify = map[string]bool{string(KindWeeklySummary): false}
		s := f.service(&now)
		mustNotify(t, s, notice(KindWeeklySummary, "a"), true)
		if len(f.rows) != 1 || len(f.jobs) != 0 {
			t.Errorf("알림 %d건, 작업 %d건", len(f.rows), len(f.jobs))
		}
	})
	t.Run("저장한 뒤에 끈 종류와 읽은 알림", func(t *testing.T) {
		f := newFake(1)
		s := f.service(&now)
		mustNotify(t, s, notice(KindWeeklySummary, "a"), true)
		mustNotify(t, s, notice(KindMonthlyReport, "b"), true)
		f.settings.Notify = map[string]bool{string(KindWeeklySummary): false}
		f.rows[1].read = true
		if err := f.run(t, s, now); err != nil || len(f.sent) != 0 {
			t.Errorf("푸시 %d건, %v", len(f.sent), err)
		}
	})
	t.Run("발송 설정 없음", func(t *testing.T) {
		f := newFake(1)
		s := f.service(&now)
		s.Sender = nil
		mustNotify(t, s, notice(KindWeeklySummary, "a"), true)
		if len(f.rows) != 1 || len(f.jobs) != 0 {
			t.Errorf("알림 %d건, 작업 %d건", len(f.rows), len(f.jobs))
		}
	})
	t.Run("실행할 때 조용한 시간", func(t *testing.T) {
		now := now
		f := newFake(1)
		s := f.service(&now)
		mustNotify(t, s, notice(KindWeeklySummary, "a"), true)
		f.settings = quietSettings("11:00", "13:00")
		if err := f.run(t, s, now); err != nil || len(f.sent) != 0 || len(f.jobs) != 1 {
			t.Fatalf("푸시 %d건, 작업 %d건, %v", len(f.sent), len(f.jobs), err)
		}
		now = f.jobs[0].RunAt
		if err := f.run(t, s, now); err != nil || len(f.sent) != 1 {
			t.Errorf("푸시 %d건, %v", len(f.sent), err)
		}
	})
}

func TestPushFailure(t *testing.T) {
	now := tokyo(t, "2027-01-02 12:00")
	down := errors.New("연결 실패")
	f := newFake(2)
	s := f.service(&now)
	f.fail[f.devices[0]], f.fail[f.devices[1]] = down, down
	mustNotify(t, s, notice(KindRecurringDue, "a"), true)
	if err := f.run(t, s, now); !errors.Is(err, down) || f.rows[0].sent {
		t.Fatalf("모두 실패: %v, 보냄 %v", err, f.rows[0].sent)
	}
	// 한 기기라도 받으면 다시 보내지 않는다.
	delete(f.fail, f.devices[1])
	if err := f.run(t, s, now); err != nil || len(f.sent) != 1 || !f.rows[0].sent || len(f.jobs) != 0 {
		t.Fatalf("일부 실패: 푸시 %d건, %v", len(f.sent), err)
	}
	// 등록이 만료된 기기는 지운다.
	f.fail[f.devices[0]] = domain.ErrNotFound
	mustNotify(t, s, notice(KindRecurringDue, "b"), true)
	if err := f.run(t, s, now); err != nil || len(f.devices) != 1 || len(f.sent) != 2 {
		t.Errorf("만료: 기기 %d대, 푸시 %d건, %v", len(f.devices), len(f.sent), err)
	}
}

// 잠금 화면에 금액과 가게가 나오면 안 된다.
func TestMessages(t *testing.T) {
	kinds := []Kind{KindBudgetThreshold, KindBudgetForecast, KindRecurringDue, KindCardStatementDue, KindWarrantyExpiring,
		KindTripDailySpend, KindReviewCaptures, KindAutoConfirmed, KindWeeklySummary, KindMonthlyReport}
	if len(messages) != len(kinds) {
		t.Errorf("문구 %d종", len(messages))
	}
	for _, kind := range kinds {
		for _, locale := range []string{"ko", "ja"} {
			saved := Saved{ID: domain.ID(uuid.New()), Notice: notice(kind, "a")}
			for _, notices := range [][]Saved{{saved}, {saved, saved}} {
				got := message(locale, notices)
				if got.Title == "" || got.Body == "" || got.Data["kind"] != string(kind) || got.Data["link"] != "/ledger" {
					t.Errorf("%s %s: %+v", kind, locale, got)
				}
				raw, err := json.Marshal(got)
				if err != nil || strings.Contains(string(raw), "123456") || strings.Contains(string(raw), "시험 상점") {
					t.Errorf("%s %s: 금액이나 가게가 들어 있다", kind, locale)
				}
			}
			if message(locale, []Saved{saved}).Data["notification_id"] != saved.ID.String() {
				t.Errorf("%s: 알림의 ID가 없다", kind)
			}
		}
	}
	if message("", []Saved{{Notice: notice(KindWeeklySummary, "a")}}).Title != messages[KindWeeklySummary]["ko"].title {
		t.Error("언어가 없을 때 한국어가 아니다")
	}
}
