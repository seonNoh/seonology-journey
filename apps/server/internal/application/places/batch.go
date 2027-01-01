package places

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/place"
)

var (
	_ VisitRecorder = (*Recorder)(nil)
	_ BatchUseCases = (*Recorder)(nil)
)

const (
	visitGap = time.Hour // LockMergeTargets로 찾을 범위. 한 방문인지는 place.SameVisit이 정한다
	// visitWeakConfidence는 머문 시간이 기준보다 짧은 도착 신호이다. 사진 1장과 같게 본다.
	visitWeakConfidence = .4
	// visitTimelineConfidence는 확률이 없는 타임라인 기록이다. 기기가 0.5 미만을 뺀 뒤에 보낸다.
	visitTimelineConfidence = .5
	visitCardStay           = 10 * time.Minute
	visitClockSkew          = 10 * time.Minute

	visitNameLimit = 200
	visitKeyLimit  = 300
	visitNoteLimit = 2000
	visitMaxPeople = 10
)

func visitInvalid(field string) error { return fmt.Errorf("%w: %s", domain.ErrValidation, field) }

func visitNewID() (domain.ID, error) {
	id, err := uuid.NewV7()
	return domain.ID(id), err
}

func visitPoint(at domain.Point) place.Point { return place.Point{Lat: at.Lat, Lng: at.Lng} }

func visitSame[T comparable](a, b *T) bool { return a != nil && b != nil && *a == *b }

// visitEvidence는 저장할 신호와 서버 작업만 정할 수 있는 값이다.
type visitEvidence struct {
	Signal
	confidence *float64   // nil이면 visitConfidence로 계산한다
	dayID      *domain.ID // 일정 카드의 날짜
	into       *domain.ID // 이미 아는 방문. 시각과 거리를 비교하지 않고 합친다
	outside    bool       // Geom이 기록 제외 구역 밖인 것을 확인했다
}

// visitSession은 한 트랜잭션에서 함께 쓰는 구역과 중복 방지 키이다.
type visitSession struct {
	userSub string
	zones   []place.Zone
	keys    map[string]*Visit
}

// visitSpot은 방문의 장소이다.
type visitSpot struct {
	id       domain.ID
	name     string
	category string
	areaCode *string
	at       domain.Point
}

func visitCatalogSpot(row CatalogPlace) *visitSpot {
	return &visitSpot{id: row.ID, name: row.Name.Original, category: row.Category, areaCode: row.AreaCode, at: row.Geom}
}

// RecordVisit은 VisitRecorder의 규칙대로 방문 한 건을 저장한다.
func (r *Recorder) RecordVisit(ctx context.Context, userSub string, signal Signal) (Recorded, error) {
	if err := visitCheck(userSub, &signal.VisitInput); err != nil {
		return Recorded{}, err
	}
	var result Recorded
	err := r.Tx.WithinTx(ctx, func(ctx context.Context) error {
		session, err := r.visitOpen(ctx, userSub, visitKeys(signal.VisitInput))
		if err != nil {
			return err
		}
		if result, err = r.visitRecord(ctx, session, visitEvidence{Signal: signal}); err != nil || result.Visit == nil {
			return err
		}
		visit, err := r.Visits.Visit(ctx, userSub, result.Visit.ID) // 평가, 메뉴, 사진 수를 채운다
		result.Visit = &visit
		return err
	})
	if err != nil {
		return Recorded{}, err
	}
	return result, nil
}

// ImportVisits는 한 건이라도 형식이 틀리면 아무것도 저장하지 않는다.
func (r *Recorder) ImportVisits(ctx context.Context, userSub string, visits []VisitInput) (BatchResult, error) {
	var result BatchResult
	if len(visits) > MaxBatch {
		return result, visitInvalid("방문 수")
	}
	visits = slices.Clone(visits)
	for i := range visits {
		if err := visitCheck(userSub, &visits[i]); err != nil {
			return result, err
		}
	}
	if len(visits) == 0 {
		return result, nil
	}
	err := r.Tx.WithinTx(ctx, func(ctx context.Context) error {
		session, err := r.visitOpen(ctx, userSub, visitKeys(visits...))
		if err != nil {
			return err
		}
		var located []int
		var points []domain.Point
		for i, visit := range visits {
			if visit.Source != VisitManual && visit.Geom != nil {
				located, points = append(located, i), append(points, *visit.Geom)
			}
		}
		private, err := r.visitPrivate(ctx, session, points)
		if err != nil {
			return err
		}
		hidden := make(map[int]bool)
		for i, index := range located {
			hidden[index] = private[i]
		}
		for i, visit := range visits {
			if hidden[i] {
				result.SkippedPrivate++
				continue
			}
			recorded, err := r.visitRecord(ctx, session, visitEvidence{Signal: Signal{VisitInput: visit}, outside: true})
			if err != nil {
				return err
			}
			switch recorded.Outcome {
			case OutcomeCreated:
				result.Created++
			case OutcomePrivate:
				result.SkippedPrivate++
			default:
				result.Duplicates++
			}
		}
		return nil
	})
	if err != nil {
		return BatchResult{}, err
	}
	return result, nil
}

func (r *Recorder) UploadLocations(ctx context.Context, userSub string, points []LocationPoint) error {
	now := r.Now()
	if userSub == "" || len(points) > MaxBatch {
		return visitInvalid("위치 수")
	}
	for _, point := range points {
		if point.RecordedAt.IsZero() || point.RecordedAt.After(now.Add(visitClockSkew)) || !point.At.Valid() ||
			!slices.Contains([]PointSource{PointFused, PointGeofence, PointPhoto, PointTimeline}, point.Source) ||
			point.AccuracyM != nil && !(*point.AccuracyM >= 0 && *point.AccuracyM <= math.MaxFloat32) {
			return visitInvalid("위치")
		}
	}
	if len(points) == 0 {
		return nil
	}
	return r.Tx.WithinTx(ctx, func(ctx context.Context) error {
		session, err := r.visitOpen(ctx, userSub, nil)
		if err != nil {
			return err
		}
		kept, err := visitOutside(ctx, r, session, points, func(point LocationPoint) domain.Point { return point.At })
		if err != nil || len(kept) == 0 {
			return err
		}
		if err := r.Signals.SaveLocations(ctx, userSub, kept); err != nil {
			return err
		}
		queued := make(map[string]bool)
		for _, point := range kept {
			job := NewVisitClusterJob(userSub, point.RecordedAt, now)
			if queued[job.DedupKey] {
				continue
			}
			queued[job.DedupKey] = true
			if _, err := r.Jobs.EnqueueJob(ctx, job); err != nil {
				return err
			}
		}
		return nil
	})
}

// visitCheck는 입력을 확인하고 글자의 앞뒤 공백과 겹친 사람을 정리한다.
func visitCheck(userSub string, in *VisitInput) error {
	if userSub == "" || !in.ID.Valid() {
		return visitInvalid("방문 식별자")
	}
	if !slices.Contains([]VisitSource{VisitManual, VisitPhoto, VisitGeofence, VisitTimeline, VisitReceipt, VisitCard}, in.Source) ||
		in.Source == VisitCard && in.CardID == nil {
		return visitInvalid("방문 출처")
	}
	if in.State != nil && !slices.Contains([]VisitState{VisitSuggested, VisitConfirmed, VisitRejected}, *in.State) {
		return visitInvalid("방문 상태")
	}
	if in.ArrivedAt.IsZero() || in.LeftAt != nil && in.LeftAt.Before(in.ArrivedAt) {
		return visitInvalid("방문 시각")
	}
	if _, ok := visitZone(in.Timezone); !ok {
		return visitInvalid("시간대")
	}
	if in.Geom != nil && !in.Geom.Valid() {
		return visitInvalid("좌표")
	}
	if in.Confidence != nil && !(*in.Confidence >= 0 && *in.Confidence <= 1) || in.PhotoCount != nil && *in.PhotoCount < 0 {
		return visitInvalid("신뢰도")
	}
	for _, field := range []struct {
		text  **string
		limit int
	}{{&in.PlaceName, visitNameLimit}, {&in.Note, visitNoteLimit}, {&in.DedupKey, visitKeyLimit}, {&in.GooglePlaceID, visitKeyLimit}} {
		if *field.text == nil {
			continue
		}
		text := strings.TrimSpace(**field.text)
		if utf8.RuneCountInString(text) > field.limit || strings.ContainsRune(text, 0) {
			return visitInvalid("글자 수")
		}
		if *field.text = &text; text == "" {
			*field.text = nil
		}
	}
	if in.Source == VisitManual && in.PlaceID == nil && in.PlaceName == nil && in.Geom == nil {
		return visitInvalid("장소")
	}
	if in.Visitors = visitPeople(nil, in.Visitors); len(in.Visitors) > visitMaxPeople {
		return visitInvalid("함께 간 사람")
	}
	if len(in.Visitors) == 0 {
		in.Visitors = []string{userSub}
	}
	return nil
}

func visitPeople(people, more []string) []string {
	people = slices.Clone(people)
	for _, person := range more {
		if person != "" && !slices.Contains(people, person) {
			people = append(people, person)
		}
	}
	return people
}

func visitKeys(visits ...VisitInput) []string {
	var keys []string
	for _, visit := range visits {
		if visit.DedupKey != nil {
			keys = append(keys, *visit.DedupKey)
		}
	}
	return keys
}

// visitZone은 IANA 시간대이다. Go가 따로 해석하는 빈 이름과 Local은 받지 않는다.
func visitZone(name string) (*time.Location, bool) {
	if name == "" || name == "Local" {
		return nil, false
	}
	zone, err := time.LoadLocation(name)
	return zone, err == nil
}

func visitDate(at time.Time, timezone string) domain.Date {
	zone, ok := visitZone(timezone)
	if !ok {
		zone = time.UTC
	}
	return domain.Date(at.In(zone).Format(time.DateOnly))
}

// visitOpen은 트랜잭션에서 가장 먼저 부른다. VisitsByKey가 방문 저장을 한 줄로 세운다.
func (r *Recorder) visitOpen(ctx context.Context, userSub string, keys []string) (*visitSession, error) {
	found, err := r.Signals.VisitsByKey(ctx, userSub, keys)
	if err != nil {
		return nil, err
	}
	if found == nil {
		found = make(map[string]*Visit)
	}
	rows, err := r.Zones.Zones(ctx, userSub)
	if err != nil {
		return nil, err
	}
	zones := make([]place.Zone, 0, len(rows))
	for _, row := range rows {
		zones = append(zones, place.Zone{Center: visitPoint(row.Geom), RadiusM: float64(row.RadiusM)})
	}
	return &visitSession{userSub: userSub, zones: zones, keys: found}, nil
}

// visitPrivate는 기록 제외 구역 안의 좌표를 찾는다. DB와 도메인 가운데 하나라도 안이라고 하면 안이다.
func (r *Recorder) visitPrivate(ctx context.Context, session *visitSession, points []domain.Point) ([]bool, error) {
	if len(session.zones) == 0 || len(points) == 0 {
		return make([]bool, len(points)), nil
	}
	private, err := r.Zones.InZones(ctx, session.userSub, points)
	if err != nil {
		return nil, err
	}
	if len(private) != len(points) {
		return nil, errors.New("places: 기록 제외 구역의 결과 수가 좌표 수와 다릅니다")
	}
	private = slices.Clone(private)
	for i, point := range points {
		private[i] = private[i] || place.InZone(visitPoint(point), session.zones)
	}
	return private, nil
}

// visitOutside는 기록 제외 구역 밖의 항목만 남긴다.
func visitOutside[T any](ctx context.Context, r *Recorder, session *visitSession, items []T, at func(T) domain.Point) ([]T, error) {
	points := make([]domain.Point, len(items))
	for i, item := range items {
		points[i] = at(item)
	}
	private, err := r.visitPrivate(ctx, session, points)
	if err != nil {
		return nil, err
	}
	var kept []T
	for i, item := range items {
		if !private[i] {
			kept = append(kept, item)
		}
	}
	return kept, nil
}

// visitRecord는 새 방문을 저장하는 유일한 함수이다. visitOpen을 부른 트랜잭션 안에서 부른다.
func (r *Recorder) visitRecord(ctx context.Context, session *visitSession, in visitEvidence) (Recorded, error) {
	if in.DedupKey != nil {
		if visit, ok := session.keys[*in.DedupKey]; ok {
			return Recorded{Outcome: OutcomeDuplicate, Visit: visit}, nil
		}
	}
	hides := in.Source != VisitManual
	if hides && in.Geom != nil && !in.outside {
		if private, err := r.visitPrivate(ctx, session, []domain.Point{*in.Geom}); err != nil || private[0] {
			return Recorded{Outcome: OutcomePrivate}, err
		}
	}
	spot, candidates, err := r.visitPlace(ctx, session.userSub, in.Signal)
	if err != nil {
		return Recorded{}, err
	}
	if hides && spot != nil {
		if private, err := r.visitPrivate(ctx, session, []domain.Point{spot.at}); err != nil || private[0] {
			return Recorded{Outcome: OutcomePrivate}, err
		}
	}
	in.Candidates = candidates
	target, err := r.visitTarget(ctx, session.userSub, in, spot)
	if err != nil {
		return Recorded{}, err
	}
	outcome := OutcomeMerged
	var saved Visit
	if target != nil {
		after := visitMerge(*target, session.userSub, in, spot)
		if saved, err = r.visitSave(ctx, session.userSub, *target, after); err != nil {
			return Recorded{}, err
		}
	} else {
		outcome = OutcomeCreated
		same, err := r.Visits.Visit(ctx, session.userSub, in.ID) // 키 없이 다시 보낸 방문
		if err == nil {
			return Recorded{Outcome: OutcomeDuplicate, Visit: &same}, nil
		}
		if !errors.Is(err, domain.ErrNotFound) {
			return Recorded{}, err
		}
		visit, err := r.visitNew(ctx, session.userSub, in, spot)
		if err != nil {
			return Recorded{}, err
		}
		if saved, err = r.Visits.SaveVisit(ctx, session.userSub, visit, 0); err != nil {
			return Recorded{}, err
		}
	}
	if len(in.MediaIDs) > 0 {
		if err := r.Signals.LinkMedia(ctx, session.userSub, saved.ID, in.MediaIDs); err != nil {
			return Recorded{}, err
		}
	}
	if in.DedupKey != nil {
		session.keys[*in.DedupKey] = &saved
	}
	return Recorded{Outcome: outcome, Visit: &saved}, nil
}

// visitSave는 바뀐 칸이 있을 때만 저장한다. 같은 작업을 다시 실행해도 version이 오르지 않는다.
func (r *Recorder) visitSave(ctx context.Context, userSub string, before, after Visit) (Visit, error) {
	if reflect.DeepEqual(before, after) {
		return before, nil
	}
	return r.Visits.SaveVisit(ctx, userSub, after, before.Version)
}

// visitPlace는 장소 번호, Google 장소 번호, 이름과 좌표 순서로 장소를 정한다. 하나로 정하지 못하면 후보를 반환한다.
func (r *Recorder) visitPlace(ctx context.Context, userSub string, in Signal) (*visitSpot, []Candidate, error) {
	if in.PlaceID != nil {
		saved, err := r.Places.Place(ctx, userSub, *in.PlaceID)
		if errors.Is(err, domain.ErrNotFound) {
			return nil, nil, visitInvalid("장소")
		}
		if err != nil {
			return nil, nil, err
		}
		return visitSavedSpot(saved), nil, nil
	}
	if in.GooglePlaceID != nil {
		found, _, err := r.visitFind(ctx, userSub, place.Lookup{GooglePlaceID: *in.GooglePlaceID})
		if err != nil {
			return nil, nil, err
		}
		if len(found) > 0 {
			return visitCatalogSpot(found[0]), nil, nil
		}
	}
	if in.Geom == nil || len(in.Candidates) > 0 {
		return nil, in.Candidates, nil
	}
	var found []CatalogPlace
	var sure bool
	var err error
	if in.PlaceName != nil {
		at := visitPoint(*in.Geom)
		found, sure, err = r.visitFind(ctx, userSub, place.Lookup{Name: *in.PlaceName, Point: &at})
	} else {
		found, err = r.Signals.NearestPlaces(ctx, *in.Geom)
		// 사람이 확정했거나 Google이 다른 곳이라고 한 방문은 가깝다는 이유만으로 장소를 정하지 않는다.
		sure = len(found) == 1 && in.GooglePlaceID == nil && (in.State == nil || *in.State != VisitConfirmed)
	}
	if err != nil {
		return nil, nil, err
	}
	if sure {
		return visitCatalogSpot(found[0]), nil, nil
	}
	if in.Source == VisitManual {
		return nil, nil, nil
	}
	return nil, visitCandidates(found), nil
}

func visitSavedSpot(saved SavedPlace) *visitSpot {
	return &visitSpot{id: saved.ID, name: saved.Name.Original, category: saved.Category, areaCode: saved.AreaCode, at: saved.Geom}
}

// visitFind는 장소 자료에서 찾고 place.FindCandidates로 고른다. 두 번째 값이 참이면 한 곳으로 정해졌다.
func (r *Recorder) visitFind(ctx context.Context, userSub string, lookup place.Lookup) ([]CatalogPlace, bool, error) {
	rows, err := r.Places.Catalog(ctx, userSub, lookup)
	if err != nil {
		return nil, false, err
	}
	byID := make(map[string]CatalogPlace, len(rows))
	items := make([]place.Candidate, 0, len(rows))
	for _, row := range rows {
		id := row.ID.String()
		if _, ok := byID[id]; ok {
			continue
		}
		byID[id] = row
		item := place.Candidate{ID: id, Names: []string{row.Name.Original}, Country: string(row.CountryCode), Point: visitPoint(row.Geom)}
		for _, name := range []*string{row.Name.Ko, row.Name.Ja, row.Alias} {
			if name != nil {
				item.Names = append(item.Names, *name)
			}
		}
		for target, value := range map[*string]*string{&item.Phone: row.Phone, &item.GooglePlaceID: row.GooglePlaceID, &item.AreaCode: row.AreaCode} {
			if value != nil {
				*target = *value
			}
		}
		items = append(items, item)
	}
	matched, unique := place.FindCandidates(lookup, items)
	found := make([]CatalogPlace, 0, len(matched))
	for _, item := range matched {
		found = append(found, byID[item.ID])
	}
	return found, unique, nil
}

// visitCandidates는 확인함에 보일 후보이다. 장소 자료의 값만 담는다.
func visitCandidates(rows []CatalogPlace) []Candidate {
	var found []Candidate
	for _, row := range rows {
		confidence := .5
		if row.DistanceM != nil {
			confidence = min(1, place.SignalWeight(float64(*row.DistanceM), row.Category, row.InUse))
		}
		found = append(found, Candidate{Name: row.Name, Category: &row.Category, Address: row.Address, Geom: &row.Geom,
			CatalogID: &row.ID, Confidence: confidence})
	}
	return found
}

func visitSpan(in VisitInput) (time.Time, time.Time) {
	if in.LeftAt != nil {
		return in.ArrivedAt, *in.LeftAt
	}
	return in.ArrivedAt, in.ArrivedAt
}

// visitConfidence는 신호 하나의 신뢰도이다. 머문 시간을 보내지 않은 도착 신호는 기기가 기준을 확인한 것으로 본다.
func visitConfidence(in visitEvidence, spot *visitSpot) float64 {
	if in.confidence != nil {
		return *in.confidence
	}
	start, end := visitSpan(in.VisitInput)
	stay := end.Sub(start)
	switch in.Source {
	case VisitManual:
		return place.ManualConfidence
	case VisitPhoto:
		count := max(1, len(in.MediaIDs))
		if in.PhotoCount != nil {
			count = max(count, *in.PhotoCount)
		}
		return place.PhotoConfidence(count, stay)
	case VisitGeofence:
		category := ""
		if spot != nil {
			category = spot.category
		}
		if in.LeftAt != nil && stay < place.ArrivalDwell(category) {
			return visitWeakConfidence
		}
		return place.ArrivalConfidence
	case VisitCard:
		if in.LeftAt != nil && stay < visitCardStay {
			return visitWeakConfidence
		}
		return place.CardConfidence
	case VisitReceipt:
		return place.ReceiptNameConfidence // 전화번호로 정해졌는지는 영수증 작업만 안다
	}
	if in.Confidence != nil {
		return *in.Confidence
	}
	return visitTimelineConfidence
}

// visitTarget은 합칠 방문이다. 없으면 nil이다.
func (r *Recorder) visitTarget(ctx context.Context, userSub string, in visitEvidence, spot *visitSpot) (*Visit, error) {
	if in.into != nil {
		visit, err := r.Visits.LockVisit(ctx, userSub, *in.into)
		if err == nil {
			return &visit, nil
		}
		if !errors.Is(err, domain.ErrNotFound) {
			return nil, err
		}
	}
	start, end := visitSpan(in.VisitInput)
	query := MergeQuery{Geom: in.Geom, From: start.Add(-visitGap), To: end.Add(visitGap)}
	if spot != nil {
		query.PlaceID = &spot.id
		if query.Geom == nil {
			query.Geom = &spot.at
		}
	}
	if query.PlaceID == nil && query.Geom == nil {
		return nil, nil
	}
	visits, err := r.Signals.LockMergeTargets(ctx, userSub, query)
	if err != nil {
		return nil, err
	}
	visits = slices.DeleteFunc(visits, func(visit Visit) bool {
		from, to := visitSpan(VisitInput{ArrivedAt: visit.ArrivedAt, LeftAt: visit.LeftAt})
		return !place.SameVisit(from, to, start, end)
	})
	// 장소가 같은 방문을 먼저 쓰고, 없으면 장소를 정하지 못한 가까운 방문을 쓴다.
	for _, match := range []func(Visit) bool{
		func(visit Visit) bool { return spot != nil && visit.PlaceID != nil && *visit.PlaceID == spot.id },
		func(visit Visit) bool {
			if visit.Geom == nil || query.Geom == nil || visitPoint(*visit.Geom).MetersTo(visitPoint(*query.Geom)) > place.SignalMeters {
				return false
			}
			if visit.PlaceID == nil {
				return visit.State == VisitSuggested || spot == nil && in.Source != VisitManual
			}
			return spot == nil && slices.ContainsFunc(in.Candidates, func(item Candidate) bool { return visitSame(item.CatalogID, visit.PlaceID) })
		},
	} {
		if i := slices.IndexFunc(visits, match); i >= 0 {
			return &visits[i], nil
		}
	}
	return nil, nil
}

// visitNew는 새 방문이다. 타임라인의 좌표는 Google이 정한 값일 수 있어 시·군·구를 판정하지 않는다.
func (r *Recorder) visitNew(ctx context.Context, userSub string, in visitEvidence, spot *visitSpot) (Visit, error) {
	confidence := visitConfidence(in, spot)
	visit := Visit{ID: in.ID, TripID: in.TripID, DayID: in.dayID, CardID: in.CardID, Source: in.Source, ArrivedAt: in.ArrivedAt, LeftAt: in.LeftAt,
		Timezone: in.Timezone, VisitedOn: visitDate(in.ArrivedAt, in.Timezone), Geom: in.Geom, Confidence: &confidence,
		Visitors: visitPeople(nil, in.Visitors), Candidates: in.Candidates, Note: in.Note, DedupKey: in.DedupKey, CreatedBy: &userSub}
	if in.PlaceName != nil {
		visit.PlaceName = *in.PlaceName
	}
	if len(visit.Visitors) == 0 {
		visit.Visitors = []string{userSub}
	}
	at := in.Geom
	if in.Source == VisitTimeline {
		at = nil
	}
	if spot != nil {
		visitSetPlace(&visit, *spot)
		if visit.Geom == nil {
			visit.Geom = &spot.at
		}
		if at == nil {
			at = &spot.at
		}
	}
	if visit.AreaCode == nil && at != nil {
		area, err := r.Places.AreaAt(ctx, *at)
		if err != nil {
			return Visit{}, err
		}
		if area != nil {
			visit.AreaCode = &area.Code
			if visit.PlaceName == "" {
				visit.PlaceName = area.Name
			}
		}
	}
	visit.State = visitState(visit, in)
	return visit, nil
}

// visitState는 새 방문의 상태이다. 앱은 도착 신호와 일정 신호를 항상 suggested로 보내므로 두 신호는 신뢰도로 정한다.
func visitState(visit Visit, in visitEvidence) VisitState {
	if in.State != nil && (*in.State != VisitSuggested || in.Source != VisitGeofence && in.Source != VisitCard) {
		return *in.State
	}
	if in.Source == VisitManual || visitSettled(visit) {
		return VisitConfirmed
	}
	return VisitSuggested
}

// visitSettled는 확인 없이 확정할 수 있는 방문이다. 장소를 정하지 못했으면 신뢰도가 높아도 사람이 확인한다.
func visitSettled(visit Visit) bool {
	return visit.PlaceID != nil && visit.Confidence != nil && place.Confirmed(*visit.Confidence)
}

func visitSetPlace(visit *Visit, spot visitSpot) {
	visit.PlaceID, visit.PlaceName, visit.Candidates = &spot.id, spot.name, nil
	if spot.areaCode != nil {
		visit.AreaCode = spot.areaCode
	}
}

// visitMerge는 신호를 더한 방문이다. 사람이 제외한 방문은 직접 입력이 아니면 바꾸지 않는다.
func visitMerge(visit Visit, userSub string, in visitEvidence, spot *visitSpot) Visit {
	if visit.State == VisitRejected && in.Source != VisitManual {
		return visit
	}
	confidence := visitConfidence(in, spot)
	if visit.Confidence != nil {
		// 같은 사람이 같은 방법으로 보낸 신호는 서로 독립된 근거가 아니므로 신뢰도를 더하지 않는다.
		repeated := slices.Contains(visit.Visitors, userSub) &&
			(visit.Source == in.Source || in.Source == VisitCard && visitSame(visit.CardID, in.CardID))
		if repeated {
			confidence = max(confidence, *visit.Confidence)
		} else {
			confidence = place.CombineConfidence(confidence, *visit.Confidence)
		}
	}
	visit.Confidence = &confidence
	visit.Visitors = visitPeople(visit.Visitors, in.Visitors)
	start, end := visitSpan(in.VisitInput)
	visitExtend(&visit, start, end, in.LeftAt != nil)
	if spot != nil && visit.PlaceID == nil {
		visitSetPlace(&visit, *spot)
	}
	if visit.PlaceID == nil && len(visit.Candidates) == 0 {
		visit.Candidates = in.Candidates
	}
	if visit.PlaceID == nil && in.PlaceName != nil && (visit.PlaceName == "" || in.Source == VisitManual) {
		visit.PlaceName = *in.PlaceName
	}
	if visit.TripID == nil {
		visit.TripID = in.TripID
	}
	if visit.CardID == nil && (in.TripID == nil || visitSame(visit.TripID, in.TripID)) {
		visit.CardID = in.CardID
	}
	if visit.DayID == nil && visitSame(visit.TripID, in.TripID) {
		visit.DayID = in.dayID
	}
	if visit.Geom == nil {
		visit.Geom = in.Geom
	}
	if in.Note != nil {
		if visit.Note == nil {
			visit.Note = in.Note
		} else if !strings.Contains(*visit.Note, *in.Note) {
			note := *visit.Note + "\n" + *in.Note
			visit.Note = &note
		}
	}
	// 영수증의 키로 찾은 방문은 영수증을 거절할 때 지우므로, 다른 신호로 만든 방문에는 적지 않는다.
	if visit.DedupKey == nil && in.Source != VisitReceipt {
		visit.DedupKey = in.DedupKey
	}
	byPerson := in.Source == VisitManual || in.State != nil && *in.State == VisitConfirmed
	if byPerson || visit.State == VisitSuggested && visitSettled(visit) {
		visit.State = VisitConfirmed
	}
	return visit
}

// visitExtend는 방문의 시각을 신호까지 넓힌다. 사람이 적은 시각은 바꾸지 않는다.
func visitExtend(visit *Visit, start, end time.Time, left bool) {
	if visit.Source == VisitManual {
		return
	}
	_, last := visitSpan(VisitInput{ArrivedAt: visit.ArrivedAt, LeftAt: visit.LeftAt})
	if start.Before(visit.ArrivedAt) {
		visit.ArrivedAt = start
		visit.VisitedOn = visitDate(start, visit.Timezone)
	}
	if end.After(last) {
		last = end
	}
	if (visit.LeftAt != nil || left) && last.After(visit.ArrivedAt) && (visit.LeftAt == nil || !last.Equal(*visit.LeftAt)) {
		visit.LeftAt = &last
	}
}
