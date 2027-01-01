package places

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/place"
)

func visitRun(t *testing.T, r *Recorder, kind string, payload any) {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	owner := "sub-a"
	if err := r.JobHandlers()[kind](t.Context(), domain.OutboxJob{JobType: kind, Payload: raw, OwnerSub: &owner}); err != nil {
		t.Fatalf("%s: %v", kind, err)
	}
}

func visitRunCluster(t *testing.T, w *visitWorld) {
	t.Helper()
	visitRun(t, w.recorder(t, nil), VisitClusterJob, ClusterPayload{Day: "2026-12-20"})
}

func (w *visitWorld) shoot(n int, at domain.Point, minutes ...int) {
	for i, minute := range minutes {
		w.sources.Photos = append(w.sources.Photos, PhotoSample{MediaID: visitID(n + i), TakenAt: visitNoon.Add(time.Duration(minute) * time.Minute), At: at})
	}
}

// 사진 3장과 도착 신호는 들어온 순서와 관계없이 신뢰도 0.94의 확정 방문 하나가 된다.
func TestPhotosAndArrivalBecomeOneVisit(t *testing.T) {
	for _, arrivalFirst := range []bool{true, false} {
		for _, neighbor := range []bool{true, false} { // 이웃 가게가 있으면 사진만으로는 장소를 정하지 못한다
			w := newVisitWorld()
			cafe := w.add(1, "大通カフェ", place.Cafe, visitOdori)
			if neighbor {
				w.add(2, "大通書店", place.Shopping, visitNorth(visitOdori, 60))
			}
			w.shoot(200, visitNorth(visitOdori, 15), 0, 10, 20)
			arrive := func() {
				in := visitSignal(100, VisitGeofence, visitNorth(visitOdori, 10), visitNoon.Add(-5*time.Minute), 30*time.Minute)
				in.PlaceID = &cafe.ID
				if _, err := w.recorder(t, nil).RecordVisit(t.Context(), "sub-a", Signal{VisitInput: in}); err != nil {
					t.Fatal(err)
				}
			}
			if arrivalFirst {
				arrive()
				visitRunCluster(t, w)
			} else {
				visitRunCluster(t, w)
				if visit := w.only(t); visit.State != VisitSuggested || neighbor != (len(visit.Candidates) == 2) {
					t.Fatalf("photos only: %s, candidates %d", visit.State, len(visit.Candidates))
				}
				arrive()
			}
			visit := w.only(t)
			visitNear(t, visit.Confidence, .94)
			if visit.State != VisitConfirmed || !visitSame(visit.PlaceID, &cafe.ID) || len(visit.Candidates) != 0 {
				t.Fatalf("arrivalFirst %t, neighbor %t: %s", arrivalFirst, neighbor, visit.State)
			}
			// 작업을 다시 실행해도 방문과 version이 그대로이다.
			visitRunCluster(t, w)
			if again := w.only(t); again.Version != visit.Version || *again.Confidence != *visit.Confidence {
				t.Fatalf("second run changed version %d to %d", visit.Version, again.Version)
			}
		}
	}
}

func TestLaterPhotosRegradeVisit(t *testing.T) {
	w := newVisitWorld()
	w.add(1, "大通公園", place.Park, visitOdori)
	w.shoot(200, visitOdori, 0)
	visitRunCluster(t, w)
	first := w.only(t)
	visitNear(t, first.Confidence, .4)
	w.shoot(201, visitOdori, 5)
	visitRunCluster(t, w)
	visitNear(t, w.only(t).Confidence, .6)
	// 먼저 찍은 사진이 나중에 올라와도 같은 방문에 더한다.
	w.shoot(202, visitOdori, -15)
	visitRunCluster(t, w)
	visit := w.only(t)
	visitNear(t, visit.Confidence, .8)
	if visit.ID != first.ID || visit.State != VisitSuggested || !visit.ArrivedAt.Equal(visitNoon.Add(-15*time.Minute)) {
		t.Fatalf("visit = %s, %s", visit.State, visit.ArrivedAt)
	}
	for _, photo := range w.sources.Photos {
		if !visitSame(photo.VisitID, &visit.ID) {
			t.Fatal("photo is not linked")
		}
	}
	// 사람이 지운 방문은 같은 사진으로 다시 만들지 않는다.
	w.remove(visit.ID)
	w.shoot(203, visitOdori, 12)
	visitRunCluster(t, w)
	if len(w.visits) != 0 {
		t.Fatal("deleted visit came back")
	}
}

func TestClusterNeedsPlaceForFewPhotos(t *testing.T) {
	w := newVisitWorld()
	w.shoot(200, visitOdori, 0, 20)
	visitRunCluster(t, w)
	if len(w.visits) != 0 {
		t.Fatal("two photos without a place became a visit")
	}
	w.shoot(202, visitOdori, 30)
	visitRunCluster(t, w)
	if visit := w.only(t); visit.PlaceID != nil || visit.PlaceName != "札幌市中央区" || visit.State != VisitSuggested {
		t.Fatalf("visit = %s", visit.State)
	}
}

func TestReceiptDecidesClusterPlace(t *testing.T) {
	w := newVisitWorld()
	w.add(1, "大通書店", place.Shopping, visitOdori)
	ramen := w.add(2, "すすきのラーメン", place.Restaurant, visitNorth(visitOdori, 80))
	w.shoot(200, visitNorth(visitOdori, 20), 0, 10, 20)
	w.sources.Photos[1].Food = true
	// 묶음이 끝나고 85분 뒤의 영수증. 시·군·구를 몰라 영수증만으로는 장소를 찾지 못한다.
	visitAddReceipt(w, 400, visitNoon.Add(105*time.Minute), visitText("すすきのラーメン"))
	visitRunReceipt(t, w, 400)
	if len(w.visits) != 0 || len(w.jobs) != 1 || w.jobs[0].Type != VisitClusterJob {
		t.Fatalf("receipt job: visits %d, jobs %d", len(w.visits), len(w.jobs))
	}
	visitRunCluster(t, w)
	visit := w.only(t)
	visitNear(t, visit.Confidence, place.CombineConfidence(.8, .7))
	transaction := w.ledger[visitID(1400)]
	if !visitSame(visit.PlaceID, &ramen.ID) || visit.State != VisitConfirmed || !visitSame(transaction.VisitID, &visit.ID) || !visitSame(transaction.PlaceID, &ramen.ID) {
		t.Fatalf("visit = %s", visit.State)
	}
	if len(transaction.MediaIDs) != 0 {
		t.Fatal("food photo taken 95 minutes before was attached")
	}
	visitRunCluster(t, w)
	if again := w.only(t); again.Version != visit.Version || w.patches != 1 {
		t.Fatalf("second run: version %d, patches %d", again.Version, w.patches)
	}

	// 91분 떨어진 영수증은 쓰지 않는다.
	w = newVisitWorld()
	w.add(2, "すすきのラーメン", place.Restaurant, visitOdori)
	w.shoot(200, visitOdori, 0, 10, 20)
	visitAddReceipt(w, 400, visitNoon.Add(111*time.Minute), visitText("すすきのラーメン"))
	visitRunCluster(t, w)
	visitNear(t, w.only(t).Confidence, .8)
	if w.patches != 0 {
		t.Fatal("distant receipt was linked")
	}
}

// 사진 방문을 먼저 만든 뒤 영수증을 확정하면 그 방문의 장소가 정해지고 음식 사진이 거래에 붙는다.
func TestReceiptAfterPhotos(t *testing.T) {
	w := newVisitWorld()
	w.add(1, "大通書店", place.Shopping, visitOdori)
	ramen := w.add(2, "すすきのラーメン", place.Restaurant, visitNorth(visitOdori, 80))
	w.shoot(200, visitNorth(visitOdori, 20), 0, 10, 20)
	w.sources.Photos[1].Food = true
	visitRunCluster(t, w)
	first := w.only(t)
	visitAddReceipt(w, 400, visitNoon.Add(25*time.Minute), visitText("すすきのラーメン"))
	visitRunReceipt(t, w, 400)
	visitRunCluster(t, w)
	visit := w.only(t)
	if visit.ID != first.ID || !visitSame(visit.PlaceID, &ramen.ID) || visit.State != VisitConfirmed {
		t.Fatalf("visit = %s", visit.State)
	}
	if got := w.ledger[visitID(1400)].MediaIDs; !slices.Equal(got, []domain.ID{visitID(201)}) {
		t.Fatalf("media = %v", got)
	}
}

func TestCardStay(t *testing.T) {
	w := newVisitWorld()
	museum := w.add(1, "札幌市資料館", place.Museum, visitOdori)
	stop := CardStop{CardID: visitID(300), TripID: visitID(301), DayID: new(domain.ID), PlaceID: &museum.ID, At: visitOdori, StartAt: &visitNoon}
	*stop.DayID = visitID(302)
	w.sources.Stops = []CardStop{stop}
	track := func(at domain.Point, minutes ...int) {
		for _, minute := range minutes {
			w.sources.Points = append(w.sources.Points, LocationPoint{RecordedAt: visitNoon.Add(time.Duration(minute) * time.Minute), At: at, Source: PointFused})
		}
	}
	track(visitOdori, -30, -25)
	track(visitSusukin, -24) // 벗어났다가 돌아오면 이어진 시간으로 보지 않는다
	track(visitOdori, -23, -15)
	visitRunCluster(t, w)
	if len(w.visits) != 0 {
		t.Fatal("8 minutes became a visit")
	}
	track(visitNorth(visitOdori, 100), -13)
	visitRunCluster(t, w)
	visit := w.only(t)
	visitNear(t, visit.Confidence, .9)
	if visit.State != VisitConfirmed || visit.Source != VisitCard || !visitSame(visit.CardID, &stop.CardID) || !visitSame(visit.DayID, stop.DayID) ||
		!visit.ArrivedAt.Equal(visitNoon.Add(-23*time.Minute)) || !visit.LeftAt.Equal(visitNoon.Add(-13*time.Minute)) {
		t.Fatalf("visit = %s, %s", visit.State, visit.ArrivedAt)
	}
	visitRunCluster(t, w)
	if again := w.only(t); again.Version != visit.Version {
		t.Fatal("second run changed the visit")
	}
}

func TestJobPayloads(t *testing.T) {
	handlers := newVisitWorld().recorder(t, nil).JobHandlers()
	for _, kind := range []string{VisitReceiptJob, VisitClusterJob, TripCoordinatesJob, CardLegsJob} {
		if handlers[kind] == nil {
			t.Errorf("%s is not registered", kind)
		}
	}
	owner := "sub-a"
	for name, job := range map[string]domain.OutboxJob{
		"no owner": {JobType: VisitClusterJob, Payload: json.RawMessage(`{"day":"2026-12-20"}`)},
		"bad day":  {JobType: VisitClusterJob, Payload: json.RawMessage(`{"day":"20261220"}`), OwnerSub: &owner},
		"bad json": {JobType: VisitReceiptJob, Payload: json.RawMessage(`[]`), OwnerSub: &owner},
		"bad trip": {JobType: CardLegsJob, Payload: json.RawMessage(`{"trip_id":"1"}`)},
	} {
		if err := handlers[job.JobType](t.Context(), job); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// 구역의 경계에서 찍은 사진은 밖에서 찍은 것만 묶는다.
func TestClusterDropsPrivatePhotos(t *testing.T) {
	w := newVisitWorld()
	w.zones = []Zone{{ID: visitID(1), UserSub: "sub-a", Geom: visitHidden, RadiusM: 200}}
	w.shoot(200, visitNorth(visitHidden, 190), 0)
	w.shoot(201, visitNorth(visitHidden, 230), 5, 15, 25)
	visitRunCluster(t, w)
	visit := w.only(t)
	if w.sources.Photos[0].VisitID != nil || !visit.ArrivedAt.Equal(visitNoon.Add(5*time.Minute)) {
		t.Fatal("a photo taken in the private zone was used")
	}
	for _, photo := range w.sources.Photos[1:] {
		if !visitSame(photo.VisitID, &visit.ID) {
			t.Fatal("photo is not linked")
		}
	}
}
