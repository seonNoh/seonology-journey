package places

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/place"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// 시험의 좌표는 모두 공개된 장소이다. 기록 제외 구역은 후라노역 앞으로 둔다.
var (
	visitOdori   = domain.Point{Lat: 43.06050, Lng: 141.34640}
	visitSusukin = domain.Point{Lat: 43.05550, Lng: 141.35290}
	visitHidden  = domain.Point{Lat: 43.35000, Lng: 142.38330}
	visitNoon    = time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)
)

func visitID(n int) domain.ID {
	id, err := domain.ParseID(fmt.Sprintf("01941f29-7c00-7000-8000-%012d", n))
	if err != nil {
		panic(err)
	}
	return id
}

func visitNorth(at domain.Point, meters float64) domain.Point {
	return domain.Point{Lat: at.Lat + meters/111_195, Lng: at.Lng}
}

// visitWorld는 저장소 전체를 메모리에 둔다. 쓰지 않는 메서드를 부르면 nil 인터페이스에서 멈춘다.
type visitWorld struct {
	PlaceRepo
	catalog  []CatalogPlace
	areas    []Area
	visits   map[domain.ID]Visit
	deleted  map[domain.ID]Visit
	zones    []Zone
	dbZones  bool // 거짓이면 InZones가 항상 거짓이어서 도메인 판정만 남는다
	sources  ClusterSources
	receipts map[domain.ID]ReceiptSource
	gone     map[domain.ID]bool
	ledger   map[domain.ID]ledger.Transaction
	patches  int
	points   []LocationPoint
	jobs     []kit.Job
	cards    []CardPlace
	stale    time.Time
	saved    []CardCoordinates
	conflict map[domain.ID]bool
	stops    []CardStop
	legs     []Leg
	areaAsks []domain.Point
}

func newVisitWorld() *visitWorld {
	return &visitWorld{dbZones: true, visits: map[domain.ID]Visit{}, deleted: map[domain.ID]Visit{}, receipts: map[domain.ID]ReceiptSource{},
		gone: map[domain.ID]bool{}, ledger: map[domain.ID]ledger.Transaction{}, conflict: map[domain.ID]bool{},
		areas: []Area{{Code: "01101", CountryCode: "JP", Name: "札幌市中央区", Centroid: visitOdori}}}
}

func (w *visitWorld) recorder(t *testing.T, search ports.PlacesPort) *Recorder {
	t.Helper()
	r, err := NewRecorder(RecorderDeps{Tx: w, Jobs: w, Places: w, Visits: visitVisits{w: w}, Zones: visitZones{w: w}, Signals: w, Receipts: w,
		Coordinates: w, Legs: w, Ledger: w, Search: search, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now: func() time.Time { return visitNoon.Add(6 * time.Hour) }})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func (w *visitWorld) add(n int, name, category string, at domain.Point) CatalogPlace {
	area := "01101"
	row := CatalogPlace{ID: visitID(n), Source: SourceOverture, Name: Name{Original: name}, Category: category, CountryCode: "JP", AreaCode: &area, Geom: at}
	w.catalog = append(w.catalog, row)
	return row
}

// WithinTx는 실패하면 방문을 되돌린다.
func (w *visitWorld) WithinTx(ctx context.Context, run func(context.Context) error) error {
	before, points, jobs := maps.Clone(w.visits), slices.Clone(w.points), slices.Clone(w.jobs)
	err := run(ctx)
	if err != nil {
		w.visits, w.points, w.jobs = before, points, jobs
	}
	return err
}

func (w *visitWorld) EnqueueJob(_ context.Context, job kit.Job) (bool, error) {
	w.jobs = append(w.jobs, job)
	return true, nil
}

func (w *visitWorld) Place(_ context.Context, _ string, id domain.ID) (SavedPlace, error) {
	for _, row := range w.catalog {
		if row.ID == id {
			return SavedPlace{ID: row.ID, Source: row.Source, Name: row.Name, Category: row.Category, AreaCode: row.AreaCode, Geom: row.Geom}, nil
		}
	}
	return SavedPlace{}, domain.ErrNotFound
}

func (w *visitWorld) Catalog(context.Context, string, place.Lookup) ([]CatalogPlace, error) {
	return w.catalog, nil
}

func (w *visitWorld) AreaAt(_ context.Context, at domain.Point) (*Area, error) {
	w.areaAsks = append(w.areaAsks, at)
	for i, area := range w.areas {
		if visitPoint(area.Centroid).MetersTo(visitPoint(at)) < 20_000 {
			return &w.areas[i], nil
		}
	}
	return nil, nil
}

func (w *visitWorld) AreasNamed(_ context.Context, text string, _ *domain.CountryCode) ([]Area, error) {
	var found []Area
	for _, area := range w.areas {
		if strings.Contains(text, area.Name) {
			found = append(found, area)
		}
	}
	return found, nil
}

type visitVisits struct {
	VisitRepo
	w *visitWorld
}

func (v visitVisits) Visit(_ context.Context, _ string, id domain.ID) (Visit, error) {
	visit, ok := v.w.visits[id]
	if !ok {
		return Visit{}, domain.ErrNotFound
	}
	visit.MediaCount = 0
	for _, photo := range v.w.sources.Photos {
		if visitSame(photo.VisitID, &id) {
			visit.MediaCount++
		}
	}
	return visit, nil
}

func (v visitVisits) LockVisit(ctx context.Context, userSub string, id domain.ID) (Visit, error) {
	return v.Visit(ctx, userSub, id)
}

func (v visitVisits) SaveVisit(_ context.Context, _ string, visit Visit, expected int) (Visit, error) {
	current, ok := v.w.visits[visit.ID]
	if ok != (expected > 0) || current.Version != expected {
		return Visit{}, domain.VersionConflictError{CurrentVersion: current.Version}
	}
	visit.Version = expected + 1
	v.w.visits[visit.ID] = visit
	return visit, nil
}

func (v visitVisits) DeleteVisit(_ context.Context, _ string, id domain.ID) error {
	v.w.remove(id)
	return nil
}

func (w *visitWorld) remove(id domain.ID) {
	w.deleted[id] = w.visits[id]
	delete(w.visits, id)
	for i := range w.sources.Photos {
		if visitSame(w.sources.Photos[i].VisitID, &id) {
			w.sources.Photos[i].VisitID = nil
		}
	}
	for key, transaction := range w.ledger {
		if visitSame(transaction.VisitID, &id) {
			transaction.VisitID = nil
			w.ledger[key] = transaction
		}
	}
}

type visitZones struct {
	ZoneRepo
	w *visitWorld
}

func (z visitZones) Zones(context.Context, string) ([]Zone, error) { return z.w.zones, nil }

func (z visitZones) InZones(_ context.Context, _ string, points []domain.Point) ([]bool, error) {
	inside := make([]bool, len(points))
	for i, at := range points {
		for _, zone := range z.w.zones {
			inside[i] = inside[i] || z.w.dbZones && visitPoint(zone.Geom).MetersTo(visitPoint(at)) <= float64(zone.RadiusM)
		}
	}
	return inside, nil
}

func (w *visitWorld) LockMergeTargets(_ context.Context, _ string, query MergeQuery) ([]Visit, error) {
	var found []Visit
	for _, visit := range w.visits {
		_, end := visitSpan(VisitInput{ArrivedAt: visit.ArrivedAt, LeftAt: visit.LeftAt})
		if visit.ArrivedAt.After(query.To) || end.Before(query.From) {
			continue
		}
		near := query.Geom != nil && visit.Geom != nil && visitPoint(*visit.Geom).MetersTo(visitPoint(*query.Geom)) <= place.SignalMeters
		if visitSame(visit.PlaceID, query.PlaceID) || near && (query.PlaceID == nil || visit.PlaceID == nil) {
			found = append(found, visit)
		}
	}
	slices.SortFunc(found, func(a, b Visit) int { return a.ArrivedAt.Compare(b.ArrivedAt) })
	return found, nil
}

func (w *visitWorld) VisitsByKey(_ context.Context, _ string, keys []string) (map[string]*Visit, error) {
	found := map[string]*Visit{}
	for _, visit := range w.deleted {
		if visit.DedupKey != nil && slices.Contains(keys, *visit.DedupKey) {
			found[*visit.DedupKey] = nil
		}
	}
	for _, visit := range w.visits {
		if visit.DedupKey != nil && slices.Contains(keys, *visit.DedupKey) {
			found[*visit.DedupKey] = &visit
		}
	}
	return found, nil
}

func (w *visitWorld) LinkMedia(_ context.Context, _ string, visitID domain.ID, mediaIDs []domain.ID) error {
	for i, photo := range w.sources.Photos {
		if photo.VisitID == nil && slices.Contains(mediaIDs, photo.MediaID) {
			w.sources.Photos[i].VisitID = &visitID
		}
	}
	return nil
}

func (w *visitWorld) SaveLocations(_ context.Context, _ string, points []LocationPoint) error {
	w.points = append(w.points, points...)
	return nil
}

func (w *visitWorld) ClusterSources(context.Context, string, time.Time, time.Time) (ClusterSources, error) {
	sources := w.sources
	sources.Photos = slices.Clone(sources.Photos)
	sources.Receipts = nil
	for _, source := range w.receipts {
		sources.Receipts = append(sources.Receipts, w.receipt(source))
	}
	return sources, nil
}

// receipt는 거래에 적힌 장소와 방문을 채운다.
func (w *visitWorld) receipt(source ReceiptSource) ReceiptSource {
	if source.TransactionID != nil {
		transaction := w.ledger[*source.TransactionID]
		source.PlaceID, source.VisitID = transaction.PlaceID, transaction.VisitID
	}
	return source
}

func (w *visitWorld) NearestPlaces(_ context.Context, at domain.Point) ([]CatalogPlace, error) {
	var found []CatalogPlace
	for _, row := range w.catalog {
		meters := visitPoint(at).MetersTo(visitPoint(row.Geom))
		if meters <= place.SignalMeters {
			distance := int(math.Round(meters))
			row.DistanceM = &distance
			found = append(found, row)
		}
	}
	slices.SortFunc(found, func(a, b CatalogPlace) int { return *a.DistanceM - *b.DistanceM })
	return found[:min(3, len(found))], nil
}

func (w *visitWorld) LockReceiptSource(_ context.Context, _ string, id domain.ID) (ReceiptSource, bool, error) {
	source, ok := w.receipts[id]
	if !ok {
		return ReceiptSource{}, false, domain.ErrNotFound
	}
	return w.receipt(source), w.gone[id], nil
}

func (w *visitWorld) GetTransaction(_ context.Context, _ string, id domain.ID) (ledger.Transaction, error) {
	transaction, ok := w.ledger[id]
	if !ok {
		return ledger.Transaction{}, domain.ErrNotFound
	}
	return transaction, nil
}

func (w *visitWorld) Patch(_ context.Context, _ string, id domain.ID, in ledger.TransactionPatch) (ledger.Transaction, error) {
	transaction := w.ledger[id]
	if transaction.Version != in.Version {
		return ledger.Transaction{}, domain.ErrVersionConflict
	}
	if in.VisitID.Set {
		transaction.VisitID = in.VisitID.Value
	}
	if in.PlaceID.Set {
		transaction.PlaceID = in.PlaceID.Value
	}
	if in.MediaIDs != nil {
		transaction.MediaIDs = *in.MediaIDs
	}
	transaction.Version++
	w.ledger[id] = transaction
	w.patches++
	return transaction, nil
}

func (w *visitWorld) CardsToLocate(_ context.Context, staleBefore time.Time, _ int) ([]CardPlace, error) {
	w.stale = staleBefore
	return w.cards, nil
}

func (w *visitWorld) SaveCardCoordinates(_ context.Context, in CardCoordinates) error {
	if w.conflict[in.CardID] {
		return domain.VersionConflictError{CurrentVersion: in.Expected + 1}
	}
	w.saved = append(w.saved, in)
	return nil
}

func (w *visitWorld) TripStops(context.Context, domain.ID) ([]CardStop, error) { return w.stops, nil }

func (w *visitWorld) ReplaceLegs(_ context.Context, _ domain.ID, legs []Leg) error {
	w.legs = legs
	return nil
}

func (w *visitWorld) only(t *testing.T) Visit {
	t.Helper()
	if len(w.visits) != 1 {
		t.Fatalf("visits = %d, want 1", len(w.visits))
	}
	for _, visit := range w.visits {
		return visit
	}
	return Visit{}
}

func visitSignal(n int, source VisitSource, at domain.Point, arrived time.Time, stay time.Duration) VisitInput {
	in := VisitInput{ID: visitID(n), Source: source, ArrivedAt: arrived, Timezone: "Asia/Tokyo", Geom: &at}
	if stay > 0 {
		left := arrived.Add(stay)
		in.LeftAt = &left
	}
	return in
}

func visitNear(t *testing.T, got *float64, want float64) {
	t.Helper()
	if got == nil || math.Abs(*got-want) > 1e-9 {
		t.Fatalf("confidence = %v, want %v", got, want)
	}
}

func TestVisitMergeKeepsID(t *testing.T) {
	w := newVisitWorld()
	cafe := w.add(1, "大通カフェ", place.Cafe, visitOdori)
	r := w.recorder(t, nil)
	suggested := VisitSuggested
	first := visitSignal(100, VisitGeofence, visitNorth(visitOdori, 20), visitNoon, 20*time.Minute)
	first.PlaceID, first.State = &cafe.ID, &suggested
	got, err := r.RecordVisit(t.Context(), "sub-a", Signal{VisitInput: first})
	if err != nil || got.Outcome != OutcomeCreated || got.Visit.State != VisitSuggested {
		t.Fatalf("first = %v, %v", got.Outcome, err)
	}
	visitNear(t, got.Visit.Confidence, .7)

	// 같은 사람이 다시 도착한 신호는 신뢰도를 올리지 않는다.
	again := first
	again.ID = visitID(101)
	again.ArrivedAt = visitNoon.Add(50 * time.Minute)
	again.LeftAt = nil
	got, err = r.RecordVisit(t.Context(), "sub-a", Signal{VisitInput: again})
	if err != nil || got.Outcome != OutcomeMerged || got.Visit.ID != first.ID || got.Visit.State != VisitSuggested {
		t.Fatalf("again = %v, %v", got.Outcome, err)
	}
	visitNear(t, got.Visit.Confidence, .7)

	// 다른 사람의 신호는 독립된 근거이다.
	partner := first
	partner.ID = visitID(102)
	got, err = r.RecordVisit(t.Context(), "sub-b", Signal{VisitInput: partner})
	if err != nil || got.Outcome != OutcomeMerged || got.Visit.ID != first.ID || got.Visit.State != VisitConfirmed {
		t.Fatalf("partner = %v, %v", got.Outcome, err)
	}
	visitNear(t, got.Visit.Confidence, .91)
	if !slices.Equal(got.Visit.Visitors, []string{"sub-a", "sub-b"}) {
		t.Fatalf("visitors = %v", got.Visit.Visitors)
	}

	// 61분 뒤의 도착은 새 방문이다.
	later := first
	later.ID = visitID(103)
	later.ArrivedAt = visitNoon.Add(20*time.Minute + 31*time.Minute + time.Hour)
	later.LeftAt = nil
	if got, err = r.RecordVisit(t.Context(), "sub-a", Signal{VisitInput: later}); err != nil || got.Outcome != OutcomeCreated || len(w.visits) != 2 {
		t.Fatalf("later = %v, %v, visits %d", got.Outcome, err, len(w.visits))
	}
}

func TestVisitStates(t *testing.T) {
	suggested, confirmed := VisitSuggested, VisitConfirmed
	name, low, high, card := "大通カフェ", .55, .95, visitID(900)
	for title, test := range map[string]struct {
		change     func(*VisitInput)
		state      VisitState
		confidence float64
	}{
		"manual":             {func(in *VisitInput) { in.Source = VisitManual }, VisitConfirmed, 1},
		"short arrival":      {func(in *VisitInput) { left := in.ArrivedAt.Add(3 * time.Minute); in.LeftAt = &left }, VisitSuggested, .4},
		"dwell event":        {func(in *VisitInput) { in.LeftAt = nil }, VisitSuggested, .7},
		"card":               {func(in *VisitInput) { in.Source, in.CardID, in.State = VisitCard, &card, &suggested }, VisitConfirmed, .9},
		"timeline":           {func(in *VisitInput) { in.Source, in.Confidence = VisitTimeline, &low }, VisitSuggested, .55},
		"timeline held":      {func(in *VisitInput) { in.Source, in.Confidence, in.State = VisitTimeline, &high, &suggested }, VisitSuggested, .95},
		"client receipt":     {func(in *VisitInput) { in.Source = VisitReceipt }, VisitSuggested, .7},
		"client confidence":  {func(in *VisitInput) { in.Confidence = &high }, VisitSuggested, .7},
		"chosen past photos": {func(in *VisitInput) { in.Source, in.State, in.PlaceName = VisitPhoto, &confirmed, &name }, VisitConfirmed, .4},
	} {
		t.Run(title, func(t *testing.T) {
			w := newVisitWorld()
			w.add(1, name, place.Cafe, visitOdori)
			in := visitSignal(100, VisitGeofence, visitNorth(visitOdori, 20), visitNoon, 20*time.Minute)
			test.change(&in)
			got, err := w.recorder(t, nil).RecordVisit(t.Context(), "sub-a", Signal{VisitInput: in})
			if err != nil || got.Visit.State != test.state || got.Visit.PlaceID == nil || got.Visit.VisitedOn != "2026-12-20" {
				t.Fatalf("state = %v, %v", got, err)
			}
			visitNear(t, got.Visit.Confidence, test.confidence)
		})
	}
}

func TestVisitPersonDecisionIsKept(t *testing.T) {
	w := newVisitWorld()
	cafe := w.add(1, "大通カフェ", place.Cafe, visitOdori)
	r := w.recorder(t, nil)
	confidence := .7
	w.visits[visitID(50)] = Visit{ID: visitID(50), PlaceID: &cafe.ID, State: VisitRejected, Source: VisitGeofence, ArrivedAt: visitNoon,
		Timezone: "Asia/Tokyo", Confidence: &confidence, Visitors: []string{"sub-a"}, Version: 3}
	in := visitSignal(100, VisitPhoto, visitOdori, visitNoon, 20*time.Minute)
	count := 5
	in.PlaceID, in.PhotoCount = &cafe.ID, &count
	got, err := r.RecordVisit(t.Context(), "sub-b", Signal{VisitInput: in})
	if err != nil || got.Outcome != OutcomeMerged || got.Visit.State != VisitRejected || got.Visit.Version != 3 {
		t.Fatalf("rejected visit changed: %v, %v", got, err)
	}
	in.ID, in.Source = visitID(101), VisitManual
	if got, err = r.RecordVisit(t.Context(), "sub-b", Signal{VisitInput: in}); err != nil || got.Visit.State != VisitConfirmed || got.Visit.ID != visitID(50) {
		t.Fatalf("manual entry = %v, %v", got, err)
	}
}

func TestTimelineNeverJudgesArea(t *testing.T) {
	w := newVisitWorld()
	r := w.recorder(t, nil)
	google := "google-place"
	in := visitSignal(100, VisitTimeline, visitOdori, visitNoon, 30*time.Minute)
	in.GooglePlaceID = &google
	got, err := r.RecordVisit(t.Context(), "sub-a", Signal{VisitInput: in})
	if err != nil || got.Visit.AreaCode != nil || len(w.areaAsks) != 0 {
		t.Fatalf("area = %v, asks %d, %v", got.Visit.AreaCode, len(w.areaAsks), err)
	}
	// 번호가 같은 장소가 있으면 그 장소의 시·군·구를 쓴다.
	row := w.add(1, "大通公園", place.Park, visitOdori)
	w.catalog[0].GooglePlaceID = &google
	in.ID, in.ArrivedAt, in.LeftAt = visitID(101), visitNoon.Add(48*time.Hour), nil
	got, err = r.RecordVisit(t.Context(), "sub-a", Signal{VisitInput: in})
	if err != nil || !visitSame(got.Visit.PlaceID, &row.ID) || !visitSame(got.Visit.AreaCode, row.AreaCode) || len(w.areaAsks) != 0 {
		t.Fatalf("matched = %v, %v", got, err)
	}
}

// 기록 제외 구역은 네 경로 모두 저장하기 전에 확인한다. DB와 도메인의 판정을 하나씩 꺼도 막아야 한다.
func TestPrivateZonePaths(t *testing.T) {
	for _, db := range []bool{true, false} {
		newWorld := func() *visitWorld {
			w := newVisitWorld()
			w.dbZones = db
			w.zones = []Zone{{ID: visitID(1), UserSub: "sub-a", Geom: visitHidden, RadiusM: 200}}
			w.add(1, "駅前カフェ", place.Cafe, visitNorth(visitHidden, 50))
			return w
		}
		t.Run(fmt.Sprintf("visits:batch db=%t", db), func(t *testing.T) {
			w := newWorld()
			inside := visitSignal(100, VisitGeofence, visitNorth(visitHidden, 100), visitNoon, 20*time.Minute)
			byPlace := visitSignal(101, VisitGeofence, visitHidden, visitNoon, 20*time.Minute)
			byPlace.Geom, byPlace.PlaceID = nil, &w.catalog[0].ID
			outside := visitSignal(102, VisitGeofence, visitOdori, visitNoon, 20*time.Minute)
			manual := visitSignal(103, VisitManual, visitHidden, visitNoon, 0)
			unknown := visitSignal(104, VisitTimeline, visitNorth(visitHidden, -140), visitNoon, 20*time.Minute) // 150m 안에 장소가 없다
			result, err := w.recorder(t, nil).ImportVisits(t.Context(), "sub-a", []VisitInput{inside, byPlace, outside, manual, unknown})
			if err != nil || result != (BatchResult{Created: 2, SkippedPrivate: 3}) {
				t.Fatalf("result = %+v, %v", result, err)
			}
			if _, ok := w.visits[visitID(103)]; !ok {
				t.Fatal("manual visit was dropped")
			}
		})
		t.Run(fmt.Sprintf("locations:batch db=%t", db), func(t *testing.T) {
			w := newWorld()
			r := w.recorder(t, nil)
			points := []LocationPoint{{RecordedAt: visitNoon, At: visitHidden, Source: PointFused},
				{RecordedAt: visitNoon.Add(time.Minute), At: visitOdori, Source: PointFused},
				{RecordedAt: visitNoon.Add(2 * time.Minute), At: visitOdori, Source: PointFused}}
			if err := r.UploadLocations(t.Context(), "sub-a", points); err != nil || len(w.points) != 2 || len(w.jobs) != 1 || w.jobs[0].Type != VisitClusterJob {
				t.Fatalf("points %d, jobs %d, %v", len(w.points), len(w.jobs), err)
			}
			if err := r.UploadLocations(t.Context(), "sub-a", points[:1]); err != nil || len(w.points) != 2 || len(w.jobs) != 1 {
				t.Fatalf("private upload stored points %d, jobs %d, %v", len(w.points), len(w.jobs), err)
			}
		})
		t.Run(fmt.Sprintf("visit.cluster db=%t", db), func(t *testing.T) {
			w := newWorld()
			for i := range 3 {
				at := visitNoon.Add(time.Duration(i) * 10 * time.Minute)
				w.sources.Photos = append(w.sources.Photos, PhotoSample{MediaID: visitID(200 + i), TakenAt: at, At: visitHidden})
				w.sources.Points = append(w.sources.Points, LocationPoint{RecordedAt: at, At: visitHidden, Source: PointFused})
			}
			w.sources.Stops = []CardStop{{CardID: visitID(300), TripID: visitID(301), At: visitHidden, StartAt: &visitNoon}}
			visitRunCluster(t, w)
			if len(w.visits) != 0 {
				t.Fatalf("visits = %d", len(w.visits))
			}
		})
		t.Run(fmt.Sprintf("visit.receipt db=%t", db), func(t *testing.T) {
			w := newWorld()
			visitAddReceipt(w, 400, visitNoon, nil)
			source := w.receipts[visitID(400)]
			source.MerchantPlaceID = &w.catalog[0].ID
			w.receipts[visitID(400)] = source
			visitRunReceipt(t, w, 400)
			if len(w.visits) != 0 || w.patches != 0 {
				t.Fatalf("visits = %d, patches %d", len(w.visits), w.patches)
			}
		})
	}
}

func TestImportVisits(t *testing.T) {
	w := newVisitWorld()
	r := w.recorder(t, nil)
	var visits []VisitInput
	for i := range MaxBatch {
		in := visitSignal(1000+i, VisitTimeline, visitOdori, visitNoon.Add(-time.Duration(i)*24*time.Hour), 30*time.Minute)
		in.DedupKey = visitText(fmt.Sprintf("timeline-%d", i))
		visits = append(visits, in)
	}
	result, err := r.ImportVisits(t.Context(), "sub-a", visits)
	if err != nil || result != (BatchResult{Created: MaxBatch}) || len(w.visits) != MaxBatch {
		t.Fatalf("first = %+v, %v", result, err)
	}
	before := maps.Clone(w.visits)
	if result, err = r.ImportVisits(t.Context(), "sub-a", visits); err != nil || result != (BatchResult{Duplicates: MaxBatch}) || !reflect.DeepEqual(before, w.visits) {
		t.Fatalf("second = %+v, %v", result, err)
	}
	// 지운 방문은 다시 가져와도 생기지 않는다.
	w.remove(visits[0].ID)
	if result, err = r.ImportVisits(t.Context(), "sub-a", visits[:1]); err != nil || result.Duplicates != 1 || len(w.visits) != MaxBatch-1 {
		t.Fatalf("deleted = %+v, %v", result, err)
	}

	if _, err = r.ImportVisits(t.Context(), "sub-a", append(visits, visits[0])); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("501 visits: %v", err)
	}
	bad := visitSignal(3000, VisitManual, visitOdori, visitNoon, 0)
	bad.Timezone = "Local"
	good := visitSignal(3001, VisitManual, visitOdori, visitNoon.Add(time.Hour), 0)
	if _, err = r.ImportVisits(t.Context(), "sub-a", []VisitInput{good, bad}); !errors.Is(err, domain.ErrValidation) || len(w.visits) != MaxBatch-1 {
		t.Fatalf("invalid visit: %v", err)
	}
	// 장소를 찾지 못한 건이 있으면 앞에서 저장한 건도 되돌린다.
	missing := good
	missing.ID, missing.PlaceID = visitID(3002), &good.ID
	if _, err = r.ImportVisits(t.Context(), "sub-a", []VisitInput{good, missing}); !errors.Is(err, domain.ErrValidation) || len(w.visits) != MaxBatch-1 {
		t.Fatalf("missing place: %v", err)
	}
}

func TestVisitInputValidation(t *testing.T) {
	nan, negative, early := math.NaN(), -1, visitNoon.Add(-time.Second)
	for name, change := range map[string]func(*VisitInput){
		"id":         func(in *VisitInput) { in.ID = domain.ID{} },
		"source":     func(in *VisitInput) { in.Source = "other" },
		"card":       func(in *VisitInput) { in.Source = VisitCard },
		"state":      func(in *VisitInput) { state := VisitState("other"); in.State = &state },
		"time":       func(in *VisitInput) { in.ArrivedAt = time.Time{} },
		"left":       func(in *VisitInput) { in.LeftAt = &early },
		"timezone":   func(in *VisitInput) { in.Timezone = "" },
		"geom":       func(in *VisitInput) { in.Geom = &domain.Point{Lat: nan} },
		"confidence": func(in *VisitInput) { in.Confidence = &nan },
		"photos":     func(in *VisitInput) { in.PhotoCount = &negative },
		"name":       func(in *VisitInput) { in.PlaceName = visitText(strings.Repeat("가", visitNameLimit+1)) },
		"nothing":    func(in *VisitInput) { in.Source, in.Geom = VisitManual, nil },
	} {
		in := visitSignal(100, VisitGeofence, visitOdori, visitNoon, 0)
		change(&in)
		if err := visitCheck("sub-a", &in); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
	w := newVisitWorld()
	r := w.recorder(t, nil)
	for name, points := range map[string][]LocationPoint{
		"future": {{RecordedAt: visitNoon.Add(24 * time.Hour), At: visitOdori, Source: PointFused}},
		"source": {{RecordedAt: visitNoon, At: visitOdori}},
		"point":  {{RecordedAt: visitNoon, At: domain.Point{Lat: 91}, Source: PointFused}},
		"count":  make([]LocationPoint, MaxBatch+1),
	} {
		if err := r.UploadLocations(t.Context(), "sub-a", points); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
