package http

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

func pointer[T any](value T) *T { return &value }

func mediaID(t *testing.T, last int) domain.ID {
	t.Helper()
	id, err := domain.ParseID(fmt.Sprintf("01941f29-7c00-7000-8000-%012d", last))
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func fieldsOf(t *testing.T, value any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	return fields
}

func expectFields(t *testing.T, got, want map[string]any) {
	t.Helper()
	for name, value := range want {
		if found, ok := got[name]; !ok || fmt.Sprint(found) != fmt.Sprint(value) {
			t.Errorf("%s = %v (있음 %t), want %v", name, found, ok, value)
		}
	}
}

func TestMediaItemModel(t *testing.T) {
	stage5 := []string{"taken_on", "place_id", "visit_id", "duration_ms", "original_name", "original_state", "processing_status",
		"is_motion_photo", "primary_locked", "deleted_at", "variants", "match_ms"}

	old := fieldsOf(t, mediaItemModel(ports.MediaView{Versioned: ports.Versioned[domain.MediaItem]{Value: domain.MediaItem{ID: mediaID(t, 1)}}}))
	for _, name := range stage5 {
		if value, ok := old[name]; ok {
			t.Errorf("읽지 않은 %s을 %v로 알렸다", name, value)
		}
	}

	at := time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	place := mediaID(t, 2)
	view := ports.MediaView{MatchMs: pointer(2500), Variants: []ports.MediaVariantView{
		{Kind: domain.VariantSmall, URL: "https://storage.invalid/sm", MIMEType: "image/webp", ByteSize: 9, WidthPx: pointer(512), HeightPx: pointer(288)},
		{Kind: domain.VariantShare, URL: "https://storage.invalid/share"},
	}}
	view.Value = domain.MediaItem{ID: mediaID(t, 1), TakenOn: pointer(domain.Date("2027-01-01")), PlaceID: &place, DurationMs: pointer(1500),
		OriginalName: pointer("IMG_1.HEIC"), OriginalState: domain.OriginalStored, ProcessingStatus: domain.ProcessingReady, IsMotionPhoto: true, DeletedAt: &at}
	got := fieldsOf(t, mediaItemModel(view))
	expectFields(t, got, map[string]any{"taken_on": "2027-01-01", "place_id": place, "visit_id": nil, "duration_ms": 1500, "original_name": "IMG_1.HEIC",
		"original_state": "stored", "processing_status": "ready", "is_motion_photo": true, "primary_locked": false, "deleted_at": "2027-01-02T00:00:00Z",
		"match_ms": 2500})
	variants := got["variants"].([]any)
	if len(variants) != 1 {
		t.Fatalf("파생 파일 %v", variants)
	}
	expectFields(t, variants[0].(map[string]any), map[string]any{"kind": "sm", "url": "https://storage.invalid/sm", "byte_size": 9, "width_px": 512, "height_px": 288})
}

func TestMediaDetailModel(t *testing.T) {
	detail := media.Detail{ScenesMs: []int{0, 4000}, BurstIDs: []domain.ID{mediaID(t, 1)}}
	detail.Value = domain.MediaItem{ID: mediaID(t, 1), OriginalState: domain.OriginalPending, ProcessingStatus: domain.ProcessingPending}
	detail.Variants = []ports.MediaVariantView{{Kind: domain.VariantShare}}
	got := fieldsOf(t, mediaDetailModel(detail))
	expectFields(t, got, map[string]any{"original_state": "pending", "processing_status": "pending", "original_url": nil, "backed_up_at": nil, "deleted_at": nil,
		"variants": []any{}, "transaction_ids": []any{}, "burst": []any{mediaID(t, 1)}})
	if scenes := got["scenes"].([]any); len(scenes) != 2 || fmt.Sprint(scenes[1]) != "map[ms:4000]" {
		t.Errorf("장면 %v", scenes)
	}
}

func TestAlbumAndTrackModels(t *testing.T) {
	first, second, trip := mediaID(t, 1), mediaID(t, 2), mediaID(t, 3)
	expectFields(t, fieldsOf(t, albumModel(media.Album{ID: first, Title: "앨범", MediaIDs: []domain.ID{second, first}, CoverKey: pointer("media/SECRET"), Version: 4})),
		map[string]any{"item_count": 2, "media_ids": []any{second, first}, "cover_media_id": nil, "trip_id": nil, "version": 4})
	empty := fieldsOf(t, albumModel(media.Album{CoverKey: pointer("media/SECRET")}))
	expectFields(t, empty, map[string]any{"media_ids": []any{}, "item_count": 0})
	if strings.Contains(fmt.Sprint(empty), "SECRET") {
		t.Error("저장소의 키가 응답에 나왔다")
	}
	expectFields(t, fieldsOf(t, trackModel(media.Track{ID: first, TripID: trip, UserSub: "sub-a", Mode: "walk", Polyline: "_p~iF~ps|U", DistanceM: 7, Version: 1})),
		map[string]any{"trip_id": trip, "day_id": nil, "user_sub": "sub-a", "mode": "walk", "polyline": "_p~iF~ps|U", "distance_m": 7})
}

// 5단계의 경로와 조건은 서비스를 연결할 때까지 501이다.
func TestMediaStage5NotImplemented(t *testing.T) {
	id := mediaID(t, 1).String()
	for _, test := range []struct{ method, target, body string }{
		{http.MethodGet, "/api/v1/media?albumId=" + id, ""},
		{http.MethodGet, "/api/v1/media?visitId=" + id, ""},
		{http.MethodGet, "/api/v1/media?from=2027-01-01", ""},
		{http.MethodGet, "/api/v1/media?to=2027-01-01", ""},
		{http.MethodGet, "/api/v1/media?deleted=true", ""},
		{http.MethodGet, "/api/v1/media?needs_playback=true", ""},
		{http.MethodGet, "/api/v1/media/dates", ""},
		{http.MethodPost, "/api/v1/downloads", `{"trip_id":"` + id + `"}`},
		{http.MethodGet, "/api/v1/public/downloads/token", ""},
	} {
		recorder := httptest.NewRecorder()
		r := httptest.NewRequest(test.method, test.target, strings.NewReader(test.body))
		r.Header.Set("Content-Type", "application/json")
		new(API).Handler().ServeHTTP(recorder, r.WithContext(context.WithValue(r.Context(), userKey{}, domain.User{Sub: "sub-a"})))
		if recorder.Code != http.StatusNotImplemented {
			t.Errorf("%s %s = %d %s", test.method, test.target, recorder.Code, recorder.Body)
		}
	}
}

func TestConflictError(t *testing.T) {
	for _, test := range []struct {
		err  error
		code string
	}{
		{fmt.Errorf("합치는 중: %w", domain.ErrConflict), "CONFLICT"},
		{domain.VersionConflictError{CurrentVersion: 3}, "VERSION_CONFLICT"},
	} {
		recorder := httptest.NewRecorder()
		WriteError(recorder, httptest.NewRequest(http.MethodPost, "/", nil), test.err)
		body := recorder.Body.String()
		if recorder.Code != http.StatusConflict || !strings.Contains(body, `"code":"`+test.code+`"`) ||
			strings.Contains(body, "currentVersion") != (test.code == "VERSION_CONFLICT") {
			t.Errorf("%d %s", recorder.Code, body)
		}
	}
}
