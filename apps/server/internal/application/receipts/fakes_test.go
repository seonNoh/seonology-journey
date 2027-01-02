package receipts

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"log/slog"
	"slices"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const (
	owner   = "user-a"
	partner = "user-b"
)

func newTestID(t *testing.T) domain.ID {
	t.Helper()
	id, err := newID()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func visible(visibility ledger.Visibility, ownerSub, userSub string) bool {
	return visibility != ledger.VisibilityPrivate || ownerSub == userSub
}

// memory는 저장소, 작업, 원본 저장소, 가계부를 함께 흉내 낸다. 공개 범위와 버전은 실제 저장소와 같은 규칙을 쓴다.
type memory struct {
	t            *testing.T
	scans        map[domain.ID]Scan
	receipts     map[domain.ID]Receipt
	corrections  []Correction
	stats        ReviewStats
	jobs         []kit.Job
	objects      map[string][]byte
	transactions map[domain.ID]ledger.Transaction
	inputs       []ledger.TransactionInput
	patches      []ledger.TransactionPatch
	deleted      []domain.ID
	accounts     []ledger.Account
	merchants    []ledger.Merchant
	aliases      []string
	rates        []string
	createError  error
	uploads      int
}

type transactionKey struct{}

// WithinTx는 실패하면 저장한 값을 되돌린다.
func (m *memory) WithinTx(ctx context.Context, run func(context.Context) error) error {
	if ctx.Value(transactionKey{}) != nil {
		return run(ctx)
	}
	before := *m
	before.scans, before.receipts, before.transactions = map[domain.ID]Scan{}, map[domain.ID]Receipt{}, map[domain.ID]ledger.Transaction{}
	for id, value := range m.scans {
		before.scans[id] = value
	}
	for id, value := range m.receipts {
		before.receipts[id] = value
	}
	for id, value := range m.transactions {
		before.transactions[id] = value
	}
	err := run(context.WithValue(ctx, transactionKey{}, true))
	if err != nil {
		*m = before
	}
	return err
}

func (m *memory) EnqueueJob(_ context.Context, job kit.Job) (bool, error) {
	if slices.ContainsFunc(m.jobs, func(other kit.Job) bool { return other.DedupKey == job.DedupKey }) {
		return false, nil
	}
	m.jobs = append(m.jobs, job)
	return true, nil
}

func (m *memory) CreateScan(_ context.Context, userSub string, scan Scan) (Scan, error) {
	if _, ok := m.scans[scan.ID]; ok {
		return Scan{}, domain.ErrAlreadyExists
	}
	scan.OwnerSub, scan.Version = userSub, 1
	m.scans[scan.ID] = scan
	return scan, nil
}

func (m *memory) Scan(_ context.Context, userSub string, id domain.ID) (Scan, error) {
	scan, ok := m.scans[id]
	if !ok || scan.DeletedAt != nil || !visible(scan.Visibility, scan.OwnerSub, userSub) {
		return Scan{}, domain.ErrNotFound
	}
	scan.Files = slices.Clone(scan.Files)
	scan.ReceiptIDs = nil
	for _, receipt := range m.sorted() {
		if receipt.ScanID == id && receipt.DeletedAt == nil && visible(receipt.Visibility, receipt.OwnerSub, userSub) {
			scan.ReceiptIDs = append(scan.ReceiptIDs, receipt.ID)
		}
	}
	return scan, nil
}

func (m *memory) sorted() []Receipt {
	var all []Receipt
	for _, receipt := range m.receipts {
		all = append(all, receipt)
	}
	slices.SortFunc(all, func(a, b Receipt) int { return slices.Compare(a.ID[:], b.ID[:]) })
	return all
}

func (m *memory) LockScan(ctx context.Context, userSub string, id domain.ID) (Scan, error) {
	return m.Scan(ctx, userSub, id)
}

func (m *memory) SaveScan(ctx context.Context, userSub string, scan Scan, expected int) (Scan, error) {
	current, err := m.Scan(ctx, userSub, scan.ID)
	if err != nil {
		return Scan{}, err
	}
	if current.Version != expected {
		return Scan{}, domain.VersionConflictError{CurrentVersion: current.Version}
	}
	scan.Version, scan.Usage = expected+1, current.Usage
	m.scans[scan.ID] = scan
	return m.Scan(ctx, userSub, scan.ID)
}

func (m *memory) AddUsage(_ context.Context, _ string, id domain.ID, calls ...Usage) error {
	scan := m.scans[id]
	usage, err := scan.Usage.Add(calls...)
	scan.Usage = usage
	m.scans[id] = scan
	return err
}

func (m *memory) DeleteScan(ctx context.Context, userSub string, id domain.ID) error {
	scan, err := m.Scan(ctx, userSub, id)
	if err != nil {
		return err
	}
	at := time.Now()
	scan.DeletedAt = &at
	m.scans[id] = scan
	for _, receiptID := range scan.ReceiptIDs {
		receipt := m.receipts[receiptID]
		receipt.DeletedAt = &at
		receipt.Version++
		m.receipts[receiptID] = receipt
	}
	return nil
}

func (m *memory) SetScanVisibility(ctx context.Context, userSub string, id domain.ID, visibility ledger.Visibility) error {
	scan, err := m.Scan(ctx, userSub, id)
	if err != nil {
		return err
	}
	if scan.OwnerSub != userSub {
		return domain.ErrForbidden
	}
	scan.Visibility = visibility
	scan.Version++
	m.scans[id] = scan
	for _, receiptID := range scan.ReceiptIDs {
		receipt := m.receipts[receiptID]
		receipt.Visibility = visibility
		receipt.Version++
		m.receipts[receiptID] = receipt
	}
	return nil
}

func (m *memory) Receipts(ctx context.Context, userSub string, _ ReceiptQuery) (ports.Page[Receipt], error) {
	var page ports.Page[Receipt]
	for _, receipt := range m.sorted() {
		if found, err := m.Receipt(ctx, userSub, receipt.ID); err == nil {
			page.Items = append(page.Items, found)
		}
	}
	return page, nil
}

func (m *memory) Receipt(_ context.Context, userSub string, id domain.ID) (Receipt, error) {
	receipt, ok := m.receipts[id]
	if !ok || receipt.DeletedAt != nil || !visible(receipt.Visibility, receipt.OwnerSub, userSub) {
		return Receipt{}, domain.ErrNotFound
	}
	receipt.Items, receipt.Unsure = slices.Clone(receipt.Items), slices.Clone(receipt.Unsure)
	receipt.Images = nil
	for _, file := range m.scans[receipt.ScanID].Files {
		if slices.Contains(receipt.Pages, file.Page) {
			receipt.Images = append(receipt.Images, PageImage{Page: file.Page, URL: file.R2Key})
		}
	}
	receipt.Suggested = Suggestion{Scope: ledger.ScopeShared, TripID: m.scans[receipt.ScanID].TripID}
	for _, item := range receipt.Items {
		if receipt.Suggested.CategoryID == nil {
			receipt.Suggested.CategoryID = item.CategoryID
		}
	}
	for _, payment := range receipt.Payments {
		if payment.AccountID != nil && payment.Method != "points" && receipt.Suggested.AccountID == nil {
			receipt.Suggested.AccountID = payment.AccountID
		}
	}
	return receipt, nil
}

func (m *memory) LockReceipt(ctx context.Context, userSub string, id domain.ID) (Receipt, error) {
	return m.Receipt(ctx, userSub, id)
}

func (m *memory) ReplaceReceipts(ctx context.Context, userSub string, scanID domain.ID, receipts []Receipt) ([]Receipt, error) {
	var saved []Receipt
	for _, receipt := range receipts {
		receipt.Version = 1
		for _, old := range m.receipts {
			if old.ScanID == scanID && old.Seq == receipt.Seq {
				receipt.ID, receipt.Version = old.ID, old.Version+1
			}
		}
		m.receipts[receipt.ID] = receipt
		current, err := m.Receipt(ctx, userSub, receipt.ID)
		if err != nil {
			return nil, err
		}
		saved = append(saved, current)
	}
	return saved, nil
}

func (m *memory) SaveReceipt(ctx context.Context, userSub string, receipt Receipt, expected int) (Receipt, error) {
	current, err := m.Receipt(ctx, userSub, receipt.ID)
	if err != nil {
		return Receipt{}, err
	}
	if current.Version != expected {
		return Receipt{}, domain.VersionConflictError{CurrentVersion: current.Version}
	}
	receipt.Version = expected + 1
	m.receipts[receipt.ID] = receipt
	return m.Receipt(ctx, userSub, receipt.ID)
}

func (m *memory) AddCorrections(_ context.Context, _ string, _ domain.ID, corrections []Correction) error {
	m.corrections = append(m.corrections, corrections...)
	return nil
}

func (m *memory) ReviewStats(context.Context, string) (ReviewStats, error) { return m.stats, nil }

func (m *memory) ReceiptsByFile(_ context.Context, userSub string, sums []string) ([]domain.ID, error) {
	var ids []domain.ID
	for _, receipt := range m.sorted() {
		if receipt.DeletedAt == nil && visible(receipt.Visibility, receipt.OwnerSub, userSub) &&
			slices.ContainsFunc(m.scans[receipt.ScanID].Files, func(file ScanFile) bool { return slices.Contains(sums, file.SHA256Hex) }) {
			ids = append(ids, receipt.ID)
		}
	}
	return ids, nil
}

func (m *memory) DuplicateCandidates(_ context.Context, userSub string, own DuplicateCandidate) ([]DuplicateCandidate, error) {
	var found []DuplicateCandidate
	for _, receipt := range m.sorted() {
		if receipt.ID != own.ReceiptID && receipt.ScanID.String() != own.Fingerprint.ScanID && receipt.DeletedAt == nil &&
			receipt.ReviewState != ReviewDuplicate && visible(receipt.Visibility, receipt.OwnerSub, userSub) {
			found = append(found, DuplicateCandidate{ReceiptID: receipt.ID, TransactionID: receipt.TransactionID,
				Fingerprint: NewFingerprint(receipt, m.scans[receipt.ScanID].Files)})
		}
	}
	return found, nil
}

func (m *memory) Prices(context.Context, string, PriceQuery) (ports.Page[PriceHistory], error) {
	return ports.Page[PriceHistory]{}, nil
}

func (m *memory) TripPeriod(context.Context, domain.ID) (TripPeriod, error) {
	return TripPeriod{Start: "2026-12-25", End: "2027-01-03", Timezone: "Asia/Tokyo"}, nil
}

func (m *memory) MatchTargets(_ context.Context, _ string, query MatchQuery) ([]MatchTarget, error) {
	var found []MatchTarget
	for _, transaction := range m.transactions {
		if transaction.DeletedAt == nil && transaction.Total == query.Total && transaction.Type == ledger.TypeExpense {
			found = append(found, MatchTarget{TransactionID: transaction.ID, OccurredAt: transaction.OccurredAt, BookedOn: transaction.BookedOn,
				Total: transaction.Total, MerchantName: transaction.MerchantName})
		}
	}
	return found, nil
}

// ledger

func (m *memory) CreateTransaction(ctx context.Context, userSub string, in ledger.TransactionInput) (ledger.Transaction, error) {
	return m.Create(ctx, userSub, in)
}

func (m *memory) Create(_ context.Context, userSub string, in ledger.TransactionInput) (ledger.Transaction, error) {
	if m.createError != nil {
		return ledger.Transaction{}, m.createError
	}
	m.inputs = append(m.inputs, in)
	transaction := ledger.Transaction{ID: in.ID, Type: in.Type, Status: ledger.StatusPosted, ReviewState: ledger.ReviewConfirmed, OccurredAt: in.OccurredAt,
		OccurredTZ: in.OccurredTZ, BookedOn: domain.Date(in.OccurredAt.In(time.FixedZone("JST", 9*3600)).Format(time.DateOnly)), Total: in.Total,
		MerchantName: in.MerchantName, TripID: in.TripID, Visibility: *in.Visibility, CreatedBy: userSub, Version: 1}
	if in.ReviewState != nil {
		transaction.ReviewState = *in.ReviewState
	}
	transaction.Splits = splitRows(in.Splits, in.Total.Currency)
	if in.AccountID != nil {
		transaction.Entries = []ledger.TransactionEntry{{AccountID: *in.AccountID}}
	}
	for _, entry := range in.Entries {
		transaction.Entries = append(transaction.Entries, ledger.TransactionEntry{AccountID: entry.AccountID, AmountMinor: entry.AmountMinor})
	}
	checkSplits(m.t, in.Type, in.Total, in.Splits)
	m.transactions[in.ID] = transaction
	return transaction, nil
}

func splitRows(splits []ledger.SplitInput, currency string) []ledger.TransactionSplit {
	var rows []ledger.TransactionSplit
	for _, split := range splits {
		rows = append(rows, ledger.TransactionSplit{CategoryID: split.CategoryID, Amount: money.Money{Minor: split.AmountMinor, Currency: currency}})
	}
	return rows
}

// checkSplits는 실제 가계부가 거절하는 분류 줄을 시험에서도 거절한다.
func checkSplits(t *testing.T, kind ledger.TransactionType, total money.Money, splits []ledger.SplitInput) {
	t.Helper()
	var sum int64
	for _, split := range splits {
		sum += split.AmountMinor
	}
	if kind == ledger.TypeRefund {
		sum = -sum
	}
	if sum != total.Minor {
		t.Errorf("%s 거래의 분류 합 %d, 거래 금액 %d", kind, sum, total.Minor)
	}
}

func (m *memory) Patch(_ context.Context, _ string, id domain.ID, in ledger.TransactionPatch) (ledger.Transaction, error) {
	m.patches = append(m.patches, in)
	transaction := m.transactions[id]
	if transaction.Version != in.Version {
		return ledger.Transaction{}, domain.VersionConflictError{CurrentVersion: transaction.Version}
	}
	if in.Total != nil {
		transaction.Total = *in.Total
	}
	if in.Splits != nil {
		checkSplits(m.t, transaction.Type, transaction.Total, *in.Splits)
		transaction.Splits = splitRows(*in.Splits, transaction.Total.Currency)
	}
	if in.Visibility != nil {
		transaction.Visibility = *in.Visibility
	}
	transaction.Version++
	m.transactions[id] = transaction
	return transaction, nil
}

func (m *memory) Delete(_ context.Context, _ string, id domain.ID) error {
	transaction := m.transactions[id]
	at := time.Now()
	transaction.DeletedAt = &at
	m.transactions[id] = transaction
	m.deleted = append(m.deleted, id)
	return nil
}

func (m *memory) GetTransaction(_ context.Context, userSub string, id domain.ID) (ledger.Transaction, error) {
	transaction, ok := m.transactions[id]
	if !ok || !visible(transaction.Visibility, transaction.CreatedBy, userSub) {
		return ledger.Transaction{}, domain.ErrNotFound
	}
	transaction.ReceiptIDs = nil
	for _, receipt := range m.sorted() {
		if receipt.TransactionID != nil && *receipt.TransactionID == id {
			transaction.ReceiptIDs = append(transaction.ReceiptIDs, receipt.ID)
		}
	}
	return transaction, nil
}

func (m *memory) ListAccounts(context.Context, string, ledger.AccountQuery) (ports.Page[ledger.Account], error) {
	return ports.Page[ledger.Account]{Items: m.accounts}, nil
}

func (m *memory) PrepareRates(ctx context.Context, _ domain.Date, currencies ...string) error {
	if ctx.Value(transactionKey{}) != nil {
		m.t.Error("트랜잭션 안에서 환율을 받았습니다")
	}
	m.rates = append(m.rates, currencies...)
	return nil
}

// categoryID는 분류 코드마다 다른 고정 ID이다.
func categoryID(code string) domain.ID {
	sum := sha256.Sum256([]byte(code))
	id := domain.ID(sum[:16])
	id[6], id[8] = 0x70|id[6]&0x0f, 0x80|id[8]&0x3f
	return id
}

func (m *memory) Classify(_ context.Context, _ string, in ledger.ClassifyInput) (ledger.Classification, error) {
	return ledger.Classification{CategoryID: categoryID(in.ModelCode), Source: ledger.ClassifiedByModel}, nil
}

func (m *memory) FindMerchants(context.Context, string, ledger.MerchantLookup) ([]ledger.Merchant, error) {
	return m.merchants, nil
}

func (m *memory) AddAlias(_ context.Context, _ string, _ domain.ID, alias string, _ ledger.AliasSource) error {
	m.aliases = append(m.aliases, alias)
	return nil
}

// storage

func (m *memory) PresignUpload(_ context.Context, request ports.ObjectUpload) (ports.SignedURL, error) {
	m.uploads++
	return ports.SignedURL{URL: "https://storage.invalid/" + request.Key + "?X-Amz-Signature=" + string(rune('a'+m.uploads))}, nil
}

func (m *memory) PresignDownload(_ context.Context, key string, _ time.Duration) (ports.SignedURL, error) {
	return ports.SignedURL{URL: "https://storage.invalid/" + key + "?X-Amz-Signature=x"}, nil
}

func (m *memory) GetObjectContent(_ context.Context, key string, _ *ports.ByteRange, limit int64) (ports.ObjectContent, error) {
	data, ok := m.objects[key]
	if !ok {
		return ports.ObjectContent{}, domain.ErrNotFound
	}
	if int64(len(data)) > limit {
		return ports.ObjectContent{}, domain.ErrValidation
	}
	return ports.ObjectContent{Bytes: data}, nil
}

// answer는 가짜 모델의 답 하나이다. took만큼 시계를 돌린다.
type answer struct {
	raw  string
	err  error
	took time.Duration
	then func() // 모델이 답하는 동안 일어난 일
}

type fakeModel struct {
	answers []answer
	calls   []RecognizeInput
	clock   *time.Time
}

type transientError struct{}

func (transientError) Error() string { return "status 503" }

func (m *fakeModel) Recognize(_ context.Context, in RecognizeInput) (Recognition, error) {
	m.calls = append(m.calls, in)
	usage := Usage{Model: "gemini-flash", PromptTokens: 100, CompletionTokens: 10, CostUSD: "0.001"}
	if in.Model == ModelFallback {
		usage.Model = "openai-lite"
	}
	if len(m.calls) > len(m.answers) {
		return Recognition{}, io.ErrUnexpectedEOF
	}
	next := m.answers[len(m.calls)-1]
	*m.clock = m.clock.Add(next.took)
	if next.then != nil {
		next.then()
	}
	return Recognition{Raw: json.RawMessage(next.raw), Usage: usage}, next.err
}

func (*fakeModel) ReceiptHasPDF(pages []Page) bool {
	return slices.ContainsFunc(pages, func(page Page) bool { return page.MIMEType == mimePDF })
}

func (*fakeModel) ShouldFallback(err error, hasPDF bool) bool {
	return err == transientError{} && !hasPDF
}

type fakeBookings struct {
	document []byte
	trip     domain.ID
}

func (b *fakeBookings) ParseBooking(_ context.Context, _ string, trip domain.ID, file ports.Document) (domain.VoucherDraft, error) {
	b.document, _ = io.ReadAll(file.Body)
	b.trip = trip
	return domain.VoucherDraft{Category: domain.CategoryLodging, Title: "예약", Details: &domain.LodgingDetails{}}, nil
}

type fixture struct {
	*Service
	db    *memory
	model *fakeModel
	clock *time.Time
	logs  *bytes.Buffer
}

func newFixture(t *testing.T, answers ...answer) fixture {
	t.Helper()
	db := &memory{t: t, scans: map[domain.ID]Scan{}, receipts: map[domain.ID]Receipt{}, objects: map[string][]byte{},
		transactions: map[domain.ID]ledger.Transaction{}}
	clock := time.Date(2027, 1, 1, 3, 0, 0, 0, time.UTC)
	logs := new(bytes.Buffer)
	model := &fakeModel{answers: answers, clock: &clock}
	mask := "1234"
	db.accounts = []ledger.Account{{ID: newTestID(t), Kind: ledger.AccountCreditCard, Currency: "JPY", Mask: &mask}}
	service := &Service{Tx: db, Jobs: db, Repo: db, Trips: db, Matches: db, Ledger: db, Merchants: db, Storage: db, Recognizer: model,
		Log: slog.New(slog.NewTextHandler(logs, nil)), Now: func() time.Time { return clock }}
	return fixture{service, db, model, &clock, logs}
}

type upload struct {
	mime string
	data []byte
}

// submit은 파일을 등록하고 올린 뒤 제출한다. 등록된 receipt.parse 작업을 반환한다.
func (f fixture) submit(t *testing.T, userSub string, visibility ledger.Visibility, trip *domain.ID, files ...upload) (domain.ID, domain.OutboxJob) {
	t.Helper()
	captured, zone := f.now(), "Asia/Tokyo"
	in := ScanInput{ID: newTestID(t), Source: SourceCamera, Visibility: &visibility, TripID: trip, CapturedAt: &captured, CapturedTZ: &zone,
		Location: &domain.Point{Lat: 35, Lng: 139}}
	for i, file := range files {
		sum := sha256.Sum256(file.data)
		in.Files = append(in.Files, ScanFileInput{Page: i + 1, MIMEType: file.mime, ByteSize: int64(len(file.data)), SHA256Hex: hex.EncodeToString(sum[:])})
	}
	created, err := f.CreateScan(t.Context(), userSub, in)
	must(t, err)
	for i, file := range created.Scan.Files {
		f.db.objects[file.R2Key] = files[i].data
	}
	_, err = f.SubmitScan(t.Context(), userSub, in.ID)
	must(t, err)
	return in.ID, asOutbox(t, f.db.jobs[len(f.db.jobs)-1])
}

func asOutbox(t *testing.T, job kit.Job) domain.OutboxJob {
	t.Helper()
	payload, err := json.Marshal(job.Payload)
	must(t, err)
	return domain.OutboxJob{JobType: job.Type, DedupKey: &job.DedupKey, Payload: payload, OwnerSub: job.OwnerSub, Attempts: 1, MaxAttempts: 6}
}

func (f fixture) run(t *testing.T, job domain.OutboxJob) {
	t.Helper()
	must(t, f.JobHandlers()[ParseJob](t.Context(), job))
}

func (f fixture) of(t *testing.T, scanID domain.ID) []Receipt {
	t.Helper()
	var found []Receipt
	for _, receipt := range f.db.receipts {
		if receipt.ScanID == scanID {
			found = append(found, receipt)
		}
	}
	slices.SortFunc(found, func(a, b Receipt) int { return a.Seq - b.Seq })
	return found
}

// photo는 seed마다 다른 무늬의 JPEG이다.
func photo(t *testing.T, width, height, seed int) []byte {
	t.Helper()
	picture := image.NewGray(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			picture.SetGray(x, y, color.Gray{Y: uint8((x*(seed+3) + y*(seed+7)) / 4 % 256)})
		}
	}
	var buffer bytes.Buffer
	must(t, jpeg.Encode(&buffer, picture, nil))
	return buffer.Bytes()
}

// document는 모델의 답이다. 고칠 칸만 changes에 넣는다.
func document(t *testing.T, receipts ...map[string]any) string {
	t.Helper()
	all := make([]any, 0, len(receipts))
	for _, changes := range receipts {
		value := map[string]any{"pages": []int{1}, "lang": "ja", "kind": "sale", "merchant": "テスト商店", "branch": nil, "merchant_ko": "시험 상점",
			"tel": "03-0000-0000", "address": nil, "reg_no": nil, "issued_date": "2027-01-01", "issued_time": "11:30", "currency": "JPY",
			"items": []any{item("牛乳 1000ml", 200, nil), item("洗剤", 300, map[string]any{"category": "living"})}, "discounts": []any{}, "subtotal": nil,
			"taxes": []any{}, "tax_total": nil, "total": 500, "tax_mode": "included",
			"payments":    []any{map[string]any{"method": "credit", "brand": "VISA", "last4": "1234", "amount": 500, "foreign_amount": nil, "foreign_currency": nil}},
			"points_used": nil, "points_earned": nil, "receipt_no": "0001", "approval_no": nil, "people": nil, "handwritten": false, "cut_off": false,
			"unsure": []string{}, "category": "food.grocery"}
		for key, change := range changes {
			value[key] = change
		}
		all = append(all, value)
	}
	data, err := json.Marshal(map[string]any{"doc_type": "receipt", "receipts": all})
	must(t, err)
	return string(data)
}

func item(name string, amount any, changes map[string]any) map[string]any {
	value := map[string]any{"raw": name, "ko": nil, "qty": 1, "unit_price": nil, "amount": amount, "discount": nil, "rate": nil, "category": "same"}
	for key, change := range changes {
		value[key] = change
	}
	return value
}

// interrupting은 모델이 답하는 동안 다른 요청이 온 상황을 만든다.
type interrupting struct {
	*fakeModel
	during func()
}

func (m interrupting) Recognize(ctx context.Context, in RecognizeInput) (Recognition, error) {
	m.during()
	return m.fakeModel.Recognize(ctx, in)
}
