package ledger

import (
	"context"
	"errors"
	"math/big"
	"slices"
	"strconv"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/notices"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const (
	receiptWait = 24 * time.Hour // 결제 알림 뒤에 영수증을 기다리는 시간
	// cancelWait는 취소 알림을 더 기다리는 시간이다. 원래 결제의 거래가 먼저 만들어진 뒤에 찾는다.
	cancelWait = 10 * time.Minute
	// retryMargin은 DB와 서버의 시계 차이이다. 예약한 작업이 기한 전에 실행되면 다시 등록할 수 없다.
	retryMargin = time.Minute
)

// 여행 기간이어도 여행에 연결하지 않는 분류이다.
var tripExcluded = []string{"telecom", "insurance", "home.rent"}

// TargetQuery는 후보 거래의 조건이다. 날짜는 booked_on이며 둘 다 포함한다.
type TargetQuery struct {
	Type   TransactionType
	Amount *money.Money // nil이면 금액을 보지 않는다
	Local  *money.Money // 명세서에 적힌 현지 금액
	// AccountID와 Sign으로 PaymentTarget.Account를 정한다. Sign이 0이 아니면 그 계정에서 늘거나 줄어든 금액까지 같아야 한다.
	AccountID *domain.ID
	Sign      int
	From, To  domain.Date
	// Estimates가 참이면 외화의 추정 금액이 5% 이내인 거래도 찾는다.
	Estimates bool
	// Source가 있으면 같은 경로의 결제가 이미 붙은 거래를 뺀다. 한 경로는 같은 결제를 한 번만 알린다.
	Source  CaptureSource
	Exclude *domain.ID
}

// PaymentTarget은 점수를 계산할 거래이다.
type PaymentTarget struct {
	TransactionID domain.ID
	OccurredAt    time.Time
	Timed         bool // 시각을 모르는 결제만으로 만든 거래이면 거짓이다
	BookedOn      domain.Date
	Total         money.Money
	MerchantName  *string
	MerchantKo    *string
	// Last4와 Account에는 상대가 볼 수 없는 계정을 쓰지 않는다. 공동 거래에 쓴 비공개 계정은 내 계정이어도 뺀다.
	Last4     *string
	Account   bool
	Estimated bool // 금액과 통화가 그대로 같지는 않다
}

// open은 아직 사람이나 서버가 처리하지 않은 결제이다.
func (c StoredCapture) open() bool { return c.State == CaptureNew || c.State == CaptureWaiting }

func (c StoredCapture) cancels() bool { return c.Kind == CaptureCancel || c.Kind == CaptureCorrection }

func (c StoredCapture) moves() bool { return c.Kind == CaptureCharge || c.Kind == CaptureTransfer }

// date는 결제의 현지 날짜이다. 모르면 빈 값이다.
func (c StoredCapture) date() domain.Date {
	if c.OccurredAt == nil {
		return valueOr(c.OccurredOn, "")
	}
	zone, err := time.LoadLocation(c.OccurredTZ)
	if err != nil {
		zone = homeLocation
	}
	return domain.Date(c.OccurredAt.In(zone).Format(time.DateOnly))
}

// time은 거래에 저장할 시각이다. 시각을 모르면 그날 정오로 저장해 현지 날짜가 바뀌지 않게 한다.
func (c StoredCapture) time() (time.Time, error) {
	if c.OccurredAt != nil {
		return *c.OccurredAt, nil
	}
	zone, err := time.LoadLocation(c.OccurredTZ)
	if err != nil {
		return time.Time{}, invalid("시간대")
	}
	day, err := time.ParseInLocation(time.DateOnly, string(valueOr(c.OccurredOn, "")), zone)
	if err != nil {
		return time.Time{}, invalid("날짜")
	}
	return day.Add(12 * time.Hour), nil
}

func (c StoredCapture) paid() bool { return c.Amount != nil && c.Amount.Minor > 0 }

func (c StoredCapture) local() *money.Money {
	if c.Detail.LocalMinor == nil || *c.Detail.LocalMinor <= 0 || c.Detail.LocalCode == "" || c.Amount != nil && c.Detail.LocalCode == c.Amount.Currency {
		return nil
	}
	return &money.Money{Minor: *c.Detail.LocalMinor, Currency: c.Detail.LocalCode}
}

// deadline은 영수증이나 원래 결제를 기다리는 기한이다. 명세서와 교통카드는 더 기다려도 새로운 근거가 오지 않으므로 바로 처리한다.
// 그때는 DB의 시각(CreatedAt)과 비교하지 않는다. 서버의 시계가 조금 늦으면 1분을 더 기다리게 된다.
func (c StoredCapture) deadline() time.Time {
	switch {
	case c.Source != CaptureNotification && c.Source != CaptureEmail:
		return time.Time{}
	case c.cancels():
		return c.CreatedAt.Add(receiptWait + cancelWait)
	}
	return c.CreatedAt.Add(receiptWait)
}

// draftID는 결제로 만드는 거래의 ID이다. 마지막 바이트만 결제와 다르므로 어느 결제로 만든 거래인지 알 수 있다.
func draftID(capture StoredCapture) domain.ID {
	id := capture.ID
	id[len(id)-1] ^= byte(capture.Version)
	return id
}

func madeFrom(transaction, capture domain.ID) bool {
	last := len(capture) - 1
	return slices.Equal(transaction[:last], capture[:last])
}

// MadeFromCapture는 붙어 있는 결제로 만든 거래인지 확인한다.
func MadeFromCapture(tx Transaction) bool {
	return slices.ContainsFunc(tx.CaptureIDs, func(id domain.ID) bool { return madeFrom(tx.ID, id) })
}

// disposable은 이 결제로 만들었고 다른 자료가 붙지 않은 거래이다. 결제를 다른 거래에 붙이면 지워야 같은 결제를 두 번 세지 않는다.
func disposable(tx *Transaction, capture StoredCapture) bool {
	return tx != nil && tx.DeletedAt == nil && madeFrom(tx.ID, capture.ID) && len(tx.ReceiptIDs) == 0 &&
		!slices.ContainsFunc(tx.CaptureIDs, func(id domain.ID) bool { return id != capture.ID })
}

// untouched는 자동 처리가 바꿔도 되는 거래이다. 사람이 확인한 거래의 값은 추정 금액만 바꾼다.
func untouched(tx Transaction) bool {
	return tx.ReviewState != ReviewConfirmed || tx.Status == StatusPending
}

// TransactionSaved는 금액이 같은 대기 결제의 CaptureMatchJob을 등록한다. Service.TransactionSaved에 넣는다.
func (c *Captures) TransactionSaved(ctx context.Context, _ string, saved Transaction) error {
	if saved.Type == TypeOpening || saved.Type == TypeAdjustment {
		return nil
	}
	waiting, err := c.Repo.WaitingFor(ctx, saved)
	if err != nil {
		return err
	}
	for _, capture := range waiting {
		if saved.Version == 1 && madeFrom(saved.ID, capture.ID) {
			continue // 지금 이 결제로 거래를 만드는 중이다
		}
		if err := c.enqueue(ctx, capture, saved.ID.String()+":"+strconv.Itoa(saved.Version), time.Time{}); err != nil {
			return err
		}
	}
	return nil
}

// MatchCapture는 결제를 거래와 연결하고, 연결할 거래가 없으면 기다리거나 거래 초안을 만든다.
//
// 잠금은 결제, 금액, 거래(ID 오름차순), 계정 순서로 얻는다.
func (c *Captures) MatchCapture(ctx context.Context, userSub string, id domain.ID) error {
	if err := c.PrepareResolve(ctx, userSub, id, CaptureResolution{}); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil
		}
		return err
	}
	return c.Ledger.Tx.WithinTx(ctx, func(ctx context.Context) error {
		capture, err := c.Repo.LockCapture(ctx, userSub, id)
		if errors.Is(err, domain.ErrNotFound) {
			return nil
		}
		if err != nil || !capture.open() {
			return err
		}
		if capture.LinkedID != nil {
			return c.settle(ctx, userSub, capture)
		}
		if capture.date() == "" || !capture.paid() {
			return c.review(ctx, userSub, capture) // 금액이나 날짜를 읽지 못했다. 사람이 직접 입력한다
		}
		if capture.AccountID == nil {
			if capture.AccountID, err = c.accountOf(ctx, userSub, capture); err != nil {
				return err
			}
		}
		lock := *capture.Amount
		if local := capture.local(); local != nil {
			lock = *local
		}
		if err := c.Repo.LockAmount(ctx, lock); err != nil {
			return err
		}
		targets, decision, err := c.decide(ctx, userSub, capture)
		if err != nil {
			return err
		}
		if decision.Link != nil {
			done, err := c.linkAuto(ctx, userSub, capture, targets, *decision.Link)
			if err != nil || done {
				return err
			}
		}
		if deadline := capture.deadline(); c.now().Before(deadline) {
			if capture.State != CaptureWaiting {
				capture.State = CaptureWaiting
				if _, err := c.Repo.SaveMatch(ctx, userSub, capture, nil); err != nil {
					return err
				}
			}
			return c.enqueue(ctx, CaptureOwner{ID: capture.ID, OwnerSub: userSub}, "wait", deadline.Add(retryMargin))
		}
		// 같은 결제일 수 있는 거래가 있으면 사람이 고른다. 초안까지 만들면 그동안 두 번 센다.
		if capture.cancels() || capture.moves() || len(decision.Review) > 0 || decision.Link != nil {
			return c.review(ctx, userSub, capture)
		}
		return c.draft(ctx, userSub, capture)
	})
}

// review는 결제를 확인함에 올린다.
func (c *Captures) review(ctx context.Context, userSub string, capture StoredCapture) error {
	if capture.State == CaptureWaiting && capture.ReviewAt != nil {
		return nil // 이미 확인함에 있다. 버전을 올리면 사람이 보고 있는 화면의 저장이 거절된다
	}
	capture.State, capture.ReviewAt = CaptureWaiting, capturePtr(c.now())
	_, err := c.Repo.SaveMatch(ctx, userSub, capture, nil)
	return err
}

// settle은 이미 거래가 있는 결제를 확인함에서 내린다. 사람이 거래를 확인했거나, 영수증이 붙었거나, 거래가 취소된 경우이다.
func (c *Captures) settle(ctx context.Context, userSub string, capture StoredCapture) error {
	locked, err := c.lock(ctx, userSub, capture.LinkedID)
	if err != nil {
		return err
	}
	tx := locked[*capture.LinkedID]
	switch {
	case tx == nil || tx.DeletedAt != nil:
		return nil
	case tx.Status == StatusVoided || len(tx.ReceiptIDs) > 0:
		capture.State = CaptureMatched
	case tx.ReviewState != ReviewNeeded:
		capture.State = CaptureAccepted
	default:
		return nil
	}
	_, err = c.close(ctx, userSub, capture)
	return err
}

// close는 처리를 마친 결제를 저장하고 원문의 보관 기간을 줄인다.
func (c *Captures) close(ctx context.Context, userSub string, capture StoredCapture) (StoredCapture, error) {
	capture.ReviewAt = nil
	var until *time.Time
	if capture.State != CaptureDismissed {
		until = capturePtr(c.now().AddDate(0, 0, confirmedRawDays))
	}
	return c.Repo.SaveMatch(ctx, userSub, capture, until)
}

func (c *Captures) lock(ctx context.Context, userSub string, ids ...*domain.ID) (map[domain.ID]*Transaction, error) {
	var wanted []domain.ID
	for _, id := range ids {
		if id != nil && !slices.Contains(wanted, *id) {
			wanted = append(wanted, *id)
		}
	}
	found := make(map[domain.ID]*Transaction, len(wanted))
	if len(wanted) == 0 {
		return found, nil
	}
	locked, err := c.Ledger.Transactions.LockTransactions(ctx, userSub, wanted)
	for i := range locked {
		found[locked[i].ID] = &locked[i]
	}
	return found, err
}

// accountOf는 카드 끝자리가 같은 내 계정이다. 하나가 아니면 고르지 않는다. 충전과 이체는 들어간 계정과 나간 계정을 구분할 수 없어 뺀다.
func (c *Captures) accountOf(ctx context.Context, userSub string, capture StoredCapture) (*domain.ID, error) {
	if capture.CardLast4 == nil || capture.moves() {
		return nil, nil
	}
	limit := 100
	page, err := c.Ledger.Accounts.Accounts(ctx, userSub, AccountQuery{PageRequest: ports.PageRequest{Limit: &limit}})
	if err != nil {
		return nil, err
	}
	var found *domain.ID
	for _, account := range page.Items {
		if account.ownedBy(userSub) && account.ClosedAt == nil && sameValue(account.Mask, capture.CardLast4) {
			if found != nil {
				return nil, nil
			}
			found = &account.ID
		}
	}
	return found, nil
}

// query는 결제와 연결할 수 있는 거래의 조건이다. 금액이나 날짜를 모르면 거짓이다.
func (c StoredCapture) query() (TargetQuery, bool) {
	day, err := time.Parse(time.DateOnly, string(c.date()))
	if err != nil || !c.paid() {
		return TargetQuery{}, false
	}
	from, to := day.AddDate(0, 0, -1), day.AddDate(0, 0, 1)
	query := TargetQuery{Type: TypeExpense, Amount: c.Amount, Local: c.local(), AccountID: c.AccountID, Source: c.Source, Exclude: c.LinkedID}
	switch c.Kind {
	case CaptureRefund:
		query.Type = TypeRefund
	case CaptureCharge:
		query.Type, query.Sign = TypeTransfer, 1
	case CaptureTransfer:
		query.Type = TypeTransfer
	case CaptureCancel, CaptureCorrection:
		from, to = money.CancelPeriod(day, c.Kind == CaptureCorrection)
		query.Source = ""
		if c.Kind == CaptureCorrection {
			query.Amount, query.Local = nil, nil
		}
	}
	if c.Source == CaptureCSV && !c.cancels() {
		from, to = money.StatementPeriod(day)
		query.Estimates = !c.moves()
	}
	query.From, query.To = domain.Date(from.Format(time.DateOnly)), domain.Date(to.Format(time.DateOnly))
	return query, true
}

// decide는 후보를 찾아 자동으로 연결할 거래를 고른다.
func (c *Captures) decide(ctx context.Context, userSub string, capture StoredCapture) ([]PaymentTarget, money.MatchDecision, error) {
	query, ok := capture.query()
	if !ok {
		return nil, money.MatchDecision{}, nil
	}
	found, err := c.Repo.PaymentTargets(ctx, userSub, []TargetQuery{query})
	if err != nil || len(found) != 1 {
		return nil, money.MatchDecision{}, err
	}
	var repeats []time.Time
	if capture.OccurredAt != nil {
		if repeats, err = c.Repo.RepeatTimes(ctx, userSub, capture); err != nil {
			return nil, money.MatchDecision{}, err
		}
		repeats = append(repeats, *capture.OccurredAt)
	}
	card, err := c.card(ctx, userSub, capture)
	if err != nil {
		return nil, money.MatchDecision{}, err
	}
	return found[0], judgeCapture(capture, card, found[0], money.HasRepeatedPayment(repeats)), nil
}

// card는 결제한 카드의 끝 4자리이다. 알림에 없으면 계정에 적힌 값을 쓴다.
func (c *Captures) card(ctx context.Context, userSub string, capture StoredCapture) (*string, error) {
	if capture.CardLast4 != nil || capture.AccountID == nil {
		return capture.CardLast4, nil
	}
	accounts, err := c.Ledger.Accounts.AccountsByID(ctx, userSub, []domain.ID{*capture.AccountID})
	return captureMask(accounts[*capture.AccountID]), err
}

func captureMask(account Account) *string {
	if account.Mask == nil || !captureLast4.MatchString(*account.Mask) {
		return nil
	}
	return account.Mask
}

func judgeCapture(capture StoredCapture, card *string, targets []PaymentTarget, repeated bool) money.MatchDecision {
	var payments []money.PaymentCandidate
	var sure []money.SureCandidate
	var times []time.Time
	date := capture.date()
	for _, target := range targets {
		sameCard := target.Account || card != nil && sameValue(card, target.Last4)
		if !sameCard && card != nil && target.Last4 != nil {
			continue
		}
		var minutes *int
		if capture.OccurredAt != nil && target.Timed {
			minutes = capturePtr(int(target.OccurredAt.Truncate(time.Minute).Sub(capture.OccurredAt.Truncate(time.Minute)) / time.Minute))
			times = append(times, target.OccurredAt)
		}
		similar := captureSimilarity(capture.MerchantText, target)
		candidate := money.MatchCandidate{ID: target.TransactionID.String(),
			Score: money.MatchScore(minutes, target.BookedOn == date, sameCard, similar)}
		switch {
		case capture.cancels():
			if minutes != nil && *minutes > 0 {
				continue // 취소보다 늦은 결제이다
			}
			sure = append(sure, money.SureCandidate{MatchCandidate: candidate, Sure: money.SureCancel(capture.Kind == CaptureCorrection, sameCard, similar)})
		case capture.moves():
			sure = append(sure, money.SureCandidate{MatchCandidate: candidate, Sure: target.Account})
		default:
			payments = append(payments, money.PaymentCandidate{MatchCandidate: candidate, Estimated: target.Estimated, Card: sameCard,
				Merchant: money.SameName(similar)})
		}
	}
	if capture.cancels() || capture.moves() {
		return money.DecideSure(sure)
	}
	return money.DecidePayment(payments, repeated || money.HasRepeatedPayment(times))
}

func captureSimilarity(name *string, target PaymentTarget) *big.Rat {
	if name == nil || money.NormalizeMerchant(*name) == "" {
		return nil
	}
	var best *big.Rat
	for _, other := range []*string{target.MerchantName, target.MerchantKo} {
		if other == nil || money.NormalizeMerchant(*other) == "" {
			continue
		}
		if value := money.Similarity(*name, *other); best == nil || value.Cmp(best) > 0 {
			best = value
		}
	}
	return best
}

// candidates는 확인 화면에 보여 줄 거래이다. 자동으로 연결할 점수를 넘은 거래도 보여 준다.
func (c *Captures) candidates(ctx context.Context, userSub string, capture StoredCapture) ([]MatchCandidate, error) {
	targets, decision, err := c.decide(ctx, userSub, capture)
	if err != nil {
		return nil, err
	}
	shown := decision.Review
	if decision.Link != nil {
		shown = append([]money.MatchCandidate{*decision.Link}, shown...)
	}
	result := make([]MatchCandidate, 0, len(shown))
	for _, candidate := range shown {
		at := slices.IndexFunc(targets, func(target PaymentTarget) bool { return target.TransactionID.String() == candidate.ID })
		target := targets[at]
		result = append(result, MatchCandidate{TransactionID: target.TransactionID, Score: candidate.Score, BookedOn: target.BookedOn,
			Total: target.Total, MerchantName: target.MerchantName})
	}
	return result, nil
}

// linkAuto는 사람의 확인 없이 연결한다. 점수를 계산한 뒤에 거래가 바뀌었거나 자동으로 바꾸면 안 되는 거래이면 거짓이다.
func (c *Captures) linkAuto(ctx context.Context, userSub string, capture StoredCapture, targets []PaymentTarget, chosen money.MatchCandidate) (bool, error) {
	id, err := domain.ParseID(chosen.ID)
	if err != nil {
		return false, err
	}
	locked, err := c.lock(ctx, userSub, &id)
	if err != nil {
		return false, err
	}
	tx := locked[id]
	target := targets[slices.IndexFunc(targets, func(target PaymentTarget) bool { return target.TransactionID == id })]
	query, _ := capture.query()
	if tx == nil || tx.DeletedAt != nil || tx.Status == StatusVoided || tx.Type != query.Type || tx.Total != target.Total {
		return false, nil
	}
	capture.MatchScore = &chosen.Score
	if !capture.cancels() {
		_, err = c.link(ctx, userSub, capture, *tx, CaptureResolution{}, false)
		return err == nil, err
	}
	// 영수증이나 정산이 연결되었거나 사람이 확인한 거래는 자동으로 취소하지 않는다.
	if !untouched(*tx) || len(tx.ReceiptIDs) > 0 || tx.Installment != nil ||
		slices.ContainsFunc(tx.Shares, func(share TransactionShare) bool { return share.SettledJPY != 0 || share.SettlementID != nil }) {
		return false, nil
	}
	_, err = c.void(ctx, userSub, capture, *tx, CaptureResolution{}, false)
	return err == nil, err
}

// void는 원래 거래를 취소한다. 정정이면 고친 금액으로 새 거래를 만들어 연결한다.
func (c *Captures) void(ctx context.Context, userSub string, capture StoredCapture, original Transaction, in CaptureResolution, confirm bool) (StoredCapture, error) {
	if original.Status != StatusVoided {
		if _, err := c.Ledger.Patch(ctx, userSub, original.ID, TransactionPatch{Version: original.Version, Status: capturePtr(StatusVoided)}); err != nil {
			return capture, err
		}
	}
	if capture.Kind != CaptureCorrection {
		capture.State, capture.LinkedID = CaptureMatched, &original.ID
		return c.close(ctx, userSub, capture)
	}
	// 정정 알림에 없는 값은 원래 거래의 값을 쓴다.
	if capture.AccountID == nil && len(original.Entries) == 1 {
		capture.AccountID = &original.Entries[0].AccountID
	}
	if in.CategoryID == nil && len(original.Splits) == 1 {
		in.CategoryID = &original.Splits[0].CategoryID
	}
	if in.Scope == nil && original.Visibility == VisibilityShared {
		in.Scope = &original.Scope
	}
	if !in.TripID.Set {
		in.TripID = ports.PatchField[domain.ID]{Set: true, Value: original.TripID}
	}
	return c.create(ctx, userSub, capture, in, &original, confirm)
}

// draft는 결제로 거래를 만든다. 만들 수 없으면 사람이 계정이나 금액을 정하도록 결제만 확인함에 올린다.
func (c *Captures) draft(ctx context.Context, userSub string, capture StoredCapture) error {
	if capture.AccountID == nil {
		return c.review(ctx, userSub, capture)
	}
	_, err := c.create(ctx, userSub, capture, CaptureResolution{}, nil, false)
	if errors.Is(err, domain.ErrValidation) {
		return c.review(ctx, userSub, capture) // 환율이 없거나 계정을 쓸 수 없다
	}
	return err
}

// create는 결제로 만든 거래를 저장하고 연결한다. original은 정정한 원래 거래이고, confirm은 사람이 확인한 경우이다.
func (c *Captures) create(ctx context.Context, userSub string, capture StoredCapture, in CaptureResolution, original *Transaction, confirm bool) (StoredCapture, error) {
	input, err := c.input(ctx, userSub, capture, in)
	if err != nil {
		return capture, err
	}
	if original != nil && (in.Scope == nil || *in.Scope != ScopeShared) {
		// 비공개 거래를 공동 계정으로 결제했으면 기본값이 공유이므로 원래 거래의 공개 범위를 그대로 쓴다.
		if original.Visibility == VisibilityPrivate {
			input.Visibility = &original.Visibility
		}
		input.BeneficiarySub = original.BeneficiarySub
	}
	review := ReviewNeeded
	switch {
	case confirm:
		review = ReviewConfirmed
	case capture.ride():
		review = ReviewAuto
	}
	input.ReviewState = &review
	tx, err := c.Ledger.Create(ctx, userSub, input)
	if err != nil {
		return capture, err
	}
	if !in.TripID.Set {
		if err := c.attachTrip(ctx, userSub, tx); err != nil {
			return capture, err
		}
	}
	capture.LinkedID, capture.MatchScore = &tx.ID, nil
	if review == ReviewNeeded {
		capture.State, capture.ReviewAt = CaptureWaiting, capturePtr(c.now())
		return c.Repo.SaveMatch(ctx, userSub, capture, nil)
	}
	capture.State = CaptureAccepted
	return c.close(ctx, userSub, capture)
}

func (c *Captures) input(ctx context.Context, userSub string, capture StoredCapture, in CaptureResolution) (TransactionInput, error) {
	if !capture.paid() {
		return TransactionInput{}, invalid("금액")
	}
	at, err := capture.time()
	if err != nil {
		return TransactionInput{}, err
	}
	input := TransactionInput{ID: draftID(capture), Type: TypeExpense, OccurredAt: at, OccurredTZ: capture.OccurredTZ, Total: *capture.Amount,
		MerchantName: capture.MerchantText, CategoryID: in.CategoryID, Scope: in.Scope, TripID: in.TripID.Value}
	if capture.moves() {
		input.Type, input.CategoryID, input.MerchantName = TypeTransfer, nil, nil
		input.Note = capture.MerchantText
		if capture.AccountID == nil || in.AccountID == nil || *capture.AccountID == *in.AccountID {
			return input, invalid("계정")
		}
		from, to := *capture.AccountID, *in.AccountID
		if capture.Kind == CaptureCharge {
			from, to = to, from
		}
		input.Entries = []EntryInput{{AccountID: from, AmountMinor: -capture.Amount.Minor}, {AccountID: to, AmountMinor: capture.Amount.Minor}}
		return input, nil
	}
	if capture.Kind == CaptureRefund {
		input.Type = TypeRefund
		if input.RefundOf, err = c.refundOf(ctx, userSub, capture); err != nil {
			return input, err
		}
	}
	account := in.AccountID
	if account == nil {
		account = capture.AccountID
	}
	if account == nil {
		return input, invalid("계정")
	}
	if err := c.pay(ctx, userSub, capture, *account, &input); err != nil {
		return input, err
	}
	if input.CategoryID == nil && capture.ride() {
		categories, err := c.Ledger.Categories.CategoriesByCode(ctx, userSub, []string{codeDailyTransport})
		if err != nil {
			return input, err
		}
		if category, ok := categories[codeDailyTransport]; ok {
			input.CategoryID = &category.ID
		}
	}
	return input, nil
}

// pay는 계정 줄을 정한다. 청구액과 현지 금액을 모두 알면 환율로 추정하지 않고 두 금액을 그대로 저장한다.
func (c *Captures) pay(ctx context.Context, userSub string, capture StoredCapture, id domain.ID, input *TransactionInput) error {
	local := capture.local()
	if local == nil {
		input.AccountID = &id
		return nil
	}
	accounts, err := c.Ledger.Accounts.AccountsByID(ctx, userSub, []domain.ID{id})
	if err != nil {
		return err
	}
	account, ok := accounts[id]
	if !ok {
		return invalid("계정")
	}
	if account.Currency != capture.Amount.Currency || account.PointRate != nil {
		input.AccountID = &id
		return nil
	}
	sign := direction(input.Type)
	input.Total = *local
	input.Entries = []EntryInput{{AccountID: id, AmountMinor: sign * capture.Amount.Minor,
		Original: &money.Money{Minor: sign * local.Minor, Currency: local.Currency}}}
	return nil
}

// refundOf는 환불한 원래 지출이다. 카드나 가게가 같은 거래가 하나일 때만 연결한다.
func (c *Captures) refundOf(ctx context.Context, userSub string, capture StoredCapture) (*domain.ID, error) {
	capture.Kind = CaptureCancel
	_, decision, err := c.decide(ctx, userSub, capture)
	if err != nil || decision.Link == nil {
		return nil, err
	}
	id, err := domain.ParseID(decision.Link.ID)
	return &id, err
}

// attachTrip은 여행 기간의 지출을 그 여행에 연결한다. 날짜가 맞는 여행이 하나일 때만 연결하고 정기 지출과 집에서 나가는 고정비는 뺀다.
func (c *Captures) attachTrip(ctx context.Context, userSub string, tx Transaction) error {
	if tx.Type != TypeExpense && tx.Type != TypeRefund || tx.TripID != nil || tx.RecurringID != nil {
		return nil
	}
	trips, err := c.Repo.TripsOn(ctx, userSub, tx.BookedOn)
	if err != nil || len(trips) != 1 {
		return err
	}
	ids := make([]domain.ID, len(tx.Splits))
	for i, split := range tx.Splits {
		ids[i] = split.CategoryID
	}
	categories, err := c.Ledger.Categories.CategoriesByID(ctx, userSub, ids)
	if err != nil {
		return err
	}
	for _, category := range categories {
		if slices.Contains(tripExcluded, category.Code) {
			return nil
		}
	}
	_, err = c.Ledger.Patch(ctx, userSub, tx.ID, TransactionPatch{Version: tx.Version, TripID: ports.PatchField[domain.ID]{Set: true, Value: &trips[0]}})
	return err
}

// link는 결제를 이미 있는 거래에 붙인다. 거래의 행이 잠겨 있어야 한다. confirm은 사람이 고른 경우이다.
func (c *Captures) link(ctx context.Context, userSub string, capture StoredCapture, tx Transaction, in CaptureResolution, confirm bool) (StoredCapture, error) {
	patch, err := c.linkPatch(ctx, userSub, capture, tx)
	if err != nil {
		return capture, err
	}
	patch.CategoryID, patch.Scope, patch.TripID = in.CategoryID, in.Scope, in.TripID
	if in.AccountID != nil && tx.Type != TypeTransfer {
		patch.AccountID = in.AccountID
	}
	if confirm {
		patch.ReviewState = capturePtr(ReviewConfirmed)
	}
	capture.State, capture.LinkedID = CaptureMatched, &tx.ID
	// 결제를 먼저 저장해야 거래의 응답에 들어가는 결제 목록과 version이 함께 바뀐다.
	saved, err := c.close(ctx, userSub, capture)
	if err != nil {
		return capture, err
	}
	if _, err := c.Ledger.Patch(ctx, userSub, tx.ID, patch); err != nil {
		return capture, err
	}
	if !confirm && patch.Status != nil {
		err = c.notify(ctx, userSub, tx, capture)
	}
	return saved, err
}

// linkPatch는 결제가 거래보다 정확하게 아는 값이다.
//
//   - 추정 금액은 명세서의 청구액으로 확정한다. 사람이 확인한 거래에도 적용한다.
//   - 예정 거래는 실제로 낸 금액으로 바꾸고 확정한다.
//   - 가게는 영수증, 명세서, 메일, 알림 순서로, 시각은 영수증, 알림, 명세서 순서로 쓴다. 사람이 확인한 거래와 직접 입력한 값은 바꾸지 않는다.
func (c *Captures) linkPatch(ctx context.Context, userSub string, capture StoredCapture, tx Transaction) (TransactionPatch, error) {
	patch := TransactionPatch{Version: tx.Version}
	if tx.Status == StatusPending {
		patch.Status = capturePtr(StatusPosted)
		if capture.paid() && tx.Total.Currency == capture.Amount.Currency && tx.Total != *capture.Amount && len(tx.Entries) == 1 && len(tx.Splits) <= 1 {
			patch.Total = capture.Amount
		}
	}
	if capture.Source == CaptureCSV && capture.paid() && tx.Type != TypeTransfer && len(tx.Entries) == 1 && tx.Entries[0].AmountState == AmountEstimated {
		entry := tx.Entries[0]
		accounts, err := c.Ledger.Accounts.AccountsByID(ctx, userSub, []domain.ID{entry.AccountID})
		if err != nil {
			return patch, err
		}
		// 상대의 비공개 계정으로 낸 거래의 금액은 고칠 수 없다.
		if account, ok := accounts[entry.AccountID]; ok && account.Currency == capture.Amount.Currency && account.PointRate == nil {
			patch.Entries = &[]EntryInput{{AccountID: entry.AccountID, AmountMinor: direction(tx.Type) * capture.Amount.Minor, Original: entry.Original}}
		}
	}
	if !untouched(tx) || len(tx.ReceiptIDs) > 0 || tx.Type == TypeTransfer {
		return patch, nil
	}
	sources, timed, err := c.Repo.LinkedSources(ctx, tx.ID)
	if err != nil {
		return patch, err
	}
	made := MadeFromCapture(tx)
	better := made && !slices.ContainsFunc(sources, func(source CaptureSource) bool { return nameRank(source) >= nameRank(capture.Source) })
	if capture.MerchantText != nil && (better || tx.MerchantID == nil && tx.MerchantName == nil) {
		patch.MerchantName = ports.PatchField[string]{Set: true, Value: capture.MerchantText}
	}
	if made && !timed && capture.OccurredAt != nil {
		patch.OccurredAt, patch.OccurredTZ = capture.OccurredAt, &capture.OccurredTZ
	}
	return patch, nil
}

// nameRank는 가게 이름의 정확한 순서이다.
func nameRank(source CaptureSource) int {
	switch source {
	case CaptureCSV:
		return 3
	case CaptureEmail:
		return 2
	}
	return 1
}

// notify는 사람의 확인 없이 확정한 거래를 알린다. 트랜잭션의 마지막에 부른다.
func (c *Captures) notify(ctx context.Context, userSub string, tx Transaction, capture StoredCapture) error {
	if c.Notifier == nil {
		return nil
	}
	params := map[string]string{"amount_minor": strconv.FormatInt(capture.Amount.Minor, 10), "currency": capture.Amount.Currency}
	if name := tx.MerchantName; name != nil {
		params["merchant"] = *name
	} else if capture.MerchantText != nil {
		params["merchant"] = *capture.MerchantText
	}
	_, err := c.Notifier.Notify(ctx, notices.Notice{UserSub: userSub, Kind: notices.KindAutoConfirmed,
		DedupKey: string(notices.KindAutoConfirmed) + ":" + tx.ID.String(), Params: params, Link: "/ledger/" + tx.ID.String()})
	return err
}

// PrepareResolve는 거래를 만들 때 쓸 환율을 미리 받는다. 외부 서비스를 부르므로 트랜잭션을 열기 전에 실행한다.
func (c *Captures) PrepareResolve(ctx context.Context, userSub string, id domain.ID, in CaptureResolution) error {
	capture, err := c.Repo.StoredCapture(ctx, userSub, id)
	if err != nil {
		return err
	}
	date := capture.date()
	if date == "" || !capture.paid() || in.Action == CaptureDismiss {
		return nil
	}
	currencies := []string{capture.Amount.Currency}
	if local := capture.local(); local != nil {
		currencies = append(currencies, local.Currency)
	}
	var ids []domain.ID
	for _, account := range []*domain.ID{capture.AccountID, in.AccountID} {
		if account != nil {
			ids = append(ids, *account)
		}
	}
	if len(ids) > 0 {
		accounts, err := c.Ledger.Accounts.AccountsByID(ctx, userSub, ids)
		if err != nil {
			return err
		}
		for _, account := range accounts {
			currencies = append(currencies, account.Currency)
		}
	}
	return c.Ledger.PrepareRates(ctx, date, currencies...)
}

// ResolveCapture는 사람이 정한 대로 처리한다. 이미 처리한 결제도 잘못 연결했으면 다시 정할 수 있다.
//
//   - accept: 이 결제로 만든 거래를 확정한다. 없으면 새로 만든다.
//   - link: 고른 거래에 붙인다. 취소와 정정은 고른 거래를 취소한다.
//   - dismiss: 결제를 무시한다.
//
// 결제로 만든 거래가 필요 없게 되면 휴지통으로 옮긴다.
func (c *Captures) ResolveCapture(ctx context.Context, userSub string, id domain.ID, in CaptureResolution) (Capture, error) {
	if (in.Action == CaptureLink) != (in.TransactionID != nil) || !validScope(in.Scope) {
		return Capture{}, invalid("처리 방법")
	}
	var saved StoredCapture
	err := c.Ledger.Tx.WithinTx(ctx, func(ctx context.Context) error {
		capture, err := c.Repo.LockCapture(ctx, userSub, id)
		if err != nil {
			return err
		}
		if err := kit.CheckVersion(capture.Version, in.Version); err != nil {
			return err
		}
		if capture.cancels() && !capture.open() {
			return domain.ErrConflict // 이미 취소한 거래를 되돌리지 않고 다른 거래를 취소하게 된다
		}
		locked, err := c.lock(ctx, userSub, capture.LinkedID, in.TransactionID)
		if err != nil {
			return err
		}
		var previous *Transaction
		if capture.LinkedID != nil {
			previous = locked[*capture.LinkedID]
		}
		// 두 거래를 이어서 바꾸므로 계정을 먼저 한 번에 잠근다.
		var accounts []domain.ID
		for _, tx := range locked {
			accounts = append(accounts, accountIDs(tx.Entries)...)
		}
		if len(locked) > 1 {
			if err := c.Ledger.Accounts.TouchAccounts(ctx, userSub, accounts); err != nil {
				return err
			}
		}
		switch in.Action {
		case CaptureAccept:
			saved, err = c.accept(ctx, userSub, capture, previous, in)
		case CaptureLink:
			tx := locked[*in.TransactionID]
			switch {
			case tx == nil || tx.DeletedAt != nil:
				return domain.ErrNotFound
			case tx.Status == StatusVoided:
				return invalid("연결할 거래")
			case capture.cancels():
				saved, err = c.void(ctx, userSub, capture, *tx, in, true)
			case tx.Type == TypeOpening || tx.Type == TypeAdjustment:
				return invalid("연결할 거래")
			default:
				saved, err = c.link(ctx, userSub, capture, *tx, in, true)
			}
		case CaptureDismiss:
			capture.State, capture.LinkedID, capture.MatchScore = CaptureDismissed, nil, nil
			saved, err = c.close(ctx, userSub, capture)
		default:
			return invalid("처리 방법")
		}
		if err != nil || previous == nil || previous.DeletedAt != nil || saved.LinkedID != nil && *saved.LinkedID == previous.ID {
			return err
		}
		if disposable(previous, capture) {
			return c.Ledger.Delete(ctx, userSub, previous.ID)
		}
		// 결제 목록은 거래의 응답에 들어 있으므로 결제를 뗀 거래의 버전도 올린다.
		_, err = c.Ledger.Patch(ctx, userSub, previous.ID, TransactionPatch{Version: previous.Version})
		return err
	})
	return saved.Capture, err
}

// accept는 이 결제로 만든 거래가 있으면 확정하고, 없으면 확인한 거래를 새로 만든다.
func (c *Captures) accept(ctx context.Context, userSub string, capture StoredCapture, previous *Transaction, in CaptureResolution) (StoredCapture, error) {
	if previous == nil || previous.DeletedAt != nil || previous.Status == StatusVoided || !madeFrom(previous.ID, capture.ID) {
		if capture.cancels() {
			return capture, invalid("취소할 거래") // 취소할 거래를 골라야 한다
		}
		if in.AccountID != nil && !capture.moves() {
			capture.AccountID = in.AccountID
		}
		if capture.AccountID == nil && !capture.moves() {
			var err error
			if capture.AccountID, err = c.accountOf(ctx, userSub, capture); err != nil {
				return capture, err
			}
		}
		return c.create(ctx, userSub, capture, in, nil, true)
	}
	patch := TransactionPatch{Version: previous.Version, ReviewState: capturePtr(ReviewConfirmed), CategoryID: in.CategoryID, Scope: in.Scope, TripID: in.TripID}
	if in.AccountID != nil && previous.Type != TypeTransfer && (len(previous.Entries) != 1 || previous.Entries[0].AccountID != *in.AccountID) {
		input := TransactionInput{Type: previous.Type}
		if err := c.pay(ctx, userSub, capture, *in.AccountID, &input); err != nil {
			return capture, err
		}
		patch.AccountID = input.AccountID
		if len(input.Entries) > 0 {
			patch.Entries = &input.Entries
		}
		capture.AccountID = in.AccountID
	}
	capture.State = CaptureAccepted
	saved, err := c.close(ctx, userSub, capture)
	if err != nil {
		return capture, err
	}
	_, err = c.Ledger.Patch(ctx, userSub, previous.ID, patch)
	return saved, err
}

// PreviewCaptures는 저장하지 않고 명세서의 줄을 판정한다. 한 거래는 한 줄에만 연결한다.
func (c *Captures) PreviewCaptures(ctx context.Context, userSub string, captures []NewCapture) ([]CapturePreview, error) {
	result := make([]CapturePreview, len(captures))
	if len(captures) == 0 {
		return result, nil
	}
	var keys [][]byte
	var ids []domain.ID
	for _, capture := range captures {
		keys = append(keys, capture.DedupKeys...)
		if capture.AccountID != nil && !slices.Contains(ids, *capture.AccountID) {
			ids = append(ids, *capture.AccountID)
		}
	}
	if err := c.checkAccounts(ctx, userSub, ids); err != nil {
		return nil, err
	}
	known, err := c.Repo.KnownKeys(ctx, userSub, keys)
	if err != nil {
		return nil, err
	}
	accounts := map[domain.ID]Account{}
	if len(ids) > 0 {
		if accounts, err = c.Ledger.Accounts.AccountsByID(ctx, userSub, ids); err != nil {
			return nil, err
		}
	}
	var queries []TargetQuery
	var at []int
	stored := make([]StoredCapture, len(captures))
	for i, capture := range captures {
		result[i].Status = PreviewNew
		for _, key := range capture.DedupKeys {
			if id, ok := known[string(key)]; ok {
				result[i] = CapturePreview{Status: PreviewDuplicate, TransactionID: id}
			}
		}
		if result[i].Status == PreviewDuplicate {
			continue
		}
		for _, key := range capture.DedupKeys {
			known[string(key)] = nil
		}
		zone := capture.OccurredTZ
		if zone == "" {
			zone = homeZone
		}
		stored[i] = StoredCapture{Detail: capture.Detail, Capture: Capture{ID: capture.ID, Source: capture.Source, Kind: capture.Kind,
			AccountID: capture.AccountID, Amount: capture.Amount, MerchantText: captureMerchant(capture.MerchantText), OccurredAt: capture.OccurredAt,
			OccurredOn: capture.OccurredOn, OccurredTZ: zone, CardLast4: capture.CardLast4}}
		if query, ok := stored[i].query(); ok {
			queries, at = append(queries, query), append(at, i)
		}
	}
	if len(queries) == 0 {
		return result, nil
	}
	found, err := c.Repo.PaymentTargets(ctx, userSub, queries)
	if err != nil {
		return nil, err
	}
	used := make(map[domain.ID]bool)
	for n, i := range at {
		card := stored[i].CardLast4
		if card == nil && stored[i].AccountID != nil {
			card = captureMask(accounts[*stored[i].AccountID])
		}
		free := slices.DeleteFunc(found[n], func(target PaymentTarget) bool { return used[target.TransactionID] })
		decision := judgeCapture(stored[i], card, free, false)
		if decision.Link == nil {
			continue
		}
		id, err := domain.ParseID(decision.Link.ID)
		if err != nil {
			return nil, err
		}
		used[id] = true
		result[i] = CapturePreview{Status: PreviewMatched, TransactionID: &id}
	}
	return result, nil
}
