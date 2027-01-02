package http

import (
	"context"
	"net/http"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
)

// occurrencePreparer는 확정할 회차의 환율을 미리 받는다. 외부 서비스를 부르므로 saveOnce가 트랜잭션을 열기 전에 실행한다.
type occurrencePreparer interface {
	PrepareOccurrence(ctx context.Context, userSub string, id domain.ID, in ledger.OccurrenceInput) error
}

var _ occurrencePreparer = (*ledger.Plans)(nil)

// ListRecurringRules는 GET /api/v1/ledger/recurring이다.
func (a *API) ListRecurringRules(ctx context.Context, req gen.ListRecurringRulesRequestObject) (gen.ListRecurringRulesResponseObject, error) {
	page, err := a.Plans.ListRecurring(ctx, sub(ctx), ledger.RecurringQuery{PageRequest: pageRequest(req.Params.Cursor, req.Params.Limit),
		IncludeClosed: req.Params.IncludeClosed != nil && *req.Params.IncludeClosed})
	if err != nil {
		return nil, err
	}
	return gen.ListRecurringRules200JSONResponse{Items: mapItems(page.Items, recurringRuleModel), NextCursor: nullableValue(page.NextCursor)}, nil
}

// CreateRecurringRule은 POST /api/v1/ledger/recurring이다.
func (a *API) CreateRecurringRule(ctx context.Context, req gen.CreateRecurringRuleRequestObject) (gen.CreateRecurringRuleResponseObject, error) {
	in, err := recurringRuleInput(*req.Body)
	if err != nil {
		return nil, err
	}
	model, err := saveOnce(ctx, a, http.StatusCreated, func(ctx context.Context) (ledger.RecurringRule, error) {
		return a.Plans.CreateRecurring(ctx, sub(ctx), in)
	}, recurringRuleModel)
	if err != nil {
		return nil, err
	}
	return gen.CreateRecurringRule201JSONResponse(model), nil
}

// PatchRecurringRule은 PATCH /api/v1/ledger/recurring/{id}이다.
func (a *API) PatchRecurringRule(ctx context.Context, req gen.PatchRecurringRuleRequestObject) (gen.PatchRecurringRuleResponseObject, error) {
	in, err := recurringRulePatchInput(*req.Body)
	if err != nil {
		return nil, err
	}
	model, err := saveOnce(ctx, a, http.StatusOK, func(ctx context.Context) (ledger.RecurringRule, error) {
		return a.Plans.PatchRecurring(ctx, sub(ctx), domain.ID(req.Id), in)
	}, recurringRuleModel)
	if err != nil {
		return nil, err
	}
	return gen.PatchRecurringRule200JSONResponse(model), nil
}

// ResolveRecurringOccurrence는 POST /api/v1/ledger/recurring/{id}/occurrences이다.
func (a *API) ResolveRecurringOccurrence(ctx context.Context, req gen.ResolveRecurringOccurrenceRequestObject) (gen.ResolveRecurringOccurrenceResponseObject, error) {
	id := domain.ID(req.Id)
	amount, err := planMoney(req.Body.Amount)
	if err != nil {
		return nil, err
	}
	in := ledger.OccurrenceInput{Version: int(req.Body.Version), Action: ledger.OccurrenceAction(req.Body.Action), DueOn: dateInput(req.Body.DueOn),
		Amount: amount, PaidOn: mapPointer(req.Body.PaidOn, dateInput)}
	if preparer, ok := a.Plans.(occurrencePreparer); ok {
		if err := preparer.PrepareOccurrence(ctx, sub(ctx), id, in); err != nil {
			return nil, err
		}
	}
	model, err := saveOnce(ctx, a, http.StatusOK, func(ctx context.Context) (ledger.Occurrence, error) {
		return a.Plans.ResolveOccurrence(ctx, sub(ctx), id, in)
	}, func(value ledger.Occurrence) gen.RecurringOccurrence {
		return gen.RecurringOccurrence{Rule: recurringRuleModel(value.Rule), Transaction: nullableValue(mapPointer(value.Transaction, transactionModel))}
	})
	if err != nil {
		return nil, err
	}
	return gen.ResolveRecurringOccurrence200JSONResponse(model), nil
}

// ListRecurringSuggestions는 GET /api/v1/ledger/recurring:suggestions이다. 한 번에 모두 보낸다.
func (a *API) ListRecurringSuggestions(ctx context.Context, _ gen.ListRecurringSuggestionsRequestObject) (gen.ListRecurringSuggestionsResponseObject, error) {
	values, err := a.Plans.ListSuggestions(ctx, sub(ctx))
	if err != nil {
		return nil, err
	}
	return gen.ListRecurringSuggestions200JSONResponse{NextCursor: nullableValue[string](nil), Items: mapItems(values, func(value ledger.RecurringSuggestion) gen.RecurringSuggestion {
		return gen.RecurringSuggestion{MerchantId: idModel(value.MerchantID), Name: value.Name, Amount: moneyModel(value.Amount), Rrule: value.RRule,
			TransactionIds: mapItems(value.TransactionIDs, idModel)}
	})}, nil
}

// DismissRecurringSuggestion은 POST /api/v1/ledger/recurring:dismiss이다.
func (a *API) DismissRecurringSuggestion(ctx context.Context, req gen.DismissRecurringSuggestionRequestObject) (gen.DismissRecurringSuggestionResponseObject, error) {
	err := runOnce(ctx, a, func(ctx context.Context) error {
		return a.Plans.DismissSuggestion(ctx, sub(ctx), domain.ID(req.Body.MerchantId))
	})
	if err != nil {
		return nil, err
	}
	return gen.DismissRecurringSuggestion204Response{}, nil
}

// ListCardStatements는 GET /api/v1/ledger/statements이다.
func (a *API) ListCardStatements(ctx context.Context, req gen.ListCardStatementsRequestObject) (gen.ListCardStatementsResponseObject, error) {
	page, err := a.Plans.ListStatements(ctx, sub(ctx), ledger.StatementQuery{PageRequest: pageRequest(req.Params.Cursor, req.Params.Limit),
		AccountID: (*domain.ID)(req.Params.Account), From: mapPointer(req.Params.From, dateInput), To: mapPointer(req.Params.To, dateInput)})
	if err != nil {
		return nil, err
	}
	return gen.ListCardStatements200JSONResponse{Items: mapItems(page.Items, cardStatementModel), NextCursor: nullableValue(page.NextCursor)}, nil
}

// PatchCardStatement는 PATCH /api/v1/ledger/statements/{id}이다.
func (a *API) PatchCardStatement(ctx context.Context, req gen.PatchCardStatementRequestObject) (gen.PatchCardStatementResponseObject, error) {
	in := ledger.CardStatementPatch{Version: int(req.Body.Version), DueOn: mapPointer(req.Body.DueOn, dateInput),
		BilledMinor: mapPatch(req.Body.BilledMinor, identity[int64]), PaymentTransactionID: mapPatch(req.Body.PaymentTransactionId, idInput)}
	model, err := saveOnce(ctx, a, http.StatusOK, func(ctx context.Context) (ledger.CardStatement, error) {
		return a.Plans.PatchStatement(ctx, sub(ctx), domain.ID(req.Id), in)
	}, cardStatementModel)
	if err != nil {
		return nil, err
	}
	return gen.PatchCardStatement200JSONResponse(model), nil
}

// ListSavingsGoals는 GET /api/v1/ledger/goals이다.
func (a *API) ListSavingsGoals(ctx context.Context, req gen.ListSavingsGoalsRequestObject) (gen.ListSavingsGoalsResponseObject, error) {
	page, err := a.Plans.ListGoals(ctx, sub(ctx), ledger.GoalQuery{PageRequest: pageRequest(req.Params.Cursor, req.Params.Limit),
		IncludeClosed: req.Params.IncludeClosed != nil && *req.Params.IncludeClosed})
	if err != nil {
		return nil, err
	}
	return gen.ListSavingsGoals200JSONResponse{Items: mapItems(page.Items, savingsGoalModel), NextCursor: nullableValue(page.NextCursor)}, nil
}

// CreateSavingsGoal은 POST /api/v1/ledger/goals이다.
func (a *API) CreateSavingsGoal(ctx context.Context, req gen.CreateSavingsGoalRequestObject) (gen.CreateSavingsGoalResponseObject, error) {
	target, err := moneyInput(req.Body.Target)
	if err != nil {
		return nil, err
	}
	in := ledger.SavingsGoalInput{ID: domain.ID(req.Body.Id), Name: req.Body.Name, Target: target, DueOn: mapPatch(req.Body.DueOn, dateInput).Value,
		TripID: mapPatch(req.Body.TripId, idInput).Value, AccountID: mapPatch(req.Body.AccountId, idInput).Value,
		MonthlyMinor: mapPatch(req.Body.MonthlyMinor, identity[int64]).Value}
	model, err := saveOnce(ctx, a, http.StatusCreated, func(ctx context.Context) (ledger.SavingsGoal, error) {
		return a.Plans.CreateGoal(ctx, sub(ctx), in)
	}, savingsGoalModel)
	if err != nil {
		return nil, err
	}
	return gen.CreateSavingsGoal201JSONResponse(model), nil
}

// PatchSavingsGoal은 PATCH /api/v1/ledger/goals/{id}이다.
func (a *API) PatchSavingsGoal(ctx context.Context, req gen.PatchSavingsGoalRequestObject) (gen.PatchSavingsGoalResponseObject, error) {
	target, err := planMoney(req.Body.Target)
	if err != nil {
		return nil, err
	}
	in := ledger.SavingsGoalPatch{Version: int(req.Body.Version), Name: req.Body.Name, Target: target, DueOn: mapPatch(req.Body.DueOn, dateInput),
		TripID: mapPatch(req.Body.TripId, idInput), AccountID: mapPatch(req.Body.AccountId, idInput),
		MonthlyMinor: mapPatch(req.Body.MonthlyMinor, identity[int64]), Closed: req.Body.Closed}
	model, err := saveOnce(ctx, a, http.StatusOK, func(ctx context.Context) (ledger.SavingsGoal, error) {
		return a.Plans.PatchGoal(ctx, sub(ctx), domain.ID(req.Id), in)
	}, savingsGoalModel)
	if err != nil {
		return nil, err
	}
	return gen.PatchSavingsGoal200JSONResponse(model), nil
}

// AddGoalEntry는 POST /api/v1/ledger/goals/{id}/entries이다. 응답은 적립한 뒤의 목표이다.
func (a *API) AddGoalEntry(ctx context.Context, req gen.AddGoalEntryRequestObject) (gen.AddGoalEntryResponseObject, error) {
	in := ledger.GoalEntryInput{ID: domain.ID(req.Body.Id), AmountMinor: req.Body.AmountMinor, AddedOn: dateInput(req.Body.AddedOn)}
	model, err := saveOnce(ctx, a, http.StatusCreated, func(ctx context.Context) (ledger.SavingsGoal, error) {
		return a.Plans.AddGoalEntry(ctx, sub(ctx), domain.ID(req.Id), in)
	}, savingsGoalModel)
	if err != nil {
		return nil, err
	}
	return gen.AddGoalEntry201JSONResponse(model), nil
}

// planMoney는 보내지 않은 금액을 nil로 둔다.
func planMoney(value *gen.Money) (*money.Money, error) {
	if value == nil {
		return nil, nil
	}
	amount, err := moneyInput(*value)
	return &amount, err
}

func recurringRuleInput(body gen.RecurringRuleCreateRequest) (ledger.RecurringRuleInput, error) {
	amount, err := moneyInput(body.Amount)
	if err != nil {
		return ledger.RecurringRuleInput{}, err
	}
	return ledger.RecurringRuleInput{ID: domain.ID(body.Id), Name: body.Name, Type: ledger.TransactionType(body.Type), RRule: body.Rrule, Timezone: body.Timezone,
		AccountID: domain.ID(body.AccountId), ToAccountID: mapPatch(body.ToAccountId, idInput).Value, CategoryID: mapPatch(body.CategoryId, idInput).Value,
		MerchantID: mapPatch(body.MerchantId, idInput).Value, Amount: amount, ToleranceBps: mapPointer(body.ToleranceBps, intInput),
		HolidayShift: (*ledger.HolidayShift)(body.HolidayShift), Scope: (*ledger.Scope)(body.Scope), AutoPost: body.AutoPost,
		LinkTransactions: mapItems(optionalSlice(body.LinkTransactions), idInput)}, nil
}

func recurringRulePatchInput(body gen.RecurringRulePatchRequest) (ledger.RecurringRulePatch, error) {
	amount, err := planMoney(body.Amount)
	if err != nil {
		return ledger.RecurringRulePatch{}, err
	}
	return ledger.RecurringRulePatch{Version: int(body.Version), Name: body.Name, RRule: body.Rrule, AccountID: (*domain.ID)(body.AccountId),
		ToAccountID: mapPatch(body.ToAccountId, idInput), CategoryID: mapPatch(body.CategoryId, idInput), Amount: amount,
		ToleranceBps: mapPointer(body.ToleranceBps, intInput), HolidayShift: (*ledger.HolidayShift)(body.HolidayShift), Scope: (*ledger.Scope)(body.Scope),
		AutoPost: body.AutoPost, EndedOn: mapPatch(body.EndedOn, dateInput)}, nil
}
