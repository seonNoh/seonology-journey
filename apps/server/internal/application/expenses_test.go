package application

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// fakeLedger는 받은 사용자 식별자와 예산을 기록한다.
type fakeLedger struct {
	expense  domain.Expense
	users    []string
	timezone string
	patch    *ports.ExpensePatchInput
	budgets  [][2]*int64
	outside  bool
}

func (f *fakeLedger) List(_ context.Context, sub string, _ domain.ID, _ ports.PageRequest) (ports.Page[domain.Expense], ports.ExpenseTotals, error) {
	f.users = append(f.users, sub)
	return ports.Page[domain.Expense]{Items: []domain.Expense{f.expense}}, ports.ExpenseTotals{JPY: f.expense.Amount}, nil
}
func (f *fakeLedger) Get(_ context.Context, sub string, id domain.ID) (domain.Expense, error) {
	f.users = append(f.users, sub)
	if id != f.expense.ID {
		return domain.Expense{}, domain.ErrNotFound
	}
	return f.expense, nil
}
func (f *fakeLedger) Create(_ context.Context, sub string, value domain.Expense, timezone string) (domain.Expense, error) {
	f.users, f.timezone = append(f.users, sub), timezone
	value.Amount = 35100
	f.expense = value
	return value, nil
}
func (f *fakeLedger) Update(_ context.Context, sub string, _ domain.ID, in ports.ExpensePatchInput) (domain.Expense, error) {
	f.users, f.patch = append(f.users, sub), &in
	f.expense.Version++
	return f.expense, nil
}
func (f *fakeLedger) Delete(_ context.Context, sub string, _ domain.ID) error {
	f.users = append(f.users, sub)
	return nil
}
func (f *fakeLedger) SyncTripBudgets(ctx context.Context, _ domain.ID, jpy, krw *int64) error {
	f.outside = f.outside || !inTx(ctx)
	f.budgets = append(f.budgets, [2]*int64{jpy, krw})
	return nil
}

func TestExpensesUseLedger(t *testing.T) {
	s, m, _ := defectService(t)
	ledger := &fakeLedger{}
	s.ExpenseLedger = ledger // Expenses는 nil이므로 기존 저장소를 부르면 시험이 멈춘다.
	created, err := s.CreateExpense(t.Context(), "alice", m.trip.ID, ports.ExpenseCreateInput{Category: "meal", MerchantName: "식당", Amount: 35099})
	noError(t, err)
	if created.Value.Amount != 35100 || created.Value.CreatedBy != "alice" || created.Version != 1 || ledger.timezone != "Asia/Tokyo" {
		t.Fatalf("created = %+v", created)
	}
	page, err := s.ListExpenses(t.Context(), "bob", m.trip.ID, ports.PageRequest{})
	noError(t, err)
	if len(page.Items) != 1 || page.Totals.JPY != 35100 {
		t.Fatalf("page = %+v", page)
	}
	id, empty, other := created.Value.ID, " ", identity(t)
	currency := domain.Currency("USD")
	for name, in := range map[string]ports.ExpensePatchInput{
		"category": {Version: 1, Category: &empty}, "currency": {Version: 1, Currency: &currency},
		"card": {Version: 1, CardID: ports.PatchField[domain.ID]{Set: true, Value: &other}},
	} {
		if _, err := s.PatchExpense(t.Context(), "bob", id, in); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := s.PatchExpense(t.Context(), "bob", id, ports.ExpensePatchInput{Version: 9}); !errors.Is(err, domain.ErrVersionConflict) || ledger.patch != nil {
		t.Fatalf("old version: %v", err)
	}
	// 가게 이름이 없는 환불도 메모를 고칠 수 있다.
	ledger.expense.MerchantName, ledger.expense.Amount = "", -100
	patched, err := s.PatchExpense(t.Context(), "bob", id, ports.ExpensePatchInput{Version: 1, Notes: ports.PatchField[string]{Set: true}})
	noError(t, err)
	if patched.Version != 2 {
		t.Fatalf("patched = %+v", patched)
	}
	noError(t, s.DeleteExpense(t.Context(), "carol", id))
	if last := ledger.users[len(ledger.users)-1]; ledger.users[0] != "alice" || ledger.users[1] != "bob" || last != "carol" {
		t.Fatalf("users = %v", ledger.users)
	}
}

type memExpenses struct {
	ports.ExpenseRepository
	value domain.Expense
}

func (r *memExpenses) Create(_ context.Context, value domain.Expense) error {
	r.value = value
	return nil
}
func (r *memExpenses) List(context.Context, domain.ID, ports.PageRequest) (ports.Page[domain.Expense], error) {
	return ports.Page[domain.Expense]{Items: []domain.Expense{r.value}}, nil
}
func (r *memExpenses) Totals(context.Context, domain.ID) (ports.ExpenseTotals, error) {
	return ports.ExpenseTotals{JPY: r.value.Amount}, nil
}

func TestExpensesWithoutLedger(t *testing.T) {
	s, m, _ := defectService(t)
	s.Expenses = &memExpenses{}
	_, err := s.CreateExpense(t.Context(), "alice", m.trip.ID, ports.ExpenseCreateInput{Category: "meal", MerchantName: "식당", Amount: 35099})
	noError(t, err)
	page, err := s.ListExpenses(t.Context(), "alice", m.trip.ID, ports.PageRequest{})
	noError(t, err)
	if len(page.Items) != 1 || page.Totals.JPY != 35099 {
		t.Fatalf("page = %+v", page)
	}
}

func (r memTrips) Create(_ context.Context, trip domain.Trip) error { r.trip = trip; return nil }

func TestTripBudgetsFollowTrip(t *testing.T) {
	s, m, _ := defectService(t)
	ledger := &fakeLedger{}
	s.ExpenseLedger = ledger
	m.days = nil
	jpy, title := int64(100000), "새 이름"
	detail, err := s.CreateTrip(t.Context(), "alice", ports.TripCreateInput{Title: "여행", StartDate: "2026-11-02", EndDate: "2026-11-03", BudgetJPY: &jpy})
	noError(t, err)
	_, err = s.PatchTrip(t.Context(), "alice", detail.Trip.ID, ports.TripPatchInput{Version: 1, Title: &title})
	noError(t, err)
	if len(ledger.budgets) != 1 || *ledger.budgets[0][0] != jpy || ledger.budgets[0][1] != nil {
		t.Fatalf("budgets = %v", ledger.budgets)
	}
	_, err = s.PatchTrip(t.Context(), "alice", detail.Trip.ID, ports.TripPatchInput{Version: 2, BudgetJPY: ports.PatchField[int64]{Set: true}})
	noError(t, err)
	if len(ledger.budgets) != 2 || ledger.budgets[1][0] != nil || ledger.outside {
		t.Fatalf("budgets = %v, outside = %t", ledger.budgets, ledger.outside)
	}
}

type voucherFake struct {
	ports.DocumentParserPort
	ports.StoragePort
	deadline time.Time
	limited  bool
	puts     int
}

func (f *voucherFake) ParseTravelVoucher(ctx context.Context, document ports.Document) (domain.VoucherDraft, error) {
	f.deadline, f.limited = ctx.Deadline()
	_, err := io.Copy(io.Discard, document.Body)
	return domain.VoucherDraft{Category: domain.CategoryEtc, Details: &domain.EtcDetails{}}, err
}
func (f *voucherFake) PutObject(context.Context, string, string, io.Reader) error {
	f.puts++
	return nil
}

func TestVoucherPathsShareStorage(t *testing.T) {
	s, m, _ := defectService(t)
	fake := &voucherFake{}
	s.Parser, s.Storage = fake, fake
	document := func() ports.Document {
		return ports.Document{MIMEType: "application/pdf", Body: bytes.NewReader([]byte("%PDF-1.7 voucher"))}
	}
	first, err := s.ParseTravelVoucher(t.Context(), "alice", m.trip.ID, document())
	noError(t, err)
	if left := time.Until(fake.deadline); !fake.limited || left > voucherTimeout {
		t.Fatalf("request limit = %v, %t", left, fake.limited)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	second, err := s.ParseBooking(ctx, "alice", m.trip.ID, document())
	noError(t, err)
	if left := time.Until(fake.deadline); left < 30*time.Second {
		t.Fatalf("job limit = %v", left)
	}
	if first.MediaID != second.MediaID || !first.MediaID.Valid() || fake.puts != 1 || m.media[first.MediaID].UploaderSub != "alice" {
		t.Fatalf("media = %s, %s, puts = %d", first.MediaID, second.MediaID, fake.puts)
	}
	if _, err := s.ParseBooking(ctx, "alice", identity(t), document()); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unknown trip: %v", err)
	}
}
