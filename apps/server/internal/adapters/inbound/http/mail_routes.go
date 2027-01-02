// listMailMessages는 a.Mail을, confirmBooking은 a.Bookings를 쓴다.

package http

import (
	"context"
	"net/http"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/mailimport"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/receipts"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

func (a *API) ListMailMessages(ctx context.Context, req gen.ListMailMessagesRequestObject) (gen.ListMailMessagesResponseObject, error) {
	if a.Mail == nil {
		return nil, errNotImplemented
	}
	page, err := a.Mail.ListMessages(ctx, sub(ctx), ports.PageRequest{Cursor: req.Params.Cursor, Limit: req.Params.Limit})
	if err != nil {
		return nil, err
	}
	return gen.ListMailMessages200JSONResponse{Items: mapItems(page.Items, mailMessageModel), NextCursor: nullableValue(page.NextCursor)}, nil
}

func mailMessageModel(value mailimport.Message) gen.MailMessage {
	return gen.MailMessage{
		Id:          gen.ID(value.ID),
		ReceivedAt:  value.ReceivedAt,
		Subject:     nullableValue(value.Subject),
		Kind:        nullableValue((*gen.MailMessageKind)(value.Kind)),
		State:       gen.MailMessageState(value.State),
		FailureCode: nullableValue(value.FailureCode),
		ScanIds:     mapItems(value.ScanIDs, fromID),
		CaptureIds:  mapItems(value.CaptureIDs, fromID),
	}
}

func (a *API) ConfirmBooking(ctx context.Context, req gen.ConfirmBookingRequestObject) (gen.ConfirmBookingResponseObject, error) {
	if a.Bookings == nil {
		return nil, errNotImplemented
	}
	input, err := bookingConfirmInput(*req.Body)
	if err != nil {
		return nil, err
	}
	model, err := saveOnce(ctx, a, http.StatusOK, func(ctx context.Context) (receipts.BookingResult, error) {
		return a.Bookings.ConfirmBooking(ctx, sub(ctx), domain.ID(req.Id), input)
	}, func(value receipts.BookingResult) gen.BookingConfirmResult {
		return gen.BookingConfirmResult{Scan: receiptScanModel(value.Scan), Card: nullableValue(mapPointer(value.Card, planCardModel))}
	})
	if err != nil {
		return nil, err
	}
	return gen.ConfirmBooking200JSONResponse(model), nil
}

func bookingConfirmInput(body gen.BookingConfirmRequest) (receipts.BookingConfirm, error) {
	input := receipts.BookingConfirm{Version: int(body.Version), Action: receipts.BookingAction(body.Action), TripID: mapPointer(body.TripId, toID),
		CardID: mapPointer(body.CardId, toID), CardVersion: mapPointer(body.CardVersion, toInt)}
	if body.Create != nil {
		create, err := cardCreateInput(*body.Create)
		if err != nil {
			return input, err
		}
		input.Create = &create
	}
	if body.Update != nil {
		update, err := cardPatchInput(*body.Update)
		if err != nil {
			return input, err
		}
		input.Update = &update
	}
	return input, nil
}

// bookingDraftModel은 스캔의 예약 초안이다. 초안이 없으면 nil이다.
func bookingDraftModel(scan receipts.Scan) *gen.BookingDraft {
	if scan.Booking == nil {
		return nil
	}
	draft := voucherDraftModel(*scan.Booking)
	model := gen.BookingDraft{
		Action:          gen.BookingDraftActionCreate,
		State:           gen.BookingDraftStateOpen,
		BookingRef:      draft.BookingRef,
		Category:        gen.BookingDraftCategory(draft.Category),
		CostAmount:      draft.CostAmount,
		CostCurrency:    draft.CostCurrency,
		Details:         draft.Details,
		EndAt:           draft.EndAt,
		MediaId:         nullableValue[gen.ID](nil),
		PlaceName:       draft.PlaceName,
		PlaceNameLocal:  draft.PlaceNameLocal,
		Previous:        nullableValue(mapPointer(scan.BookingTarget, bookingValuesModel)),
		StartAt:         draft.StartAt,
		SuggestedTripId: nullableValue(mapPointer(scan.SuggestedTripID, fromID)),
		Title:           draft.Title,
	}
	if scan.Booking.MediaID.Valid() {
		model.MediaId = nullableValue(&draft.MediaId)
	}
	if scan.BookingAction != nil {
		model.Action = gen.BookingDraftAction(*scan.BookingAction)
	}
	if scan.BookingState != nil {
		model.State = gen.BookingDraftState(*scan.BookingState)
	}
	// 처리하지 않은 초안의 카드를 지웠으면 대상을 비워 사람이 다시 고르게 한다.
	target, version := scan.BookingCardID, (*gen.Version)(nil)
	if model.State == gen.BookingDraftStateOpen {
		target = nil
		if scan.BookingTarget != nil {
			current := gen.Version(scan.BookingTarget.Version)
			target, version = &scan.BookingTarget.ID, &current
		}
	}
	model.TargetCardId, model.TargetCardVersion = nullableValue(mapPointer(target, fromID)), nullableValue(version)
	return &model
}

func bookingValuesModel(value receipts.BookingCard) gen.BookingValues {
	draft := voucherDraftModel(domain.VoucherDraft{CostAmount: value.CostAmount})
	return gen.BookingValues{
		BookingRef:     nullableValue(value.BookingRef),
		CostAmount:     draft.CostAmount,
		CostCurrency:   nullableValue(value.CostCurrency),
		EndAt:          nullableValue(value.EndAt),
		PlaceName:      nullableValue(value.PlaceName),
		PlaceNameLocal: nullableValue(value.PlaceNameLocal),
		StartAt:        nullableValue(value.StartAt),
		Title:          value.Title,
	}
}
