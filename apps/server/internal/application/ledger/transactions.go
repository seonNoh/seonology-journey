package ledger

import (
	"context"
	"errors"
	"math/big"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const (
	// maxMinor는 한 금액의 한도이다. 줄이 maxLines개여도 int64의 합이 넘치지 않는다.
	maxMinor  = int64(1_000_000_000_000_000)
	maxLines  = 100
	noteLimit = 2000
	memoLimit = 200
	tagLimit  = 40
	maxTags   = 20
	maxMedia  = 100
	fullBps   = 10000

	exchangeSource = "exchange" // 실제로 바꾼 비율
	rateMaxAge     = 7 * 24 * time.Hour
	rateTimeout    = 5 * time.Second
)

func (s *Service) ListTransactions(ctx context.Context, userSub string, query TransactionQuery) (TransactionPage, error) {
	if query.From != nil && !query.From.Valid() || query.To != nil && !query.To.Valid() {
		return TransactionPage{}, invalid("날짜")
	}
	return s.Transactions.Transactions(ctx, userSub, query)
}

func (s *Service) GetTransaction(ctx context.Context, userSub string, id domain.ID) (Transaction, error) {
	return s.Transactions.Transaction(ctx, userSub, id)
}

func (s *Service) Create(ctx context.Context, userSub string, in TransactionInput) (Transaction, error) {
	var saved Transaction
	err := s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		tx, err := s.newTransaction(ctx, userSub, in)
		if err != nil {
			return err
		}
		if saved, err = s.Transactions.SaveTransaction(ctx, userSub, tx, 0); err != nil {
			return err
		}
		if in.Installment != nil {
			if err := s.saveInstallment(ctx, userSub, &saved, in.Installment); err != nil {
				return err
			}
		}
		if err := s.transactionSaved(ctx, userSub, saved); err != nil {
			return err
		}
		return s.Accounts.TouchAccounts(ctx, userSub, accountIDs(saved.Entries))
	})
	return saved, err
}

func (s *Service) CreateTransaction(ctx context.Context, userSub string, in TransactionInput) (Transaction, error) {
	var saved Transaction
	err := s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		amounts, err := s.paidAmounts(ctx, userSub, in)
		if err != nil {
			return err
		}
		if err := s.Transactions.LockAmounts(ctx, amounts); err != nil {
			return err
		}
		saved, err = s.Create(ctx, userSub, in)
		return err
	})
	return saved, err
}

// paidAmounts는 이 거래로 연결될 결제의 금액이다. 현지 통화로 냈으면 카드의 청구액도 넣는다. 명세서는 청구액으로 찾는다.
func (s *Service) paidAmounts(ctx context.Context, userSub string, in TransactionInput) ([]money.Money, error) {
	amounts := []money.Money{in.Total}
	var ids []domain.ID
	for _, entry := range in.Entries {
		if entry.Original != nil {
			ids = append(ids, entry.AccountID)
		}
	}
	if len(ids) == 0 {
		return amounts, nil
	}
	accounts, err := s.Accounts.AccountsByID(ctx, userSub, ids)
	if err != nil {
		return nil, err
	}
	for _, entry := range in.Entries {
		account, ok := accounts[entry.AccountID]
		if entry.Original == nil || !ok {
			continue
		}
		billed, err := absMinor(entry.AmountMinor)
		if err != nil {
			return nil, err
		}
		amounts = append(amounts, money.Money{Minor: billed, Currency: account.Currency})
	}
	return amounts, nil
}

func (s *Service) Patch(ctx context.Context, userSub string, id domain.ID, in TransactionPatch) (Transaction, error) {
	var saved Transaction
	err := s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		old, err := s.lockTransaction(ctx, userSub, id)
		if err != nil {
			return err
		}
		var touched []domain.ID
		if saved, touched, err = s.apply(ctx, userSub, old, in); err != nil {
			return err
		}
		return s.Accounts.TouchAccounts(ctx, userSub, touched)
	})
	return saved, err
}

func (s *Service) Delete(ctx context.Context, userSub string, id domain.ID) error {
	return s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		old, err := s.lockTransaction(ctx, userSub, id)
		if err != nil {
			return err
		}
		if err := s.Transactions.DeleteTransaction(ctx, userSub, id); err != nil {
			return err
		}
		fees, err := s.purchaseChanged(ctx, userSub, old, s.trashed(old))
		if err != nil {
			return err
		}
		return s.Accounts.TouchAccounts(ctx, userSub, append(fees, accountIDs(old.Entries)...))
	})
}

func (s *Service) transactionSaved(ctx context.Context, userSub string, saved Transaction) error {
	if s.TransactionSaved == nil {
		return nil
	}
	return s.TransactionSaved(ctx, userSub, saved)
}

// saveInstallment는 저장한 거래의 할부를 바꾼다. in이 nil이면 할부를 없앤다.
func (s *Service) saveInstallment(ctx context.Context, userSub string, saved *Transaction, in *Installment) error {
	if s.Installments == nil {
		return ErrNotReady
	}
	made, err := s.Installments.SaveInstallment(ctx, userSub, *saved, in)
	if err == nil {
		saved.Installment = made
	}
	return err
}

// trashed는 방금 휴지통으로 옮긴 거래이다. 삭제한 시각은 DB가 정하므로 purchaseChanged에만 쓴다.
func (s *Service) trashed(tx Transaction) Transaction {
	now := s.now()
	tx.DeletedAt = &now
	return tx
}

// purchaseChanged는 구매를 취소하거나 지우거나 되돌린 것을 할부 수수료에도 적용하고, 잔액이 바뀐 계정을 반환한다.
func (s *Service) purchaseChanged(ctx context.Context, userSub string, before, after Transaction) ([]domain.ID, error) {
	if s.Installments == nil || before.Installment == nil && !before.HiddenInstallment {
		return nil, nil
	}
	return s.Installments.PurchaseChanged(ctx, userSub, before, after)
}

// splitsPayment는 회차를 다시 계산해야 하는 변경인지 확인한다.
func splitsPayment(old, saved Transaction) bool {
	same := func(a, b TransactionEntry) bool { return a.AccountID == b.AccountID && a.AmountMinor == b.AmountMinor }
	return old.Type != saved.Type || old.Status != saved.Status || old.BookedOn != saved.BookedOn || !slices.EqualFunc(old.Entries, saved.Entries, same)
}

// lockTransaction은 휴지통에 없는 거래를 잠근다.
func (s *Service) lockTransaction(ctx context.Context, userSub string, id domain.ID) (Transaction, error) {
	locked, err := s.Transactions.LockTransactions(ctx, userSub, []domain.ID{id})
	if err != nil {
		return Transaction{}, err
	}
	if len(locked) != 1 || locked[0].DeletedAt != nil {
		return Transaction{}, domain.ErrNotFound
	}
	return locked[0], nil
}

func (s *Service) newTransaction(ctx context.Context, userSub string, in TransactionInput) (Transaction, error) {
	tx := Transaction{ID: in.ID, Type: in.Type, Status: valueOr(in.Status, StatusPosted), ReviewState: valueOr(in.ReviewState, ReviewConfirmed),
		Total: in.Total, TripID: in.TripID, DayID: in.DayID, CardID: in.CardID, PlaceID: in.PlaceID, VisitID: in.VisitID, Scope: ScopeShared,
		OneOff: valueOr(in.OneOff, false), RefundOf: in.RefundOf, RecurringID: in.RecurringID, RecurringOn: in.RecurringOn, StatementID: in.StatementID,
		WarrantyUntil: in.WarrantyUntil, CreatedBy: userSub}
	if !in.ID.Valid() {
		return tx, invalid("거래 식별자")
	}
	if err := setTime(&tx, in.OccurredAt, in.OccurredTZ); err != nil {
		return tx, err
	}
	var err error
	if tx.Note, err = optionalText(in.Note, "메모", noteLimit); err != nil {
		return tx, err
	}
	if tx.Tags, err = cleanTags(in.Tags); err != nil {
		return tx, err
	}
	if tx.MediaIDs, err = uniqueIDs(in.MediaIDs, maxMedia); err != nil {
		return tx, err
	}
	if err := checkFields(tx); err != nil {
		return tx, err
	}
	original, err := s.refundTarget(ctx, userSub, tx)
	if err != nil {
		return tx, err
	}

	entries, single := in.Entries, in.AccountID
	if len(entries) > 0 {
		single = nil
	}
	accounts, err := s.loadAccounts(ctx, userSub, entries, single, nil)
	if err != nil {
		return tx, err
	}
	fallback := VisibilityShared
	for _, account := range accounts {
		if account.Visibility != VisibilityShared {
			fallback = VisibilityPrivate
		}
	}
	if original != nil && original.Visibility == VisibilityPrivate {
		fallback = VisibilityPrivate
	}
	beneficiary := ports.PatchField[string]{Set: in.BeneficiarySub != nil, Value: in.BeneficiarySub}
	if err := s.setAudience(ctx, userSub, &tx, in.Visibility, in.Scope, beneficiary, fallback); err != nil {
		return tx, err
	}
	if err := checkRefundAudience(tx, original); err != nil {
		return tx, err
	}
	if err := s.setMerchant(ctx, userSub, &tx, ports.PatchField[domain.ID]{Set: in.MerchantID != nil, Value: in.MerchantID},
		ports.PatchField[string]{Set: in.MerchantName != nil, Value: in.MerchantName}); err != nil {
		return tx, err
	}

	splits := in.Splits
	if len(splits) == 0 && tx.Type != TypeTransfer && tx.Type != TypeOpening {
		category := in.CategoryID
		if category == nil && original != nil && len(original.Splits) == 1 {
			category = &original.Splits[0].CategoryID
		}
		if category == nil {
			if category, err = s.defaultCategory(ctx, userSub, &tx, in); err != nil {
				return tx, err
			}
		}
		splits = []SplitInput{{CategoryID: *category}}
	} else if in.CategoryID != nil && len(splits) == 0 {
		return tx, invalid("분류")
	}
	if err := s.setMoney(ctx, userSub, &tx, moneyPlan{entries: entries, single: single, accounts: accounts, splits: splits}); err != nil {
		return tx, err
	}
	if err := s.setShares(ctx, userSub, &tx, in.Shares, accounts); err != nil {
		return tx, err
	}
	return tx, checkTransaction(tx)
}

// defaultCategory는 분류를 보내지 않은 거래의 분류이다. 근거가 없으면 기타로 두고 확인 대상으로 표시한다.
func (s *Service) defaultCategory(ctx context.Context, userSub string, tx *Transaction, in TransactionInput) (*domain.ID, error) {
	code := codeMisc
	switch tx.Type {
	case TypeExpense, TypeRefund:
		found, err := s.Classify(ctx, userSub, ClassifyInput{MerchantID: tx.MerchantID, MerchantName: valueOr(tx.MerchantName, "")})
		if err != nil {
			return nil, err
		}
		if in.Scope == nil && in.Visibility == nil && in.BeneficiarySub == nil && tx.Visibility == VisibilityShared {
			setValue(&tx.Scope, found.Scope)
		}
		if found.Source == "" && in.ReviewState == nil {
			tx.ReviewState = ReviewNeeded
		}
		if found.Source != "" {
			category, err := s.Categories.Category(ctx, userSub, found.CategoryID)
			if err != nil {
				return nil, err
			}
			if !matchesFlow(tx.Type, category.Flow) {
				break
			}
		}
		return &found.CategoryID, nil
	case TypeIncome:
		code = codeOtherIncome
		if in.ReviewState == nil {
			tx.ReviewState = ReviewNeeded
		}
	}
	categories, err := s.Categories.CategoriesByCode(ctx, userSub, []string{code})
	if err != nil {
		return nil, err
	}
	category, ok := categories[code]
	if !ok {
		return nil, errors.New("기본 분류가 없습니다")
	}
	return &category.ID, nil
}

// apply는 잠근 거래를 고쳐 저장하고, 잔액을 다시 알려야 하는 계정을 반환한다.
// 여러 거래를 고칠 때 계정의 잠금 순서가 엇갈리지 않도록 TouchAccounts는 호출자가 마지막에 한 번 부른다.
func (s *Service) apply(ctx context.Context, userSub string, old Transaction, in TransactionPatch) (Transaction, []domain.ID, error) {
	fail := func(err error) (Transaction, []domain.ID, error) { return Transaction{}, nil, err }
	if err := kit.CheckVersion(old.Version, in.Version); err != nil {
		return fail(err)
	}
	tx := old
	if in.Type != nil && *in.Type != old.Type {
		if *in.Type == TypeOpening || old.Type == TypeOpening {
			return fail(invalid("거래 종류"))
		}
		tx.Type = *in.Type
	}
	setValue(&tx.Status, in.Status)
	setValue(&tx.Total, in.Total)
	if in.OccurredAt != nil || in.OccurredTZ != nil {
		if err := setTime(&tx, valueOr(in.OccurredAt, old.OccurredAt), valueOr(in.OccurredTZ, old.OccurredTZ)); err != nil {
			return fail(err)
		}
	}
	setPatch(&tx.TripID, in.TripID)
	if !sameValue(tx.TripID, old.TripID) { // 날짜와 카드는 여행에 딸려 있다.
		tx.DayID, tx.CardID = nil, nil
	}
	setPatch(&tx.DayID, in.DayID)
	setPatch(&tx.CardID, in.CardID)
	setPatch(&tx.PlaceID, in.PlaceID)
	setPatch(&tx.VisitID, in.VisitID)
	setValue(&tx.OneOff, in.OneOff)
	setPatch(&tx.RefundOf, in.RefundOf)
	if tx.Type != TypeRefund && !in.RefundOf.Set {
		tx.RefundOf = nil
	}
	setPatch(&tx.RecurringID, in.RecurringID)
	setPatch(&tx.RecurringOn, in.RecurringOn)
	if tx.RecurringID == nil && !in.RecurringOn.Set {
		tx.RecurringOn = nil
	}
	setPatch(&tx.StatementID, in.StatementID)
	setPatch(&tx.WarrantyUntil, in.WarrantyUntil)
	if err := patchText(&tx.Note, in.Note, "메모", noteLimit); err != nil {
		return fail(err)
	}
	var err error
	if in.Tags != nil {
		if tx.Tags, err = cleanTags(*in.Tags); err != nil {
			return fail(err)
		}
	}
	if in.MediaIDs != nil {
		if tx.MediaIDs, err = uniqueIDs(*in.MediaIDs, maxMedia); err != nil {
			return fail(err)
		}
	}
	if in.ReviewerSub.Set {
		tx.ReviewerSub = in.ReviewerSub.Value
		if tx.ReviewerSub != nil {
			if err := s.member(ctx, userSub, *tx.ReviewerSub); err != nil {
				return fail(err)
			}
			tx.ReviewState = ReviewNeeded
		}
	}
	setValue(&tx.ReviewState, in.ReviewState)
	if in.ReviewState != nil && *in.ReviewState == ReviewConfirmed && !in.ReviewerSub.Set {
		tx.ReviewerSub = nil
	}
	if err := checkFields(tx); err != nil {
		return fail(err)
	}

	if in.Visibility != nil || in.Scope != nil || in.BeneficiarySub.Set {
		if err := s.setAudience(ctx, userSub, &tx, in.Visibility, in.Scope, in.BeneficiarySub, old.Visibility); err != nil {
			return fail(err)
		}
	}
	if in.RefundOf.Value != nil || tx.RefundOf != nil && tx.Visibility != old.Visibility {
		original, err := s.refundTarget(ctx, userSub, tx)
		if err != nil {
			return fail(err)
		}
		if err := checkRefundAudience(tx, original); err != nil {
			return fail(err)
		}
	}
	if in.MerchantID.Set || in.MerchantName.Set || tx.Visibility == VisibilityShared && old.Visibility == VisibilityPrivate {
		if err := s.setMerchant(ctx, userSub, &tx, in.MerchantID, in.MerchantName); err != nil {
			return fail(err)
		}
	}

	plan, changed, err := patchPlan(old, tx, in)
	if err != nil {
		return fail(err)
	}
	if changed {
		if !plan.keepEntries {
			if plan.accounts, err = s.loadAccounts(ctx, userSub, plan.entries, plan.single, old.Entries); err != nil {
				return fail(err)
			}
		}
		if err := s.setMoney(ctx, userSub, &tx, plan); err != nil {
			return fail(err)
		}
	}
	if changed || in.Shares != nil || tx.Scope != old.Scope || tx.Scope == ScopeShared && len(old.Shares) == 0 {
		if plan.accounts == nil {
			if plan.accounts, err = s.Accounts.AccountsByID(ctx, userSub, accountIDs(tx.Entries)); err != nil {
				return fail(err)
			}
		}
		var shares []ShareInput
		if in.Shares != nil {
			shares = *in.Shares
		}
		if err := s.setShares(ctx, userSub, &tx, shares, plan.accounts); err != nil {
			return fail(err)
		}
	}
	if err := checkTransaction(tx); err != nil {
		return fail(err)
	}

	saved, err := s.Transactions.SaveTransaction(ctx, userSub, tx, old.Version)
	if err != nil {
		return fail(err)
	}
	if tx.Visibility != old.Visibility {
		if err := s.Transactions.SetReceiptVisibility(ctx, userSub, tx.ID, tx.Visibility); err != nil {
			return fail(err)
		}
		if s.AudienceChanged != nil {
			if err := s.AudienceChanged(ctx, userSub, saved); err != nil {
				return fail(err)
			}
		}
	}
	if in.Learn && (in.CategoryID != nil || in.Splits != nil) {
		if err := s.learn(ctx, userSub, saved, in.Scope); err != nil {
			return fail(err)
		}
	}
	if err := s.applyInstallment(ctx, userSub, old, &saved, in.Installment); err != nil {
		return fail(err)
	}
	fees, err := s.purchaseChanged(ctx, userSub, old, saved)
	if err != nil {
		return fail(err)
	}
	if err := s.transactionSaved(ctx, userSub, saved); err != nil {
		return fail(err)
	}
	return saved, append(append(accountIDs(old.Entries), accountIDs(saved.Entries)...), fees...), nil
}

// applyInstallment는 할부의 조건이 바뀌었거나 거래의 금액과 날짜가 바뀌었을 때 회차를 다시 계산한다.
// 상대가 공개하지 않은 카드의 할부는 조건을 바꿀 수 없고, 거래를 고치면 저장된 조건으로 다시 계산한다.
func (s *Service) applyInstallment(ctx context.Context, userSub string, old Transaction, saved *Transaction, in ports.PatchField[Installment]) error {
	exists := old.Installment != nil || old.HiddenInstallment
	switch {
	case in.Set && old.HiddenInstallment:
		return domain.ErrForbidden
	case in.Set && (exists || in.Value != nil):
		return s.saveInstallment(ctx, userSub, saved, in.Value)
	case exists && splitsPayment(old, *saved):
		if s.Installments == nil {
			return ErrNotReady
		}
		if old.HiddenInstallment && !slices.Equal(accountIDs(old.Entries), accountIDs(saved.Entries)) {
			return domain.ErrForbidden // 자기 카드로 바꾸면 가려 둔 조건이 그 카드의 할부가 되어 보인다
		}
		return s.Installments.SplitAgain(ctx, userSub, *saved)
	}
	return nil
}

// patchPlan은 다시 계산할 줄을 정한다. 금액과 관련된 칸이 그대로이면 false이고 저장된 줄을 유지한다.
func patchPlan(old, tx Transaction, in TransactionPatch) (moneyPlan, bool, error) {
	plan := moneyPlan{keepEntries: true}
	amountChanged := tx.Type != old.Type || tx.Total != old.Total
	redated := tx.BookedOn != old.BookedOn && slices.ContainsFunc(old.Entries, func(e TransactionEntry) bool { return e.AmountState == AmountEstimated })
	switch {
	case in.Entries != nil && len(*in.Entries) > 0:
		plan.keepEntries, plan.entries = false, *in.Entries
	case in.AccountID != nil && (len(old.Entries) != 1 || old.Entries[0].AccountID != *in.AccountID):
		plan.keepEntries, plan.single = false, in.AccountID
	case amountChanged && len(old.Entries) != 1:
		return plan, false, invalid("계정 금액")
	case (amountChanged || redated) && len(old.Entries) == 1:
		plan.keepEntries, plan.single = false, &old.Entries[0].AccountID
	}
	if plan.single != nil && direction(tx.Type) == 0 {
		// 시작 잔액과 조정 거래는 원래의 부호를 유지한다.
		if len(old.Entries) != 1 || tx.Type == TypeTransfer || tx.Type != old.Type {
			return plan, false, invalid("계정 금액")
		}
		amount := tx.Total.Minor
		if old.Entries[0].AmountMinor < 0 {
			amount = -amount
		}
		plan.entries, plan.single = []EntryInput{{AccountID: *plan.single, AmountMinor: amount}}, nil
	}

	splitsChanged := true
	switch {
	case in.Splits != nil && (len(*in.Splits) > 0 || tx.Type == TypeTransfer):
		plan.splits = *in.Splits
	case in.CategoryID != nil:
		if tx.Type == TypeTransfer || tx.Type == TypeOpening {
			return plan, false, invalid("분류")
		}
		plan.splits = []SplitInput{{CategoryID: *in.CategoryID}}
		if len(old.Splits) == 1 {
			plan.splits[0].ReceiptItemID, plan.splits[0].Memo = old.Splits[0].ReceiptItemID, old.Splits[0].Memo
		}
	case len(old.Splits) == 1 && tx.Type != TypeTransfer:
		split := old.Splits[0]
		plan.splits = []SplitInput{{CategoryID: split.CategoryID, ReceiptItemID: split.ReceiptItemID, Memo: split.Memo}}
		splitsChanged = false
	case amountChanged && tx.Type != TypeOpening && (len(old.Splits) > 0 || tx.Type != TypeTransfer):
		return plan, false, invalid("분류 금액")
	default:
		for _, split := range old.Splits {
			plan.splits = append(plan.splits, SplitInput{CategoryID: split.CategoryID, AmountMinor: split.Amount.Minor,
				ReceiptItemID: split.ReceiptItemID, Memo: split.Memo})
		}
		splitsChanged = false
	}
	if tx.Type == TypeTransfer && splitsChanged && plan.keepEntries {
		// 수수료가 바뀌면 받은 쪽의 엔 금액도 다시 맞춘다.
		plan.keepEntries = false
		for _, entry := range old.Entries {
			plan.entries = append(plan.entries, EntryInput{AccountID: entry.AccountID, AmountMinor: entry.AmountMinor, Original: entry.Original})
		}
	}
	return plan, splitsChanged || !plan.keepEntries, nil
}

func setTime(tx *Transaction, at time.Time, zone string) error {
	location, err := time.LoadLocation(zone)
	if err != nil || zone == "" || zone == "Local" || at.IsZero() || at.Year() < 1970 || at.Year() > 9999 {
		return invalid("시각")
	}
	tx.OccurredAt, tx.OccurredTZ = at.UTC(), zone
	tx.BookedOn = domain.Date(at.In(location).Format(time.DateOnly))
	return nil
}

func checkFields(tx Transaction) error {
	if tx.Total.Minor < 0 || tx.Total.Minor > maxMinor {
		return invalid("금액")
	}
	if _, err := money.CurrencyExponent(tx.Total.Currency); err != nil {
		return moneyError(err)
	}
	switch {
	case !slices.Contains([]TransactionType{TypeExpense, TypeIncome, TypeTransfer, TypeRefund, TypeAdjustment, TypeOpening}, tx.Type):
		return invalid("거래 종류")
	case tx.Status != StatusPending && tx.Status != StatusPosted && tx.Status != StatusVoided:
		return invalid("거래 상태")
	case tx.ReviewState != ReviewAuto && tx.ReviewState != ReviewNeeded && tx.ReviewState != ReviewConfirmed:
		return invalid("확인 상태")
	case tx.WarrantyUntil != nil && !tx.WarrantyUntil.Valid():
		return invalid("보증 기간")
	case tx.RecurringOn != nil && (tx.RecurringID == nil || !tx.RecurringOn.Valid()):
		return invalid("정기 지출의 예정일")
	case tx.RefundOf != nil && (tx.Type != TypeRefund || *tx.RefundOf == tx.ID):
		return invalid("환불한 거래")
	case tx.TripID == nil && (tx.DayID != nil || tx.CardID != nil):
		return invalid("여행")
	}
	return nil
}

func cleanTags(values []string) ([]string, error) {
	tags := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || slices.Contains(tags, value) {
			continue
		}
		if utf8.RuneCountInString(value) > tagLimit || strings.ContainsRune(value, 0) {
			return nil, invalid("태그")
		}
		tags = append(tags, value)
	}
	if len(tags) > maxTags {
		return nil, invalid("태그")
	}
	return tags, nil
}

func uniqueIDs(values []domain.ID, limit int) ([]domain.ID, error) {
	ids := make([]domain.ID, 0, len(values))
	for _, value := range values {
		if !slices.Contains(ids, value) {
			ids = append(ids, value)
		}
	}
	if len(ids) > limit {
		return nil, invalid("항목 수")
	}
	return ids, nil
}

// refundTarget은 환불한 원래 거래이다. 볼 수 없는 거래와 지출이 아닌 거래는 거절한다.
func (s *Service) refundTarget(ctx context.Context, userSub string, tx Transaction) (*Transaction, error) {
	if tx.RefundOf == nil {
		return nil, nil
	}
	original, err := s.Transactions.Transaction(ctx, userSub, *tx.RefundOf)
	if errors.Is(err, domain.ErrNotFound) || err == nil && original.Type != TypeExpense {
		return nil, invalid("환불한 거래")
	}
	return &original, err
}

// checkRefundAudience는 개인 지출의 환불을 공동으로 저장하지 못하게 한다. 상대가 볼 수 없는 거래에 연결되기 때문이다.
func checkRefundAudience(tx Transaction, original *Transaction) error {
	if original != nil && original.Visibility == VisibilityPrivate && tx.Visibility != VisibilityPrivate {
		return invalid("환불의 공개 범위")
	}
	return nil
}

// setAudience는 공개 범위, 공동과 개인, 받은 사람을 함께 정한다. 비공개 거래는 항상 개인 지출이다.
func (s *Service) setAudience(ctx context.Context, userSub string, tx *Transaction, visibility *Visibility, scope *Scope, beneficiary ports.PatchField[string], fallback Visibility) error {
	if visibility != nil && *visibility != VisibilityShared && *visibility != VisibilityPrivate || !validScope(scope) {
		return invalid("공개 범위")
	}
	if beneficiary.Set {
		tx.BeneficiarySub = beneficiary.Value
		if tx.BeneficiarySub != nil {
			if err := s.member(ctx, userSub, *tx.BeneficiarySub); err != nil {
				return err
			}
		}
	}
	forPartner := tx.BeneficiarySub != nil && *tx.BeneficiarySub != tx.CreatedBy
	before := tx.Visibility
	switch {
	case visibility != nil:
		tx.Visibility = *visibility
	case scope != nil && *scope == ScopeShared, before == "" && forPartner:
		tx.Visibility = VisibilityShared
	default:
		tx.Visibility = fallback
	}
	switch {
	case tx.Visibility == VisibilityPrivate:
		if before != VisibilityPrivate && tx.CreatedBy != userSub {
			return domain.ErrForbidden // visible_to가 만든 사람이라서 바꾼 사람이 거래를 볼 수 없게 된다.
		}
		if forPartner {
			return invalid("받은 사람이 상대인 거래의 공개 범위")
		}
		tx.Scope = ScopePersonal
	case scope != nil:
		tx.Scope = *scope
	case beneficiary.Value != nil:
		tx.Scope = ScopePersonal
	}
	if tx.Scope == ScopeShared {
		tx.BeneficiarySub = nil
	}
	return nil
}

func accountIDs(entries []TransactionEntry) []domain.ID {
	ids := make([]domain.ID, 0, len(entries))
	for _, entry := range entries {
		ids = append(ids, entry.AccountID)
	}
	return ids
}

// loadAccounts는 새 줄에 쓸 계정을 읽는다. 상대의 비공개 계정으로 낸 거래의 금액은 고칠 수 없다.
func (s *Service) loadAccounts(ctx context.Context, userSub string, entries []EntryInput, single *domain.ID, old []TransactionEntry) (map[domain.ID]Account, error) {
	if len(entries) > maxLines {
		return nil, invalid("계정 금액")
	}
	var ids []domain.ID
	for _, entry := range entries {
		ids = append(ids, entry.AccountID)
	}
	if single != nil {
		ids = append(ids, *single)
	}
	if len(ids) == 0 {
		return nil, invalid("계정")
	}
	accounts, err := s.Accounts.AccountsByID(ctx, userSub, ids)
	if err != nil {
		return nil, err
	}
	known := accountIDs(old)
	for _, id := range ids {
		if _, ok := accounts[id]; !ok && slices.Contains(known, id) {
			return nil, domain.ErrForbidden
		} else if !ok {
			return nil, invalid("계정")
		}
	}
	return accounts, nil
}

// direction은 계정 쪽 금액의 부호이다. 이체, 조정, 시작 잔액은 정해진 부호가 없어 0이다.
func direction(kind TransactionType) int64 {
	switch kind {
	case TypeExpense:
		return -1
	case TypeIncome, TypeRefund:
		return 1
	}
	return 0
}

func matchesFlow(kind TransactionType, flow Flow) bool {
	switch kind {
	case TypeAdjustment:
		return true
	case TypeIncome:
		return flow == FlowIncome
	}
	return flow != FlowIncome
}

func absMinor(value int64) (int64, error) {
	if value > maxMinor || value < -maxMinor {
		return 0, invalid("금액")
	}
	return max(value, -value), nil
}

// prices는 거래일의 환율이다.
type prices map[string]DatedRate

func (p prices) toJPY(amount money.Money, feeBps int) (int64, error) {
	if amount.Currency == money.BaseCurrency {
		return amount.Minor, nil
	}
	rate, ok := p[amount.Currency]
	if !ok {
		return 0, ErrRateMissing
	}
	price, err := rate.Price()
	if err != nil {
		return 0, err
	}
	converted, err := amount.ToJPY(price, feeBps)
	return converted.Minor, moneyError(err)
}

// fromJPY는 엔 금액을 다른 통화의 최소 단위로 바꾼다. 외화 계정으로 다른 통화를 냈을 때의 추정 금액이다.
func (p prices) fromJPY(jpy int64, currency string) (int64, error) {
	rate, ok := p[currency]
	if !ok {
		return 0, ErrRateMissing
	}
	exponent, err := money.CurrencyExponent(currency)
	if err != nil {
		return 0, moneyError(err)
	}
	perJPY, ok := new(big.Rat).SetString(rate.PerJPY)
	if !ok || perJPY.Sign() <= 0 {
		return 0, invalid("환율")
	}
	perJPY.Mul(perJPY, new(big.Rat).SetInt(pow10(exponent)))
	return roundMinor(perJPY.Mul(perJPY, new(big.Rat).SetInt64(jpy)))
}

func pow10(exponent int) *big.Int {
	return new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(exponent)), nil)
}

// roundMinor는 0 이상인 값을 한 번만 반올림한다.
func roundMinor(value *big.Rat) (int64, error) {
	value.Add(value, big.NewRat(1, 2))
	rounded := new(big.Int).Div(value.Num(), value.Denom())
	if !rounded.IsInt64() {
		return 0, invalid("금액")
	}
	return rounded.Int64(), nil
}

func (s *Service) loadPrices(ctx context.Context, tx Transaction, accounts map[domain.ID]Account, entries []EntryInput) (prices, error) {
	currencies := []string{tx.Total.Currency}
	for _, account := range accounts {
		currencies = append(currencies, account.Currency)
	}
	for _, entry := range entries {
		if entry.Original != nil {
			currencies = append(currencies, entry.Original.Currency)
		}
	}
	return s.ratesOn(ctx, tx.BookedOn, currencies)
}

func (s *Service) ratesOn(ctx context.Context, on domain.Date, currencies []string) (prices, error) {
	currencies = foreign(currencies)
	if len(currencies) == 0 {
		return nil, nil
	}
	return s.Rates.RatesOn(ctx, on, currencies)
}

func foreign(currencies []string) []string {
	result := slices.DeleteFunc(slices.Clone(currencies), func(currency string) bool { return currency == money.BaseCurrency })
	slices.Sort(result)
	return slices.Compact(result)
}

// accountJPY는 계정 통화의 금액을 엔으로 바꾼다.
func (s *Service) accountJPY(ctx context.Context, account Account, minor int64, on domain.Date) (int64, error) {
	if account.PointRate != nil {
		base, err := money.ConvertPointsToJPY(minor, *account.PointRate)
		return base, moneyError(err)
	}
	rates, err := s.ratesOn(ctx, on, []string{account.Currency})
	if err != nil {
		return 0, err
	}
	return rates.toJPY(money.Money{Minor: minor, Currency: account.Currency}, 0)
}

// moneyPlan은 다시 만들 계정 줄과 분류 줄이다.
type moneyPlan struct {
	keepEntries bool // 계정 줄을 그대로 두고 분류만 바꾼다
	entries     []EntryInput
	single      *domain.ID // entries 대신 이 계정 하나로 전액을 낸다
	accounts    map[domain.ID]Account
	splits      []SplitInput // 이체가 아니고 한 줄이면 AmountMinor를 쓰지 않고 전액을 넣는다
}

// line은 계산하는 동안의 계정 줄이다. fixed는 엔 금액이 이미 정해진 줄이다.
type line struct {
	TransactionEntry
	account Account
	fixed   bool
}

// setMoney는 계정 줄, 분류 줄, 엔 환산액을 만든다. 계정 쪽에서 엔 합계를 정하고 분류 쪽은 그 합계를 나눈다.
func (s *Service) setMoney(ctx context.Context, userSub string, tx *Transaction, plan moneyPlan) error {
	if plan.keepEntries {
		splits, err := s.buildSplits(ctx, userSub, *tx, plan.splits)
		if err != nil {
			return err
		}
		tx.Splits = splits
		return allocateSplits(tx)
	}
	rates, err := s.loadPrices(ctx, *tx, plan.accounts, plan.entries)
	if err != nil {
		return err
	}
	var lines []line
	if plan.single != nil {
		single, err := singleLine(*tx, plan.accounts[*plan.single], rates)
		if err != nil {
			return err
		}
		lines = []line{single}
	}
	for _, input := range plan.entries {
		account := plan.accounts[input.AccountID]
		made, err := entryLine(*tx, input, account, len(plan.entries) == 1, rates)
		if err != nil {
			return err
		}
		lines = append(lines, made)
	}
	// 잔액만 공개한 상대의 계정에는 넣을 수만 있다. 계정 하나로 낸 거래와 여러 줄로 낸 거래를 함께 확인한다.
	for _, made := range lines {
		if made.account.Visibility == VisibilityBalanceOnly && !made.account.ownedBy(userSub) && made.AmountMinor < 0 {
			return invalid("계정")
		}
	}

	if tx.Type == TypeTransfer {
		if tx.Splits, err = s.buildSplits(ctx, userSub, *tx, plan.splits); err != nil {
			return err
		}
		var fees int64
		for i := range tx.Splits {
			if tx.Splits[i].BaseJPY, err = rates.toJPY(tx.Splits[i].Amount, 0); err != nil {
				return err
			}
			fees += tx.Splits[i].BaseJPY
		}
		if tx.BaseJPY, err = balanceTransfer(*tx, lines, fees, rates); err != nil {
			return err
		}
		return setEntries(tx, lines)
	}

	sign := direction(tx.Type)
	if sign != 0 && tx.Total.Currency == money.BaseCurrency {
		err = spread(lines, sign*tx.Total.Minor, rates, false)
	} else {
		for i := range lines {
			if lines[i].fixed {
				continue
			}
			lines[i].BaseJPY, err = rates.toJPY(money.Money{Minor: lines[i].AmountMinor, Currency: lines[i].account.Currency}, 0)
			if errors.Is(err, ErrRateMissing) && tx.Type == TypeOpening {
				err = nil // 시작 잔액은 균형을 검사하지 않으므로 환율이 없어도 저장한다.
			}
			if err != nil {
				return err
			}
		}
	}
	if err != nil {
		return err
	}
	if err := checkTotal(*tx, lines); err != nil {
		return err
	}
	if err := setEntries(tx, lines); err != nil {
		return err
	}
	if tx.Type == TypeOpening {
		if len(plan.splits) > 0 {
			return invalid("분류")
		}
		tx.Splits = nil
		tx.BaseJPY, err = absMinor(entriesJPY(tx.Entries))
		return err
	}
	if tx.Splits, err = s.buildSplits(ctx, userSub, *tx, plan.splits); err != nil {
		return err
	}
	return allocateSplits(tx)
}

// singleLine은 한 계정으로 전액을 낸 줄이다. 통화가 다르면 해외 수수료를 더한 추정 금액이다.
func singleLine(tx Transaction, account Account, rates prices) (line, error) {
	sign := direction(tx.Type)
	made := line{TransactionEntry: TransactionEntry{AccountID: account.ID, AmountMinor: sign * tx.Total.Minor, AmountState: AmountFinal}, account: account}
	if sign == 0 {
		return made, invalid("계정 금액")
	}
	if account.PointRate == nil && account.Currency == tx.Total.Currency {
		made.fixed = account.Currency == money.BaseCurrency
		if made.fixed {
			made.BaseJPY = made.AmountMinor
		}
		return made, describe(&made.TransactionEntry, account.Currency, rates)
	}
	base, err := rates.toJPY(tx.Total, account.FXFeeBps)
	if err != nil {
		return made, err
	}
	amount := base
	if account.PointRate != nil {
		point, ok := new(big.Rat).SetString(*account.PointRate)
		if !ok || point.Sign() <= 0 {
			return made, invalid("포인트 비율")
		}
		amount, err = roundMinor(point.Quo(new(big.Rat).SetInt64(base), point))
	} else if account.Currency != money.BaseCurrency {
		amount, err = rates.fromJPY(base, account.Currency)
	}
	if err != nil {
		return made, err
	}
	made.AmountMinor, made.BaseJPY, made.fixed = sign*amount, sign*base, true
	if tx.Total.Currency == account.Currency {
		return made, nil
	}
	made.Original = &money.Money{Minor: sign * tx.Total.Minor, Currency: tx.Total.Currency}
	made.AmountState = AmountEstimated
	shown := tx.Total.Currency
	if shown == money.BaseCurrency {
		shown = account.Currency
	}
	return made, describe(&made.TransactionEntry, shown, rates)
}

func entryLine(tx Transaction, in EntryInput, account Account, only bool, rates prices) (line, error) {
	made := line{TransactionEntry: TransactionEntry{AccountID: in.AccountID, AmountMinor: in.AmountMinor, AmountState: AmountFinal}, account: account}
	if _, err := absMinor(in.AmountMinor); err != nil {
		return made, err
	}
	sign := direction(tx.Type)
	if in.AmountMinor*sign < 0 {
		return made, invalid("계정 금액의 부호")
	}
	switch {
	case account.PointRate != nil:
		base, err := money.ConvertPointsToJPY(in.AmountMinor, *account.PointRate)
		if err != nil {
			return made, moneyError(err)
		}
		made.BaseJPY, made.fixed = base, true
	case account.Currency == money.BaseCurrency:
		made.BaseJPY, made.fixed = in.AmountMinor, true
	}
	if in.Original != nil {
		if _, err := absMinor(in.Original.Minor); err != nil {
			return made, err
		}
		if _, err := money.CurrencyExponent(in.Original.Currency); err != nil {
			return made, moneyError(err)
		}
		if in.Original.Minor < 0 && in.AmountMinor > 0 || in.Original.Minor > 0 && in.AmountMinor < 0 {
			return made, invalid("현지 금액의 부호")
		}
		if in.Original.Currency != account.Currency {
			original := *in.Original
			made.Original = &original
		} else if in.Original.Minor != in.AmountMinor {
			return made, invalid("현지 금액")
		}
	} else if only && sign != 0 && account.PointRate == nil && account.Currency != tx.Total.Currency {
		made.Original = &money.Money{Minor: sign * tx.Total.Minor, Currency: tx.Total.Currency}
	}
	shown := account.Currency
	if made.Original != nil && made.Original.Currency != money.BaseCurrency {
		shown = made.Original.Currency
	}
	return made, describe(&made.TransactionEntry, shown, rates)
}

// describe는 화면에 보여 줄 환율과 고시일을 넣는다. 환율이 없으면 비워 둔다.
func describe(entry *TransactionEntry, currency string, rates prices) error {
	rate, ok := rates[currency]
	if currency == money.BaseCurrency || !ok {
		return nil
	}
	price, err := rate.Price()
	if err != nil {
		return err
	}
	entry.FXRate, entry.FXDate, entry.FXSource = &price, &rate.Date, &rate.Source
	return nil
}

// spread는 줄의 엔 합계를 target에 맞춘다. 엔 금액이 정해지지 않은 줄이 나머지를 금액의 비율로 나눠 가진다.
// exchanged가 참이면 실제로 바꾼 비율을 그 줄의 환율로 남긴다.
func spread(lines []line, target int64, rates prices, exchanged bool) error {
	rest := target
	var free []*line
	for i := range lines {
		if lines[i].fixed {
			rest -= lines[i].BaseJPY
		} else {
			free = append(free, &lines[i])
		}
	}
	if len(free) == 0 {
		if rest != 0 {
			return moneyError(money.ErrUnbalanced)
		}
		return nil
	}
	weights := make([]int64, len(free))
	for i, item := range free {
		weights[i] = item.AmountMinor
		if item.account.Currency != free[0].account.Currency {
			for j, other := range free {
				value, err := rates.toJPY(money.Money{Minor: other.AmountMinor, Currency: other.account.Currency}, 0)
				if err != nil {
					return err
				}
				weights[j] = value
			}
			break
		}
	}
	for _, weight := range weights {
		if weight < 0 && rest > 0 || weight > 0 && rest < 0 {
			return moneyError(money.ErrUnbalanced)
		}
	}
	parts, err := money.Allocate(rest, weights)
	if err != nil {
		return moneyError(err)
	}
	for i, item := range free {
		item.BaseJPY = parts[i]
		if exchanged && item.AmountMinor != 0 && item.BaseJPY != 0 {
			exponent, err := money.CurrencyExponent(item.account.Currency)
			if err != nil {
				return moneyError(err)
			}
			price := new(big.Rat).SetFrac(new(big.Int).Mul(big.NewInt(item.BaseJPY), pow10(exponent)), big.NewInt(item.AmountMinor)).FloatString(10)
			source := exchangeSource
			item.FXRate, item.FXDate, item.FXSource = &price, nil, &source
		}
	}
	return nil
}

// balanceTransfer는 이체의 엔 금액을 맞추고 거래 금액에 해당하는 엔 금액을 반환한다.
// 한쪽이 엔이면 그 금액을 기준으로 하고, 양쪽이 모두 외화이면 나간 쪽을 고시 환율로 바꾼다.
func balanceTransfer(tx Transaction, lines []line, fees int64, rates prices) (int64, error) {
	var out, in []line
	for _, item := range lines {
		switch {
		case item.AmountMinor < 0:
			out = append(out, item)
		case item.AmountMinor > 0:
			in = append(in, item)
		}
	}
	if len(out) == 0 || len(in) == 0 || len(out)+len(in) != len(lines) || fees < 0 {
		return 0, invalid("이체 금액")
	}
	fixed := func(side []line) bool { return !slices.ContainsFunc(side, func(item line) bool { return !item.fixed }) }
	exact := true
	if !fixed(out) && !fixed(in) {
		exact = false
		for i := range out {
			if out[i].fixed {
				continue
			}
			base, err := rates.toJPY(money.Money{Minor: out[i].AmountMinor, Currency: out[i].account.Currency}, 0)
			if err != nil {
				return 0, err
			}
			out[i].BaseJPY, out[i].fixed = base, true
		}
	}
	var err error
	if fixed(out) {
		err = spread(in, -linesJPY(out)-fees, rates, exact || in[0].account.Currency != out[0].account.Currency)
	} else {
		err = spread(out, -linesJPY(in)-fees, rates, true)
	}
	if err != nil {
		return 0, err
	}

	// 나눠 계산한 줄을 원래 순서로 되돌린다.
	var i, j int
	for at := range lines {
		if lines[at].AmountMinor < 0 {
			lines[at] = out[i]
			i++
		} else {
			lines[at] = in[j]
			j++
		}
	}
	for _, side := range [][]line{in, out} {
		var sum int64
		same := true
		for _, item := range side {
			same = same && item.account.PointRate == nil && item.account.Currency == tx.Total.Currency
			sum += item.AmountMinor
		}
		if same && max(sum, -sum) == tx.Total.Minor {
			base := linesJPY(side)
			return max(base, -base), nil
		}
	}
	return 0, invalid("이체 금액의 합")
}

func linesJPY(lines []line) int64 {
	var sum int64
	for _, item := range lines {
		sum += item.BaseJPY
	}
	return sum
}

func entriesJPY(entries []TransactionEntry) int64 {
	var sum int64
	for _, entry := range entries {
		sum += entry.BaseJPY
	}
	return sum
}

func splitsJPY(splits []TransactionSplit) int64 {
	var sum int64
	for _, split := range splits {
		sum += split.BaseJPY
	}
	return sum
}

// checkTotal은 거래 통화로 적힌 계정 금액의 합이 거래 금액과 같은지 확인한다.
// 현지 금액을 모르는 줄이 있으면 비교할 수 없으므로 엔 합계의 균형만 남는다.
func checkTotal(tx Transaction, lines []line) error {
	var sum int64
	for _, item := range lines {
		switch {
		case item.Original != nil && item.Original.Currency == tx.Total.Currency:
			sum += item.Original.Minor
		case item.account.PointRate != nil && tx.Total.Currency == money.BaseCurrency:
			sum += item.BaseJPY
		case item.account.PointRate == nil && item.account.Currency == tx.Total.Currency:
			sum += item.AmountMinor
		case direction(tx.Type) == 0:
			return invalid("계정 통화")
		default:
			return nil
		}
	}
	if sign := direction(tx.Type); sign != 0 {
		sum *= sign
	} else {
		sum = max(sum, -sum)
	}
	if sum != tx.Total.Minor {
		return invalid("계정 금액의 합")
	}
	return nil
}

// setEntries는 줄을 거래에 넣는다. 카드 대금과의 연결이 유지되도록 같은 계정의 줄은 식별자를 다시 쓴다.
func setEntries(tx *Transaction, lines []line) error {
	old := slices.Clone(tx.Entries)
	tx.Entries = make([]TransactionEntry, 0, len(lines))
	for _, item := range lines {
		at := slices.IndexFunc(old, func(entry TransactionEntry) bool { return entry.AccountID == item.AccountID })
		if at >= 0 {
			item.ID = old[at].ID
			old = slices.Delete(old, at, at+1)
		} else {
			id, err := newID()
			if err != nil {
				return err
			}
			item.ID = id
		}
		tx.Entries = append(tx.Entries, item.TransactionEntry)
	}
	return nil
}

// buildSplits는 분류와 금액을 확인한 분류 줄이다. 엔 금액은 아직 넣지 않는다.
func (s *Service) buildSplits(ctx context.Context, userSub string, tx Transaction, inputs []SplitInput) ([]TransactionSplit, error) {
	if len(inputs) > maxLines {
		return nil, invalid("분류 금액")
	}
	if len(inputs) == 0 {
		if tx.Type != TypeTransfer {
			return nil, invalid("분류 금액")
		}
		return nil, nil
	}
	var expected int64
	switch sign := direction(tx.Type); {
	case sign != 0:
		expected = -sign * tx.Total.Minor
	case tx.Type == TypeAdjustment:
		expected = tx.Total.Minor
		if entriesJPY(tx.Entries) > 0 || len(tx.Entries) > 0 && tx.Entries[0].AmountMinor > 0 {
			expected = -expected
		}
	}
	ids := make([]domain.ID, len(inputs))
	for i, input := range inputs {
		ids[i] = input.CategoryID
	}
	categories, err := s.Categories.CategoriesByID(ctx, userSub, ids)
	if err != nil {
		return nil, err
	}
	splits := make([]TransactionSplit, len(inputs))
	var sum int64
	for i, input := range inputs {
		category, ok := categories[input.CategoryID]
		if !ok || !matchesFlow(tx.Type, category.Flow) {
			return nil, invalid("분류")
		}
		amount := input.AmountMinor
		if len(inputs) == 1 && amount == 0 && tx.Type != TypeTransfer {
			amount = expected
		}
		if _, err := absMinor(amount); err != nil {
			return nil, err
		}
		memo, err := optionalText(input.Memo, "분류 메모", memoLimit)
		if err != nil {
			return nil, err
		}
		split := TransactionSplit{CategoryID: input.CategoryID, Amount: money.Money{Minor: amount, Currency: tx.Total.Currency},
			ReceiptItemID: input.ReceiptItemID, Memo: memo}
		if i < len(tx.Splits) {
			split.ID = tx.Splits[i].ID
		} else if split.ID, err = newID(); err != nil {
			return nil, err
		}
		splits[i] = split
		sum += amount
	}
	if tx.Type != TypeTransfer && sum != expected {
		return nil, invalid("분류 금액의 합")
	}
	return splits, nil
}

// allocateSplits는 계정 쪽 엔 합계를 분류 금액의 비율로 나눈다. 결과의 합은 항상 계정 쪽 합과 상쇄된다.
func allocateSplits(tx *Transaction) error {
	total := -entriesJPY(tx.Entries)
	weights := make([]int64, len(tx.Splits))
	for i, split := range tx.Splits {
		weights[i] = split.Amount.Minor
	}
	parts, err := money.Allocate(total, weights)
	if err != nil {
		return moneyError(err)
	}
	for i := range tx.Splits {
		tx.Splits[i].BaseJPY = parts[i]
	}
	tx.BaseJPY = max(total, -total)
	return nil
}

// setShares는 거래의 분담을 정한다. 비율을 보내지 않으면 저장된 비율을, 그것도 없으면 가구 설정을 쓴다.
// 이미 정산한 거래를 개인으로 바꾸면 낸 사람이 전액을 부담하는 분담을 남겨, 정산한 금액을 다음 정산에서 돌려받게 한다.
func (s *Service) setShares(ctx context.Context, userSub string, tx *Transaction, inputs []ShareInput, accounts map[domain.ID]Account) error {
	settled := slices.ContainsFunc(tx.Shares, func(share TransactionShare) bool { return share.SettledJPY != 0 || share.SettlementID != nil })
	if tx.Type == TypeOpening || tx.Scope != ScopeShared && !settled {
		tx.Shares = nil
		return nil
	}
	bps := make(map[string]int)
	switch {
	case tx.Scope == ScopeShared && len(inputs) > 0:
		members, err := s.Settings.Members(ctx, userSub)
		if err != nil {
			return err
		}
		for _, member := range members {
			bps[member] = 0
		}
		seen := make(map[string]bool)
		for _, input := range inputs {
			if _, ok := bps[input.UserSub]; !ok || seen[input.UserSub] {
				return invalid("분담할 사람")
			}
			seen[input.UserSub], bps[input.UserSub] = true, input.ShareBps
		}
	case len(tx.Shares) > 0:
		for _, share := range tx.Shares {
			bps[share.UserSub] = share.ShareBps
		}
	default:
		settings, err := s.Settings.Settings(ctx, userSub)
		if err != nil {
			return err
		}
		bps = settings.ShareBps
	}
	payer := payerOf(*tx, accounts, bps, userSub)
	if tx.Scope != ScopeShared {
		for member := range bps {
			bps[member] = 0
		}
		bps[payer] = fullBps
	}
	owed, err := money.ComputeShares(splitsJPY(tx.Splits), bps, payer)
	if err != nil {
		return moneyError(err)
	}
	old := tx.Shares
	tx.Shares = make([]TransactionShare, 0, len(bps))
	for member, share := range bps {
		value := TransactionShare{UserSub: member, ShareBps: share, OwedJPY: owed[member]}
		if at := slices.IndexFunc(old, func(share TransactionShare) bool { return share.UserSub == member }); at >= 0 {
			value.SettledJPY, value.SettlementID = old[at].SettledJPY, old[at].SettlementID
		}
		tx.Shares = append(tx.Shares, value)
	}
	slices.SortFunc(tx.Shares, func(a, b TransactionShare) int { return strings.Compare(a.UserSub, b.UserSub) })
	return nil
}

// payerOf는 가장 많이 낸 계정의 주인이다. 공동 계정이면 거래를 만든 사람이 나누고 남은 1엔을 부담한다.
// 보이지 않는 계정은 상대의 비공개 계정이다.
func payerOf(tx Transaction, accounts map[domain.ID]Account, bps map[string]int, userSub string) string {
	payer := tx.CreatedBy
	if len(tx.Entries) > 0 {
		main := slices.MaxFunc(tx.Entries, func(a, b TransactionEntry) int {
			return big.NewInt(a.BaseJPY).CmpAbs(big.NewInt(b.BaseJPY))
		})
		if account, ok := accounts[main.AccountID]; !ok {
			for member := range bps {
				if member != userSub {
					payer = member
				}
			}
		} else if account.OwnerSub != nil {
			payer = *account.OwnerSub
		}
	}
	return payer
}

// checkTransaction은 저장하기 직전의 마지막 검사이다. DB의 같은 검사는 커밋할 때 실행되어 500이 되므로 여기에서 400으로 답한다.
func checkTransaction(tx Transaction) error {
	if len(tx.Entries) == 0 || len(tx.Splits) == 0 && tx.Type != TypeTransfer && tx.Type != TypeOpening {
		return invalid("거래의 금액")
	}
	if tx.Total.Minor < 0 || tx.BaseJPY < 0 {
		return invalid("금액")
	}
	if tx.Type == TypeOpening {
		return nil
	}
	entries, splits := make([]int64, len(tx.Entries)), make([]int64, len(tx.Splits))
	for i, entry := range tx.Entries {
		entries[i] = entry.BaseJPY
	}
	for i, split := range tx.Splits {
		splits[i] = split.BaseJPY
	}
	if err := money.CheckBalance(entries, splits); err != nil {
		return moneyError(err)
	}
	if len(tx.Shares) == 0 {
		if tx.Scope == ScopeShared {
			return invalid("분담")
		}
		return nil
	}
	bps, owed := 0, int64(0)
	for _, share := range tx.Shares {
		bps += share.ShareBps
		owed += share.OwedJPY
	}
	if bps != fullBps || owed != splitsJPY(tx.Splits) {
		return invalid("분담")
	}
	return nil
}

// PrepareCreate는 새 거래의 환율을 미리 받는다. 외부 서비스를 부르므로 트랜잭션을 열기 전에 실행한다.
func (s *Service) PrepareCreate(ctx context.Context, userSub string, in TransactionInput) error {
	tx := Transaction{Total: in.Total}
	if err := setTime(&tx, in.OccurredAt, in.OccurredTZ); err != nil {
		return err
	}
	return s.prepare(ctx, userSub, tx, in.Entries, in.AccountID)
}

// PreparePatch는 금액이나 날짜를 고칠 거래의 환율을 미리 받는다. 트랜잭션을 열기 전에 실행한다.
func (s *Service) PreparePatch(ctx context.Context, userSub string, id domain.ID, in TransactionPatch) error {
	if in.Total == nil && in.Entries == nil && in.AccountID == nil && in.OccurredAt == nil && in.OccurredTZ == nil {
		return nil
	}
	tx, err := s.Transactions.Transaction(ctx, userSub, id)
	if errors.Is(err, domain.ErrNotFound) {
		return nil // 다시 보낸 요청은 거래가 지워졌어도 저장된 응답을 받아야 한다.
	}
	if err != nil {
		return err
	}
	setValue(&tx.Total, in.Total)
	if err := setTime(&tx, valueOr(in.OccurredAt, tx.OccurredAt), valueOr(in.OccurredTZ, tx.OccurredTZ)); err != nil {
		return err
	}
	var entries []EntryInput
	if in.Entries != nil {
		entries = *in.Entries
	}
	for _, entry := range tx.Entries {
		entries = append(entries, EntryInput{AccountID: entry.AccountID})
	}
	return s.prepare(ctx, userSub, tx, entries, in.AccountID)
}

func (s *Service) prepare(ctx context.Context, userSub string, tx Transaction, entries []EntryInput, single *domain.ID) error {
	currencies := []string{tx.Total.Currency}
	ids := make([]domain.ID, 0, len(entries)+1)
	for _, entry := range entries {
		ids = append(ids, entry.AccountID)
	}
	if single != nil {
		ids = append(ids, *single)
	}
	if len(ids) > 0 {
		accounts, err := s.Accounts.AccountsByID(ctx, userSub, ids)
		if err != nil {
			return err
		}
		for _, account := range accounts {
			currencies = append(currencies, account.Currency)
		}
	}
	return s.PrepareRates(ctx, tx.BookedOn, currencies...)
}

// notQuoted는 환율 출처가 고시하지 않는 통화이다. 엔 금액을 직접 입력한다.
var notQuoted = []string{"TWD", "VND"}

// PrepareRates는 on 이전 7일 안의 환율이 없는 통화가 있으면 외부에서 받아 저장한다.
// 받지 못하면 저장된 직전 값을 쓰면 되므로 거래 저장을 막지 않는다. 트랜잭션을 열기 전에 실행한다.
func (s *Service) PrepareRates(ctx context.Context, on domain.Date, currencies ...string) error {
	currencies = slices.DeleteFunc(foreign(currencies), func(currency string) bool { return slices.Contains(notQuoted, currency) })
	day, err := time.Parse(time.DateOnly, string(on))
	if err != nil {
		return invalid("날짜")
	}
	if s.Provider == nil || len(currencies) == 0 {
		return nil
	}
	if today, err := time.Parse(time.DateOnly, string(s.today())); err == nil && day.After(today) {
		day = today
	}
	rates, err := s.Rates.RatesOn(ctx, on, currencies)
	if err != nil {
		return err
	}
	fresh := func(currency string) bool {
		rate, ok := rates[currency]
		if !ok {
			return false
		}
		quoted, err := time.Parse(time.DateOnly, string(rate.Date))
		return err == nil && day.Sub(quoted) <= rateMaxAge
	}
	if !slices.ContainsFunc(currencies, func(currency string) bool { return !fresh(currency) }) {
		return nil
	}
	fetch, cancel := context.WithTimeout(ctx, rateTimeout)
	defer cancel()
	received, err := s.Provider.Rates(fetch, day)
	if err != nil {
		return ctx.Err() // 공급자의 장애는 넘기고 요청이 취소된 경우만 알린다.
	}
	return s.Rates.SaveRates(ctx, received)
}
