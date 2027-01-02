package mailimport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/receipts"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/secret"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
	"golang.org/x/net/html"
)

const (
	me       = "me@example.com"
	cardMail = "notice@card.example"
	owner    = "user-a"
)

var received = time.Date(2027, 1, 2, 3, 0, 0, 0, time.UTC)

// world는 메일함, 저장소, 작업, 스캔, 결제를 함께 흉내 낸다.
type world struct {
	t         *testing.T
	pending   []Envelope
	content   map[string]Content
	blobs     map[string][]byte
	polled    []string
	polls     int
	rows      map[domain.ID]*Outcome
	keys      map[domain.ID][]byte
	jobs      []kit.Job
	scans     map[domain.ID]receipts.ScanInput
	submitted []domain.ID
	bookings  []receipts.MailBooking
	captures  []ledger.NewCapture
	files     map[string][]byte
	saveError error
	reading   Reading
	readError error
	sent      []string
}

func (w *world) WithinTx(ctx context.Context, run func(context.Context) error) error {
	submitted, bookings, captures := slices.Clone(w.submitted), slices.Clone(w.bookings), slices.Clone(w.captures)
	err := run(ctx)
	if err != nil {
		w.submitted, w.bookings, w.captures = submitted, bookings, captures
	}
	return err
}

func (w *world) Pending(context.Context, int) ([]Envelope, error) { w.polls++; return w.pending, nil }

func (w *world) MarkPolled(_ context.Context, ids []string) error {
	w.polled = append(w.polled, ids...)
	return nil
}

func (w *world) Fetch(_ context.Context, id string) (Content, error) {
	content, ok := w.content[id]
	if !ok {
		return content, domain.ErrNotFound
	}
	return content, nil
}

func (w *world) Download(_ context.Context, attachment Attachment, _ int64) ([]byte, error) {
	return w.blobs[attachment.BlobID], nil
}

func (w *world) Owner(_ context.Context, username string) (string, error) {
	if username != "seon" {
		return "", domain.ErrNotFound
	}
	return owner, nil
}

func (w *world) Create(_ context.Context, message NewMessage) (bool, error) {
	for _, key := range w.keys {
		if slices.ContainsFunc(message.Keys, func(other []byte) bool { return bytes.Equal(key, other) }) {
			return false, nil
		}
	}
	w.rows[message.ID], w.keys[message.ID] = &Outcome{ID: message.ID, State: StateQueued}, message.Keys[0]
	return true, nil
}

func (w *world) Message(_ context.Context, userSub string, id domain.ID) (Message, error) {
	row, ok := w.rows[id]
	if !ok || userSub != owner {
		return Message{}, domain.ErrNotFound
	}
	return Message{ID: id, State: row.State, ReceivedAt: received}, nil
}

func (w *world) Lock(ctx context.Context, userSub string, id domain.ID) (Message, error) {
	return w.Message(ctx, userSub, id)
}

func (w *world) Finish(_ context.Context, _ string, outcome Outcome) error {
	w.rows[outcome.ID] = &outcome
	return nil
}

func (w *world) List(context.Context, string, ports.PageRequest) (ports.Page[Stored], error) {
	var page ports.Page[Stored]
	for id, row := range w.rows {
		page.Items = append(page.Items, Stored{Message: Message{ID: id, State: row.State}, SealedSubject: row.Subject})
	}
	return page, nil
}

func (w *world) EnqueueJob(_ context.Context, job kit.Job) (bool, error) {
	w.jobs = append(w.jobs, job)
	return true, nil
}

func (w *world) CreateScan(_ context.Context, _ string, in receipts.ScanInput) (receipts.ScanCreated, error) {
	w.scans[in.ID] = in
	return receipts.ScanCreated{Scan: receipts.Scan{ID: in.ID, State: receipts.ScanUploading, Files: []receipts.ScanFile{{R2Key: "receipts/" + in.ID.String()}}}}, nil
}

func (w *world) SubmitScan(_ context.Context, _ string, id domain.ID) (receipts.Scan, error) {
	if len(w.files["receipts/"+id.String()]) == 0 {
		w.t.Error("파일을 저장하기 전에 제출했습니다")
	}
	w.submitted = append(w.submitted, id)
	return receipts.Scan{}, nil
}

func (w *world) AddMailBooking(_ context.Context, _ string, in receipts.MailBooking) (bool, error) {
	w.bookings = append(w.bookings, in)
	return true, nil
}

func (w *world) PutObject(_ context.Context, key, _ string, body io.Reader) error {
	data, err := io.ReadAll(body)
	w.files[key] = data
	return err
}

func (w *world) SaveCaptures(_ context.Context, _ string, captures []ledger.NewCapture) (ledger.CaptureBatch, error) {
	w.captures = append(w.captures, captures...)
	return ledger.CaptureBatch{}, w.saveError
}

func (w *world) ReadMail(_ context.Context, in MailText) (Reading, error) {
	w.sent = append(w.sent, in.Body.Reveal())
	reading := w.reading
	reading.Payments, reading.Bookings = slices.Clone(reading.Payments), slices.Clone(reading.Bookings)
	return reading, w.readError
}

func newService(t *testing.T) (*Service, *world, *bytes.Buffer) {
	t.Helper()
	w := &world{t: t, content: map[string]Content{}, blobs: map[string][]byte{}, rows: map[domain.ID]*Outcome{}, keys: map[domain.ID][]byte{},
		scans: map[domain.ID]receipts.ScanInput{}, files: map[string][]byte{}}
	box, err := secret.New(bytes.Repeat([]byte{7}, 32), nil)
	if err != nil {
		t.Fatal(err)
	}
	logs := new(bytes.Buffer)
	return &Service{Config: Config{SessionURL: "http://mail.test", Username: "inbox", Password: "test", AuthservID: "mail.test",
		Senders: map[string]string{me: "seon", "partner@example.com": "kkogu"}}, Tx: w, Repo: w, Jobs: w, Cipher: box, Hasher: box, Captures: w, Mailbox: w,
		Reader: w, Scans: w, Files: w, Log: slog.New(slog.NewTextHandler(logs, nil)), Now: func() time.Time { return received }}, w, logs
}

func envelope(id, from, auth string) Envelope {
	return Envelope{ID: id, MessageID: id + "@example.com", From: []string{from}, AuthResults: auth, ReceivedAt: received}
}

const direct = "mail.test; dkim=pass header.d=example.com header.s=s header.b=abc; spf=pass (mail.test: domain of me@example.com designates 192.0.2.1 as permitted sender) smtp.mailfrom=me@example.com"

func TestSender(t *testing.T) {
	forwarded := "mail.test; dkim=pass header.d=card.example; spf=pass smtp.mailfrom=me+caf_=inbox=mail.test@example.com"
	for name, c := range map[string]struct {
		from, auth, want string
	}{
		"직접 전달":            {me, direct, "seon"},
		"대문자 주소":           {"Me@Example.com", direct, "seon"},
		"header.i만 있는 서명":  {me, "mail.test; dkim=pass header.i=@example.com", "seon"},
		"자동 전달":            {cardMail, forwarded, "seon"},
		"주소를 바꾸지 않은 자동 전달": {cardMail, "mail.test; dkim=pass header.d=card.example; spf=pass smtp.mailfrom=me@example.com", "seon"},
		"다른 서버의 결과":        {me, strings.Replace(direct, "mail.test", "forged.test", 1), ""},
		"이름이 이어진 서버":       {me, strings.Replace(direct, "mail.test;", "mail.test.evil.example;", 1), ""},
		"결과 없음":            {me, "", ""},
		"실패한 서명":           {me, "mail.test; dkim=fail header.d=example.com", ""},
		"다른 도메인의 서명":       {me, "mail.test; dkim=pass header.d=evil.example", ""},
		"하위 도메인의 서명":       {me, "mail.test; dkim=pass header.d=sub.example.com", ""},
		"허용하지 않은 사람":       {"other@example.com", "mail.test; dkim=pass header.d=example.com; spf=pass smtp.mailfrom=other@example.com", ""},
		"SPF에 실패한 자동 전달":   {cardMail, "mail.test; dkim=pass header.d=card.example; spf=softfail smtp.mailfrom=me@example.com", ""},
		"HELO만 통과한 자동 전달":  {cardMail, "mail.test; dkim=pass header.d=card.example; spf=pass smtp.helo=example.com", ""},
		"봉투 주소에 넣은 서명":     {me, "mail.test; dkim=pass header.d=evil.example; spf=pass smtp.mailfrom=x; dkim=pass header.d=example.com", ""},
		"봉투 주소에 넣은 발신자":    {cardMail, "mail.test; dkim=pass header.d=card.example; spf=pass smtp.mailfrom=x; spf=pass smtp.mailfrom=me@example.com", ""},
		"따옴표 안의 서명":        {me, `mail.test; dkim=pass header.i="\"; dkim=pass header.d=example.com; \"@evil.example"`, ""},
		"설명 안의 서명":         {me, `mail.test; dkim=fail (x; dkim=pass header.d=example.com) header.d=evil.example`, ""},
		"닫지 않은 괄호":         {me, "mail.test; dkim=pass header.d=example.com (x", ""},
		"두 번 적은 도메인":       {me, "mail.test; dkim=pass header.d=evil.example header.d=example.com", ""},
		"From이 이름만 있는 메일":  {"example.com", direct, ""},
	} {
		got, ok := Sender(Config{AuthservID: "mail.test", Senders: map[string]string{me: "seon"}}, envelope("m", c.from, c.auth))
		if got != c.want || ok != (c.want != "") {
			t.Errorf("%s: %q", name, got)
		}
	}
	two := envelope("m", me, direct)
	two.From = append(two.From, cardMail)
	if _, ok := Sender(Config{AuthservID: "mail.test", Senders: map[string]string{me: "seon"}}, two); ok {
		t.Error("From이 둘인 메일을 받았습니다")
	}
}

func job(t *testing.T, w *world) domain.OutboxJob {
	t.Helper()
	last := w.jobs[len(w.jobs)-1]
	payload, err := json.Marshal(last.Payload)
	if err != nil {
		t.Fatal(err)
	}
	return domain.OutboxJob{JobType: last.Type, Payload: payload, OwnerSub: last.OwnerSub, Attempts: 1, MaxAttempts: 6}
}

func run(t *testing.T, s *Service, kind string, job domain.OutboxJob) {
	t.Helper()
	if err := s.JobHandlers()[kind](t.Context(), job); err != nil {
		t.Fatal(err)
	}
}

func TestPoll(t *testing.T) {
	s, w, logs := newService(t)
	again := envelope("m2", me, direct)
	again.MessageID = "m1@example.com"
	w.pending = []Envelope{envelope("m1", me, direct), again, envelope("m3", me, "forged.test; dkim=pass header.d=example.com"),
		envelope("m4", "stranger@example.com", direct[:strings.Index(direct, "; spf")]), envelope("m5", "partner@example.com", direct)}
	run(t, s, PollJob, domain.OutboxJob{})
	run(t, s, PollJob, domain.OutboxJob{}) // 표시를 붙이지 못해 다시 읽어도 한 번만 처리한다
	if len(w.rows) != 1 || len(w.jobs) != 1 || w.jobs[0].Type != ImportJob || *w.jobs[0].OwnerSub != owner || len(w.polled) != 10 {
		t.Errorf("저장 %d건, 작업 %d건, 표시 %d건", len(w.rows), len(w.jobs), len(w.polled))
	}
	if text := logs.String(); !strings.Contains(text, "count=3") || strings.Contains(text, "example.com") {
		t.Errorf("거절 기록: %s", text)
	}
}

func TestPollDisabled(t *testing.T) {
	for name, change := range map[string]func(*Service){
		"주소":      func(s *Service) { s.Config.SessionURL = "" },
		"계정":      func(s *Service) { s.Config.Username = "" },
		"비밀번호":    func(s *Service) { s.Config.Password = "" },
		"허용 주소":   func(s *Service) { s.Config.Senders = nil },
		"서버 이름":   func(s *Service) { s.Config.AuthservID = "" },
		"메일함":     func(s *Service) { s.Mailbox = nil },
		"암호화 키":   func(s *Service) { s.Hasher = (*secret.Box)(nil) },
		"빈 암호화 키": func(s *Service) { s.Hasher = new(secret.Box) },
	} {
		s, w, logs := newService(t)
		w.pending = []Envelope{envelope("m1", me, direct)}
		change(s)
		run(t, s, PollJob, domain.OutboxJob{})
		if w.polls != 0 || len(w.rows) != 0 || len(w.jobs) != 0 || logs.Len() != 0 {
			t.Errorf("%s가 없는데 메일을 읽었습니다", name)
		}
	}
}

// deliver는 메일 한 통을 받아 처리 작업을 돌려준다.
func deliver(t *testing.T, s *Service, w *world, content Content) domain.OutboxJob {
	t.Helper()
	w.pending, w.content["m1"] = []Envelope{envelope("m1", me, direct)}, content
	run(t, s, PollJob, domain.OutboxJob{})
	return job(t, w)
}

func (w *world) only(t *testing.T) *Outcome {
	t.Helper()
	if len(w.rows) != 1 {
		t.Fatalf("메일 %d통", len(w.rows))
	}
	for _, row := range w.rows {
		return row
	}
	return nil
}

func TestImportPayment(t *testing.T) {
	s, w, logs := newService(t)
	w.reading = Reading{Kind: KindPayment, Payments: []Payment{
		{Kind: "payment", Merchant: pointer("시험 상점"), Amount: "1200", Currency: "JPY", Date: pointer("2027-01-01"), Time: pointer("12:30"), Last4: pointer("1234")},
		{Kind: "payment", Amount: "98765", Currency: "JPY"}, // 메일에 없는 금액
		{Kind: "refund", Amount: "12.50", Currency: "usd"},
		{Kind: "payment", Amount: "1200", Currency: "없음"},
	}}
	job := deliver(t, s, w, NewContent("비밀 제목", `<img src="https://tracker.example/p.png"><p>1,200円 12.5 USD</p><a href="https://tracker.example/x">보기</a>`, ""))
	run(t, s, ImportJob, job)
	run(t, s, ImportJob, job)
	if len(w.captures) != 2 || len(w.sent) != 1 || strings.Contains(w.sent[0], "tracker") || strings.Contains(w.sent[0], "http") {
		t.Fatalf("결제 %d건, 모델에 보낸 글 %q", len(w.captures), w.sent)
	}
	first, second := w.captures[0], w.captures[1]
	if first.Amount.Minor != 1200 || *first.OccurredOn != "2027-01-01" || !first.OccurredAt.Equal(time.Date(2027, 1, 1, 3, 30, 0, 0, time.UTC)) || *first.CardLast4 != "1234" ||
		first.Source != ledger.CaptureEmail || first.Raw != nil || first.MailID == nil || len(first.DedupKeys) != 1 {
		t.Error("결제를 그대로 읽지 못했습니다")
	}
	if second.Amount.Minor != 1250 || second.Amount.Currency != "USD" || second.Kind != ledger.CaptureRefund || *second.OccurredOn != "2027-01-02" || second.OccurredAt != nil {
		t.Error("환불을 그대로 읽지 못했습니다")
	}
	row := w.only(t)
	if row.State != StateDone || *row.Kind != KindPayment || row.Raw == nil || bytes.Contains(row.Raw.Data, []byte("1,200")) || bytes.Contains(row.Subject.Data, []byte("비밀")) {
		t.Error("원문을 암호화하지 않았습니다")
	}
	page, err := s.ListMessages(t.Context(), owner, ports.PageRequest{})
	if err != nil || *page.Items[0].Subject != "비밀 제목" {
		t.Errorf("목록의 제목: %v", err)
	}
	s.Cipher = (*secret.Box)(nil)
	if page, err = s.ListMessages(t.Context(), owner, ports.PageRequest{}); err != nil || page.Items[0].Subject != nil {
		t.Errorf("키가 없는 목록: %v", err)
	}
	if text := logs.String(); strings.Contains(text, "비밀") || strings.Contains(text, "1200") || strings.Contains(text, "상점") {
		t.Error("로그에 메일의 내용이 있습니다")
	}
}

func TestImportPDF(t *testing.T) {
	s, w, _ := newService(t)
	w.blobs = map[string][]byte{"a": []byte("%PDF-1.7 a"), "same": []byte("%PDF-1.7 a"), "fake": []byte("MZ")}
	content := NewContent("", "", "영수증입니다")
	for _, blob := range []string{"a", "same", "fake"} {
		content.Attachments = append(content.Attachments, Attachment{BlobID: blob, MIMEType: "application/pdf", Size: 10})
	}
	content.Attachments = append(content.Attachments, Attachment{BlobID: "a", MIMEType: "image/png"}, Attachment{BlobID: "a", MIMEType: "application/pdf", Size: maxPDFBytes + 1})
	w.reading, w.saveError = Reading{Kind: KindReceipt, Payments: []Payment{{Kind: "payment", Amount: "1", Currency: "JPY"}}}, nil
	job := deliver(t, s, w, content)
	w.readError = errors.New("연결 실패")
	if err := s.importMail(t.Context(), job); err == nil || len(w.submitted) != 0 {
		t.Fatal("모델에 연결하지 못한 메일을 끝냈습니다")
	}
	w.readError = nil
	run(t, s, ImportJob, job)
	if len(w.scans) != 1 || len(w.submitted) != 1 || w.only(t).State != StateDone || *w.only(t).Kind != KindReceipt {
		t.Errorf("스캔 %d건, 제출 %d건", len(w.scans), len(w.submitted))
	}
	for id, in := range w.scans {
		if !id.Valid() || in.Source != receipts.SourceEmail || in.MailID == nil {
			t.Error("스캔의 식별자나 출처가 다릅니다")
		}
		if in.Visibility == nil || *in.Visibility != ledger.VisibilityPrivate {
			t.Error("메일의 영수증을 상대에게 공개했습니다")
		}
	}
}

func TestImportFailures(t *testing.T) {
	body := NewContent("제목", "", "본문 1200")
	for name, c := range map[string]struct {
		content  Content
		prepare  func(*Service, *world)
		attempts int
		retried  bool
		code     string
	}{
		"형식이 틀린 답":    {body, func(_ *Service, w *world) { w.readError = ErrUnreadable }, 1, false, failFormat},
		"연결 실패":       {body, func(_ *Service, w *world) { w.readError = errors.New("x") }, 1, true, ""},
		"마지막 연결 실패":   {body, func(_ *Service, w *world) { w.readError = errors.New("x") }, 6, false, failModel},
		"지운 메일":       {body, func(_ *Service, w *world) { delete(w.content, "m1") }, 1, false, failMissing},
		"저장 실패":       {body, func(_ *Service, w *world) { w.saveError = ledger.ErrNotReady }, 1, true, ""},
		"마지막 저장 실패":   {body, func(_ *Service, w *world) { w.saveError = ledger.ErrNotReady }, 6, false, failProcessing},
		"지운 설정":       {body, func(s *Service, _ *world) { s.Mailbox = nil }, 1, true, ""},
		"다시 시도할 수 없음": {body, func(s *Service, _ *world) { s.Mailbox = nil }, 6, false, failProcessing},
	} {
		s, w, _ := newService(t)
		w.reading = Reading{Kind: KindPayment, Payments: []Payment{{Kind: "payment", Amount: "1200", Currency: "JPY"}}}
		job := deliver(t, s, w, c.content)
		c.prepare(s, w)
		job.Attempts = c.attempts
		err := s.importMail(t.Context(), job)
		row := w.only(t)
		if c.retried {
			if err == nil || row.State != StateQueued {
				t.Errorf("%s: %v, %s", name, err, row.State)
			}
			continue
		}
		if err != nil || row.State != StateFailed || *row.FailureCode != c.code || len(w.captures) != 0 {
			t.Errorf("%s: %v, %v", name, err, row.FailureCode)
		}
	}
}

func TestImportBooking(t *testing.T) {
	s, w, _ := newService(t)
	run(t, s, ImportJob, deliver(t, s, w, NewContent("예약", `<script type="application/ld+json">{"@context":"http://schema.org","@type":"LodgingReservation",
		"reservationNumber":"AB-1234","reservationStatus":"http://schema.org/ReservationCancelled","url":"https://tracker.example/",
		"reservationFor":{"@type":"LodgingBusiness","name":"시험 호텔","address":{"addressCountry":"JP"}},
		"checkinTime":"2027-02-01T15:00:00","checkoutTime":"2027-02-02T10:00:00+09:00","totalPrice":"12,000","priceCurrency":"JPY"}</script>`, "")))
	if len(w.sent) != 0 || len(w.bookings) != 1 || *w.only(t).Kind != KindBooking {
		t.Fatalf("모델 호출 %d번, 예약 %d건", len(w.sent), len(w.bookings))
	}
	got := w.bookings[0]
	if !got.Cancel || got.Draft.Title != "시험 호텔" || *got.Draft.BookingRef != "AB-1234" || !got.Draft.StartAt.Equal(time.Date(2027, 2, 1, 6, 0, 0, 0, time.UTC)) ||
		!got.Draft.EndAt.Equal(time.Date(2027, 2, 2, 1, 0, 0, 0, time.UTC)) || *got.Draft.CostAmount != 1200000 || *got.Draft.CostCurrency != "JPY" {
		t.Error("예약을 그대로 읽지 못했습니다")
	}

	// 모델이 지어낸 예약 번호와 금액은 버린다.
	s, w, _ = newService(t)
	w.reading = Reading{Kind: KindBooking, Bookings: []Booking{{Category: domain.CategoryDining, Title: "시험 식당", Reference: pointer("ZZ9999"),
		Cost: pointer(json.Number("555")), Currency: pointer("JPY"), Start: pointer("2027-02-01T18:00"), Country: "KR"}, {Category: "other", Title: "x"}}}
	run(t, s, ImportJob, deliver(t, s, w, NewContent("예약", "", "시험 식당 예약")))
	if len(w.bookings) != 1 || w.bookings[0].Draft.BookingRef != nil || w.bookings[0].Draft.CostAmount != nil ||
		!w.bookings[0].Draft.StartAt.Equal(time.Date(2027, 2, 1, 9, 0, 0, 0, time.UTC)) {
		t.Errorf("예약 %d건", len(w.bookings))
	}
}

func TestStructuredBookings(t *testing.T) {
	flight := `<script type="application/ld+json">[{"@context":"https://schema.org","@graph":[{"@type":"FlightReservation","reservationNumber":"RXJ34P",
		"reservationFor":{"@type":"Flight","flightNumber":"110","airline":{"name":"시험 항공","iataCode":"ZZ"},"departureAirport":{"name":"A공항","iataCode":"AAA"},
		"arrivalAirport":{"iataCode":"BBB"},"departureTime":"2027-03-04T20:15:00+09:00","arrivalTime":"2027-03-04T22:15:00+09:00"},"airplaneSeat":"9A"}]}]</script>`
	micro := `<div itemscope itemtype="http://schema.org/FoodEstablishmentReservation"><meta itemprop="reservationNumber" content="T-5678">
		<div itemprop="reservationFor" itemscope itemtype="http://schema.org/FoodEstablishment"><span itemprop="name">시험 식당</span>
		<div itemprop="address" itemscope itemtype="http://schema.org/PostalAddress"><meta itemprop="addressCountry" content="JP"></div></div>
		<time itemprop="startTime" datetime="2027-03-05T19:00">저녁</time><link itemprop="reservationStatus" href="http://schema.org/ReservationConfirmed"></div>`
	found := structuredBookings(`<html><body>` + flight + micro + `<script type="application/ld+json">{broken schema.org</script></body></html>`)
	if len(found) != 2 {
		t.Fatalf("예약 %d건", len(found))
	}
	draft, ok := found[0].draft()
	details, _ := draft.Details.(*domain.TransitDetails)
	if !ok || details == nil || draft.Title != "ZZ110 A공항 - BBB" || *details.Mode != domain.TransitFlight || *details.SeatInfo != "9A" || *details.TrainOrFlightNo != "ZZ110" ||
		*draft.BookingRef != "RXJ34P" || !draft.StartAt.Equal(time.Date(2027, 3, 4, 11, 15, 0, 0, time.UTC)) {
		t.Errorf("항공권 %q", draft.Title)
	}
	draft, ok = found[1].draft()
	if !ok || found[1].Cancelled || draft.Category != domain.CategoryDining || draft.Title != "시험 식당" || *draft.BookingRef != "T-5678" ||
		!draft.StartAt.Equal(time.Date(2027, 3, 5, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("식당 %q", draft.Title)
	}
	for _, source := range []string{"", "<p>schema.org</p>", `<script type="application/ld+json">{"@context":"https://schema.org","@type":"Order"}</script>`,
		`<script type="application/ld+json">{"@context":"https://schema.org","@type":"LodgingReservation"}</script>`} {
		if found := structuredBookings(source); len(found) != 0 {
			t.Errorf("예약이 아닌 본문에서 %d건을 읽었습니다", len(found))
		}
	}
}

// 시각을 읽을 수 없는 나라이면 잘못된 시간대를 쓰지 않고 비운다.
func TestBookingTimeZone(t *testing.T) {
	for country, want := range map[string]*time.Time{"JP": pointer(time.Date(2027, 1, 1, 15, 0, 0, 0, time.UTC)), "US": nil} {
		draft, ok := Booking{Category: domain.CategorySchedule, Title: "행사", Country: country, Start: pointer("2027-01-02")}.draft()
		if !ok || (draft.StartAt == nil) != (want == nil) || want != nil && !draft.StartAt.Equal(*want) {
			t.Errorf("%s: %v", country, draft.StartAt)
		}
	}
}

// 전달한 메일의 본문은 모르는 사람이 썼을 수 있다. 짧은 글로 처리 시간이나 메모리를 크게 쓰게 할 수 없어야 한다.
func TestHostileContent(t *testing.T) {
	const scope = `<div itemprop="a b c d" itemscope itemtype="http://schema.org/Thing">`
	started := time.Now()
	found := structuredBookings(`<div itemscope itemtype="http://schema.org/LodgingReservation">` + strings.Repeat(scope, 200) + "x" + strings.Repeat("</div>", 201))
	if len(found) != 0 || time.Since(started) > 5*time.Second {
		t.Errorf("중첩한 본문: 예약 %d건, %s", len(found), time.Since(started))
	}
	var layers strings.Builder
	for index := range 500 {
		fmt.Fprintf(&layers, `<div itemprop="p%d">`, index)
	}
	document, err := html.Parse(strings.NewReader(`<div itemscope>` + layers.String() + strings.Repeat("가", 1<<20) + strings.Repeat("</div>", 501)))
	if err != nil {
		t.Fatal(err)
	}
	scopeNode := document.FirstChild.LastChild.FirstChild
	properties, total := maxProperties, 0
	item := microdata(scopeNode, 0, &properties)
	for _, value := range item {
		total += len(value.(string))
	}
	if len(item) != 501 || total == 0 || total > 500*maxValue || properties != maxProperties-500 {
		t.Errorf("겹친 속성: %d개, %d바이트, 남은 수 %d", len(item), total, properties)
	}
	if properties = 10; len(microdata(scopeNode, 0, &properties)) != 11 {
		t.Error("속성 수 제한을 지키지 않았습니다")
	}
	for _, number := range []json.Number{"1e999999999", "1e-999999999", "-1", "0x10", "1/3", json.Number(strings.Repeat("9", 100000))} {
		draft, ok := Booking{Category: domain.CategoryDining, Title: "식당", Cost: &number, Currency: pointer("JPY")}.draft()
		captures, err := newCaptures(owner, Message{ReceivedAt: received}, []Payment{{Kind: "payment", Amount: number, Currency: "JPY"}})
		if !ok || draft.CostAmount != nil || err != nil || len(captures) != 0 {
			t.Error("범위를 벗어난 금액을 받았습니다")
		}
	}
}
