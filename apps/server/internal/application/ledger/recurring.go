package ledger

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const (
	// RecurringJob은 예정일이 된 정기 지출을 거래로 만든다. 매일 05:00에 실행한다.
	RecurringJob = "ledger.recurring"
	// StatementsJob은 카드 대금을 만들고 카드 줄과 할부 회차를 연결한다. 매일 05:20에 실행한다.
	StatementsJob = "ledger.statements"
	// SnapshotJob은 계정마다 잔액을 기록한다. 매일 05:40에 실행한다.
	SnapshotJob = "ledger.snapshot"

	planNameLimit       = 60
	defaultToleranceBps = 1000
	maxOverdue          = 60 // 한 번의 작업에서 한 규칙이 만드는 밀린 회차의 한도. 나머지는 다음 날 만든다
	suggestionDays      = 800
	planKindRecurring   = "recurring" // UpcomingPayment.Kind. 카드 대금과 할부는 저장소가 card와 installment로 넣는다
)

// Plans는 정기 지출, 카드 대금, 할부, 적립 목표, 잔액 기록이다.
type Plans struct {
	Ledger *Service // 거래는 Writer의 함수로만 바꾼다
	Repo   PlanRepo
	Jobs   kit.JobQueue
	Log    *slog.Logger
	Now    func() time.Time // 시험에서만 바꾼다. nil이면 time.Now이다
}

// PlanRepo는 Plans의 저장소이다. postgres/ledger의 Repository가 구현한다.
// 규칙은 ports.go의 저장소와 같다. 작업만 부르는 함수는 사람을 받지 않고 모든 사람의 자료를 다룬다.
type PlanRepo interface {
	RecurringRepo
	StatementRepo
	InstallmentRepo
	GoalRepo
	SnapshotRepo
	// UpcomingFigures는 from부터 to까지 나갈 금액의 자료를 한 번에 읽는다.
	UpcomingFigures(ctx context.Context, userSub string, from, to domain.Date) (UpcomingFigures, error)
}

type RecurringRepo interface {
	RecurringRules(ctx context.Context, userSub string, query RecurringQuery) (ports.Page[RecurringRule], error)
	RecurringRule(ctx context.Context, userSub string, id domain.ID) (RecurringRule, error)
	LockRecurringRule(ctx context.Context, userSub string, id domain.ID) (RecurringRule, error)
	// SaveRecurringRule은 조회할 때 가린 받는 계정(상대의 비공개 계정)을 지우지 않는다.
	SaveRecurringRule(ctx context.Context, userSub string, rule RecurringRule, expected int) (RecurringRule, error)
	// DueRecurringRules는 예정일이 된 모든 규칙이다.
	DueRecurringRules(ctx context.Context, today domain.Date) ([]PlanTarget, error)
	// RecurringOccurrence는 그 예정일의 거래이다. 휴지통에 있거나 볼 수 없는 거래도 있는 것으로 답한다.
	RecurringOccurrence(ctx context.Context, userSub string, id domain.ID, on domain.Date) (RecurringOccurrence, error)
	// LastRecurringOn은 규칙으로 만든 거래의 마지막 예정일이다. 거래가 없으면 nil이다.
	LastRecurringOn(ctx context.Context, id domain.ID) (*domain.Date, error)
	// RecurringHistory는 후보를 찾을 지난 지출이다. 가게와 통화로 묶고 최근 거래를 먼저 반환한다.
	// 무시한 가게와 이미 정기 지출이 있는 가게는 뺀다.
	RecurringHistory(ctx context.Context, userSub string, since domain.Date) ([]RecurringHistory, error)
	DismissRecurring(ctx context.Context, userSub string, merchantID domain.ID) error
}

// PlanTarget는 작업이 처리할 자료와 그 자료의 주인이다.
type PlanTarget struct {
	ID      domain.ID
	UserSub string
}

// RecurringOccurrence의 TransactionID는 볼 수 있고 휴지통에 없는 거래일 때만 있다.
type RecurringOccurrence struct {
	Exists        bool
	TransactionID *domain.ID
}

type RecurringHistory struct {
	TransactionID domain.ID
	MerchantID    domain.ID
	Name          string
	Amount        money.Money
	BookedOn      domain.Date
}

// UpcomingFigures의 Rules는 다음 예정일이 to 이전인 규칙이다. 나머지는 이미 기간에 맞춘 항목이고 BaseJPY가 비어 있을 수 있다.
type UpcomingFigures struct {
	Rules []RecurringRule
	Items []UpcomingItem
}

var (
	_ PlanUseCases      = (*Plans)(nil)
	_ InstallmentWriter = (*Plans)(nil)
	_ UpcomingReader    = (*Plans)(nil)
)

// JobHandlers는 작업 종류별 처리 함수이다. 완성한 작업만 넣는다. 예약이 켜져 있어 넣는 즉시 실행된다.
func (p *Plans) JobHandlers() map[string]func(context.Context, domain.OutboxJob) error {
	return map[string]func(context.Context, domain.OutboxJob) error{
		RecurringJob:  func(ctx context.Context, _ domain.OutboxJob) error { return p.postRecurring(ctx) },
		StatementsJob: func(ctx context.Context, _ domain.OutboxJob) error { return p.updateStatements(ctx) },
		SnapshotJob:   func(ctx context.Context, _ domain.OutboxJob) error { return p.saveSnapshots(ctx) },
	}
}

func (p *Plans) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func (p *Plans) today() domain.Date { return dateOf(p.now().In(homeLocation)) }

// planSkip은 한 건의 실패가 나머지를 막지 않게 한다. 사람이 고쳐야 하는 값의 오류는 기록만 하고, 다시 실행하면 되는 오류는 반환한다.
func (p *Plans) planSkip(ctx context.Context, job string, id domain.ID, err error) error {
	if err == nil {
		return nil
	}
	if ctx.Err() == nil && (errors.Is(err, domain.ErrValidation) || errors.Is(err, domain.ErrForbidden) || errors.Is(err, domain.ErrNotFound) || errors.Is(err, ErrRateMissing)) {
		if p.Log != nil {
			p.Log.WarnContext(ctx, "가계부 작업에서 한 건을 건너뜀", "job", job, "id", id.String(), "error", err)
		}
		return nil
	}
	return fmt.Errorf("%s %s: %w", job, id, err)
}

func (p *Plans) ListRecurring(ctx context.Context, userSub string, query RecurringQuery) (ports.Page[RecurringRule], error) {
	return p.Repo.RecurringRules(ctx, userSub, query)
}

// planShift는 주말을 옮기는 방향이다.
func planShift(shift HolidayShift) int {
	switch shift {
	case ShiftNext:
		return 1
	case ShiftPrevious:
		return -1
	}
	return 0
}

func planRecurrence(rule RecurringRule) (money.Recurrence, error) {
	r, err := money.ParseRecurrence(rule.RRule, time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC))
	return r, moneyError(err)
}

// planNextOn은 다음 예정일을 저장한다. 종료일을 지나면 비운다. 비어 있으면 끝난 규칙이다.
func planNextOn(rule *RecurringRule, next domain.Date) {
	rule.NextOn = &next
	if rule.EndedOn != nil && next > *rule.EndedOn {
		rule.NextOn = nil
	}
}

// planAdvance은 다음 예정일을 한 주기 뒤로 옮긴다.
func planAdvance(rule *RecurringRule) error {
	r, err := planRecurrence(*rule)
	if err != nil || rule.NextOn == nil {
		return err
	}
	step := planShift(rule.HolidayShift)
	planNextOn(rule, dateOf(money.ShiftWeekend(r.Next(r.Unshift(dateTime(*rule.NextOn), step)), step)))
	return nil
}

func (p *Plans) CreateRecurring(ctx context.Context, userSub string, in RecurringRuleInput) (RecurringRule, error) {
	rule := RecurringRule{ID: in.ID, Name: in.Name, Type: in.Type, RRule: in.RRule, Timezone: valueOr(in.Timezone, homeZone), AccountID: in.AccountID,
		ToAccountID: in.ToAccountID, CategoryID: in.CategoryID, MerchantID: in.MerchantID, Amount: in.Amount,
		ToleranceBps: valueOr(in.ToleranceBps, defaultToleranceBps), HolidayShift: valueOr(in.HolidayShift, ShiftNone),
		Scope: valueOr(in.Scope, ScopeShared), AutoPost: valueOr(in.AutoPost, false), CreatedBy: userSub}
	if !in.ID.Valid() {
		return rule, invalid("정기 지출 식별자")
	}
	ids, err := uniqueIDs(in.LinkTransactions, maxBatch)
	if err != nil {
		return rule, err
	}
	var saved RecurringRule
	err = p.Ledger.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if in.Scope == nil {
			if err := p.planPersonal(ctx, userSub, &rule); err != nil {
				return err
			}
		}
		if err := p.checkRecurring(ctx, userSub, &rule, true); err != nil {
			return err
		}
		if rule.MerchantID != nil {
			if _, err := p.Ledger.Merchants.Merchant(ctx, userSub, *rule.MerchantID); errors.Is(err, domain.ErrNotFound) {
				return invalid("가게")
			} else if err != nil {
				return err
			}
		}
		var linked []Transaction
		if len(ids) > 0 {
			if linked, err = p.Ledger.Transactions.LockTransactions(ctx, userSub, ids); err != nil {
				return err
			}
			if len(linked) != len(ids) {
				return invalid("묶을 거래")
			}
		}
		dues, err := planFirst(&rule, linked, p.today())
		if err != nil {
			return err
		}
		if saved, err = p.Repo.SaveRecurringRule(ctx, userSub, rule, 0); err != nil || len(linked) == 0 {
			return err
		}
		if err := p.patchLocked(ctx, userSub, linked, func(i int, patch *TransactionPatch) {
			patch.RecurringID = ports.PatchField[domain.ID]{Set: true, Value: &rule.ID}
			patch.RecurringOn = ports.PatchField[domain.Date]{Set: true, Value: &dues[i]}
		}); err != nil {
			return err
		}
		saved, err = p.Repo.RecurringRule(ctx, userSub, rule.ID) // 묶은 거래의 금액이 LastAmount이다.
		return err
	})
	return saved, err
}

// planPersonal은 분담 구분을 보내지 않은 개인 계정의 규칙을 개인 지출로 둔다. 거래가 공동 거래로 상대에게 보이지 않게 한다.
func (p *Plans) planPersonal(ctx context.Context, userSub string, rule *RecurringRule) error {
	accounts, err := p.Ledger.Accounts.AccountsByID(ctx, userSub, []domain.ID{rule.AccountID})
	if account, ok := accounts[rule.AccountID]; ok && account.Visibility != VisibilityShared {
		rule.Scope = ScopePersonal
	}
	return err
}

// planFirst는 묶은 거래마다 예정일을 정하고 규칙의 다음 예정일을 넣는다. 지난 회차는 새로 만들지 않는다.
func planFirst(rule *RecurringRule, linked []Transaction, today domain.Date) ([]domain.Date, error) {
	anchor := dateTime(today)
	for i, tx := range linked {
		if tx.DeletedAt != nil || tx.Status == StatusVoided || tx.Type != rule.Type || tx.RecurringID != nil {
			return nil, invalid("묶을 거래")
		}
		if on := dateTime(tx.BookedOn); i == 0 || on.After(anchor) {
			anchor = on
		}
	}
	r, err := money.ParseRecurrence(rule.RRule, anchor)
	if err != nil {
		return nil, moneyError(err)
	}
	rule.RRule = r.String()
	step := planShift(rule.HolidayShift)
	dues := make([]domain.Date, len(linked))
	var last time.Time
	for i, tx := range linked {
		on := r.Nearest(dateTime(tx.BookedOn))
		dues[i] = dateOf(money.ShiftWeekend(on, step))
		if slices.Contains(dues[:i], dues[i]) {
			if dues[i] = tx.BookedOn; slices.Contains(dues[:i], dues[i]) {
				return nil, invalid("같은 날짜에 묶을 거래")
			}
		}
		if on.After(last) {
			last = on
		}
	}
	next := r.First(dateTime(today))
	if len(linked) > 0 {
		next = r.Next(last)
	}
	for due := money.ShiftWeekend(next, step); dateOf(due) < today || slices.Contains(dues, dateOf(due)); due = money.ShiftWeekend(next, step) {
		next = r.Next(next)
	}
	planNextOn(rule, dateOf(money.ShiftWeekend(next, step)))
	return dues, nil
}

// patchLocked는 잠근 거래를 함께 고친다. 계정의 잠금 순서가 엇갈리지 않도록 계정은 마지막에 한 번만 갱신한다.
func (p *Plans) patchLocked(ctx context.Context, userSub string, locked []Transaction, edit func(int, *TransactionPatch)) error {
	var touched []domain.ID
	for i, tx := range locked {
		patch := TransactionPatch{Version: tx.Version}
		edit(i, &patch)
		_, accounts, err := p.Ledger.apply(ctx, userSub, tx, patch)
		if err != nil {
			return err
		}
		touched = append(touched, accounts...)
	}
	return p.Ledger.Accounts.TouchAccounts(ctx, userSub, touched)
}

// checkRecurring은 저장할 규칙을 확인한다. 받는 계정이 상대의 비공개 계정이면 보이지 않으므로 바꿀 때만 확인한다.
func (p *Plans) checkRecurring(ctx context.Context, userSub string, rule *RecurringRule, newTarget bool) error {
	var err error
	if rule.Name, err = text(rule.Name, "정기 지출 이름", planNameLimit); err != nil {
		return err
	}
	if _, err := money.CurrencyExponent(rule.Amount.Currency); err != nil {
		return moneyError(err)
	}
	location, err := time.LoadLocation(rule.Timezone)
	switch {
	case err != nil || rule.Timezone == "" || location == time.Local:
		return invalid("시간대")
	case rule.Type != TypeExpense && rule.Type != TypeIncome && rule.Type != TypeTransfer:
		return invalid("정기 지출 종류")
	case rule.Amount.Minor < 0 || rule.Amount.Minor > maxMinor:
		return invalid("금액")
	case rule.ToleranceBps < 0 || rule.ToleranceBps > fullBps:
		return invalid("허용 오차")
	case rule.HolidayShift != ShiftNone && rule.HolidayShift != ShiftNext && rule.HolidayShift != ShiftPrevious:
		return invalid("주말 처리")
	case !validScope(&rule.Scope):
		return invalid("분담 구분")
	case rule.EndedOn != nil && !rule.EndedOn.Valid():
		return invalid("종료일")
	case rule.Type != TypeTransfer && rule.ToAccountID != nil:
		return invalid("받는 계정")
	case rule.Type == TypeTransfer && newTarget && (rule.ToAccountID == nil || *rule.ToAccountID == rule.AccountID):
		return invalid("받는 계정")
	case rule.Type == TypeTransfer && rule.CategoryID != nil:
		return invalid("분류")
	}
	ids := []domain.ID{rule.AccountID}
	if rule.ToAccountID != nil {
		ids = append(ids, *rule.ToAccountID)
	}
	accounts, err := p.Ledger.Accounts.AccountsByID(ctx, userSub, ids)
	if err != nil {
		return err
	}
	// 상대가 잔액만 공개한 계정이면 만든 사람도 규칙을 볼 수 없게 된다.
	account, ok := accounts[rule.AccountID]
	if !ok || !account.ownedBy(userSub) || account.ClosedAt != nil {
		return invalid("계정")
	}
	if rule.Type == TypeTransfer && (account.Currency != rule.Amount.Currency || account.PointRate != nil) {
		return invalid("정기 이체의 통화") // 통화가 다르면 보낸 금액과 받은 금액을 모두 알아야 한다.
	}
	if rule.ToAccountID != nil {
		target, ok := accounts[*rule.ToAccountID]
		if !ok || target.ClosedAt != nil {
			return invalid("받는 계정")
		}
		if target.Currency != rule.Amount.Currency || target.PointRate != nil {
			return invalid("정기 이체의 통화")
		}
	}
	if rule.CategoryID == nil {
		return nil
	}
	categories, err := p.Ledger.Categories.CategoriesByID(ctx, userSub, []domain.ID{*rule.CategoryID})
	if err != nil {
		return err
	}
	if category, ok := categories[*rule.CategoryID]; !ok || !matchesFlow(rule.Type, category.Flow) {
		return invalid("분류")
	}
	return nil
}

func (p *Plans) PatchRecurring(ctx context.Context, userSub string, id domain.ID, in RecurringRulePatch) (RecurringRule, error) {
	var saved RecurringRule
	err := p.Ledger.Tx.WithinTx(ctx, func(ctx context.Context) error {
		old, err := p.Repo.LockRecurringRule(ctx, userSub, id)
		if err != nil {
			return err
		}
		if err := kit.CheckVersion(old.Version, in.Version); err != nil {
			return err
		}
		// 받는 계정이 없는 이체는 상대의 비공개 계정으로 보내는 이체이다. 거래와 같이 금액과 계정을 바꿀 수 없다.
		if old.Type == TypeTransfer && old.ToAccountID == nil && (in.Amount != nil || in.AccountID != nil || in.ToAccountID.Set || in.AutoPost != nil) {
			return domain.ErrForbidden
		}
		rule := old
		setValue(&rule.Name, in.Name)
		setValue(&rule.RRule, in.RRule)
		setValue(&rule.AccountID, in.AccountID)
		setPatch(&rule.ToAccountID, in.ToAccountID)
		setPatch(&rule.CategoryID, in.CategoryID)
		setValue(&rule.Amount, in.Amount)
		setValue(&rule.ToleranceBps, in.ToleranceBps)
		setValue(&rule.HolidayShift, in.HolidayShift)
		setValue(&rule.Scope, in.Scope)
		setValue(&rule.AutoPost, in.AutoPost)
		setPatch(&rule.EndedOn, in.EndedOn)
		if in.Scope == nil && rule.AccountID != old.AccountID {
			if err := p.planPersonal(ctx, userSub, &rule); err != nil {
				return err
			}
		}
		if in.Name != nil || in.AccountID != nil || in.ToAccountID.Set || in.CategoryID.Set || in.Amount != nil || in.ToleranceBps != nil ||
			in.HolidayShift != nil || in.Scope != nil {
			if err := p.checkRecurring(ctx, userSub, &rule, in.ToAccountID.Set || in.AccountID != nil && rule.ToAccountID != nil); err != nil {
				return err
			}
		} else if rule.EndedOn != nil && !rule.EndedOn.Valid() { // 계정을 닫은 뒤에도 규칙을 끝낼 수 있어야 한다.
			return invalid("종료일")
		}
		if in.RRule != nil || rule.HolidayShift != old.HolidayShift || in.EndedOn.Set {
			if err := p.reschedule(ctx, &rule, old); err != nil {
				return err
			}
		}
		saved, err = p.Repo.SaveRecurringRule(ctx, userSub, rule, old.Version)
		return err
	})
	return saved, err
}

// reschedule은 바꾼 규칙으로 다음 예정일을 다시 정한다. 이미 만든 회차나 지난 날짜로 돌아가지 않는다.
func (p *Plans) reschedule(ctx context.Context, rule *RecurringRule, old RecurringRule) error {
	if rule.RRule == old.RRule && rule.HolidayShift == old.HolidayShift && old.NextOn != nil { // 종료일만 바꿨다.
		planNextOn(rule, *old.NextOn)
		return nil
	}
	last, err := p.Repo.LastRecurringOn(ctx, rule.ID)
	if err != nil {
		return err
	}
	before, err := planRecurrence(old)
	if err != nil {
		return err
	}
	today := p.today()
	from := today
	if last != nil && *last >= from {
		from = addDays(*last, 1)
	}
	anchor := dateTime(from)
	if old.NextOn != nil {
		anchor = before.Unshift(dateTime(*old.NextOn), planShift(old.HolidayShift))
	}
	r, err := money.ParseRecurrence(rule.RRule, anchor)
	if err != nil {
		return moneyError(err)
	}
	rule.RRule = r.String()
	next := r.First(dateTime(from))
	if r.Freq == before.Freq { // 두 달마다 나가는 지출의 순서를 유지한다.
		if old.NextOn != nil {
			next = r.In(anchor)
		} else if last != nil {
			next = r.Next(before.Unshift(dateTime(*last), planShift(old.HolidayShift)))
		}
	}
	step := planShift(rule.HolidayShift)
	for dateOf(money.ShiftWeekend(next, step)) < from {
		next = r.Next(next)
	}
	planNextOn(rule, dateOf(money.ShiftWeekend(next, step)))
	return nil
}

// planOccurrence는 한 회차의 거래이다. 날짜는 규칙의 시간대로 낮 12시이다.
func planOccurrence(rule RecurringRule, due domain.Date, amount *money.Money, paidOn *domain.Date) (TransactionInput, error) {
	at, err := planOccurrenceTime(rule, valueOr(paidOn, due))
	if err != nil {
		return TransactionInput{}, err
	}
	id, err := newID()
	if err != nil {
		return TransactionInput{}, err
	}
	status, review := StatusPending, ReviewAuto
	if rule.AutoPost {
		status = StatusPosted
	}
	in := TransactionInput{ID: id, Type: rule.Type, Status: &status, ReviewState: &review, OccurredAt: at, OccurredTZ: rule.Timezone,
		Total: valueOr(amount, rule.Amount), Scope: &rule.Scope, RecurringID: &rule.ID, RecurringOn: &due}
	if rule.Type == TypeTransfer {
		if rule.ToAccountID == nil {
			return in, invalid("받는 계정")
		}
		in.Entries = planTransfer(rule, in.Total)
		return in, nil
	}
	in.AccountID, in.CategoryID, in.MerchantID = &rule.AccountID, rule.CategoryID, rule.MerchantID
	if in.MerchantID == nil {
		in.MerchantName = &rule.Name
	}
	return in, nil
}

func planTransfer(rule RecurringRule, amount money.Money) []EntryInput {
	return []EntryInput{{AccountID: rule.AccountID, AmountMinor: -amount.Minor}, {AccountID: *rule.ToAccountID, AmountMinor: amount.Minor}}
}

func planOccurrenceTime(rule RecurringRule, on domain.Date) (time.Time, error) {
	location, err := time.LoadLocation(rule.Timezone)
	if err != nil {
		return time.Time{}, invalid("시간대")
	}
	day, err := time.ParseInLocation(time.DateOnly, string(on), location)
	if err != nil {
		return time.Time{}, invalid("날짜")
	}
	return time.Date(day.Year(), day.Month(), day.Day(), 12, 0, 0, 0, location), nil
}

// postRecurring은 예정일이 된 규칙의 거래를 만든다. 한 규칙이 실패해도 나머지를 계속 처리한다.
func (p *Plans) postRecurring(ctx context.Context) error {
	today := p.today()
	due, err := p.Repo.DueRecurringRules(ctx, today)
	if err != nil {
		return err
	}
	var failed []error
	for _, rule := range due {
		failed = append(failed, p.planSkip(ctx, RecurringJob, rule.ID, p.postRule(ctx, rule, today)))
	}
	return errors.Join(failed...)
}

// postRule은 회차마다 트랜잭션을 따로 연다. 거래의 저장과 다음 예정일의 변경은 함께 끝나거나 함께 취소된다.
func (p *Plans) postRule(ctx context.Context, due PlanTarget, today domain.Date) error {
	for range maxOverdue {
		rule, err := p.Repo.RecurringRule(ctx, due.UserSub, due.ID)
		if err != nil {
			return err
		}
		if rule.NextOn == nil || *rule.NextOn > today {
			return nil
		}
		in, err := planOccurrence(rule, *rule.NextOn, nil, nil)
		if err != nil {
			return err
		}
		if err := p.Ledger.PrepareCreate(ctx, due.UserSub, in); err != nil { // 외부 환율은 트랜잭션을 열기 전에 받는다.
			return err
		}
		if err := p.Ledger.Tx.WithinTx(ctx, func(ctx context.Context) error {
			rule, err := p.Repo.LockRecurringRule(ctx, due.UserSub, due.ID)
			if err != nil || rule.NextOn == nil || *rule.NextOn > today {
				return err
			}
			made, err := p.Repo.RecurringOccurrence(ctx, due.UserSub, due.ID, *rule.NextOn)
			if err != nil {
				return err
			}
			if !made.Exists {
				in, err := planOccurrence(rule, *rule.NextOn, nil, nil)
				if err != nil {
					return err
				}
				if _, err := p.Ledger.CreateTransaction(ctx, due.UserSub, in); err != nil {
					return err
				}
			}
			expected := rule.Version
			if err := planAdvance(&rule); err != nil {
				return err
			}
			_, err = p.Repo.SaveRecurringRule(ctx, due.UserSub, rule, expected)
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}

// PrepareOccurrence는 확정할 회차의 환율을 미리 받는다. 외부 서비스를 부르므로 트랜잭션을 열기 전에 실행한다.
func (p *Plans) PrepareOccurrence(ctx context.Context, userSub string, id domain.ID, in OccurrenceInput) error {
	if in.Action != OccurrenceConfirm || !in.DueOn.Valid() {
		return nil
	}
	rule, err := p.Repo.RecurringRule(ctx, userSub, id)
	if errors.Is(err, domain.ErrNotFound) {
		return nil // 다시 보낸 요청은 저장된 응답을 받아야 한다.
	}
	if err != nil {
		return err
	}
	made, err := planOccurrence(rule, in.DueOn, in.Amount, in.PaidOn)
	if errors.Is(err, domain.ErrValidation) {
		return nil // 같은 오류를 ResolveOccurrence가 답한다.
	} else if err != nil {
		return err
	}
	return p.Ledger.PrepareCreate(ctx, userSub, made)
}

func (p *Plans) ResolveOccurrence(ctx context.Context, userSub string, id domain.ID, in OccurrenceInput) (Occurrence, error) {
	if in.Action != OccurrenceConfirm && in.Action != OccurrenceSkip {
		return Occurrence{}, invalid("처리 방법")
	}
	if !in.DueOn.Valid() || in.PaidOn != nil && !in.PaidOn.Valid() {
		return Occurrence{}, invalid("날짜")
	}
	var result Occurrence
	err := p.Ledger.Tx.WithinTx(ctx, func(ctx context.Context) error {
		result = Occurrence{}
		rule, err := p.Repo.LockRecurringRule(ctx, userSub, id)
		if err != nil {
			return err
		}
		if err := kit.CheckVersion(rule.Version, in.Version); err != nil {
			return err
		}
		if in.Amount != nil && in.Amount.Currency != rule.Amount.Currency {
			return invalid("통화")
		}
		made, err := p.Repo.RecurringOccurrence(ctx, userSub, id, in.DueOn)
		if err != nil {
			return err
		}
		expected, isNext := rule.Version, rule.NextOn != nil && *rule.NextOn == in.DueOn
		switch {
		case made.TransactionID != nil:
			if result.Transaction, err = p.resolvePending(ctx, userSub, rule, *made.TransactionID, in); err != nil {
				return err
			}
		case made.Exists:
			return fmt.Errorf("%w: 이미 처리한 회차", domain.ErrConflict)
		case !isNext && (rule.NextOn == nil || in.DueOn < *rule.NextOn):
			return fmt.Errorf("%w: 이미 처리한 회차", domain.ErrConflict)
		case !isNext:
			return invalid("예정일")
		case in.Action == OccurrenceConfirm:
			input, err := planOccurrence(rule, in.DueOn, in.Amount, in.PaidOn)
			if err != nil {
				return err
			}
			status, review := StatusPosted, ReviewConfirmed
			input.Status, input.ReviewState = &status, &review
			tx, err := p.Ledger.CreateTransaction(ctx, userSub, input)
			if err != nil {
				return err
			}
			result.Transaction = &tx
		}
		if isNext {
			if err := planAdvance(&rule); err != nil {
				return err
			}
		}
		// 예정일이 그대로여도 최근 금액이 바뀌었으므로 version을 올린다.
		result.Rule, err = p.Repo.SaveRecurringRule(ctx, userSub, rule, expected)
		return err
	})
	return result, err
}

// resolvePending은 작업이 만들어 둔 거래를 확정하거나 취소한다. 사람이 이미 확정하거나 취소한 거래는 바꾸지 않는다.
func (p *Plans) resolvePending(ctx context.Context, userSub string, rule RecurringRule, id domain.ID, in OccurrenceInput) (*Transaction, error) {
	tx, err := p.Ledger.lockTransaction(ctx, userSub, id)
	if err != nil {
		return nil, err
	}
	if tx.Status != StatusPending {
		return nil, fmt.Errorf("%w: 이미 처리한 회차", domain.ErrConflict)
	}
	status, review := StatusPosted, ReviewConfirmed
	patch := TransactionPatch{Version: tx.Version, Status: &status, ReviewState: &review}
	if in.Action == OccurrenceSkip {
		status = StatusVoided
		_, err := p.Ledger.Patch(ctx, userSub, id, patch)
		return nil, err
	}
	if in.Amount != nil && *in.Amount != tx.Total {
		patch.Total = in.Amount
		if tx.Type == TypeTransfer {
			if rule.ToAccountID == nil {
				return nil, domain.ErrForbidden // 상대의 비공개 계정으로 보낸 금액은 바꿀 수 없다.
			}
			entries := planTransfer(rule, *in.Amount)
			patch.Entries = &entries
		}
	}
	if in.PaidOn != nil {
		at, err := planOccurrenceTime(rule, *in.PaidOn)
		if err != nil {
			return nil, err
		}
		patch.OccurredAt, patch.OccurredTZ = &at, &rule.Timezone
	}
	saved, err := p.Ledger.Patch(ctx, userSub, id, patch)
	return &saved, err
}

// ListSuggestions는 같은 가게에 비슷한 금액이 일정한 간격으로 3회 이상 나간 지출을 찾는다.
func (p *Plans) ListSuggestions(ctx context.Context, userSub string) ([]RecurringSuggestion, error) {
	today := p.today()
	history, err := p.Repo.RecurringHistory(ctx, userSub, addDays(today, -suggestionDays))
	if err != nil {
		return nil, err
	}
	return planSuggestions(history, today), nil
}

func planSuggestions(history []RecurringHistory, today domain.Date) []RecurringSuggestion {
	suggestions := []RecurringSuggestion{}
	for len(history) > 0 {
		first := history[0]
		size := slices.IndexFunc(history, func(row RecurringHistory) bool {
			return row.MerchantID != first.MerchantID || row.Amount.Currency != first.Amount.Currency
		})
		if size < 0 {
			size = len(history)
		}
		group := history[:size]
		history = history[size:]
		payments := make([]money.PastPayment, len(group))
		for i, row := range group {
			payments[i] = money.PastPayment{On: dateTime(row.BookedOn), Minor: row.Amount.Minor}
		}
		recurrence, run, ok := money.FindRecurrence(payments, dateTime(today))
		// 무시하기가 가게 단위이므로 한 가게에는 후보도 하나만 보낸다.
		if !ok || slices.ContainsFunc(suggestions, func(s RecurringSuggestion) bool { return s.MerchantID == first.MerchantID }) {
			continue
		}
		suggestion := RecurringSuggestion{MerchantID: first.MerchantID, Name: first.Name, Amount: group[run[0]].Amount, RRule: recurrence.String()}
		for _, i := range slices.Backward(run) {
			suggestion.TransactionIDs = append(suggestion.TransactionIDs, group[i].TransactionID)
		}
		suggestions = append(suggestions, suggestion)
	}
	slices.SortStableFunc(suggestions, func(a, b RecurringSuggestion) int { return strings.Compare(a.Name, b.Name) })
	return suggestions
}

func (p *Plans) DismissSuggestion(ctx context.Context, userSub string, merchantID domain.ID) error {
	if _, err := p.Ledger.Merchants.Merchant(ctx, userSub, merchantID); err != nil {
		return err
	}
	return p.Repo.DismissRecurring(ctx, userSub, merchantID)
}

// Upcoming의 AccountID는 카드 대금과 할부이면 카드 계정이다. 돈이 나가는 계정은 그 계정의 SettleAccountID이다.
func (p *Plans) Upcoming(ctx context.Context, userSub string, from, to domain.Date) ([]UpcomingItem, error) {
	if !from.Valid() || !to.Valid() || from > to || daysBetween(from, to) > 400 {
		return nil, invalid("기간")
	}
	figures, err := p.Repo.UpcomingFigures(ctx, userSub, from, to)
	if err != nil {
		return nil, err
	}
	items := figures.Items
	for _, rule := range figures.Rules {
		planned, err := planItems(rule, from, to)
		if err != nil {
			return nil, err
		}
		items = append(items, planned...)
	}
	items = slices.DeleteFunc(items, func(item UpcomingItem) bool { return item.Amount.Minor <= 0 }) // 환불이 더 많은 카드 대금은 나가지 않는다.
	currencies := make([]string, len(items))
	for i, item := range items {
		currencies[i] = item.Amount.Currency
	}
	rates, err := p.Ledger.ratesOn(ctx, p.today(), currencies)
	if err != nil {
		return nil, err
	}
	for i := range items {
		if items[i].TransactionID != nil {
			continue // 저장한 거래의 엔 금액을 그대로 쓴다.
		}
		// 환율이 없는 통화는 0엔으로 둔다. 한 건 때문에 가계 현황 전체가 실패하지 않아야 한다.
		if items[i].BaseJPY, err = rates.toJPY(items[i].Amount, 0); err != nil && !errors.Is(err, ErrRateMissing) {
			return nil, err
		}
	}
	slices.SortStableFunc(items, func(a, b UpcomingItem) int {
		if order := strings.Compare(string(a.DueOn), string(b.DueOn)); order != 0 {
			return order
		}
		return slices.Compare(a.RefID[:], b.RefID[:])
	})
	return items, nil
}

// planItems는 아직 거래를 만들지 않은 회차이다.
func planItems(rule RecurringRule, from, to domain.Date) ([]UpcomingItem, error) {
	var items []UpcomingItem
	for rule.NextOn != nil && *rule.NextOn <= to {
		if *rule.NextOn >= from {
			items = append(items, UpcomingItem{UpcomingPayment: UpcomingPayment{Kind: planKindRecurring, RefID: rule.ID, Name: rule.Name, DueOn: *rule.NextOn,
				Amount: rule.Amount, Estimated: true}, AccountID: rule.AccountID, Type: rule.Type, Scope: rule.Scope})
		}
		if err := planAdvance(&rule); err != nil {
			return nil, err
		}
	}
	return items, nil
}
