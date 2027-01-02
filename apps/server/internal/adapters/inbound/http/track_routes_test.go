package http

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type fakeTracks struct {
	userSub string
	tripID  domain.ID
	page    ports.PageRequest
	tracks  []media.TrackInput
	err     error
}

func (f *fakeTracks) ListTracks(_ context.Context, userSub string, tripID domain.ID, page ports.PageRequest) (ports.Page[media.Track], error) {
	f.userSub, f.tripID, f.page = userSub, tripID, page
	next := "next"
	return ports.Page[media.Track]{Items: []media.Track{{ID: tripID, TripID: tripID, UserSub: "sub-b", Mode: "car", Polyline: "??AA"}}, NextCursor: &next}, f.err
}

func (f *fakeTracks) UploadTracks(_ context.Context, userSub string, tripID domain.ID, tracks []media.TrackInput) error {
	f.userSub, f.tripID, f.tracks = userSub, tripID, tracks
	return f.err
}

func TestTrackRoutes(t *testing.T) {
	trip, track := mediaID(t, 1), mediaID(t, 2)
	target := "/api/v1/trips/" + trip.String() + "/tracks"
	service := new(fakeTracks)
	send := func(method, target, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, target, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		recorder := httptest.NewRecorder()
		(&API{Tracks: service}).Handler().ServeHTTP(recorder, r.WithContext(context.WithValue(r.Context(), userKey{}, domain.User{Sub: "sub-a"})))
		return recorder
	}

	got := send(http.MethodGet, target+"?cursor=here&limit=7", "")
	var page struct {
		Items      []map[string]any
		NextCursor *string
	}
	if err := json.Unmarshal(got.Body.Bytes(), &page); err != nil || got.Code != 200 || len(page.Items) != 1 || page.Items[0]["polyline"] != "??AA" ||
		page.Items[0]["user_sub"] != "sub-b" || page.NextCursor == nil || *page.NextCursor != "next" {
		t.Errorf("목록 %d %s", got.Code, got.Body)
	}
	if service.userSub != "sub-a" || service.tripID != trip || *service.page.Cursor != "here" || *service.page.Limit != 7 {
		t.Errorf("목록의 조건 %+v", service)
	}

	body := `{"tracks":[{"id":"` + track.String() + `","mode":"walk","started_at":"2027-01-01T09:00:00+09:00","ended_at":"2027-01-01T10:00:00+09:00","polyline":"??AA","distance_m":12}]}`
	if got := send(http.MethodPost, target, body); got.Code != 204 || got.Body.Len() != 0 {
		t.Errorf("저장 %d %s", got.Code, got.Body)
	}
	began := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	if len(service.tracks) != 1 || service.tracks[0].ID != track || service.tracks[0].Mode != "walk" || service.tracks[0].Polyline != "??AA" ||
		service.tracks[0].DistanceM != 12 || !service.tracks[0].StartedAt.Equal(began) || !service.tracks[0].EndedAt.Equal(began.Add(time.Hour)) {
		t.Errorf("저장한 구간 %+v", service.tracks)
	}

	service.err = domain.ErrNotFound
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		if got := send(method, target, map[string]string{http.MethodPost: body}[method]); got.Code != 404 {
			t.Errorf("없는 여행 %s %d", method, got.Code)
		}
	}
}

// 동기화는 갤러리와 이동 경로의 조회와 같은 본문을 보낸다.
func TestSyncSendsAlbumsAndTracks(t *testing.T) {
	id := mediaID(t, 1)
	album, err := syncData(media.Album{ID: id, Title: "앨범", MediaIDs: []domain.ID{mediaID(t, 3), mediaID(t, 2)}, CreatedBy: "sub-b"})
	if err != nil {
		t.Fatal(err)
	}
	if ids, ok := album["media_ids"].([]any); !ok || len(ids) != 2 || ids[0] != mediaID(t, 3).String() || album["created_by"] != "sub-b" {
		t.Errorf("앨범 %v", album)
	}
	track, err := syncData(media.Track{ID: id, TripID: id, UserSub: "sub-b", Mode: "walk", Polyline: "??AA"})
	if err != nil {
		t.Fatal(err)
	}
	if track["polyline"] != "??AA" || track["trip_id"] != id.String() || track["user_sub"] != "sub-b" {
		t.Errorf("이동 경로 %v", track)
	}
}
