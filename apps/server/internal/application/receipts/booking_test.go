package receipts

import (
	"context"
	"errors"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/receipt"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// bookingCards는 예약 번호마다 등록된 카드이다. memory는 여러 시험이 함께 쓰므로 칸을 늘리지 않고 시험마다 바꿔 끼운다.
type bookingCards struct {
	*memory
	found map[string][]domain.ID
	day   *domain.ID
}

func (*memory) BookingCards(context.Context, string, string) ([]domain.ID, error) { return nil, nil }

func (*memory) BookingDay(context.Context, domain.ID, time.Time) (*domain.ID, error) { return nil, nil }

func (m *memory) HasMailBooking(_ context.Context, _ string, scan Scan, draft domain.VoucherDraft) (bool, error) {
	for _, other := range m.scans {
		if other.ID != scan.ID && other.MailID != nil && *other.MailID == *scan.MailID && other.Booking != nil && draft.BookingRef != nil &&
			other.Booking.BookingRef != nil && NormalizeReference(*other.Booking.BookingRef) == NormalizeReference(*draft.BookingRef) {
			return true, nil
		}
	}
	return false, nil
}

func (b bookingCards) BookingCards(_ context.Context, _ string, reference string) ([]domain.ID, error) {
	return b.found[NormalizeReference(reference)], nil
}

func (b bookingCards) BookingDay(context.Context, domain.ID, time.Time) (*domain.ID, error) {
	return b.day, nil
}

func hotel(reference string) domain.VoucherDraft {
	start := time.Date(2026, 12, 28, 6, 0, 0, 0, time.UTC)
	return domain.VoucherDraft{Category: domain.CategoryLodging, Title: "시험 호텔", BookingRef: &reference, StartAt: &start, Details: &domain.LodgingDetails{}}
}

func TestNormalizeReference(t *testing.T) {
	for source, want := range map[string]string{"ab-12 cd": "AB12CD", "예약 1234": "1234", "A-1": "", "": ""} {
		if got := NormalizeReference(source); got != want {
			t.Errorf("%q: %q, want %q", source, got, want)
		}
	}
}

// 여행이 없어도 초안을 만들고, 예약 번호가 같은 카드의 수에 따라 추가, 변경, 사람이 고를 변경으로 나눈다.
func TestParseBookingAction(t *testing.T) {
	one, two := newTestID(t), newTestID(t)
	for name, c := range map[string]struct {
		cards  []domain.ID
		action BookingAction
		target *domain.ID
	}{
		"카드 없음": {nil, BookingCreate, nil},
		"카드 하나": {[]domain.ID{one}, BookingUpdate, &one},
		"카드 둘":  {[]domain.ID{one, two}, BookingUpdate, nil},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, answer{raw: `{"doc_type":"booking","receipts":[]}`})
			f.Repo = bookingCards{memory: f.db, found: map[string][]domain.ID{"AB1234": c.cards}}
			f.Bookings = draftParser{hotel("ab-1234")}
			id, job := f.submit(t, owner, ledger.VisibilityShared, nil, jpegFile(t, 1))
			f.run(t, job)
			scan := f.db.scans[id]
			if scan.Booking == nil || *scan.BookingAction != c.action || *scan.BookingState != BookingOpen {
				t.Fatalf("초안 %v", scan.BookingAction)
			}
			if (scan.BookingCardID == nil) != (c.target == nil) || c.target != nil && *scan.BookingCardID != *c.target {
				t.Errorf("대상 카드 %v", scan.BookingCardID)
			}
		})
	}
}

type draftParser struct{ draft domain.VoucherDraft }

func (p draftParser) ParseBooking(context.Context, string, domain.ID, ports.Document) (domain.VoucherDraft, error) {
	return p.draft, nil
}

func TestAddMailBooking(t *testing.T) {
	f := newFixture(t)
	card, mail := newTestID(t), newTestID(t)
	f.Repo = bookingCards{memory: f.db, found: map[string][]domain.ID{"AB1234": {card}}}
	add := func(in MailBooking) bool {
		t.Helper()
		added, err := f.AddMailBooking(t.Context(), owner, in)
		must(t, err)
		return added
	}
	if !add(MailBooking{MailID: mail, Draft: hotel("AB1234"), Cancel: true}) {
		t.Fatal("초안을 저장하지 않았습니다")
	}
	for id, scan := range f.db.scans {
		if scan.Visibility != ledger.VisibilityPrivate {
			t.Errorf("메일의 예약 초안이 %s입니다", scan.Visibility)
		}
		if scan.State != ScanDone || scan.Source != SourceEmail || *scan.DocType != receipt.DocBooking || *scan.BookingAction != BookingCancel ||
			*scan.BookingCardID != card || *scan.MailID != mail || len(scan.RawResult) == 0 {
			t.Errorf("저장한 스캔 %s %v", scan.State, scan.BookingAction)
		}
		if _, err := f.RetryScan(t.Context(), owner, id); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("파일이 없는 스캔의 재인식: %v", err)
		}
	}
	// 같은 메일의 같은 예약은 한 번만, 다른 메일이면 다시 저장한다.
	if add(MailBooking{MailID: mail, Draft: hotel("ab 1234")}) || !add(MailBooking{MailID: newTestID(t), Draft: hotel("AB1234")}) || len(f.db.scans) != 2 {
		t.Errorf("초안 %d건", len(f.db.scans))
	}
	bad := hotel("AB1234")
	bad.Title = " "
	if _, err := f.AddMailBooking(t.Context(), owner, MailBooking{MailID: mail, Draft: bad}); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("이름 없는 예약: %v", err)
	}
}

// fakeCards는 일정 카드와 여행 사진이다.
type fakeCards struct {
	cards   map[domain.ID]domain.PlanCard
	created []ports.CardCreateInput
	patched []ports.CardPatchInput
	media   ports.MediaView
	linked  *domain.ID
	locked  int
	err     error
}

func (c *fakeCards) Get(_ context.Context, id domain.ID) (domain.PlanCard, error) {
	card, ok := c.cards[id]
	if !ok {
		return card, domain.ErrNotFound
	}
	return card, nil
}

func (c *fakeCards) LockTrip(context.Context, domain.ID) error { c.locked++; return nil }

func (c *fakeCards) CreatePlanCard(_ context.Context, _ string, tripID domain.ID, in ports.CardCreateInput) (domain.PlanCard, error) {
	c.created = append(c.created, in)
	id, err := newID()
	return domain.PlanCard{ID: id, TripID: tripID, Title: in.Title, DayID: in.DayID, Version: 1}, errors.Join(err, c.err)
}

func (c *fakeCards) PatchPlanCard(_ context.Context, _ string, id domain.ID, in ports.CardPatchInput) (domain.PlanCard, error) {
	card := c.cards[id]
	if card.Version != in.Version {
		return card, domain.VersionConflictError{CurrentVersion: card.Version}
	}
	c.patched = append(c.patched, in)
	card.Version++
	return card, nil
}

func (c *fakeCards) DeletePlanCard(_ context.Context, _ string, id domain.ID) error {
	delete(c.cards, id)
	return nil
}

func (c *fakeCards) GetMedia(context.Context, string, domain.ID) (ports.MediaView, error) {
	return c.media, nil
}

func (c *fakeCards) PatchMedia(_ context.Context, _ string, _ domain.ID, in ports.MediaPatchInput) (ports.MediaView, error) {
	c.linked = in.CardID.Value
	return c.media, nil
}

type bookingFixture struct {
	*Bookings
	db         *memory
	cards      *fakeCards
	scan       domain.ID
	trip, card domain.ID
	day        domain.ID
}

func newBookingFixture(t *testing.T) bookingFixture {
	t.Helper()
	f := bookingFixture{db: newFixture(t).db, scan: newTestID(t), trip: newTestID(t), card: newTestID(t), day: newTestID(t)}
	end := time.Date(2026, 12, 27, 1, 0, 0, 0, time.UTC)
	f.cards = &fakeCards{cards: map[domain.ID]domain.PlanCard{f.card: {ID: f.card, TripID: f.trip, Title: "옛 이름", EndAt: &end, Version: 3}}}
	draft := hotel("AB1234")
	draft.MediaID = newTestID(t)
	f.cards.media.Value = domain.MediaItem{ID: draft.MediaID, TripID: &f.trip, Version: 1}
	f.db.scans[f.scan] = Scan{ID: f.scan, OwnerSub: owner, Visibility: ledger.VisibilityShared, State: ScanDone, Version: 2, Booking: &draft,
		BookingAction: pointer(BookingUpdate), BookingState: pointer(BookingOpen), BookingCardID: &f.card}
	f.Bookings = &Bookings{Tx: f.db, Repo: bookingCards{memory: f.db, day: &f.day}, Cards: f.cards, Read: f.cards, Trips: f.cards}
	return f
}

func TestConfirmBooking(t *testing.T) {
	t.Run("추가", func(t *testing.T) {
		f := newBookingFixture(t)
		result, err := f.ConfirmBooking(t.Context(), partner, f.scan, BookingConfirm{Version: 2, Action: BookingCreate, TripID: &f.trip})
		must(t, err)
		if len(f.cards.created) != 1 || f.cards.created[0].Title != "시험 호텔" || *f.cards.created[0].DayID != f.day || result.Card == nil ||
			*result.Scan.BookingState != BookingAccepted || *result.Scan.BookingAction != BookingCreate || *result.Scan.BookingCardID != result.Card.ID ||
			*result.Scan.TripID != f.trip || result.Scan.Version != 3 || f.cards.linked == nil || *f.cards.linked != result.Card.ID {
			t.Errorf("결과 %v, 만든 카드 %d개", result.Scan.BookingState, len(f.cards.created))
		}
		// 처리한 초안은 다시 확정하지 않는다.
		if _, err := f.ConfirmBooking(t.Context(), owner, f.scan, BookingConfirm{Version: 3, Action: BookingCreate, TripID: &f.trip}); !errors.Is(err, domain.ErrConflict) {
			t.Errorf("두 번째 확정: %v", err)
		}
	})
	t.Run("변경", func(t *testing.T) {
		f := newBookingFixture(t)
		_, err := f.ConfirmBooking(t.Context(), owner, f.scan, BookingConfirm{Version: 2, Action: BookingUpdate, CardID: &f.card, CardVersion: pointer(3)})
		must(t, err)
		// 새 시작 시각보다 앞선 종료 시각은 비우고, 초안에 없는 칸은 그대로 둔다.
		if in := f.cards.patched[0]; *in.Title != "시험 호텔" || !in.StartAt.Set || !in.EndAt.Set || in.EndAt.Value != nil || *in.DayID.Value != f.day ||
			in.PlaceName.Set || in.CostAmount.Set || in.Details != nil || in.Category != nil {
			t.Errorf("바꾼 칸 %+v", in)
		}
	})
	t.Run("취소", func(t *testing.T) {
		f := newBookingFixture(t)
		result, err := f.ConfirmBooking(t.Context(), owner, f.scan, BookingConfirm{Version: 2, Action: BookingCancel, CardID: &f.card, CardVersion: pointer(3)})
		must(t, err)
		if len(f.cards.cards) != 0 || f.cards.locked != 1 || result.Card == nil || *result.Scan.BookingState != BookingAccepted || f.cards.linked != nil {
			t.Error("카드를 지우지 않았습니다")
		}
	})
	t.Run("무시", func(t *testing.T) {
		f := newBookingFixture(t)
		result, err := f.ConfirmBooking(t.Context(), owner, f.scan, BookingConfirm{Version: 2, Action: BookingDismiss})
		must(t, err)
		if result.Card != nil || *result.Scan.BookingState != BookingDismissed || *result.Scan.BookingAction != BookingUpdate || len(f.cards.cards) != 1 {
			t.Errorf("결과 %v", result.Scan.BookingState)
		}
	})
}

func TestConfirmBookingConflict(t *testing.T) {
	for name, c := range map[string]struct {
		in      func(f bookingFixture) BookingConfirm
		current int
	}{
		"스캔 버전": {func(f bookingFixture) BookingConfirm { return BookingConfirm{Version: 1, Action: BookingDismiss} }, 2},
		"변경할 카드": {func(f bookingFixture) BookingConfirm {
			return BookingConfirm{Version: 2, Action: BookingUpdate, CardID: &f.card, CardVersion: pointer(2)}
		}, 3},
		"고친 값으로 변경": {func(f bookingFixture) BookingConfirm {
			return BookingConfirm{Version: 2, Action: BookingUpdate, CardID: &f.card, CardVersion: pointer(2), Update: &ports.CardPatchInput{Version: 3}}
		}, 3},
		"취소할 카드": {func(f bookingFixture) BookingConfirm {
			return BookingConfirm{Version: 2, Action: BookingCancel, CardID: &f.card, CardVersion: pointer(2)}
		}, 3},
	} {
		f := newBookingFixture(t)
		_, err := f.ConfirmBooking(t.Context(), owner, f.scan, c.in(f))
		var conflict domain.VersionConflictError
		if !errors.As(err, &conflict) || conflict.CurrentVersion != c.current {
			t.Errorf("%s: %v", name, err)
		}
		if scan := f.db.scans[f.scan]; scan.Version != 2 || *scan.BookingState != BookingOpen || len(f.cards.cards) != 1 || len(f.cards.patched) != 0 {
			t.Errorf("%s: 충돌인데 저장했습니다", name)
		}
	}
}

func TestConfirmBookingRejects(t *testing.T) {
	f := newBookingFixture(t)
	for name, in := range map[string]BookingConfirm{
		"여행 없는 추가":  {Version: 2, Action: BookingCreate},
		"카드 없는 변경":  {Version: 2, Action: BookingUpdate},
		"버전 없는 취소":  {Version: 2, Action: BookingCancel, CardID: &f.card},
		"모르는 방법":    {Version: 2, Action: "other"},
		"값이 있는 무시":  {Version: 2, Action: BookingDismiss, Update: &ports.CardPatchInput{}},
		"스캔 버전 없음":  {Action: BookingDismiss},
		"다른 방법의 입력": {Version: 2, Action: BookingCreate, TripID: &f.trip, Update: &ports.CardPatchInput{}},
	} {
		if _, err := f.ConfirmBooking(t.Context(), owner, f.scan, in); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// 카드를 만들지 못하면 초안도 그대로이다.
	f.cards.err = domain.ErrValidation
	if _, err := f.ConfirmBooking(t.Context(), owner, f.scan, BookingConfirm{Version: 2, Action: BookingCreate, TripID: &f.trip}); !errors.Is(err, domain.ErrValidation) ||
		*f.db.scans[f.scan].BookingState != BookingOpen {
		t.Errorf("실패한 추가: %v", err)
	}
	scan := f.db.scans[f.scan]
	scan.State = ScanReading
	f.db.scans[f.scan] = scan
	if _, err := f.ConfirmBooking(t.Context(), owner, f.scan, BookingConfirm{Version: 2, Action: BookingDismiss}); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("인식 중인 초안: %v", err)
	}
	scan.State, scan.Visibility = ScanDone, ledger.VisibilityPrivate
	f.db.scans[f.scan] = scan
	if _, err := f.ConfirmBooking(t.Context(), partner, f.scan, BookingConfirm{Version: 2, Action: BookingDismiss}); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("상대의 개인 초안: %v", err)
	}
}
