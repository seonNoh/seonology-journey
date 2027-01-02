package ledger

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const (
	accountNameLimit = 60
	maxFeeBps        = 10000
	maxMonthOffset   = 3
	defaultSortOrder = 1000
	defaultOffset    = 1
)

var (
	accountKinds = []AccountKind{AccountCash, AccountBank, AccountCreditCard, AccountDebitCard, AccountTransitCard,
		AccountEMoney, AccountPoints, AccountInvestment, AccountLoan, AccountReceivable}
	maskPattern      = regexp.MustCompile(`^[0-9]{2,4}$`)
	pointRatePattern = regexp.MustCompile(`^[0-9]{1,6}(\.[0-9]{1,6})?$`)
)

func (s *Service) ListAccounts(ctx context.Context, userSub string, query AccountQuery) (ports.Page[Account], error) {
	return s.Accounts.Accounts(ctx, userSub, query)
}

// ownedBy는 계정의 모든 칸을 보고 고칠 수 있는 사람인지 확인한다. 공동 계정과 공개 계정은 두 사람 모두이다.
func (a Account) ownedBy(userSub string) bool {
	return a.Visibility == VisibilityShared || a.OwnerSub != nil && *a.OwnerSub == userSub
}

func (s *Service) CreateAccount(ctx context.Context, userSub string, in AccountInput) (Account, error) {
	if !in.ID.Valid() {
		return Account{}, invalid("계정 식별자")
	}
	account := Account{ID: in.ID, Name: in.Name, Kind: in.Kind, Currency: in.Currency, OwnerSub: in.OwnerSub,
		Visibility: valueOr(in.Visibility, VisibilityShared), InNetWorth: valueOr(in.InNetWorth, true),
		Issuer: in.Issuer, Mask: in.Mask, ClosingDay: in.ClosingDay, PaymentDay: in.PaymentDay,
		PaymentMonthOffset: valueOr(in.PaymentMonthOffset, defaultOffset), SettleAccountID: in.SettleAccountID,
		FXFeeBps: valueOr(in.FXFeeBps, 0), PointRate: in.PointRate, SortOrder: defaultSortOrder}
	if account.OwnerSub == nil && account.Visibility != VisibilityShared {
		account.OwnerSub = &userSub
	}
	var saved Account
	err := s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := s.checkAccount(ctx, userSub, &account); err != nil {
			return err
		}
		var err error
		if saved, err = s.Accounts.SaveAccount(ctx, userSub, account, 0); err != nil {
			return err
		}
		if in.OpeningMinor == nil || *in.OpeningMinor == 0 {
			return nil
		}
		on := valueOr(in.OpeningOn, s.today())
		if err := s.bookBalance(ctx, userSub, saved, TypeOpening, *in.OpeningMinor, on); err != nil {
			return err
		}
		saved, err = s.account(ctx, userSub, saved.ID)
		return err
	})
	return saved, err
}

func (s *Service) PatchAccount(ctx context.Context, userSub string, id domain.ID, in AccountPatch) (Account, error) {
	var saved Account
	err := s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		account, err := s.account(ctx, userSub, id)
		if err != nil {
			return err
		}
		if !account.ownedBy(userSub) {
			return domain.ErrForbidden
		}
		if err := kit.CheckVersion(account.Version, in.Version); err != nil {
			return err
		}
		before := account.Visibility
		setValue(&account.Name, in.Name)
		setValue(&account.Visibility, in.Visibility)
		setValue(&account.InNetWorth, in.InNetWorth)
		setPatch(&account.Issuer, in.Issuer)
		setPatch(&account.Mask, in.Mask)
		setPatch(&account.ClosingDay, in.ClosingDay)
		setPatch(&account.PaymentDay, in.PaymentDay)
		setValue(&account.PaymentMonthOffset, in.PaymentMonthOffset)
		setPatch(&account.SettleAccountID, in.SettleAccountID)
		setValue(&account.FXFeeBps, in.FXFeeBps)
		setPatch(&account.PointRate, in.PointRate)
		setValue(&account.SortOrder, in.SortOrder)
		setPatch(&account.ClosedAt, in.ClosedAt)
		if account.Visibility != before && account.OwnerSub != nil && *account.OwnerSub != userSub {
			return domain.ErrForbidden
		}
		if err := s.checkAccount(ctx, userSub, &account); err != nil {
			return err
		}
		if saved, err = s.Accounts.SaveAccount(ctx, userSub, account, in.Version); err != nil || saved.Visibility == before {
			return err
		}
		return s.Accounts.AccountAudienceChanged(ctx, userSub, saved)
	})
	return saved, err
}

// AdjustBalance는 그 날짜의 잔액을 실제 잔액에 맞춘다. 차이는 조정 거래로, 확인한 잔액은 잔액 기록으로 남긴다.
func (s *Service) AdjustBalance(ctx context.Context, userSub string, id domain.ID, in BalanceInput) (Account, error) {
	if !in.OnDate.Valid() {
		return Account{}, invalid("날짜")
	}
	var saved Account
	err := s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		account, err := s.account(ctx, userSub, id)
		if err != nil {
			return err
		}
		if !account.ownedBy(userSub) {
			return domain.ErrForbidden
		}
		// 계정을 먼저 잠가 두 기기가 같은 차이를 두 번 저장하지 않게 한다.
		if err := s.Accounts.TouchAccounts(ctx, userSub, []domain.ID{id}); err != nil {
			return err
		}
		current, err := s.History.BalanceOn(ctx, userSub, id, in.OnDate)
		if err != nil {
			return err
		}
		gap, err := money.Money{Minor: in.BalanceMinor, Currency: account.Currency}.Sub(money.Money{Minor: current, Currency: account.Currency})
		if err != nil {
			return moneyError(err)
		}
		if gap.Minor != 0 {
			if err := s.bookBalance(ctx, userSub, account, TypeAdjustment, gap.Minor, in.OnDate); err != nil {
				return err
			}
		}
		base, err := s.accountJPY(ctx, account, valueOr(in.MarketValueMinor, in.BalanceMinor), in.OnDate)
		if err != nil {
			return err
		}
		if err := s.History.SaveSnapshot(ctx, userSub, Snapshot{AccountID: id, On: in.OnDate, BalanceMinor: in.BalanceMinor,
			MarketValueMinor: in.MarketValueMinor, BaseJPY: base}); err != nil {
			return err
		}
		saved, err = s.account(ctx, userSub, id)
		return err
	})
	return saved, err
}

// bookBalance는 시작 잔액이나 조정 거래를 저장한다. 공개 범위는 계정을 따른다.
func (s *Service) bookBalance(ctx context.Context, userSub string, account Account, kind TransactionType, minor int64, on domain.Date) error {
	day, err := time.ParseInLocation(time.DateOnly, string(on), homeLocation)
	if err != nil {
		return invalid("날짜")
	}
	id, err := newID()
	if err != nil {
		return err
	}
	visibility, scope := VisibilityShared, ScopeShared
	if account.OwnerSub != nil {
		scope = ScopePersonal
	}
	if account.Visibility != VisibilityShared {
		visibility = VisibilityPrivate
	}
	total := money.Money{Minor: minor, Currency: account.Currency}
	if account.PointRate != nil { // 포인트 수는 금액이 아니므로 거래 금액에는 엔 가치를 쓴다.
		if total.Minor, err = money.ConvertPointsToJPY(minor, *account.PointRate); err != nil {
			return moneyError(err)
		}
		total.Currency = money.BaseCurrency
	}
	if total.Minor, err = absMinor(total.Minor); err != nil {
		return err
	}
	_, err = s.Create(ctx, userSub, TransactionInput{ID: id, Type: kind, OccurredAt: day.Add(12 * time.Hour), OccurredTZ: homeZone,
		Total: total, Scope: &scope, Visibility: &visibility,
		Entries: []EntryInput{{AccountID: account.ID, AmountMinor: minor}}})
	return err
}

func (s *Service) account(ctx context.Context, userSub string, id domain.ID) (Account, error) {
	accounts, err := s.Accounts.AccountsByID(ctx, userSub, []domain.ID{id})
	if err != nil {
		return Account{}, err
	}
	account, ok := accounts[id]
	if !ok {
		return Account{}, domain.ErrNotFound
	}
	return account, nil
}

func (s *Service) checkAccount(ctx context.Context, userSub string, a *Account) error {
	var err error
	if a.Name, err = text(a.Name, "계정 이름", accountNameLimit); err != nil {
		return err
	}
	if a.Issuer, err = optionalText(a.Issuer, "발급사", accountNameLimit); err != nil {
		return err
	}
	if _, err := money.CurrencyExponent(a.Currency); err != nil {
		return moneyError(err)
	}
	day := func(value *int) bool { return value == nil || *value >= 1 && *value <= 31 }
	switch {
	case !slices.Contains(accountKinds, a.Kind):
		return invalid("계정 종류")
	case a.Visibility != VisibilityShared && a.Visibility != VisibilityBalanceOnly && a.Visibility != VisibilityPrivate:
		return invalid("공개 범위")
	case a.Visibility != VisibilityShared && (a.OwnerSub == nil || *a.OwnerSub != userSub):
		return invalid("계정의 주인")
	case a.Mask != nil && !maskPattern.MatchString(*a.Mask):
		return invalid("카드 번호 끝자리")
	case !day(a.ClosingDay) || !day(a.PaymentDay):
		return invalid("결제일")
	case a.PaymentMonthOffset < 0 || a.PaymentMonthOffset > maxMonthOffset:
		return invalid("결제 월")
	case a.FXFeeBps < 0 || a.FXFeeBps > maxFeeBps:
		return invalid("해외 수수료")
	case a.PointRate != nil && (a.Kind != AccountPoints || !pointRatePattern.MatchString(*a.PointRate)):
		return invalid("포인트 비율")
	case a.ClosedAt != nil && !a.ClosedAt.Valid():
		return invalid("종료일")
	case a.SettleAccountID != nil && *a.SettleAccountID == a.ID:
		return invalid("출금 계정")
	}
	if a.PointRate != nil {
		if _, err := money.ConvertPointsToJPY(1, *a.PointRate); err != nil { // 0을 거절한다.
			return moneyError(err)
		}
	}
	if a.OwnerSub != nil {
		if err := s.member(ctx, userSub, *a.OwnerSub); err != nil {
			return err
		}
	}
	if a.SettleAccountID != nil {
		if _, err := s.account(ctx, userSub, *a.SettleAccountID); errors.Is(err, domain.ErrNotFound) {
			return invalid("출금 계정")
		} else if err != nil {
			return err
		}
	}
	return nil
}

// member는 가구의 두 사람 가운데 하나인지 확인한다. DB의 외래키보다 먼저 검사한다.
func (s *Service) member(ctx context.Context, userSub, sub string) error {
	if sub == userSub {
		return nil
	}
	members, err := s.Settings.Members(ctx, userSub)
	if err == nil && !slices.Contains(members, sub) {
		return invalid("사용자")
	}
	return err
}
