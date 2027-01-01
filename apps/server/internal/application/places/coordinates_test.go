package places

import (
	"context"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/place"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type visitSearch struct {
	calls int
	items []domain.Place
	err   error
}

func (s *visitSearch) SearchPlaces(context.Context, ports.PlaceSearchQuery) (ports.Page[domain.Place], error) {
	s.calls++
	return ports.Page[domain.Place]{Items: s.items}, s.err
}

func visitCard(n int, name string) CardPlace {
	return CardPlace{CardID: visitID(n), TripID: visitID(900), Version: 4, Title: "점심", PlaceName: &name, TripCountries: []string{"JP"}}
}

// visitExpired는 31일 전에 받은 Google 좌표가 있는 카드이다.
func visitExpired(n int, name string, now time.Time) CardPlace {
	card := visitCard(n, name)
	source, fetched, provider, id := CoordGoogle, now.Add(-31*24*time.Hour), "google_places", "google-1"
	card.Geom, card.CoordSource, card.CoordFetchedAt, card.ExternalProvider, card.ExternalPlaceID = &visitOdori, &source, &fetched, &provider, &id
	return card
}

func visitRunCoordinates(t *testing.T, w *visitWorld, search ports.PlacesPort) *Recorder {
	t.Helper()
	r := w.recorder(t, search)
	if err := r.JobHandlers()[TripCoordinatesJob](t.Context(), domain.OutboxJob{JobType: TripCoordinatesJob}); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestExpiredGoogleCoordinates(t *testing.T) {
	now := visitNoon.Add(6 * time.Hour)
	card := visitExpired(10, "大通カフェ", now)

	t.Run("stored place", func(t *testing.T) {
		w := newVisitWorld()
		row := w.add(1, "大通カフェ", place.Cafe, visitNorth(visitOdori, 30))
		w.cards = []CardPlace{card}
		search := &visitSearch{}
		visitRunCoordinates(t, w, search)
		if !w.stale.Equal(now.Add(-29*24*time.Hour)) || search.calls != 0 || len(w.saved) != 1 {
			t.Fatalf("stale before %s, google %d, saved %d", w.stale, search.calls, len(w.saved))
		}
		got := w.saved[0]
		if *got.Geom != row.Geom || *got.Source != CoordOverture || *got.PlaceID != row.ID || got.Expected != 4 {
			t.Fatal("stored coordinates were not used")
		}
		if len(w.jobs) != 1 || w.jobs[0].Type != CardLegsJob {
			t.Fatal("legs are not recalculated")
		}
	})
	t.Run("google again", func(t *testing.T) {
		w := newVisitWorld()
		w.cards = []CardPlace{card}
		fresh := visitNorth(visitOdori, 5)
		visitRunCoordinates(t, w, &visitSearch{items: []domain.Place{{ID: "other", Name: "大通カフェ", Geom: &visitSusukin}, {ID: "google-1", Name: "Odori", Geom: &fresh}}})
		got := w.saved[0]
		if *got.Geom != fresh || *got.Source != CoordGoogle || !got.FetchedAt.Equal(now) {
			t.Fatal("refreshed coordinates are wrong")
		}
	})
	for name, search := range map[string]ports.PlacesPort{
		"not found": &visitSearch{}, "quota": &visitSearch{err: ports.ErrQuotaExceeded}, "no google": nil,
	} {
		t.Run(name, func(t *testing.T) {
			w := newVisitWorld()
			w.cards = []CardPlace{card}
			visitRunCoordinates(t, w, search)
			if got := w.saved[0]; got.Geom != nil || got.Source != nil || !got.FetchedAt.Equal(*card.CoordFetchedAt) {
				t.Fatal("expired coordinates remain or the fetch time changed")
			}
		})
	}
}

func TestMissingCoordinates(t *testing.T) {
	now := visitNoon.Add(6 * time.Hour)
	t.Run("region name", func(t *testing.T) {
		w := newVisitWorld()
		row := w.add(1, "大通カフェ", place.Cafe, visitOdori)
		card := visitCard(10, "大通カフェ")
		card.TripRegions = []string{"札幌市中央区"}
		w.cards = []CardPlace{card}
		search := &visitSearch{}
		visitRunCoordinates(t, w, search)
		if search.calls != 0 || *w.saved[0].PlaceID != row.ID {
			t.Fatal("stored place was not used first")
		}
		// 같은 이름이 두 곳이면 정하지 않는다.
		w.add(2, "大通カフェ", place.Cafe, visitSusukin)
		w.saved = nil
		visitRunCoordinates(t, w, search)
		if search.calls != 1 || w.saved[0].Geom != nil || !w.saved[0].FetchedAt.Equal(now) {
			t.Fatal("ambiguous place was saved")
		}
	})
	t.Run("several regions", func(t *testing.T) {
		w := newVisitWorld()
		w.add(1, "大通カフェ", place.Cafe, visitOdori)
		card := visitCard(10, "大通カフェ")
		card.TripRegions = []string{"北海道", "札幌市中央区"}
		for i := range visitCardAreas + 1 { // 도도부현 이름에는 시·군·구가 모두 맞는다
			w.areas = append(w.areas, Area{Code: visitID(700 + i).String(), CountryCode: "JP", Name: "北海道"})
		}
		w.cards = []CardPlace{card}
		visitRunCoordinates(t, w, nil)
		if w.saved[0].Geom == nil {
			t.Fatal("the specific region was not used")
		}
	})
	t.Run("google then stored", func(t *testing.T) {
		w := newVisitWorld()
		row := w.add(1, "大通カフェ", place.Cafe, visitOdori)
		near := visitNorth(visitOdori, 20)
		w.cards = []CardPlace{visitCard(10, "大通カフェ")}
		visitRunCoordinates(t, w, &visitSearch{items: []domain.Place{{ID: "g", Name: "大通カフェ", Geom: &near}}})
		if got := w.saved[0]; *got.Source != CoordOverture || *got.PlaceID != row.ID || *got.Geom != row.Geom {
			t.Fatal("google coordinates were kept although a stored place exists")
		}
	})
	t.Run("far from the day", func(t *testing.T) {
		w := newVisitWorld()
		card := visitCard(10, "大通カフェ")
		card.Nearby = []domain.Point{{Lat: 26.2124, Lng: 127.6792}}
		w.cards = []CardPlace{card}
		visitRunCoordinates(t, w, &visitSearch{items: []domain.Place{{ID: "g", Name: "大通カフェ", Geom: &visitOdori}}})
		if w.saved[0].Geom != nil {
			t.Fatal("a place 2,000 km away was accepted")
		}
	})
	t.Run("recently searched", func(t *testing.T) {
		w := newVisitWorld()
		card := visitCard(10, "大通カフェ")
		yesterday := now.Add(-24 * time.Hour)
		card.CoordFetchedAt = &yesterday
		w.cards = []CardPlace{card}
		search := &visitSearch{}
		visitRunCoordinates(t, w, search)
		if search.calls != 0 || len(w.saved) != 0 {
			t.Fatal("the same search was repeated the next day")
		}
	})
}

func TestGoogleLookupLimit(t *testing.T) {
	w := newVisitWorld()
	for i := range 60 {
		w.cards = append(w.cards, visitCard(10+i, "大通カフェ"))
	}
	w.conflict[visitID(10)] = true // 그사이에 고친 카드가 있어도 나머지를 계속한다
	search := &visitSearch{}
	visitRunCoordinates(t, w, search)
	if search.calls != MaxGoogleLookups || len(w.saved) != MaxGoogleLookups-1 {
		t.Fatalf("google %d, saved %d", search.calls, len(w.saved))
	}
	// 한도를 넘으면 바로 멈추고, 묻지 못한 카드에는 찾아봤다는 표시를 하지 않는다.
	w.saved = nil
	search = &visitSearch{err: ports.ErrQuotaExceeded}
	visitRunCoordinates(t, w, search)
	if search.calls != 1 || len(w.saved) != 0 {
		t.Fatalf("google %d, saved %d", search.calls, len(w.saved))
	}
	search = &visitSearch{err: domain.ErrProviderUnavailable}
	visitRunCoordinates(t, w, search)
	if search.calls != visitGoogleFailures || len(w.saved) != 0 {
		t.Fatalf("google %d, saved %d", search.calls, len(w.saved))
	}
}
