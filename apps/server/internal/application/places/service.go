package places

import (
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// ServiceDeps는 Service의 의존성이다. 저장소는 모두 같은 DB를 가리켜야 한 트랜잭션으로 묶인다.
type ServiceDeps struct {
	Tx           ports.TxManager
	Places       PlaceRepo
	Visits       VisitRepo
	Wishes       WishRepo
	Zones        ZoneRepo
	Recorder     VisitRecorder
	Transactions TransactionReader

	// 아래는 nil이면 그 단계를 건너뛴다.
	Storage   Signer           // 대표 사진의 주소
	Search    ports.PlacesPort // Google 이름 검색. 저장한 장소에서 후보를 찾지 못했을 때만 쓴다
	Google    GoogleDetails
	HotPepper HotPepper
	Links     LinkResolver
	Extractor Extractor

	Log *slog.Logger     // nil이면 slog.Default()
	Now func() time.Time // nil이면 time.Now
}

// Service는 UseCases와 Lookup을 구현한다.
type Service struct{ ServiceDeps }

// NewService는 필수 의존성이 빠졌으면 오류를 반환한다.
func NewService(deps ServiceDeps) (*Service, error) {
	if err := require(map[string]any{"Tx": deps.Tx, "Places": deps.Places, "Visits": deps.Visits, "Wishes": deps.Wishes,
		"Zones": deps.Zones, "Recorder": deps.Recorder, "Transactions": deps.Transactions}); err != nil {
		return nil, err
	}
	deps.Log, deps.Now = defaults(deps.Log, deps.Now)
	return &Service{deps}, nil
}

// RecorderDeps는 Recorder의 의존성이다. 저장소는 모두 같은 DB를 가리켜야 한 트랜잭션으로 묶인다.
type RecorderDeps struct {
	Tx          ports.TxManager
	Jobs        kit.JobQueue
	Places      PlaceRepo
	Visits      VisitRepo
	Zones       ZoneRepo
	Signals     SignalRepo
	Receipts    ReceiptVisitRepo
	Coordinates CoordinateRepo
	Legs        LegRepo
	Ledger      LedgerLinker

	Search ports.PlacesPort // Google 이름 검색. nil이면 저장한 장소에서만 카드의 좌표를 찾는다
	Log    *slog.Logger     // nil이면 slog.Default()
	Now    func() time.Time // nil이면 time.Now
}

// Recorder는 VisitRecorder, BatchUseCases, Jobs를 구현한다.
type Recorder struct{ RecorderDeps }

// NewRecorder는 필수 의존성이 빠졌으면 오류를 반환한다.
func NewRecorder(deps RecorderDeps) (*Recorder, error) {
	if err := require(map[string]any{"Tx": deps.Tx, "Jobs": deps.Jobs, "Places": deps.Places, "Visits": deps.Visits,
		"Zones": deps.Zones, "Signals": deps.Signals, "Receipts": deps.Receipts, "Coordinates": deps.Coordinates,
		"Legs": deps.Legs, "Ledger": deps.Ledger}); err != nil {
		return nil, err
	}
	deps.Log, deps.Now = defaults(deps.Log, deps.Now)
	return &Recorder{deps}, nil
}

func require(fields map[string]any) error {
	for _, name := range slices.Sorted(maps.Keys(fields)) {
		if fields[name] == nil {
			return fmt.Errorf("places: %s가 비어 있습니다", name)
		}
	}
	return nil
}

func defaults(log *slog.Logger, now func() time.Time) (*slog.Logger, func() time.Time) {
	if log == nil {
		log = slog.Default()
	}
	if now == nil {
		now = time.Now
	}
	return log, now
}
