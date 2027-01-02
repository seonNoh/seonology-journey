// listMailMessages는 a.Mail을, confirmBooking은 a.Bookings를 쓴다.

package http

import (
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// bookingDraftModel은 사진에서 읽은 예약 초안이다. 사진의 예약은 항상 새 카드를 제안한다.
func bookingDraftModel(value domain.VoucherDraft) gen.BookingDraft {
	draft := voucherDraftModel(value)
	return gen.BookingDraft{
		Action:         gen.BookingDraftActionCreate,
		State:          gen.BookingDraftStateOpen,
		BookingRef:     draft.BookingRef,
		Category:       gen.BookingDraftCategory(draft.Category),
		CostAmount:     draft.CostAmount,
		CostCurrency:   draft.CostCurrency,
		Details:        draft.Details,
		EndAt:          draft.EndAt,
		MediaId:        nullableValue(&draft.MediaId),
		PlaceName:      draft.PlaceName,
		PlaceNameLocal: draft.PlaceNameLocal,
		StartAt:        draft.StartAt,
		Title:          draft.Title,
	}
}
