package ledger

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/secret"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// CaptureMatchJob은 결제 한 건을 거래와 연결한다. 등록할 때, 24시간 뒤, 금액이 같은 거래가 생겼을 때 실행한다.
const CaptureMatchJob = "capture.match"

const (
	captureTable       = "ledger_captures"
	maxCaptures        = 100 // 한 요청의 결제 수
	captureRawLimit    = 4000
	captureDetailLimit = 200
	captureKeySize     = 32
	captureRawDays     = 90 // 거래를 확정하지 않은 원문의 보관 기간
	confirmedRawDays   = 30 // 거래를 확정한 뒤의 보관 기간
)

// Captures는 결제 수집과 교통카드이다.
type Captures struct {
	Ledger     *Service // 거래는 Writer의 함수로만 바꾼다
	Repo       CaptureRepo
	Savepoints ports.Savepointer // 자동 처리가 도중에 거절되면 그 결제만 되돌리고 확인함에 올린다
	Jobs       kit.JobQueue
	Cipher     secret.Cipher
	Hasher     secret.Hasher
	Notifier   Notifier // nil이면 자동 확정을 알리지 않는다
	Log        *slog.Logger
	Now        func() time.Time // 시험에서만 바꾼다. nil이면 time.Now이다
}

// CaptureRepo는 Captures의 저장소이다. postgres/ledger의 Repository가 구현한다.
type CaptureRepo interface {
	Captures(ctx context.Context, userSub string, query CaptureQuery) (ports.Page[Capture], error)
	StoredCapture(ctx context.Context, userSub string, id domain.ID) (StoredCapture, error)
	// LockCapture는 트랜잭션 안에서 행을 잠그고 읽는다. 거래보다 먼저 잠근다.
	LockCapture(ctx context.Context, userSub string, id domain.ID) (StoredCapture, error)
	// KnownKeys는 이미 저장된 중복 키이다. 키를 string으로 바꾼 값으로 찾는다. 상대가 저장한 키도 들어 있지만 그 거래는 볼 수 있을 때만 있다.
	KnownKeys(ctx context.Context, userSub string, keys [][]byte) (map[string]*domain.ID, error)
	// InsertCaptures는 새로 저장한 행의 ID를 반환한다. 중복 키나 ID가 이미 있는 행은 건너뛴다.
	InsertCaptures(ctx context.Context, userSub string, rows []CaptureRow) ([]domain.ID, error)
	// CapturesByKeys는 그 중복 키로 저장한 내 결제이다.
	CapturesByKeys(ctx context.Context, userSub string, keys [][]byte) ([]Capture, error)
	// SaveMatch는 연결 상태를 저장하고 version을 올린다. 확정했으면 원문의 보관 기간을 rawUntil로 줄인다.
	SaveMatch(ctx context.Context, userSub string, capture StoredCapture, rawUntil *time.Time) (StoredCapture, error)
	// PaymentTargets는 조건마다 후보 거래를 찾는다. 결과의 순서와 수는 queries와 같다.
	PaymentTargets(ctx context.Context, userSub string, queries []TargetQuery) ([][]PaymentTarget, error)
	// CardBills는 bank에서 from부터 to까지 나갈 카드 대금 가운데 금액이 같은 카드이다. 출금 계정을 정하지 않은 카드도 들어 있다.
	CardBills(ctx context.Context, userSub string, bank domain.ID, amount money.Money, from, to domain.Date) ([]domain.ID, error)
	// RepeatTimes는 같은 경로, 카드, 금액으로 10분 안에 들어온 내 다른 결제의 시각이다.
	RepeatTimes(ctx context.Context, userSub string, capture StoredCapture) ([]time.Time, error)
	// LinkedSources는 거래에 붙은 결제의 경로이다. timed는 그 가운데 시각을 아는 결제가 있는지를 뜻한다.
	LinkedSources(ctx context.Context, transactionID domain.ID) (sources []CaptureSource, timed bool, err error)
	// WaitingFor는 저장한 거래와 연결될 수 있는 대기 결제이다. 공동 거래이면 상대의 결제도 들어 있다. 행을 잠그지 않는다.
	WaitingFor(ctx context.Context, saved Transaction) ([]CaptureOwner, error)
	// TripsOn은 그날이 들어 있는 여행이다.
	TripsOn(ctx context.Context, userSub string, on domain.Date) ([]domain.ID, error)
	CaptureRules(ctx context.Context, userSub string) ([]CaptureRule, error)
	TransitStations(ctx context.Context, userSub string) ([]TransitStation, error)
	SaveTransitStation(ctx context.Context, userSub string, station TransitStation) error
}

// CaptureRow는 저장할 결제이다. Raw가 있으면 Until까지 보관한다.
type CaptureRow struct {
	NewCapture
	Sealed *secret.Sealed
	Until  *time.Time
}

// StoredCapture는 응답에 없는 칸까지 읽은 결제이다.
type StoredCapture struct {
	Capture
	Detail     CaptureDetail
	LinkedID   *domain.ID // 휴지통에 있거나 볼 수 없게 된 거래도 그대로 있다
	MatchScore *int
	ReviewAt   *time.Time
}

// CaptureOwner는 다시 연결해 볼 결제와 그 주인이다.
type CaptureOwner struct {
	ID       domain.ID
	OwnerSub string
}

func (CaptureRow) LogValue() slog.Value    { return masked }
func (StoredCapture) LogValue() slog.Value { return masked }

var (
	_ CaptureUseCases  = (*Captures)(nil)
	_ CaptureSink      = (*Captures)(nil)
	_ CapturePreviewer = (*Captures)(nil)
	_ CaptureMatcher   = (*Captures)(nil)
)

func (c *Captures) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// matchPayload는 CaptureMatchJob의 내용이다.
type matchPayload struct {
	CaptureID domain.ID `json:"capture_id"`
}

// JobHandlers는 작업 종류별 처리 함수이다. 완성한 작업만 넣는다.
func (c *Captures) JobHandlers() map[string]func(context.Context, domain.OutboxJob) error {
	return map[string]func(context.Context, domain.OutboxJob) error{CaptureMatchJob: func(ctx context.Context, job domain.OutboxJob) error {
		var payload matchPayload
		if err := json.Unmarshal(job.Payload, &payload); err != nil || job.OwnerSub == nil || !payload.CaptureID.Valid() {
			return fmt.Errorf("%w: %s 작업", domain.ErrValidation, CaptureMatchJob)
		}
		return c.MatchCapture(ctx, *job.OwnerSub, payload.CaptureID)
	}}
}

// enqueue의 reason은 작업을 등록한 까닭이다. 끝난 작업의 키도 한동안 남으므로 같은 까닭으로는 한 번만 실행한다.
func (c *Captures) enqueue(ctx context.Context, capture CaptureOwner, reason string, at time.Time) error {
	_, err := c.Jobs.EnqueueJob(ctx, kit.Job{Type: CaptureMatchJob, DedupKey: CaptureMatchJob + ":" + capture.ID.String() + ":" + reason,
		Payload: matchPayload{CaptureID: capture.ID}, OwnerSub: &capture.OwnerSub, RunAt: at})
	return err
}

func (c *Captures) ListCaptures(ctx context.Context, userSub string, query CaptureQuery) (ports.Page[Capture], error) {
	return c.Repo.Captures(ctx, userSub, query)
}

// GetCapture는 아직 처리하지 않은 결제이면 연결할 수 있는 거래도 함께 반환한다.
func (c *Captures) GetCapture(ctx context.Context, userSub string, id domain.ID) (Capture, error) {
	capture, err := c.Repo.StoredCapture(ctx, userSub, id)
	if err != nil {
		return Capture{}, err
	}
	if capture.open() {
		if capture.Candidates, err = c.candidates(ctx, userSub, capture); err != nil {
			return Capture{}, err
		}
	}
	return capture.Capture, nil
}

func (c *Captures) ListCaptureRules(ctx context.Context, userSub string) ([]CaptureRule, error) {
	return c.Repo.CaptureRules(ctx, userSub)
}

func (c *Captures) CreateCaptures(ctx context.Context, userSub string, in []CaptureInput) (CaptureBatch, error) {
	if len(in) > maxCaptures {
		return CaptureBatch{}, invalid("결제 수")
	}
	captures := make([]NewCapture, len(in))
	for i, input := range in {
		var err error
		if captures[i], err = c.fromDevice(userSub, input); err != nil {
			return CaptureBatch{}, err
		}
	}
	return c.SaveCaptures(ctx, userSub, captures)
}

var deviceKey = regexp.MustCompile(`^[0-9a-f]{64}$`)

// fromDevice는 휴대폰이 보낸 결제를 저장할 형식으로 바꾼다. 카드 번호는 중복 키를 계산한 뒤 어디에도 옮기지 않는다.
func (c *Captures) fromDevice(userSub string, in CaptureInput) (NewCapture, error) {
	capture := NewCapture{ID: in.ID, Source: in.Source, Kind: valueOr(in.Kind, CapturePayment), AccountID: in.AccountID, Amount: in.Amount,
		MerchantText: in.MerchantText, OccurredAt: in.OccurredAt, OccurredOn: in.OccurredOn, OccurredTZ: valueOr(in.OccurredTZ, homeZone),
		CardLast4: in.CardLast4, Raw: in.MaskedText}
	if !deviceKey.MatchString(in.DedupKey) {
		return capture, invalid("중복 키")
	}
	if in.Source != CaptureNotification && in.Source != CaptureNFC {
		return capture, invalid("수집 경로") // 명세서와 메일은 서버가 직접 저장한다
	}
	if (in.Source == CaptureNFC) != (in.Transit != nil) {
		return capture, invalid("교통카드 기록")
	}
	if in.Source == CaptureNFC && (in.MaskedText != nil || in.MerchantText != nil) {
		return capture, invalid("교통카드의 글자") // 카드 번호가 섞여 들어올 수 있다. 앱은 보내지 않는다
	}
	if in.Transit != nil {
		return capture, c.addTransit(&capture, *in.Transit)
	}
	capture.DedupKeys = [][]byte{secret.Digest(userSub, string(in.Source), in.DedupKey)}
	capture.Detail = deviceDetail(in.Parsed)
	return capture, nil
}

// deviceDetail은 휴대폰이 해석한 값 가운데 현지 금액만 받는다. 글자를 그대로 받으면 카드 번호가 섞여 들어올 수 있다.
func deviceDetail(raw json.RawMessage) CaptureDetail {
	var parsed struct {
		Minor    *int64 `json:"local_minor"`
		Currency string `json:"local_currency"`
	}
	if json.Unmarshal(raw, &parsed) != nil || parsed.Minor == nil || *parsed.Minor <= 0 || *parsed.Minor > maxMinor {
		return CaptureDetail{}
	}
	if _, err := money.CurrencyExponent(parsed.Currency); err != nil {
		return CaptureDetail{}
	}
	return CaptureDetail{LocalMinor: parsed.Minor, LocalCode: parsed.Currency}
}

func (c *Captures) SaveCaptures(ctx context.Context, userSub string, captures []NewCapture) (CaptureBatch, error) {
	if len(captures) == 0 {
		return CaptureBatch{}, nil
	}
	rows := make([]CaptureRow, len(captures))
	var accounts []domain.ID
	var keys [][]byte
	for i, capture := range captures {
		row, err := c.row(capture)
		if err != nil {
			return CaptureBatch{}, err
		}
		rows[i] = row
		keys = append(keys, row.DedupKeys...)
		if row.AccountID != nil {
			accounts = append(accounts, *row.AccountID)
		}
	}
	var batch CaptureBatch
	err := c.Ledger.Tx.WithinTx(ctx, func(ctx context.Context) error {
		batch = CaptureBatch{}
		if err := c.checkAccounts(ctx, userSub, accounts); err != nil {
			return err
		}
		known, err := c.Repo.KnownKeys(ctx, userSub, keys)
		if err != nil {
			return err
		}
		fresh := make([]CaptureRow, 0, len(rows))
		for _, row := range rows {
			if !slices.ContainsFunc(row.DedupKeys, func(key []byte) bool { _, ok := known[string(key)]; return ok }) {
				fresh = append(fresh, row)
				for _, key := range row.DedupKeys { // 같은 요청에 두 번 들어 있는 결제도 한 번만 저장한다.
					known[string(key)] = nil
				}
			}
		}
		// 같은 카드를 두 휴대폰으로 동시에 읽어도 서로 기다리지 않게 항상 같은 순서로 저장한다.
		slices.SortFunc(fresh, func(a, b CaptureRow) int { return bytes.Compare(a.DedupKeys[0], b.DedupKeys[0]) })
		inserted, err := c.insert(ctx, userSub, fresh)
		if err != nil {
			return err
		}
		batch.Duplicates = len(rows) - len(inserted)
		for _, id := range inserted {
			if err := c.enqueue(ctx, CaptureOwner{ID: id, OwnerSub: userSub}, "new", time.Time{}); err != nil {
				return err
			}
		}
		batch.Captures, err = c.Repo.CapturesByKeys(ctx, userSub, keys)
		return err
	})
	if err != nil {
		return CaptureBatch{}, err
	}
	return batch, nil
}

func (c *Captures) insert(ctx context.Context, userSub string, rows []CaptureRow) ([]domain.ID, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	inserted, err := c.Repo.InsertCaptures(ctx, userSub, rows)
	if err != nil || len(inserted) == len(rows) {
		return inserted, err
	}
	// 건너뛴 행의 중복 키가 없으면 다른 결제와 ID가 겹친 것이다. 중복으로 세면 그 결제가 조용히 사라진다.
	var skipped [][]byte
	for _, row := range rows {
		if !slices.Contains(inserted, row.ID) {
			skipped = append(skipped, row.DedupKeys[0])
		}
	}
	known, err := c.Repo.KnownKeys(ctx, userSub, skipped)
	if err != nil {
		return nil, err
	}
	for _, key := range skipped {
		if _, ok := known[string(key)]; !ok {
			return nil, invalid("결제 식별자")
		}
	}
	return inserted, nil
}

func (c *Captures) checkAccounts(ctx context.Context, userSub string, ids []domain.ID) error {
	if len(ids) == 0 {
		return nil
	}
	accounts, err := c.Ledger.Accounts.AccountsByID(ctx, userSub, ids)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if account, ok := accounts[id]; !ok || !account.ownedBy(userSub) {
			return invalid("계정")
		}
	}
	return nil
}

var captureLast4 = regexp.MustCompile(`^[0-9]{4}$`)

// row는 값을 확인하고 원문을 암호화한다. 원문이 있는데 키가 없으면 ErrNotReady이며 아직 아무것도 저장하지 않았다.
func (c *Captures) row(in NewCapture) (CaptureRow, error) {
	row := CaptureRow{NewCapture: in}
	row.Raw = nil
	switch {
	case !in.ID.Valid():
		return row, invalid("결제 식별자")
	case !slices.Contains([]CaptureSource{CaptureNotification, CaptureEmail, CaptureCSV, CaptureNFC}, in.Source):
		return row, invalid("수집 경로")
	case !slices.Contains([]CaptureKind{CapturePayment, CaptureRefund, CaptureCharge, CaptureTransfer, CaptureCancel, CaptureCorrection}, in.Kind):
		return row, invalid("결제 종류")
	case in.CardLast4 != nil && !captureLast4.MatchString(*in.CardLast4):
		return row, invalid("카드 끝자리")
	case len(in.DedupKeys) == 0 || slices.ContainsFunc(in.DedupKeys, func(key []byte) bool { return len(key) != captureKeySize }):
		return row, invalid("중복 키")
	}
	if in.Amount != nil {
		if _, err := money.CurrencyExponent(in.Amount.Currency); err != nil || in.Amount.Minor < 0 || in.Amount.Minor > maxMinor {
			return row, invalid("금액")
		}
	}
	if row.OccurredTZ == "" {
		row.OccurredTZ = homeZone
	}
	if _, err := time.LoadLocation(row.OccurredTZ); err != nil || row.OccurredTZ == "Local" {
		return row, invalid("시간대")
	}
	if in.OccurredAt != nil {
		if year := in.OccurredAt.Year(); year < 1970 || year > 9999 {
			return row, invalid("시각")
		}
		row.OccurredOn = nil // 시각을 알면 날짜는 시간대로 구한다
	} else if in.OccurredOn != nil && !in.OccurredOn.Valid() {
		return row, invalid("날짜")
	}
	row.MerchantText = captureMerchant(in.MerchantText)
	for _, field := range []*string{&row.Detail.ExternalID, &row.Detail.Category, &row.Detail.Subcategory, &row.Detail.Installment,
		&row.Detail.LocalCode, &row.Detail.Rate} {
		*field = clipCapture(*field, captureDetailLimit)
	}
	if row.Detail.Counterparty != nil {
		row.Detail.Counterparty = capturePtr(maskDigits(clipCapture(*row.Detail.Counterparty, captureDetailLimit)))
	}
	if in.Raw == nil || in.Raw.Empty() {
		return row, nil
	}
	if c.Cipher == nil {
		return row, ErrNotReady
	}
	sealed, err := c.Cipher.Seal(captureTable, in.ID, []byte(maskDigits(clipCapture(in.Raw.Reveal(), captureRawLimit))))
	if err != nil {
		return row, err
	}
	until := c.now().AddDate(0, 0, captureRawDays)
	row.Sealed, row.Until = &sealed, &until
	return row, nil
}

// captureMerchant는 가게 이름이다. 명세서에는 긴 이름이 있을 수 있으므로 거절하지 않고 자른다.
func captureMerchant(value *string) *string {
	if value == nil {
		return nil
	}
	name := maskDigits(clipCapture(*value, merchantNameLimit))
	if name == "" {
		return nil
	}
	return &name
}

func clipCapture(value string, limit int) string {
	value = strings.TrimSpace(strings.ToValidUTF8(strings.ReplaceAll(value, "\x00", ""), ""))
	if runes := []rune(value); len(runes) > limit {
		value = strings.TrimSpace(string(runes[:limit]))
	}
	return value
}

func capturePtr[T any](value T) *T { return &value }

// 이어진 숫자 일곱 자리 이상과, 공백이나 하이픈으로 나눈 숫자 묶음이다.
var longDigits = regexp.MustCompile(`[0-9０-９]{7,}|[0-9０-９]{2,6}(?:[-\x{2010}-\x{2015}\x{2212}\x{FF0D} \x{3000}][0-9０-９]{2,6}){1,5}`)

const captureCardDigits = 10 // 나눠 쓴 숫자가 이보다 적으면 날짜나 시각으로 본다

// maskDigits는 카드 번호와 전화번호로 보이는 숫자를 가린다. 앱도 가리지만 규칙이 놓친 숫자가 있을 수 있어 서버에서 한 번 더 가린다.
// 날짜와 쉼표를 넣은 금액은 남긴다.
func maskDigits(value string) string {
	isDigit := func(char rune) bool { return char >= '0' && char <= '9' || char >= '０' && char <= '９' }
	return longDigits.ReplaceAllStringFunc(value, func(found string) string {
		groups := strings.FieldsFunc(found, func(char rune) bool { return !isDigit(char) })
		digits := 0
		for _, group := range groups {
			digits += len([]rune(group))
		}
		date := len(groups) > 1 && len([]rune(groups[0])) == 4 &&
			!slices.ContainsFunc(groups[1:], func(group string) bool { return len([]rune(group)) != 2 })
		if len(groups) > 1 && (digits < captureCardDigits || date) {
			return found
		}
		return strings.Map(func(char rune) rune {
			if isDigit(char) {
				return '*'
			}
			return char
		}, found)
	})
}
