package receipts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/receipt"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// repeatedMinutes는 같은 금액의 결제가 두 번 나오면 자동 연결하지 않는 시간이다. money.HasRepeatedPayment와 같다.
const repeatedMinutes = 10

// DuplicateFinder는 FindDuplicate가 쓰는 저장소이다. ReceiptRepo의 일부이다.
type DuplicateFinder interface {
	DuplicateCandidates(ctx context.Context, userSub string, fingerprint DuplicateCandidate) ([]DuplicateCandidate, error)
}

// MatchReceipts는 Matcher가 쓰는 스캔과 영수증 저장소이다. Repository의 일부이다.
type MatchReceipts interface {
	DuplicateFinder
	Scan(ctx context.Context, userSub string, id domain.ID) (Scan, error)
	Receipt(ctx context.Context, userSub string, id domain.ID) (Receipt, error)
	LockReceipt(ctx context.Context, userSub string, id domain.ID) (Receipt, error)
	SaveReceipt(ctx context.Context, userSub string, receipt Receipt, expected int) (Receipt, error)
}

// MatchTransactions는 연결할 거래를 잠그고 읽는다. ledger.TransactionRepo의 일부이다.
type MatchTransactions interface {
	LockTransactions(ctx context.Context, userSub string, ids []domain.ID) ([]ledger.Transaction, error)
}

// Matcher는 receipt.match 작업이다. 인식한 영수증을 앞의 영수증과 비교하고, 같은 결제의 거래가 있으면 연결한다.
//
// 모든 조회는 영수증 소유자의 식별자로 한다. 상대의 비공개 거래와 영수증은 후보에 나오지 않는다.
type Matcher struct {
	Tx           ports.TxManager
	Jobs         kit.JobQueue
	Receipts     MatchReceipts
	Targets      MatchRepo
	Transactions MatchTransactions
	Ledger       ledger.Writer
}

// JobHandlers는 작업 처리기에 등록할 함수이다.
func (m *Matcher) JobHandlers() map[string]func(context.Context, domain.OutboxJob) error {
	return map[string]func(context.Context, domain.OutboxJob) error{MatchJob: m.handle}
}

func (m *Matcher) handle(ctx context.Context, job domain.OutboxJob) error {
	var payload MatchPayload
	if err := json.Unmarshal(job.Payload, &payload); err != nil || job.OwnerSub == nil {
		return fmt.Errorf("%w: %s 작업", domain.ErrValidation, MatchJob)
	}
	return m.Match(ctx, *job.OwnerSub, payload.ReceiptID, payload.Version)
}

// Match는 영수증 한 장을 처리한다. 지워졌거나 그 뒤에 바뀐 영수증, 사람이 확정한 영수증은 건드리지 않는다.
func (m *Matcher) Match(ctx context.Context, userSub string, receiptID domain.ID, version int) error {
	return m.Tx.WithinTx(ctx, func(ctx context.Context) error {
		current, err := m.Receipts.LockReceipt(ctx, userSub, receiptID)
		if errors.Is(err, domain.ErrNotFound) {
			return nil
		}
		if err != nil || current.Version != version {
			return err
		}
		auto, ok, err := m.automatic(ctx, userSub, current)
		if err != nil || !ok {
			return err
		}
		scan, err := m.Receipts.Scan(ctx, userSub, current.ScanID)
		if err != nil {
			return err
		}
		next, err := m.decide(ctx, userSub, current, scan.Files)
		if err != nil || next.same(current) {
			return err
		}
		// 자동 확정으로 만든 거래는 이 영수증이 확인함으로 가거나 다른 거래에 붙으면 같은 결제를 두 번 센다.
		if auto != nil {
			if err := m.Ledger.Delete(ctx, userSub, auto.ID); err != nil {
				return err
			}
			if current, err = m.Receipts.LockReceipt(ctx, userSub, receiptID); err != nil {
				return err
			}
		}
		expected, confirmed := current.Version, current.ReviewState == ReviewAutoConfirmed
		current.ReviewState, current.DuplicateOf, current.TransactionID = next.state, next.duplicateOf, next.transactionID
		saved, err := m.Receipts.SaveReceipt(ctx, userSub, current, expected)
		if err != nil {
			return err
		}
		// 자동 확정을 취소했거나 다른 거래에 붙였으면 확정할 때 만든 방문도 다시 본다.
		if confirmed || saved.ReviewState == ReviewAutoConfirmed {
			if err := queueVisit(ctx, m.Jobs, saved); err != nil {
				return err
			}
		}
		if next.link == nil {
			return nil
		}
		// 영수증 목록은 거래의 응답에 들어 있으므로 거래의 버전도 올린다.
		// 결제로 만든 초안은 영수증의 값으로 바꾸고, 다른 거래는 비어 있는 가게만 채운다.
		patch := ledger.TransactionPatch{Version: next.link.Version}
		draft, err := captureDraft(ctx, m.Targets, *next.link, current.ID)
		if err != nil {
			return err
		}
		if draft {
			fillDraft(&patch, current, *next.link)
			_, sign := transactionType(current.Kind)
			category := current.Suggested.CategoryID
			if category == nil && len(next.link.Splits) > 0 {
				category = &next.link.Splits[0].CategoryID
			}
			// 품목의 금액으로 나눌 수 없으면 결제할 때 정한 분류를 그대로 둔다.
			if divided, err := splits(current.Items, true, category, sign*next.link.Total.Minor); err == nil {
				patch.Splits = &divided
			}
			if next.state == ReviewAutoConfirmed {
				patch.ReviewState = pointer(ledger.ReviewAuto)
			}
		} else if next.link.MerchantID == nil && next.link.MerchantName == nil {
			patch.MerchantID = ports.PatchField[domain.ID]{Set: current.MerchantID != nil, Value: current.MerchantID}
			patch.MerchantName = ports.PatchField[string]{Set: current.MerchantName != nil, Value: current.MerchantName}
		}
		_, err = m.Ledger.Patch(ctx, userSub, next.link.ID, patch)
		return err
	})
}

// draftFinder는 상대의 결제로 만든 초안도 구분하는 저장소이다. 결제는 수집한 사람만 볼 수 있어 거래의 CaptureIDs만으로는 알 수 없다.
type draftFinder interface {
	CaptureDraft(ctx context.Context, transactionID domain.ID) (bool, error)
}

// captureDraft는 결제로 만들었고 사람이 아직 확인하지 않은 거래인지 확인한다. 다른 영수증이 먼저 붙었으면 그 영수증의 값을 유지한다.
func captureDraft(ctx context.Context, repo MatchRepo, transaction ledger.Transaction, receiptID domain.ID) (bool, error) {
	if transaction.ReviewState == ledger.ReviewConfirmed || slices.ContainsFunc(transaction.ReceiptIDs, func(id domain.ID) bool { return id != receiptID }) {
		return false, nil
	}
	if ledger.MadeFromCapture(transaction) {
		return true, nil
	}
	if finder, ok := repo.(draftFinder); ok {
		return finder.CaptureDraft(ctx, transaction.ID)
	}
	return false, nil
}

// fillDraft는 초안의 가게와 시각을 영수증의 값으로 바꾼다. 영수증에서 읽지 못한 값은 결제의 값을 유지한다.
func fillDraft(patch *ledger.TransactionPatch, current Receipt, transaction ledger.Transaction) {
	if current.MerchantName != nil {
		patch.MerchantName = ports.PatchField[string]{Set: true, Value: current.MerchantName}
		patch.MerchantID = ports.PatchField[domain.ID]{Set: true, Value: current.MerchantID}
	}
	if !current.TimeKnown || current.IssuedAt == nil {
		return
	}
	zone := transaction.OccurredTZ
	if current.IssuedTZ != nil {
		zone = *current.IssuedTZ
	}
	patch.OccurredAt, patch.OccurredTZ = current.IssuedAt, &zone
}

// automatic은 작업이 바꿔도 되는 영수증인지 확인한다. 자동 확정한 영수증이면 그때 만든 거래도 반환한다.
// 사람이 고쳤거나 다른 영수증이나 결제가 붙은 거래는 자동으로 지우지 않는다.
func (m *Matcher) automatic(ctx context.Context, userSub string, current Receipt) (*ledger.Transaction, bool, error) {
	switch {
	case current.ReviewState == ReviewNeeded && current.TransactionID == nil:
		return nil, true, nil
	case current.ReviewState != ReviewAutoConfirmed || current.ConfirmedBy != nil || current.TransactionID == nil:
		return nil, false, nil
	}
	created, err := m.lockTransaction(ctx, userSub, *current.TransactionID)
	if err != nil || created == nil {
		return nil, false, err
	}
	untouched := created.ReviewState == ledger.ReviewAuto && len(created.CaptureIDs) == 0 &&
		slices.Equal(created.ReceiptIDs, []domain.ID{current.ID})
	return created, untouched, nil
}

// matchResult는 영수증에 저장할 상태이다. link가 있으면 그 거래에 새로 붙인다.
type matchResult struct {
	state         ReviewState
	duplicateOf   *domain.ID
	transactionID *domain.ID
	link          *ledger.Transaction
}

func (r matchResult) same(current Receipt) bool {
	return r.state == current.ReviewState && sameValue(r.duplicateOf, current.DuplicateOf) && sameValue(r.transactionID, current.TransactionID)
}

func (m *Matcher) decide(ctx context.Context, userSub string, current Receipt, files []ScanFile) (matchResult, error) {
	review := matchResult{state: ReviewNeeded}
	candidates, err := m.Receipts.DuplicateCandidates(ctx, userSub, duplicateQuery(current, files))
	if err != nil {
		return review, err
	}
	if found := pickDuplicate(current, files, candidates); found != nil {
		review.duplicateOf = &found.ReceiptID
		if !found.Certain {
			return review, nil
		}
		original, err := m.Receipts.Receipt(ctx, userSub, found.ReceiptID)
		if err != nil {
			return review, err
		}
		// 공개 범위가 다르면 상대에게 보이는 자료가 달라지므로 사람이 정한다.
		if original.Visibility != current.Visibility {
			return review, nil
		}
		return matchResult{state: ReviewDuplicate, duplicateOf: &found.ReceiptID, transactionID: found.TransactionID}, nil
	}

	targets, err := matchTargets(ctx, m.Targets, userSub, current)
	if err != nil {
		return review, err
	}
	scores := make([]money.MatchCandidate, 0, len(targets))
	times := make([]time.Time, 0, len(targets))
	for _, target := range targets {
		scores = append(scores, money.MatchCandidate{ID: target.TransactionID.String(), Score: target.score})
		times = append(times, target.OccurredAt)
	}
	decision := money.DecideMatch(scores, money.HasRepeatedPayment(times) || repeatedReceipt(NewFingerprint(current, files), candidates))
	if decision.Link != nil {
		id, err := domain.ParseID(decision.Link.ID)
		if err != nil {
			return review, err
		}
		transaction, err := m.lockTransaction(ctx, userSub, id)
		if err != nil {
			return review, err
		}
		if transaction != nil && linkable(*transaction, current) {
			// 합계는 결제한 금액과 같으므로 가계부에 반영하고 품목만 확인함에 남긴다. 자동 확정한 영수증은 품목도 맞다.
			state := ReviewTotalOnly
			if current.ReviewState == ReviewAutoConfirmed {
				state = ReviewAutoConfirmed
			}
			return matchResult{state: state, transactionID: &transaction.ID, link: transaction}, nil
		}
	}
	// 자동 확정한 거래와 같은 결제일 수 있는 거래가 있으면 사람이 고른다. 후보가 없으면 그대로 둔다.
	if current.ReviewState == ReviewAutoConfirmed && decision.Link == nil && len(decision.Review) == 0 {
		return matchResult{state: current.ReviewState, transactionID: current.TransactionID}, nil
	}
	return review, nil
}

// linkable은 점수를 계산한 뒤에 바뀐 거래와, 자동으로 붙이면 안 되는 거래를 뺀다.
// 이미 영수증이 있는 거래는 같은 가게에서 같은 금액을 한 번 더 낸 경우일 수 있고,
// 공개 범위가 다르면 한쪽의 범위를 바꿔야 하므로 사람이 정한다.
func linkable(transaction ledger.Transaction, current Receipt) bool {
	kind := ledger.TypeExpense
	if refunded(current.Kind) {
		kind = ledger.TypeRefund
	}
	total, ok := paidTotal(current)
	return ok && transaction.Type == kind && transaction.Status != ledger.StatusVoided && transaction.DeletedAt == nil &&
		len(transaction.ReceiptIDs) == 0 && transaction.Visibility == current.Visibility &&
		transaction.Total == money.Money{Minor: max(total.Minor, -total.Minor), Currency: total.Currency}
}

func (m *Matcher) lockTransaction(ctx context.Context, userSub string, id domain.ID) (*ledger.Transaction, error) {
	found, err := m.Transactions.LockTransactions(ctx, userSub, []domain.ID{id})
	if errors.Is(err, domain.ErrNotFound) || err == nil && len(found) == 0 {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &found[0], nil
}

// DuplicateMatch는 같은 영수증으로 보이는 앞의 영수증이다. TransactionID는 그 영수증의 거래이며 볼 수 없으면 nil이다.
// Certain이 거짓이면 확인함에서 두 영수증을 나란히 비교한다.
type DuplicateMatch struct {
	ReceiptID     domain.ID
	TransactionID *domain.ID
	Reason        receipt.Duplicate
	Certain       bool
}

// FindDuplicate는 파일, 번호, 가게와 시각, 사진 순서로 같은 영수증을 찾는다. 없으면 nil이다. files는 영수증이 들어 있는 스캔의 파일이다.
func FindDuplicate(ctx context.Context, repo DuplicateFinder, userSub string, current Receipt, files []ScanFile) (*DuplicateMatch, error) {
	candidates, err := repo.DuplicateCandidates(ctx, userSub, duplicateQuery(current, files))
	if err != nil {
		return nil, err
	}
	return pickDuplicate(current, files, candidates), nil
}

func duplicateQuery(current Receipt, files []ScanFile) DuplicateCandidate {
	return DuplicateCandidate{ReceiptID: current.ID, TransactionID: current.TransactionID, Fingerprint: NewFingerprint(current, files)}
}

func pickDuplicate(current Receipt, files []ScanFile, candidates []DuplicateCandidate) *DuplicateMatch {
	own := NewFingerprint(current, files)
	reasons := []receipt.Duplicate{receipt.DuplicateFile, receipt.DuplicateNumber, receipt.DuplicateRecord, receipt.DuplicateImage}
	var best *DuplicateMatch
	compare := func(a, b *DuplicateMatch) int {
		if a.Certain != b.Certain {
			if a.Certain {
				return -1
			}
			return 1
		}
		if order := slices.Index(reasons, a.Reason) - slices.Index(reasons, b.Reason); order != 0 {
			return order
		}
		return slices.Compare(a.ReceiptID[:], b.ReceiptID[:])
	}
	for _, candidate := range candidates {
		if candidate.ReceiptID == current.ID || !earlier(candidate, current) {
			continue
		}
		reason := receipt.CompareReceipts(own, candidate.Fingerprint)
		if reason == receipt.NotDuplicate {
			continue
		}
		found := &DuplicateMatch{ReceiptID: candidate.ReceiptID, TransactionID: candidate.TransactionID, Reason: reason, Certain: reason.Certain()}
		// 파일 하나에 영수증이 여러 장 있을 수 있다. 합계가 다르면 그 파일의 다른 영수증이다.
		if reason == receipt.DuplicateFile && !sameValue(own.TotalMinor, candidate.Fingerprint.TotalMinor) {
			found.Certain = false
		}
		if best == nil || compare(found, best) < 0 {
			best = found
		}
	}
	return best
}

// earlier는 둘 가운데 candidate를 원본으로 볼지 정한다. 거래가 있는 쪽이 원본이고, 같으면 먼저 만든 쪽이다.
// 두 장을 동시에 처리해도 서로를 원본으로 가리켜 둘 다 가계부에서 빠지는 일이 없다.
func earlier(candidate DuplicateCandidate, current Receipt) bool {
	if (candidate.TransactionID != nil) != (current.TransactionID != nil) {
		return candidate.TransactionID != nil
	}
	return slices.Compare(candidate.ReceiptID[:], current.ID[:]) < 0
}

// repeatedReceipt는 중복이 아닌데 같은 날 10분 안에 같은 금액을 낸 영수증이 더 있는지 확인한다.
// 거래가 하나뿐이면 어느 영수증의 거래인지 알 수 없다.
func repeatedReceipt(own receipt.Fingerprint, candidates []DuplicateCandidate) bool {
	return slices.ContainsFunc(candidates, func(candidate DuplicateCandidate) bool {
		other := candidate.Fingerprint
		return receipt.CompareReceipts(own, other) == receipt.NotDuplicate && own.Kind == other.Kind && own.Currency == other.Currency && own.IssuedOn != "" && own.IssuedOn == other.IssuedOn &&
			own.TotalMinor != nil && sameValue(own.TotalMinor, other.TotalMinor) &&
			own.Minute != nil && other.Minute != nil && max(*own.Minute-*other.Minute, *other.Minute-*own.Minute) <= repeatedMinutes
	})
}

// NewFingerprint는 영수증에서 중복 판정에 쓰는 값을 모은다. 파일은 이 영수증이 들어 있는 쪽만 쓴다.
// PDF처럼 쪽 번호에 맞는 파일이 없으면 모든 파일을 쓴다.
func NewFingerprint(current Receipt, files []ScanFile) receipt.Fingerprint {
	result := receipt.Fingerprint{
		ScanID: current.ScanID.String(), Kind: current.Kind, TotalMinor: current.TotalMinor,
		ApprovalNo: trimmed(current.ApprovalNo), ReceiptNo: trimmed(current.ReceiptNo), RegNo: trimmed(current.RegNo),
		Merchant: money.NormalizeMerchant(trimmed(current.MerchantName)), Currency: trimmed(current.Currency),
	}
	if current.IssuedOn != nil {
		result.IssuedOn = string(*current.IssuedOn)
	}
	if current.TimeKnown && current.IssuedAt != nil && current.IssuedTZ != nil {
		if zone, err := time.LoadLocation(*current.IssuedTZ); err == nil {
			local := current.IssuedAt.In(zone)
			minute := local.Hour()*60 + local.Minute()
			result.Minute = &minute
		}
	}
	own := slices.DeleteFunc(slices.Clone(files), func(file ScanFile) bool { return !slices.Contains(current.Pages, file.Page) })
	if len(own) == 0 {
		own = files
	}
	for _, file := range own {
		result.SHA256 = append(result.SHA256, file.SHA256Hex)
		if file.DHash != nil {
			result.DHash = append(result.DHash, *file.DHash)
		}
	}
	return result
}

// SuggestMatches는 확인 화면에 보여 줄 거래 후보이다. 점수가 높은 순서이며 60점보다 낮은 거래는 뺀다.
// 지금의 거래로 계산하며 저장하지 않는다. 이미 연결된 거래는 후보에 넣지 않는다.
func SuggestMatches(ctx context.Context, repo MatchRepo, userSub string, current Receipt) ([]TransactionMatch, error) {
	targets, err := matchTargets(ctx, repo, userSub, current)
	if err != nil {
		return nil, err
	}
	scores := make([]money.MatchCandidate, 0, len(targets))
	found := make(map[string]scoredTarget, len(targets))
	for _, target := range targets {
		id := target.TransactionID.String()
		found[id] = target
		scores = append(scores, money.MatchCandidate{ID: id, Score: target.score})
	}
	// 자동 연결 점수를 넘은 후보도 사람에게 보여 주므로 자동 연결을 끄고 고른다.
	review := money.DecideMatch(scores, true).Review
	matches := make([]TransactionMatch, 0, len(review))
	for _, candidate := range review {
		target := found[candidate.ID]
		matches = append(matches, TransactionMatch{TransactionID: target.TransactionID, Score: candidate.Score,
			MerchantName: target.MerchantName, BookedOn: target.BookedOn, Total: target.Total})
	}
	return matches, nil
}

type scoredTarget struct {
	MatchTarget
	score int
}

// matchTargets는 앞뒤 하루 안에 같은 금액을 낸 거래의 점수를 계산한다. 이 영수증이 붙은 거래와 카드가 다른 거래는 뺀다.
func matchTargets(ctx context.Context, repo MatchRepo, userSub string, current Receipt) ([]scoredTarget, error) {
	total, ok := paidTotal(current)
	if !ok || current.IssuedOn == nil {
		return nil, nil
	}
	day, err := time.Parse(time.DateOnly, string(*current.IssuedOn))
	if err != nil {
		return nil, fmt.Errorf("%w: 영수증 날짜", domain.ErrValidation)
	}
	targets, err := repo.MatchTargets(ctx, userSub, MatchQuery{Total: total,
		From: domain.Date(day.AddDate(0, 0, -1).Format(time.DateOnly)), To: domain.Date(day.AddDate(0, 0, 1).Format(time.DateOnly))})
	if err != nil {
		return nil, err
	}
	cards := cardDigits(current)
	scored := make([]scoredTarget, 0, len(targets))
	for _, target := range targets {
		sameCard := target.Last4 != nil && slices.Contains(cards, *target.Last4)
		if sameValue(current.TransactionID, &target.TransactionID) || target.Last4 != nil && len(cards) > 0 && !sameCard {
			continue
		}
		scored = append(scored, scoredTarget{MatchTarget: target, score: money.MatchScore(
			minutesApart(current, target.OccurredAt), target.BookedOn == *current.IssuedOn, sameCard, nameSimilarity(current, target.MerchantName))})
	}
	return scored, nil
}

// paidTotal은 거래와 비교할 합계이다. 환불은 가게마다 부호가 다르게 인쇄되므로 항상 음수로 맞춘다.
func paidTotal(current Receipt) (money.Money, bool) {
	if current.TotalMinor == nil || current.Currency == nil || *current.TotalMinor == 0 {
		return money.Money{}, false
	}
	minor := *current.TotalMinor
	if refunded(current.Kind) {
		minor = -max(minor, -minor)
	} else if minor < 0 {
		return money.Money{}, false
	}
	return money.Money{Minor: minor, Currency: *current.Currency}, true
}

func refunded(kind receipt.Kind) bool { return kind == receipt.KindRefund || kind == receipt.KindVoid }

func cardDigits(current Receipt) []string {
	var cards []string
	for _, payment := range current.Payments {
		if payment.Last4 != nil && *payment.Last4 != "" {
			cards = append(cards, *payment.Last4)
		}
	}
	return cards
}

// minutesApart는 두 시각의 차이이다. 영수증에는 초가 없는 경우가 많으므로 분까지만 비교한다.
func minutesApart(current Receipt, occurredAt time.Time) *int {
	if !current.TimeKnown || current.IssuedAt == nil {
		return nil
	}
	minutes := int(occurredAt.Truncate(time.Minute).Sub(current.IssuedAt.Truncate(time.Minute)) / time.Minute)
	return &minutes
}

// nameSimilarity는 인쇄된 이름과 한국어 이름 가운데 거래의 가게 이름과 더 비슷한 값이다.
func nameSimilarity(current Receipt, name *string) *big.Rat {
	if name == nil || money.NormalizeMerchant(*name) == "" {
		return nil
	}
	var best *big.Rat
	for _, own := range []*string{current.MerchantName, current.MerchantKo} {
		if own == nil || money.NormalizeMerchant(*own) == "" {
			continue
		}
		if value := money.Similarity(*own, *name); best == nil || value.Cmp(best) > 0 {
			best = value
		}
	}
	return best
}

func trimmed(value *string) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(*value)
}

func sameValue[T comparable](a, b *T) bool {
	return a == b || a != nil && b != nil && *a == *b
}
