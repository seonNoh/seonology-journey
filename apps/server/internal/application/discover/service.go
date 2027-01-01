package discover

import (
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// ServiceDeps는 Service의 의존성이다. 저장소는 모두 같은 DB를 가리켜야 한 트랜잭션으로 묶인다.
type ServiceDeps struct {
	Tx              ports.TxManager
	Candidates      CandidateRepo
	Recommendations RecommendationRepo
	Weathers        WeatherRepo
	Areas           AreaFinder
	Places          places.Lookup
	BoundariesURL   string // 경계 파일 폴더의 주소. /로 끝난다

	// 아래는 nil이면 그 단계를 건너뛴다. 이동 시간은 직선거리의 어림값을 쓴다.
	Forecast Forecaster
	Snow     SnowObserver
	Google   GoogleNearby
	Routes   RouteMatrix
	Push     Pusher

	Log *slog.Logger     // nil이면 slog.Default()
	Now func() time.Time // nil이면 time.Now
}

// Service는 UseCases와 Jobs를 구현한다.
type Service struct{ ServiceDeps }

// NewService는 필수 의존성이 빠졌거나 BoundariesURL이 /로 끝나지 않으면 오류를 반환한다.
func NewService(deps ServiceDeps) (*Service, error) {
	required := map[string]any{"Tx": deps.Tx, "Candidates": deps.Candidates, "Recommendations": deps.Recommendations,
		"Weathers": deps.Weathers, "Areas": deps.Areas, "Places": deps.Places}
	for _, name := range slices.Sorted(maps.Keys(required)) {
		if required[name] == nil {
			return nil, fmt.Errorf("discover: %s가 비어 있습니다", name)
		}
	}
	if !strings.HasSuffix(deps.BoundariesURL, "/") {
		return nil, errors.New("discover: BoundariesURL은 /로 끝나야 합니다")
	}
	if deps.Log == nil {
		deps.Log = slog.Default()
	}
	if deps.Now == nil {
		deps.Now = time.Now
	}
	return &Service{deps}, nil
}
