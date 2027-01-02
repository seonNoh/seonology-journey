package ledger

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const (
	userA = "sub-a"
	userB = "sub-b"
)

// memory는 한 사람씩 쓰는 시험용 저장소이다. 공개 범위는 DB와 같은 규칙으로 거른다.
type memory struct {
	AccountRepo
	CategoryRepo
	MerchantRepo
	RuleRepo
	TransactionRepo
	SettingsRepo
	FXRepo
	HistoryRepo

	accounts     map[domain.ID]Account
	categories   map[domain.ID]Category
	merchants    []Merchant
	rules        []CategoryRule
	transactions map[domain.ID]Transaction
	bps          map[string]int
	rates        prices
	received     int
	touched      [][]domain.ID
	receipts     []Visibility
	aliases      []string
	depth        int
	began        time.Time // 바깥 트랜잭션을 연 시각. DB의 now()처럼 한 트랜잭션에서 같은 값이다
	locked       [][]money.Money
	audiences    []Account
}

func (m *memory) WithinTx(ctx context.Context, run func(context.Context) error) error {
	if m.depth == 0 {
		m.began = time.Now()
	}
	m.depth++
	defer func() { m.depth-- }()
	return run(ctx)
}

func (m *memory) Members(context.Context, string) ([]string, error) {
	return []string{userA, userB}, nil
}
func (m *memory) Settings(context.Context, string) (HouseholdSettings, error) {
	return HouseholdSettings{ShareMode: money.ShareEqual, ShareBps: m.bps, Version: 1, BaseCurrency: "JPY", MonthStartDay: 1}, nil
}
func (m *memory) AccountsByID(_ context.Context, userSub string, ids []domain.ID) (map[domain.ID]Account, error) {
	found := map[domain.ID]Account{}
	for _, id := range ids {
		if account, ok := m.accounts[id]; ok && (account.Visibility != VisibilityPrivate || *account.OwnerSub == userSub) {
			found[id] = account
		}
	}
	return found, nil
}
func (m *memory) TouchAccounts(_ context.Context, _ string, ids []domain.ID) error {
	m.touched = append(m.touched, ids)
	return nil
}
func (m *memory) SaveAccount(_ context.Context, _ string, account Account, expected int) (Account, error) {
	account.Version = expected + 1
	m.accounts[account.ID] = account
	return account, nil
}
func (m *memory) AccountAudienceChanged(_ context.Context, _ string, account Account) error {
	if m.depth == 0 {
		return errors.New("트랜잭션 밖의 변경")
	}
	m.audiences = append(m.audiences, account)
	return nil
}
func (m *memory) LockAmounts(_ context.Context, amounts []money.Money) error {
	if m.depth == 0 {
		return errors.New("트랜잭션 밖의 잠금")
	}
	m.locked = append(m.locked, amounts)
	return nil
}
func (m *memory) Category(_ context.Context, _ string, id domain.ID) (Category, error) {
	category, ok := m.categories[id]
	if !ok {
		return category, domain.ErrNotFound
	}
	return category, nil
}
func (m *memory) CategoriesByID(_ context.Context, _ string, ids []domain.ID) (map[domain.ID]Category, error) {
	found := map[domain.ID]Category{}
	for _, id := range ids {
		if category, ok := m.categories[id]; ok {
			found[id] = category
		}
	}
	return found, nil
}
func (m *memory) CategoriesByCode(_ context.Context, _ string, codes []string) (map[string]Category, error) {
	found := map[string]Category{}
	for _, category := range m.categories {
		if slices.Contains(codes, category.Code) {
			found[category.Code] = category
		}
	}
	return found, nil
}
func (m *memory) Merchant(_ context.Context, _ string, id domain.ID) (Merchant, error) {
	for _, merchant := range m.merchants {
		if merchant.ID == id {
			return merchant, nil
		}
	}
	return Merchant{}, domain.ErrNotFound
}
func (m *memory) FindMerchants(context.Context, string, MerchantLookup) ([]Merchant, error) {
	return m.merchants, nil
}
func (m *memory) SaveMerchant(_ context.Context, _ string, merchant Merchant, _ int) (Merchant, error) {
	m.merchants = append(m.merchants, merchant)
	return merchant, nil
}
func (m *memory) AddAlias(_ context.Context, _ string, _ domain.ID, alias string, _ AliasSource) error {
	m.aliases = append(m.aliases, alias)
	return nil
}
func (m *memory) MatchRules(_ context.Context, _ string, in ClassifyInput) ([]CategoryRule, error) {
	var found []CategoryRule
	for _, rule := range m.rules {
		if rule.Field == RuleMerchant && rule.Value == in.MerchantName || rule.Field == RuleItem && rule.Value == in.ItemName {
			found = append(found, rule)
		}
	}
	return found, nil
}
func (m *memory) SaveRule(_ context.Context, _ string, rule CategoryRule, _ int) (CategoryRule, error) {
	m.rules = append(m.rules, rule)
	return rule, nil
}
func (m *memory) Transaction(_ context.Context, userSub string, id domain.ID) (Transaction, error) {
	tx, ok := m.transactions[id]
	if !ok || tx.DeletedAt != nil || tx.Visibility == VisibilityPrivate && tx.CreatedBy != userSub {
		return Transaction{}, domain.ErrNotFound
	}
	return tx, nil
}
func (m *memory) LockTransactions(ctx context.Context, userSub string, ids []domain.ID) ([]Transaction, error) {
	if m.depth == 0 {
		return nil, errors.New("트랜잭션 밖의 잠금")
	}
	var found []Transaction
	for _, id := range ids {
		if tx, ok := m.transactions[id]; ok && (tx.Visibility != VisibilityPrivate || tx.CreatedBy == userSub) {
			found = append(found, tx)
		}
	}
	return found, nil
}
func (m *memory) SaveTransaction(_ context.Context, _ string, tx Transaction, expected int) (Transaction, error) {
	tx.Version = expected + 1
	m.transactions[tx.ID] = tx
	return tx, nil
}
func (m *memory) DeleteTransaction(_ context.Context, _ string, id domain.ID) error {
	tx := m.transactions[id]
	tx.DeletedAt = pointer(m.began)
	tx.Version++
	m.transactions[id] = tx
	return nil
}
func (m *memory) RestoreTransaction(_ context.Context, _ string, id domain.ID, expected int) (Transaction, error) {
	tx := m.transactions[id]
	if tx.DeletedAt == nil || tx.Version != expected {
		return Transaction{}, domain.ErrVersionConflict
	}
	tx.DeletedAt = nil
	tx.Version++
	m.transactions[id] = tx
	return tx, nil
}
func (m *memory) SetReceiptVisibility(_ context.Context, _ string, _ domain.ID, visibility Visibility) error {
	m.receipts = append(m.receipts, visibility)
	return nil
}
func (m *memory) RatesOn(_ context.Context, _ domain.Date, currencies []string) (map[string]DatedRate, error) {
	found := map[string]DatedRate{}
	for _, currency := range currencies {
		if rate, ok := m.rates[currency]; ok {
			found[currency] = rate
		}
	}
	return found, nil
}
func (m *memory) SaveRates(_ context.Context, rates []FXRate) error {
	m.received += len(rates)
	return nil
}

type txWorld struct {
	*testing.T
	*memory
	service *Service
	card    domain.ID // A의 카드. 해외 수수료 3.63%
	joint   domain.ID
	won     domain.ID
	secret  domain.ID // A의 비공개 카드
	partial domain.ID // A의 잔액 공개 계정
	food    domain.ID
	misc    domain.ID
	salary  domain.ID
}

func txID(t testing.TB) domain.ID {
	t.Helper()
	id, err := newID()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func newWorld(t *testing.T) *txWorld {
	m := &memory{accounts: map[domain.ID]Account{}, categories: map[domain.ID]Category{}, transactions: map[domain.ID]Transaction{},
		bps: map[string]int{userA: 5000, userB: 5000}, rates: prices{"KRW": {Currency: "KRW", Date: "2026-05-08", Source: "ecb", PerJPY: "8.2386993"}}}
	w := &txWorld{T: t, memory: m, service: &Service{Tx: m, Settings: m, Accounts: m, Categories: m, Merchants: m, Rules: m, Transactions: m, Rates: m,
		Now: func() time.Time { return time.Date(2026, 5, 10, 3, 0, 0, 0, time.UTC) }}}
	owner := userA
	add := func(account Account) domain.ID {
		account.ID, account.Kind = txID(t), AccountCreditCard
		if account.Visibility == "" {
			account.Visibility = VisibilityShared
		}
		if account.Currency == "" {
			account.Currency = "JPY"
		}
		m.accounts[account.ID] = account
		return account.ID
	}
	w.card = add(Account{OwnerSub: &owner, FXFeeBps: 363})
	w.joint = add(Account{})
	w.won = add(Account{Currency: "KRW"})
	w.secret = add(Account{OwnerSub: &owner, Visibility: VisibilityPrivate})
	w.partial = add(Account{OwnerSub: &owner, Visibility: VisibilityBalanceOnly})
	category := func(code string, flow Flow) domain.ID {
		id := txID(t)
		m.categories[id] = Category{ID: id, Code: code, Flow: flow}
		return id
	}
	w.food, w.misc, w.salary = category("food", FlowExpense), category(codeMisc, FlowExpense), category(codeOtherIncome, FlowIncome)
	return w
}

func (w *txWorld) input(kind TransactionType, minor int64) TransactionInput {
	return TransactionInput{ID: txID(w), Type: kind, OccurredAt: time.Date(2026, 5, 10, 16, 0, 0, 0, time.UTC), OccurredTZ: "Asia/Tokyo",
		Total: money.Money{Minor: minor, Currency: "JPY"}, AccountID: &w.card, CategoryID: &w.food}
}

func (w *txWorld) create(user string, in TransactionInput) Transaction {
	w.Helper()
	tx, err := w.service.Create(w.Context(), user, in)
	if err != nil {
		w.Fatal(err)
	}
	return tx
}

func (w *txWorld) patch(user string, tx Transaction, in TransactionPatch) (Transaction, error) {
	in.Version = tx.Version
	return w.service.Patch(w.Context(), user, tx.ID, in)
}

func pointer[T any](value T) *T { return &value }
func change[T any](value T) ports.PatchField[T] {
	return ports.PatchField[T]{Set: true, Value: &value}
}

// R4: DB가 통과시키거나 500이 되는 거래를 저장하기 전에 400으로 거절한다.
func TestCreateRejects(t *testing.T) {
	for name, edit := range map[string]func(*txWorld, *TransactionInput){
		"계정 없음":     func(_ *txWorld, in *TransactionInput) { in.AccountID = nil },
		"없는 계정":     func(w *txWorld, in *TransactionInput) { in.AccountID = pointer(txID(w)) },
		"없는 분류":     func(w *txWorld, in *TransactionInput) { in.CategoryID = pointer(txID(w)) },
		"지출의 수입 분류": func(w *txWorld, in *TransactionInput) { in.CategoryID = &w.salary },
		"수입의 지출 분류": func(_ *txWorld, in *TransactionInput) { in.Type = TypeIncome },
		"음수 금액":     func(_ *txWorld, in *TransactionInput) { in.Total.Minor = -1 },
		"너무 큰 금액":   func(_ *txWorld, in *TransactionInput) { in.Total.Minor = maxMinor + 1 },
		"모르는 통화":    func(_ *txWorld, in *TransactionInput) { in.Total.Currency = "XXX" },
		"시간대":       func(_ *txWorld, in *TransactionInput) { in.OccurredTZ = "Local" },
		"종류":        func(_ *txWorld, in *TransactionInput) { in.Type = "loan" },
		"환불이 아닌 연결": func(w *txWorld, in *TransactionInput) { in.RefundOf = pointer(txID(w)) },
		"여행 없는 날짜":  func(w *txWorld, in *TransactionInput) { in.DayID = pointer(txID(w)) },
		"이체에 계정 하나": func(_ *txWorld, in *TransactionInput) { in.Type, in.CategoryID = TypeTransfer, nil },
		"이체에 분류":    func(_ *txWorld, in *TransactionInput) { in.Type = TypeTransfer },
		"계정 합과 다른 금액": func(w *txWorld, in *TransactionInput) {
			in.Entries = []EntryInput{{AccountID: w.card, AmountMinor: -999}}
		},
		"지출의 양수 계정 금액": func(w *txWorld, in *TransactionInput) {
			in.Entries = []EntryInput{{AccountID: w.card, AmountMinor: 1000}}
		},
		"분류 합과 다른 금액": func(w *txWorld, in *TransactionInput) {
			in.Splits = []SplitInput{{CategoryID: w.food, AmountMinor: 600}, {CategoryID: w.misc, AmountMinor: 300}}
		},
		"계정 통화와 다른 현지 금액": func(w *txWorld, in *TransactionInput) {
			in.Entries = []EntryInput{{AccountID: w.card, AmountMinor: -1000, Original: &money.Money{Minor: -900, Currency: "JPY"}}}
		},
		"분담 합":       func(_ *txWorld, in *TransactionInput) { in.Shares = []ShareInput{{userA, 5000}, {userB, 4000}} },
		"모르는 사람의 분담": func(_ *txWorld, in *TransactionInput) { in.Shares = []ShareInput{{"other", 10000}} },
		"같은 사람의 분담":  func(_ *txWorld, in *TransactionInput) { in.Shares = []ShareInput{{userA, 5000}, {userA, 5000}} },
		"D2": func(_ *txWorld, in *TransactionInput) {
			in.BeneficiarySub, in.Visibility = pointer(userB), pointer(VisibilityPrivate)
		},
		"잔액만 공개한 공개 범위": func(_ *txWorld, in *TransactionInput) { in.Visibility = pointer(VisibilityBalanceOnly) },
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			in := w.input(TypeExpense, 1000)
			edit(w, &in)
			if _, err := w.service.Create(t.Context(), userA, in); !errors.Is(err, domain.ErrValidation) {
				t.Fatalf("오류 %v", err)
			}
			if len(w.transactions) != 0 || len(w.merchants) != 0 {
				t.Fatal("거절한 거래를 저장함")
			}
		})
	}
	// 상대는 비공개 계정을 쓸 수 없고, 잔액만 공개한 계정에서는 돈을 뺄 수 없다.
	for name, account := range map[string]func(*txWorld) domain.ID{"비공개": func(w *txWorld) domain.ID { return w.secret }, "잔액 공개": func(w *txWorld) domain.ID { return w.partial }} {
		w := newWorld(t)
		in := w.input(TypeExpense, 1000)
		in.AccountID, in.Entries = nil, []EntryInput{{AccountID: account(w), AmountMinor: -1000}}
		if _, err := w.service.Create(t.Context(), userB, in); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("%s 계정: %v", name, err)
		}
	}
}

func TestCreateMoney(t *testing.T) {
	w := newWorld(t)
	tx := w.create(userA, w.input(TypeExpense, 1001))
	// 16:00 UTC는 도쿄의 다음 날이다. 나누고 남은 1엔은 낸 사람이 부담한다.
	if tx.BookedOn != "2026-05-11" || tx.Shares[0].OwedJPY != 501 || tx.Shares[1].OwedJPY != 500 || tx.ReviewState != ReviewConfirmed {
		t.Fatalf("거래 %+v", tx)
	}
	in := w.input(TypeExpense, 48000)
	in.Total.Currency = "KRW"
	if tx = w.create(userA, in); tx.Entries[0].AmountMinor != -6038 || tx.Entries[0].AmountState != AmountEstimated || tx.Splits[0].BaseJPY != 6038 {
		t.Fatalf("해외 결제 %+v", tx.Entries)
	}
	// 원화 계정의 원화 결제에는 수수료가 없고, 엔 결제의 엔 합계는 거래 금액과 같다.
	in = w.input(TypeExpense, 48000)
	in.Total.Currency, in.AccountID = "KRW", &w.won
	if tx = w.create(userA, in); tx.Entries[0].AmountMinor != -48000 || tx.BaseJPY != 5826 || tx.Entries[0].AmountState != AmountFinal {
		t.Fatalf("원화 결제 %+v", tx)
	}
	in = w.input(TypeExpense, 1000)
	in.AccountID = &w.won
	if tx = w.create(userA, in); tx.Entries[0].AmountMinor != -8239 || tx.BaseJPY != 1000 || tx.Splits[0].BaseJPY != 1000 {
		t.Fatalf("원화 계정의 엔 결제 %+v", tx.Entries)
	}
	in = w.input(TypeIncome, 300000)
	in.CategoryID = nil
	if tx = w.create(userA, in); tx.Entries[0].AmountMinor != 300000 || tx.Splits[0].Amount.Minor != -300000 || tx.ReviewState != ReviewNeeded {
		t.Fatalf("수입 %+v", tx)
	}
	for _, tx := range w.transactions {
		if err := checkTransaction(tx); err != nil {
			t.Fatal(err)
		}
	}
	// 개인 계정으로 낸 거래는 개인이 기본값이다. 상대를 위해 낸 지출은 상대에게 보인다.
	in = w.input(TypeExpense, 1000)
	in.AccountID = &w.partial
	if tx = w.create(userA, in); tx.Visibility != VisibilityPrivate || tx.Scope != ScopePersonal || len(tx.Shares) != 0 {
		t.Fatalf("개인 계정의 거래 %+v", tx)
	}
	in.ID, in.BeneficiarySub = txID(t), pointer(userB)
	if tx = w.create(userA, in); tx.Visibility != VisibilityShared || tx.Scope != ScopePersonal || *tx.BeneficiarySub != userB {
		t.Fatalf("상대를 위해 낸 거래 %+v", tx)
	}
}

func TestPatchRules(t *testing.T) {
	w := newWorld(t)
	in := w.input(TypeExpense, 1000)
	in.MerchantName = pointer("Blue Cafe")
	tx := w.create(userA, in)
	if len(w.merchants) != 1 || tx.MerchantID == nil {
		t.Fatal("공동 거래의 가게")
	}
	touches := len(w.touched)

	if _, err := w.service.Patch(t.Context(), userA, tx.ID, TransactionPatch{Version: 9}); !errors.Is(err, domain.ErrVersionConflict) {
		t.Fatalf("버전 %v", err)
	}
	if _, err := w.patch(userB, tx, TransactionPatch{Visibility: pointer(VisibilityPrivate)}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("D3 %v", err)
	}
	same, err := w.patch(userA, tx, TransactionPatch{})
	if err != nil || same.Version != tx.Version+1 || same.Entries[0].ID != tx.Entries[0].ID || len(w.touched) != touches+1 {
		t.Fatalf("버전만 올린 거래 %+v, %v", same, err)
	}
	// 가구 설정을 바꿔도 지난 거래의 비율은 바뀌지 않는다.
	w.bps = map[string]int{userA: 9000, userB: 1000}
	tx, err = w.patch(userA, same, TransactionPatch{Total: &money.Money{Minor: 3000, Currency: "JPY"}, AccountID: &w.joint})
	if err != nil || tx.Shares[0].ShareBps != 5000 || tx.Shares[0].OwedJPY != 1500 || tx.Splits[0].ID != same.Splits[0].ID {
		t.Fatalf("금액을 고친 거래 %+v, %v", tx.Shares, err)
	}
	if last := w.touched[len(w.touched)-1]; !slices.Contains(last, w.card) || !slices.Contains(last, w.joint) {
		t.Fatalf("알린 계정 %v", last)
	}

	var audience []Visibility
	w.service.AudienceChanged = func(_ context.Context, _ string, saved Transaction) error {
		audience = append(audience, saved.Visibility)
		return nil
	}
	// D4
	private, err := w.patch(userA, tx, TransactionPatch{Visibility: pointer(VisibilityPrivate), CategoryID: &w.misc, Learn: true, MerchantName: change("Secret Shop")})
	if err != nil || private.Scope != ScopePersonal || private.MerchantID != nil || len(w.rules) != 0 || len(w.merchants) != 1 || !slices.Equal(w.receipts, []Visibility{VisibilityPrivate}) {
		t.Fatalf("개인으로 바꾼 거래 %+v, %v", private, err)
	}
	if _, err := w.patch(userB, private, TransactionPatch{}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("상대의 개인 거래 %v", err)
	}
	public, err := w.patch(userA, private, TransactionPatch{Visibility: pointer(VisibilityShared), Scope: pointer(ScopeShared), CategoryID: &w.food, Learn: true})
	if err != nil || public.MerchantID == nil || len(w.merchants) != 2 || len(w.rules) != 1 || w.rules[0].Value != "secretshop" || w.rules[0].Source != RuleLearned {
		t.Fatalf("공동으로 바꾼 거래 %+v, %v", public, err)
	}
	if !slices.Equal(audience, []Visibility{VisibilityPrivate, VisibilityShared}) {
		t.Fatalf("알린 공개 범위 %v", audience)
	}

	asked, err := w.patch(userA, public, TransactionPatch{ReviewerSub: change(userB)})
	if err != nil || asked.ReviewState != ReviewNeeded {
		t.Fatalf("물어본 거래 %+v, %v", asked, err)
	}
	if len(audience) != 2 {
		t.Fatalf("공개 범위를 바꾸지 않았는데 알렸습니다: %v", audience)
	}
	done, err := w.service.BatchTransactions(t.Context(), userB, BatchRequest{Action: BatchConfirm, Items: []VersionedID{{asked.ID, asked.Version}}})
	if got := w.transactions[asked.ID]; err != nil || len(done.Succeeded) != 1 || got.ReviewState != ReviewConfirmed || got.ReviewerSub != nil {
		t.Fatalf("확정한 거래 %+v, %v", got, err)
	}
}

// 상대의 비공개 계정으로 낸 공동 거래는 메모와 분류만 고칠 수 있고, 낸 사람은 상대로 계산한다.
func TestPatchHiddenAccount(t *testing.T) {
	w := newWorld(t)
	in := w.input(TypeExpense, 1001)
	in.AccountID, in.Visibility, in.Scope = &w.secret, pointer(VisibilityShared), pointer(ScopeShared)
	tx := w.create(userA, in)
	tx, err := w.patch(userB, tx, TransactionPatch{CategoryID: &w.misc})
	if err != nil || tx.Splits[0].CategoryID != w.misc || tx.Shares[0].UserSub != userA || tx.Shares[0].OwedJPY != 501 {
		t.Fatalf("분류를 고친 거래 %+v, %v", tx, err)
	}
	if _, err := w.patch(userB, tx, TransactionPatch{Total: &money.Money{Minor: 1, Currency: "JPY"}}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("금액 수정 %v", err)
	}
}

func TestTransfer(t *testing.T) {
	w := newWorld(t)
	transfer := func(minor int64, currency string, fees []SplitInput, entries ...EntryInput) (Transaction, error) {
		in := w.input(TypeTransfer, minor)
		in.Total.Currency, in.AccountID, in.CategoryID, in.Entries, in.Splits = currency, nil, nil, entries, fees
		return w.service.Create(t.Context(), userA, in)
	}
	fee := []SplitInput{{CategoryID: w.misc, AmountMinor: 110}}
	tx, err := transfer(10000, "JPY", fee, EntryInput{AccountID: w.card, AmountMinor: -10110}, EntryInput{AccountID: w.joint, AmountMinor: 10000})
	if err != nil || tx.BaseJPY != 10000 || tx.Shares[0].OwedJPY+tx.Shares[1].OwedJPY != 110 {
		t.Fatalf("수수료 %+v, %v", tx, err)
	}
	if tx, err = w.patch(userA, tx, TransactionPatch{Splits: &[]SplitInput{}, Entries: &[]EntryInput{{AccountID: w.card, AmountMinor: -10000}, {AccountID: w.joint, AmountMinor: 10000}}}); err != nil || len(tx.Splits) != 0 {
		t.Fatalf("수수료를 뺀 이체 %+v, %v", tx, err)
	}
	tx, err = transfer(81000, "KRW", nil, EntryInput{AccountID: w.won, AmountMinor: -81000}, EntryInput{AccountID: w.card, AmountMinor: 9900})
	if err != nil || tx.Entries[0].BaseJPY != -9900 || *tx.Entries[0].FXSource != exchangeSource {
		t.Fatalf("환전 %+v, %v", tx.Entries, err)
	}
	other := txID(t)
	w.accounts[other] = Account{ID: other, Visibility: VisibilityShared, Currency: "KRW"}
	tx, err = transfer(10000, "KRW", nil, EntryInput{AccountID: w.won, AmountMinor: -10000}, EntryInput{AccountID: other, AmountMinor: 10000})
	if err != nil || tx.BaseJPY != 1214 || entriesJPY(tx.Entries) != 0 {
		t.Fatalf("원화 이체 %+v, %v", tx, err)
	}
	for name, entries := range map[string][]EntryInput{
		"한쪽만":   {{AccountID: w.card, AmountMinor: -10000}},
		"합이 다름": {{AccountID: w.card, AmountMinor: -10000}, {AccountID: w.joint, AmountMinor: 9000}},
		"0원":    {{AccountID: w.card, AmountMinor: 0}, {AccountID: w.joint, AmountMinor: 0}},
	} {
		if _, err := transfer(10000, "JPY", nil, entries...); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

// 여러 분류로 나눈 외화 거래의 엔 합계는 어떤 금액에서도 계정 쪽과 상쇄된다.
func TestSplitsAlwaysBalance(t *testing.T) {
	w := newWorld(t)
	for minor := int64(1); minor < 4000; minor += 37 {
		in := w.input(TypeRefund, minor)
		in.Total.Currency = "KRW"
		first := minor / 3
		in.Splits = []SplitInput{{CategoryID: w.food, AmountMinor: -first}, {CategoryID: w.misc, AmountMinor: first - minor}}
		tx := w.create(userA, in)
		if entriesJPY(tx.Entries)+splitsJPY(tx.Splits) != 0 || tx.Shares[0].OwedJPY+tx.Shares[1].OwedJPY != splitsJPY(tx.Splits) {
			t.Fatalf("%d원: %+v", minor, tx)
		}
	}
}

func TestClassify(t *testing.T) {
	w := newWorld(t)
	merchant := Merchant{ID: txID(t), Name: "Store", NameNorm: "store", DefaultCategoryID: &w.food, DefaultScope: pointer(ScopePersonal)}
	w.merchants = []Merchant{merchant}
	check := func(in ClassifyInput, category domain.ID, source ClassificationSource) {
		t.Helper()
		got, err := w.service.Classify(t.Context(), userA, in)
		if err != nil || got.CategoryID != category || got.Source != source {
			t.Fatalf("%+v, %v", got, err)
		}
	}
	check(ClassifyInput{}, w.misc, "")
	check(ClassifyInput{ModelCode: "food"}, w.food, ClassifiedByModel)
	check(ClassifyInput{MerchantID: &merchant.ID, ModelCode: codeMisc}, w.food, ClassifiedByMerchant)
	w.rules = []CategoryRule{{Field: RuleItem, Value: "beer", CategoryID: w.misc}}
	check(ClassifyInput{MerchantID: &merchant.ID, ItemName: "Be er"}, w.misc, ClassifiedByRule)
	w.rules = []CategoryRule{{Field: RuleMerchant, Value: "store", CategoryID: w.misc}}
	check(ClassifyInput{MerchantID: &merchant.ID, MerchantName: "다르게 적은 이름"}, w.misc, ClassifiedByRule)
}

func TestBatchRejects(t *testing.T) {
	w := newWorld(t)
	id := txID(t)
	for name, in := range map[string]BatchRequest{
		"종류": {Action: "archive"}, "분류 없음": {Action: BatchSetCategory}, "여행 없음": {Action: BatchSetTrip}, "범위 없음": {Action: BatchSetScope},
		"빈 목록": {Action: BatchDelete}, "중복": {Action: BatchDelete, Items: []VersionedID{{id, 1}, {id, 1}}},
		"너무 많음": {Action: BatchDelete, Items: make([]VersionedID, maxBatch+1)},
	} {
		if name != "빈 목록" && len(in.Items) == 0 {
			in.Items = []VersionedID{{id, 1}}
		}
		if _, err := w.service.BatchTransactions(t.Context(), userA, in); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	// 여러 거래를 지워도 계정은 마지막에 한 번만 잠근다.
	var items []VersionedID
	for range 3 {
		tx := w.create(userA, w.input(TypeExpense, 100))
		items = append(items, VersionedID{tx.ID, tx.Version})
	}
	before := len(w.touched)
	result, err := w.service.BatchTransactions(t.Context(), userA, BatchRequest{Action: BatchDelete, Items: items})
	if err != nil || len(result.Succeeded) != 3 || len(w.touched) != before+1 {
		t.Fatalf("일괄 삭제 %+v, %v", result, err)
	}
}

func TestPrepareRates(t *testing.T) {
	w := newWorld(t)
	calls := 0
	fail := error(nil)
	w.service.Provider = fxProviderFunc(func(context.Context, time.Time) ([]FXRate, error) {
		calls++
		if w.depth != 0 {
			t.Fatal("트랜잭션 안에서 환율을 받음")
		}
		return []FXRate{{Quote: "KRW"}}, fail
	})
	for _, sample := range []struct {
		on    domain.Date
		codes []string
		calls int
	}{
		{"2026-05-10", []string{"JPY"}, 0}, {"2026-05-10", []string{"TWD", "VND"}, 0}, {"2026-05-10", []string{"KRW"}, 0},
		{"2026-05-15", []string{"KRW"}, 0}, {"2027-05-15", []string{"KRW"}, 0}, {"2026-05-10", []string{"USD"}, 1},
	} {
		calls = 0
		if err := w.service.PrepareRates(t.Context(), sample.on, sample.codes...); err != nil || calls != sample.calls {
			t.Fatalf("%s %v: %d회, %v", sample.on, sample.codes, calls, err)
		}
	}
	fail = domain.ErrProviderUnavailable
	if err := w.service.PrepareRates(t.Context(), "2026-05-10", "USD"); err != nil || w.received != 1 {
		t.Fatalf("환율 장애 %v", err)
	}
	in := w.input(TypeExpense, 100)
	in.Total.Currency = "USD"
	if err := w.service.PrepareCreate(t.Context(), userA, in); err != nil {
		t.Fatal(err)
	}
	if _, err := w.service.Create(t.Context(), userA, in); !errors.Is(err, ErrRateMissing) || !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("환율 없음 %v", err)
	}
	if err := w.service.PreparePatch(t.Context(), userA, txID(t), TransactionPatch{Total: &in.Total}); err != nil {
		t.Fatal(err)
	}
}

func TestAccountRules(t *testing.T) {
	w := newWorld(t)
	base := Account{ID: txID(t), Name: "카드", Kind: AccountCreditCard, Currency: "JPY", Visibility: VisibilityShared, PaymentMonthOffset: 1}
	for name, edit := range map[string]func(*Account){
		"이름": func(a *Account) { a.Name = " " }, "종류": func(a *Account) { a.Kind = "gold" }, "통화": func(a *Account) { a.Currency = "ABC" },
		"상대의 비공개 계정": func(a *Account) { a.OwnerSub, a.Visibility = pointer(userB), VisibilityPrivate },
		"전체 카드 번호":   func(a *Account) { a.Mask = pointer("1234567812345678") },
		"결제일":        func(a *Account) { a.PaymentDay = pointer(32) },
		"카드의 포인트 비율": func(a *Account) { a.PointRate = pointer("1") },
		"0인 포인트 비율":  func(a *Account) { a.Kind, a.PointRate = AccountPoints, pointer("0") },
		"자기 출금 계정":   func(a *Account) { a.SettleAccountID = &a.ID },
		"없는 사람":      func(a *Account) { a.OwnerSub = pointer("other") },
	} {
		account := base
		edit(&account)
		if err := w.service.checkAccount(t.Context(), userA, &account); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if err := w.service.checkAccount(t.Context(), userA, &base); err != nil {
		t.Fatal(err)
	}
}

// 오류 문구에는 입력한 금액과 이름이 들어가지 않는다. 서버 로그에 남을 수 있기 때문이다.
func TestErrorsHideValues(t *testing.T) {
	w := newWorld(t)
	in := w.input(TypeExpense, 123456)
	in.MerchantName, in.Entries = pointer("Private Shop"), []EntryInput{{AccountID: w.card, AmountMinor: -7654321}}
	_, err := w.service.Create(t.Context(), userA, in)
	if err == nil || strings.Contains(err.Error(), "123456") || strings.Contains(err.Error(), "7654321") || strings.Contains(err.Error(), "Shop") {
		t.Fatalf("오류 %v", err)
	}
}

// 잔액만 공개한 상대의 계정에서는 어떤 경로로도 돈을 뺄 수 없고, 넣을 수는 있다.
func TestPartnerBalanceOnlyAccount(t *testing.T) {
	w := newWorld(t)
	reject := func(name string, err error) {
		t.Helper()
		if !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	single := w.input(TypeExpense, 1000)
	single.AccountID = &w.partial
	_, err := w.service.Create(t.Context(), userB, single)
	reject("계정 하나", err)
	lines := w.input(TypeExpense, 1000)
	lines.AccountID, lines.Entries = nil, []EntryInput{{AccountID: w.partial, AmountMinor: -1000}}
	_, err = w.service.Create(t.Context(), userB, lines)
	reject("여러 줄", err)

	tx := w.create(userB, w.input(TypeExpense, 1000))
	_, err = w.patch(userB, tx, TransactionPatch{AccountID: &w.partial})
	reject("계정 변경", err)

	single.Visibility, single.Scope = pointer(VisibilityShared), pointer(ScopeShared)
	owned := w.create(userA, single)
	_, err = w.patch(userB, owned, TransactionPatch{Total: &money.Money{Minor: 9000, Currency: "JPY"}})
	reject("금액 변경", err)
	if _, err := w.patch(userB, owned, TransactionPatch{CategoryID: &w.misc}); err != nil {
		t.Fatalf("분류 변경 %v", err)
	}

	refund := w.input(TypeRefund, 500)
	refund.AccountID = &w.partial
	if got := w.create(userB, refund); got.Entries[0].AmountMinor != 500 {
		t.Fatalf("입금 %+v", got.Entries)
	}
}
