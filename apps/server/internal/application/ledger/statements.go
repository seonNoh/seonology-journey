package ledger

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// statementRecheck은 카드 대금의 예정액이 바뀌었는지 다시 볼 기간이다. 작업을 하루 거르더라도 변경을 놓치지 않는다.
const statementRecheck = 48 * time.Hour

type StatementRepo interface {
	// CardStatements는 출금일이 늦은 순서이다.
	CardStatements(ctx context.Context, userSub string, query StatementQuery) (ports.Page[CardStatement], error)
	// LockCardStatement의 두 번째 값은 상대의 비공개 거래로 낸 카드 대금이면 참이다.
	LockCardStatement(ctx context.Context, userSub string, id domain.ID) (CardStatement, bool, error)
	// SaveCardStatement는 setPayment가 거짓이면 낸 거래의 연결을 바꾸지 않는다.
	SaveCardStatement(ctx context.Context, userSub string, statement CardStatement, setPayment bool, expected int) (CardStatement, error)

	// StatementCards는 마감일과 결제일이 있고 닫지 않은 모든 신용카드이다.
	StatementCards(ctx context.Context) ([]StatementCard, error)
	// LockStatementPeriods는 한 카드의 모든 카드 대금을 잠그고 마감일이 빠른 순서로 반환한다.
	LockStatementPeriods(ctx context.Context, accountID domain.ID) ([]StatementPeriod, error)
	// AddStatementPeriod는 같은 마감일의 카드 대금이 있으면 아무것도 하지 않는다.
	AddStatementPeriod(ctx context.Context, accountID domain.ID, period StatementPeriod) error
	DropStatementPeriod(ctx context.Context, id domain.ID) error
	// LinkStatements는 카드 줄과 할부 회차를 카드 대금에 연결하고, 예정액이 바뀐 카드 대금의 version을 올린다.
	// 카드로 들어온 대금 이체와 할부로 산 거래는 연결하지 않는다. 청구액을 확정했거나 지불한 카드 대금의 연결은 바꾸지 않는다.
	LinkStatements(ctx context.Context, accountID domain.ID, periods []StatementPeriod, changedSince time.Time) error
}

type StatementCard struct {
	AccountID   domain.ID
	ClosingDay  int
	PaymentDay  int
	MonthOffset int
}

// StatementPeriod의 From은 저장하지 않으므로 LockStatementPeriods의 결과에는 비어 있다.
type StatementPeriod struct {
	ID    domain.ID
	From  domain.Date
	End   domain.Date
	DueOn domain.Date
	Fixed bool // 사람이나 명세서가 금액을 확정했거나 지불했다
}

func (p *Plans) ListStatements(ctx context.Context, userSub string, query StatementQuery) (ports.Page[CardStatement], error) {
	if query.From != nil && !query.From.Valid() || query.To != nil && !query.To.Valid() {
		return ports.Page[CardStatement]{}, invalid("날짜")
	}
	return p.Repo.CardStatements(ctx, userSub, query)
}

// PatchStatement는 확정 청구액, 출금일, 낸 거래를 바꾼다. 상태는 이 값으로 정한다.
func (p *Plans) PatchStatement(ctx context.Context, userSub string, id domain.ID, in CardStatementPatch) (CardStatement, error) {
	if in.DueOn != nil && !in.DueOn.Valid() {
		return CardStatement{}, invalid("출금일")
	}
	if in.BilledMinor.Value != nil {
		if _, err := absMinor(*in.BilledMinor.Value); err != nil {
			return CardStatement{}, err
		}
	}
	var saved CardStatement
	err := p.Ledger.Tx.WithinTx(ctx, func(ctx context.Context) error {
		old, hidden, err := p.Repo.LockCardStatement(ctx, userSub, id)
		if err != nil {
			return err
		}
		if err := kit.CheckVersion(old.Version, in.Version); err != nil {
			return err
		}
		if hidden && in.PaymentTransactionID.Set {
			return domain.ErrForbidden // 상대의 비공개 거래로 낸 카드 대금이다.
		}
		next := old
		setValue(&next.DueOn, in.DueOn)
		setPatch(&next.BilledMinor, in.BilledMinor)
		setPatch(&next.PaymentTransactionID, in.PaymentTransactionID)
		if next.DueOn < next.PeriodEnd {
			return invalid("출금일")
		}
		switch {
		case hidden || next.PaymentTransactionID != nil:
			next.State = StatementPaid
		case next.BilledMinor != nil:
			next.State = StatementBilled
		default:
			next.State = StatementOpen
		}
		if !sameValue(old.PaymentTransactionID, next.PaymentTransactionID) {
			if err := p.stmtPayment(ctx, userSub, old, next.PaymentTransactionID); err != nil {
				return err
			}
		}
		saved, err = p.Repo.SaveCardStatement(ctx, userSub, next, in.PaymentTransactionID.Set, old.Version)
		return err
	})
	return saved, err
}

// stmtPayment는 카드 대금을 낸 이체를 확인하고, 낸 거래와 더 이상 아닌 거래에 카드 대금의 식별자를 쓰거나 지운다.
func (p *Plans) stmtPayment(ctx context.Context, userSub string, statement CardStatement, next *domain.ID) error {
	var ids []domain.ID
	for _, id := range []*domain.ID{statement.PaymentTransactionID, next} {
		if id != nil {
			ids = append(ids, *id)
		}
	}
	locked, err := p.Ledger.Transactions.LockTransactions(ctx, userSub, ids)
	if err != nil {
		return err
	}
	locked = slices.DeleteFunc(locked, func(tx Transaction) bool { return tx.DeletedAt != nil })
	if next != nil {
		at := slices.IndexFunc(locked, func(tx Transaction) bool { return tx.ID == *next })
		if at < 0 || locked[at].Type != TypeTransfer || locked[at].Status == StatusVoided ||
			!slices.ContainsFunc(locked[at].Entries, func(e TransactionEntry) bool { return e.AccountID == statement.AccountID && e.AmountMinor > 0 }) {
			return invalid("카드 대금을 낸 거래")
		}
		if linked := locked[at].StatementID; linked != nil && *linked != statement.ID {
			return fmt.Errorf("%w: 다른 카드 대금을 낸 거래", domain.ErrConflict)
		}
	}
	return p.patchLocked(ctx, userSub, locked, func(i int, patch *TransactionPatch) {
		patch.StatementID.Set = true
		if next != nil && locked[i].ID == *next {
			patch.StatementID.Value = &statement.ID
		}
	})
}

// updateStatements는 할부 수수료를 거래로 만들고 카드마다 카드 대금을 갱신한다.
func (p *Plans) updateStatements(ctx context.Context) error {
	failed := []error{p.postInstallmentFees(ctx)}
	cards, err := p.Repo.StatementCards(ctx)
	if err != nil {
		return errors.Join(append(failed, err)...)
	}
	for _, card := range cards {
		failed = append(failed, p.planSkip(ctx, StatementsJob, card.AccountID, p.Ledger.Tx.WithinTx(ctx, func(ctx context.Context) error {
			return p.updateCard(ctx, card)
		})))
	}
	return errors.Join(failed...)
}

func (p *Plans) updateCard(ctx context.Context, card StatementCard) error {
	today := p.today()
	// 카드 대금을 먼저 잠근다. 카드 대금을 고치는 요청도 같은 순서로 잠근다.
	stored, err := p.Repo.LockStatementPeriods(ctx, card.AccountID)
	if err != nil {
		return err
	}
	periods, added, dropped, err := stmtPeriods(card, stored, today)
	if err != nil {
		return err
	}
	for _, id := range dropped {
		if err := p.Repo.DropStatementPeriod(ctx, id); err != nil {
			return err
		}
	}
	for _, period := range added {
		if err := p.Repo.AddStatementPeriod(ctx, card.AccountID, period); err != nil {
			return err
		}
	}
	return p.Repo.LinkStatements(ctx, card.AccountID, periods, p.now().Add(-statementRecheck))
}

// stmtPeriods는 지금 이용 기간과 아직 출금하지 않은 기간을 더한 전체 기간이다. 이미 출금한 지난 기간은 새로 만들지 않는다.
// 마감일의 설정을 바꿔 쓰지 않게 된 기간은 아직 마감하지 않았고 금액을 확정하지 않았을 때만 지운다.
func stmtPeriods(card StatementCard, stored []StatementPeriod, today domain.Date) (periods, added []StatementPeriod, dropped []domain.ID, err error) {
	current := money.CardPeriodEnd(dateTime(today), card.ClosingDay)
	for _, period := range stored {
		if !period.Fixed && period.End >= today && period.End != dateOf(current) {
			dropped = append(dropped, period.ID)
			continue
		}
		periods = append(periods, period)
	}
	for end := current; ; end = money.CardPeriodStart(end, card.ClosingDay).AddDate(0, 0, -1) {
		due := dateOf(money.CardDueOn(end, card.PaymentDay, card.MonthOffset))
		if due < today {
			break
		}
		if slices.ContainsFunc(periods, func(period StatementPeriod) bool { return period.End == dateOf(end) }) {
			continue
		}
		id, err := newID()
		if err != nil {
			return nil, nil, nil, err
		}
		added = append(added, StatementPeriod{ID: id, End: dateOf(end), DueOn: due})
	}
	periods = append(periods, added...)
	slices.SortFunc(periods, func(a, b StatementPeriod) int { return dateTime(a.End).Compare(dateTime(b.End)) })
	for i := range periods {
		periods[i].From = dateOf(stmtStart(dateTime(periods[i].End), card.ClosingDay))
		if i > 0 && periods[i].From <= periods[i-1].End { // 마감일을 바꾼 달에도 기간이 겹치지 않게 한다.
			periods[i].From = addDays(periods[i-1].End, 1)
		}
	}
	return periods, added, dropped, nil
}

// stmtStart는 마감일의 설정을 바꾸기 전에 만든 기간이면 그때의 마감일로 계산한다. 이미 연결한 줄이 빠지지 않게 한다.
func stmtStart(end time.Time, closingDay int) time.Time {
	if !money.CardPeriodEnd(end, closingDay).Equal(end) {
		if closingDay = end.Day(); end.AddDate(0, 0, 1).Day() == 1 {
			closingDay = 31
		}
	}
	return money.CardPeriodStart(end, closingDay)
}
