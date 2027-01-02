package syncer

import (
	"maps"
	"strings"
	"testing"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/syncer"
)

func TestEveryEntityHasReader(t *testing.T) {
	if got, want := len(sources), len(app.Entities()); got != want {
		t.Fatalf("%d readers for %d entities", got, want)
	}
	for _, entity := range app.Entities() {
		if _, ok := sources[entity]; !ok {
			t.Errorf("%s has no reader", entity)
		}
	}
}

// 휴지통, 부모 여행, 공개 범위 조건은 키와 본문의 조회에 똑같이 들어 있어야 한다.
func TestReadersFilterRows(t *testing.T) {
	conditions := map[app.Entity][]string{
		app.Trip:              {"r.deleted_at IS NULL"},
		app.TripDay:           {"t.deleted_at IS NULL"},
		app.PlanCard:          {"r.deleted_at IS NULL", "t.deleted_at IS NULL"},
		app.Checklist:         {"r.deleted_at IS NULL", "t.deleted_at IS NULL"},
		app.ChecklistTemplate: nil,
		app.Media:             {"r.deleted_at IS NULL", "t.deleted_at IS NULL", "LEFT JOIN trips"},
		app.UserSettings:      {kit.VisibleClause("r", 2)},
		app.Notification:      {kit.VisibleClause("r", 2)},
		app.HouseholdSettings: nil,
		app.Account:           {kit.VisibleClause("r", 2)},
		app.Category:          nil,
		app.Merchant:          nil,
		app.CategoryRule:      nil,
		app.Budget:            {kit.VisibleClause("r", 2), "t.deleted_at IS NULL", "LEFT JOIN trips"},
		app.Transaction:       {kit.VisibleClause("r", 2), "r.deleted_at IS NULL"},
		app.ReceiptScan:       {kit.VisibleClause("r", 2), "r.deleted_at IS NULL"},
		app.Receipt:           {kit.VisibleClause("r", 2), "r.deleted_at IS NULL"},
		app.Place:             {"r.in_use", "r.merged_into IS NULL"},
		app.PlaceProfile:      nil,
		app.Visit:             {"r.deleted_at IS NULL"},
		app.VisitDish:         {"JOIN place_visits v ON v.id=r.visit_id", "v.deleted_at IS NULL"},
		app.WishPlace:         {"r.deleted_at IS NULL"},
		app.PrivateZone:       {kit.VisibleClause("r", 2)},
		app.Album:             {"t.deleted_at IS NULL", "LEFT JOIN trips"},
		app.Track:             {"p.deleted_at IS NULL", "JOIN trips p"},
		app.RecurringRule:     {kit.VisibleClause("r", 2)},
		app.CardStatement:     {kit.VisibleClause("r", 2)},
		app.Capture:           {kit.VisibleClause("r", 2)},
		app.CaptureRule:       nil,
		app.SavingsGoal:       {kit.VisibleClause("r", 2), "NULL::text AS visible_to FROM savings_goals"},
	}
	for entity, source := range maps.All(sources) {
		if _, ok := conditions[entity]; !ok {
			t.Errorf("%s: no expected conditions", entity)
		}
		first, firstArgs := source.keys("sub-seon", "", 10)
		next, nextArgs := source.keys("sub-seon", "last", 10)
		items, itemArgs := source.items("sub-seon", []string{"a"})
		for _, sql := range []string{first, next, items} {
			for _, condition := range conditions[entity] {
				if !strings.Contains(sql, condition) {
					t.Errorf("%s: %q is missing in %s", entity, condition, sql)
				}
			}
		}
		scoped := 0
		if source.scoped {
			scoped = 1
		}
		if len(firstArgs) != 1+scoped || len(nextArgs) != 2+scoped || len(itemArgs) != 1+scoped {
			t.Errorf("%s: arguments %v %v %v", entity, firstArgs, nextArgs, itemArgs)
		}
		if strings.Contains(first, " > $") || !strings.HasSuffix(next, " ORDER BY "+source.key+" LIMIT $1") {
			t.Errorf("%s: keys SQL %s / %s", entity, first, next)
		}
	}
	settings, _ := sources[app.UserSettings].keys("sub-seon", "last", 10)
	if !strings.Contains(settings, "r.user_sub > $3::text::text") {
		t.Errorf("user_settings key must stay text: %s", settings)
	}
	if !strings.Contains(logSQL, kit.VisibleClause("", 2)) {
		t.Error("sync_changes is read without the visibility condition")
	}
}

// 공유용 사본은 기기에 보내지 않고, 앨범의 사진은 순서대로 보낸다.
func TestMediaAndAlbumColumns(t *testing.T) {
	for entity, parts := range map[app.Entity][]string{
		app.Media: {"r.original_state", "r.processing_status", "r.visit_id", "r.primary_locked", "f.kind<>'share'"},
		app.Album: {"ORDER BY i.position,i.media_id", "m.deleted_at IS NULL"},
		app.Track: {"ST_AsEncodedPolyline(t.geom::geometry,5)"},
	} {
		sql, _ := sources[entity].items("sub-seon", []string{"a"})
		for _, part := range parts {
			if !strings.Contains(sql, part) {
				t.Errorf("%s: %q is missing in %s", entity, part, sql)
			}
		}
	}
}

func TestNotificationParamsAreText(t *testing.T) {
	got, err := textParams([]byte(`{"title":"교토","minutes":15,"on":true,"none":null}`))
	want := map[string]string{"title": "교토", "minutes": "15", "on": "true", "none": ""}
	if err != nil || !maps.Equal(got, want) {
		t.Fatalf("params %v %v", got, err)
	}
	if _, err := textParams([]byte(`[]`)); err == nil {
		t.Fatal("array params were accepted")
	}
}
