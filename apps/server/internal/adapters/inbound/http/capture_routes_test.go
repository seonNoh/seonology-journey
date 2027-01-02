package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

func TestTransitCode(t *testing.T) {
	if got, err := transitCode("1-23-204"); err != nil || got != (ledger.TransitCode{Region: 1, Line: 23, Station: 204}) {
		t.Fatalf("%+v %v", got, err)
	}
	for _, value := range []string{"", "1-2", "1-2-3-4", "-1-2-3", "1-2-3000", "a-b-c", "1-2-3\n"} {
		if _, err := transitCode(value); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%q: %v", value, err)
		}
	}
}

// 본문의 카드 번호와 원문은 로그와 오류에 나오지 않는 타입으로 옮긴다.
func TestCaptureInput(t *testing.T) {
	const card, raw = "0123456789abcdef", "가린 문구"
	var body gen.CaptureInput
	source := fmt.Sprintf(`{"id":%q,"source":"nfc","dedup_key":"k","kind":"charge","amount":{"minor":3000,"currency":"JPY"},"occurred_on":"2026-05-10",
		"card_last4":"1234","masked_text":%q,"merchant_text":null,"parsed":{"local_minor":1},"account_id":null,
		"transit":{"card_id":%q,"serial":7,"balance_minor":1000,"process":2,"from":{"region":0,"line":3,"station":5},"to":null}}`, stage6ID(1), raw, card)
	if err := json.Unmarshal([]byte(source), &body); err != nil {
		t.Fatal(err)
	}
	got, err := captureInput(body)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != stage6ID(1) || *got.Kind != ledger.CaptureCharge || got.Amount.Minor != 3000 || *got.OccurredOn != "2026-05-10" || got.AccountID != nil ||
		got.MerchantText != nil || got.MaskedText.Reveal() != raw || got.Transit.CardID.Reveal() != card || got.Transit.Serial != 7 || got.Transit.To != nil ||
		*got.Transit.From != (ledger.TransitCode{Line: 3, Station: 5}) || string(got.Parsed) != `{"local_minor":1}` {
		t.Fatalf("입력 %+v", got)
	}
	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if text := fmt.Sprintf("%+v %+v", got, *got.Transit) + string(encoded); strings.Contains(text, card) || strings.Contains(text, raw) {
		t.Fatal("카드 번호나 원문이 출력됨")
	}
	body.Amount.Currency = "XXX"
	if _, err := captureInput(body); !errors.Is(err, domain.ErrValidation) {
		t.Fatal(err)
	}
}

type stubCaptures struct {
	ledger.CaptureUseCases
	inputs   []ledger.CaptureInput
	resolved ledger.CaptureResolution
	prepared bool
	err      error
}

func (s *stubCaptures) CreateCaptures(_ context.Context, _ string, in []ledger.CaptureInput) (ledger.CaptureBatch, error) {
	s.inputs = in
	return ledger.CaptureBatch{Captures: []ledger.Capture{{ID: in[0].ID, CreatedAt: time.Unix(0, 0), Version: 1}}, Duplicates: 2}, s.err
}

func (s *stubCaptures) PrepareResolve(context.Context, string, domain.ID, ledger.CaptureResolution) error {
	s.prepared = true
	return nil
}

func (s *stubCaptures) ResolveCapture(_ context.Context, _ string, id domain.ID, in ledger.CaptureResolution) (ledger.Capture, error) {
	s.resolved = in
	return ledger.Capture{ID: id, State: ledger.CaptureMatched, Version: 2}, s.err
}

func TestCaptureRoutes(t *testing.T) {
	stub := &stubCaptures{}
	api := &API{Captures: stub}
	created, err := api.CreateCaptures(t.Context(), gen.CreateCapturesRequestObject{Body: &gen.CaptureBatchRequest{Captures: []gen.CaptureInput{{Id: gen.ID(stage6ID(1)), Source: "notification"}}}})
	if result, ok := created.(gen.CreateCaptures200JSONResponse); err != nil || !ok || result.Duplicates != 2 || len(result.Captures) != 1 || len(stub.inputs) != 1 {
		t.Fatalf("%v %+v", err, created)
	}
	stub.err = ledger.ErrNotReady
	_, err = api.CreateCaptures(t.Context(), gen.CreateCapturesRequestObject{Body: &gen.CaptureBatchRequest{Captures: []gen.CaptureInput{{Id: gen.ID(stage6ID(1))}}}})
	if status, _, _ := errorResponse(err); status != 503 {
		t.Fatalf("키가 없을 때 %d", status)
	}
	stub.err = nil
	target := gen.ID(stage6ID(2))
	_, err = api.ResolveCapture(t.Context(), gen.ResolveCaptureRequestObject{Id: gen.ID(stage6ID(1)), Body: &gen.CaptureResolveRequest{Version: 3, Action: "link", TransactionId: &target}})
	if err != nil || !stub.prepared || stub.resolved.Version != 3 || stub.resolved.Action != ledger.CaptureLink || *stub.resolved.TransactionID != stage6ID(2) || stub.resolved.TripID.Set {
		t.Fatalf("%v %+v", err, stub.resolved)
	}
}
