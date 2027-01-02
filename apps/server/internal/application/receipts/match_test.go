package receipts

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/receipt"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const matchOwner = "sub-a"

// matchID의 순서는 만든 순서이다.
func matchID(n byte) domain.ID { return domain.ID{5: n, 6: 0x70, 8: 0x80, 15: 1} }

func ptr[T any](value T) *T { return &value }

// matchWorld는 Matcher가 쓰는 저장소를 메모리로 대신한다.
type matchWorld struct {
	receipts     map[domain.ID]Receipt
	files        map[domain.ID][]ScanFile
	transactions map[domain.ID]ledger.Transaction
	cards        map[domain.ID]string
	saves        int
	patches      []ledger.TransactionPatch
	jobs         []kit.Job
}

func newMatchWorld() *matchWorld {
	return &matchWorld{receipts: map[domain.ID]Receipt{}, files: map[domain.ID][]ScanFile{},
		transactions: map[domain.ID]ledger.Transaction{}, cards: map[domain.ID]string{}}
}

func (w *matchWorld) matcher() *Matcher {
	return &Matcher{Tx: w, Jobs: w, Receipts: w, Targets: w, Transactions: w, Ledger: w}
}

func (w *matchWorld) WithinTx(ctx context.Context, run func(context.Context) error) error {
	return run(ctx)
}

func (w *matchWorld) EnqueueJob(_ context.Context, job kit.Job) (bool, error) {
	w.jobs = append(w.jobs, job)
	return true, nil
}

func (w *matchWorld) Scan(_ context.Context, _ string, id domain.ID) (Scan, error) {
	return Scan{ID: id, Files: w.files[id]}, nil
}

func (w *matchWorld) Receipt(_ context.Context, userSub string, id domain.ID) (Receipt, error) {
	value, ok := w.receipts[id]
	if !ok || value.Visibility == ledger.VisibilityPrivate && value.OwnerSub != userSub {
		return Receipt{}, domain.ErrNotFound
	}
	return value, nil
}

func (w *matchWorld) LockReceipt(ctx context.Context, userSub string, id domain.ID) (Receipt, error) {
	return w.Receipt(ctx, userSub, id)
}

func (w *matchWorld) SaveReceipt(_ context.Context, _ string, value Receipt, expected int) (Receipt, error) {
	if w.receipts[value.ID].Version != expected {
		return Receipt{}, domain.VersionConflictError{CurrentVersion: w.receipts[value.ID].Version}
	}
	value.Version++
	w.receipts[value.ID] = value
	w.saves++
	return value, nil
}

func (w *matchWorld) DuplicateCandidates(_ context.Context, userSub string, own DuplicateCandidate) ([]DuplicateCandidate, error) {
	var found []DuplicateCandidate
	for _, value := range w.receipts {
		hidden := value.Visibility == ledger.VisibilityPrivate && value.OwnerSub != userSub
		if hidden || value.ID == own.ReceiptID || value.ReviewState == ReviewDuplicate || value.ReviewState == ReviewRejected {
			continue
		}
		found = append(found, DuplicateCandidate{ReceiptID: value.ID, TransactionID: value.TransactionID,
			Fingerprint: NewFingerprint(value, w.files[value.ScanID])})
	}
	return found, nil
}

func (w *matchWorld) attached(id domain.ID) []domain.ID {
	var ids []domain.ID
	for _, value := range w.receipts {
		if sameValue(value.TransactionID, &id) {
			ids = append(ids, value.ID)
		}
	}
	return ids
}

func (w *matchWorld) MatchTargets(_ context.Context, userSub string, query MatchQuery) ([]MatchTarget, error) {
	var found []MatchTarget
	for id, value := range w.transactions {
		hidden := value.Visibility == ledger.VisibilityPrivate && value.CreatedBy != userSub
		if hidden || value.DeletedAt != nil || value.Total.Minor != max(query.Total.Minor, -query.Total.Minor) || value.Total.Currency != query.Total.Currency ||
			(value.Type == ledger.TypeRefund) != (query.Total.Minor < 0) || value.BookedOn < query.From || value.BookedOn > query.To {
			continue
		}
		target := MatchTarget{TransactionID: id, Version: value.Version, OccurredAt: value.OccurredAt, BookedOn: value.BookedOn,
			Total: value.Total, MerchantName: value.MerchantName, ReceiptIDs: w.attached(id)}
		if card, ok := w.cards[id]; ok {
			target.Last4 = &card
		}
		found = append(found, target)
	}
	return found, nil
}

func (w *matchWorld) LockTransactions(_ context.Context, _ string, ids []domain.ID) ([]ledger.Transaction, error) {
	var found []ledger.Transaction
	for _, id := range ids {
		if value, ok := w.transactions[id]; ok && value.DeletedAt == nil {
			value.ReceiptIDs = w.attached(id)
			found = append(found, value)
		}
	}
	return found, nil
}

func (w *matchWorld) CreateTransaction(ctx context.Context, userSub string, in ledger.TransactionInput) (ledger.Transaction, error) {
	return w.Create(ctx, userSub, in)
}

func (w *matchWorld) Create(_ context.Context, userSub string, in ledger.TransactionInput) (ledger.Transaction, error) {
	value := ledger.Transaction{ID: in.ID, Type: in.Type, Status: ledger.StatusPosted, ReviewState: ledger.ReviewConfirmed, OccurredAt: in.OccurredAt,
		BookedOn: domain.Date(in.OccurredAt.In(time.FixedZone("JST", 9*60*60)).Format(time.DateOnly)), Total: in.Total, MerchantName: in.MerchantName,
		Visibility: *in.Visibility, CreatedBy: userSub, Version: 1}
	if in.ReviewState != nil {
		value.ReviewState = *in.ReviewState
	}
	w.transactions[value.ID] = value
	return value, nil
}

func (w *matchWorld) GetTransaction(ctx context.Context, userSub string, id domain.ID) (ledger.Transaction, error) {
	found, err := w.LockTransactions(ctx, userSub, []domain.ID{id})
	if err != nil || len(found) == 0 {
		return ledger.Transaction{}, domain.ErrNotFound
	}
	return found[0], nil
}

// 확정에 쓰지 않는 함수는 비워 둔다. 부르면 시험이 멈춘다.
type (
	unusedRepository struct{ Repository }
	unusedLedger     struct{ Ledger }
	confirmRepo      struct {
		*matchWorld
		unusedRepository
	}
	confirmLedger struct {
		*matchWorld
		unusedLedger
	}
)

func (w *matchWorld) Patch(_ context.Context, _ string, id domain.ID, in ledger.TransactionPatch) (ledger.Transaction, error) {
	value := w.transactions[id]
	if value.Version != in.Version {
		return value, domain.VersionConflictError{CurrentVersion: value.Version}
	}
	if in.MerchantName.Set {
		value.MerchantName = in.MerchantName.Value
	}
	if in.ReviewState != nil {
		value.ReviewState = *in.ReviewState
	}
	value.Version++
	w.transactions[id] = value
	w.patches = append(w.patches, in)
	return value, nil
}

func (w *matchWorld) Delete(_ context.Context, _ string, id domain.ID) error {
	value := w.transactions[id]
	value.DeletedAt = ptr(time.Now())
	w.transactions[id] = value
	return nil
}

// receipt는 12시 정각에 프레시마트에서 1,200엔을 낸 영수증이다.
func (w *matchWorld) receipt(n byte, change func(*Receipt)) Receipt {
	value := Receipt{ID: matchID(n), ScanID: matchID(100 + n), Pages: []int{1}, Kind: receipt.KindSale, MerchantName: ptr("프레시마트"),
		IssuedAt: ptr(time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)), IssuedTZ: ptr("Asia/Tokyo"), IssuedOn: ptr(domain.Date("2026-12-20")),
		TimeKnown: true, Currency: ptr("JPY"), TotalMinor: ptr(int64(1200)), ReviewState: ReviewNeeded,
		Visibility: ledger.VisibilityShared, OwnerSub: matchOwner, Version: 1}
	if change != nil {
		change(&value)
	}
	w.receipts[value.ID] = value
	if w.files[value.ScanID] == nil {
		w.files[value.ScanID] = []ScanFile{{Page: 1, SHA256Hex: "sha-" + string(rune('a'+n))}}
	}
	return value
}

// transaction은 minutes분 뒤에 같은 가게에서 1,200엔을 낸 지출이다.
func (w *matchWorld) transaction(n byte, minutes int, change func(*ledger.Transaction)) ledger.Transaction {
	value := ledger.Transaction{ID: matchID(n), Type: ledger.TypeExpense, Status: ledger.StatusPosted, ReviewState: ledger.ReviewConfirmed,
		OccurredAt: time.Date(2026, 12, 20, 3, minutes, 30, 0, time.UTC), BookedOn: "2026-12-20", Total: money.Money{Minor: 1200, Currency: "JPY"},
		MerchantName: ptr("프레시마트"), Visibility: ledger.VisibilityShared, CreatedBy: matchOwner, Version: 1}
	if change != nil {
		change(&value)
	}
	w.transactions[value.ID] = value
	return value
}

func (w *matchWorld) run(t *testing.T, value Receipt) Receipt {
	t.Helper()
	payload, err := json.Marshal(MatchPayload{ReceiptID: value.ID, Version: value.Version})
	if err != nil {
		t.Fatal(err)
	}
	owner := value.OwnerSub
	if err := w.matcher().JobHandlers()[MatchJob](context.Background(), domain.OutboxJob{Payload: payload, OwnerSub: &owner}); err != nil {
		t.Fatal(err)
	}
	return w.receipts[value.ID]
}

func TestMatchLink(t *testing.T) {
	private := func(value *ledger.Transaction) { value.Visibility = ledger.VisibilityPrivate }
	card := func(last4 string) func(*Receipt) {
		return func(value *Receipt) { value.Payments = []ReceiptPayment{{Last4: &last4}} }
	}
	tests := map[string]struct {
		receipt func(*Receipt)
		setup   func(*matchWorld)
		linked  bool
		matches []int // 확인 화면에 보여 줄 후보의 점수
	}{
		"가게와 시각이 같으면 연결": {setup: func(w *matchWorld) { w.transaction(50, 5, nil) }, linked: true},
		"10분은 75점이라 후보":  {setup: func(w *matchWorld) { w.transaction(50, 10, nil) }, matches: []int{75}},
		"카드가 같으면 10분도 연결": {receipt: card("1234"), linked: true, setup: func(w *matchWorld) {
			w.transaction(50, 10, nil)
			w.cards[matchID(50)] = "1234"
		}},
		"카드가 다르면 제외": {receipt: card("1234"), setup: func(w *matchWorld) {
			w.transaction(50, 0, nil)
			w.cards[matchID(50)] = "9999"
		}},
		"낮은 점수는 후보가 아님": {setup: func(w *matchWorld) {
			w.transaction(50, 300, func(value *ledger.Transaction) { value.MerchantName = nil })
		}},
		"다음 후보와 15점 차이가 없으면 후보": {matches: []int{85, 75}, setup: func(w *matchWorld) {
			w.transaction(50, 0, nil)
			w.transaction(51, 5, func(value *ledger.Transaction) { value.MerchantName = nil })
		}},
		"10분 안에 같은 금액이 두 번이면 후보": {receipt: card("1234"), matches: []int{100, 75}, setup: func(w *matchWorld) {
			w.transaction(50, 0, nil)
			w.cards[matchID(50)] = "1234"
			w.transaction(51, 9, nil)
		}},
		"같은 금액의 다른 영수증이 가까우면 후보": {matches: []int{85}, setup: func(w *matchWorld) {
			w.transaction(50, 0, nil)
			w.receipt(2, func(value *Receipt) { value.IssuedAt = ptr(value.IssuedAt.Add(7 * time.Minute)) })
		}},
		"영수증이 있는 거래는 후보": {matches: []int{85}, setup: func(w *matchWorld) {
			w.transaction(50, 0, nil)
			w.receipt(2, func(value *Receipt) {
				value.TransactionID, value.ReviewState, value.TimeKnown = ptr(matchID(50)), ReviewConfirmed, false
			})
		}},
		"공개 범위가 다르면 후보": {matches: []int{85}, setup: func(w *matchWorld) { w.transaction(50, 0, private) }},
		"상대의 비공개 거래는 없는 거래": {setup: func(w *matchWorld) {
			w.transaction(50, 0, func(value *ledger.Transaction) { private(value); value.CreatedBy = "sub-b" })
		}},
		"환불 영수증은 지출에 붙이지 않음": {receipt: func(value *Receipt) { value.Kind = receipt.KindRefund },
			setup: func(w *matchWorld) { w.transaction(50, 0, nil) }},
		"환불 영수증과 환불 거래": {receipt: func(value *Receipt) { value.Kind, value.TotalMinor = receipt.KindRefund, ptr(int64(-1200)) }, linked: true,
			setup: func(w *matchWorld) {
				w.transaction(50, 0, func(value *ledger.Transaction) { value.Type = ledger.TypeRefund })
			}},
		"합계를 모르면 찾지 않음": {receipt: func(value *Receipt) { value.TotalMinor = nil }, setup: func(w *matchWorld) { w.transaction(50, 0, nil) }},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			w := newMatchWorld()
			before := w.receipt(1, test.receipt)
			test.setup(w)
			got := w.run(t, before)
			if !test.linked {
				if got.Version != before.Version || got.TransactionID != nil || got.ReviewState != ReviewNeeded || len(w.patches) != 0 {
					t.Fatalf("receipt changed: state %s, transaction %v, version %d", got.ReviewState, got.TransactionID, got.Version)
				}
			} else if !sameValue(got.TransactionID, ptr(matchID(50))) || got.ReviewState != ReviewTotalOnly || w.transactions[matchID(50)].Version != 2 {
				t.Fatalf("receipt not linked: state %s, transaction %v", got.ReviewState, got.TransactionID)
			}
			suggested, err := SuggestMatches(context.Background(), w, matchOwner, got)
			if err != nil {
				t.Fatal(err)
			}
			var scores []int
			for _, match := range suggested {
				scores = append(scores, match.Score)
			}
			if !slices.Equal(scores, test.matches) {
				t.Fatalf("suggested scores = %v, want %v", scores, test.matches)
			}
		})
	}
}

func TestMatchFillsEmptyMerchant(t *testing.T) {
	w := newMatchWorld()
	value := w.receipt(1, func(value *Receipt) { value.Payments = []ReceiptPayment{{Last4: ptr("1234")}} })
	w.transaction(50, 0, func(value *ledger.Transaction) { value.MerchantName = nil })
	w.cards[matchID(50)] = "1234"
	w.run(t, value)
	if name := w.transactions[matchID(50)].MerchantName; name == nil || *name != "프레시마트" {
		t.Fatal("merchant was not filled from the receipt")
	}
}

func TestMatchDuplicate(t *testing.T) {
	approval := func(value *Receipt) { value.ApprovalNo = ptr("A-1") }
	original := func(change func(*Receipt)) func(*matchWorld) {
		return func(w *matchWorld) {
			w.receipt(1, func(value *Receipt) {
				value.ReviewState, value.TransactionID = ReviewConfirmed, ptr(matchID(50))
				value.IssuedAt = ptr(value.IssuedAt.Add(-3 * time.Hour))
				if change != nil {
					change(value)
				}
			})
		}
	}
	tests := map[string]struct {
		setup  func(*matchWorld)
		change func(*Receipt)
		state  ReviewState
		of     *domain.ID
	}{
		"1단계 같은 파일": {state: ReviewDuplicate, of: ptr(matchID(1)), setup: func(w *matchWorld) {
			original(nil)(w)
			w.files[matchID(102)] = w.files[matchID(101)]
		}},
		"1단계 같은 파일의 다른 영수증": {state: ReviewNeeded, of: ptr(matchID(1)), setup: func(w *matchWorld) {
			original(func(value *Receipt) { value.TotalMinor = ptr(int64(900)) })(w)
			w.files[matchID(102)] = w.files[matchID(101)]
		}},
		"2단계 승인 번호와 금액": {state: ReviewDuplicate, of: ptr(matchID(1)), setup: original(approval), change: approval},
		"2단계 영수증 번호, 가게, 날짜": {state: ReviewDuplicate, of: ptr(matchID(1)),
			setup: original(func(value *Receipt) { value.ReceiptNo = ptr("77") }), change: func(value *Receipt) { value.ReceiptNo = ptr("77") }},
		"3단계 2분 이내": {state: ReviewNeeded, of: ptr(matchID(1)), setup: original(func(value *Receipt) {
			value.IssuedAt = ptr(value.IssuedAt.Add(3*time.Hour + 2*time.Minute))
		})},
		"3단계 3분은 다른 영수증": {state: ReviewNeeded, setup: original(func(value *Receipt) {
			value.IssuedAt = ptr(value.IssuedAt.Add(3*time.Hour + 3*time.Minute))
		})},
		"4단계 dHash 차이 6": {state: ReviewNeeded, of: ptr(matchID(1)), setup: func(w *matchWorld) {
			original(nil)(w)
			w.files[matchID(101)] = []ScanFile{{Page: 1, SHA256Hex: "x", DHash: ptr(uint64(0))}}
			w.files[matchID(102)] = []ScanFile{{Page: 1, SHA256Hex: "y", DHash: ptr(uint64(1<<63 | 0x1f))}}
		}},
		"4단계 dHash 차이 7": {state: ReviewNeeded, setup: func(w *matchWorld) {
			original(nil)(w)
			w.files[matchID(101)] = []ScanFile{{Page: 1, SHA256Hex: "x", DHash: ptr(uint64(0))}}
			w.files[matchID(102)] = []ScanFile{{Page: 1, SHA256Hex: "y", DHash: ptr(uint64(1<<63 | 0x3f))}}
		}},
		"상대의 비공개 영수증은 없는 영수증": {state: ReviewNeeded, change: approval, setup: original(func(value *Receipt) {
			approval(value)
			value.Visibility, value.OwnerSub = ledger.VisibilityPrivate, "sub-b"
		})},
		"내 비공개 영수증과 같으면 사람이 확인": {state: ReviewNeeded, of: ptr(matchID(1)), change: approval, setup: original(func(value *Receipt) {
			approval(value)
			value.Visibility = ledger.VisibilityPrivate
		})},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			w := newMatchWorld()
			test.setup(w)
			got := w.run(t, w.receipt(2, test.change))
			if got.ReviewState != test.state || !sameValue(got.DuplicateOf, test.of) {
				t.Fatalf("state %s, duplicate_of %v", got.ReviewState, got.DuplicateOf)
			}
			// 중복이면 원본의 거래를 보여 주고, 확인이 필요하면 아직 연결하지 않는다.
			if (got.TransactionID != nil) != (test.state == ReviewDuplicate) {
				t.Fatalf("transaction %v", got.TransactionID)
			}
		})
	}
}

// 같은 영수증 두 장을 함께 처리해도 한 장은 원본으로 남는다.
func TestMatchKeepsOneOriginal(t *testing.T) {
	for _, order := range [][]byte{{1, 2}, {2, 1}} {
		w := newMatchWorld()
		for _, n := range order {
			w.receipt(n, func(value *Receipt) { value.ApprovalNo = ptr("A-1") })
		}
		for _, n := range order {
			w.run(t, w.receipts[matchID(n)])
		}
		if first, second := w.receipts[matchID(1)], w.receipts[matchID(2)]; first.ReviewState != ReviewNeeded || second.ReviewState != ReviewDuplicate {
			t.Fatalf("order %v: %s, %s", order, first.ReviewState, second.ReviewState)
		}
	}
}

func TestMatchAutoConfirmed(t *testing.T) {
	setup := func() (*matchWorld, Receipt) {
		w := newMatchWorld()
		w.transaction(60, 0, func(value *ledger.Transaction) { value.ReviewState = ledger.ReviewAuto })
		return w, w.receipt(1, func(value *Receipt) {
			value.ReviewState, value.TransactionID = ReviewAutoConfirmed, ptr(matchID(60))
		})
	}
	check := func(t *testing.T, w *matchWorld, state ReviewState, transaction *domain.ID, deleted bool) {
		t.Helper()
		got := w.receipts[matchID(1)]
		if got.ReviewState != state || !sameValue(got.TransactionID, transaction) || (w.transactions[matchID(60)].DeletedAt != nil) != deleted {
			t.Fatalf("state %s, transaction %v, own transaction deleted %v", got.ReviewState, got.TransactionID, w.transactions[matchID(60)].DeletedAt != nil)
		}
	}
	t.Run("같은 결제가 없으면 그대로", func(t *testing.T) {
		w, value := setup()
		w.run(t, value)
		check(t, w, ReviewAutoConfirmed, ptr(matchID(60)), false)
		if w.saves != 0 {
			t.Fatal("receipt was saved without a change")
		}
	})
	t.Run("먼저 적은 거래로 합침", func(t *testing.T) {
		w, value := setup()
		w.transaction(50, 1, nil)
		w.run(t, value)
		check(t, w, ReviewAutoConfirmed, ptr(matchID(50)), true)
	})
	t.Run("비슷한 거래가 있으면 사람이 확인", func(t *testing.T) {
		w, value := setup()
		w.transaction(50, 8, nil)
		w.run(t, value)
		check(t, w, ReviewNeeded, nil, true)
	})
	t.Run("사람이 고친 거래는 지우지 않음", func(t *testing.T) {
		w, value := setup()
		w.transaction(50, 1, nil)
		w.transaction(60, 0, nil)
		w.run(t, value)
		check(t, w, ReviewAutoConfirmed, ptr(matchID(60)), false)
	})
}

func TestMatchSkips(t *testing.T) {
	w := newMatchWorld()
	w.transaction(50, 0, nil)
	stale := w.receipt(1, func(value *Receipt) { value.Version = 3 })
	stale.Version = 2
	w.run(t, stale)
	for n, state := range []ReviewState{ReviewConfirmed, ReviewRejected, ReviewDuplicate, ReviewTotalOnly} {
		w.run(t, w.receipt(byte(10+n), func(value *Receipt) { value.ReviewState = state }))
	}
	w.run(t, Receipt{ID: matchID(99), OwnerSub: matchOwner, Version: 1})
	if w.saves != 0 || len(w.patches) != 0 {
		t.Fatalf("%d saves, %d patches", w.saves, len(w.patches))
	}
	for _, job := range []domain.OutboxJob{{Payload: []byte(`{}`)}, {Payload: []byte(`[`), OwnerSub: ptr(matchOwner)}} {
		if err := w.matcher().handle(context.Background(), job); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("broken job = %v", err)
		}
	}
}

func TestFindDuplicatePrefersSameTotal(t *testing.T) {
	w := newMatchWorld()
	w.receipt(1, func(value *Receipt) { value.TotalMinor = ptr(int64(900)) })
	w.receipt(2, func(value *Receipt) { value.ScanID, value.IssuedOn = matchID(101), nil })
	w.files[matchID(103)] = w.files[matchID(101)]
	third := w.receipt(3, nil)
	found, err := FindDuplicate(context.Background(), w, matchOwner, third, w.files[third.ScanID])
	if err != nil || found == nil || found.ReceiptID != matchID(2) || !found.Certain || found.Reason != receipt.DuplicateFile {
		t.Fatalf("duplicate = %+v (%v)", found, err)
	}
}

func TestNewFingerprint(t *testing.T) {
	w := newMatchWorld()
	files := []ScanFile{{Page: 1, SHA256Hex: "a"}, {Page: 2, SHA256Hex: "b", DHash: ptr(uint64(7))}}
	got := NewFingerprint(w.receipt(1, func(value *Receipt) { value.Pages = []int{2} }), files)
	if !slices.Equal(got.SHA256, []string{"b"}) || !slices.Equal(got.DHash, []uint64{7}) || got.Minute == nil || *got.Minute != 12*60 {
		t.Fatalf("page fingerprint = %d files, minute %v", len(got.SHA256), got.Minute)
	}
	got = NewFingerprint(w.receipt(2, func(value *Receipt) { value.Pages, value.TimeKnown = []int{5}, false }), files)
	if len(got.SHA256) != 2 || got.Minute != nil {
		t.Fatalf("PDF fingerprint = %d files, minute %v", len(got.SHA256), got.Minute)
	}
}

// 같은 결제의 거래와 영수증은 거래 하나로 합쳐지고, transaction_id 없이 확정하면 둘로 나뉜다.
func TestMatchThenSplit(t *testing.T) {
	account := matchID(200)
	live := func(w *matchWorld) (ids []domain.ID, total int64) {
		for id, value := range w.transactions {
			if value.DeletedAt == nil {
				ids, total = append(ids, id), total+value.Total.Minor
			}
		}
		return ids, total
	}
	for name, auto := range map[string]bool{"확인 전의 영수증": false, "자동 확정한 영수증": true} {
		t.Run(name, func(t *testing.T) {
			w := newMatchWorld()
			service := &Service{Tx: w, Jobs: w, Repo: confirmRepo{matchWorld: w}, Ledger: confirmLedger{matchWorld: w}, Matches: w}
			value := w.receipt(1, nil)
			manual := w.transaction(50, 1, nil)
			if auto {
				if _, err := service.confirm(t.Context(), matchOwner, value, ConfirmInput{Version: 1, AccountID: &account, CategoryID: &account}, true); err != nil {
					t.Fatal(err)
				}
				value = w.receipts[value.ID]
				if ids, total := live(w); len(ids) != 2 || total != 2400 {
					t.Fatalf("before match: %d transactions, total %d", len(ids), total)
				}
			}

			merged := w.run(t, value)
			if ids, total := live(w); !slices.Equal(ids, []domain.ID{manual.ID}) || total != 1200 || !sameValue(merged.TransactionID, &manual.ID) {
				t.Fatalf("after match: %d transactions, total %d", len(ids), total)
			}

			result, err := service.ConfirmReceipt(t.Context(), matchOwner, value.ID, ConfirmInput{Version: merged.Version, AccountID: &account, CategoryID: &account})
			if err != nil {
				t.Fatal(err)
			}
			ids, total := live(w)
			if len(ids) != 2 || total != 2400 || result.Transaction.ID == manual.ID || !slices.Equal(w.attached(result.Transaction.ID), []domain.ID{value.ID}) ||
				len(w.attached(manual.ID)) != 0 {
				t.Fatalf("after split: %d transactions, total %d", len(ids), total)
			}

			// 나눈 뒤에 남은 작업이 다시 실행되어도 합치지 않는다.
			w.run(t, w.receipts[value.ID])
			if ids, _ := live(w); len(ids) != 2 {
				t.Fatal("split receipt was merged again")
			}
		})
	}
}

// 중복으로 저장한 영수증도 사람이 확정하면 새 거래가 된다.
func TestDuplicateThenConfirm(t *testing.T) {
	w, account := newMatchWorld(), matchID(200)
	approval := func(value *Receipt) { value.ApprovalNo = ptr("A-1") }
	service := &Service{Tx: w, Jobs: w, Repo: confirmRepo{matchWorld: w}, Ledger: confirmLedger{matchWorld: w}, Matches: w}
	first := w.receipt(1, approval)
	original, err := service.ConfirmReceipt(t.Context(), matchOwner, first.ID, ConfirmInput{Version: 1, AccountID: &account, CategoryID: &account})
	if err != nil {
		t.Fatal(err)
	}
	second := w.run(t, w.receipt(2, approval))
	if second.ReviewState != ReviewDuplicate || !sameValue(second.TransactionID, &original.Transaction.ID) || len(w.transactions) != 1 {
		t.Fatalf("state %s, %d transactions", second.ReviewState, len(w.transactions))
	}
	restored, err := service.ConfirmReceipt(t.Context(), matchOwner, second.ID, ConfirmInput{Version: second.Version, AccountID: &account, CategoryID: &account})
	if err != nil || restored.Receipt.DuplicateOf != nil || restored.Receipt.ReviewState != ReviewConfirmed || restored.Transaction.ID == original.Transaction.ID {
		t.Fatalf("restored state %s (%v)", restored.Receipt.ReviewState, err)
	}
}

var _ ports.TxManager = (*matchWorld)(nil)

// 결제로 만든 초안은 영수증의 가게, 시각, 품목으로 바꾸고, 다른 경로로 만든 거래는 비어 있는 가게만 채운다.
func TestMatchReplacesCaptureDraft(t *testing.T) {
	capture := matchID(90)
	draftID := capture
	draftID[15] ^= 3
	old, food, living := matchID(70), matchID(71), matchID(72)
	for name, test := range map[string]struct {
		id       domain.ID
		review   ledger.ReviewState
		captures []domain.ID
		found    bool
		replaced bool
	}{
		"내 결제의 초안":   {draftID, ledger.ReviewNeeded, []domain.ID{capture}, false, true},
		"상대 결제의 초안":  {draftID, ledger.ReviewNeeded, nil, true, true},
		"사람이 확인한 초안": {draftID, ledger.ReviewConfirmed, []domain.ID{capture}, true, false},
		"직접 입력":      {matchID(50), ledger.ReviewNeeded, []domain.ID{capture}, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			w := newMatchWorld()
			noticed := time.Date(2026, 12, 20, 3, 2, 0, 0, time.UTC)
			w.transactions[test.id] = ledger.Transaction{ID: test.id, Type: ledger.TypeExpense, Status: ledger.StatusPosted, ReviewState: test.review,
				OccurredAt: noticed, OccurredTZ: "Asia/Tokyo", BookedOn: "2026-12-20", Total: money.Money{Minor: 1200, Currency: "JPY"}, MerchantName: ptr("프레시마트신주쿠"),
				Visibility: ledger.VisibilityShared, CreatedBy: matchOwner, Version: 1, CaptureIDs: test.captures,
				Splits: []ledger.TransactionSplit{{CategoryID: old, Amount: money.Money{Minor: 1200, Currency: "JPY"}}}}
			w.cards[test.id] = "1234"
			current := w.receipt(1, func(r *Receipt) {
				r.Payments = []ReceiptPayment{{Last4: ptr("1234")}}
				r.Items = []ReceiptItem{{ID: matchID(60), NameRaw: "a", AmountMinor: 800, CategoryID: &food}, {ID: matchID(61), NameRaw: "b", AmountMinor: 400, CategoryID: &living}}
			})
			matcher := w.matcher()
			matcher.Targets = draftTargets{w, test.found}
			if err := matcher.Match(t.Context(), matchOwner, current.ID, current.Version); err != nil {
				t.Fatal(err)
			}
			if len(w.patches) != 1 || !sameValue(w.receipts[current.ID].TransactionID, &test.id) {
				t.Fatalf("연결하지 않음. 수정 %d번", len(w.patches))
			}
			patch := w.patches[0]
			if !test.replaced {
				if patch.MerchantName.Set || patch.OccurredAt != nil || patch.Splits != nil || patch.ReviewState != nil {
					t.Fatal("초안이 아닌 거래의 값을 바꿈")
				}
				return
			}
			if *patch.MerchantName.Value != "프레시마트" || !patch.OccurredAt.Equal(*current.IssuedAt) || patch.Splits == nil || len(*patch.Splits) != 2 || patch.ReviewState != nil {
				t.Fatal("영수증의 값으로 바꾸지 않음")
			}
			for _, split := range *patch.Splits {
				if want := map[domain.ID]int64{food: 800, living: 400}[split.CategoryID]; split.AmountMinor != want {
					t.Errorf("분류 금액 %d, 원하는 값 %d", split.AmountMinor, want)
				}
			}
		})
	}
}

// draftTargets는 상대의 결제로 만든 초안을 구분하는 저장소를 대신한다.
type draftTargets struct {
	*matchWorld
	draft bool
}

func (d draftTargets) CaptureDraft(context.Context, domain.ID) (bool, error) { return d.draft, nil }
