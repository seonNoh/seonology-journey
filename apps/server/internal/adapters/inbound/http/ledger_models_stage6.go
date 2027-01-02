package http

import (
	"encoding/json"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
)

func installmentModel(value ledger.Installment) gen.Installment {
	return gen.Installment{Count: int32(value.Count), FeeMinor: &value.FeeMinor, FirstDue: dateModel(value.FirstDue)}
}

func installmentInput(value gen.Installment) ledger.Installment {
	input := ledger.Installment{Count: int(value.Count), FirstDue: dateInput(value.FirstDue)}
	if value.FeeMinor != nil {
		input.FeeMinor = *value.FeeMinor
	}
	return input
}

func recurringRuleModel(value ledger.RecurringRule) gen.RecurringRule {
	return gen.RecurringRule{
		AccountId:    idModel(value.AccountID),
		Amount:       moneyModel(value.Amount),
		AutoPost:     value.AutoPost,
		CategoryId:   nullableID(value.CategoryID),
		EndedOn:      nullableDate(value.EndedOn),
		HolidayShift: gen.RecurringRuleHolidayShift(value.HolidayShift),
		Id:           idModel(value.ID),
		LastAmount:   nullableValue(mapPointer(value.LastAmount, moneyModel)),
		MerchantId:   nullableID(value.MerchantID),
		Name:         value.Name,
		NextOn:       nullableDate(value.NextOn),
		Rrule:        value.RRule,
		Scope:        gen.LedgerScope(value.Scope),
		Timezone:     value.Timezone,
		ToAccountId:  nullableID(value.ToAccountID),
		ToleranceBps: int32(value.ToleranceBps),
		Type:         gen.RecurringRuleType(value.Type),
		Version:      int32(value.Version),
	}
}

func cardStatementModel(value ledger.CardStatement) gen.CardStatement {
	return gen.CardStatement{
		AccountId:            idModel(value.AccountID),
		BilledMinor:          nullableValue(value.BilledMinor),
		DueOn:                dateModel(value.DueOn),
		ExpectedMinor:        value.ExpectedMinor,
		Id:                   idModel(value.ID),
		PaymentTransactionId: nullableID(value.PaymentTransactionID),
		PeriodEnd:            dateModel(value.PeriodEnd),
		State:                gen.CardStatementState(value.State),
		Version:              int32(value.Version),
	}
}

func savingsGoalModel(value ledger.SavingsGoal) gen.SavingsGoal {
	return gen.SavingsGoal{
		AccountId:          nullableID(value.AccountID),
		ClosedAt:           nullableValue(value.ClosedAt),
		DueOn:              nullableDate(value.DueOn),
		Id:                 idModel(value.ID),
		MonthlyMinor:       nullableValue(value.MonthlyMinor),
		Name:               value.Name,
		NeededMonthlyMinor: nullableValue(value.NeededMonthlyMinor),
		SavedMinor:         value.SavedMinor,
		Target:             moneyModel(value.Target),
		TripId:             nullableID(value.TripID),
		Version:            int32(value.Version),
	}
}

func transitStationModel(value ledger.TransitStation) gen.TransitStation {
	return gen.TransitStation{Region: int32(value.Region), Line: int32(value.Line), Station: int32(value.Station), Name: nullableValue(value.Name)}
}

func captureModel(value ledger.Capture) gen.Capture {
	return gen.Capture{
		AccountId: nullableID(value.AccountID),
		Amount:    nullableValue(mapPointer(value.Amount, moneyModel)),
		Candidates: mapItems(value.Candidates, func(candidate ledger.MatchCandidate) gen.MatchCandidate {
			return gen.MatchCandidate{BookedOn: dateModel(candidate.BookedOn), MerchantName: nullableValue(candidate.MerchantName),
				Score: int32(candidate.Score), Total: moneyModel(candidate.Total), TransactionId: idModel(candidate.TransactionID)}
		}),
		CardLast4:     nullableValue(value.CardLast4),
		CreatedAt:     value.CreatedAt,
		FromStation:   nullableValue(mapPointer(value.FromStation, transitStationModel)),
		Id:            idModel(value.ID),
		Kind:          gen.CaptureKind(value.Kind),
		MerchantText:  nullableValue(value.MerchantText),
		OccurredAt:    nullableValue(value.OccurredAt),
		OccurredOn:    nullableDate(value.OccurredOn),
		OwnerSub:      value.OwnerSub,
		Source:        gen.CaptureSource(value.Source),
		State:         gen.CaptureState(value.State),
		ToStation:     nullableValue(mapPointer(value.ToStation, transitStationModel)),
		TransactionId: nullableID(value.TransactionID),
		Version:       int32(value.Version),
	}
}

func captureRuleModel(value ledger.CaptureRule) gen.CaptureRule {
	return gen.CaptureRule{Enabled: value.Enabled, Id: idModel(value.ID), Issuer: value.Issuer, PackageName: value.PackageName,
		Spec: jsonObjectModel(value.Spec), Version: int32(value.Version)}
}

// jsonObjectModel은 DB의 jsonb 객체이다. 객체가 아니면 빈 객체로 보낸다.
func jsonObjectModel(raw json.RawMessage) gen.JsonObject {
	object := gen.JsonObject{}
	if err := json.Unmarshal(raw, &object); err != nil || object == nil {
		return gen.JsonObject{}
	}
	return object
}
