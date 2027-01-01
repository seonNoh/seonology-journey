package http

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

type fakeVisitBatch struct {
	userSub string
	visits  []places.VisitInput
	points  []places.LocationPoint
	err     error
}

func (f *fakeVisitBatch) ImportVisits(_ context.Context, userSub string, visits []places.VisitInput) (places.BatchResult, error) {
	f.userSub, f.visits = userSub, visits
	return places.BatchResult{Created: 2, Duplicates: 3, SkippedPrivate: 4}, f.err
}

func (f *fakeVisitBatch) UploadLocations(_ context.Context, userSub string, points []places.LocationPoint) error {
	f.userSub, f.points = userSub, points
	return f.err
}

func TestVisitBatchRoutes(t *testing.T) {
	ctx := context.WithValue(t.Context(), userKey{}, domain.User{Sub: "sub-a"})
	fake := &fakeVisitBatch{}
	var visits gen.ImportVisitsJSONRequestBody
	if err := json.Unmarshal([]byte(`{"visits":[
		{"id":"01941f29-7c00-7000-8000-000000000001","source":"timeline","state":"suggested","arrived_at":"2026-12-20T03:00:00Z",
		 "left_at":"2026-12-20T04:00:00Z","timezone":"Asia/Tokyo","geom":{"lat":43.06,"lng":141.34},"google_place_id":"g","confidence":0.75,
		 "photo_count":3,"visitors":["sub-a","sub-b"],"note":"n","dedup_key":"k","trip_id":"01941f29-7c00-7000-8000-000000000002"},
		{"id":"01941f29-7c00-7000-8000-000000000003","source":"manual","arrived_at":"2026-12-20T03:00:00Z","timezone":"Asia/Seoul","place_name":"p","geom":null,"left_at":null}
	]}`), &visits); err != nil {
		t.Fatal(err)
	}
	response, err := HandleImportVisits(ctx, &API{}, fake, gen.ImportVisitsRequestObject{Body: &visits})
	if err != nil || response != (gen.ImportVisits200JSONResponse{Created: 2, Duplicates: 3, SkippedPrivate: 4}) {
		t.Fatalf("response = %v, %v", response, err)
	}
	first, second := fake.visits[0], fake.visits[1]
	if fake.userSub != "sub-a" || first.Source != places.VisitTimeline || *first.State != places.VisitSuggested || *first.Geom != (domain.Point{Lat: 43.06, Lng: 141.34}) ||
		*first.GooglePlaceID != "g" || *first.Confidence != .75 || *first.PhotoCount != 3 || len(first.Visitors) != 2 || *first.Note != "n" || *first.DedupKey != "k" ||
		first.LeftAt.Sub(first.ArrivedAt) != time.Hour || first.TripID == nil || first.PlaceID != nil || first.CardID != nil {
		t.Fatal("first visit was not converted")
	}
	if second.Geom != nil || second.LeftAt != nil || second.State != nil || *second.PlaceName != "p" || second.Visitors != nil {
		t.Fatal("empty fields were not converted")
	}

	var points gen.UploadLocationsJSONRequestBody
	if err := json.Unmarshal([]byte(`{"points":[{"recorded_at":"2026-12-20T03:00:00Z","location":{"lat":43.06,"lng":141.34},"accuracy_m":12.5,"source":"fused"}]}`), &points); err != nil {
		t.Fatal(err)
	}
	uploaded, err := HandleUploadLocations(ctx, &API{}, fake, gen.UploadLocationsRequestObject{Body: &points})
	if _, ok := uploaded.(gen.UploadLocations204Response); err != nil || !ok || fake.points[0].Source != places.PointFused || *fake.points[0].AccuracyM != 12.5 {
		t.Fatalf("locations = %v, %v", uploaded, err)
	}

	fake.visits, fake.points = nil, nil
	visits.Visits = make([]gen.VisitCreateRequest, places.MaxBatch+1)
	points.Points = make([]gen.LocationPoint, places.MaxBatch+1)
	_, visitErr := HandleImportVisits(ctx, &API{}, fake, gen.ImportVisitsRequestObject{Body: &visits})
	_, pointErr := HandleUploadLocations(ctx, &API{}, fake, gen.UploadLocationsRequestObject{Body: &points})
	if !errors.Is(visitErr, domain.ErrValidation) || !errors.Is(pointErr, domain.ErrValidation) || fake.visits != nil || fake.points != nil {
		t.Fatalf("501 items: %v, %v", visitErr, pointErr)
	}
}
