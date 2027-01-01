package main

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	googleplaces "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

func setRequired(t *testing.T) {
	t.Helper()
	t.Setenv("JOURNEY_DATABASE_URL", "postgres://journey@localhost/journey")
	t.Setenv("JOURNEY_ALLOWED_ADMIN_SUBS", "admin-1,admin-2")
}

func TestPlaceConfig(t *testing.T) {
	setRequired(t)
	for _, name := range []string{"JOURNEY_GOOGLE_DAILY_LIMITS", "JOURNEY_HOTPEPPER_API_KEY", "JOURNEY_BOUNDARIES_URL"} {
		t.Setenv(name, "")
	}
	cfg, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.GoogleLimits) != 6 || cfg.HotPepperKey != "" || cfg.BoundariesURL != "https://journey.seonology.com/areas/" {
		t.Fatalf("기본값 %v, %s", cfg.GoogleLimits, cfg.BoundariesURL)
	}
	for api, limit := range cfg.GoogleLimits {
		if limit != 0 {
			t.Errorf("%s의 기본 한도 %d", api, limit)
		}
	}
	t.Setenv("JOURNEY_GOOGLE_DAILY_LIMITS", "autocomplete=300,text=150,nearby=30,details=30,photo=30,matrix=300")
	if cfg, err = loadConfig(); err != nil || cfg.GoogleLimits[googleplaces.GoogleMatrix] != 300 || cfg.GoogleLimits[googleplaces.GoogleNearby] != 30 {
		t.Fatalf("한도 %v, %v", cfg.GoogleLimits, err)
	}
	for name, values := range map[string][]string{
		"JOURNEY_GOOGLE_DAILY_LIMITS": {"text", "text=-1", "text=many", "text=1,text=2", "maps=1"},
		"JOURNEY_BOUNDARIES_URL":      {"/areas/", "https://journey.example/areas", "ftp://journey.example/areas/", "https://journey.example/areas/?v=1"},
	} {
		for _, value := range values {
			t.Run(name+" "+value, func(t *testing.T) {
				t.Setenv(name, value)
				if _, err := loadConfig(); err == nil || !strings.Contains(err.Error(), name) {
					t.Errorf("잘못된 설정으로 시작합니다: %v", err)
				}
			})
		}
	}
}

// 설정하지 않은 서비스는 nil과 같아야 한다. nil 포인터가 든 인터페이스는 단계를 건너뛰지 못하고 멈춘다.
func TestPlaceProvidersWithoutKeys(t *testing.T) {
	empty := config{ProviderEnv: func(string) string { return "" }}
	found := newPlaceProviders(empty, provider.Cache{}, googleAdapters{})
	if found.Search != nil || found.Details != nil || found.Nearby != nil || found.Routes != nil || found.HotPepper != nil || found.Extractor != nil {
		t.Fatalf("키 없이 연결한 서비스 %+v", found)
	}
	if found.Links == nil || found.Forecast == nil || found.Snow == nil {
		t.Fatal("키가 필요 없는 서비스를 연결하지 않았습니다")
	}
	keyed := config{HotPepperKey: "test", ProviderEnv: func(name string) string {
		return map[string]string{"LITELLM_BASE_URL": "https://llm.example", "LITELLM_API_KEY": "test", "LITELLM_MODEL": "test"}[name]
	}}
	if found := newPlaceProviders(keyed, provider.Cache{}, googleAdapters{}); found.HotPepper == nil || found.Extractor == nil {
		t.Fatal("키가 있는데 연결하지 않았습니다")
	}
}

type jobList struct{ jobs []kit.Job }

func (l *jobList) EnqueueJob(_ context.Context, job kit.Job) (bool, error) {
	l.jobs = append(l.jobs, job)
	return true, nil
}

func TestCardLegs(t *testing.T) {
	trip, day, other := domain.ID{1}, domain.ID{2}, domain.ID{3}
	card := func(change func(*domain.PlanCard)) *domain.PlanCard {
		value := domain.PlanCard{ID: domain.ID{9}, TripID: trip, DayID: &day, SortOrder: 1000, Geom: &domain.Point{Lat: 35, Lng: 139}, Title: "before"}
		if change != nil {
			change(&value)
		}
		return &value
	}
	noGeom := func(value *domain.PlanCard) { value.Geom = nil }
	for name, test := range map[string]struct {
		before, after *domain.PlanCard
		want          int
	}{
		"추가":            {nil, card(nil), 1},
		"삭제":            {card(nil), nil, 1},
		"좌표 없는 추가":      {nil, card(noGeom), 0},
		"좌표 없는 삭제":      {card(noGeom), nil, 0},
		"좌표를 찾음":        {card(noGeom), card(nil), 1},
		"좌표를 지움":        {card(nil), card(noGeom), 1},
		"장소를 옮김":        {card(nil), card(func(value *domain.PlanCard) { value.Geom = &domain.Point{Lat: 36, Lng: 139} }), 1},
		"다른 날로 옮김":      {card(nil), card(func(value *domain.PlanCard) { value.DayID = &other }), 1},
		"날짜를 비움":        {card(nil), card(func(value *domain.PlanCard) { value.DayID = nil }), 1},
		"순서를 바꿈":        {card(nil), card(func(value *domain.PlanCard) { value.SortOrder = 2000 }), 1},
		"제목만 바꿈":        {card(nil), card(func(value *domain.PlanCard) { value.Title = "after" }), 0},
		"좌표 없이 순서를 바꿈":  {card(noGeom), card(func(value *domain.PlanCard) { noGeom(value); value.SortOrder = 2000 }), 0},
		"같은 좌표를 다시 저장함": {card(nil), card(nil), 0},
	} {
		t.Run(name, func(t *testing.T) {
			queue := &jobList{}
			if err := (cardsWithLegs{jobs: queue}).EnqueueCardLegs(t.Context(), test.before, test.after); err != nil {
				t.Fatal(err)
			}
			if len(queue.jobs) != test.want {
				t.Fatalf("작업 %d건, 원하는 값 %d건", len(queue.jobs), test.want)
			}
			if test.want == 1 && *queue.jobs[0].TripID != trip {
				t.Fatal("다른 여행의 작업입니다")
			}
		})
	}
}

// pushWorld는 기기 세 대를 가진 사람이다. 첫 기기는 등록이 만료됐고 둘째 기기는 잠시 실패한다.
type pushWorld struct {
	ports.PushDeviceRepository
	ports.PushDelivery
	sent, deleted []domain.ID
}

var errPushDown = errors.New("push is down")

func (w *pushWorld) ListDevices(context.Context, string) ([]domain.ID, error) {
	return []domain.ID{{1}, {2}, {3}}, nil
}

func (w *pushWorld) GetDevice(_ context.Context, _ string, id domain.ID) (ports.PushDevice, error) {
	return ports.PushDevice{ID: id}, nil
}

func (w *pushWorld) DeleteDevice(_ context.Context, _ string, id domain.ID) error {
	w.deleted = append(w.deleted, id)
	return nil
}

func (w *pushWorld) PushDevice(_ context.Context, device ports.PushDevice, _ ports.PushMessage) error {
	switch device.ID {
	case domain.ID{1}:
		return domain.ErrNotFound
	case domain.ID{2}:
		return errPushDown
	}
	w.sent = append(w.sent, device.ID)
	return nil
}

func TestUserPush(t *testing.T) {
	w := &pushWorld{}
	err := userPush{devices: w, sender: w}.SendPush(t.Context(), "admin-1", ports.PushMessage{})
	if !errors.Is(err, errPushDown) || !slices.Equal(w.sent, []domain.ID{{3}}) || !slices.Equal(w.deleted, []domain.ID{{1}}) {
		t.Fatalf("보낸 기기 %v, 지운 기기 %v, 오류 %v", w.sent, w.deleted, err)
	}
}
