package ledger

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// planMemory는 SQL로 처리하는 연결과 합계를 뺀 시험용 저장소이다.
type planMemory struct {
	PlanRepo
	world *txWorld

	rules     map[domain.ID]RecurringRule
	history   []RecurringHistory
	dismissed []domain.ID
	figures   UpcomingFigures

	statements map[domain.ID]CardStatement
	hidden     bool
	setPayment bool
	cards      []StatementCard
	periods    map[domain.ID][]StatementPeriod
	linked     [][]StatementPeriod

	plans    map[domain.ID]InstallmentPlan // 구매한 거래마다
	goals    map[domain.ID]SavingsGoal
	entries  map[domain.ID]domain.ID
	snapshot domain.Date
}

func (m *planMemory) locked() error {
	if m.world.depth == 0 {
		return errors.New("트랜잭션 밖의 잠금")
	}
	return nil
}

func (m *planMemory) RecurringRule(_ context.Context, userSub string, id domain.ID) (RecurringRule, error) {
	rule, ok := m.rules[id]
	if !ok || !m.world.accounts[rule.AccountID].ownedBy(userSub) {
		return RecurringRule{}, domain.ErrNotFound
	}
	return rule, nil
}
func (m *planMemory) LockRecurringRule(ctx context.Context, userSub string, id domain.ID) (RecurringRule, error) {
	if err := m.locked(); err != nil {
		return RecurringRule{}, err
	}
	return m.RecurringRule(ctx, userSub, id)
}
func (m *planMemory) SaveRecurringRule(_ context.Context, _ string, rule RecurringRule, expected int) (RecurringRule, error) {
	if m.rules[rule.ID].Version != expected {
		return rule, domain.VersionConflictError{CurrentVersion: m.rules[rule.ID].Version}
	}
	rule.Version = expected + 1
	m.rules[rule.ID] = rule
	return rule, nil
}
func (m *planMemory) DueRecurringRules(_ context.Context, today domain.Date) ([]PlanTarget, error) {
	var due []PlanTarget
	for id, rule := range m.rules {
		if rule.NextOn != nil && *rule.NextOn <= today {
			due = append(due, PlanTarget{id, rule.CreatedBy})
		}
	}
	return due, nil
}
func (m *planMemory) RecurringOccurrence(_ context.Context, userSub string, id domain.ID, on domain.Date) (RecurringOccurrence, error) {
	for _, tx := range m.world.transactions {
		if tx.RecurringID != nil && *tx.RecurringID == id && *tx.RecurringOn == on {
			if tx.DeletedAt != nil || tx.Visibility == VisibilityPrivate && tx.CreatedBy != userSub {
				return RecurringOccurrence{Exists: true}, nil
			}
			return RecurringOccurrence{Exists: true, TransactionID: &tx.ID}, nil
		}
	}
	return RecurringOccurrence{}, nil
}
func (m *planMemory) LastRecurringOn(_ context.Context, id domain.ID) (*domain.Date, error) {
	var last *domain.Date
	for _, tx := range m.world.transactions {
		if tx.RecurringID != nil && *tx.RecurringID == id && (last == nil || *tx.RecurringOn > *last) {
			last = tx.RecurringOn
		}
	}
	return last, nil
}
func (m *planMemory) RecurringHistory(context.Context, string, domain.Date) ([]RecurringHistory, error) {
	return m.history, nil
}
func (m *planMemory) DismissRecurring(_ context.Context, _ string, id domain.ID) error {
	m.dismissed = append(m.dismissed, id)
	return nil
}
func (m *planMemory) UpcomingFigures(context.Context, string, domain.Date, domain.Date) (UpcomingFigures, error) {
	return m.figures, nil
}
func (m *planMemory) SaveSnapshots(_ context.Context, today domain.Date) error {
	m.snapshot = today
	return nil
}

type planWorld struct {
	*txWorld
	repo  *planMemory
	plans *Plans
	bank  domain.ID // 공동 은행 계정
}

func newPlanWorld(t *testing.T) *planWorld {
	w := newWorld(t)
	repo := &planMemory{world: w, rules: map[domain.ID]RecurringRule{}, statements: map[domain.ID]CardStatement{}, periods: map[domain.ID][]StatementPeriod{},
		plans: map[domain.ID]InstallmentPlan{}, goals: map[domain.ID]SavingsGoal{}, entries: map[domain.ID]domain.ID{}}
	bank := txID(t)
	w.accounts[bank] = Account{ID: bank, Kind: AccountBank, Currency: "JPY", Visibility: VisibilityShared}
	return &planWorld{txWorld: w, repo: repo, plans: &Plans{Ledger: w.service, Repo: repo, Now: w.service.Now}, bank: bank}
}

func (w *planWorld) on(date string) {
	at, err := time.ParseInLocation(time.DateOnly, date, homeLocation)
	if err != nil {
		w.Fatal(err)
	}
	w.plans.Now = func() time.Time { return at.Add(5 * time.Hour) }
}

func (w *planWorld) run(job string) error {
	return w.plans.JobHandlers()[job](w.Context(), domain.OutboxJob{})
}

func (w *planWorld) ruleInput(rrule string) RecurringRuleInput {
	return RecurringRuleInput{ID: txID(w), Name: "구독", Type: TypeExpense, RRule: rrule, AccountID: w.card, CategoryID: &w.food, Amount: money.Money{Minor: 980, Currency: "JPY"}}
}

func (w *planWorld) rule(in RecurringRuleInput) RecurringRule {
	w.Helper()
	rule, err := w.plans.CreateRecurring(w.Context(), userA, in)
	if err != nil {
		w.Fatal(err)
	}
	return rule
}

func (w *planWorld) occurrences(id domain.ID) []string {
	var dates []string
	for _, tx := range w.transactions {
		if tx.RecurringID != nil && *tx.RecurringID == id {
			dates = append(dates, string(*tx.RecurringOn)+" "+string(tx.Status))
		}
	}
	slices.Sort(dates)
	return dates
}

func TestCreateRecurring(t *testing.T) {
	w := newPlanWorld(t)
	rule := w.rule(w.ruleInput("FREQ=MONTHLY"))
	if rule.RRule != "FREQ=MONTHLY;BYMONTHDAY=10" || *rule.NextOn != "2026-05-10" || rule.ToleranceBps != 1000 || rule.HolidayShift != ShiftNone || rule.Scope != ScopeShared || rule.Timezone != homeZone {
		t.Fatalf("기본값 %+v", rule)
	}
	in := w.ruleInput("FREQ=MONTHLY;BYMONTHDAY=31")
	in.HolidayShift = pointer(ShiftNext)
	if rule := w.rule(in); *rule.NextOn != "2026-06-01" { // 5월 31일은 일요일이다.
		t.Fatalf("주말을 옮긴 예정일 %s", *rule.NextOn)
	}
	for name, edit := range map[string]func(*RecurringRuleInput){
		"이름":        func(in *RecurringRuleInput) { in.Name = " " },
		"종류":        func(in *RecurringRuleInput) { in.Type = TypeRefund },
		"규칙":        func(in *RecurringRuleInput) { in.RRule = "FREQ=DAILY" },
		"시간대":       func(in *RecurringRuleInput) { in.Timezone = pointer("Local") },
		"음수 금액":     func(in *RecurringRuleInput) { in.Amount.Minor = -1 },
		"통화":        func(in *RecurringRuleInput) { in.Amount.Currency = "XXX" },
		"허용 오차":     func(in *RecurringRuleInput) { in.ToleranceBps = pointer(10001) },
		"주말 처리":     func(in *RecurringRuleInput) { in.HolidayShift = pointer(HolidayShift("holiday")) },
		"없는 계정":     func(in *RecurringRuleInput) { in.AccountID = txID(t) },
		"수입 분류":     func(in *RecurringRuleInput) { in.CategoryID = &w.salary },
		"지출의 받는 계정": func(in *RecurringRuleInput) { in.ToAccountID = &w.bank },
		"이체의 분류":    func(in *RecurringRuleInput) { in.Type, in.ToAccountID = TypeTransfer, &w.bank },
		"받는 계정 없음":  func(in *RecurringRuleInput) { in.Type, in.CategoryID = TypeTransfer, nil },
		"통화가 다른 이체": func(in *RecurringRuleInput) { in.Type, in.CategoryID, in.ToAccountID = TypeTransfer, nil, &w.won },
		"없는 거래를 묶음": func(in *RecurringRuleInput) { in.LinkTransactions = []domain.ID{txID(t)} },
		"없는 가게":     func(in *RecurringRuleInput) { in.MerchantID = pointer(txID(t)) },
		"잘못된 식별자":   func(in *RecurringRuleInput) { in.ID = domain.ID{} },
	} {
		in := w.ruleInput("FREQ=MONTHLY")
		edit(&in)
		if _, err := w.plans.CreateRecurring(t.Context(), userA, in); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// 상대가 잔액만 공개한 계정으로는 만들 수 없다.
	in = w.ruleInput("FREQ=MONTHLY")
	in.AccountID = w.partial
	if _, err := w.plans.CreateRecurring(t.Context(), userB, in); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("잔액 공개 계정: %v", err)
	}
}

func TestCreateRecurringLinks(t *testing.T) {
	w := newPlanWorld(t)
	var ids []domain.ID
	for _, day := range []int{29, 27} { // 3월 29일과 4월 27일
		in := w.input(TypeExpense, 980)
		in.OccurredAt = time.Date(2026, time.Month(3+len(ids)), day, 3, 0, 0, 0, time.UTC)
		ids = append(ids, w.create(userA, in).ID)
	}
	w.touched = nil
	in := w.ruleInput("FREQ=MONTHLY;BYMONTHDAY=27")
	in.LinkTransactions = ids
	rule := w.rule(in)
	if *rule.NextOn != "2026-05-27" || !slices.Equal(w.occurrences(rule.ID), []string{"2026-03-27 posted", "2026-04-27 posted"}) || len(w.touched) != 1 {
		t.Fatalf("다음 %s, 묶은 거래 %v, 계정 갱신 %d번", *rule.NextOn, w.occurrences(rule.ID), len(w.touched))
	}
	// 이미 다른 규칙에 묶인 거래와 상대의 개인 거래는 묶을 수 없다.
	in = w.ruleInput("FREQ=MONTHLY;BYMONTHDAY=27")
	in.LinkTransactions = ids[:1]
	if _, err := w.plans.CreateRecurring(t.Context(), userA, in); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("묶인 거래: %v", err)
	}
	private := w.input(TypeExpense, 980)
	private.Visibility = pointer(VisibilityPrivate)
	in.ID, in.AccountID, in.LinkTransactions = txID(t), w.joint, []domain.ID{w.create(userA, private).ID}
	if _, err := w.plans.CreateRecurring(t.Context(), userB, in); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("상대의 개인 거래: %v", err)
	}
}

// 작업은 밀린 회차를 모두 만들고, 다시 실행해도 거래가 늘지 않는다.
func TestPostRecurring(t *testing.T) {
	w := newPlanWorld(t)
	w.on("2027-01-31")
	rule := w.rule(w.ruleInput("FREQ=MONTHLY;BYMONTHDAY=31"))
	transfer := w.ruleInput("FREQ=MONTHLY;BYMONTHDAY=31")
	transfer.Type, transfer.CategoryID, transfer.AccountID, transfer.ToAccountID, transfer.AutoPost = TypeTransfer, nil, w.bank, &w.joint, pointer(true)
	moved := w.rule(transfer)
	w.on("2027-03-31")
	want := []string{"2027-01-31 pending", "2027-02-28 pending", "2027-03-31 pending"}
	for range 2 {
		if err := w.run(RecurringJob); err != nil {
			t.Fatal(err)
		}
		if got := w.occurrences(rule.ID); !slices.Equal(got, want) || *w.repo.rules[rule.ID].NextOn != "2027-04-30" {
			t.Fatalf("%v, 다음 %s", got, *w.repo.rules[rule.ID].NextOn)
		}
	}
	if got := w.occurrences(moved.ID); len(got) != 3 || got[0] != "2027-01-31 posted" {
		t.Fatalf("자동 확정한 이체 %v", got)
	}
	for _, tx := range w.transactions {
		if *tx.RecurringID == rule.ID && (tx.BookedOn != *tx.RecurringOn || tx.ReviewState != ReviewAuto || tx.Entries[0].AmountMinor != -980 || *tx.MerchantName != "구독") {
			t.Errorf("만든 거래 %+v", tx)
		}
		if *tx.RecurringID == moved.ID && (len(tx.Entries) != 2 || tx.Entries[0].AmountMinor+tx.Entries[1].AmountMinor != 0) {
			t.Errorf("만든 이체 %+v", tx.Entries)
		}
	}
	// 이미 있는 회차는 만들지 않고 예정일만 옮긴다.
	back := w.repo.rules[rule.ID]
	back.NextOn = pointer(domain.Date("2027-03-31"))
	w.repo.rules[rule.ID] = back
	if err := w.run(RecurringJob); err != nil || len(w.occurrences(rule.ID)) != 3 || *w.repo.rules[rule.ID].NextOn != "2027-04-30" {
		t.Fatalf("중복: %v %v", w.occurrences(rule.ID), err)
	}
}

func TestPostRecurringSkipsBroken(t *testing.T) {
	w := newPlanWorld(t)
	var logged bytes.Buffer
	w.plans.Log = slog.New(slog.NewTextHandler(&logged, nil))
	broken, good := w.rule(w.ruleInput("FREQ=MONTHLY")), w.rule(w.ruleInput("FREQ=MONTHLY"))
	rule := w.repo.rules[broken.ID]
	rule.Amount.Currency = "USD" // 환율이 없다.
	w.repo.rules[broken.ID] = rule
	if err := w.run(RecurringJob); err != nil {
		t.Fatal(err)
	}
	if len(w.occurrences(broken.ID)) != 0 || len(w.occurrences(good.ID)) != 1 || *w.repo.rules[broken.ID].NextOn != "2026-05-10" {
		t.Error("한 규칙의 오류가 다른 규칙에 영향을 준다")
	}
	if text := logged.String(); !strings.Contains(text, broken.ID.String()) || strings.Contains(text, "980") || strings.Contains(text, "구독") {
		t.Errorf("기록 %s", text)
	}
}

func TestPatchRecurring(t *testing.T) {
	w := newPlanWorld(t)
	patch := func(rule RecurringRule, in RecurringRulePatch) RecurringRule {
		t.Helper()
		in.Version = w.repo.rules[rule.ID].Version
		saved, err := w.plans.PatchRecurring(t.Context(), userA, rule.ID, in)
		if err != nil {
			t.Fatal(err)
		}
		return saved
	}
	rule := w.rule(w.ruleInput("FREQ=MONTHLY;INTERVAL=2;BYMONTHDAY=20")) // 다음은 5월 20일
	if got := patch(rule, RecurringRulePatch{RRule: pointer("FREQ=MONTHLY;INTERVAL=2;BYMONTHDAY=25")}); *got.NextOn != "2026-05-25" {
		t.Errorf("날짜를 늦춤: %s", *got.NextOn)
	}
	if got := patch(rule, RecurringRulePatch{RRule: pointer("FREQ=MONTHLY;INTERVAL=2;BYMONTHDAY=5")}); *got.NextOn != "2026-07-05" {
		t.Errorf("지난 날짜로 바꿈: %s", *got.NextOn) // 두 달마다의 순서를 유지한다.
	}
	if got := patch(rule, RecurringRulePatch{HolidayShift: pointer(ShiftPrevious)}); *got.NextOn != "2026-07-03" {
		t.Errorf("주말을 앞으로: %s", *got.NextOn)
	}
	if got := patch(rule, RecurringRulePatch{RRule: pointer("FREQ=WEEKLY;BYDAY=MO")}); *got.NextOn != "2026-05-11" {
		t.Errorf("주기를 바꿈: %s", *got.NextOn)
	}
	if got := patch(rule, RecurringRulePatch{EndedOn: change(domain.Date("2026-05-10"))}); got.NextOn != nil {
		t.Errorf("끝낸 규칙의 예정일 %s", *got.NextOn)
	}
	if got := patch(rule, RecurringRulePatch{EndedOn: ports.PatchField[domain.Date]{Set: true}}); got.NextOn == nil || *got.NextOn != "2026-05-11" {
		t.Errorf("다시 시작한 규칙 %v", got.NextOn)
	}
	// 만든 회차를 다시 만들지 않는다.
	w.on("2026-05-11")
	if err := w.run(RecurringJob); err != nil {
		t.Fatal(err)
	}
	patch(rule, RecurringRulePatch{EndedOn: change(domain.Date("2026-05-11"))})
	if got := patch(rule, RecurringRulePatch{EndedOn: ports.PatchField[domain.Date]{Set: true}}); *got.NextOn != "2026-05-18" {
		t.Errorf("만든 회차로 돌아감: %s", *got.NextOn)
	}
	if _, err := w.plans.PatchRecurring(t.Context(), userA, rule.ID, RecurringRulePatch{Version: 1}); !errors.Is(err, domain.ErrVersionConflict) {
		t.Errorf("버전: %v", err)
	}
	// 계정을 닫은 뒤에도 끝낼 수 있다.
	card := w.accounts[w.card]
	card.ClosedAt = pointer(domain.Date("2026-05-11"))
	w.accounts[w.card] = card
	if got := patch(rule, RecurringRulePatch{EndedOn: change(domain.Date("2026-05-11"))}); got.NextOn != nil {
		t.Error("닫은 계정의 규칙을 끝내지 못함")
	}
}

func TestResolveOccurrence(t *testing.T) {
	w := newPlanWorld(t)
	rule := w.rule(w.ruleInput("FREQ=MONTHLY;BYMONTHDAY=10"))
	resolve := func(in OccurrenceInput) (Occurrence, error) {
		in.Version = w.repo.rules[rule.ID].Version
		return w.plans.ResolveOccurrence(t.Context(), userA, rule.ID, in)
	}
	if err := w.run(RecurringJob); err != nil {
		t.Fatal(err)
	}
	// 작업이 만든 거래를 확정한다.
	got, err := resolve(OccurrenceInput{Action: OccurrenceConfirm, DueOn: "2026-05-10", Amount: &money.Money{Minor: 1080, Currency: "JPY"}, PaidOn: pointer(domain.Date("2026-05-12"))})
	if err != nil {
		t.Fatal(err)
	}
	if tx := got.Transaction; tx.Status != StatusPosted || tx.ReviewState != ReviewConfirmed || tx.Total.Minor != 1080 || tx.BookedOn != "2026-05-12" || *tx.RecurringOn != "2026-05-10" {
		t.Errorf("확정한 거래 %+v", tx)
	}
	if got.Rule.Version != 3 || *got.Rule.NextOn != "2026-06-10" {
		t.Errorf("규칙의 버전 %d, 다음 %s", got.Rule.Version, *got.Rule.NextOn)
	}
	// 아직 만들지 않은 다음 회차를 미리 확정하고, 그다음 회차를 건너뛴다.
	if got, err = resolve(OccurrenceInput{Action: OccurrenceConfirm, DueOn: "2026-06-10"}); err != nil || got.Transaction.Status != StatusPosted || *got.Rule.NextOn != "2026-07-10" {
		t.Fatalf("미리 확정: %+v %v", got.Transaction, err)
	}
	if got, err = resolve(OccurrenceInput{Action: OccurrenceSkip, DueOn: "2026-07-10"}); err != nil || got.Transaction != nil || *got.Rule.NextOn != "2026-08-10" {
		t.Fatalf("건너뛰기: %+v %v", got.Transaction, err)
	}
	w.on("2026-08-10")
	if err := w.run(RecurringJob); err != nil {
		t.Fatal(err)
	}
	if got, err = resolve(OccurrenceInput{Action: OccurrenceSkip, DueOn: "2026-08-10"}); err != nil || got.Transaction != nil {
		t.Fatalf("만든 거래를 건너뛰기: %v", err)
	}
	if got := w.occurrences(rule.ID); !slices.Equal(got, []string{"2026-05-10 posted", "2026-06-10 posted", "2026-08-10 voided"}) {
		t.Fatalf("회차 %v", got)
	}
	for name, sample := range map[string]struct {
		in   OccurrenceInput
		want error
	}{
		"확정한 회차": {OccurrenceInput{Action: OccurrenceConfirm, DueOn: "2026-05-10"}, domain.ErrConflict},
		"건너뛴 회차": {OccurrenceInput{Action: OccurrenceConfirm, DueOn: "2026-07-10"}, domain.ErrConflict},
		"취소한 회차": {OccurrenceInput{Action: OccurrenceSkip, DueOn: "2026-08-10"}, domain.ErrConflict},
		"먼 회차":   {OccurrenceInput{Action: OccurrenceConfirm, DueOn: "2026-10-10"}, domain.ErrValidation},
		"다른 통화":  {OccurrenceInput{Action: OccurrenceConfirm, DueOn: "2026-09-10", Amount: &money.Money{Minor: 1, Currency: "KRW"}}, domain.ErrValidation},
		"처리 방법":  {OccurrenceInput{Action: "delete", DueOn: "2026-09-10"}, domain.ErrValidation},
		"잘못된 날짜": {OccurrenceInput{Action: OccurrenceConfirm, DueOn: "2026-09-31"}, domain.ErrValidation},
	} {
		if _, err := resolve(sample.in); !errors.Is(err, sample.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := w.plans.ResolveOccurrence(t.Context(), userA, rule.ID, OccurrenceInput{Version: 1, Action: OccurrenceSkip, DueOn: "2026-09-10"}); !errors.Is(err, domain.ErrVersionConflict) {
		t.Errorf("버전: %v", err)
	}
}

func TestResolveTransferAmount(t *testing.T) {
	w := newPlanWorld(t)
	in := w.ruleInput("FREQ=MONTHLY")
	in.Type, in.CategoryID, in.AccountID, in.ToAccountID = TypeTransfer, nil, w.bank, &w.joint
	rule := w.rule(in)
	if err := w.run(RecurringJob); err != nil {
		t.Fatal(err)
	}
	got, err := w.plans.ResolveOccurrence(t.Context(), userA, rule.ID, OccurrenceInput{Version: 2, Action: OccurrenceConfirm, DueOn: "2026-05-10", Amount: &money.Money{Minor: 1200, Currency: "JPY"}})
	if err != nil || got.Transaction.Entries[0].AmountMinor != -1200 || got.Transaction.Entries[1].AmountMinor != 1200 {
		t.Fatalf("%+v %v", got.Transaction, err)
	}
}

func TestSuggestions(t *testing.T) {
	w := newPlanWorld(t)
	shop, other := txID(t), txID(t)
	add := func(merchant domain.ID, name string, minor int64, dates ...domain.Date) {
		for _, on := range dates {
			w.repo.history = append(w.repo.history, RecurringHistory{TransactionID: txID(t), MerchantID: merchant, Name: name, Amount: money.Money{Minor: minor, Currency: "JPY"}, BookedOn: on})
		}
	}
	add(shop, "Netflix", 1490, "2026-04-15", "2026-03-15", "2026-02-15")
	add(other, "편의점", 300, "2026-05-09", "2026-05-08", "2026-05-02", "2026-04-11")
	got, err := w.plans.ListSuggestions(t.Context(), userA)
	if err != nil || len(got) != 1 || got[0].MerchantID != shop || got[0].RRule != "FREQ=MONTHLY;BYMONTHDAY=15" || got[0].Amount.Minor != 1490 ||
		!slices.Equal(got[0].TransactionIDs, []domain.ID{w.repo.history[2].TransactionID, w.repo.history[1].TransactionID, w.repo.history[0].TransactionID}) {
		t.Fatalf("%+v %v", got, err)
	}
	w.repo.history = nil
	if got, err := w.plans.ListSuggestions(t.Context(), userA); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("후보 없음: %v %v", got, err)
	}
	if err := w.plans.DismissSuggestion(t.Context(), userA, shop); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("없는 가게: %v", err)
	}
	w.merchants = append(w.merchants, Merchant{ID: shop})
	if err := w.plans.DismissSuggestion(t.Context(), userA, shop); err != nil || !slices.Equal(w.repo.dismissed, []domain.ID{shop}) {
		t.Errorf("무시: %v", err)
	}
}

func TestUpcoming(t *testing.T) {
	w := newPlanWorld(t)
	rule := w.rule(w.ruleInput("FREQ=MONTHLY;BYMONTHDAY=20"))
	ended := rule
	ended.ID, ended.NextOn, ended.EndedOn = txID(t), pointer(domain.Date("2026-05-15")), pointer(domain.Date("2026-06-01"))
	won := rule
	won.ID, won.Amount, won.NextOn = txID(t), money.Money{Minor: 8239, Currency: "KRW"}, pointer(domain.Date("2026-06-30"))
	usd := won
	usd.ID, usd.Amount.Currency = txID(t), "USD"
	w.repo.figures = UpcomingFigures{Rules: []RecurringRule{rule, ended, won, usd}, Items: []UpcomingItem{
		{UpcomingPayment: UpcomingPayment{Kind: "card", RefID: txID(t), DueOn: "2026-06-10", Amount: money.Money{Minor: 50000, Currency: "JPY"}}},
		{UpcomingPayment: UpcomingPayment{Kind: "card", RefID: txID(t), DueOn: "2026-06-11", Amount: money.Money{Minor: -300, Currency: "JPY"}}},
		{UpcomingPayment: UpcomingPayment{Kind: "recurring", RefID: txID(t), DueOn: "2026-05-12", Amount: money.Money{Minor: 900, Currency: "JPY"}, BaseJPY: 901}, TransactionID: pointer(txID(t))},
	}}
	items, err := w.plans.Upcoming(t.Context(), userA, "2026-05-11", "2026-06-30")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	bases := map[domain.ID]int64{}
	for _, item := range items {
		got = append(got, string(item.DueOn))
		bases[item.RefID] = item.BaseJPY
	}
	if !slices.Equal(got, []string{"2026-05-12", "2026-05-15", "2026-05-20", "2026-06-10", "2026-06-20", "2026-06-30", "2026-06-30"}) {
		t.Fatalf("예정일 %v", got)
	}
	// 환율이 없는 통화는 0엔이고, 저장한 거래의 엔 금액은 다시 계산하지 않는다.
	if items[0].BaseJPY != 901 || bases[rule.ID] != 980 || bases[won.ID] != 1000 || bases[usd.ID] != 0 {
		t.Errorf("엔 금액 %v", bases)
	}
	for _, period := range [][2]domain.Date{{"2026-06-01", "2026-05-01"}, {"2026-05-32", "2026-06-01"}, {"2026-01-01", "2028-01-01"}} {
		if _, err := w.plans.Upcoming(t.Context(), userA, period[0], period[1]); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%v: %v", period, err)
		}
	}
}

func TestSnapshotJob(t *testing.T) {
	w := newPlanWorld(t)
	w.on("2027-01-03")
	if err := w.run(SnapshotJob); err != nil || w.repo.snapshot != "2027-01-03" {
		t.Fatalf("%s %v", w.repo.snapshot, err)
	}
}

// 상대의 비공개 계정으로 보내는 정기 이체의 금액과 계정은 바꿀 수 없다. 이름과 종료일은 고칠 수 있다.
func TestPatchHiddenTransfer(t *testing.T) {
	w := newPlanWorld(t)
	in := w.ruleInput("FREQ=MONTHLY")
	in.Type, in.CategoryID, in.AccountID, in.ToAccountID = TypeTransfer, nil, w.bank, &w.secret
	rule := w.rule(in)
	rule.ToAccountID = nil // B가 조회하면 비어 있다.
	w.repo.rules[rule.ID] = rule
	for name, patch := range map[string]RecurringRulePatch{
		"금액":     {Amount: &money.Money{Minor: 1, Currency: "JPY"}},
		"보내는 계정": {AccountID: &w.joint},
		"받는 계정":  {ToAccountID: change(w.joint)},
		"자동 확정":  {AutoPost: pointer(true)},
	} {
		patch.Version = 1
		if _, err := w.plans.PatchRecurring(t.Context(), userB, rule.ID, patch); !errors.Is(err, domain.ErrForbidden) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := w.plans.PatchRecurring(t.Context(), userB, rule.ID, RecurringRulePatch{Version: 1, Name: pointer("생활비"), EndedOn: change(domain.Date("2026-05-01"))}); err != nil {
		t.Errorf("이름과 종료일: %v", err)
	}
}

// 분담 구분을 보내지 않은 개인 계정의 정기 지출은 상대에게 보이지 않는다.
func TestPrivateRecurringDefaults(t *testing.T) {
	w := newPlanWorld(t)
	for name, account := range map[string]domain.ID{"비공개": w.secret, "잔액 공개": w.partial} {
		in := w.ruleInput("FREQ=MONTHLY")
		in.AccountID = account
		rule := w.rule(in)
		if err := w.run(RecurringJob); err != nil || rule.Scope != ScopePersonal {
			t.Fatalf("%s: %s %v", name, rule.Scope, err)
		}
		for _, tx := range w.transactions {
			if *tx.RecurringID == rule.ID && tx.Visibility != VisibilityPrivate {
				t.Errorf("%s 계정의 거래가 공개됨", name)
			}
		}
	}
}

func TestPatchToPrivateAccount(t *testing.T) {
	w := newPlanWorld(t)
	rule := w.rule(w.ruleInput("FREQ=MONTHLY"))
	got, err := w.plans.PatchRecurring(t.Context(), userA, rule.ID, RecurringRulePatch{Version: 1, AccountID: &w.secret})
	if err != nil || got.Scope != ScopePersonal {
		t.Fatalf("개인 계정으로 바꾼 규칙 %s %v", got.Scope, err)
	}
	// 공동 지출을 개인 계정으로 내는 경우는 직접 고른다.
	if got, err = w.plans.PatchRecurring(t.Context(), userA, rule.ID, RecurringRulePatch{Version: 2, Scope: pointer(ScopeShared)}); err != nil || got.Scope != ScopeShared {
		t.Fatalf("직접 고른 공동 지출 %s %v", got.Scope, err)
	}
}
