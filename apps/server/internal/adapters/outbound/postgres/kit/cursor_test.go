package kit

import (
	"encoding/base64"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

func cursorID(t *testing.T) domain.ID {
	t.Helper()
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatal(err)
	}
	return domain.ID(id)
}

func roundTrip[C interface {
	comparable
	Cursor
}](t *testing.T, want C) {
	t.Helper()
	value, err := EncodeCursor(want)
	if err != nil {
		t.Fatal(err)
	}
	got, err := DecodeCursor[C](value)
	if err != nil || got != want {
		t.Fatalf("cursor = %+v, %v, want %+v", got, err, want)
	}
}

func TestCursorRoundTrip(t *testing.T) {
	id := cursorID(t)
	at := time.Date(2027, 1, 1, 9, 30, 0, 123456000, time.UTC)
	roundTrip(t, NewTimeCursor(at, id))
	roundTrip(t, DateCursor{On: "2027-01-01", ID: id})
	roundTrip(t, OrderCursor{Order: -10, ID: id})
	roundTrip(t, TextCursor{Text: "まいばすけっと 札幌店", ID: id})
	if got := NewTimeCursor(at, id).Time(); !got.Equal(at) {
		t.Fatalf("time = %v, want %v", got, at)
	}
}

// 배포 전에 발급한 /expenses 커서가 전환 뒤에도 이어져야 한다.
func TestTimeCursorKeepsExistingFormat(t *testing.T) {
	id := cursorID(t)
	value, err := EncodeCursor(TimeCursor{At: 1767225600000000, ID: id})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"t":1767225600000000,"i":"` + id.String() + `"}`
	if raw, err := base64.RawURLEncoding.DecodeString(value); err != nil || string(raw) != want {
		t.Fatalf("cursor = %s, %v, want %s", raw, err, want)
	}
}

func TestDecodeCursorRejectsOtherValues(t *testing.T) {
	id := cursorID(t)
	encode := func(raw string) string { return base64.RawURLEncoding.EncodeToString([]byte(raw)) }
	for name, value := range map[string]string{
		"empty":        "",
		"uuid":         id.String(),
		"not base64":   "***",
		"not json":     encode("text"),
		"no id":        encode(`{"d":"2027-01-01"}`),
		"wrong id":     encode(`{"d":"2027-01-01","i":"0198c000-0000-4000-8000-000000000001"}`),
		"wrong date":   encode(`{"d":"2027-02-30","i":"` + id.String() + `"}`),
		"other cursor": encode(`{"t":1,"i":"` + id.String() + `"}`),
	} {
		if _, err := DecodeCursor[DateCursor](value); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestCursorParams(t *testing.T) {
	number := func(value int) *int { return &value }
	for _, sample := range []struct {
		limit *int
		want  int
		err   error
	}{
		{nil, 50, nil}, {number(1), 1, nil}, {number(100), 100, nil},
		{number(0), 0, domain.ErrValidation}, {number(101), 0, domain.ErrValidation},
	} {
		limit, cursor, err := CursorParams[DateCursor](ports.PageRequest{Limit: sample.limit})
		if limit != sample.want || cursor != nil || !errors.Is(err, sample.err) {
			t.Errorf("params = %d, %v, %v, want %d, %v", limit, cursor, err, sample.want, sample.err)
		}
	}

	want := DateCursor{On: "2027-01-01", ID: cursorID(t)}
	value, err := EncodeCursor(want)
	if err != nil {
		t.Fatal(err)
	}
	if limit, cursor, err := CursorParams[DateCursor](ports.PageRequest{Cursor: &value}); err != nil || limit != 50 || cursor == nil || *cursor != want {
		t.Fatalf("params = %d, %v, %v", limit, cursor, err)
	}
	broken := "broken"
	if _, cursor, err := CursorParams[DateCursor](ports.PageRequest{Cursor: &broken}); cursor != nil || !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("broken cursor = %v, %v", cursor, err)
	}
}

func TestMakeCursorPage(t *testing.T) {
	items := []domain.ID{cursorID(t), cursorID(t), cursorID(t)}
	position := func(id domain.ID) DateCursor { return DateCursor{On: "2027-01-01", ID: id} }

	page, err := MakeCursorPage(items, 2, position)
	if err != nil || !slices.Equal(page.Items, items[:2]) || page.NextCursor == nil {
		t.Fatalf("page = %+v, %v", page, err)
	}
	if next, err := DecodeCursor[DateCursor](*page.NextCursor); err != nil || next.ID != items[1] {
		t.Fatalf("next = %+v, %v", next, err)
	}
	if page, err = MakeCursorPage(items, 3, position); err != nil || len(page.Items) != 3 || page.NextCursor != nil {
		t.Fatalf("last page = %+v, %v", page, err)
	}
	if _, err = MakeCursorPage(items, 2, func(domain.ID) DateCursor { return DateCursor{} }); err == nil {
		t.Fatal("zero ID was encoded")
	}
}
