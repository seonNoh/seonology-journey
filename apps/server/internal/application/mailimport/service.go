package mailimport

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/net/html"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/receipts"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/secret"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/receipt"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const (
	// PollJob은 새 메일의 목록만 확인하고 메일마다 ImportJob을 등록한다. 1분마다 실행하며 처음에는 꺼져 있다.
	PollJob = "mail.poll"
	// ImportJob은 메일 한 통을 처리한다.
	ImportJob = "mail.import"
)

const (
	rawTable     = "mail_messages"     // 암호화의 추가 인증 자료에 넣는 표 이름
	rawRetention = 90 * 24 * time.Hour // 지나면 system.cleanup이 본문과 제목을 비운다

	pollLimit     = 50
	maxPDFs       = 5
	maxPDFBytes   = 20 << 20 // 스캔 하나의 파일 크기 상한과 같다
	readTimeout   = 40 * time.Second
	finishTimeout = 5 * time.Second
	textLimit     = 200
	mimePDF       = "application/pdf"
)

// mail_messages.failure_code에 저장하는 값이다.
const (
	failMissing    = "MESSAGE_MISSING" // 처리하기 전에 메일함에서 지웠다
	failModel      = "MODEL_UNAVAILABLE"
	failFormat     = "RESPONSE_FORMAT"
	failProcessing = "PROCESSING_FAILED"
)

// ErrUnreadable은 모델이 답을 거절했거나 답의 형식이 틀린 경우이다. 다시 불러도 같으므로 재시도하지 않는다.
var ErrUnreadable = errors.New("메일에서 읽은 답을 쓸 수 없습니다")

var masked = slog.StringValue("***")

type Kind string

const (
	KindPayment Kind = "payment"
	KindBooking Kind = "booking"
	KindReceipt Kind = "receipt"
	KindOther   Kind = "other"
)

type State string

const (
	StateQueued State = "queued"
	StateDone   State = "done"
	StateFailed State = "failed"
)

// Message는 처리한 메일이다. 본문, 수신 주소, Message-ID는 넣지 않는다.
type Message struct {
	ID          domain.ID
	ReceivedAt  time.Time
	Subject     *string // 보관 기간이 지나면 nil
	Kind        *Kind
	State       State
	FailureCode *string
	ScanIDs     []domain.ID
	CaptureIDs  []domain.ID
}

// LogValue는 제목이 로그에 남지 않게 한다.
func (m Message) LogValue() slog.Value { return slog.StringValue(m.ID.String()) }

// UseCases는 HTTP가 쓰는 메일 목록이다. *Service가 구현한다.
type UseCases interface {
	// ListMessages는 내가 전달한 메일을 새것부터 반환한다.
	ListMessages(ctx context.Context, userSub string, page ports.PageRequest) (ports.Page[Message], error)
}

// Envelope는 받을 메일인지 판정하는 머리글이다. AuthResults는 맨 위의 Authentication-Results 하나이다.
type Envelope struct {
	ID          string // JMAP의 메일 ID
	MessageID   string
	From        []string
	AuthResults string
	ReceivedAt  time.Time
}

// Attachment는 첨부 파일이다. 파일 이름에는 개인 자료가 있을 수 있어 확장자만 확인한다.
type Attachment struct {
	BlobID   string
	MIMEType string
	PDFName  bool
	Size     int64
}

// Content는 메일 한 통의 내용이다.
type Content struct {
	Subject     secret.Text
	HTML        secret.Text
	Text        secret.Text
	Attachments []Attachment
}

// NewContent는 저장할 수 없는 문자 U+0000을 지운다.
func NewContent(subject, markup, plain string) Content {
	clean := func(value string) secret.Text { return secret.NewText(strings.ReplaceAll(value, "\x00", "")) }
	return Content{Subject: clean(subject), HTML: clean(markup), Text: clean(plain)}
}

// MailText는 모델에 보내는 글이다. 그림과 링크의 주소는 들어 있지 않다.
type MailText struct {
	Subject    secret.Text
	Body       secret.Text
	ReceivedAt time.Time
}

// Reading은 메일에서 읽은 결제와 예약이다. 값은 메일에 적힌 글자이며 저장하기 전에 확인한다.
type Reading struct {
	Kind     Kind
	Payments []Payment
	Bookings []Booking
}

type Payment struct {
	Kind     string // payment, refund, cancel
	Merchant *string
	Amount   json.Number
	Currency string
	Date     *string // YYYY-MM-DD
	Time     *string // HH:MM
	Last4    *string
}

// Booking의 Start와 End는 현지 시각이고 시간대가 없을 수 있다.
type Booking struct {
	Cancelled      bool
	Category       domain.CardCategory
	Title          string
	Reference      *string
	Start          *string
	End            *string
	Country        string // ISO 3166-1 alpha-2
	PlaceName      *string
	PlaceNameLocal *string
	Cost           *json.Number
	Currency       *string
	Seat           *string
	Room           *string
	Transit        *domain.TransitDetails // schema.org에서만 읽는다
}

func (Envelope) LogValue() slog.Value   { return masked }
func (Attachment) LogValue() slog.Value { return masked }
func (Content) LogValue() slog.Value    { return masked }
func (MailText) LogValue() slog.Value   { return masked }
func (Reading) LogValue() slog.Value    { return masked }
func (Payment) LogValue() slog.Value    { return masked }
func (Booking) LogValue() slog.Value    { return masked }

// Mailbox는 수신 계정이다. outbound/jmap이 구현한다.
type Mailbox interface {
	// Pending은 아직 확인하지 않은 메일을 오래된 것부터 반환한다.
	Pending(ctx context.Context, limit int) ([]Envelope, error)
	// MarkPolled는 확인한 메일을 다음 Pending에서 뺀다.
	MarkPolled(ctx context.Context, ids []string) error
	// Fetch는 메일이 없으면 domain.ErrNotFound이다.
	Fetch(ctx context.Context, id string) (Content, error)
	Download(ctx context.Context, attachment Attachment, limit int64) ([]byte, error)
}

// Reader는 본문의 글자를 모델로 읽는다. outbound/ai가 구현한다.
type Reader interface {
	ReadMail(ctx context.Context, in MailText) (Reading, error)
}

// Scans는 첨부와 예약을 스캔으로 저장한다. *receipts.Service가 구현한다.
type Scans interface {
	CreateScan(ctx context.Context, userSub string, in receipts.ScanInput) (receipts.ScanCreated, error)
	SubmitScan(ctx context.Context, userSub string, id domain.ID) (receipts.Scan, error)
	AddMailBooking(ctx context.Context, userSub string, in receipts.MailBooking) (bool, error)
}

// Files는 첨부 파일을 저장한다. ports.StoragePort의 일부이다.
type Files interface {
	PutObject(ctx context.Context, key, mimeType string, body io.Reader) error
}

// NewMessage의 Keys는 지금 키와 이전 키로 만든 Message-ID의 해시이다. 첫 값을 저장하고 모든 값으로 중복을 찾는다.
type NewMessage struct {
	ID         domain.ID
	OwnerSub   string
	Keys       [][]byte
	ReceivedAt time.Time
	ExpiresAt  time.Time
}

// Outcome은 처리를 마친 메일에 저장하는 값이다. Subject와 Raw의 KeyID는 같다.
type Outcome struct {
	ID          domain.ID
	Kind        *Kind
	State       State
	FailureCode *string
	Subject     *secret.Sealed
	Raw         *secret.Sealed
}

// Stored는 제목을 풀기 전의 메일이다.
type Stored struct {
	Message
	SealedSubject *secret.Sealed
}

// Repo는 메일의 저장소이다. postgres/mailimport의 Store가 구현한다.
type Repo interface {
	// Owner는 사용자 이름의 식별자이다. 없으면 domain.ErrNotFound이다.
	Owner(ctx context.Context, username string) (string, error)
	// Create는 이미 처리한 메일이면 저장하지 않고 false를 반환한다.
	Create(ctx context.Context, message NewMessage) (bool, error)
	Message(ctx context.Context, userSub string, id domain.ID) (Message, error)
	// Lock은 트랜잭션 안에서 행을 잠그고 읽는다.
	Lock(ctx context.Context, userSub string, id domain.ID) (Message, error)
	Finish(ctx context.Context, userSub string, outcome Outcome) error
	// List는 본인의 메일만 새것부터 반환한다.
	List(ctx context.Context, userSub string, page ports.PageRequest) (ports.Page[Stored], error)
}

type Service struct {
	Config   Config
	Tx       ports.TxManager
	Repo     Repo
	Jobs     kit.JobQueue
	Cipher   secret.Cipher
	Hasher   secret.Hasher
	Captures ledger.CaptureSink
	Mailbox  Mailbox // 설정이 없으면 nil
	Reader   Reader  // nil이면 schema.org와 첨부만 읽는다
	Scans    Scans
	Files    Files
	Log      *slog.Logger
	Now      func() time.Time // 시험에서만 바꾼다. nil이면 time.Now이다
}

var _ UseCases = (*Service)(nil)

func (s *Service) log() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.Default()
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func newID() (domain.ID, error) {
	id, err := uuid.NewV7()
	return domain.ID(id), err
}

// JobHandlers는 작업 종류별 처리 함수이다.
func (s *Service) JobHandlers() map[string]func(context.Context, domain.OutboxJob) error {
	return map[string]func(context.Context, domain.OutboxJob) error{PollJob: s.poll, ImportJob: s.importMail}
}

// ListMessages는 제목을 풀 수 없으면 비운다. 키를 잃어도 목록은 볼 수 있다.
func (s *Service) ListMessages(ctx context.Context, userSub string, page ports.PageRequest) (ports.Page[Message], error) {
	stored, err := s.Repo.List(ctx, userSub, page)
	if err != nil {
		return ports.Page[Message]{}, err
	}
	result := ports.Page[Message]{NextCursor: stored.NextCursor, Items: make([]Message, 0, len(stored.Items))}
	for _, item := range stored.Items {
		if item.SealedSubject != nil && s.Cipher != nil {
			if subject, err := s.Cipher.Open(rawTable, item.ID, *item.SealedSubject); err == nil {
				item.Subject = pointer(string(subject))
			}
		}
		result.Items = append(result.Items, item.Message)
	}
	return result, nil
}

func pointer[T any](value T) *T { return &value }

// importPayload에는 식별자만 넣는다. 작업의 내용은 암호화하지 않는다.
type importPayload struct {
	MailID  domain.ID `json:"mail_id"`
	EmailID string    `json:"email_id"`
}

// poll은 설정이나 암호화 키가 없으면 아무것도 하지 않고 끝낸다.
func (s *Service) poll(ctx context.Context, _ domain.OutboxJob) error {
	if !s.Config.Enabled() || s.Mailbox == nil || s.Hasher == nil {
		return nil
	}
	if _, err := s.Hasher.Hash(secret.MailMessage, nil); errors.Is(err, domain.ErrProviderUnavailable) {
		return nil
	}
	envelopes, err := s.Mailbox.Pending(ctx, pollLimit)
	if err != nil {
		return err
	}
	rejected := 0
	polled := make([]string, 0, len(envelopes))
	for _, envelope := range envelopes {
		accepted, err := s.accept(ctx, envelope)
		if err != nil {
			return err
		}
		if !accepted {
			rejected++
		}
		polled = append(polled, envelope.ID)
	}
	if rejected > 0 { // 보낸 사람과 이유는 남기지 않는다
		s.log().Warn("mail rejected", "count", rejected)
	}
	return s.Mailbox.MarkPolled(ctx, polled)
}

// accept는 수신 조건을 모두 만족하는 메일의 처리를 등록한다. 만족하지 않으면 아무것도 저장하지 않고 false를 반환한다.
func (s *Service) accept(ctx context.Context, envelope Envelope) (bool, error) {
	username, ok := Sender(s.Config, envelope)
	if !ok || envelope.ID == "" {
		return false, nil
	}
	owner, err := s.Repo.Owner(ctx, username)
	if errors.Is(err, domain.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	key := "message:" + envelope.MessageID
	if envelope.MessageID == "" {
		key = "email:" + envelope.ID
	}
	keys, err := s.Hasher.Hashes(secret.MailMessage, []byte(key))
	if err != nil {
		return false, err
	}
	id, err := newID()
	if err != nil {
		return false, err
	}
	received := envelope.ReceivedAt
	if received.IsZero() {
		received = s.now()
	}
	return true, s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		added, err := s.Repo.Create(ctx, NewMessage{ID: id, OwnerSub: owner, Keys: keys, ReceivedAt: received, ExpiresAt: s.now().Add(rawRetention)})
		if err != nil || !added {
			return err
		}
		_, err = s.Jobs.EnqueueJob(ctx, kit.Job{Type: ImportJob, DedupKey: ImportJob + ":" + id.String(),
			Payload: importPayload{MailID: id, EmailID: envelope.ID}, OwnerSub: &owner})
		return err
	})
}

// Sender는 수신 조건을 확인하고 메일을 전달한 사용자의 이름을 반환한다.
//
//  1. 맨 위의 Authentication-Results를 우리 서버가 적었다.
//  2. From의 도메인으로 서명한 DKIM이 통과했다.
//  3. 전달한 사람이 허용한 주소이다. 직접 전달하면 From이고, 자동 전달이면 SPF를 통과한 봉투의 발신 주소이다.
//
// X-Forwarded-For는 누구나 적을 수 있으므로 보지 않는다.
func Sender(cfg Config, envelope Envelope) (string, bool) {
	if len(envelope.From) != 1 {
		return "", false
	}
	from := strings.ToLower(strings.TrimSpace(envelope.From[0]))
	host := addressDomain(from)
	auth, ok := parseAuthResults(envelope.AuthResults, cfg.AuthservID)
	if !ok || host == "" || !slices.Contains(auth.signed, host) {
		return "", false
	}
	if username, ok := cfg.Senders[from]; ok {
		return username, true
	}
	username, ok := cfg.Senders[forwarder(auth.mailFrom)]
	return username, ok
}

func addressDomain(address string) string {
	at := strings.LastIndexByte(address, '@')
	if at < 0 {
		return ""
	}
	return strings.TrimSuffix(address[at+1:], ".")
}

// forwarder는 Gmail이 자동 전달할 때 쓰는 "이름+caf_=받는사람=도메인@gmail.com"에서 원래 주소를 꺼낸다.
// 이 형식은 실제 메일로 확인하지 못했다. 다른 형식이면 허용 주소와 같지 않으므로 거절된다.
func forwarder(mailFrom string) string {
	at := strings.LastIndexByte(mailFrom, '@')
	if at < 0 {
		return ""
	}
	local, _, _ := strings.Cut(mailFrom[:at], "+caf_=")
	return local + mailFrom[at:]
}

// authResults의 signed는 DKIM이 통과한 도메인이고 mailFrom은 SPF가 통과한 봉투의 발신 주소이다.
type authResults struct {
	signed   []string
	mailFrom string
}

// parseAuthResults는 RFC 8601의 머리글을 읽는다. 형식이 틀리거나 우리 서버의 값이 아니면 false이다.
//
// 봉투의 주소처럼 보낸 사람이 정한 글자가 들어 있으므로 좁게 읽는다. Stalwart는 DKIM, SPF 순서로 적으므로
// 첫 SPF 뒤에 나온 DKIM은 쓰지 않고, 발신 주소가 두 번 나오면 둘 다 쓰지 않는다.
func parseAuthResults(value, authserv string) (authResults, bool) {
	var result authResults
	parts, ok := splitResults(value)
	if !ok || authserv == "" || len(parts[0]) == 0 || !strings.EqualFold(parts[0][0], authserv) {
		return result, false
	}
	senders, spf := 0, false
	for _, tokens := range parts[1:] {
		if len(tokens) == 0 {
			continue
		}
		method, outcome, _ := strings.Cut(strings.ToLower(tokens[0]), "=")
		properties := map[string]string{}
		for _, token := range tokens[1:] {
			name, value, ok := strings.Cut(token, "=")
			name = strings.ToLower(name)
			if _, repeated := properties[name]; !ok || repeated {
				return authResults{}, false
			}
			properties[name] = strings.ToLower(value)
			if name == "smtp.mailfrom" {
				senders++
			}
		}
		switch {
		case method == "spf":
			spf = true
			if outcome == "pass" && properties["smtp.mailfrom"] != "" {
				result.mailFrom = properties["smtp.mailfrom"]
			}
		case method == "dkim" && outcome == "pass" && !spf:
			// header.i는 서명에 i=가 있을 때 header.d 대신 나온다. 그 도메인은 d와 같거나 d의 하위 도메인이다.
			signer := properties["header.d"]
			if signer == "" {
				signer = addressDomain(properties["header.i"])
			}
			if signer != "" {
				result.signed = append(result.signed, strings.TrimSuffix(signer, "."))
			}
		}
	}
	if senders > 1 {
		result.mailFrom = ""
	}
	return result, true
}

// splitResults는 머리글을 세미콜론과 공백으로 나눈다. 괄호 안의 설명은 버리고 따옴표 안의 글자는 나누지 않는다.
// 반환하는 항목은 항상 하나 이상이다.
func splitResults(value string) ([][]string, bool) {
	parts := [][]string{nil}
	var token strings.Builder
	started, quoted, escaped, depth := false, false, false, 0
	end := func() {
		if started {
			parts[len(parts)-1] = append(parts[len(parts)-1], token.String())
			token.Reset()
			started = false
		}
	}
	for _, char := range value {
		switch {
		case escaped:
			escaped = false
			if depth == 0 {
				token.WriteRune(char)
			}
		case char == '\\' && (quoted || depth > 0):
			escaped = true
		case depth > 0:
			switch char {
			case '(':
				depth++
			case ')':
				depth--
			}
		case char == '"':
			quoted, started = !quoted, true
		case quoted:
			token.WriteRune(char)
		case char == '(':
			end()
			depth++
		case char == ')':
			return parts, false
		case char == ';':
			end()
			parts = append(parts, nil)
		case char == ' ' || char == '\t' || char == '\r' || char == '\n':
			end()
		default:
			started = true
			token.WriteRune(char)
		}
	}
	end()
	return parts, !quoted && !escaped && depth == 0
}

// importMail은 메일 한 통을 처리한다. 마지막 시도까지 실패하면 메일에 이유를 적고 작업은 정상으로 끝낸다.
func (s *Service) importMail(ctx context.Context, job domain.OutboxJob) error {
	var payload importPayload
	if err := json.Unmarshal(job.Payload, &payload); err != nil || job.OwnerSub == nil || !payload.MailID.Valid() || payload.EmailID == "" {
		return fmt.Errorf("%w: %s 작업", domain.ErrValidation, ImportJob)
	}
	owner := *job.OwnerSub
	message, err := s.Repo.Message(ctx, owner, payload.MailID)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil || message.State != StateQueued {
		return err
	}
	last := job.MaxAttempts > 0 && job.Attempts >= job.MaxAttempts
	var content Content
	if s.Mailbox == nil { // 메일을 등록한 뒤 설정을 지웠다
		err = fmt.Errorf("%w: 메일 설정 없음", domain.ErrProviderUnavailable)
	} else {
		content, err = s.Mailbox.Fetch(ctx, payload.EmailID)
	}
	if errors.Is(err, domain.ErrNotFound) {
		return s.fail(ctx, owner, Outcome{ID: message.ID}, failMissing)
	}
	if err == nil {
		err = s.process(ctx, owner, message, content, last)
	}
	if err == nil || !last || errors.Is(err, context.Canceled) {
		return err
	}
	return s.fail(ctx, owner, s.seal(message.ID, content), failProcessing)
}

func (s *Service) fail(ctx context.Context, owner string, outcome Outcome, code string) error {
	s.log().Warn("mail import failed", "mail_id", outcome.ID.String(), "code", code)
	outcome.State, outcome.FailureCode = StateFailed, &code
	save, cancel := context.WithTimeout(context.WithoutCancel(ctx), finishTimeout)
	defer cancel()
	return s.finish(save, owner, outcome, nil)
}

// finish는 아직 처리하지 않은 메일일 때만 save와 결과를 한 트랜잭션으로 저장한다.
func (s *Service) finish(ctx context.Context, owner string, outcome Outcome, save func(context.Context) error) error {
	return s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		current, err := s.Repo.Lock(ctx, owner, outcome.ID)
		if errors.Is(err, domain.ErrNotFound) {
			return nil
		}
		if err != nil || current.State != StateQueued {
			return err
		}
		if save != nil {
			if err := save(ctx); err != nil {
				return err
			}
		}
		return s.Repo.Finish(ctx, owner, outcome)
	})
}

// seal은 본문과 제목을 암호화한다. 키가 없으면 둘 다 저장하지 않는다.
func (s *Service) seal(id domain.ID, content Content) Outcome {
	outcome := Outcome{ID: id}
	body := content.HTML
	if body.Empty() {
		body = content.Text
	}
	raw, err := s.Cipher.Seal(rawTable, id, []byte(body.Reveal()))
	if err != nil {
		return outcome
	}
	outcome.Raw = &raw
	if !content.Subject.Empty() {
		if subject, err := s.Cipher.Seal(rawTable, id, []byte(content.Subject.Reveal())); err == nil {
			outcome.Subject = &subject
		}
	}
	return outcome
}

func (s *Service) process(ctx context.Context, owner string, message Message, content Content, last bool) error {
	outcome := s.seal(message.ID, content)
	scans, err := s.attach(ctx, owner, message, content.Attachments)
	if err != nil {
		return err
	}
	reading, err := s.read(ctx, message, content)
	code := ""
	switch {
	case err == nil:
	case errors.Is(err, ErrUnreadable):
		code = failFormat
	case last && !errors.Is(err, context.Canceled):
		code = failModel
	default:
		return err
	}
	if code != "" && len(scans) == 0 {
		return s.fail(ctx, owner, outcome, code)
	}
	captures, err := newCaptures(owner, message, reading.Payments)
	if err != nil {
		return err
	}
	var bookings []receipts.MailBooking
	for _, booking := range reading.Bookings {
		if draft, ok := booking.draft(); ok {
			bookings = append(bookings, receipts.MailBooking{MailID: message.ID, Draft: draft, Cancel: booking.Cancelled})
		}
	}
	kind := KindOther
	switch {
	case len(bookings) > 0:
		kind = KindBooking
	case len(captures) > 0 && reading.Kind != KindReceipt:
		kind = KindPayment
	case len(captures) > 0 || len(scans) > 0:
		kind = KindReceipt
	}
	outcome.State, outcome.Kind = StateDone, &kind
	// 본문의 예약을 먼저 저장해야 첨부를 인식할 때 같은 예약을 찾아 건너뛸 수 있다.
	return s.finish(ctx, owner, outcome, func(ctx context.Context) error {
		for _, booking := range bookings {
			if _, err := s.Scans.AddMailBooking(ctx, owner, booking); err != nil {
				return err
			}
		}
		for _, id := range scans {
			if _, err := s.Scans.SubmitScan(ctx, owner, id); err != nil {
				return err
			}
		}
		if len(captures) == 0 {
			return nil
		}
		_, err := s.Captures.SaveCaptures(ctx, owner, captures)
		return err
	})
}

// attach는 PDF마다 스캔을 만들고 파일을 저장한다. 제출은 결과를 저장하는 트랜잭션에서 한다.
func (s *Service) attach(ctx context.Context, owner string, message Message, attachments []Attachment) ([]domain.ID, error) {
	var ids []domain.ID
	for _, attachment := range attachments {
		if attachment.MIMEType != mimePDF && !attachment.PDFName || attachment.Size > maxPDFBytes || len(ids) == maxPDFs {
			continue
		}
		data, err := s.Mailbox.Download(ctx, attachment, maxPDFBytes)
		if errors.Is(err, domain.ErrNotFound) || errors.Is(err, domain.ErrValidation) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !bytes.HasPrefix(data, []byte("%PDF-")) {
			continue
		}
		sum := sha256.Sum256(data)
		id := scanID(message.ID, sum)
		if slices.Contains(ids, id) {
			continue
		}
		// 메일 목록과 결제처럼 전달한 본인에게만 보인다. 본인이 확인할 때 공개할지 정한다.
		created, err := s.Scans.CreateScan(ctx, owner, receipts.ScanInput{ID: id, Source: receipts.SourceEmail, MailID: &message.ID,
			Visibility: pointer(ledger.VisibilityPrivate),
			Files:      []receipts.ScanFileInput{{Page: 1, MIMEType: mimePDF, ByteSize: int64(len(data)), SHA256Hex: hex.EncodeToString(sum[:])}}})
		if err != nil {
			return nil, err
		}
		if created.Scan.State == receipts.ScanUploading {
			if err := s.Files.PutObject(ctx, created.Scan.Files[0].R2Key, mimePDF, bytes.NewReader(data)); err != nil {
				return nil, fmt.Errorf("%w: 첨부 저장", domain.ErrProviderUnavailable)
			}
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// scanID는 메일과 파일로 정하는 UUIDv7이다. 작업을 다시 실행해도 같은 스캔을 이어서 쓴다.
func scanID(mailID domain.ID, file [sha256.Size]byte) domain.ID {
	sum := sha256.Sum256(slices.Concat(mailID[:], file[:]))
	id := mailID // 앞의 6바이트는 시각이다
	copy(id[6:], sum[:])
	id[6], id[8] = 0x70|id[6]&0x0f, 0x80|id[8]&0x3f
	return id
}

// read는 schema.org의 예약을 먼저 찾고, 없으면 글자만 모델에 보낸다.
func (s *Service) read(ctx context.Context, message Message, content Content) (Reading, error) {
	if bookings := structuredBookings(content.HTML.Reveal()); len(bookings) > 0 {
		return Reading{Kind: KindBooking, Bookings: bookings}, nil
	}
	body := content.Text.Reveal()
	if !content.HTML.Empty() {
		body = PlainText(content.HTML.Reveal())
	}
	if s.Reader == nil || strings.TrimSpace(body) == "" {
		return Reading{Kind: KindOther}, nil
	}
	limited, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	reading, err := s.Reader.ReadMail(limited, MailText{Subject: content.Subject, Body: secret.NewText(body), ReceivedAt: message.ReceivedAt})
	if err != nil {
		if ctx.Err() != nil {
			return Reading{}, ctx.Err()
		}
		return Reading{}, err
	}
	reading.verify(content.Subject.Reveal() + "\n" + body)
	return reading, nil
}

// verify는 메일에 없는 금액과 예약 번호를 버린다. 모델이 지어낸 값이다.
func (r *Reading) verify(source string) {
	numbers, letters := printedNumbers(source), receipts.NormalizeReference(source)
	r.Payments = slices.DeleteFunc(r.Payments, func(payment Payment) bool { return !numbers[amountDigits(payment.Amount.String())] })
	for i := range r.Bookings {
		booking := &r.Bookings[i]
		if booking.Cost != nil && !numbers[amountDigits(booking.Cost.String())] {
			booking.Cost = nil
		}
		if booking.Reference != nil && !strings.Contains(letters, receipts.NormalizeReference(*booking.Reference)) {
			booking.Reference = nil
		}
	}
}

var numberPattern = regexp.MustCompile(`[0-9０-９]+(?:[.,，．][0-9０-９]+)*`)

// printedNumbers는 글에 적힌 숫자이다. 자릿수를 나누는 쉼표는 뺀다.
func printedNumbers(source string) map[string]bool {
	numbers := map[string]bool{}
	for _, number := range numberPattern.FindAllString(source, -1) {
		numbers[amountDigits(strings.NewReplacer(",", "", "，", "", "．", ".").Replace(number))] = true
	}
	return numbers
}

func digitsOf(value string) string {
	return strings.Map(func(char rune) rune {
		if char >= '０' && char <= '９' {
			char -= '０' - '0'
		}
		if char < '0' || char > '9' {
			return -1
		}
		return char
	}, value)
}

// amountDigits는 소수점을 남긴 숫자이다. 1200.00과 1200을 같은 값으로 본다.
func amountDigits(value string) string {
	whole, fraction, _ := strings.Cut(value, ".")
	if fraction = strings.TrimRight(digitsOf(fraction), "0"); fraction != "" {
		return digitsOf(whole) + "." + fraction
	}
	return digitsOf(whole)
}

// short는 공백을 줄이고 길이를 제한한다. 남는 글자가 없으면 nil이다.
func short(value *string) *string {
	if value == nil {
		return nil
	}
	runes := []rune(strings.Join(strings.Fields(strings.ReplaceAll(*value, "\x00", "")), " "))
	if len(runes) == 0 {
		return nil
	}
	return pointer(string(runes[:min(len(runes), textLimit)]))
}

// zoneOf는 시간대가 없는 시각의 시간대이다. 나라를 모르면 영수증과 같이 일본으로 보고, 다른 나라이면 nil이다.
func zoneOf(country, currency string) *time.Location {
	name := ""
	switch strings.ToUpper(strings.TrimSpace(country)) {
	case "JP", "JPN", "JAPAN", "日本":
		name = "Asia/Tokyo"
	case "KR", "KOR", "KOREA", "SOUTH KOREA", "대한민국", "한국":
		name = "Asia/Seoul"
	case "":
		name = "Asia/Tokyo"
		if currency == "KRW" {
			name = "Asia/Seoul"
		}
	default:
		return nil
	}
	zone, err := time.LoadLocation(name)
	if err != nil {
		return nil
	}
	return zone
}

func parseTime(value *string, zone *time.Location) *time.Time {
	if value == nil {
		return nil
	}
	raw := strings.TrimSpace(*value)
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04Z07:00", "2006-01-02T15:04:05-0700", "2006-01-02T15:04-0700"} {
		if at, err := time.Parse(layout, raw); err == nil {
			return &at
		}
	}
	if zone == nil {
		return nil
	}
	for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04", time.DateTime, "2006-01-02 15:04", time.DateOnly} {
		if at, err := time.ParseInLocation(layout, raw, zone); err == nil {
			return &at
		}
	}
	return nil
}

// currencyOf는 일정 카드에 저장할 수 있는 통화이다. 카드는 엔과 원만 받는다.
func currencyOf(value *string) *string {
	if value == nil {
		return nil
	}
	code := strings.ToUpper(strings.TrimSpace(*value))
	if !domain.Currency(code).Valid() {
		return nil
	}
	return &code
}

// draft는 일정 카드의 초안이다. 쓸 수 없는 값은 비우고, 이름이 없으면 초안을 만들지 않는다.
func (b Booking) draft() (domain.VoucherDraft, bool) {
	currency := currencyOf(b.Currency)
	code := ""
	if currency != nil {
		code = *currency
	}
	zone := zoneOf(b.Country, code)
	title := short(&b.Title)
	if title == nil {
		title = short(b.PlaceName)
	}
	if title == nil {
		return domain.VoucherDraft{}, false
	}
	draft := domain.VoucherDraft{Category: b.Category, Title: *title, BookingRef: short(b.Reference), StartAt: parseTime(b.Start, zone),
		EndAt: parseTime(b.End, zone), PlaceName: short(b.PlaceName), PlaceNameLocal: short(b.PlaceNameLocal)}
	if draft.StartAt != nil && draft.EndAt != nil && draft.EndAt.Before(*draft.StartAt) {
		draft.EndAt = nil
	}
	if b.Cost != nil && currency != nil && amountPattern.MatchString(b.Cost.String()) { // 통화를 모르면 카드가 엔으로 저장된다
		amount := new(domain.Amount)
		if amount.UnmarshalJSON([]byte(b.Cost.String())) == nil && *amount >= 0 {
			draft.CostAmount, draft.CostCurrency = amount, currency
		}
	}
	switch b.Category {
	case domain.CategoryTransit:
		details := new(domain.TransitDetails)
		if b.Transit != nil {
			*details = *b.Transit
		}
		details.SeatInfo = short(b.Seat)
		draft.Details = details
	case domain.CategoryLodging:
		draft.Details = &domain.LodgingDetails{RoomType: short(b.Room)}
	case domain.CategoryDining:
		draft.Details = &domain.DiningDetails{}
	case domain.CategorySchedule:
		draft.Details = &domain.ScheduleDetails{}
	default:
		return domain.VoucherDraft{}, false
	}
	return draft, draft.Details.Validate() == nil
}

// amountPattern은 금액으로 받는 숫자이다. 지수를 받으면 짧은 글자로 아주 큰 수를 만들 수 있다.
var amountPattern = regexp.MustCompile(`^[0-9]{1,15}(\.[0-9]{1,4})?$`)

var captureKinds = map[string]ledger.CaptureKind{"payment": ledger.CapturePayment, "refund": ledger.CaptureRefund, "cancel": ledger.CaptureCancel}

// newCaptures는 결제를 수집 기록으로 바꾼다. 금액이나 통화를 읽을 수 없는 결제는 뺀다.
// 원문은 mail_messages에 있으므로 수집 기록에는 넣지 않는다.
func newCaptures(owner string, message Message, payments []Payment) ([]ledger.NewCapture, error) {
	var captures []ledger.NewCapture
	for i, payment := range payments {
		currency, kind := strings.ToUpper(strings.TrimSpace(payment.Currency)), captureKinds[payment.Kind]
		if kind == "" || !amountPattern.MatchString(payment.Amount.String()) {
			continue
		}
		exponent, err := money.CurrencyExponent(currency)
		if err != nil {
			continue
		}
		minor, err := receipt.MinorUnits(payment.Amount, exponent)
		if err != nil || minor <= 0 {
			continue
		}
		zone := zoneOf("", currency)
		if zone == nil {
			return nil, errors.New("시간대 자료 없음")
		}
		id, err := newID()
		if err != nil {
			return nil, err
		}
		capture := ledger.NewCapture{ID: id, Source: ledger.CaptureEmail, Kind: kind, Amount: &money.Money{Minor: minor, Currency: currency},
			MerchantText: short(payment.Merchant), OccurredTZ: zone.String(), MailID: &message.ID,
			DedupKeys: [][]byte{secret.Digest(owner, string(ledger.CaptureEmail), message.ID.String(), fmt.Sprint(i))}}
		if last4 := payment.Last4; last4 != nil && len(*last4) == 4 && digitsOf(*last4) == *last4 {
			capture.CardLast4 = last4
		}
		on := domain.Date(message.ReceivedAt.In(zone).Format(time.DateOnly))
		if payment.Date != nil && domain.Date(*payment.Date).Valid() {
			on = domain.Date(*payment.Date)
			if payment.Time != nil {
				if at, err := time.ParseInLocation("2006-01-02 15:04", *payment.Date+" "+*payment.Time, zone); err == nil {
					capture.OccurredAt = &at
				}
			}
		}
		capture.OccurredOn = &on
		captures = append(captures, capture)
	}
	return captures, nil
}

const (
	maxDepth      = 8    // schema.org 객체를 따라가는 깊이
	maxProperties = 2000 // 본문 하나에서 읽는 microdata 속성 수
	maxValue      = 4096 // 속성 하나에서 읽는 글자와 요소의 양
)

// node는 JSON-LD의 객체이다. microdata도 같은 모양으로 바꿔 읽는다.
type node map[string]any

// structuredBookings는 본문의 schema.org 예약을 읽는다. 본문에 적힌 주소는 열지 않는다.
func structuredBookings(source string) []Booking {
	if !strings.Contains(source, "schema.org") {
		return nil
	}
	document, err := html.Parse(strings.NewReader(source))
	if err != nil {
		return nil
	}
	var roots []any
	properties := maxProperties
	var find func(*html.Node)
	find = func(element *html.Node) {
		if element.Type == html.ElementNode {
			if element.Data == "script" {
				if kind, _ := attribute(element, "type"); strings.EqualFold(strings.TrimSpace(kind), "application/ld+json") {
					decoder := json.NewDecoder(strings.NewReader(innerText(element, len(source))))
					decoder.UseNumber()
					var value any
					if decoder.Decode(&value) == nil {
						roots = append(roots, value)
					}
				}
				return
			}
			if _, ok := attribute(element, "itemscope"); ok {
				roots = append(roots, microdata(element, 0, &properties))
				return
			}
		}
		for child := element.FirstChild; child != nil; child = child.NextSibling {
			find(child)
		}
	}
	find(document)
	var bookings []Booking
	var collect func(any, int)
	collect = func(value any, depth int) {
		if depth > maxDepth || len(bookings) >= 20 {
			return
		}
		switch value := value.(type) {
		case []any:
			for _, item := range value {
				collect(item, depth+1)
			}
		case map[string]any:
			current := node(value)
			if kind := current.kind(); strings.HasSuffix(kind, "Reservation") {
				if booking, ok := current.booking(kind); ok {
					bookings = append(bookings, booking)
				}
				return
			}
			for _, name := range []string{"@graph", "subReservation", "mainEntity", "about"} {
				collect(value[name], depth+1)
			}
		}
	}
	collect(roots, 0)
	return bookings
}

func attribute(element *html.Node, name string) (string, bool) {
	for _, attribute := range element.Attr {
		if attribute.Key == name {
			return attribute.Val, true
		}
	}
	return "", false
}

func innerText(element *html.Node, limit int) string {
	var content strings.Builder
	var visit func(*html.Node)
	visit = func(current *html.Node) {
		if limit--; limit < 0 {
			return
		}
		if current.Type == html.TextNode {
			text := current.Data
			if strings.TrimSpace(text) == "" {
				text = " "
			}
			text = text[:min(len(text), limit+1)]
			limit -= len(text)
			content.WriteString(text)
		}
		for child := current.FirstChild; child != nil && limit > 0; child = child.NextSibling {
			visit(child)
		}
	}
	visit(element)
	return strings.ToValidUTF8(content.String(), "")
}

// microdata는 itemscope 하나를 JSON-LD와 같은 모양의 객체로 바꾼다. 예약에 필요한 깊이보다 깊은 객체는 읽지 않는다.
func microdata(scope *html.Node, depth int, left *int) map[string]any {
	kind, _ := attribute(scope, "itemtype")
	item := map[string]any{"@type": kind}
	var visit func(*html.Node)
	visit = func(element *html.Node) {
		for child := element.FirstChild; child != nil && *left > 0; child = child.NextSibling {
			if child.Type != html.ElementNode {
				continue
			}
			names, _ := attribute(child, "itemprop")
			_, nested := attribute(child, "itemscope")
			fields := slices.DeleteFunc(strings.Fields(names), func(name string) bool { _, ok := item[name]; return ok })
			if len(fields) > 0 && (!nested || depth < maxDepth) {
				*left--
				var value any // 이름이 여러 개여도 한 번만 읽는다
				if nested {
					value = microdata(child, depth+1, left)
				} else {
					value = propertyValue(child)
				}
				for _, name := range fields {
					item[name] = value
				}
			}
			if !nested {
				visit(child)
			}
		}
	}
	visit(scope)
	return item
}

func propertyValue(element *html.Node) string {
	for _, name := range []string{"content", "datetime", "href"} {
		if value, ok := attribute(element, name); ok {
			return value
		}
	}
	return innerText(element, maxValue)
}

// kind는 형식의 이름이다. "https://schema.org/"는 뗀다.
func (n node) kind() string {
	value := n.text("@type")
	if value == nil {
		return ""
	}
	return (*value)[strings.LastIndexAny(*value, "/#:")+1:]
}

func first(value any) any {
	if items, ok := value.([]any); ok {
		if len(items) == 0 {
			return nil
		}
		return items[0]
	}
	return value
}

// text는 값이 있는 첫 이름의 값이다. 객체이면 그 name을 쓴다.
func (n node) text(names ...string) *string {
	for _, name := range names {
		var found string
		switch value := first(n[name]).(type) {
		case string:
			found = value
		case json.Number:
			found = value.String()
		case map[string]any:
			if inner := node(value).text("name"); inner != nil {
				found = *inner
			}
		}
		if found = strings.TrimSpace(found); found != "" {
			return &found
		}
	}
	return nil
}

// child는 값이 있는 첫 이름의 객체이다. 글자이면 이름만 있는 객체로 본다.
func (n node) child(names ...string) node {
	for _, name := range names {
		switch value := first(n[name]).(type) {
		case map[string]any:
			return value
		case string:
			return node{"name": value}
		}
	}
	return node{}
}

func join(separator string, values ...*string) string {
	var present []string
	for _, value := range values {
		if value != nil {
			present = append(present, *value)
		}
	}
	return strings.Join(present, separator)
}

// booking은 예약 형식마다 다른 칸을 같은 모양으로 바꾼다. 모르는 형식이면 false이다.
func (n node) booking(kind string) (Booking, bool) {
	subject := n.child("reservationFor")
	booking := Booking{Cancelled: strings.Contains(strings.ToLower(join("", n.text("reservationStatus"))), "cancel"),
		Reference: n.text("reservationNumber", "reservationId", "confirmationNumber"), Country: subject.country()}
	booking.Cost, booking.Currency = n.price()
	switch kind {
	case "LodgingReservation":
		booking.Category, booking.PlaceName = domain.CategoryLodging, subject.text("name")
		booking.Start, booking.End = n.text("checkinTime", "checkinDate"), n.text("checkoutTime", "checkoutDate")
		booking.Room = n.text("lodgingUnitType", "lodgingUnitDescription")
	case "FoodEstablishmentReservation":
		booking.Category, booking.PlaceName = domain.CategoryDining, subject.text("name")
		booking.Start, booking.End = n.text("startTime"), n.text("endTime")
	case "EventReservation":
		place := subject.child("location")
		booking.Category, booking.PlaceName, booking.Country = domain.CategorySchedule, place.text("name"), place.country()
		booking.Title = join("", subject.text("name"))
		booking.Start, booking.End = subject.text("startDate", "startTime"), subject.text("endDate", "endTime")
	case "FlightReservation":
		airline := subject.child("airline", "provider")
		code, number := airline.text("iataCode"), subject.text("flightNumber")
		if code != nil && number != nil && !strings.HasPrefix(*number, *code) {
			number = pointer(*code + *number)
		}
		n.transit(&booking, domain.TransitDetails{Mode: pointer(domain.TransitFlight), Operator: airline.text("name"), TrainOrFlightNo: number,
			DepStation: subject.child("departureAirport").text("name", "iataCode"), ArrStation: subject.child("arrivalAirport").text("name", "iataCode")})
	case "TrainReservation":
		n.transit(&booking, domain.TransitDetails{Mode: pointer(domain.TransitRail), Operator: subject.text("provider"), LineName: subject.text("trainName"),
			TrainOrFlightNo: subject.text("trainNumber"), DepStation: subject.text("departureStation"), ArrStation: subject.text("arrivalStation")})
	case "BusReservation":
		n.transit(&booking, domain.TransitDetails{Mode: pointer(domain.TransitBus), Operator: subject.text("provider"), LineName: subject.text("busName"),
			TrainOrFlightNo: subject.text("busNumber"), DepStation: subject.text("departureBusStop"), ArrStation: subject.text("arrivalBusStop")})
	case "BoatReservation":
		n.transit(&booking, domain.TransitDetails{Mode: pointer(domain.TransitFerry), Operator: subject.text("provider"), LineName: subject.text("name"),
			DepStation: subject.text("departureBoatTerminal"), ArrStation: subject.text("arrivalBoatTerminal")})
	case "TaxiReservation", "RentalCarReservation":
		mode := domain.TransitTaxi
		if kind == "RentalCarReservation" {
			mode = domain.TransitCar
		}
		n.transit(&booking, domain.TransitDetails{Mode: &mode, Operator: n.text("provider"), LineName: subject.text("name"),
			DepStation: n.text("pickupLocation"), ArrStation: n.text("dropoffLocation")})
		booking.Country = n.child("pickupLocation").country()
		booking.Start, booking.End = n.text("pickupTime"), n.text("dropoffTime")
	default:
		return booking, false
	}
	if booking.Title == "" {
		booking.Title = join("", booking.PlaceName)
	}
	return booking, booking.Title != ""
}

func (n node) country() string { return join("", n.child("address").text("addressCountry")) }

func (n node) price() (*json.Number, *string) {
	value, currency := n.text("totalPrice", "price"), n.text("priceCurrency")
	if inner := n.child("totalPrice", "price"); inner.text("price") != nil {
		value, currency = inner.text("price"), inner.text("priceCurrency")
	}
	if value == nil {
		return nil, nil
	}
	return pointer(json.Number(strings.ReplaceAll(*value, ",", ""))), currency
}

// transit은 교통 예약이 함께 쓰는 칸을 채운다.
func (n node) transit(booking *Booking, details domain.TransitDetails) {
	for _, value := range []**string{&details.Operator, &details.LineName, &details.TrainOrFlightNo, &details.DepStation, &details.ArrStation} {
		*value = short(*value)
	}
	subject, ticket := n.child("reservationFor"), n.child("reservedTicket").child("ticketedSeat")
	booking.Category, booking.Transit, booking.PlaceName = domain.CategoryTransit, &details, details.DepStation
	booking.Start, booking.End = subject.text("departureTime"), subject.text("arrivalTime")
	booking.Seat = n.text("airplaneSeat")
	if seat := join(" ", ticket.text("seatRow"), ticket.text("seatNumber")); seat != "" {
		booking.Seat = &seat
	}
	label := join(" ", details.LineName, details.TrainOrFlightNo)
	if label == "" {
		label = join("", details.Operator)
	}
	booking.Title = strings.TrimSpace(label + " " + join(" - ", details.DepStation, details.ArrStation))
}
