package places

import (
	"errors"
	"slices"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

func visitsNewInput() VisitInput {
	return VisitInput{ID: placesTestID(), Source: VisitManual, PlaceName: placesPtr("가게"), ArrivedAt: placesNow, Timezone: "Asia/Tokyo"}
}

func TestVisitsCreateOutcomes(t *testing.T) {
	visit := Visit{ID: placesTestID()}
	for name, test := range map[string]struct {
		recorded Recorded
		want     error
	}{
		"새 방문": {Recorded{OutcomeCreated, &visit}, nil}, "합침": {Recorded{OutcomeMerged, &visit}, nil}, "이미 있음": {Recorded{OutcomeDuplicate, &visit}, nil},
		"지운 방문": {Recorded{OutcomeDuplicate, nil}, domain.ErrAlreadyExists}, "구역 안": {Recorded{OutcomePrivate, nil}, ErrPrivateZone},
	} {
		fake := newPlacesFake()
		var signal Signal
		fake.recorded = func(in Signal) (Recorded, error) { signal = in; return test.recorded, nil }
		in := visitsNewInput()
		in.Visitors = []string{placesPartner, placesMe, placesPartner}
		got, err := placesService(t, fake, nil).CreateVisit(t.Context(), placesMe, in)
		if !errors.Is(err, test.want) || test.want == nil && got.ID != visit.ID {
			t.Errorf("%s: %+v %v", name, got, err)
		}
		if signal.ID != in.ID || !slices.Equal(signal.Visitors, []string{placesMe, placesPartner}) {
			t.Errorf("%s: 신호 %+v", name, signal)
		}
	}
	if !errors.Is(ErrPrivateZone, domain.ErrValidation) {
		t.Fatal("구역 안의 신호는 400이어야 함")
	}
}

func TestVisitsCreateValidation(t *testing.T) {
	fake := newPlacesFake()
	fake.recorded = func(Signal) (Recorded, error) { t.Error("잘못된 방문을 저장함"); return Recorded{}, nil }
	service := placesService(t, fake, nil)
	for name, change := range map[string]func(*VisitInput){
		"번호": func(in *VisitInput) { in.ID = domain.ID{} }, "출처": func(in *VisitInput) { in.Source = "x" }, "상태": func(in *VisitInput) { in.State = placesPtr(VisitState("x")) },
		"시각": func(in *VisitInput) { in.ArrivedAt = time.Time{} }, "떠난 시각": func(in *VisitInput) { in.LeftAt = placesPtr(placesNow.Add(-time.Minute)) },
		"시간대": func(in *VisitInput) { in.Timezone = "Mars/Base" }, "빈 시간대": func(in *VisitInput) { in.Timezone = "" }, "신뢰도": func(in *VisitInput) { in.Confidence = placesPtr(1.1) },
		"사진 수": func(in *VisitInput) { in.PhotoCount = placesPtr(-1) }, "장소": func(in *VisitInput) { in.PlaceName = nil }, "좌표": func(in *VisitInput) { in.Geom = &domain.Point{} },
		"사람": func(in *VisitInput) { in.Visitors = []string{""} },
	} {
		in := visitsNewInput()
		change(&in)
		if _, err := service.CreateVisit(t.Context(), placesMe, in); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestVisitsPatch(t *testing.T) {
	fake, id, day, card, trip, target := newPlacesFake(), placesTestID(), placesTestID(), placesTestID(), placesTestID(), placesTestID()
	fake.places[target] = SavedPlace{ID: target, Name: Name{Original: "새 가게"}, AreaCode: placesPtr("01102")}
	fake.visits[id] = Visit{ID: id, PlaceName: "옛 가게", State: VisitSuggested, ArrivedAt: time.Date(2027, 1, 1, 14, 0, 0, 0, time.UTC), Timezone: "Asia/Tokyo",
		VisitedOn: "2027-01-01", TripID: &trip, DayID: &day, CardID: &card, Candidates: []Candidate{{}}, Visitors: []string{placesMe}, Version: 3}
	service := placesService(t, fake, nil)
	patch := func(in VisitPatch) (Visit, error) { return service.PatchVisit(t.Context(), placesMe, id, in) }

	if _, err := patch(VisitPatch{Version: 2}); !errors.Is(err, domain.ErrVersionConflict) {
		t.Fatal(err)
	}
	got, err := patch(VisitPatch{Version: 3, PlaceID: placesSet(target), State: placesPtr(VisitConfirmed)})
	if err != nil || got.PlaceName != "새 가게" || *got.AreaCode != "01102" || got.Candidates != nil || *got.DayID != day || got.Version != 4 {
		t.Fatalf("%+v %v", got, err)
	}
	// 현지 날짜가 바뀌면 여행 날짜를 다시 정한다. 15시 UTC는 일본에서 다음 날이다.
	got, err = patch(VisitPatch{Version: 4, ArrivedAt: placesPtr(time.Date(2027, 1, 1, 15, 0, 0, 0, time.UTC))})
	if err != nil || got.VisitedOn != "2027-01-02" || got.DayID != nil || got.CardID == nil {
		t.Fatalf("%+v %v", got, err)
	}
	got, err = patch(VisitPatch{Version: 5, TripID: ports.PatchField[domain.ID]{Set: true}, PlaceID: ports.PatchField[domain.ID]{Set: true}})
	if err != nil || got.TripID != nil || got.CardID != nil || got.PlaceID != nil || got.PlaceName != "새 가게" {
		t.Fatalf("%+v %v", got, err)
	}
	for name, in := range map[string]VisitPatch{
		"없는 장소": {PlaceID: placesSet(placesTestID())}, "떠난 시각": {LeftAt: placesSet(placesNow.Add(-24 * time.Hour))},
		"빈 사람": {Visitors: &[]string{}}, "상태": {State: placesPtr(VisitState("x"))},
	} {
		in.Version = 6
		if _, err := patch(in); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if got := fake.visits[id].Version; got != 6 {
		t.Fatalf("실패한 수정이 저장됨: %d", got)
	}
}

// 휴대폰의 좌표로 정한 시·군·구는 장소를 바꿔도 남긴다.
func TestVisitsKeepMeasuredArea(t *testing.T) {
	fake, id, target := newPlacesFake(), placesTestID(), placesTestID()
	fake.places[target] = SavedPlace{ID: target, AreaCode: placesPtr("01102")}
	fake.visits[id] = Visit{ID: id, ArrivedAt: placesNow, Timezone: "Asia/Tokyo", Geom: &placesSapporo, AreaCode: placesPtr("01101"), Visitors: []string{placesMe}, Version: 1}
	got, err := placesService(t, fake, nil).PatchVisit(t.Context(), placesMe, id, VisitPatch{Version: 1, PlaceID: placesSet(target)})
	if err != nil || *got.AreaCode != "01101" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestVisitsRate(t *testing.T) {
	fake, id := newPlacesFake(), placesTestID()
	fake.visits[id] = Visit{ID: id, Version: 1, Ratings: []Rating{{UserSub: placesPartner, Stars: placesPtr(2)}}}
	service := placesService(t, fake, nil)
	got, err := service.RateVisit(t.Context(), placesMe, id, Rating{UserSub: placesPartner, Stars: placesPtr(5), Again: placesPtr(1)})
	if err != nil || got.Version != 2 || len(got.Ratings) != 2 || *got.Ratings[0].Stars != 2 || got.Ratings[1].UserSub != placesMe {
		t.Fatalf("%+v %v", got, err)
	}
	for _, rating := range []Rating{{Stars: placesPtr(0)}, {Stars: placesPtr(6)}, {Again: placesPtr(2)}, {Again: placesPtr(-2)}} {
		if _, err := service.RateVisit(t.Context(), placesMe, id, rating); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%+v: %v", rating, err)
		}
	}
	if _, err := service.RateVisit(t.Context(), placesMe, placesTestID(), Rating{}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestVisitsDishVerdict(t *testing.T) {
	fake, id := newPlacesFake(), placesTestID()
	fake.dishes[id] = Dish{ID: id, Name: "라멘", LikedBy: []string{placesPartner}, Version: 1}
	service := placesService(t, fake, nil)
	version := 1
	for _, step := range []struct {
		verdict         ports.PatchField[int]
		liked, disliked []string
	}{
		{placesSet(1), []string{placesMe, placesPartner}, []string{}},
		{placesSet(-1), []string{placesPartner}, []string{placesMe}},
		{ports.PatchField[int]{}, []string{placesPartner}, []string{placesMe}}, // 생략하면 그대로 둔다
		{ports.PatchField[int]{Set: true}, []string{placesPartner}, []string{}},
		{placesSet(0), []string{placesPartner}, []string{}},
	} {
		got, err := service.PatchDish(t.Context(), placesMe, id, DishPatch{Version: version, Verdict: step.verdict})
		if err != nil || !slices.Equal(got.LikedBy, step.liked) || !slices.Equal(got.DislikedBy, step.disliked) {
			t.Fatalf("%+v: %+v %v", step, got, err)
		}
		version = got.Version
	}
	if _, err := service.PatchDish(t.Context(), placesMe, id, DishPatch{Version: version, Verdict: placesSet(2)}); !errors.Is(err, domain.ErrValidation) {
		t.Fatal(err)
	}
	if _, err := service.PatchDish(t.Context(), placesMe, id, DishPatch{Version: 1}); !errors.Is(err, domain.ErrVersionConflict) {
		t.Fatal(err)
	}
}

func TestVisitsAddDish(t *testing.T) {
	fake, visit := newPlacesFake(), placesTestID()
	fake.visits[visit] = Visit{ID: visit}
	service := placesService(t, fake, nil)
	in := DishInput{ID: placesTestID(), Name: "라멘", Price: &money.Money{Minor: 900, Currency: "JPY"}}
	if got, err := service.AddDish(t.Context(), placesMe, visit, in); err != nil || got.VisitID != visit || got.Price.Minor != 900 {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := service.AddDish(t.Context(), placesMe, placesTestID(), in); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal(err)
	}
	in.Price.Minor = -1
	if _, err := service.AddDish(t.Context(), placesMe, visit, in); !errors.Is(err, domain.ErrValidation) {
		t.Fatal(err)
	}
}

func TestVisitsListPeriod(t *testing.T) {
	service := placesService(t, newPlacesFake(), nil)
	for _, query := range []VisitQuery{
		{From: placesPtr(domain.Date("2027-02-01")), To: placesPtr(domain.Date("2027-01-01"))}, {From: placesPtr(domain.Date("x"))}, {State: placesPtr(VisitState("x"))},
	} {
		if _, err := service.ListVisits(t.Context(), placesMe, query); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%+v: %v", query, err)
		}
	}
}
