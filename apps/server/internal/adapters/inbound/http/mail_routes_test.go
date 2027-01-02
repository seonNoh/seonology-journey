package http

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/mailimport"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/receipts"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

func ptrTo[T any](value T) *T { return &value }

// 저장한 처리 방법과 상태를 보내고, 처리하지 않은 초안이면 카드의 지금 값과 버전을 함께 보낸다.
func TestBookingDraftModel(t *testing.T) {
	media, card, trip := stage6ID(3), stage6ID(4), stage6ID(5)
	scan := receipts.Scan{Booking: &domain.VoucherDraft{MediaID: media, Category: domain.CategorySchedule, Title: "예약"}}
	base := func(changes map[string]any) map[string]any {
		want := map[string]any{"action": "create", "state": "open", "media_id": media.String(), "category": "schedule", "title": "예약", "booking_ref": nil,
			"cost_amount": nil, "cost_currency": nil, "start_at": nil, "end_at": nil, "place_name": nil, "place_name_local": nil, "previous": nil,
			"suggested_trip_id": nil, "target_card_id": nil, "target_card_version": nil}
		for key, value := range changes {
			want[key] = value
		}
		return want
	}
	check := func(name string, scan receipts.Scan, want map[string]any) {
		t.Helper()
		if got := jsonOf(t, *bookingDraftModel(scan)); !reflect.DeepEqual(got, want) {
			t.Errorf("%s\n got %v\nwant %v", name, got, want)
		}
	}
	check("새 카드", scan, base(nil))

	scan.Booking.MediaID = domain.ID{}
	scan.BookingAction, scan.BookingState, scan.BookingCardID, scan.SuggestedTripID = ptrTo(receipts.BookingUpdate), ptrTo(receipts.BookingOpen), &card, &trip
	scan.BookingTarget = &receipts.BookingCard{ID: card, Version: 7, Title: "옛 이름", CostAmount: ptrTo(domain.Amount(123450)), CostCurrency: ptrTo("JPY")}
	check("변경", scan, base(map[string]any{"action": "update", "media_id": nil, "target_card_id": card.String(), "target_card_version": 7.0,
		"suggested_trip_id": trip.String(), "previous": map[string]any{"title": "옛 이름", "booking_ref": nil, "start_at": nil, "end_at": nil, "place_name": nil,
			"place_name_local": nil, "cost_amount": 1234.5, "cost_currency": "JPY"}}))

	// 카드를 지웠으면 대상이 없다.
	scan.BookingTarget, scan.SuggestedTripID = nil, nil
	check("지운 카드", scan, base(map[string]any{"action": "update", "media_id": nil}))

	scan.BookingAction, scan.BookingState = ptrTo(receipts.BookingCancel), ptrTo(receipts.BookingAccepted)
	check("처리한 초안", scan, base(map[string]any{"action": "cancel", "state": "accepted", "media_id": nil, "target_card_id": card.String()}))

	if bookingDraftModel(receipts.Scan{}) != nil {
		t.Error("초안이 없는 스캔에 초안을 보냈습니다")
	}
}

type fakeMail struct{ sub string }

func (m *fakeMail) ListMessages(_ context.Context, sub string, _ ports.PageRequest) (ports.Page[mailimport.Message], error) {
	m.sub = sub
	return ports.Page[mailimport.Message]{Items: []mailimport.Message{{ID: stage6ID(1), ReceivedAt: time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC),
		Subject: ptrTo("제목"), Kind: ptrTo(mailimport.KindBooking), State: mailimport.StateDone, ScanIDs: []domain.ID{stage6ID(2)}}}}, nil
}

type fakeBooking struct {
	in  receipts.BookingConfirm
	err error
}

func (b *fakeBooking) ConfirmBooking(_ context.Context, _ string, id domain.ID, in receipts.BookingConfirm) (receipts.BookingResult, error) {
	b.in = in
	return receipts.BookingResult{Scan: receipts.Scan{ID: id, State: receipts.ScanDone}}, b.err
}

func TestMailRoutes(t *testing.T) {
	mail, booking := &fakeMail{}, &fakeBooking{}
	call := func(api *API, method, path, body string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(method, path, strings.NewReader(body))
		if body != "" {
			request.Header.Set("Content-Type", "application/json")
		}
		recorder := httptest.NewRecorder()
		api.Handler().ServeHTTP(recorder, request)
		return recorder
	}
	api := &API{Mail: mail, Bookings: booking}
	got := call(api, http.MethodGet, "/api/v1/mail/messages", "")
	want := `{"items":[{"capture_ids":[],"failure_code":null,"id":"` + stage6ID(1).String() + `","kind":"booking","received_at":"2027-01-02T03:04:05Z","scan_ids":["` +
		stage6ID(2).String() + `"],"state":"done","subject":"제목"}],"nextCursor":null}`
	if got.Code != http.StatusOK || strings.TrimSpace(got.Body.String()) != want {
		t.Errorf("메일 목록 %d\n got %s\nwant %s", got.Code, got.Body, want)
	}

	path := "/api/v1/receipt-scans/" + stage6ID(2).String() + "/booking:confirm"
	body := `{"version":2,"action":"update","card_id":"` + stage6ID(4).String() + `","card_version":3,"update":{"version":3,"title":"새 이름"}}`
	if got = call(api, http.MethodPost, path, body); got.Code != http.StatusOK || !strings.Contains(got.Body.String(), `"card":null`) {
		t.Errorf("확정 %d %s", got.Code, got.Body)
	}
	if in := booking.in; in.Version != 2 || in.Action != receipts.BookingUpdate || *in.CardID != stage6ID(4) || *in.CardVersion != 3 || *in.Update.Title != "새 이름" || in.Create != nil {
		t.Errorf("입력 %+v", in)
	}
	for err, code := range map[error]int{domain.VersionConflictError{CurrentVersion: 4}: 409, domain.ErrConflict: 409, domain.ErrNotFound: 404, domain.ErrValidation: 400} {
		booking.err = err
		if got = call(api, http.MethodPost, path, body); got.Code != code {
			t.Errorf("%v: %d", err, got.Code)
		}
	}
	if got = call(&API{}, http.MethodGet, "/api/v1/mail/messages", ""); got.Code != http.StatusNotImplemented {
		t.Errorf("연결하지 않은 목록 %d", got.Code)
	}
}
