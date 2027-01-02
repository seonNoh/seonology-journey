package receipts

import (
	"context"
	"log/slog"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// BookingAction은 예약 초안을 처리하는 방법이다. 초안의 제안과 다른 방법을 골라도 된다.
type BookingAction string

const (
	BookingCreate  BookingAction = "create"
	BookingUpdate  BookingAction = "update"
	BookingCancel  BookingAction = "cancel"
	BookingDismiss BookingAction = "dismiss"
)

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

func (BookingConfirm) LogValue() slog.Value { return masked }
func (BookingResult) LogValue() slog.Value  { return masked }

// BookingUseCases는 예약 초안을 일정 카드로 확정한다. 카드와 스캔을 한 트랜잭션에서 바꾼다.
type BookingUseCases interface {
	// ConfirmBooking은 이미 처리한 초안이면 domain.ErrConflict, 카드가 바뀌었으면 domain.VersionConflictError이다.
	ConfirmBooking(ctx context.Context, userSub string, scanID domain.ID, in BookingConfirm) (BookingResult, error)
}
