package discover

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/discover"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/place"
)

func ptr[T any](value T) *T { return &value }

func placeID(n byte) domain.ID { return domain.ID{15: n} }

func TestWeekendRows(t *testing.T) {
	areas := func(from byte, count int) []app.SavedArea {
		list := make([]app.SavedArea, count)
		for i := range list {
			list[i] = app.SavedArea{ID: placeID(from + byte(i)), AreaCode: string(rune('a' + i)), Score: .5, Reasons: []place.Reason{{Code: place.ReasonNewArea, Params: map[string]string{}}}}
		}
		return list
	}
	seen := map[int]bool{}
	for nights := range 2 {
		want := app.SavedWeekend{Saturday: "2027-01-02", Nights: nights, Areas: areas(1, 5), Excluded: areas(10, 10), ComputedAt: time.Unix(0, 0)}
		want.Areas[0].PlaceIDs = []domain.ID{placeID(30), placeID(31), placeID(32)}
		rows, err := weekendRows(want)
		if err != nil || len(rows) != 18 {
			t.Fatal(err, len(rows))
		}
		for _, row := range rows {
			if seen[row.rank] || row.rank > 32767 {
				t.Errorf("순번 %d가 겹치거나 smallint를 넘음", row.rank)
			}
			seen[row.rank] = true
			if row.area == nil || (row.rank%10 == 0) != (row.placeID == nil) {
				t.Errorf("순번 %d의 지역이나 장소가 다름", row.rank)
			}
		}
		got := app.SavedWeekend{Saturday: want.Saturday, Nights: nights, ComputedAt: want.ComputedAt}
		readWeekend(&got, rows)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("저장한 계획과 다름: %v", got.Saturday)
		}
	}
	if !seen[10] || !seen[11] || !seen[510] || !seen[10010] || !seen[10510] {
		t.Error("정한 순번이 아님")
	}
	for _, plan := range []app.SavedWeekend{{Nights: 2}, {Areas: areas(1, 51)}, {Areas: []app.SavedArea{{PlaceIDs: make([]domain.ID, 10)}}}} {
		if _, err := weekendRows(plan); err == nil {
			t.Error("순번이 겹치는 계획을 받아들임")
		}
	}
}

func TestReasonsRoundTrip(t *testing.T) {
	want := []place.Reason{{Code: place.ReasonNear, Params: map[string]string{"min": "8", "mode": "walk"}}}
	raw, err := encodeReasons(want)
	if err != nil || raw != `[{"code":"near","params":{"min":"8","mode":"walk"}}]` {
		t.Fatal(raw, err)
	}
	if got, err := decodeReasons([]byte(raw)); err != nil || !reflect.DeepEqual(got, want) {
		t.Error(err)
	}
	if raw, _ = encodeReasons(nil); raw != "[]" {
		t.Error("이유가 없으면 빈 배열이어야 함", raw)
	}
}

// Google과 카카오에서 받은 좌표는 카드와 장소 어느 쪽에서도 알림 구역이 되지 않는다.
func TestCardFence(t *testing.T) {
	spot := func(lat float64, source, provider string) located {
		return located{lat: &lat, lng: ptr(141.0), source: source, provider: provider, meters: ptr(int(lat))}
	}
	none := located{}
	for name, tc := range map[string]struct {
		card, linked located
		lat          float64
		ok           bool
	}{
		"직접 찍은 핀":           {spot(1, "user", ""), none, 1, true},
		"Google":            {spot(1, "google", "google"), none, 0, false},
		"Google 검색":         {spot(1, "user", "google_places"), none, 0, false},
		"카카오":               {spot(1, "user", "kakao"), none, 0, false},
		"출처 모름":             {spot(1, "", ""), none, 0, false},
		"Google 카드에 연결된 장소": {spot(1, "google", "google_places"), spot(2, "overture", ""), 2, true},
		"좌표 없는 카드에 연결된 장소": {none, spot(2, "osm", ""), 2, true},
		"좌표 없음": {none, none, 0, false},
		"직접 찍은 핀이 연결한 장소보다 우선": {spot(1, "user", ""), spot(2, "overture", ""), 1, true},
	} {
		got, ok := cardFence(app.GeofenceCandidate{}, tc.card, tc.linked)
		if ok != tc.ok || got.Geom.Lat != tc.lat || got.DistanceM != int(tc.lat) {
			t.Errorf("%s: %t %f", name, ok, got.Geom.Lat)
		}
	}
}

func TestNearestFences(t *testing.T) {
	got := nearestFences([]app.GeofenceCandidate{{DistanceM: 3}, {DistanceM: 1}, {DistanceM: 2}}, 2)
	if len(got) != 2 || got[0].DistanceM != 1 || got[1].DistanceM != 2 {
		t.Error("가까운 순서가 아님")
	}
}

// 거래를 더하는 조회는 상대의 비공개 거래를 세지 않는다.
func TestSpendingIsVisible(t *testing.T) {
	for name, sql := range map[string]string{"예산": budgetSQL, "방문 지역": visitedSQL} {
		if strings.Count(sql, "ledger_transactions t") != strings.Count(sql, kit.VisibleClause("t", 1)) {
			t.Errorf("%s: 공개 범위를 확인하지 않음", name)
		}
	}
}
