package postgres

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// 목록 커서는 마지막 항목의 정렬 값과 ID이다. 항목을 다시 읽지 않으므로 그 항목이 지워져도 다음 쪽이 이어진다.

type sortCursor interface{ position() domain.ID }

// orderCursor는 sort_order, id 순서의 위치이다.
type orderCursor struct {
	SortOrder exactFloat `json:"s"`
	ID        domain.ID  `json:"i"`
}

// timeCursor는 시각, id 순서의 위치이다. 시각은 PostgreSQL이 보관하는 마이크로초이다.
type timeCursor struct {
	At int64     `json:"t"`
	ID domain.ID `json:"i"`
}

// mediaCursor는 거리, 날짜, id 순서의 위치이다.
type mediaCursor struct {
	Distance exactFloat `json:"d"`
	At       int64      `json:"t"`
	ID       domain.ID  `json:"i"`
}

func (c orderCursor) position() domain.ID { return c.ID }
func (c timeCursor) position() domain.ID  { return c.ID }
func (c mediaCursor) position() domain.ID { return c.ID }

// exactFloat은 왕복해도 값이 같은 문자열로 저장한다. 벡터 거리는 NaN일 수 있어 JSON 숫자로 쓰지 못한다.
type exactFloat float64

func (f exactFloat) MarshalText() ([]byte, error) {
	return strconv.AppendFloat(nil, float64(f), 'g', -1, 64), nil
}

func (f *exactFloat) UnmarshalText(raw []byte) error {
	value, err := strconv.ParseFloat(string(raw), 64)
	*f = exactFloat(value)
	return err
}

func encodeCursor[C sortCursor](cursor C) (string, error) {
	raw, err := json.Marshal(cursor)
	return base64.RawURLEncoding.EncodeToString(raw), err
}

// decodeCursor는 이 형식이 아닌 값을 ErrValidation으로 거절한다. 3.3.0이 발급한 UUID 커서도 여기에 든다.
func decodeCursor[C sortCursor](value string) (C, error) {
	var cursor C
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err == nil {
		err = json.Unmarshal(raw, &cursor)
	}
	if err != nil || !cursor.position().Valid() {
		return cursor, fmt.Errorf("%w: 커서", domain.ErrValidation)
	}
	return cursor, nil
}

func cursorParams[C sortCursor](page ports.PageRequest) (int, *C, error) {
	limit, _, err := pageParams(ports.PageRequest{Limit: page.Limit})
	if err != nil || page.Cursor == nil {
		return limit, nil, err
	}
	cursor, err := decodeCursor[C](*page.Cursor)
	return limit, &cursor, err
}

func makeCursorPage[T any, C sortCursor](items []T, limit int, position func(T) C) (ports.Page[T], error) {
	page := ports.Page[T]{Items: items}
	if len(items) <= limit {
		return page, nil
	}
	cursor, err := encodeCursor(position(items[limit-1]))
	page.Items, page.NextCursor = items[:limit], &cursor
	return page, err
}
