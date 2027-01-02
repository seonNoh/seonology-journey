package http

import (
	"github.com/oapi-codegen/nullable"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

func moneyModel(value money.Money) gen.Money {
	return gen.Money{Currency: value.Currency, Minor: value.Minor}
}

func moneyInput(value gen.Money) (money.Money, error) {
	result, err := money.NewMoney(value.Minor, value.Currency)
	if err != nil {
		return result, domain.ErrValidation
	}
	return result, nil
}

func idModel(value domain.ID) gen.ID { return gen.ID(value) }
func idInput(value gen.ID) domain.ID { return domain.ID(value) }

func nullableID(value *domain.ID) nullable.Nullable[gen.ID] {
	return nullableValue(mapPointer(value, idModel))
}

func nullableDate(value *domain.Date) nullable.Nullable[openapi_types.Date] {
	return nullableValue(mapPointer(value, dateModel))
}

func nullableInt(value *int) nullable.Nullable[int32] {
	return nullableValue(mapPointer(value, int32Model))
}

func nullableScope(value *ledger.Scope) nullable.Nullable[gen.LedgerScope] {
	return nullableValue(mapPointer(value, func(scope ledger.Scope) gen.LedgerScope { return gen.LedgerScope(scope) }))
}

func int32Model(value int) int32 { return int32(value) }
func intInput(value int32) int   { return int(value) }

func scopeInput(value gen.LedgerScope) ledger.Scope { return ledger.Scope(value) }

func householdSettingsModel(value ledger.HouseholdSettings) gen.HouseholdSettings {
	shares := value.ShareBps
	if shares == nil {
		shares = map[string]int{}
	}
	return gen.HouseholdSettings{
		BaseCurrency:  value.BaseCurrency,
		Home:          nullableValue(mapPointer(value.Home, func(point domain.Point) gen.Coordinates { return gen.Coordinates(point) })),
		IncomeGross:   value.IncomeGross,
		MonthStartDay: int32(value.MonthStartDay),
		ShareBps:      shares,
		ShareMode:     gen.HouseholdSettingsShareMode(value.ShareMode),
		Version:       int32(value.Version),
	}
}

func householdSettingsInput(body gen.HouseholdSettingsPatch) ledger.HouseholdSettingsPatch {
	return ledger.HouseholdSettingsPatch{
		Version:       int(body.Version),
		BaseCurrency:  body.BaseCurrency,
		MonthStartDay: mapPointer(body.MonthStartDay, intInput),
		ShareMode:     (*money.ShareMode)(body.ShareMode),
		ShareBps:      body.ShareBps,
		IncomeGross:   body.IncomeGross,
		Home:          mapPatch(body.Home, func(value gen.Coordinates) domain.Point { return domain.Point(value) }),
	}
}

func accountModel(value ledger.Account) gen.Account {
	return gen.Account{
		BalanceMinor:       value.BalanceMinor,
		BalanceOn:          dateModel(value.BalanceOn),
		ClosedAt:           nullableDate(value.ClosedAt),
		ClosingDay:         nullableInt(value.ClosingDay),
		Currency:           value.Currency,
		FxFeeBps:           int32(value.FXFeeBps),
		Id:                 idModel(value.ID),
		InNetWorth:         value.InNetWorth,
		Issuer:             nullableValue(value.Issuer),
		Kind:               gen.AccountKind(value.Kind),
		Mask:               nullableValue(value.Mask),
		Name:               value.Name,
		OwnerSub:           nullableValue(value.OwnerSub),
		PaymentDay:         nullableInt(value.PaymentDay),
		PaymentMonthOffset: int32(value.PaymentMonthOffset),
		PointRate:          nullableValue(value.PointRate),
		SettleAccountId:    nullableID(value.SettleAccountID),
		SortOrder:          int32(value.SortOrder),
		Version:            int32(value.Version),
		Visibility:         gen.AccountVisibility(value.Visibility),
	}
}

func accountInput(body gen.AccountCreateRequest) ledger.AccountInput {
	return ledger.AccountInput{
		ID:                 idInput(body.Id),
		Name:               body.Name,
		Kind:               ledger.AccountKind(body.Kind),
		Currency:           body.Currency,
		OwnerSub:           mapPatch(body.OwnerSub, identity[string]).Value,
		Visibility:         (*ledger.Visibility)(body.Visibility),
		InNetWorth:         body.InNetWorth,
		Issuer:             mapPatch(body.Issuer, identity[string]).Value,
		Mask:               mapPatch(body.Mask, identity[string]).Value,
		ClosingDay:         mapPatch(body.ClosingDay, intInput).Value,
		PaymentDay:         mapPatch(body.PaymentDay, intInput).Value,
		PaymentMonthOffset: mapPointer(body.PaymentMonthOffset, intInput),
		SettleAccountID:    mapPatch(body.SettleAccountId, idInput).Value,
		FXFeeBps:           mapPointer(body.FxFeeBps, intInput),
		PointRate:          mapPatch(body.PointRate, identity[string]).Value,
		OpeningMinor:       body.OpeningMinor,
		OpeningOn:          mapPointer(body.OpeningOn, dateInput),
	}
}

func accountPatchInput(body gen.AccountPatchRequest) ledger.AccountPatch {
	return ledger.AccountPatch{
		Version:            int(body.Version),
		Name:               body.Name,
		Visibility:         (*ledger.Visibility)(body.Visibility),
		InNetWorth:         body.InNetWorth,
		Issuer:             mapPatch(body.Issuer, identity[string]),
		Mask:               mapPatch(body.Mask, identity[string]),
		ClosingDay:         mapPatch(body.ClosingDay, intInput),
		PaymentDay:         mapPatch(body.PaymentDay, intInput),
		PaymentMonthOffset: mapPointer(body.PaymentMonthOffset, intInput),
		SettleAccountID:    mapPatch(body.SettleAccountId, idInput),
		FXFeeBps:           mapPointer(body.FxFeeBps, intInput),
		PointRate:          mapPatch(body.PointRate, identity[string]),
		SortOrder:          mapPointer(body.SortOrder, intInput),
		ClosedAt:           mapPatch(body.ClosedAt, dateInput),
	}
}

func ledgerCategoryModel(value ledger.Category) gen.LedgerCategory {
	return gen.LedgerCategory{
		ArchivedAt: nullableValue(value.ArchivedAt),
		Code:       value.Code,
		CostType:   gen.LedgerCategoryCostType(value.CostType),
		Flow:       gen.CategoryFlow(value.Flow),
		Icon:       value.Icon,
		Id:         idModel(value.ID),
		NameJa:     value.NameJa,
		NameKo:     value.NameKo,
		ParentId:   nullableID(value.ParentID),
		SortOrder:  int32(value.SortOrder),
		Version:    int32(value.Version),
	}
}

func ledgerCategoryInput(body gen.LedgerCategoryCreateRequest) ledger.CategoryInput {
	return ledger.CategoryInput{
		ID:       idInput(body.Id),
		ParentID: mapPatch(body.ParentId, idInput).Value,
		Code:     body.Code,
		NameKo:   body.NameKo,
		NameJa:   body.NameJa,
		Flow:     ledger.Flow(body.Flow),
		CostType: (*ledger.CostType)(body.CostType),
		Icon:     body.Icon,
	}
}

func ledgerCategoryPatchInput(body gen.LedgerCategoryPatchRequest) ledger.CategoryPatch {
	return ledger.CategoryPatch{
		Version:   int(body.Version),
		NameKo:    body.NameKo,
		NameJa:    body.NameJa,
		CostType:  (*ledger.CostType)(body.CostType),
		Icon:      body.Icon,
		SortOrder: mapPointer(body.SortOrder, intInput),
		Archived:  body.Archived,
	}
}

func merchantModel(value ledger.Merchant) gen.Merchant {
	return gen.Merchant{
		Aliases:           nonNil(value.Aliases),
		DefaultCategoryId: nullableID(value.DefaultCategoryID),
		DefaultScope:      nullableScope(value.DefaultScope),
		Id:                idModel(value.ID),
		Name:              value.Name,
		NameKo:            nullableValue(value.NameKo),
		PlaceId:           nullableID(value.PlaceID),
		RegNo:             nullableValue(value.RegNo),
		Version:           int32(value.Version),
	}
}

func merchantPatchInput(body gen.MerchantPatchRequest) ledger.MerchantPatch {
	return ledger.MerchantPatch{
		Version:           int(body.Version),
		Name:              body.Name,
		NameKo:            mapPatch(body.NameKo, identity[string]),
		PlaceID:           mapPatch(body.PlaceId, idInput),
		DefaultCategoryID: mapPatch(body.DefaultCategoryId, idInput),
		DefaultScope:      mapPatch(body.DefaultScope, scopeInput),
		MergeInto:         mapPointer(body.MergeInto, idInput),
	}
}

func categoryRuleModel(value ledger.CategoryRule) gen.CategoryRule {
	return gen.CategoryRule{
		CategoryId: idModel(value.CategoryID),
		Enabled:    value.Enabled,
		Field:      gen.CategoryRuleField(value.Field),
		Hits:       int32(value.Hits),
		Id:         idModel(value.ID),
		Operator:   gen.CategoryRuleOperator(value.Operator),
		Priority:   int32(value.Priority),
		Scope:      nullableScope(value.Scope),
		Source:     gen.CategoryRuleSource(value.Source),
		Value:      value.Value,
		Version:    int32(value.Version),
	}
}

func categoryRuleInput(body gen.CategoryRuleCreateRequest) ledger.CategoryRuleInput {
	return ledger.CategoryRuleInput{
		ID:          idInput(body.Id),
		Field:       ledger.RuleField(body.Field),
		Operator:    ledger.RuleOperator(body.Operator),
		Value:       body.Value,
		CategoryID:  idInput(body.CategoryId),
		Scope:       mapPatch(body.Scope, scopeInput).Value,
		ApplyToPast: body.ApplyToPast != nil && *body.ApplyToPast,
	}
}

func categoryRulePatchInput(body gen.CategoryRulePatchRequest) ledger.CategoryRulePatch {
	return ledger.CategoryRulePatch{
		Version:    int(body.Version),
		Operator:   (*ledger.RuleOperator)(body.Operator),
		Value:      body.Value,
		CategoryID: mapPointer(body.CategoryId, idInput),
		Scope:      mapPatch(body.Scope, scopeInput),
		Priority:   mapPointer(body.Priority, intInput),
		Enabled:    body.Enabled,
	}
}

func transactionModel(value ledger.Transaction) gen.Transaction {
	return gen.Transaction{
		BaseMinorJpy:   value.BaseJPY,
		BeneficiarySub: nullableValue(value.BeneficiarySub),
		BookedOn:       dateModel(value.BookedOn),
		CaptureIds:     mapItems(value.CaptureIDs, idModel),
		CardId:         nullableID(value.CardID),
		CreatedAt:      value.CreatedAt,
		CreatedBy:      value.CreatedBy,
		DayId:          nullableID(value.DayID),
		DeletedAt:      nullableValue(value.DeletedAt),
		Entries: mapItems(value.Entries, func(entry ledger.TransactionEntry) gen.LedgerEntry {
			return gen.LedgerEntry{
				AccountId:    idModel(entry.AccountID),
				AmountMinor:  entry.AmountMinor,
				AmountState:  gen.LedgerEntryAmountState(entry.AmountState),
				BaseMinorJpy: entry.BaseJPY,
				FxDate:       nullableDate(entry.FXDate),
				FxRate:       nullableValue(entry.FXRate),
				Id:           idModel(entry.ID),
				Original:     nullableValue(mapPointer(entry.Original, moneyModel)),
			}
		}),
		Id:             idModel(value.ID),
		Installment:    nullableValue(mapPointer(value.Installment, installmentModel)),
		MediaIds:       mapItems(value.MediaIDs, idModel),
		MerchantId:     nullableID(value.MerchantID),
		MerchantName:   nullableValue(value.MerchantName),
		MerchantNameKo: nullableValue(value.MerchantNameKo),
		Note:           nullableValue(value.Note),
		OccurredAt:     value.OccurredAt,
		OccurredTz:     value.OccurredTZ,
		OneOff:         value.OneOff,
		PlaceId:        nullableID(value.PlaceID),
		ReceiptIds:     mapItems(value.ReceiptIDs, idModel),
		RecurringId:    nullableID(value.RecurringID),
		RefundOf:       nullableID(value.RefundOf),
		ReviewState:    gen.ReviewState(value.ReviewState),
		ReviewerSub:    nullableValue(value.ReviewerSub),
		Scope:          gen.LedgerScope(value.Scope),
		Shares: mapItems(value.Shares, func(share ledger.TransactionShare) gen.LedgerShare {
			return gen.LedgerShare{OwedMinorJpy: share.OwedJPY, ShareBps: int32(share.ShareBps), UserSub: share.UserSub}
		}),
		Splits: mapItems(value.Splits, func(split ledger.TransactionSplit) gen.LedgerSplit {
			return gen.LedgerSplit{
				AmountMinor:   split.Amount.Minor,
				BaseMinorJpy:  split.BaseJPY,
				CategoryId:    idModel(split.CategoryID),
				Currency:      split.Amount.Currency,
				Id:            idModel(split.ID),
				Memo:          nullableValue(split.Memo),
				ReceiptItemId: nullableID(split.ReceiptItemID),
			}
		}),
		StatementId:   nullableID(value.StatementID),
		Status:        gen.TransactionStatus(value.Status),
		Tags:          nonNil(value.Tags),
		Total:         moneyModel(value.Total),
		TripId:        nullableID(value.TripID),
		Type:          gen.TransactionType(value.Type),
		UpdatedAt:     value.UpdatedAt,
		Version:       int32(value.Version),
		Visibility:    gen.TransactionVisibility(value.Visibility),
		VisitId:       nullableID(value.VisitID),
		WarrantyUntil: nullableDate(value.WarrantyUntil),
	}
}

func transactionPageModel(value ledger.TransactionPage) gen.TransactionPage {
	return gen.TransactionPage{
		Items:      mapItems(value.Items, transactionModel),
		NextCursor: nullableValue(value.NextCursor),
		Totals: gen.TransactionTotals{
			Count:           int32(value.Totals.Count),
			ExpenseMinorJpy: value.Totals.ExpenseJPY,
			HiddenCount:     int32(value.Totals.HiddenCount),
			IncomeMinorJpy:  value.Totals.IncomeJPY,
		},
	}
}

func transactionQueryInput(params gen.ListTransactionsParams) ledger.TransactionQuery {
	query := ledger.TransactionQuery{
		PageRequest: ports.PageRequest{Cursor: params.Cursor, Limit: params.Limit},
		From:        mapPointer(params.From, dateInput),
		To:          mapPointer(params.To, dateInput),
		Type:        (*ledger.TransactionType)(params.Type),
		CategoryID:  mapPointer(params.Category, idInput),
		AccountID:   mapPointer(params.Account, idInput),
		TripID:      mapPointer(params.Trip, idInput),
		PlaceID:     mapPointer(params.Place, idInput),
		PayerSub:    params.Payer,
		ReviewState: (*ledger.ReviewState)(params.Review),
		MinJPY:      params.MinMinorJpy,
		Deleted:     params.Deleted != nil && *params.Deleted,
		HasWarranty: params.HasWarranty != nil && *params.HasWarranty,
	}
	if params.Q != nil {
		query.Q = *params.Q
	}
	return query
}

func entryInputs(values *[]gen.LedgerEntryInput) (*[]ledger.EntryInput, error) {
	if values == nil {
		return nil, nil
	}
	inputs := make([]ledger.EntryInput, len(*values))
	for i, value := range *values {
		inputs[i] = ledger.EntryInput{AccountID: idInput(value.AccountId), AmountMinor: value.AmountMinor}
		if original, err := value.Original.Get(); err == nil {
			converted, err := moneyInput(original)
			if err != nil {
				return nil, err
			}
			inputs[i].Original = &converted
		}
	}
	return &inputs, nil
}

func splitInputs(values *[]gen.LedgerSplitInput) *[]ledger.SplitInput {
	return mapPointer(values, func(values []gen.LedgerSplitInput) []ledger.SplitInput {
		return mapItems(values, func(value gen.LedgerSplitInput) ledger.SplitInput {
			return ledger.SplitInput{CategoryID: idInput(value.CategoryId), AmountMinor: value.AmountMinor,
				ReceiptItemID: mapPatch(value.ReceiptItemId, idInput).Value, Memo: mapPatch(value.Memo, identity[string]).Value}
		})
	})
}

func shareInputs(values *[]gen.LedgerShareInput) *[]ledger.ShareInput {
	return mapPointer(values, func(values []gen.LedgerShareInput) []ledger.ShareInput {
		return mapItems(values, func(value gen.LedgerShareInput) ledger.ShareInput {
			return ledger.ShareInput{UserSub: value.UserSub, ShareBps: int(value.ShareBps)}
		})
	})
}

func idInputs(values *[]gen.ID) *[]domain.ID {
	return mapPointer(values, func(values []gen.ID) []domain.ID { return mapItems(values, idInput) })
}

func transactionCreateInput(body gen.TransactionCreateRequest) (ledger.TransactionInput, error) {
	total, err := moneyInput(body.Total)
	if err != nil {
		return ledger.TransactionInput{}, err
	}
	entries, err := entryInputs(body.Entries)
	if err != nil {
		return ledger.TransactionInput{}, err
	}
	return ledger.TransactionInput{
		ID:             idInput(body.Id),
		Type:           ledger.TransactionType(body.Type),
		OccurredAt:     body.OccurredAt,
		OccurredTZ:     body.OccurredTz,
		Total:          total,
		MerchantName:   mapPatch(body.MerchantName, identity[string]).Value,
		MerchantID:     mapPatch(body.MerchantId, idInput).Value,
		TripID:         mapPatch(body.TripId, idInput).Value,
		DayID:          mapPatch(body.DayId, idInput).Value,
		CardID:         mapPatch(body.CardId, idInput).Value,
		PlaceID:        mapPatch(body.PlaceId, idInput).Value,
		VisitID:        mapPatch(body.VisitId, idInput).Value,
		Scope:          (*ledger.Scope)(body.Scope),
		BeneficiarySub: mapPatch(body.BeneficiarySub, identity[string]).Value,
		Visibility:     (*ledger.Visibility)(body.Visibility),
		OneOff:         body.OneOff,
		RefundOf:       mapPatch(body.RefundOf, idInput).Value,
		Installment:    mapPatch(body.Installment, installmentInput).Value,
		Tags:           optionalSlice(body.Tags),
		Note:           mapPatch(body.Note, identity[string]).Value,
		WarrantyUntil:  mapPatch(body.WarrantyUntil, dateInput).Value,
		AccountID:      mapPointer(body.AccountId, idInput),
		CategoryID:     mapPointer(body.CategoryId, idInput),
		Entries:        optionalSlice(entries),
		Splits:         optionalSlice(splitInputs(body.Splits)),
		Shares:         optionalSlice(shareInputs(body.Shares)),
		MediaIDs:       optionalSlice(idInputs(body.MediaIds)),
	}, nil
}

// transactionPatchInput은 사람이 분류를 고친 거래를 확정한다. 상대에게 물어보는 요청이면 확인 대상으로 남는다.
func transactionPatchInput(body gen.TransactionPatchRequest) (ledger.TransactionPatch, error) {
	entries, err := entryInputs(body.Entries)
	if err != nil {
		return ledger.TransactionPatch{}, err
	}
	patch := ledger.TransactionPatch{
		Version:        int(body.Version),
		Type:           (*ledger.TransactionType)(body.Type),
		Status:         (*ledger.TransactionStatus)(body.Status),
		ReviewerSub:    mapPatch(body.ReviewerSub, identity[string]),
		OccurredAt:     body.OccurredAt,
		OccurredTZ:     body.OccurredTz,
		MerchantName:   mapPatch(body.MerchantName, identity[string]),
		MerchantID:     mapPatch(body.MerchantId, idInput),
		TripID:         mapPatch(body.TripId, idInput),
		DayID:          mapPatch(body.DayId, idInput),
		CardID:         mapPatch(body.CardId, idInput),
		PlaceID:        mapPatch(body.PlaceId, idInput),
		VisitID:        mapPatch(body.VisitId, idInput),
		Scope:          (*ledger.Scope)(body.Scope),
		BeneficiarySub: mapPatch(body.BeneficiarySub, identity[string]),
		Visibility:     (*ledger.Visibility)(body.Visibility),
		OneOff:         body.OneOff,
		RefundOf:       mapPatch(body.RefundOf, idInput),
		Installment:    mapPatch(body.Installment, installmentInput),
		Tags:           body.Tags,
		Note:           mapPatch(body.Note, identity[string]),
		WarrantyUntil:  mapPatch(body.WarrantyUntil, dateInput),
		AccountID:      mapPointer(body.AccountId, idInput),
		CategoryID:     mapPointer(body.CategoryId, idInput),
		Entries:        entries,
		Splits:         splitInputs(body.Splits),
		Shares:         shareInputs(body.Shares),
		MediaIDs:       idInputs(body.MediaIds),
		Learn:          body.Learn != nil && *body.Learn,
	}
	if body.Total != nil {
		total, err := moneyInput(*body.Total)
		if err != nil {
			return ledger.TransactionPatch{}, err
		}
		patch.Total = &total
	}
	if (body.CategoryId != nil || body.Splits != nil) && patch.ReviewerSub.Value == nil {
		confirmed := ledger.ReviewConfirmed
		patch.ReviewState = &confirmed
	}
	return patch, nil
}

func batchInput(body gen.TransactionBatchRequest) ledger.BatchRequest {
	return ledger.BatchRequest{
		Action: ledger.BatchAction(body.Action),
		Items: mapItems(body.Items, func(item gen.VersionedId) ledger.VersionedID {
			return ledger.VersionedID{ID: idInput(item.Id), Version: int(item.Version)}
		}),
		CategoryID: mapPointer(body.CategoryId, idInput),
		TripID:     mapPatch(body.TripId, idInput),
		Scope:      (*ledger.Scope)(body.Scope),
	}
}

func batchResultModel(value ledger.BatchResult) gen.BatchResult {
	return gen.BatchResult{
		Conflicts: mapItems(value.Conflicts, func(item ledger.VersionedID) gen.BatchConflict {
			return gen.BatchConflict{Id: idModel(item.ID), Version: int32(item.Version)}
		}),
		Missing:   mapItems(value.Missing, idModel),
		Succeeded: mapItems(value.Succeeded, idModel),
	}
}
