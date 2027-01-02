package http

import (
	"context"
	"net/http"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// ratePreparer는 외화 거래의 환율을 미리 받는다. 외부 서비스를 부르므로 saveOnce가 트랜잭션을 열기 전에 실행한다.
type ratePreparer interface {
	PrepareCreate(ctx context.Context, userSub string, in ledger.TransactionInput) error
	PreparePatch(ctx context.Context, userSub string, id domain.ID, in ledger.TransactionPatch) error
}

var _ ratePreparer = (*ledger.Service)(nil)

func pageRequest(cursor *gen.Cursor, limit *gen.Limit) ports.PageRequest {
	return ports.PageRequest{Cursor: cursor, Limit: limit}
}

func (a *API) GetHouseholdSettings(ctx context.Context, _ gen.GetHouseholdSettingsRequestObject) (gen.GetHouseholdSettingsResponseObject, error) {
	value, err := a.Ledger.GetSettings(ctx, sub(ctx))
	if err != nil {
		return nil, err
	}
	return gen.GetHouseholdSettings200JSONResponse(householdSettingsModel(value)), nil
}

func (a *API) PatchHouseholdSettings(ctx context.Context, req gen.PatchHouseholdSettingsRequestObject) (gen.PatchHouseholdSettingsResponseObject, error) {
	model, err := saveOnce(ctx, a, http.StatusOK, func(ctx context.Context) (ledger.HouseholdSettings, error) {
		return a.Ledger.PatchSettings(ctx, sub(ctx), householdSettingsInput(*req.Body))
	}, householdSettingsModel)
	if err != nil {
		return nil, err
	}
	return gen.PatchHouseholdSettings200JSONResponse(model), nil
}

func (a *API) ListAccounts(ctx context.Context, req gen.ListAccountsRequestObject) (gen.ListAccountsResponseObject, error) {
	page, err := a.Ledger.ListAccounts(ctx, sub(ctx), ledger.AccountQuery{PageRequest: pageRequest(req.Params.Cursor, req.Params.Limit),
		IncludeClosed: req.Params.IncludeClosed != nil && *req.Params.IncludeClosed})
	if err != nil {
		return nil, err
	}
	return gen.ListAccounts200JSONResponse{Items: mapItems(page.Items, accountModel), NextCursor: nullableValue(page.NextCursor)}, nil
}

func (a *API) CreateAccount(ctx context.Context, req gen.CreateAccountRequestObject) (gen.CreateAccountResponseObject, error) {
	model, err := saveOnce(ctx, a, http.StatusCreated, func(ctx context.Context) (ledger.Account, error) {
		return a.Ledger.CreateAccount(ctx, sub(ctx), accountInput(*req.Body))
	}, accountModel)
	if err != nil {
		return nil, err
	}
	return gen.CreateAccount201JSONResponse(model), nil
}

func (a *API) PatchAccount(ctx context.Context, req gen.PatchAccountRequestObject) (gen.PatchAccountResponseObject, error) {
	model, err := saveOnce(ctx, a, http.StatusOK, func(ctx context.Context) (ledger.Account, error) {
		return a.Ledger.PatchAccount(ctx, sub(ctx), domain.ID(req.Id), accountPatchInput(*req.Body))
	}, accountModel)
	if err != nil {
		return nil, err
	}
	return gen.PatchAccount200JSONResponse(model), nil
}

func (a *API) AdjustAccountBalance(ctx context.Context, req gen.AdjustAccountBalanceRequestObject) (gen.AdjustAccountBalanceResponseObject, error) {
	input := ledger.BalanceInput{OnDate: dateInput(req.Body.OnDate), BalanceMinor: req.Body.BalanceMinor,
		MarketValueMinor: mapPatch(req.Body.MarketValueMinor, identity[int64]).Value}
	model, err := saveOnce(ctx, a, http.StatusOK, func(ctx context.Context) (ledger.Account, error) {
		return a.Ledger.AdjustBalance(ctx, sub(ctx), domain.ID(req.Id), input)
	}, accountModel)
	if err != nil {
		return nil, err
	}
	return gen.AdjustAccountBalance200JSONResponse(model), nil
}

func (a *API) ListLedgerCategories(ctx context.Context, req gen.ListLedgerCategoriesRequestObject) (gen.ListLedgerCategoriesResponseObject, error) {
	page, err := a.Ledger.ListCategories(ctx, sub(ctx), pageRequest(req.Params.Cursor, req.Params.Limit))
	if err != nil {
		return nil, err
	}
	return gen.ListLedgerCategories200JSONResponse{Items: mapItems(page.Items, ledgerCategoryModel), NextCursor: nullableValue(page.NextCursor)}, nil
}

func (a *API) CreateLedgerCategory(ctx context.Context, req gen.CreateLedgerCategoryRequestObject) (gen.CreateLedgerCategoryResponseObject, error) {
	model, err := saveOnce(ctx, a, http.StatusCreated, func(ctx context.Context) (ledger.Category, error) {
		return a.Ledger.CreateCategory(ctx, sub(ctx), ledgerCategoryInput(*req.Body))
	}, ledgerCategoryModel)
	if err != nil {
		return nil, err
	}
	return gen.CreateLedgerCategory201JSONResponse(model), nil
}

func (a *API) PatchLedgerCategory(ctx context.Context, req gen.PatchLedgerCategoryRequestObject) (gen.PatchLedgerCategoryResponseObject, error) {
	model, err := saveOnce(ctx, a, http.StatusOK, func(ctx context.Context) (ledger.Category, error) {
		return a.Ledger.PatchCategory(ctx, sub(ctx), domain.ID(req.Id), ledgerCategoryPatchInput(*req.Body))
	}, ledgerCategoryModel)
	if err != nil {
		return nil, err
	}
	return gen.PatchLedgerCategory200JSONResponse(model), nil
}

func (a *API) ListMerchants(ctx context.Context, req gen.ListMerchantsRequestObject) (gen.ListMerchantsResponseObject, error) {
	query := ledger.MerchantQuery{PageRequest: pageRequest(req.Params.Cursor, req.Params.Limit)}
	if req.Params.Q != nil {
		query.Q = *req.Params.Q
	}
	page, err := a.Ledger.ListMerchants(ctx, sub(ctx), query)
	if err != nil {
		return nil, err
	}
	return gen.ListMerchants200JSONResponse{Items: mapItems(page.Items, merchantModel), NextCursor: nullableValue(page.NextCursor)}, nil
}

func (a *API) PatchMerchant(ctx context.Context, req gen.PatchMerchantRequestObject) (gen.PatchMerchantResponseObject, error) {
	model, err := saveOnce(ctx, a, http.StatusOK, func(ctx context.Context) (ledger.Merchant, error) {
		return a.Ledger.PatchMerchant(ctx, sub(ctx), domain.ID(req.Id), merchantPatchInput(*req.Body))
	}, merchantModel)
	if err != nil {
		return nil, err
	}
	return gen.PatchMerchant200JSONResponse(model), nil
}

func (a *API) ListCategoryRules(ctx context.Context, req gen.ListCategoryRulesRequestObject) (gen.ListCategoryRulesResponseObject, error) {
	page, err := a.Ledger.ListRules(ctx, sub(ctx), pageRequest(req.Params.Cursor, req.Params.Limit))
	if err != nil {
		return nil, err
	}
	return gen.ListCategoryRules200JSONResponse{Items: mapItems(page.Items, categoryRuleModel), NextCursor: nullableValue(page.NextCursor)}, nil
}

func (a *API) CreateCategoryRule(ctx context.Context, req gen.CreateCategoryRuleRequestObject) (gen.CreateCategoryRuleResponseObject, error) {
	model, err := saveOnce(ctx, a, http.StatusCreated, func(ctx context.Context) (ledger.CategoryRule, error) {
		return a.Ledger.CreateRule(ctx, sub(ctx), categoryRuleInput(*req.Body))
	}, categoryRuleModel)
	if err != nil {
		return nil, err
	}
	return gen.CreateCategoryRule201JSONResponse(model), nil
}

func (a *API) PatchCategoryRule(ctx context.Context, req gen.PatchCategoryRuleRequestObject) (gen.PatchCategoryRuleResponseObject, error) {
	model, err := saveOnce(ctx, a, http.StatusOK, func(ctx context.Context) (ledger.CategoryRule, error) {
		return a.Ledger.PatchRule(ctx, sub(ctx), domain.ID(req.Id), categoryRulePatchInput(*req.Body))
	}, categoryRuleModel)
	if err != nil {
		return nil, err
	}
	return gen.PatchCategoryRule200JSONResponse(model), nil
}

func (a *API) DeleteCategoryRule(ctx context.Context, req gen.DeleteCategoryRuleRequestObject) (gen.DeleteCategoryRuleResponseObject, error) {
	if err := runOnce(ctx, a, func(ctx context.Context) error {
		return a.Ledger.DeleteRule(ctx, sub(ctx), domain.ID(req.Id))
	}); err != nil {
		return nil, err
	}
	return gen.DeleteCategoryRule204Response{}, nil
}

func (a *API) ListTransactions(ctx context.Context, req gen.ListTransactionsRequestObject) (gen.ListTransactionsResponseObject, error) {
	page, err := a.Ledger.ListTransactions(ctx, sub(ctx), transactionQueryInput(req.Params))
	if err != nil {
		return nil, err
	}
	return gen.ListTransactions200JSONResponse(transactionPageModel(page)), nil
}

func (a *API) GetTransaction(ctx context.Context, req gen.GetTransactionRequestObject) (gen.GetTransactionResponseObject, error) {
	value, err := a.Ledger.GetTransaction(ctx, sub(ctx), domain.ID(req.Id))
	if err != nil {
		return nil, err
	}
	return gen.GetTransaction200JSONResponse(transactionModel(value)), nil
}

func (a *API) CreateTransaction(ctx context.Context, req gen.CreateTransactionRequestObject) (gen.CreateTransactionResponseObject, error) {
	input, err := transactionCreateInput(*req.Body)
	if err != nil {
		return nil, err
	}
	if rates, ok := a.Ledger.(ratePreparer); ok {
		if err := rates.PrepareCreate(ctx, sub(ctx), input); err != nil {
			return nil, err
		}
	}
	model, err := saveOnce(ctx, a, http.StatusCreated, func(ctx context.Context) (ledger.Transaction, error) {
		return a.Ledger.CreateTransaction(ctx, sub(ctx), input)
	}, transactionModel)
	if err != nil {
		return nil, err
	}
	return gen.CreateTransaction201JSONResponse(model), nil
}

func (a *API) PatchTransaction(ctx context.Context, req gen.PatchTransactionRequestObject) (gen.PatchTransactionResponseObject, error) {
	id := domain.ID(req.Id)
	input, err := transactionPatchInput(*req.Body)
	if err != nil {
		return nil, err
	}
	if rates, ok := a.Ledger.(ratePreparer); ok {
		if err := rates.PreparePatch(ctx, sub(ctx), id, input); err != nil {
			return nil, err
		}
	}
	model, err := saveOnce(ctx, a, http.StatusOK, func(ctx context.Context) (ledger.Transaction, error) {
		return a.Ledger.Patch(ctx, sub(ctx), id, input)
	}, transactionModel)
	if err != nil {
		return nil, err
	}
	return gen.PatchTransaction200JSONResponse(model), nil
}

func (a *API) DeleteTransaction(ctx context.Context, req gen.DeleteTransactionRequestObject) (gen.DeleteTransactionResponseObject, error) {
	if err := runOnce(ctx, a, func(ctx context.Context) error {
		return a.Ledger.Delete(ctx, sub(ctx), domain.ID(req.Id))
	}); err != nil {
		return nil, err
	}
	return gen.DeleteTransaction204Response{}, nil
}

func (a *API) BatchTransactions(ctx context.Context, req gen.BatchTransactionsRequestObject) (gen.BatchTransactionsResponseObject, error) {
	model, err := saveOnce(ctx, a, http.StatusOK, func(ctx context.Context) (ledger.BatchResult, error) {
		return a.Ledger.BatchTransactions(ctx, sub(ctx), batchInput(*req.Body))
	}, batchResultModel)
	if err != nil {
		return nil, err
	}
	return gen.BatchTransactions200JSONResponse(model), nil
}
