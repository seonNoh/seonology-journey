package http

import (
	"errors"
	"testing"

	"github.com/oapi-codegen/nullable"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

func TestBboxInput(t *testing.T) {
	west, south, east, north, err := bboxInput("138.5,-34, 141,37.25")
	if err != nil || west != 138.5 || south != -34 || east != 141 || north != 37.25 {
		t.Errorf("%v %v %v %v %v", west, south, east, north, err)
	}
	for _, value := range []string{"", "1,2,3", "1,2,3,4,5", "1,2,x,4", "1,,3,4"} {
		if _, _, _, _, err := bboxInput(value); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%q: %v", value, err)
		}
	}
}

func TestMediaBatchInput(t *testing.T) {
	id := gen.ID{6: 0x70, 8: 0x80}
	for name, c := range map[string]struct {
		body gen.MediaBatchRequest
		ok   bool
	}{
		"여행을 빠뜨림": {gen.MediaBatchRequest{Action: "set_trip"}, false},
		"여행을 끊음":  {gen.MediaBatchRequest{Action: "set_trip", TripId: nullable.NewNullNullable[gen.ID]()}, true},
		"여행을 정함":  {gen.MediaBatchRequest{Action: "set_trip", TripId: nullable.NewNullableWithValue(id)}, true},
		"방문을 빠뜨림": {gen.MediaBatchRequest{Action: "set_visit", TripId: nullable.NewNullableWithValue(id)}, false},
		"휴지통":     {gen.MediaBatchRequest{Action: "trash"}, true},
	} {
		if _, err := mediaBatchInput(c.body); (err == nil) != c.ok || err != nil && !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
	model := mediaBatchResultModel(media.BatchResult{Conflicts: []media.BatchConflict{{VersionedID: media.VersionedID{Version: 3}, Reason: media.ConflictDuplicate}}})
	if len(model.Conflicts) != 1 || *model.Conflicts[0].ConflictReason != "duplicate" || model.Conflicts[0].Version != 3 || model.Succeeded == nil || model.Missing == nil {
		t.Errorf("응답 %+v", model)
	}
}
