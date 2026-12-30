package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/syncer"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type fakeSyncChanges struct {
	page syncer.Page
	err  error
	got  []any
}

func (f *fakeSyncChanges) ListChanges(_ context.Context, userSub, cursor, from string, limit *int) (syncer.Page, error) {
	f.got = []any{userSub, cursor, from, *limit}
	return f.page, f.err
}

func TestHandleListSyncChanges(t *testing.T) {
	id, err := domain.ParseID("01890000-0000-7000-8000-000000000001")
	if err != nil {
		t.Fatal(err)
	}
	budget, version, at := int64(9007199254740993), 3, time.Date(2026, 12, 30, 3, 0, 0, 0, time.UTC)
	season := "winter"
	upsert := func(entity syncer.Entity, data any) syncer.Change {
		return syncer.Change{Key: syncer.Key{Entity: entity, ID: id.String()}, Op: syncer.Upsert, Version: &version, Data: data}
	}
	service := &fakeSyncChanges{page: syncer.Page{NextCursor: "next", HasMore: true, Changes: []syncer.Change{
		upsert(syncer.Trip, domain.Trip{ID: id, Title: "교토", StartDate: "2026-12-30", EndDate: "2026-12-31", BudgetJPY: &budget, Version: 3}),
		upsert(syncer.TripDay, domain.TripDay{ID: id, TripID: id, DayNumber: 1, TravelDate: "2026-12-30", Version: 3}),
		upsert(syncer.PlanCard, domain.PlanCard{ID: id, TripID: id, Category: domain.CategoryDining, Details: &domain.DiningDetails{}, Version: 3}),
		upsert(syncer.Checklist, domain.Checklist{ID: id, TripID: id, GroupName: domain.ChecklistPacking, Version: 3}),
		upsert(syncer.ChecklistTemplate, syncer.Template{ID: id, Name: "겨울", Season: &season, Items: []syncer.TemplateItem{{Group: domain.ChecklistPacking, Title: "장갑"}}, Version: 3}),
		upsert(syncer.Media, ports.MediaView{Versioned: ports.Versioned[domain.MediaItem]{Value: domain.MediaItem{ID: id, Version: 3}, Version: 3}}),
		upsert(syncer.UserSettings, syncer.Settings{Values: json.RawMessage(`{"locale":"ja","hide_amounts":true}`), Version: 3}),
		upsert(syncer.Notification, syncer.Notice{ID: id, Kind: "trip.daily_digest", CreatedAt: at, Version: 3}),
		{Key: syncer.Key{Entity: syncer.Trip, ID: id.String()}, Op: syncer.Delete},
	}}}
	cursor, from, limit := "cursor", gen.Start, 9
	ctx := context.WithValue(t.Context(), userKey{}, domain.User{Sub: "sub-seon"})
	response, err := HandleListSyncChanges(ctx, service, gen.ListSyncChangesRequestObject{Params: gen.ListSyncChangesParams{Cursor: &cursor, From: &from, Limit: &limit}})
	if err != nil {
		t.Fatal(err)
	}
	if service.got[0] != "sub-seon" || service.got[1] != "cursor" || service.got[2] != "start" || service.got[3] != 9 {
		t.Fatalf("arguments %v", service.got)
	}
	recorder := httptest.NewRecorder()
	if err := response.VisitListSyncChangesResponse(recorder); err != nil {
		t.Fatal(err)
	}
	var body struct {
		Changes []struct {
			Entity, ID, Op string
			Version        *int
			Data           json.RawMessage
		}
		NextCursor string
		HasMore    bool
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if recorder.Code != 200 || body.NextCursor != "next" || !body.HasMore || len(body.Changes) != 9 {
		t.Fatalf("status %d body %s", recorder.Code, recorder.Body)
	}
	// 항목마다 openapi 스키마로 되돌렸을 때 값이 같아야 한다.
	models := []any{new(gen.Trip), new(gen.TripDay), new(gen.PlanCard), new(gen.Checklist), new(gen.ChecklistTemplate), new(gen.MediaItem), new(gen.UserSettings), new(gen.Notification)}
	for i, model := range models {
		change := body.Changes[i]
		if change.Op != "upsert" || change.Version == nil || *change.Version != 3 {
			t.Errorf("change %+v", change)
		}
		if err := json.Unmarshal(change.Data, model); err != nil {
			t.Errorf("%s: %v", change.Entity, err)
		}
	}
	if trip := models[0].(*gen.Trip); trip.BudgetJpy.MustGet() != budget || trip.Title != "교토" {
		t.Errorf("trip %+v", trip)
	}
	if template := models[4].(*gen.ChecklistTemplate); len(template.Items) != 1 || template.Items[0].GroupName != "packing" || template.Season.MustGet() != "winter" {
		t.Errorf("template %+v", template)
	}
	if settings := models[6].(*gen.UserSettings); settings.Locale != "ja" || !settings.HideAmounts || settings.Theme != "system" || settings.TrackMode != "off" ||
		settings.Notify == nil || settings.CapturePackages == nil || settings.Version != 3 {
		t.Errorf("settings %+v", settings)
	}
	if notice := models[7].(*gen.Notification); notice.Params == nil || !notice.CreatedAt.Equal(at) {
		t.Errorf("notification %+v", notice)
	}
	if last := body.Changes[8]; last.Op != "delete" || last.Version != nil || last.Data != nil {
		t.Errorf("delete %+v", last)
	}

	service.err = domain.ErrCursorExpired
	if _, err := HandleListSyncChanges(ctx, service, gen.ListSyncChangesRequestObject{Params: gen.ListSyncChangesParams{Limit: &limit}}); !errors.Is(err, domain.ErrCursorExpired) {
		t.Fatalf("expired cursor: %v", err)
	}
	if _, err := syncData(struct{}{}); err == nil {
		t.Fatal("unknown data was accepted")
	}
}
