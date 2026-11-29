package application

import "testing"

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
