package places

import (
	"strings"
	"testing"
)

func TestLegSQLKeepsOtherSources(t *testing.T) {
	if !strings.Contains(sigClearLegsSQL, "l.source = 'estimate'") || !strings.Contains(sigSaveLegsSQL, "DO NOTHING") {
		t.Error("legs entered by a person can be replaced")
	}
	if !strings.Contains(sigSaveLegsSQL, "t.distance_m, 'estimate'") {
		t.Error("legs are not saved as an estimate")
	}
}
