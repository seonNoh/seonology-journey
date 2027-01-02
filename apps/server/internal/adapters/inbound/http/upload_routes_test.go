package http

import (
	"encoding/json"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

func TestUploadInputFields(t *testing.T) {
	var body gen.MediaUploadCreateRequest
	if err := json.Unmarshal([]byte(`{"id":"01941f29-7c00-7000-8000-000000000001","media_id":"01941f29-7c00-7000-8000-000000000002","role":"original",
		"trip_id":null,"mime_type":"video/mp4","byte_size":5,"sha256_hex":"x","original_name":"a.mp4","taken_at":"2027-01-01T00:00:00+09:00","taken_tz":"Asia/Tokyo",
		"location":{"lat":1,"lng":2},"width_px":3,"height_px":4,"duration_ms":6,"is_motion_photo":true,"camera_make_model":null,"original_skipped":true,"face_score":0.5}`), &body); err != nil {
		t.Fatal(err)
	}
	in := uploadInput(body)
	m := in.Metadata
	if in.ID != mediaID(t, 1) || in.MediaID != mediaID(t, 2) || in.Role != media.RoleOriginal || in.TripID != nil || in.ByteSize != 5 || !in.OriginalSkipped ||
		*m.OriginalName != "a.mp4" || m.TakenAt == nil || *m.TakenTZ != "Asia/Tokyo" || m.Location.Lng != 2 || *m.WidthPx != 3 || *m.HeightPx != 4 ||
		*m.DurationMs != 6 || !m.IsMotionPhoto || m.CameraMakeModel != nil || *m.FaceScore != 0.5 {
		t.Errorf("입력 %+v", in)
	}
}

func TestUploadModel(t *testing.T) {
	size := 8 << 20
	upload := media.Upload{ID: mediaID(t, 1), MediaID: mediaID(t, 2), Role: media.RoleOriginal, Status: media.UploadOpen, ByteSize: 20 << 20, PartSize: &size}
	expectFields(t, fieldsOf(t, uploadModel(media.UploadView{Upload: upload, Parts: []ports.ObjectPart{{Number: 1, ETag: "e", ByteSize: 7}}})),
		map[string]any{"status": "open", "part_count": 3, "part_size": float64(8 << 20), "target": nil, "existing_media_id": nil,
			"uploaded_parts": []any{map[string]any{"number": 1, "etag": "e", "byte_size": 7}}})

	upload.PartSize = nil
	got := fieldsOf(t, uploadModel(media.UploadView{Upload: upload, Target: &ports.SignedURL{URL: "https://r2", ExpiresAt: time.Unix(0, 0)}}))
	target, _ := got["target"].(map[string]any)
	if got["part_count"] != 1.0 || target["method"] != "PUT" || target["url"] != "https://r2" || target["headers"] == nil {
		t.Errorf("응답 %v", got)
	}
	if parts, ok := got["uploaded_parts"].([]any); !ok || len(parts) != 0 {
		t.Errorf("조각이 없으면 빈 배열이어야 한다: %v", got["uploaded_parts"])
	}
}
