package places

import (
	"errors"
	"slices"
	"strings"
	"testing"

	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// 구역은 집의 위치를 드러내므로 모든 문장이 만든 사람으로 제한해야 한다.
func TestZonesOnlyOwner(t *testing.T) {
	db := &placesRecorder{}
	s := Store{db}
	_, _ = s.Zones(t.Context(), "me")
	_ = s.DeleteZone(t.Context(), "me", placesSQLID())
	_, _ = s.InZones(t.Context(), "me", []domain.Point{{Lat: 1.5, Lng: 2.5}})
	for _, sent := range db.sent {
		if !strings.Contains(sent.sql, "user_sub=$") || !slices.ContainsFunc(sent.args, func(arg any) bool { return arg == "me" }) {
			t.Errorf("만든 사람을 확인하지 않음: %s", sent.sql)
		}
	}
	if len(db.sent) != 3 || !strings.Contains(db.sent[2].sql, "ST_DWithin(z.geom,") || !strings.HasSuffix(db.sent[2].sql, "ORDER BY h.n") {
		t.Fatal("문장이 다름")
	}
	if lng, ok := db.sent[2].args[1].([]float64); !ok || lng[0] != 2.5 {
		t.Fatalf("경도를 먼저 보내야 함: %v", db.sent[2].args)
	}
}

func TestZonesRejectsIncompleteResult(t *testing.T) {
	if _, err := (Store{&placesRecorder{}}).InZones(t.Context(), "me", make([]domain.Point, 2)); err == nil {
		t.Fatal("결과가 모자라면 구역 밖으로 보아서는 안 됨")
	}
	if _, err := (Store{&placesRecorder{}}).InsertZone(t.Context(), "me", app.ZoneInput{}); !errors.Is(err, domain.ErrValidation) {
		t.Fatal(err)
	}
}
