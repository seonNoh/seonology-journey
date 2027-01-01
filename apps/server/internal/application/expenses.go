package application

import (
	"context"
	"strings"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// ExpenseLedger는 기존 /expenses를 새 가계부로 처리하는 저장소이다. nil이면 Expenses를 그대로 쓴다.
// userSub가 볼 수 없는 거래는 목록과 합계에서 빠지고, 식별자로 찾으면 domain.ErrNotFound이다.
type ExpenseLedger interface {
	List(ctx context.Context, userSub string, tripID domain.ID, page ports.PageRequest) (ports.Page[domain.Expense], ports.ExpenseTotals, error)
	Get(ctx context.Context, userSub string, id domain.ID) (domain.Expense, error)
	// Create는 저장한 값을 반환한다. 금액의 소수는 반올림한다. timezone은 여행의 시간대이며 거래의 날짜를 정한다.
	Create(ctx context.Context, userSub string, expense domain.Expense, timezone string) (domain.Expense, error)
	// Update는 달라진 칸만 고친다. 기존 형식으로 나타낼 수 없는 거래의 금액이나 분류를 바꾸면 domain.ErrValidation이다.
	Update(ctx context.Context, userSub string, id domain.ID, in ports.ExpensePatchInput) (domain.Expense, error)
	Delete(ctx context.Context, userSub string, id domain.ID) error
	// SyncTripBudgets는 여행의 두 예산 칸을 새 예산에 반영한다. 여행을 저장하는 트랜잭션에서 부른다.
	SyncTripBudgets(ctx context.Context, tripID domain.ID, budgetJPY, budgetKRW *int64) error
}

func (s *Service) ListExpenses(ctx context.Context, sub string, tripID domain.ID, query ports.PageRequest) (ports.ExpensePage, error) {
	var result ports.ExpensePage
	if _, err := s.Trips.Get(ctx, tripID); err != nil {
		return result, err
	}
	values, totals, err := s.listExpenses(ctx, sub, tripID, query)
	if err != nil {
		return result, err
	}
	result.Totals = totals
	result.Items = make([]ports.Versioned[domain.Expense], 0, len(values.Items))
	result.NextCursor = values.NextCursor
	for _, value := range values.Items {
		result.Items = append(result.Items, wrapVersion(value, value.Version))
	}
	return result, nil
}

func (s *Service) listExpenses(ctx context.Context, sub string, tripID domain.ID, query ports.PageRequest) (ports.Page[domain.Expense], ports.ExpenseTotals, error) {
	if s.ExpenseLedger != nil {
		return s.ExpenseLedger.List(ctx, sub, tripID, query)
	}
	values, err := s.Expenses.List(ctx, tripID, query)
	if err != nil {
		return values, ports.ExpenseTotals{}, err
	}
	totals, err := s.Expenses.Totals(ctx, tripID)
	return values, totals, err
}

func (s *Service) CreateExpense(ctx context.Context, sub string, tripID domain.ID, in ports.ExpenseCreateInput) (ports.Versioned[domain.Expense], error) {
	id, err := newID()
	if err != nil {
		return ports.Versioned[domain.Expense]{}, err
	}
	value := domain.Expense{ID: id, TripID: tripID, DayID: in.DayID, CardID: in.CardID, ReceiptMediaID: in.ReceiptMediaID, Category: in.Category,
		MerchantName: in.MerchantName, Amount: in.Amount, Currency: option(in.Currency, domain.CurrencyJPY),
		PaymentMethod: option(in.PaymentMethod, "card"), SpentAt: option(in.SpentAt, now()), Notes: in.Notes, CreatedBy: sub, Version: 1}
	trip, err := s.Trips.Get(ctx, tripID)
	if err != nil {
		return ports.Versioned[domain.Expense]{}, err
	}
	if err := s.validateExpense(ctx, value); err != nil {
		return ports.Versioned[domain.Expense]{}, err
	}
	if s.ExpenseLedger != nil {
		saved, err := s.ExpenseLedger.Create(ctx, sub, value, trip.Timezone)
		return wrapVersion(saved, saved.Version), err
	}
	return wrapVersion(value, 1), s.Expenses.Create(ctx, value)
}

func (s *Service) PatchExpense(ctx context.Context, sub string, id domain.ID, in ports.ExpensePatchInput) (ports.Versioned[domain.Expense], error) {
	if s.ExpenseLedger != nil {
		return s.patchLedgerExpense(ctx, sub, id, in)
	}
	value, err := s.Expenses.Get(ctx, id)
	if err != nil {
		return ports.Versioned[domain.Expense]{}, err
	}
	if err := checkVersion(value.Version, in.Version); err != nil {
		return ports.Versioned[domain.Expense]{}, err
	}
	setOptional(&value.DayID, in.DayID)
	setOptional(&value.CardID, in.CardID)
	setOptional(&value.ReceiptMediaID, in.ReceiptMediaID)
	setOptional(&value.Notes, in.Notes)
	value.Category = option(in.Category, value.Category)
	value.MerchantName = option(in.MerchantName, value.MerchantName)
	value.Amount = option(in.Amount, value.Amount)
	value.Currency = option(in.Currency, value.Currency)
	value.PaymentMethod = option(in.PaymentMethod, value.PaymentMethod)
	value.SpentAt = option(in.SpentAt, value.SpentAt)
	if err := s.validateExpense(ctx, value); err != nil {
		return ports.Versioned[domain.Expense]{}, err
	}
	if err := s.Expenses.Update(ctx, value); err != nil {
		return ports.Versioned[domain.Expense]{}, err
	}
	value.Version++
	return wrapVersion(value, value.Version), nil
}

// patchLedgerExpense는 보낸 칸만 확인한다. 새 가계부의 거래에는 가게 이름이 없거나 금액이 음수인 환불도 있다.
func (s *Service) patchLedgerExpense(ctx context.Context, sub string, id domain.ID, in ports.ExpensePatchInput) (ports.Versioned[domain.Expense], error) {
	var result ports.Versioned[domain.Expense]
	current, err := s.ExpenseLedger.Get(ctx, sub, id)
	if err != nil {
		return result, err
	}
	if err := checkVersion(current.Version, in.Version); err != nil {
		return result, err
	}
	if in.Currency != nil && !in.Currency.Valid() {
		return result, domain.ErrValidation
	}
	for _, text := range []*string{in.Category, in.MerchantName, in.PaymentMethod} {
		if text != nil && strings.TrimSpace(*text) == "" {
			return result, domain.ErrValidation
		}
	}
	if err := s.checkExpenseLinks(ctx, current.TripID, in.DayID.Value, in.CardID.Value, in.ReceiptMediaID.Value); err != nil {
		return result, err
	}
	saved, err := s.ExpenseLedger.Update(ctx, sub, id, in)
	return wrapVersion(saved, saved.Version), err
}

func (s *Service) validateExpense(ctx context.Context, value domain.Expense) error {
	if !value.Currency.Valid() || value.Amount < 0 || strings.TrimSpace(value.Category) == "" ||
		strings.TrimSpace(value.MerchantName) == "" || strings.TrimSpace(value.PaymentMethod) == "" {
		return domain.ErrValidation
	}
	return s.checkExpenseLinks(ctx, value.TripID, value.DayID, value.CardID, value.ReceiptMediaID)
}

func (s *Service) checkExpenseLinks(ctx context.Context, tripID domain.ID, dayID, cardID, mediaID *domain.ID) error {
	if err := s.checkDay(ctx, tripID, dayID); err != nil {
		return err
	}
	if err := s.checkCard(ctx, tripID, cardID); err != nil {
		return err
	}
	return s.checkMedia(ctx, tripID, mediaID)
}

func (s *Service) DeleteExpense(ctx context.Context, sub string, id domain.ID) error {
	if s.ExpenseLedger != nil {
		return s.ExpenseLedger.Delete(ctx, sub, id)
	}
	return s.Expenses.Delete(ctx, id)
}

func (s *Service) ListChecklists(ctx context.Context, _ string, tripID domain.ID, query ports.ChecklistListQuery) (ports.Page[ports.Versioned[domain.Checklist]], error) {
	var result ports.Page[ports.Versioned[domain.Checklist]]
	if _, err := s.Trips.Get(ctx, tripID); err != nil {
		return result, err
	}
	if query.Group != nil && !query.Group.Valid() {
		return result, domain.ErrValidation
	}
	values, err := s.Checklists.List(ctx, tripID, query)
	if err != nil {
		return result, err
	}
	result.Items = make([]ports.Versioned[domain.Checklist], 0, len(values.Items))
	result.NextCursor = values.NextCursor
	for _, value := range values.Items {
		result.Items = append(result.Items, wrapVersion(value, value.Version))
	}
	return result, nil
}

func (s *Service) CreateChecklist(ctx context.Context, sub string, tripID domain.ID, in ports.ChecklistCreateInput) (ports.Versioned[domain.Checklist], error) {
	id, err := newID()
	if err != nil {
		return ports.Versioned[domain.Checklist]{}, err
	}
	value := domain.Checklist{ID: id, TripID: tripID, GroupName: in.GroupName, Title: in.Title, IsChecked: option(in.IsChecked, false),
		SortOrder: option(in.SortOrder, 1000), UpdatedBy: &sub, UpdatedAt: now(), Version: 1}
	if _, err := s.Trips.Get(ctx, tripID); err != nil {
		return ports.Versioned[domain.Checklist]{}, err
	}
	if err := validateChecklist(value); err != nil {
		return ports.Versioned[domain.Checklist]{}, err
	}
	return wrapVersion(value, 1), s.Checklists.Create(ctx, value)
}

func (s *Service) PatchChecklist(ctx context.Context, sub string, id domain.ID, in ports.ChecklistPatchInput) (ports.Versioned[domain.Checklist], error) {
	value, err := s.Checklists.Get(ctx, id)
	if err != nil {
		return ports.Versioned[domain.Checklist]{}, err
	}
	if err := checkVersion(value.Version, in.Version); err != nil {
		return ports.Versioned[domain.Checklist]{}, err
	}
	value.GroupName = option(in.GroupName, value.GroupName)
	value.Title = option(in.Title, value.Title)
	value.IsChecked = option(in.IsChecked, value.IsChecked)
	value.SortOrder = option(in.SortOrder, value.SortOrder)
	value.UpdatedBy, value.UpdatedAt = &sub, now()
	if err := validateChecklist(value); err != nil {
		return ports.Versioned[domain.Checklist]{}, err
	}
	if err := s.Checklists.Update(ctx, value); err != nil {
		return ports.Versioned[domain.Checklist]{}, err
	}
	value.Version++
	return wrapVersion(value, value.Version), nil
}

func validateChecklist(value domain.Checklist) error {
	if !value.GroupName.Valid() || strings.TrimSpace(value.Title) == "" || !finite(value.SortOrder) {
		return domain.ErrValidation
	}
	return nil
}
func (s *Service) DeleteChecklist(ctx context.Context, _ string, id domain.ID) error {
	return s.Checklists.Delete(ctx, id)
}
