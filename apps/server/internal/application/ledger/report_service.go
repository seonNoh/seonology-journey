package ledger

import (
	"context"
	"errors"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

var _ ReportUseCases = (*Service)(nil)

func (s *Service) ListBudgets(ctx context.Context, userSub string, query BudgetQuery) (ports.Page[Budget], error) {
	if err := checkBudgetTarget(query.Month, query.TripID); err != nil {
		return ports.Page[Budget]{}, err
	}
	return s.Budgets.Budgets(ctx, userSub, query)
}

// ReplaceBudgets는 바꾼 뒤의 예산을 반환한다. 없는 여행이면 이 요청의 응답에 404가 없으므로 ErrValidation이다.
func (s *Service) ReplaceBudgets(ctx context.Context, userSub string, in BudgetReplace) (ports.Page[Budget], error) {
	in, err := checkBudgets(userSub, in)
	if err != nil {
		return ports.Page[Budget]{}, err
	}
	var page ports.Page[Budget]
	err = s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := s.Budgets.ReplaceBudgets(ctx, userSub, in); err != nil {
			return err
		}
		page.Items, err = s.allBudgets(ctx, userSub, BudgetQuery{Month: in.Month, TripID: in.TripID})
		return err
	})
	if errors.Is(err, domain.ErrNotFound) {
		err = invalid("예산의 여행")
	}
	return page, err
}

// GetSummary는 DB를 세 번 왕복한다. 월 시작일을 알아야 기간을 정할 수 있어 설정을 먼저 읽는다.
func (s *Service) GetSummary(ctx context.Context, userSub, month string) (LedgerSummary, error) {
	if _, err := NewMonthRange(month, 1, ""); err != nil {
		return LedgerSummary{}, err
	}
	settings, err := s.Settings.Settings(ctx, userSub)
	if err != nil {
		return LedgerSummary{}, err
	}
	period, err := NewMonthRange(month, settings.MonthStartDay, s.today())
	if err != nil {
		return LedgerSummary{}, err
	}
	figures, err := s.Summaries.MonthFigures(ctx, userSub, period)
	if err != nil {
		return LedgerSummary{}, err
	}
	first := domain.Date(month + "-01")
	budgets, err := s.allBudgets(ctx, userSub, BudgetQuery{Month: &first})
	if err != nil {
		return LedgerSummary{}, err
	}
	summary, err := summarizeMonth(month, period, figures, budgets)
	return summary, moneyError(err)
}

// GetTripLedger는 DB를 두 번 왕복하고, 엔이 아닌 예산이 있으면 환율을 한 번 더 읽는다.
func (s *Service) GetTripLedger(ctx context.Context, userSub string, tripID domain.ID) (TripLedgerSummary, error) {
	today := s.today()
	figures, err := s.Summaries.TripFigures(ctx, userSub, tripID, today)
	if err != nil {
		return TripLedgerSummary{}, err
	}
	budgets, err := s.allBudgets(ctx, userSub, BudgetQuery{TripID: &tripID})
	if err != nil {
		return TripLedgerSummary{}, err
	}
	currencies := make([]string, len(budgets))
	for i, budget := range budgets {
		currencies[i] = budget.Amount.Currency
	}
	var rates map[string]DatedRate
	if currencies = foreign(currencies); len(currencies) > 0 {
		if rates, err = s.Rates.RatesOn(ctx, today, currencies); err != nil {
			return TripLedgerSummary{}, err
		}
	}
	summary, err := summarizeTrip(tripID, today, figures, budgets, rates)
	return summary, moneyError(err)
}

func (s *Service) GetBudgetDraft(ctx context.Context, userSub string, tripID domain.ID) (BudgetDraft, error) {
	figures, err := s.Summaries.TripDraftFigures(ctx, userSub, tripID)
	if err != nil {
		return BudgetDraft{}, err
	}
	draft, err := draftBudget(tripID, figures)
	return draft, moneyError(err)
}

func (s *Service) PreviewSettlement(ctx context.Context, userSub string, from, to domain.Date) (SettlementPreview, error) {
	if err := checkPeriod(from, to); err != nil {
		return SettlementPreview{}, err
	}
	preview, _, err := s.settle(ctx, userSub, from, to)
	return preview, err
}

func (s *Service) settle(ctx context.Context, userSub string, from, to domain.Date) (SettlementPreview, SettlementFigures, error) {
	members, err := s.Settings.Members(ctx, userSub)
	if err != nil {
		return SettlementPreview{}, SettlementFigures{}, err
	}
	figures, err := s.Settlements.SettlementFigures(ctx, userSub, from, to)
	if err != nil {
		return SettlementPreview{}, SettlementFigures{}, err
	}
	preview, err := previewSettlement(from, to, members, figures)
	return preview, figures, moneyError(err)
}

func (s *Service) ListSettlements(ctx context.Context, userSub string, page ports.PageRequest) (ports.Page[Settlement], error) {
	return s.Settlements.Settlements(ctx, userSub, page)
}

// CreateSettlement는 미리 보기와 같은 금액으로 정산을 완료한다. 두 계정이 모두 있으면 이체 거래를 함께 만든다.
// 저장소가 트랜잭션 안에서 거래를 잠그므로 두 사람이 동시에 눌러도 한 번만 정산된다.
func (s *Service) CreateSettlement(ctx context.Context, userSub string, in SettlementInput) (Settlement, error) {
	if err := checkPeriod(in.From, in.To); err != nil {
		return Settlement{}, err
	}
	if !in.ID.Valid() || (in.FromAccountID == nil) != (in.ToAccountID == nil) {
		return Settlement{}, invalid("정산")
	}
	var saved Settlement
	err := s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		preview, figures, err := s.settle(ctx, userSub, in.From, in.To)
		if err != nil {
			return err
		}
		if preview.FromSub == nil || preview.ToSub == nil {
			return invalid("정산할 금액")
		}
		settlement := Settlement{
			ID: in.ID, From: in.From, To: in.To, FromSub: *preview.FromSub, ToSub: *preview.ToSub,
			AmountJPY: preview.AmountJPY, CreatedBy: userSub,
		}
		if in.FromAccountID != nil {
			if settlement.TransactionID, err = s.transferSettlement(ctx, userSub, settlement, *in.FromAccountID, *in.ToAccountID); err != nil {
				return err
			}
		}
		saved, err = s.Settlements.SaveSettlement(ctx, userSub, settlement, figures.TransactionIDs)
		return err
	})
	return saved, err
}

// transferSettlement는 보내는 사람의 엔 계정에서 받는 사람의 엔 계정으로 옮기는 이체를 만든다.
// 잔액만 공개한 계정이어도 정산은 두 사람이 함께 보는 기록이므로 공개로 저장한다.
// 상대가 잔액만 공개한 계정에서 보내는 이체는 Create가 거절하므로 보내는 사람이 정산을 완료해야 한다.
func (s *Service) transferSettlement(ctx context.Context, userSub string, settlement Settlement, from, to domain.ID) (*domain.ID, error) {
	accounts, err := s.Accounts.AccountsByID(ctx, userSub, []domain.ID{from, to})
	if err != nil {
		return nil, err
	}
	for id, owner := range map[domain.ID]string{from: settlement.FromSub, to: settlement.ToSub} {
		account, ok := accounts[id]
		if !ok || account.OwnerSub == nil || *account.OwnerSub != owner || account.Currency != money.BaseCurrency || account.ClosedAt != nil {
			return nil, invalid("정산 계정")
		}
	}
	id, err := newID()
	if err != nil {
		return nil, err
	}
	scope, visibility, note := ScopeShared, VisibilityShared, "정산"
	transaction, err := s.Create(ctx, userSub, TransactionInput{
		ID: id, Type: TypeTransfer, OccurredAt: s.now(), OccurredTZ: homeZone, Total: yen(settlement.AmountJPY),
		Scope: &scope, Visibility: &visibility, Note: &note,
		Entries: []EntryInput{{AccountID: from, AmountMinor: -settlement.AmountJPY}, {AccountID: to, AmountMinor: settlement.AmountJPY}},
	})
	return &transaction.ID, err
}

// GetFXRates는 저장된 환율만 읽는다. 주말과 휴일은 직전 고시일의 값이고 Date가 그 고시일이다.
// 기준 통화가 엔이면 Rates는 DB에 저장한 방향, 곧 1엔의 외화 가격이다.
func (s *Service) GetFXRates(ctx context.Context, _ string, query FXQuery) (FXRates, error) {
	if err := checkFXQuery(query); err != nil {
		return FXRates{}, err
	}
	var rates map[string]DatedRate
	if currencies := foreign(append([]string{query.Base}, query.Quotes...)); len(currencies) > 0 {
		var err error
		if rates, err = s.Rates.RatesOn(ctx, query.Date, currencies); err != nil {
			return FXRates{}, err
		}
	}
	return quoteRates(query, rates)
}
