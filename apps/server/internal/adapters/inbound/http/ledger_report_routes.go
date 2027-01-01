package http

import (
	"context"
	"net/http"
	"strings"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// ListBudgets는 GET /api/v1/ledger/budgets이다.
func (a *API) ListBudgets(ctx context.Context, req gen.ListBudgetsRequestObject) (gen.ListBudgetsResponseObject, error) {
	page, err := a.Ledger.ListBudgets(ctx, sub(ctx), ledger.BudgetQuery{
		PageRequest: ports.PageRequest{Cursor: req.Params.Cursor, Limit: req.Params.Limit},
		Month:       mapPointer(req.Params.Month, dateInput), TripID: (*domain.ID)(req.Params.TripId),
	})
	if err != nil {
		return nil, err
	}
	return gen.ListBudgets200JSONResponse(budgetPageModel(page)), nil
}

// ReplaceBudgets는 PUT /api/v1/ledger/budgets이다. 응답은 바꾼 달이나 여행의 예산 전체이다.
func (a *API) ReplaceBudgets(ctx context.Context, req gen.ReplaceBudgetsRequestObject) (gen.ReplaceBudgetsResponseObject, error) {
	in := budgetReplaceInput(*req.Body)
	response, err := saveOnce(ctx, a, http.StatusOK, func(ctx context.Context) (ports.Page[ledger.Budget], error) {
		return a.Ledger.ReplaceBudgets(ctx, sub(ctx), in)
	}, budgetPageModel)
	if err != nil {
		return nil, err
	}
	return gen.ReplaceBudgets200JSONResponse(response), nil
}

// GetLedgerSummary는 GET /api/v1/ledger/summary이다.
func (a *API) GetLedgerSummary(ctx context.Context, req gen.GetLedgerSummaryRequestObject) (gen.GetLedgerSummaryResponseObject, error) {
	value, err := a.Ledger.GetSummary(ctx, sub(ctx), req.Params.Month)
	if err != nil {
		return nil, err
	}
	return gen.GetLedgerSummary200JSONResponse{
		Month: value.Month, From: dateModel(value.From), To: dateModel(value.To),
		IncomeMinorJpy: value.IncomeJPY, ExpenseMinorJpy: value.ExpenseJPY, FixedMinorJpy: value.FixedJPY, VariableMinorJpy: value.VariableJPY,
		BudgetMinorJpy: nullableValue(value.BudgetJPY), RemainingMinorJpy: nullableValue(value.RemainingJPY),
		DailyAllowanceMinorJpy: nullableValue(value.DailyAllowanceJPY), SpentTodayMinorJpy: value.SpentTodayJPY,
		ForecastMinorJpy: value.ForecastJPY, OverOn: nullableValue(mapPointer(value.OverOn, dateModel)),
		Categories: mapItems(value.Categories, categoryAmountModel), Days: mapItems(value.Days, dayAmountModel),
		People: mapItems(value.People, personAmountModel), Upcoming: mapItems(value.Upcoming, upcomingPaymentModel),
		ReviewCount: int32(value.ReviewCount), HiddenCount: int32(value.HiddenCount),
	}, nil
}

// GetTripLedger는 GET /api/v1/trips/{tripId}/ledger이다.
func (a *API) GetTripLedger(ctx context.Context, req gen.GetTripLedgerRequestObject) (gen.GetTripLedgerResponseObject, error) {
	value, err := a.Ledger.GetTripLedger(ctx, sub(ctx), domain.ID(req.TripId))
	if err != nil {
		return nil, err
	}
	return gen.GetTripLedger200JSONResponse{
		TripId: gen.ID(value.TripID), Budgets: mapItems(value.Budgets, moneyModel), Spent: mapItems(value.Spent, moneyModel),
		SpentMinorJpy: value.SpentJPY, BudgetMinorJpy: nullableValue(value.BudgetJPY), ReservedMinorJpy: value.ReservedJPY,
		AllowanceTodayMinorJpy: nullableValue(value.AllowanceTodayJPY), DaysLeft: int32(value.DaysLeft),
		Categories: mapItems(value.Categories, categoryAmountModel), Days: mapItems(value.Days, dayAmountModel),
		People: mapItems(value.People, personAmountModel), PerDayMinorJpy: value.PerDayJPY,
		PastPerDayMinorJpy: nullableValue(value.PastPerDayJPY), PastTripCount: int32(value.PastTripCount),
		HouseholdNetMinorJpy: nullableValue(value.HouseholdNetJPY),
	}, nil
}

// GetTripBudgetDraft는 GET /api/v1/trips/{tripId}/budget-draft이다.
func (a *API) GetTripBudgetDraft(ctx context.Context, req gen.GetTripBudgetDraftRequestObject) (gen.GetTripBudgetDraftResponseObject, error) {
	value, err := a.Ledger.GetBudgetDraft(ctx, sub(ctx), domain.ID(req.TripId))
	if err != nil {
		return nil, err
	}
	return gen.GetTripBudgetDraft200JSONResponse{
		TripId: gen.ID(value.TripID), ReservedMinorJpy: value.ReservedJPY, Daily: mapItems(value.Daily, categoryAmountModel),
		TotalMinorJpy: value.TotalJPY, BasedOn: mapItems(value.BasedOn, func(id domain.ID) gen.ID { return gen.ID(id) }),
	}, nil
}

// PreviewSettlement는 GET /api/v1/ledger/settlement이다.
func (a *API) PreviewSettlement(ctx context.Context, req gen.PreviewSettlementRequestObject) (gen.PreviewSettlementResponseObject, error) {
	value, err := a.Ledger.PreviewSettlement(ctx, sub(ctx), dateInput(req.Params.From), dateInput(req.Params.To))
	if err != nil {
		return nil, err
	}
	return gen.PreviewSettlement200JSONResponse{
		From: dateModel(value.From), To: dateModel(value.To), FromSub: nullableValue(value.FromSub), ToSub: nullableValue(value.ToSub),
		AmountMinorJpy: value.AmountJPY, EstimatedCount: int32(value.EstimatedCount),
		People: mapItems(value.People, func(person ledger.SettlementPerson) gen.SettlementPerson {
			return gen.SettlementPerson{UserSub: person.UserSub, PaidMinorJpy: person.PaidJPY, OwedMinorJpy: person.OwedJPY, AdjustedMinorJpy: person.AdjustedJPY}
		}),
	}, nil
}

// ListSettlements는 GET /api/v1/ledger/settlements이다.
func (a *API) ListSettlements(ctx context.Context, req gen.ListSettlementsRequestObject) (gen.ListSettlementsResponseObject, error) {
	page, err := a.Ledger.ListSettlements(ctx, sub(ctx), ports.PageRequest{Cursor: req.Params.Cursor, Limit: req.Params.Limit})
	if err != nil {
		return nil, err
	}
	return gen.ListSettlements200JSONResponse{Items: mapItems(page.Items, settlementModel), NextCursor: nullableValue(page.NextCursor)}, nil
}

// CreateSettlement는 POST /api/v1/ledger/settlements이다.
func (a *API) CreateSettlement(ctx context.Context, req gen.CreateSettlementRequestObject) (gen.CreateSettlementResponseObject, error) {
	in := ledger.SettlementInput{
		ID: domain.ID(req.Body.Id), From: dateInput(req.Body.From), To: dateInput(req.Body.To),
		FromAccountID: (*domain.ID)(req.Body.FromAccountId), ToAccountID: (*domain.ID)(req.Body.ToAccountId),
	}
	response, err := saveOnce(ctx, a, http.StatusCreated, func(ctx context.Context) (ledger.Settlement, error) {
		return a.Ledger.CreateSettlement(ctx, sub(ctx), in)
	}, settlementModel)
	if err != nil {
		return nil, err
	}
	return gen.CreateSettlement201JSONResponse(response), nil
}

// GetFxRates는 GET /api/v1/ledger/fx이다. rates는 기준 통화 1단위의 가격이다. base=JPY이면 1엔의 외화 가격이고 DB에 저장한 값과 같다.
func (a *API) GetFxRates(ctx context.Context, req gen.GetFxRatesRequestObject) (gen.GetFxRatesResponseObject, error) {
	value, err := a.Ledger.GetFXRates(ctx, sub(ctx), ledger.FXQuery{
		Date: dateInput(req.Params.Date), Base: req.Params.Base, Quotes: strings.Split(req.Params.Quotes, ","),
	})
	if err != nil {
		return nil, err
	}
	return gen.GetFxRates200JSONResponse{Date: dateModel(value.Date), Base: gen.CurrencyCode(value.Base), Rates: value.Rates, Source: value.Source}, nil
}

func budgetReplaceInput(body gen.BudgetReplaceRequest) ledger.BudgetReplace {
	return ledger.BudgetReplace{
		Month: mapPointer(body.Month, dateInput), TripID: (*domain.ID)(body.TripId), CopyToFollowing: body.CopyToFollowing != nil && *body.CopyToFollowing,
		Budgets: mapItems(body.Budgets, func(value gen.BudgetInput) ledger.BudgetInput {
			return ledger.BudgetInput{
				CategoryID: mapPatch(value.CategoryId, func(id gen.ID) domain.ID { return domain.ID(id) }).Value,
				OwnerSub:   mapPatch(value.OwnerSub, identity[string]).Value,
				Amount:     money.Money{Minor: value.Amount.Minor, Currency: string(value.Amount.Currency)},
				Rollover:   (*ledger.Rollover)(value.Rollover),
			}
		}),
	}
}

func budgetPageModel(page ports.Page[ledger.Budget]) gen.BudgetPage {
	return gen.BudgetPage{Items: mapItems(page.Items, budgetModel), NextCursor: nullableValue(page.NextCursor)}
}

func budgetModel(value ledger.Budget) gen.Budget {
	return gen.Budget{
		Id: gen.ID(value.ID), Kind: gen.BudgetKind(value.Kind), Month: nullableValue(mapPointer(value.Month, dateModel)),
		TripId: nullableValue((*gen.ID)(value.TripID)), CategoryId: nullableValue((*gen.ID)(value.CategoryID)), OwnerSub: nullableValue(value.OwnerSub),
		Amount: moneyModel(value.Amount), Rollover: gen.BudgetRollover(value.Rollover), CarriedMinor: value.CarriedMinor, Version: gen.Version(value.Version),
	}
}

func settlementModel(value ledger.Settlement) gen.Settlement {
	return gen.Settlement{
		Id: gen.ID(value.ID), From: dateModel(value.From), To: dateModel(value.To), FromSub: value.FromSub, ToSub: value.ToSub,
		AmountMinorJpy: value.AmountJPY, TransactionId: nullableValue((*gen.ID)(value.TransactionID)), CreatedAt: value.CreatedAt,
	}
}

func categoryAmountModel(value ledger.CategoryAmount) gen.CategoryAmount {
	return gen.CategoryAmount{
		CategoryId: gen.ID(value.CategoryID), SpentMinorJpy: value.SpentJPY, BudgetMinorJpy: nullableValue(value.BudgetJPY),
		PreviousMinorJpy: value.PreviousJPY, Count: int32(value.Count),
	}
}

func dayAmountModel(value ledger.DayAmount) gen.DayAmount {
	return gen.DayAmount{Date: dateModel(value.Date), SpentMinorJpy: value.SpentJPY}
}

func personAmountModel(value ledger.PersonAmount) gen.PersonAmount {
	return gen.PersonAmount{UserSub: nullableValue(value.UserSub), PaidMinorJpy: value.PaidJPY}
}

func upcomingPaymentModel(value ledger.UpcomingPayment) gen.UpcomingPayment {
	return gen.UpcomingPayment{
		Kind: gen.UpcomingPaymentKind(value.Kind), RefId: gen.ID(value.RefID), Name: value.Name, DueOn: dateModel(value.DueOn),
		Amount: moneyModel(value.Amount), BaseMinorJpy: value.BaseJPY, Estimated: value.Estimated,
	}
}
