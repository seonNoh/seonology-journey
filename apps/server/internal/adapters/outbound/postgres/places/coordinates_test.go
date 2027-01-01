package places

import (
	"strings"
	"testing"
)

func TestCoordinateSQL(t *testing.T) {
	// 30일이 지난 Google 좌표는 교통 카드도 반환해야 지울 수 있다.
	if !strings.Contains(sigCardSQL, "c.geom IS NULL AND c.category <> 'transit'\n\tOR c.geom IS NOT NULL AND c.coord_source = 'google'") {
		t.Error("expired Google coordinates of transit cards are kept")
	}
	if !strings.Contains(sigCardSQL, "n.coord_source <> 'google'") {
		t.Error("Google coordinates are used to judge the area")
	}
	if !strings.Contains(sigSaveCardSQL, "version = $2") || !strings.Contains(sigSaveCardSQL, "version = version + 1") {
		t.Error("card version is not checked")
	}
}
