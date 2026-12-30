package syncer

import (
	"encoding/base64"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

const (
	modeInitial = "init"
	modeSeq     = "seq"

	maxCursorLength = 512
)

// position은 커서의 내용이다. 기기는 내용을 해석하지 않고 그대로 돌려준다.
type position struct {
	Mode string `json:"mode"`
	// Seq는 modeSeq에서 이미 받은 마지막 순번, modeInitial에서 처음 받기를 시작할 때의 순번이다.
	Seq int64 `json:"seq"`
	// EntityIndex와 LastID는 처음 받기에서 마지막으로 보낸 항목이다.
	EntityIndex int    `json:"entityIdx,omitempty"`
	LastID      string `json:"lastID,omitempty"`
}

func (p position) encode() string {
	raw, _ := json.Marshal(p)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeCursor(value string) (position, error) {
	var p position
	invalid := fmt.Errorf("%w: 커서", domain.ErrValidation)
	if len(value) > maxCursorLength {
		return p, invalid
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(value)
	if err != nil {
		return p, invalid
	}
	if json.Unmarshal(raw, &p) != nil || p.Seq < 0 {
		return position{}, invalid
	}
	switch p.Mode {
	case modeSeq:
		if p.EntityIndex == 0 && p.LastID == "" {
			return p, nil
		}
	case modeInitial:
		if p.EntityIndex < 0 || p.EntityIndex >= len(entities) || p.LastID == "" {
			break
		}
		if entities[p.EntityIndex] == UserSettings {
			return p, nil
		}
		if id, err := uuid.Parse(p.LastID); err == nil && id.String() == p.LastID {
			return p, nil
		}
	}
	return position{}, invalid
}
