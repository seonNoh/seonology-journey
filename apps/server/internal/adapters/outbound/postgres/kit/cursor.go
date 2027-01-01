package kit

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// 목록 커서는 마지막 항목의 정렬 값과 ID를 담은 JSON의 base64이다. 형식은 postgres/cursor.go와 같다.
// 항목을 다시 읽지 않으므로 그 항목이 지워져도 다음 쪽이 이어진다.

const (
	defaultPageLimit = 50
	maxPageLimit     = 100
)

// Cursor는 목록의 위치이다. 정렬 값이 더 필요한 목록은 이 인터페이스를 구현한 구조체를 따로 만든다.
type Cursor interface {
	// Valid가 거짓이면 다른 목록의 커서이거나 고친 값이므로 거절한다.
	Valid() bool
}

// TimeCursor는 시각, id 순서의 위치이다. 시각은 PostgreSQL이 보관하는 마이크로초이다.
// 기존 /expenses의 커서와 같은 형식이다.
type TimeCursor struct {
	At int64     `json:"t"`
	ID domain.ID `json:"i"`
}

func NewTimeCursor(at time.Time, id domain.ID) TimeCursor {
	return TimeCursor{At: at.UnixMicro(), ID: id}
}

func (c TimeCursor) Valid() bool     { return c.ID.Valid() }
func (c TimeCursor) Time() time.Time { return time.UnixMicro(c.At) }

// DateCursor는 날짜, id 순서의 위치이다. 거래 목록은 booked_on DESC, id DESC이다.
type DateCursor struct {
	On domain.Date `json:"d"`
	ID domain.ID   `json:"i"`
}

func (c DateCursor) Valid() bool { return c.On.Valid() && c.ID.Valid() }

// OrderCursor는 정수 sort_order나 priority, id 순서의 위치이다.
type OrderCursor struct {
	Order int64     `json:"o"`
	ID    domain.ID `json:"i"`
}

func (c OrderCursor) Valid() bool { return c.ID.Valid() }

// TextCursor는 이름, id 순서의 위치이다.
type TextCursor struct {
	Text string    `json:"n"`
	ID   domain.ID `json:"i"`
}

func (c TextCursor) Valid() bool { return c.ID.Valid() }

func EncodeCursor[C Cursor](cursor C) (string, error) {
	raw, err := json.Marshal(cursor)
	return base64.RawURLEncoding.EncodeToString(raw), err
}

// DecodeCursor는 형식이 다른 값을 ErrValidation으로 거절한다.
func DecodeCursor[C Cursor](value string) (C, error) {
	var cursor C
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err == nil {
		err = json.Unmarshal(raw, &cursor)
	}
	if err != nil || !cursor.Valid() {
		return cursor, fmt.Errorf("%w: 커서", domain.ErrValidation)
	}
	return cursor, nil
}

// CursorParams는 한 쪽의 항목 수와 시작 위치를 읽는다. 첫 쪽이면 위치가 nil이다.
// 다음 쪽이 있는지 알 수 있도록 SQL의 LIMIT에는 항목 수에 1을 더해 넣는다.
func CursorParams[C Cursor](page ports.PageRequest) (int, *C, error) {
	limit := defaultPageLimit
	if page.Limit != nil {
		limit = *page.Limit
	}
	if limit < 1 || limit > maxPageLimit {
		return 0, nil, fmt.Errorf("%w: 항목 수", domain.ErrValidation)
	}
	if page.Cursor == nil {
		return limit, nil, nil
	}
	cursor, err := DecodeCursor[C](*page.Cursor)
	if err != nil {
		return 0, nil, err
	}
	return limit, &cursor, nil
}

// MakeCursorPage는 limit+1개까지 읽은 항목을 한 쪽으로 자르고 다음 커서를 만든다.
func MakeCursorPage[T any, C Cursor](items []T, limit int, position func(T) C) (ports.Page[T], error) {
	page := ports.Page[T]{Items: items}
	if len(items) <= limit {
		return page, nil
	}
	cursor, err := EncodeCursor(position(items[limit-1]))
	if err != nil {
		return ports.Page[T]{}, err
	}
	page.Items, page.NextCursor = items[:limit], &cursor
	return page, nil
}
