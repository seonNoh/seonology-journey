package http

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
)

func stage6ID(last int) domain.ID {
	id, err := domain.ParseID(fmt.Sprintf("01941f29-7c00-7000-8000-%012d", last))
	if err != nil {
		panic(err)
	}
	return id
}

func jsonOf(t *testing.T, value any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var object map[string]any
	if err := json.Unmarshal(raw, &object); err != nil {
		t.Fatal(err)
	}
	return object
}

func TestStage6Models(t *testing.T) {
	id, account, other := stage6ID(1), stage6ID(2), stage6ID(3)
	on, minor, name := domain.Date("2027-01-27"), int64(5000), "渋谷"
	yen := money.Money{Minor: 1200, Currency: "JPY"}
	created := time.Date(2027, 1, 2, 3, 0, 0, 0, time.UTC)
	yenJSON := map[string]any{"minor": 1200.0, "currency": "JPY"}
	for label, c := range map[string]struct {
		model any
		want  map[string]any
	}{
		"정기 지출": {recurringRuleModel(ledger.RecurringRule{ID: id, Name: "월세", Type: ledger.TypeExpense, RRule: "FREQ=MONTHLY", Timezone: "Asia/Tokyo",
			AccountID: account, Amount: yen, LastAmount: &yen, ToleranceBps: 1000, HolidayShift: ledger.ShiftNext, Scope: ledger.ScopeShared, NextOn: &on, Version: 2}),
			map[string]any{"id": id.String(), "name": "월세", "type": "expense", "rrule": "FREQ=MONTHLY", "timezone": "Asia/Tokyo", "account_id": account.String(),
				"to_account_id": nil, "category_id": nil, "merchant_id": nil, "amount": yenJSON, "last_amount": yenJSON, "tolerance_bps": 1000.0,
				"holiday_shift": "next", "scope": "shared", "auto_post": false, "next_on": "2027-01-27", "ended_on": nil, "version": 2.0}},
		"카드 대금": {cardStatementModel(ledger.CardStatement{ID: id, AccountID: account, PeriodEnd: "2027-01-10", DueOn: on, ExpectedMinor: 4384, BilledMinor: &minor,
			State: ledger.StatementBilled, PaymentTransactionID: &other, Version: 3}),
			map[string]any{"id": id.String(), "account_id": account.String(), "period_end": "2027-01-10", "due_on": "2027-01-27", "expected_minor": 4384.0,
				"billed_minor": 5000.0, "state": "billed", "payment_transaction_id": other.String(), "version": 3.0}},
		"적립 목표": {savingsGoalModel(ledger.SavingsGoal{ID: id, Name: "여행", Target: yen, DueOn: &on, SavedMinor: 200, NeededMonthlyMinor: &minor, Version: 1}),
			map[string]any{"id": id.String(), "name": "여행", "target": yenJSON, "due_on": "2027-01-27", "trip_id": nil, "account_id": nil, "monthly_minor": nil,
				"saved_minor": 200.0, "needed_monthly_minor": 5000.0, "closed_at": nil, "version": 1.0}},
		"결제": {captureModel(ledger.Capture{ID: id, Source: ledger.CaptureNFC, Kind: ledger.CapturePayment, State: ledger.CaptureWaiting, OwnerSub: "sub-a",
			Amount: &yen, OccurredOn: &on, OccurredTZ: "Asia/Tokyo", FromStation: &ledger.TransitStation{TransitCode: ledger.TransitCode{Region: 0, Line: 3, Station: 5}, Name: &name},
			ToStation:  &ledger.TransitStation{TransitCode: ledger.TransitCode{Line: 3, Station: 6}},
			Candidates: []ledger.MatchCandidate{{TransactionID: other, Score: 75, BookedOn: on, Total: yen}}, CreatedAt: created, Version: 1}),
			map[string]any{"id": id.String(), "source": "nfc", "kind": "payment", "state": "waiting", "owner_sub": "sub-a", "account_id": nil, "amount": yenJSON,
				"merchant_text": nil, "occurred_at": nil, "occurred_on": "2027-01-27", "card_last4": nil, "transaction_id": nil, "created_at": "2027-01-02T03:00:00Z",
				"from_station": map[string]any{"region": 0.0, "line": 3.0, "station": 5.0, "name": "渋谷"},
				"to_station":   map[string]any{"region": 0.0, "line": 3.0, "station": 6.0, "name": nil},
				"candidates": []any{map[string]any{"transaction_id": other.String(), "score": 75.0, "booked_on": "2027-01-27", "total": yenJSON,
					"merchant_name": nil}}, "version": 1.0}},
		"알림 규칙": {captureRuleModel(ledger.CaptureRule{ID: id, PackageName: "a.b", Issuer: "카드", Spec: json.RawMessage(`{"title":"x"}`), Version: 1}),
			map[string]any{"id": id.String(), "package_name": "a.b", "issuer": "카드", "spec": map[string]any{"title": "x"}, "enabled": false, "version": 1.0}},
		"객체가 아닌 규칙": {captureRuleModel(ledger.CaptureRule{ID: id, Spec: json.RawMessage(`null`)}),
			map[string]any{"id": id.String(), "package_name": "", "issuer": "", "spec": map[string]any{}, "enabled": false, "version": 0.0}},
	} {
		if got := jsonOf(t, c.model); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %v\nwant %v", label, got, c.want)
		}
	}
}

func TestInstallmentRoundTrip(t *testing.T) {
	plan := ledger.Installment{Count: 3, FeeMinor: 300, FirstDue: "2027-02-26"}
	if got := installmentInput(installmentModel(plan)); got != plan {
		t.Errorf("%+v", got)
	}
	var body gen.TransactionPatchRequest
	for raw, want := range map[string]struct {
		set  bool
		plan *ledger.Installment
	}{
		`{"version":1}`:                    {},
		`{"version":1,"installment":null}`: {set: true},
		`{"version":1,"installment":{"count":3,"first_due":"2027-02-26"}}`: {true, &ledger.Installment{Count: 3, FirstDue: "2027-02-26"}},
	} {
		body = gen.TransactionPatchRequest{}
		if err := json.Unmarshal([]byte(raw), &body); err != nil {
			t.Fatal(err)
		}
		patch, err := transactionPatchInput(body)
		if err != nil || patch.Installment.Set != want.set || !reflect.DeepEqual(patch.Installment.Value, want.plan) {
			t.Errorf("%s: %+v, %v", raw, patch.Installment, err)
		}
	}
	model := jsonOf(t, transactionModel(ledger.Transaction{Installment: &plan}))
	if got := model["installment"]; !reflect.DeepEqual(got, map[string]any{"count": 3.0, "fee_minor": 300.0, "first_due": "2027-02-26"}) {
		t.Errorf("거래의 할부 %v", got)
	}
}

// 명세서는 1MiB보다 커도 받고, 5MiB를 넘으면 읽기 전에 거절한다. JSON 검사와 저장 키의 해시는 하지 않는다.
func TestImportPreviewBody(t *testing.T) {
	handler := testMiddleware().Wrap((&API{}).Handler())
	send := func(path string, size int) int {
		t.Helper()
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		file, err := form.CreateFormFile("file", "statement.csv")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.Write(bytes.Repeat([]byte("1"), size)); err != nil {
			t.Fatal(err)
		}
		if err := form.Close(); err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPost, path, &body)
		r.Header.Set("Content-Type", form.FormDataContentType())
		r.Header.Set("Idempotency-Key", ledgerKey)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w.Code
	}
	// 아직 구현하지 않은 요청이므로 본문의 검사를 통과하면 501이다. 구현한 뒤에는 로그인을 확인한다.
	for name, size := range map[string]int{"2MiB": 2 << 20, "5MiB": ledger.MaxImportBytes} {
		if code := send("/api/v1/ledger/imports:preview", size); code == http.StatusBadRequest || code == http.StatusRequestEntityTooLarge {
			t.Errorf("%s: %d", name, code)
		}
	}
	if code := send("/api/v1/ledger/imports:preview", ledger.MaxImportBytes+1<<20); code != http.StatusRequestEntityTooLarge {
		t.Errorf("6MiB: %d", code)
	}
	if code := send("/api/v1/ledger/imports:commit", 10); code != http.StatusBadRequest {
		t.Errorf("JSON이 아닌 확정: %d", code)
	}
	if status, code, _ := errorResponse(fmt.Errorf("줄 수: %w", ledger.ErrTooLarge)); status != 413 || code != "VALIDATION_FAILED" {
		t.Errorf("큰 파일 %d %s", status, code)
	}
	if status, _, message := errorResponse(ledger.ErrNotReady); status != 503 || strings.Contains(message, "키") {
		t.Errorf("설정 없음 %d %s", status, message)
	}
}
