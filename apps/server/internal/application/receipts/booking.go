package receipts

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/receipt"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// BookingAction은 예약 초안을 처리하는 방법이다. 초안의 제안과 다른 방법을 골라도 된다.
type BookingAction string

const (
	BookingCreate  BookingAction = "create"
	BookingUpdate  BookingAction = "update"
	BookingCancel  BookingAction = "cancel"
	BookingDismiss BookingAction = "dismiss" // 확정할 때만 쓰고 초안에는 저장하지 않는다
)

// BookingState는 초안의 처리 상태이다. 확인함에는 open만 나온다.
type BookingState string

const (
	BookingOpen      BookingState = "open"
	BookingAccepted  BookingState = "accepted"
	BookingDismissed BookingState = "dismissed"
)

// BookingCard는 초안이 바꾸거나 취소할 카드의 지금 값이다.
type BookingCard struct {
	ID             domain.ID
	Version        int
	Title          string
	BookingRef     *string
	StartAt        *time.Time
	EndAt          *time.Time
	PlaceName      *string
	PlaceNameLocal *string
	CostAmount     *domain.Amount
	CostCurrency   *string
}

// BookingConfirm의 Version은 스캔의 version이고 CardVersion은 바꾸거나 취소할 카드의 version이다.
type BookingConfirm struct {
	Version     int
	Action      BookingAction
	TripID      *domain.ID // create에서만 쓴다
	CardID      *domain.ID
	CardVersion *int
	Create      *ports.CardCreateInput
	Update      *ports.CardPatchInput
}

// BookingResult의 Card는 dismiss이면 nil이다.
type BookingResult struct {
	Scan Scan
	Card *domain.PlanCard
}

// MailBooking은 메일 본문에서 읽은 예약 하나이다.
type MailBooking struct {
	MailID domain.ID
	Draft  domain.VoucherDraft
	Cancel bool // 취소를 알리는 메일
}

func (BookingCard) LogValue() slog.Value    { return masked }
func (BookingConfirm) LogValue() slog.Value { return masked }
func (BookingResult) LogValue() slog.Value  { return masked }
func (MailBooking) LogValue() slog.Value    { return masked }

// BookingUseCases는 예약 초안을 일정 카드로 확정한다. 카드와 스캔을 한 트랜잭션에서 바꾼다.
type BookingUseCases interface {
	// ConfirmBooking은 이미 처리한 초안이면 domain.ErrConflict, 카드가 바뀌었으면 domain.VersionConflictError이다.
	ConfirmBooking(ctx context.Context, userSub string, scanID domain.ID, in BookingConfirm) (BookingResult, error)
}

// minReference보다 짧은 예약 번호는 다른 예약과 우연히 같을 수 있어 비교하지 않는다.
const minReference = 4

// NormalizeReference는 비교할 예약 번호이다. 너무 짧으면 비어 있다.
func NormalizeReference(reference string) string {
	normal := strings.Map(func(char rune) rune {
		switch {
		case char >= '0' && char <= '9', char >= 'A' && char <= 'Z':
			return char
		case char >= 'a' && char <= 'z':
			return char - 'a' + 'A'
		}
		return -1
	}, reference)
	if len(normal) < minReference {
		return ""
	}
	return normal
}

// openBooking은 스캔에 초안과 처리 방법을 적는다. 스캔을 저장하는 트랜잭션에서 부르며 draft가 nil이면 초안을 비운다.
//
// 예약 번호가 같은 카드가 하나이면 그 카드를 바꾸거나 취소하는 초안이고, 둘 이상이면 카드를 비워 사람이 고르게 한다.
func (s *Service) openBooking(ctx context.Context, userSub string, scan *Scan, draft *domain.VoucherDraft, cancel bool) error {
	scan.Booking, scan.BookingAction, scan.BookingState, scan.BookingCardID = nil, nil, nil, nil
	if draft == nil {
		return nil
	}
	if scan.MailID != nil {
		if found, err := s.Repo.HasMailBooking(ctx, userSub, *scan, *draft); err != nil || found {
			return err
		}
	}
	var cards []domain.ID
	if draft.BookingRef != nil && NormalizeReference(*draft.BookingRef) != "" {
		var err error
		if cards, err = s.Repo.BookingCards(ctx, userSub, *draft.BookingRef); err != nil {
			return err
		}
	}
	action := BookingCreate
	switch {
	case cancel:
		action = BookingCancel
	case len(cards) > 0:
		action = BookingUpdate
	}
	scan.Booking, scan.BookingAction, scan.BookingState = draft, &action, pointer(BookingOpen)
	if len(cards) == 1 {
		scan.BookingCardID = &cards[0]
	}
	return nil
}

// AddMailBooking은 메일 본문의 예약을 파일이 없는 스캔으로 저장한다. 같은 메일에 같은 예약이 있으면 저장하지 않고 false를 반환한다.
// 스캔은 비공개이므로 전달한 본인의 확인함에만 나오고, 확정한 일정 카드부터 두 사람이 함께 본다.
// 바깥의 트랜잭션을 이어 쓴다.
func (s *Service) AddMailBooking(ctx context.Context, userSub string, in MailBooking) (bool, error) {
	draft := in.Draft
	if !in.MailID.Valid() || strings.TrimSpace(draft.Title) == "" || draft.Details == nil || draft.Details.Category() != draft.Category ||
		draft.Details.Validate() != nil || draft.StartAt != nil && draft.EndAt != nil && draft.EndAt.Before(*draft.StartAt) {
		return false, invalid("예약 초안")
	}
	id, err := newID()
	if err != nil {
		return false, err
	}
	raw, err := json.Marshal(receipt.ParsedDocument{DocType: receipt.DocBooking, Receipts: []receipt.ParsedReceipt{}})
	if err != nil {
		return false, err
	}
	added := false
	err = s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		scan := Scan{ID: id, Source: SourceEmail, OwnerSub: userSub, Visibility: ledger.VisibilityPrivate, State: ScanDone, MailID: &in.MailID}
		if err := s.openBooking(ctx, userSub, &scan, &draft, in.Cancel); err != nil || scan.Booking == nil {
			return err
		}
		created, err := s.Repo.CreateScan(ctx, userSub, scan)
		if err != nil {
			return err
		}
		created.DocType, created.RawResult = pointer(receipt.DocBooking), raw
		created.Booking, created.BookingAction, created.BookingState, created.BookingCardID = scan.Booking, scan.BookingAction, scan.BookingState, scan.BookingCardID
		_, err = s.Repo.SaveScan(ctx, userSub, created, created.Version)
		added = err == nil
		return err
	})
	return added, err
}

// BookingCardWriter는 일정 카드와 여행 사진을 바꾼다. application.Service가 구현한다.
type BookingCardWriter interface {
	CreatePlanCard(ctx context.Context, userSub string, tripID domain.ID, in ports.CardCreateInput) (domain.PlanCard, error)
	PatchPlanCard(ctx context.Context, userSub string, id domain.ID, in ports.CardPatchInput) (domain.PlanCard, error)
	DeletePlanCard(ctx context.Context, userSub string, id domain.ID) error
	GetMedia(ctx context.Context, userSub string, id domain.ID) (ports.MediaView, error)
	PatchMedia(ctx context.Context, userSub string, id domain.ID, in ports.MediaPatchInput) (ports.MediaView, error)
}

// BookingCardReader는 ports.CardRepository의 일부이다.
type BookingCardReader interface {
	Get(ctx context.Context, id domain.ID) (domain.PlanCard, error)
}

// BookingTripLocker는 카드를 바꾸는 다른 요청과 같은 순서로 여행을 먼저 잠근다. postgres.Store가 구현한다.
type BookingTripLocker interface {
	LockTrip(ctx context.Context, id domain.ID) error
}

// Bookings는 BookingUseCases를 구현한다. 모두 같은 DB를 가리켜야 한 트랜잭션으로 묶인다.
type Bookings struct {
	Tx    ports.TxManager
	Repo  Repository
	Cards BookingCardWriter
	Read  BookingCardReader
	Trips BookingTripLocker
}

var _ BookingUseCases = (*Bookings)(nil)

func (in BookingConfirm) validate() error {
	card := in.CardID != nil && in.CardID.Valid() && in.CardVersion != nil && *in.CardVersion > 0
	switch {
	case in.Version < 1:
		return invalid("버전")
	case in.Action == BookingCreate && (in.TripID == nil || !in.TripID.Valid() || in.Update != nil),
		in.Action == BookingUpdate && (!card || in.Create != nil),
		in.Action == BookingCancel && (!card || in.Create != nil || in.Update != nil),
		in.Action == BookingDismiss && (in.Create != nil || in.Update != nil):
		return invalid("예약 확정")
	}
	switch in.Action {
	case BookingCreate, BookingUpdate, BookingCancel, BookingDismiss:
		return nil
	}
	return invalid("처리 방법")
}

func (b *Bookings) ConfirmBooking(ctx context.Context, userSub string, scanID domain.ID, in BookingConfirm) (BookingResult, error) {
	var result BookingResult
	if err := in.validate(); err != nil {
		return result, err
	}
	err := b.Tx.WithinTx(ctx, func(ctx context.Context) error {
		scan, err := b.Repo.LockScan(ctx, userSub, scanID)
		if err != nil {
			return err
		}
		if scan.Booking == nil || scan.BookingState == nil {
			return domain.ErrNotFound
		}
		// 다시 인식하는 중이면 곧 초안이 바뀐다.
		if *scan.BookingState != BookingOpen || scan.State == ScanQueued || scan.State == ScanReading {
			return domain.ErrConflict
		}
		if err := kit.CheckVersion(scan.Version, in.Version); err != nil {
			return err
		}
		if in.Action == BookingDismiss {
			scan.BookingState = pointer(BookingDismissed)
		} else {
			card, err := b.apply(ctx, userSub, *scan.Booking, in)
			if err != nil {
				return err
			}
			if in.Action != BookingCancel {
				if err := b.attach(ctx, userSub, scan.Booking.MediaID, card); err != nil {
					return err
				}
			}
			scan.BookingState, scan.BookingAction, scan.BookingCardID = pointer(BookingAccepted), &in.Action, &card.ID
			if in.Action == BookingCancel {
				scan.BookingCardID = nil // 카드의 행을 지웠으므로 가리킬 수 없다
			}
			if scan.TripID == nil {
				scan.TripID = &card.TripID
			}
			result.Card = &card
		}
		result.Scan, err = b.Repo.SaveScan(ctx, userSub, scan, scan.Version)
		return err
	})
	if err != nil {
		return BookingResult{}, err
	}
	return result, nil
}

func (b *Bookings) apply(ctx context.Context, userSub string, draft domain.VoucherDraft, in BookingConfirm) (domain.PlanCard, error) {
	switch in.Action {
	case BookingCreate:
		input := in.Create
		if input == nil {
			day, err := b.day(ctx, *in.TripID, draft.StartAt)
			if err != nil {
				return domain.PlanCard{}, err
			}
			input = &ports.CardCreateInput{DayID: day, Category: draft.Category, Title: draft.Title, StartAt: draft.StartAt, EndAt: draft.EndAt,
				PlaceName: draft.PlaceName, PlaceNameLocal: draft.PlaceNameLocal, CostAmount: draft.CostAmount, CostCurrency: known(draft.CostCurrency),
				BookingRef: draft.BookingRef, Details: draft.Details}
		}
		return b.Cards.CreatePlanCard(ctx, userSub, *in.TripID, *input)
	case BookingUpdate:
		if in.Update != nil {
			input := *in.Update
			input.Version = *in.CardVersion
			return b.Cards.PatchPlanCard(ctx, userSub, *in.CardID, input)
		}
		card, err := b.lock(ctx, *in.CardID, *in.CardVersion)
		if err != nil {
			return card, err
		}
		input, err := b.changes(ctx, card, draft)
		if err != nil {
			return card, err
		}
		return b.Cards.PatchPlanCard(ctx, userSub, card.ID, input)
	}
	// DeletePlanCard는 버전을 확인하지 않으므로 여행을 잠근 뒤 직접 비교한다.
	card, err := b.lock(ctx, *in.CardID, *in.CardVersion)
	if err != nil {
		return card, err
	}
	return card, b.Cards.DeletePlanCard(ctx, userSub, card.ID)
}

func (b *Bookings) lock(ctx context.Context, id domain.ID, version int) (domain.PlanCard, error) {
	card, err := b.Read.Get(ctx, id)
	if err != nil {
		return card, err
	}
	if err := b.Trips.LockTrip(ctx, card.TripID); err != nil {
		return card, err
	}
	if card, err = b.Read.Get(ctx, id); err != nil {
		return card, err
	}
	return card, kit.CheckVersion(card.Version, version)
}

// changes는 초안에 있는 값만 바꾼다. 분류와 상세는 사람이 채운 값이 사라지므로 그대로 둔다.
func (b *Bookings) changes(ctx context.Context, card domain.PlanCard, draft domain.VoucherDraft) (ports.CardPatchInput, error) {
	input := ports.CardPatchInput{Version: card.Version, StartAt: known(draft.StartAt), EndAt: known(draft.EndAt), PlaceName: known(draft.PlaceName),
		PlaceNameLocal: known(draft.PlaceNameLocal), CostAmount: known(draft.CostAmount), BookingRef: known(draft.BookingRef)}
	if draft.Title != "" {
		input.Title = &draft.Title
	}
	if draft.CostAmount != nil { // 금액 없이 통화만 바꾸면 적어 둔 금액의 뜻이 달라진다
		input.CostCurrency = known(draft.CostCurrency)
	}
	if draft.StartAt != nil {
		if draft.EndAt == nil && card.EndAt != nil && card.EndAt.Before(*draft.StartAt) {
			input.EndAt = ports.PatchField[time.Time]{Set: true}
		}
		day, err := b.day(ctx, card.TripID, draft.StartAt)
		if err != nil {
			return input, err
		}
		input.DayID = known(day) // 여행 기간 밖이면 일차를 그대로 둔다
	}
	return input, nil
}

func (b *Bookings) day(ctx context.Context, tripID domain.ID, at *time.Time) (*domain.ID, error) {
	if at == nil {
		return nil, nil
	}
	return b.Repo.BookingDay(ctx, tripID, *at)
}

// attach는 여행 사진으로 저장한 예약표를 카드에 붙인다. 다른 카드에 이미 붙였거나 지운 사진은 그대로 둔다.
func (b *Bookings) attach(ctx context.Context, userSub string, mediaID domain.ID, card domain.PlanCard) error {
	if !mediaID.Valid() {
		return nil
	}
	view, err := b.Cards.GetMedia(ctx, userSub, mediaID)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	media := view.Value
	if media.CardID != nil || media.DeletedAt != nil || media.TripID == nil || *media.TripID != card.TripID {
		return nil
	}
	_, err = b.Cards.PatchMedia(ctx, userSub, mediaID, ports.MediaPatchInput{Version: media.Version, DayID: known(card.DayID), CardID: known(&card.ID)})
	return err
}

// known은 값이 있을 때만 바꾸는 칸이다.
func known[T any](value *T) ports.PatchField[T] {
	return ports.PatchField[T]{Set: value != nil, Value: value}
}
