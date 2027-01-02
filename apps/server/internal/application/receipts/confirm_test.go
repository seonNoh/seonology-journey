package receipts

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/receipt"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// parsed는 인식까지 마친 영수증이다.
func parsed(t *testing.T, visibility ledger.Visibility, changes map[string]any) (fixture, Receipt) {
	t.Helper()
	f := newFixture(t, answer{raw: document(t, changes)}, answer{raw: document(t, changes)})
	id, job := f.submit(t, owner, visibility, nil, jpegFile(t, 1))
	f.run(t, job)
	found := f.of(t, id)
	if len(found) != 1 {
		t.Fatalf("상태 %s, 코드 %s", f.db.scans[id].State, trimmed(f.db.scans[id].FailureCode))
	}
	current, err := f.GetReceipt(t.Context(), owner, found[0].ID)
	must(t, err)
	return f, current
}

func (f fixture) confirmed(t *testing.T, current Receipt, in ConfirmInput) ConfirmResult {
	t.Helper()
	in.Version = current.Version
	result, err := f.ConfirmReceipt(t.Context(), owner, current.ID, in)
	must(t, err)
	return result
}

func amounts(transaction ledger.Transaction) map[domain.ID]int64 {
	found := map[domain.ID]int64{}
	for _, split := range transaction.Splits {
		found[split.CategoryID] += split.Amount.Minor
	}
	return found
}

func TestConfirmSplits(t *testing.T) {
	food, living := categoryID("food.grocery"), categoryID("living")
	for name, test := range map[string]struct {
		in    ConfirmInput
		total int64
		want  map[domain.ID]int64
	}{
		"품목별":       {ConfirmInput{SplitByItem: true}, 500, map[domain.ID]int64{food: 200, living: 300}},
		"한 분류":      {ConfirmInput{}, 500, map[domain.ID]int64{food: 500}},
		"고른 분류":     {ConfirmInput{CategoryID: &living}, 500, map[domain.ID]int64{living: 500}},
		"우리 부담":     {ConfirmInput{OurShareMinor: pointer(int64(251))}, 251, map[domain.ID]int64{food: 251}},
		"우리 부담 품목별": {ConfirmInput{OurShareMinor: pointer(int64(250)), SplitByItem: true}, 250, map[domain.ID]int64{food: 100, living: 150}},
	} {
		t.Run(name, func(t *testing.T) {
			f, current := parsed(t, ledger.VisibilityShared, nil)
			result := f.confirmed(t, current, test.in)
			if result.Transaction.Total.Minor != test.total || len(amounts(result.Transaction)) != len(test.want) {
				t.Fatalf("거래 금액 %d, 분류 %d개", result.Transaction.Total.Minor, len(result.Transaction.Splits))
			}
			for id, want := range test.want {
				if got := amounts(result.Transaction)[id]; got != want {
					t.Errorf("분류 금액 %d, 원하는 값 %d", got, want)
				}
			}
			got := result.Receipt
			if got.ReviewState != ReviewConfirmed || trimmed(got.ConfirmedBy) != owner || *got.TotalMinor != 500 || !slices.Equal(result.Transaction.ReceiptIDs, []domain.ID{got.ID}) {
				t.Errorf("영수증 상태 %s, 합계 %d", got.ReviewState, *got.TotalMinor)
			}
		})
	}
}

func TestConfirmAgain(t *testing.T) {
	t.Run("금액을 고치면 같은 거래를 고침", func(t *testing.T) {
		f, current := parsed(t, ledger.VisibilityShared, nil)
		first := f.confirmed(t, current, ConfirmInput{SplitByItem: true})
		patched, err := f.PatchReceipt(t.Context(), owner, current.ID, ReceiptPatch{Version: first.Receipt.Version, TotalMinor: pointer(int64(700))})
		must(t, err)
		second := f.confirmed(t, patched, ConfirmInput{})
		if len(f.db.transactions) != 1 || second.Transaction.ID != first.Transaction.ID || second.Transaction.Total.Minor != 700 {
			t.Errorf("거래 %d건, 금액 %d", len(f.db.transactions), second.Transaction.Total.Minor)
		}
	})
	t.Run("옛 버전", func(t *testing.T) {
		f, current := parsed(t, ledger.VisibilityShared, nil)
		f.confirmed(t, current, ConfirmInput{})
		var conflict domain.VersionConflictError
		if _, err := f.ConfirmReceipt(t.Context(), owner, current.ID, ConfirmInput{Version: current.Version}); !errors.As(err, &conflict) || len(f.db.transactions) != 1 {
			t.Errorf("오류 %v", err)
		}
	})
	t.Run("기존 거래에 붙였다가 나눔", func(t *testing.T) {
		f, current := parsed(t, ledger.VisibilityShared, nil)
		manual := newTestID(t)
		f.db.transactions[manual] = ledger.Transaction{ID: manual, Type: ledger.TypeExpense, Status: ledger.StatusPosted, Visibility: ledger.VisibilityShared,
			Total: money.Money{Minor: 510, Currency: "JPY"}, Version: 1}
		joined := f.confirmed(t, current, ConfirmInput{TransactionID: &manual})
		if joined.Transaction.ID != manual || joined.Transaction.Total.Minor != 510 || len(f.db.transactions) != 1 {
			t.Fatalf("붙인 거래의 금액 %d, 거래 %d건", joined.Transaction.Total.Minor, len(f.db.transactions))
		}
		divided := f.confirmed(t, joined.Receipt, ConfirmInput{})
		if divided.Transaction.ID == manual || len(f.db.transactions) != 2 || f.db.transactions[manual].DeletedAt != nil {
			t.Errorf("거래 %d건", len(f.db.transactions))
		}
		if left, err := f.db.GetTransaction(t.Context(), owner, manual); err != nil || len(left.ReceiptIDs) != 0 || left.Version != joined.Transaction.Version+1 {
			t.Error("앞의 거래에서 영수증을 떼지 않았습니다")
		}
	})
	t.Run("상대의 개인 거래", func(t *testing.T) {
		f, current := parsed(t, ledger.VisibilityShared, nil)
		hidden := newTestID(t)
		f.db.transactions[hidden] = ledger.Transaction{ID: hidden, Type: ledger.TypeExpense, Visibility: ledger.VisibilityPrivate, CreatedBy: partner, Version: 1}
		if _, err := f.ConfirmReceipt(t.Context(), owner, current.ID, ConfirmInput{Version: current.Version, TransactionID: &hidden}); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("오류 %v", err)
		}
	})
}

func TestConfirmRejectsIncomplete(t *testing.T) {
	for name, test := range map[string]struct {
		changes map[string]any
		in      ConfirmInput
	}{
		"합계 없음":   {map[string]any{"total": nil}, ConfirmInput{}},
		"통화 없음":   {map[string]any{"currency": nil}, ConfirmInput{}},
		"날짜 없음":   {map[string]any{"issued_date": nil, "issued_time": nil}, ConfirmInput{}},
		"큰 우리 부담": {nil, ConfirmInput{OurShareMinor: pointer(int64(501))}},
		"계정 모름":   {map[string]any{"payments": []any{}}, ConfirmInput{}},
	} {
		t.Run(name, func(t *testing.T) {
			f, current := parsed(t, ledger.VisibilityShared, test.changes)
			test.in.Version = current.Version
			if _, err := f.ConfirmReceipt(t.Context(), owner, current.ID, test.in); !errors.Is(err, domain.ErrValidation) || len(f.db.transactions) != 0 {
				t.Errorf("오류 %v", err)
			}
			if got := f.db.receipts[current.ID]; got.ReviewState != ReviewNeeded {
				t.Errorf("상태 %s", got.ReviewState)
			}
		})
	}
}

func TestConfirmWithPoints(t *testing.T) {
	changes := map[string]any{"points_used": 100, "payments": []any{
		map[string]any{"method": "credit", "brand": nil, "last4": "1234", "amount": 400, "foreign_amount": nil, "foreign_currency": nil},
		map[string]any{"method": "points", "brand": nil, "last4": nil, "amount": 100, "foreign_amount": nil, "foreign_currency": nil}}}
	t.Run("포인트 계정 있음", func(t *testing.T) {
		f := newFixture(t, answer{raw: document(t, changes)}, answer{raw: document(t, changes)})
		wallet := ledger.Account{ID: newTestID(t), Kind: ledger.AccountPoints, Currency: "JPY"}
		f.db.accounts = append(f.db.accounts, wallet)
		id, job := f.submit(t, owner, ledger.VisibilityShared, nil, jpegFile(t, 1))
		f.run(t, job)
		f.confirmed(t, f.of(t, id)[0], ConfirmInput{AccountID: &f.db.accounts[0].ID, CategoryID: pointer(categoryID("living"))})
		in := f.db.inputs[0]
		if in.Total.Minor != 500 || in.AccountID != nil || len(in.Entries) != 2 || in.Entries[0].AmountMinor != -400 || in.Entries[1].AmountMinor != -100 ||
			in.Entries[1].AccountID != wallet.ID {
			t.Errorf("거래 금액 %d, 계정 줄 %+v", in.Total.Minor, in.Entries)
		}
	})
	t.Run("포인트 계정 없음", func(t *testing.T) {
		f, current := parsed(t, ledger.VisibilityShared, changes)
		f.confirmed(t, current, ConfirmInput{})
		if in := f.db.inputs[0]; in.Total.Minor != 400 || len(in.Entries) != 0 {
			t.Errorf("거래 금액 %d", in.Total.Minor)
		}
	})
}

func TestConfirmWithoutTime(t *testing.T) {
	f, current := parsed(t, ledger.VisibilityShared, map[string]any{"issued_time": nil})
	f.confirmed(t, current, ConfirmInput{})
	if in := f.db.inputs[0]; !in.OccurredAt.Equal(time.Date(2027, 1, 1, 3, 0, 0, 0, time.UTC)) || in.OccurredTZ != "Asia/Tokyo" {
		t.Errorf("거래 시각 %s %s", in.OccurredAt, in.OccurredTZ)
	}
}

func TestPrepareConfirm(t *testing.T) {
	f, current := parsed(t, ledger.VisibilityShared, nil)
	must(t, f.PrepareConfirm(t.Context(), owner, current.ID))
	if len(f.db.rates) != 0 {
		t.Error("엔 영수증의 환율을 받았습니다")
	}
	f, current = parsed(t, ledger.VisibilityShared, map[string]any{"currency": "KRW"})
	must(t, f.PrepareConfirm(t.Context(), owner, current.ID))
	if !slices.Equal(f.db.rates, []string{"KRW"}) {
		t.Errorf("환율 %v", f.db.rates)
	}
}

func TestPatchReceipt(t *testing.T) {
	f, current := parsed(t, ledger.VisibilityShared, map[string]any{"total": 700, "payments": []any{}, "unsure": []string{"total", "items[1].amount", "branch"}})
	merchant := newTestID(t)
	items := []ReceiptItemInput{{ID: &current.Items[1].ID, NameRaw: "洗剤 500ml", AmountMinor: 500, CategoryID: pointer(categoryID("food.grocery"))}, {NameRaw: "袋", AmountMinor: 200}}
	got, err := f.PatchReceipt(t.Context(), owner, current.ID, ReceiptPatch{Version: current.Version, TotalMinor: pointer(int64(700)), Items: &items,
		MerchantName: ports.PatchField[string]{Set: true, Value: pointer(" 新しい店 ")}, MerchantID: ports.PatchField[domain.ID]{Set: true, Value: &merchant}})
	must(t, err)
	if got.Version != current.Version+1 || *got.MerchantName != "新しい店" || *got.MerchantID != merchant || len(got.Items) != 2 {
		t.Errorf("버전 %d, 가게 %s, 품목 %d개", got.Version, *got.MerchantName, len(got.Items))
	}
	if first := got.Items[0]; first.ID != current.Items[1].ID || first.Line != 1 || *first.SizeValue != "500" || *first.CategorySource != ledger.ClassifiedByUser {
		t.Errorf("고친 품목 %+v", first)
	}
	if !slices.Equal(got.Unsure, []string{"total", "branch"}) {
		t.Errorf("unsure %v", got.Unsure)
	}
	if slices.ContainsFunc(got.Checks, func(check receipt.Check) bool { return !check.Passed }) {
		t.Errorf("고친 값으로 계산을 다시 하지 않았습니다: %+v", got.Checks)
	}
	fields := make([]string, 0)
	for _, correction := range f.db.corrections {
		fields = append(fields, correction.Field)
		if correction.After == nil || correction.Field == "merchant_name" && (*correction.Before != "テスト商店" || *correction.After != "新しい店") {
			t.Errorf("%s의 앞뒤 값이 다릅니다", correction.Field)
		}
	}
	if !slices.Equal(fields, []string{"merchant_name", "merchant_id", "items"}) {
		t.Errorf("고친 칸 %v", fields)
	}
	if !slices.Equal(f.db.aliases, []string{money.NormalizeMerchant("新しい店")}) {
		t.Errorf("별칭 %v", f.db.aliases)
	}
	var conflict domain.VersionConflictError
	if _, err := f.PatchReceipt(t.Context(), owner, current.ID, ReceiptPatch{Version: current.Version}); !errors.As(err, &conflict) {
		t.Errorf("옛 버전: %v", err)
	}
}

func TestPatchTime(t *testing.T) {
	f, current := parsed(t, ledger.VisibilityShared, nil)
	got, err := f.PatchReceipt(t.Context(), owner, current.ID, ReceiptPatch{Version: current.Version, IssuedOn: pointer(domain.Date("2026-12-31"))})
	must(t, err)
	if !got.IssuedAt.Equal(time.Date(2026, 12, 31, 2, 30, 0, 0, time.UTC)) || *got.IssuedOn != "2026-12-31" {
		t.Errorf("날짜만 고친 시각 %s", got.IssuedAt)
	}
	midnight := time.Date(2026, 12, 31, 15, 10, 0, 0, time.UTC)
	got, err = f.PatchReceipt(t.Context(), owner, current.ID, ReceiptPatch{Version: got.Version, IssuedAt: ports.PatchField[time.Time]{Set: true, Value: &midnight}})
	must(t, err)
	if *got.IssuedOn != "2027-01-01" {
		t.Errorf("시각만 고친 날짜 %s", *got.IssuedOn)
	}
	got, err = f.PatchReceipt(t.Context(), owner, current.ID, ReceiptPatch{Version: got.Version, IssuedTZ: pointer("Australia/Sydney")})
	must(t, err)
	if !got.IssuedAt.Equal(time.Date(2026, 12, 31, 13, 10, 0, 0, time.UTC)) || *got.IssuedOn != "2027-01-01" {
		t.Errorf("시간대만 고친 시각 %s", got.IssuedAt)
	}
}

func TestPatchRejects(t *testing.T) {
	f, current := parsed(t, ledger.VisibilityShared, nil)
	unknown := newTestID(t)
	row := ReceiptItemInput{ID: &current.Items[0].ID, NameRaw: "a"}
	for name, in := range map[string]ReceiptPatch{
		"종류":      {Kind: pointer(receipt.Kind("gift"))},
		"통화":      {Currency: pointer("ZZZ")},
		"긴 이름":    {MerchantName: ports.PatchField[string]{Set: true, Value: pointer(strings.Repeat("가", 201))}},
		"인원":      {People: ports.PatchField[int]{Set: true, Value: pointer(0)}},
		"날짜":      {IssuedOn: pointer(domain.Date("2027-02-30"))},
		"모르는 품목":  {Items: &[]ReceiptItemInput{{ID: &unknown, NameRaw: "a"}}},
		"같은 품목":   {Items: &[]ReceiptItemInput{row, row}},
		"이름 없음":   {Items: &[]ReceiptItemInput{{NameRaw: " "}}},
		"수량":      {Items: &[]ReceiptItemInput{{NameRaw: "a", Quantity: pointer("1e3")}}},
		"거래 공개범위": {Visibility: pointer(ledger.Visibility("total_only"))},
	} {
		t.Run(name, func(t *testing.T) {
			in.Version = current.Version
			if _, err := f.PatchReceipt(t.Context(), owner, current.ID, in); !errors.Is(err, domain.ErrValidation) {
				t.Errorf("오류 %v", err)
			}
		})
	}
	if len(f.db.corrections) != 0 {
		t.Error("거절한 수정을 기록했습니다")
	}
}

func TestPatchVisibility(t *testing.T) {
	f, current := parsed(t, ledger.VisibilityShared, nil)
	result := f.confirmed(t, current, ConfirmInput{})
	private := ReceiptPatch{Version: result.Receipt.Version, Visibility: pointer(ledger.VisibilityPrivate)}
	if _, err := f.PatchReceipt(t.Context(), partner, current.ID, private); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("상대가 공개 범위를 바꿨습니다: %v", err)
	}
	got, err := f.PatchReceipt(t.Context(), owner, current.ID, private)
	must(t, err)
	if got.Visibility != ledger.VisibilityPrivate || f.db.scans[current.ScanID].Visibility != ledger.VisibilityPrivate ||
		f.db.transactions[result.Transaction.ID].Visibility != ledger.VisibilityPrivate {
		t.Error("스캔, 영수증, 거래의 공개 범위가 다릅니다")
	}
	if _, err := f.GetReceipt(t.Context(), partner, current.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("상대가 개인 영수증을 볼 수 있습니다: %v", err)
	}
	if _, err := f.PatchReceipt(t.Context(), partner, current.ID, ReceiptPatch{Version: got.Version}); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("상대가 개인 영수증을 고쳤습니다: %v", err)
	}
}

func TestRejectReceipt(t *testing.T) {
	t.Run("만든 거래는 휴지통", func(t *testing.T) {
		f, current := parsed(t, ledger.VisibilityShared, nil)
		result := f.confirmed(t, current, ConfirmInput{})
		got, err := f.RejectReceipt(t.Context(), owner, current.ID, result.Receipt.Version)
		must(t, err)
		if got.ReviewState != ReviewRejected || got.TransactionID != nil || !slices.Equal(f.db.deleted, []domain.ID{result.Transaction.ID}) {
			t.Errorf("상태 %s, 지운 거래 %d건", got.ReviewState, len(f.db.deleted))
		}
		// 다시 확정하면 새 거래를 만든다.
		again := f.confirmed(t, got, ConfirmInput{})
		if again.Transaction.ID == result.Transaction.ID || again.Transaction.DeletedAt != nil {
			t.Error("휴지통의 거래를 다시 썼습니다")
		}
	})
	t.Run("붙인 거래는 남김", func(t *testing.T) {
		f, current := parsed(t, ledger.VisibilityShared, nil)
		manual := newTestID(t)
		f.db.transactions[manual] = ledger.Transaction{ID: manual, Type: ledger.TypeExpense, Visibility: ledger.VisibilityShared, Total: money.Money{Minor: 500, Currency: "JPY"}, Version: 1}
		joined := f.confirmed(t, current, ConfirmInput{TransactionID: &manual})
		_, err := f.RejectReceipt(t.Context(), owner, current.ID, joined.Receipt.Version)
		must(t, err)
		if len(f.db.deleted) != 0 {
			t.Error("붙인 거래를 지웠습니다")
		}
	})
}

// 사람이 영수증을 결제의 초안에 붙이면 영수증의 가게와 시각을 쓴다. 금액은 결제의 값을 유지한다.
func TestConfirmIntoCaptureDraft(t *testing.T) {
	for _, draft := range []bool{true, false} {
		f, current := parsed(t, ledger.VisibilityShared, nil)
		capture, err := newID()
		must(t, err)
		id := capture
		if draft {
			id[15] ^= 1
		} else {
			id, err = newID()
			must(t, err)
		}
		account, category, needed := categoryID("card"), categoryID("misc"), ledger.ReviewNeeded
		made := time.Date(2026, 12, 20, 1, 0, 0, 0, time.UTC)
		tx, err := f.Ledger.Create(t.Context(), owner, ledger.TransactionInput{ID: id, Type: ledger.TypeExpense, OccurredAt: made, OccurredTZ: "Asia/Tokyo",
			Total: money.Money{Minor: 500, Currency: "JPY"}, MerchantName: pointer("알림의 이름"), AccountID: &account, ReviewState: &needed,
			Splits:     []ledger.SplitInput{{CategoryID: category, AmountMinor: 500}},
			Visibility: pointer(ledger.VisibilityShared)})
		must(t, err)
		stored := f.db.transactions[tx.ID]
		stored.CaptureIDs = []domain.ID{capture}
		f.db.transactions[tx.ID] = stored
		got := f.confirmed(t, current, ConfirmInput{TransactionID: &tx.ID}).Transaction
		patch := f.db.patches[len(f.db.patches)-1]
		if patch.MerchantName.Set != draft || (patch.OccurredAt != nil) != draft || (got.Splits[0].CategoryID != category) != draft {
			t.Errorf("초안 %v: 가게 %v, 시각 %v, 분류 %v", draft, patch.MerchantName.Set, patch.OccurredAt, got.Splits[0].CategoryID)
		}
		if draft && (*patch.MerchantName.Value != *current.MerchantName || !patch.OccurredAt.Equal(*current.IssuedAt)) {
			t.Error("영수증과 다른 값으로 바꿈")
		}
		if got.Total.Minor != 500 || *patch.ReviewState != ledger.ReviewConfirmed {
			t.Errorf("거래 %d, %s", got.Total.Minor, *patch.ReviewState)
		}
	}
}
