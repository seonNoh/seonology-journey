package places

import (
	"strings"
	"testing"
)

func TestClusterSQL(t *testing.T) {
	// 장소 후보는 합쳐지거나 없어진 행을 빼고 3곳까지이다.
	for _, part := range []string{"p.merged_into IS NULL", "p.missing_since IS NULL", "h.g, 150)", "LIMIT 3"} {
		if !strings.Contains(sigNearestSQL, part) {
			t.Errorf("nearest places: %q is missing", part)
		}
	}
	// 머문 기록의 기준점에는 Google과 카카오의 좌표를 쓰지 않는다.
	if strings.Contains(sigStopSQL, "'google',") || !strings.Contains(sigStopSQL, "!~ '^(google|kakao)'") {
		t.Error("card stays can use Google or Kakao coordinates")
	}
	if !strings.Contains(sigPhotoSQL, "m.uploader_sub = $1") || !strings.Contains(sigPointSQL, "l.user_sub = $1") {
		t.Error("another person's photos or locations are read")
	}
}
