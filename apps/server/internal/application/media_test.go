package application

import (
	"bytes"
	"testing"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// 여행을 정하지 않은 예약표는 초안만 만들고 원본을 여행 사진으로 저장하지 않는다.
func TestParseBookingWithoutTrip(t *testing.T) {
	s, m, _ := defectService(t)
	fake := &voucherFake{}
	s.Parser, s.Storage = fake, fake
	before := len(m.media)
	draft, err := s.ParseBooking(t.Context(), "alice", domain.ID{}, ports.Document{MIMEType: "application/pdf", Body: bytes.NewReader([]byte("%PDF-1.7 voucher"))})
	noError(t, err)
	if draft.MediaID.Valid() || draft.Details == nil || fake.puts != 0 || len(m.media) != before {
		t.Fatalf("media = %s, puts = %d", draft.MediaID, fake.puts)
	}
}

func TestQuickTimeUploadMIME(t *testing.T) {
	for _, tc := range []struct {
		name   string
		header string
		want   bool
	}{
		{"quicktime compatible brand", "\x00\x00\x00\x18ftypisom\x00\x00\x00\x00isomqt  ", true},
		{"quicktime only as major brand", "\x00\x00\x00\x14ftypqt  \x00\x00\x00\x00isom", false},
		{"brand outside the box", "\x00\x00\x00\x14ftypisom\x00\x00\x00\x00isomqt  ", false},
		{"truncated box", "\x00\x00\x00\x18ftypqt  \x00\x00\x00\x00qt  ", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := matchesUploadMIME([]byte(tc.header), quickTimeMIME); got != tc.want {
				t.Fatalf("QuickTime MIME match = %t, want %t", got, tc.want)
			}
		})
	}
}
