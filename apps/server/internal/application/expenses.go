package application

import (
	"context"
	"strings"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

func (s *Service) ListExpenses(ctx context.Context, _ string, tripID domain.ID, query ports.PageRequest) (ports.ExpensePage, error) {
	var result ports.ExpensePage
	if _, err := s.Trips.Get(ctx, tripID); err != nil {
		return result, err
	}
	values, err := s.Expenses.List(ctx, tripID, query)
	if err != nil {
		return result, err
	}
	result.Items = make([]ports.Versioned[domain.Expense], 0, len(values.Items))
	result.NextCursor = values.NextCursor
	for _, value := range values.Items {
		result.Items = append(result.Items, wrapVersion(value, value.Version))
	}
	result.Totals, err = s.Expenses.Totals(ctx, tripID)
	return result, err
}

func (s *Service) CreateExpense(ctx context.Context, sub string, tripID domain.ID, in ports.ExpenseCreateInput) (ports.Versioned[domain.Expense], error) {
	id, err := newID()
	if err != nil {
		return ports.Versioned[domain.Expense]{}, err
	}
	value := domain.Expense{ID: id, TripID: tripID, DayID: in.DayID, CardID: in.CardID, ReceiptMediaID: in.ReceiptMediaID, Category: in.Category,
		MerchantName: in.MerchantName, Amount: in.Amount, Currency: option(in.Currency, domain.CurrencyJPY),
		PaymentMethod: option(in.PaymentMethod, "card"), SpentAt: option(in.SpentAt, now()), Notes: in.Notes, CreatedBy: sub, Version: 1}
	if _, err := s.Trips.Get(ctx, tripID); err != nil {
		return ports.Versioned[domain.Expense]{}, err
	}
	if err := s.validateExpense(ctx, value); err != nil {
		return ports.Versioned[domain.Expense]{}, err
	}
	return wrapVersion(value, 1), s.Expenses.Create(ctx, value)
}

func (s *Service) PatchExpense(ctx context.Context, _ string, id domain.ID, in ports.ExpensePatchInput) (ports.Versioned[domain.Expense], error) {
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

func (s *Service) validateExpense(ctx context.Context, value domain.Expense) error {
	if !value.Currency.Valid() || value.Amount < 0 || strings.TrimSpace(value.Category) == "" ||
		strings.TrimSpace(value.MerchantName) == "" || strings.TrimSpace(value.PaymentMethod) == "" {
		return domain.ErrValidation
	}
	if err := s.checkDay(ctx, value.TripID, value.DayID); err != nil {
		return err
	}
	if err := s.checkCard(ctx, value.TripID, value.CardID); err != nil {
		return err
	}
	return s.checkMedia(ctx, value.TripID, value.ReceiptMediaID)
}

func (s *Service) DeleteExpense(ctx context.Context, _ string, id domain.ID) error {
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
