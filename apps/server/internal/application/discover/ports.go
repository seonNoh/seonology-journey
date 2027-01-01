// Package discover는 지금 갈 만한 곳, 다시 갈 곳, 주말 지역, 근처 알림 목록, 다녀온 시·군·구, 날씨를 처리한다.
//
// 점수와 이유는 domain/place가 계산한다. 외부 서비스가 모두 실패해도 저장한 장소로 추천한다.
// 외부에 보내는 좌표는 시·군·구의 중심이다. Google 주변 검색과 이동 시간에만 화면이 줄여 보낸 위치를 쓴다.
package discover

import (
	"context"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const (
	// WeatherJob은 매일 07:00과 18:00에 날씨를 저장한다. 금요일 18:00에는 이번 주말 추천도 다시 계산한다.
	WeatherJob = "discover.weather"
	// WeekendJob은 목요일 18:00에 당일과 1박 추천을 계산하고 알림 1건을 보낸다.
	WeekendJob = "discover.weekend"

	// PushKindWeekend는 주말 추천 알림의 data.kind이다.
	PushKindWeekend = "weekend"
)

// UseCases는 HTTP가 쓰는 추천 기능이다. *Service가 구현한다. userSub는 요청한 사람이다.
type UseCases interface {
	Nearby(ctx context.Context, userSub string, in NearbyInput) (NearbyResult, error)
	// Weekend는 WeekendJob이 저장한 결과를 읽는다. 저장한 결과가 없으면 Areas가 빈 계획을 반환한다.
	Weekend(ctx context.Context, userSub string, nights int) (WeekendPlan, error)
	ListRevisits(ctx context.Context, userSub string, page ports.PageRequest) (ports.Page[Recommendation], error)
	// Dismiss는 장소를 요청한 사람의 추천에서 14일 동안 뺀다. 없는 장소이면 domain.ErrNotFound이다.
	Dismiss(ctx context.Context, userSub string, placeID domain.ID) error
	PlanGeofences(ctx context.Context, userSub string, in GeofenceInput) (GeofencePlan, error)
	VisitedAreas(ctx context.Context, userSub string, country domain.CountryCode) (VisitedAreas, error)
}

// Jobs는 작업 처리기에 등록할 함수를 제공한다. *Service가 구현하며 WeatherJob과 WeekendJob을 담는다.
type Jobs interface {
	JobHandlers() map[string]func(context.Context, domain.OutboxJob) error
}

// 저장소는 PG/discover의 Store가 모두 구현하며 규칙은 places/ports.go와 같다.
// 두 사람이 함께 보는 값만 계산하는 조회와 예약 작업의 조회는 userSub를 받지 않는다.

type CandidateRepo interface {
	// NearbyCandidates는 discover/nearby_candidates.sql이다. on은 제외한 추천의 기한을 비교할 현지 날짜이다.
	NearbyCandidates(ctx context.Context, userSub string, at domain.Point, radiusM int, categories []string, on domain.Date) ([]Candidate, error)
	// RevisitCandidates는 확정한 방문이 있는 장소이다. 숨긴 곳, 추천에서 뺀 곳, 한 사람이라도 「그만」으로 평가한 곳은 뺀다.
	RevisitCandidates(ctx context.Context, userSub string, on domain.Date) ([]Candidate, error)
	// WeekendCandidates는 discover/weekend_candidates.sql에서 이동 시간 조건을 서비스로 옮긴 것이다.
	// area_travel_times가 비어 있어도 지역을 반환하도록 LEFT JOIN한다.
	WeekendCandidates(ctx context.Context, categories []string) ([]AreaCandidate, error)
	// Stars는 분류와 사람마다 지금까지 준 별점이다. place.TasteScore에 넣는다.
	Stars(ctx context.Context) (map[string]map[string][]float64, error)
	// Home은 가구 설정의 집 위치이다. 정하지 않았으면 nil이다. 응답과 로그에 넣지 않는다.
	Home(ctx context.Context) (*domain.Point, error)
	// BudgetLeft는 on이 여행 중이면 그 여행의 남은 예산을 남은 날짜로 나눈 값, 아니면 이번 달의 남은 예산이다. 예산이 없으면 nil이다.
	BudgetLeft(ctx context.Context, userSub string, on domain.Date) (*int64, error)
	Dismiss(ctx context.Context, userSub string, placeID domain.ID, until domain.Date) error
	VisitedAreas(ctx context.Context, userSub string, country domain.CountryCode) (VisitedAreas, error)
	// GeofenceCandidates는 종류마다 가까운 순서로 반환한다. Google과 카카오에서 받은 좌표는 place.CanGeofence로 뺀다.
	GeofenceCandidates(ctx context.Context, userSub string, at domain.Point, on domain.Date, limits map[GeofenceKind]int) ([]GeofenceCandidate, error)
	Members(ctx context.Context) ([]Member, error)
}

// RecommendationRepo는 recommendations를 읽고 쓴다. 같은 종류, 날짜, 사람의 행을 지우고 다시 넣는다.
//
// 주말 추천은 user_sub가 NULL이고, 지역 행과 코스의 장소 행을 rank로 구분한다.
//
//	rank = nights*10000 + 지역 순번*10 + 코스 순번
//
// 지역 순번은 추천이 1부터, 뺀 지역이 51부터이다. 지역 행은 코스 순번이 0이고 place_id가 NULL이며,
// 장소 행은 코스 순번이 1~9이고 area_code와 place_id가 모두 있다.
type RecommendationRepo interface {
	ReplaceNearby(ctx context.Context, userSub string, on domain.Date, items []SavedRecommendation) error
	// SaveWeekend는 같은 토요일에서 Nights가 같은 행만 바꾼다.
	SaveWeekend(ctx context.Context, plan SavedWeekend) error
	// Weekend는 저장한 결과가 없으면 domain.ErrNotFound이다.
	Weekend(ctx context.Context, saturday domain.Date, nights int) (SavedWeekend, error)
}

type WeatherRepo interface {
	// WeatherAreas는 기본 지역과 다가오는 여행지의 시·군·구이다.
	WeatherAreas(ctx context.Context, on domain.Date) ([]AreaPoint, error)
	SaveWeather(ctx context.Context, days []Weather) error
	// Weather는 지역 코드마다 날짜순으로 반환한다. from과 to를 포함한다.
	Weather(ctx context.Context, areaCodes []string, from, to domain.Date) (map[string][]Weather, error)
}

// AreaFinder는 지금 있는 시·군·구를 찾는다. places.PlaceRepo의 일부이다.
type AreaFinder interface {
	AreaAt(ctx context.Context, at domain.Point) (*places.Area, error)
}

// Forecaster는 Open-Meteo이다. outbound/weather가 구현한다.
type Forecaster interface {
	// Daily는 지역을 약 100곳씩 나눠 묻는다. 일부가 실패하면 받은 결과와 오류를 함께 반환한다.
	Daily(ctx context.Context, areas []AreaPoint) ([]Weather, error)
	// Hourly는 결과를 1시간 보관한다.
	Hourly(ctx context.Context, area AreaPoint) ([]HourWeather, error)
}

// SnowObserver는 일본 기상청의 적설 관측이다. outbound/weather가 구현하고 결과를 1시간 보관한다.
type SnowObserver interface {
	// SnowDepth는 가장 가까운 관측소의 적설(cm)이다. 12~4월이 아니거나 관측하지 않으면 nil이다.
	SnowDepth(ctx context.Context, at domain.Point) (*float64, error)
}

// GoogleNearby는 Google 주변 검색이다. outbound/places의 GooglePlacesAdapter가 구현한다.
type GoogleNearby interface {
	SearchNearby(ctx context.Context, query ports.GoogleNearbyQuery) ([]ports.GooglePlace, error)
}

// RouteMatrix는 상위 20곳의 실제 이동 시간이다. outbound/transit의 GoogleRoutesDriveWalkAdapter가 구현한다.
type RouteMatrix interface {
	ComputeRouteMatrix(ctx context.Context, query ports.RouteMatrixQuery) ([]ports.RouteMatrixElement, error)
}

// Pusher는 ports.NotificationPort의 일부이다.
type Pusher interface {
	SendPush(ctx context.Context, userSub string, message ports.PushMessage) error
}
