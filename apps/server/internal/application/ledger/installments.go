package ledger

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const codeFee = "fee"

// InstallmentRepo의 할부는 거래에 딸린 자료이다. 거래를 잠근 뒤에만 쓰므로 공개 범위를 다시 확인하지 않는다.
type InstallmentRepo interface {
	// InstallmentPlan은 할부가 없으면 nil이다.
	InstallmentPlan(ctx context.Context, purchaseID domain.ID) (*InstallmentPlan, error)
	SaveInstallmentPlan(ctx context.Context, plan InstallmentPlan) error
	DeleteInstallmentPlan(ctx context.Context, planID domain.ID) error
	// DropInstallmentFees는 사람이 지운 수수료 거래의 회차에서 수수료를 없앤다. 휴지통을 비운 뒤에 다시 만들지 않게 한다.
	DropInstallmentFees(ctx context.Context) error
	// DueInstallmentFees는 출금일이 되었지만 수수료 거래를 만들지 않은 회차이다.
	DueInstallmentFees(ctx context.Context, today domain.Date) ([]InstallmentFee, error)
	// RecordInstallmentFee는 만든 수수료 거래를 회차와 그 회차의 카드 대금에 연결한다.
	RecordInstallmentFee(ctx context.Context, planID domain.ID, seq int, transactionID domain.ID) error
}

type InstallmentPlan struct {
	ID         domain.ID
	PurchaseID domain.ID
	AccountID  domain.ID
	TotalMinor int64
	FeeMinor   int64
	Count      int
	FirstDue   domain.Date
	Charges    []InstallmentCharge // Seq 순서
}

type InstallmentCharge struct {
	Seq              int
	DueOn            domain.Date
	PrincipalMinor   int64
	FeeMinor         int64
	Paid             bool // 연결된 카드 대금을 지불했다
	FeeTransactionID *domain.ID
}

// InstallmentFee의 UserSub는 구매한 거래를 만든 사람이다.
type InstallmentFee struct {
	PurchaseID domain.ID
	Seq        int
	UserSub    string
}

func (p *Plans) SaveInstallment(ctx context.Context, userSub string, saved Transaction, in *Installment) (*Installment, error) {
	plan, err := p.Repo.InstallmentPlan(ctx, saved.ID)
	if err != nil {
		return nil, err
	}
	if in == nil {
		if plan != nil {
			account, err := p.Ledger.account(ctx, userSub, plan.AccountID)
			if errors.Is(err, domain.ErrNotFound) || err == nil && !account.ownedBy(userSub) {
				return nil, domain.ErrForbidden // 상대의 비공개나 잔액 공개 카드로 낸 할부이다.
			} else if err != nil {
				return nil, err
			}
		}
		return nil, p.instRemove(ctx, userSub, plan)
	}
	if saved.Type != TypeExpense || len(saved.Entries) != 1 || saved.Entries[0].AmountMinor >= 0 || !in.FirstDue.Valid() || in.FirstDue < saved.BookedOn ||
		in.FeeMinor > maxMinor {
		return nil, invalid("할부")
	}
	entry := saved.Entries[0]
	accounts, err := p.Ledger.Accounts.AccountsByID(ctx, userSub, []domain.ID{entry.AccountID})
	if err != nil {
		return nil, err
	}
	account, ok := accounts[entry.AccountID]
	owned := ok && account.ownedBy(userSub)
	// 상대의 비공개나 잔액 공개 카드로 낸 공동 거래는 날짜만 고칠 수 있다.
	if ok && account.Kind != AccountCreditCard || !owned && (plan == nil || plan.AccountID != entry.AccountID) {
		return nil, invalid("할부를 낸 카드")
	}
	if !owned && *in != (Installment{Count: plan.Count, FeeMinor: plan.FeeMinor, FirstDue: plan.FirstDue}) {
		return nil, domain.ErrForbidden
	}
	if plan == nil {
		id, err := newID()
		if err != nil {
			return nil, err
		}
		plan = &InstallmentPlan{ID: id, PurchaseID: saved.ID}
	}
	var paid []money.InstallmentCharge
	for i, charge := range plan.Charges {
		if charge.Paid || charge.FeeTransactionID != nil {
			paid = paid[:0]
			for _, done := range plan.Charges[:i+1] { // 앞 회차는 모두 낸 것으로 본다.
				paid = append(paid, money.InstallmentCharge{DueOn: dateTime(done.DueOn), Principal: done.PrincipalMinor, Fee: done.FeeMinor})
			}
		}
	}
	charges, err := money.SplitInstallment(money.InstallmentTerms{Total: -entry.AmountMinor, Fee: in.FeeMinor, Count: in.Count,
		FirstDue: dateTime(in.FirstDue), PaymentDay: account.PaymentDay}, paid)
	if err != nil {
		return nil, moneyError(err)
	}
	plan.AccountID, plan.TotalMinor, plan.FeeMinor, plan.Count, plan.FirstDue = entry.AccountID, -entry.AmountMinor, in.FeeMinor, in.Count, in.FirstDue
	plan.Charges = make([]InstallmentCharge, len(charges))
	for i, charge := range charges {
		plan.Charges[i] = InstallmentCharge{Seq: i + 1, DueOn: dateOf(charge.DueOn), PrincipalMinor: charge.Principal, FeeMinor: charge.Fee}
	}
	if err := p.Repo.SaveInstallmentPlan(ctx, *plan); err != nil {
		return nil, err
	}
	result := *in
	return &result, nil
}

// instRemove는 할부와 이미 만든 수수료 거래를 함께 없앤다.
func (p *Plans) instRemove(ctx context.Context, userSub string, plan *InstallmentPlan) error {
	if plan == nil {
		return nil
	}
	for _, charge := range plan.Charges {
		if charge.FeeTransactionID == nil {
			continue
		}
		if err := p.Ledger.Delete(ctx, userSub, *charge.FeeTransactionID); err != nil && !errors.Is(err, domain.ErrNotFound) {
			return err
		}
	}
	return p.Repo.DeleteInstallmentPlan(ctx, plan.ID)
}

// postInstallmentFees는 출금일이 된 회차의 수수료를 거래로 만든다. 회차마다 한 건이다.
func (p *Plans) postInstallmentFees(ctx context.Context) error {
	if err := p.Repo.DropInstallmentFees(ctx); err != nil {
		return err
	}
	fees, err := p.Repo.DueInstallmentFees(ctx, p.today())
	if err != nil || len(fees) == 0 {
		return err
	}
	var failed []error
	for _, fee := range fees {
		failed = append(failed, p.planSkip(ctx, StatementsJob, fee.PurchaseID, p.instPostFee(ctx, fee)))
	}
	return errors.Join(failed...)
}

func (p *Plans) instPostFee(ctx context.Context, fee InstallmentFee) error {
	input, plan, err := p.instFee(ctx, fee)
	if err != nil || plan == nil {
		return err
	}
	if err := p.Ledger.PrepareCreate(ctx, fee.UserSub, input); err != nil {
		return err
	}
	return p.Ledger.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if _, err := p.Ledger.lockTransaction(ctx, fee.UserSub, fee.PurchaseID); err != nil {
			return err
		}
		input, plan, err := p.instFee(ctx, fee) // 잠근 뒤의 값으로 다시 만든다.
		if err != nil || plan == nil {
			return err
		}
		if _, err := p.Ledger.Create(ctx, fee.UserSub, input); err != nil {
			return err
		}
		return p.Repo.RecordInstallmentFee(ctx, plan.ID, fee.Seq, input.ID)
	})
}

// instFee는 수수료 거래이다. 공개 범위와 분담은 구매한 거래를 따른다. 이미 만들었거나 없어진 회차이면 할부가 nil이다.
func (p *Plans) instFee(ctx context.Context, fee InstallmentFee) (TransactionInput, *InstallmentPlan, error) {
	fail := func(err error) (TransactionInput, *InstallmentPlan, error) { return TransactionInput{}, nil, err }
	purchase, err := p.Ledger.Transactions.Transaction(ctx, fee.UserSub, fee.PurchaseID)
	if err != nil {
		return fail(err)
	}
	plan, err := p.Repo.InstallmentPlan(ctx, fee.PurchaseID)
	if err != nil || plan == nil || purchase.Status != StatusPosted {
		return fail(err)
	}
	at := slices.IndexFunc(plan.Charges, func(charge InstallmentCharge) bool { return charge.Seq == fee.Seq })
	if at < 0 || plan.Charges[at].FeeMinor == 0 || plan.Charges[at].FeeTransactionID != nil {
		return fail(nil)
	}
	charge := plan.Charges[at]
	account, err := p.Ledger.account(ctx, fee.UserSub, plan.AccountID)
	if err != nil {
		return fail(err)
	}
	categories, err := p.Ledger.Categories.CategoriesByCode(ctx, fee.UserSub, []string{codeFee})
	if err != nil {
		return fail(err)
	}
	category, ok := categories[codeFee]
	if !ok {
		return fail(errors.New("수수료 분류가 없습니다"))
	}
	when, err := planOccurrenceTime(RecurringRule{Timezone: homeZone}, charge.DueOn)
	if err != nil {
		return fail(err)
	}
	id, err := newID()
	if err != nil {
		return fail(err)
	}
	review, note := ReviewAuto, fmt.Sprintf("할부 수수료 %d/%d회", charge.Seq, plan.Count)
	input := TransactionInput{ID: id, Type: TypeExpense, ReviewState: &review, OccurredAt: when, OccurredTZ: homeZone,
		Total: money.Money{Minor: charge.FeeMinor, Currency: account.Currency}, AccountID: &plan.AccountID, CategoryID: &category.ID,
		MerchantID: purchase.MerchantID, Scope: &purchase.Scope, Visibility: &purchase.Visibility, BeneficiarySub: purchase.BeneficiarySub, Note: &note}
	if purchase.MerchantID == nil {
		input.MerchantName = purchase.MerchantName
	}
	if purchase.Scope == ScopeShared {
		for _, share := range purchase.Shares {
			input.Shares = append(input.Shares, ShareInput{UserSub: share.UserSub, ShareBps: share.ShareBps})
		}
	}
	return input, plan, nil
}

// InstallmentAudienceChanged는 구매한 거래의 공개 범위를 수수료 거래에도 적용한다. 구매를 비공개로 바꿔도 수수료의 가게와 금액이
// 상대에게 남지 않게 한다. Service.AudienceChanged에서 부른다.
func (p *Plans) InstallmentAudienceChanged(ctx context.Context, userSub string, saved Transaction) error {
	plan, err := p.Repo.InstallmentPlan(ctx, saved.ID)
	if err != nil || plan == nil {
		return err
	}
	for _, charge := range plan.Charges {
		if charge.FeeTransactionID == nil {
			continue
		}
		fee, err := p.Ledger.lockTransaction(ctx, userSub, *charge.FeeTransactionID)
		if errors.Is(err, domain.ErrNotFound) {
			continue // 사람이 지운 수수료이다.
		}
		if err != nil {
			return err
		}
		patch := TransactionPatch{Version: fee.Version, Visibility: &saved.Visibility, Scope: &saved.Scope,
			BeneficiarySub: ports.PatchField[string]{Set: true, Value: saved.BeneficiarySub}}
		if _, err := p.Ledger.Patch(ctx, userSub, fee.ID, patch); err != nil {
			return err
		}
	}
	return nil
}
