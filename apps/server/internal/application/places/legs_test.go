package places

import (
	"testing"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

func TestCardLegs(t *testing.T) {
	w := newVisitWorld()
	first, second := visitID(801), visitID(802)
	stop := func(n int, day *domain.ID, at domain.Point) CardStop {
		return CardStop{CardID: visitID(n), TripID: visitID(900), DayID: day, At: at}
	}
	w.stops = []CardStop{stop(1, &first, visitOdori), stop(2, &first, visitNorth(visitOdori, 800)), stop(3, &first, visitNorth(visitOdori, 10_800)),
		stop(4, &second, visitOdori), stop(5, &second, visitOdori), stop(6, nil, visitOdori), stop(7, nil, visitSusukin)}
	visitRun(t, w.recorder(t, nil), CardLegsJob, LegsPayload{TripID: visitID(900)})
	want := []Leg{
		{FromCardID: visitID(1), ToCardID: visitID(2), Mode: "walk", Minutes: 14, DistanceM: 800},   // 800×1.35÷80 = 13.5
		{FromCardID: visitID(2), ToCardID: visitID(3), Mode: "car", Minutes: 25, DistanceM: 10_000}, // 5km 시내 16.2 + 5km 교외 8.1
		{FromCardID: visitID(4), ToCardID: visitID(5), Mode: "walk", Minutes: 1},
	}
	if len(w.legs) != len(want) {
		t.Fatalf("legs = %+v", w.legs)
	}
	for i := range want {
		if w.legs[i] != want[i] {
			t.Errorf("leg %d = %+v, want %+v", i, w.legs[i], want[i])
		}
	}
}

func TestDriveMinutesGrow(t *testing.T) {
	previous := 0.0
	for meters := 500.0; meters <= 300_000; meters += 500 {
		minutes := visitDriveMinutes(meters)
		if minutes <= previous {
			t.Fatalf("%.0fm takes %.1f minutes, shorter than %.1f", meters, minutes, previous)
		}
		previous = minutes
	}
}
