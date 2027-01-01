package discover

import (
	"log/slog"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/place"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// 이름이 JPY로 끝나는 값은 엔 정수이고, 분류는 domain/place의 상수와 같은 문자열이다.

type Mode string

const (
	ModeWalk    Mode = "walk"
	ModeCar     Mode = "car"
	ModeTransit Mode = "transit"
)

// NearbyInput의 At은 화면이 소수점 셋째 자리로 줄여 보낸 위치이다. 저장하거나 외부 날씨 서비스에 보내지 않는다.
type NearbyInput struct {
	At         domain.Point
	Mode       Mode
	MaxMinutes *int
	Categories []string
	Mood       *place.Mood
	Limit      *int
}

// NearbyResult의 Google은 받은 순서 그대로이고 저장하지 않는다. 한도를 넘거나 호출에 실패하면 비어 있다.
type NearbyResult struct {
	Revisit []Recommendation
	Wished  []Recommendation
	New     []Recommendation
	Google  []ports.GooglePlace
	Weather *Weather
}

// Recommendation은 장소 추천 하나이다. OpenUntil은 현지 시각 HH:MM이다.
type Recommendation struct {
	ID        domain.ID
	Place     places.SavedPlace
	Score     float64
	Reasons   []place.Reason
	Minutes   *int
	OpenUntil *string
}

// Weather는 시·군·구의 하루 예보이다.
type Weather struct {
	AreaCode string
	On       domain.Date
	Code     *int // WMO 날씨 코드
	TempMax  *float64
	TempMin  *float64
	RainMM   *float64
	RainProb *int // 0~100
	SnowCM   *float64
}

// HourWeather는 한 시간의 예보이다.
type HourWeather struct {
	At       time.Time
	Temp     *float64
	RainProb *int // 0~100
}

// AreaPoint는 시·군·구와 그 중심이다. 외부 날씨 서비스에는 이 좌표만 보낸다.
type AreaPoint struct {
	Code   string
	Center domain.Point
}

type AreaRecommendation struct {
	ID            domain.ID
	AreaCode      string
	AreaName      places.Name
	Minutes       int
	Visited       bool
	LastVisitedOn *domain.Date
	Weather       []Weather
	Reasons       []place.Reason
	Places        []places.SavedPlace // 반나절 코스. 들르는 순서이다
	EstimatedJPY  *int64
	Score         float64
}

// ExcludedArea는 점수와 관계없이 뺀 지역이다.
type ExcludedArea struct {
	AreaCode string
	Name     string
	NameKo   *string
	Reason   place.ReasonCode // place.ReasonSnowExcluded
	SnowCM   *float64
}

// WeekendPlan은 discover.weekend가 저장한 결과이다. 집 위치를 몰라 이동 시간을 계산할 수 없으면 Areas가 비어 있다.
type WeekendPlan struct {
	Saturday     domain.Date
	Nights       int // 0 당일, 1 1박
	MinutesLimit int // 편도 시간 한도
	Areas        []AreaRecommendation
	Excluded     []ExcludedArea
	ComputedAt   time.Time
}

// Candidate는 nearby_candidates.sql의 한 행에 좌표와 사람별 값을 더한 것이다.
type Candidate struct {
	PlaceID           domain.ID
	Category          string
	Indoor            *bool
	OpeningHours      *string
	AreaCode          *string
	SpendPerPersonJPY *int64
	Geom              domain.Point
	DistanceM         int
	Wished            bool
	WishedBy          *string // 찜한 사람의 표시 이름
	LikedCount        int
	Visits            int
	LastOn            *domain.Date
	Stars             *float64 // 사람마다 가장 최근 별점의 평균
	Again             *int     // 사람마다 가장 최근 재방문 의사의 최솟값
	BothAgain         bool
	NewArea           bool // 확정한 방문이 없는 시·군·구
}

// AreaCandidate는 weekend_candidates.sql의 한 행에 중심을 더한 것이다.
// Minutes는 area_travel_times에 없으면 nil이며, 서비스가 집과 중심의 거리로 place.DriveFallback을 쓴다.
type AreaCandidate struct {
	AreaPoint
	Name      string
	NameKo    *string
	Subregion *string
	Minutes   *int // 겨울 배율을 곱하기 전의 값
	LastOn    *domain.Date
	Stamped   *bool // 도로 휴게소가 없으면 nil, 들르지 않은 곳이 있으면 거짓
	Places    []AreaPlace
}

type AreaPlace struct {
	PlaceID           domain.ID
	Category          string
	Geom              domain.Point
	SpendPerPersonJPY *int64
	LikedCount        int
	History           place.History
}

// SavedRecommendation은 recommendations에 저장할 장소 추천이다.
type SavedRecommendation struct {
	ID      domain.ID
	PlaceID domain.ID
	Score   float64
	Reasons []place.Reason
}

// SavedWeekend는 recommendations에 저장하거나 읽은 주말 추천이다. 이름, 날씨, 장소의 내용은 읽을 때 붙인다.
type SavedWeekend struct {
	Saturday   domain.Date
	Nights     int
	Areas      []SavedArea
	Excluded   []SavedArea
	ComputedAt time.Time
}

type SavedArea struct {
	ID       domain.ID
	AreaCode string
	Score    float64
	Reasons  []place.Reason
	PlaceIDs []domain.ID // 코스 순서
}

type GeofenceKind string

const (
	GeofenceToday       GeofenceKind = "today"
	GeofenceWish        GeofenceKind = "wish"
	GeofenceRevisit     GeofenceKind = "revisit"
	GeofenceRoadStation GeofenceKind = "road_station"
)

type Transition string

const (
	TransitionEnter Transition = "enter"
	TransitionDwell Transition = "dwell"
)

type GeofenceInput struct {
	At    domain.Point
	Limit *int
}

// GeofenceCandidate는 구역으로 만들 수 있는 카드나 장소이다. RefID는 일정이면 카드, 나머지는 장소의 번호이다.
type GeofenceCandidate struct {
	Kind      GeofenceKind
	RefID     domain.ID
	Name      string
	Category  string
	Geom      domain.Point
	DistanceM int
}

// GeofenceItem의 ID는 「종류:번호:전환」이다.
type GeofenceItem struct {
	ID           string
	Kind         GeofenceKind
	RefID        domain.ID
	Name         string
	Geom         domain.Point
	RadiusM      int
	Transition   Transition
	DwellMinutes *int
}

type GeofencePlan struct {
	Items          []GeofenceItem
	RefreshRadiusM int // 이만큼 벗어나면 목록을 다시 받는다
	ExpiresAt      time.Time
}

type VisitedArea struct {
	Code       string
	Name       places.Name
	Prefecture string
	VisitCount int
	FirstOn    domain.Date
	LastOn     domain.Date
	SpentJPY   int64 // 조회하는 사람이 볼 수 있는 거래만
}

// VisitedAreas의 Total에는 소속이 정해지지 않은 지역을 넣지 않는다.
type VisitedAreas struct {
	Country       domain.CountryCode
	Total         int
	Areas         []VisitedArea
	BoundariesURL string // 서비스가 ServiceDeps.BoundariesURL로 채운다
}

// Member는 알림을 받을 사람이다. Locale은 ko나 ja이다.
type Member struct {
	Sub    string
	Locale string
}

var masked = slog.StringValue("***")

// LogValue는 위치, 방문, 금액이 로그에 남지 않도록 가린 값을 반환한다. 로그에는 ID와 결과만 따로 남긴다.
func (NearbyInput) LogValue() slog.Value        { return masked }
func (NearbyResult) LogValue() slog.Value       { return masked }
func (Recommendation) LogValue() slog.Value     { return masked }
func (AreaRecommendation) LogValue() slog.Value { return masked }
func (WeekendPlan) LogValue() slog.Value        { return masked }
func (Candidate) LogValue() slog.Value          { return masked }
func (AreaCandidate) LogValue() slog.Value      { return masked }
func (AreaPlace) LogValue() slog.Value          { return masked }
func (GeofenceInput) LogValue() slog.Value      { return masked }
func (GeofenceCandidate) LogValue() slog.Value  { return masked }
func (GeofenceItem) LogValue() slog.Value       { return masked }
func (GeofencePlan) LogValue() slog.Value       { return masked }
func (VisitedArea) LogValue() slog.Value        { return masked }
func (VisitedAreas) LogValue() slog.Value       { return masked }
