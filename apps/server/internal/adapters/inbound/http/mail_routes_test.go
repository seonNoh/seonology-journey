package http

import (
	"reflect"
	"testing"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// 사진에서 읽은 초안은 새 카드를 제안하고 아직 처리하지 않은 상태이다.
func TestBookingDraftModel(t *testing.T) {
	media := stage6ID(3)
	got := jsonOf(t, bookingDraftModel(domain.VoucherDraft{MediaID: media, Category: domain.CategorySchedule, Title: "예약"}))
	want := map[string]any{"action": "create", "state": "open", "media_id": media.String(), "category": "schedule", "title": "예약", "booking_ref": nil,
		"cost_amount": nil, "cost_currency": nil, "start_at": nil, "end_at": nil, "place_name": nil, "place_name_local": nil}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("\n got %v\nwant %v", got, want)
	}
}
