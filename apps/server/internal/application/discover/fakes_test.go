package discover

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/place"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const me, partner = "sub-a", "sub-b"

var (
	errDown = errors.New("down")
	sapporo = domain.Point{Lat: 43.062, Lng: 141.354}
)

func ptr[T any](value T) *T { return &value }

func placeID(n byte) domain.ID {
	id := domain.ID{0x01, 0x94, 0x1f, 0x29, 0x7c, 0x00, 0x70, 0x00, 0x80}
	id[15] = n
	return id
}

// world는 저장소와 외부 서비스를 모두 흉내 낸다.
type world struct {
	mu         sync.Mutex
	inTx       bool
	candidates []Candidate
	areas      []AreaCandidate
	stars      map[string]map[string][]float64
	home       *domain.Point
	homeArea   string
	budget     *int64
	weather    map[string][]Weather
	hours      map[string][]HourWeather
	members    []Member
	fences     []GeofenceCandidate
	hidden     map[domain.ID]bool

	nearbyQuery struct {
		radius     int
		categories []string
	}
	dismissedUntil domain.Date
	nearbySaved    []SavedRecommendation
	weekends       map[int]SavedWeekend
	weatherSaved   []Weather
	pushed         map[string]ports.PushMessage

	down        bool // 외부 서비스가 모두 실패
	pushDown    bool
	sent        []domain.Point // 예보를 물을 때 보낸 좌표
	google      []ports.GooglePlace
	googleQuery ports.GoogleNearbyQuery
	matrix      func(ports.RouteMatrixQuery) []ports.RouteMatrixElement
	snow        *float64
}

func (w *world) WithinTx(ctx context.Context, run func(context.Context) error) error {
	w.inTx = true
	defer func() { w.inTx = false }()
	return run(ctx)
}
func (w *world) NearbyCandidates(_ context.Context, _ string, _ domain.Point, radius int, categories []string, _ domain.Date) ([]Candidate, error) {
	w.nearbyQuery.radius, w.nearbyQuery.categories = radius, categories
	return slices.DeleteFunc(slices.Clone(w.candidates), func(c Candidate) bool { return !slices.Contains(categories, c.Category) }), nil
}
func (w *world) RevisitCandidates(context.Context, string, domain.Date) ([]Candidate, error) {
	return w.candidates, nil
}
func (w *world) WeekendCandidates(_ context.Context, categories []string) ([]AreaCandidate, error) {
	result := slices.Clone(w.areas)
	if len(categories) == 0 {
		for i := range result {
			result[i].Places, result[i].Stamped = nil, nil
		}
	}
	return result, nil
}
func (w *world) Stars(context.Context) (map[string]map[string][]float64, error) { return w.stars, nil }
func (w *world) Home(context.Context) (*domain.Point, error)                    { return w.home, nil }
func (w *world) BudgetLeft(context.Context, string, domain.Date) (*int64, error) {
	return w.budget, nil
}
func (w *world) Dismiss(_ context.Context, _ string, _ domain.ID, until domain.Date) error {
	w.dismissedUntil = until
	return nil
}
func (w *world) VisitedAreas(context.Context, string, domain.CountryCode) (VisitedAreas, error) {
	return VisitedAreas{Total: 3}, nil
}
func (w *world) GeofenceCandidates(context.Context, string, domain.Point, domain.Date, map[GeofenceKind]int) ([]GeofenceCandidate, error) {
	return w.fences, nil
}
func (w *world) Members(context.Context) ([]Member, error) { return w.members, nil }
func (w *world) ReplaceNearby(_ context.Context, _ string, _ domain.Date, items []SavedRecommendation) error {
	if !w.inTx {
		return errors.New("트랜잭션 밖")
	}
	w.nearbySaved = items
	return nil
}
func (w *world) SaveWeekend(_ context.Context, plan SavedWeekend) error {
	if !w.inTx {
		return errors.New("트랜잭션 밖")
	}
	w.weekends[plan.Nights] = plan
	return nil
}
func (w *world) Weekend(_ context.Context, saturday domain.Date, nights int) (SavedWeekend, error) {
	plan, ok := w.weekends[nights]
	if !ok || plan.Saturday != saturday {
		return SavedWeekend{}, domain.ErrNotFound
	}
	return plan, nil
}
func (w *world) WeatherAreas(context.Context, domain.Date) ([]AreaPoint, error) {
	return []AreaPoint{{Code: "01101", Center: sapporo}}, nil
}
func (w *world) SaveWeather(_ context.Context, days []Weather) error {
	w.weatherSaved = append(w.weatherSaved, days...)
	return nil
}
func (w *world) Weather(_ context.Context, codes []string, from, to domain.Date) (map[string][]Weather, error) {
	result := map[string][]Weather{}
	for _, code := range codes {
		for _, day := range w.weather[code] {
			if day.On >= from && day.On <= to {
				result[code] = append(result[code], day)
			}
		}
	}
	return result, nil
}
func (w *world) AreaAt(_ context.Context, at domain.Point) (*places.Area, error) {
	code := "01101"
	if w.home != nil && at == *w.home && w.homeArea != "" {
		code = w.homeArea
	}
	return &places.Area{Code: code, CountryCode: domain.CountryJP, Centroid: domain.Point{Lat: 43.03, Lng: 141.3}}, nil
}
func (w *world) PlacesByID(_ context.Context, _ string, ids []domain.ID) (map[domain.ID]places.SavedPlace, error) {
	result := map[domain.ID]places.SavedPlace{}
	for _, id := range ids {
		result[id] = places.SavedPlace{ID: id, Hidden: w.hidden[id], SpendPerPersonJPY: ptr(int64(1000))}
	}
	return result, nil
}
func (w *world) Daily(_ context.Context, areas []AreaPoint) ([]Weather, error) {
	if w.down {
		return nil, errDown
	}
	var days []Weather
	for _, area := range areas {
		days = append(days, w.weather[area.Code]...)
	}
	return days, nil
}
func (w *world) Hourly(_ context.Context, area AreaPoint) ([]HourWeather, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.sent = append(w.sent, area.Center)
	if w.down {
		return nil, errDown
	}
	return w.hours[area.Code], nil
}
func (w *world) SnowDepth(context.Context, domain.Point) (*float64, error) {
	if w.down {
		return nil, errDown
	}
	return w.snow, nil
}
func (w *world) SearchNearby(_ context.Context, query ports.GoogleNearbyQuery) ([]ports.GooglePlace, error) {
	w.googleQuery = query
	if w.down {
		return nil, ports.ErrQuotaExceeded
	}
	return w.google, nil
}
func (w *world) ComputeRouteMatrix(_ context.Context, query ports.RouteMatrixQuery) ([]ports.RouteMatrixElement, error) {
	if w.down || w.matrix == nil {
		return nil, errDown
	}
	return w.matrix(query), nil
}
func (w *world) SendPush(_ context.Context, sub string, message ports.PushMessage) error {
	if w.pushDown && sub == me {
		return errDown
	}
	w.pushed[sub] = message
	return nil
}

func newWorld() *world {
	return &world{members: []Member{{me, "ko"}, {partner, "ja"}}, weekends: map[int]SavedWeekend{}, pushed: map[string]ports.PushMessage{},
		weather: map[string][]Weather{}, hours: map[string][]HourWeather{}, hidden: map[domain.ID]bool{}}
}

func (w *world) service(t *testing.T, now string) *Service {
	t.Helper()
	service, err := NewService(ServiceDeps{Tx: w, Candidates: w, Recommendations: w, Weathers: w, Areas: w, Places: w, BoundariesURL: "https://journey.example/areas/",
		Forecast: w, Snow: w, Google: w, Routes: w, Push: w, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return clock(t, now).UTC() }})
	if err != nil {
		t.Fatal(err)
	}
	return service
}

func codes(reasons []place.Reason) []place.ReasonCode {
	result := make([]place.ReasonCode, len(reasons))
	for i, reason := range reasons {
		result[i] = reason.Code
	}
	return result
}

func ids(items []Recommendation) []domain.ID {
	result := make([]domain.ID, len(items))
	for i, item := range items {
		result[i] = item.Place.ID
	}
	return result
}

func sunny(code string, on domain.Date, rain int, temp float64, snow float64) Weather {
	return Weather{AreaCode: code, On: on, RainProb: &rain, TempMax: &temp, TempMin: &temp, SnowCM: &snow}
}
