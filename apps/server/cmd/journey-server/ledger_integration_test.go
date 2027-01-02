package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/oapi-codegen/nullable"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres"
	"git.seonology.com/seonology/seonology-journey/apps/server/migrations"
)

type object = map[string]any

// fixtureRates는 1엔의 외화 가격이다. 날짜는 요청한 시작일을 그대로 쓴다.
var fixtureRates = map[string]string{"KRW": "9.25", "USD": "0.0064", "EUR": "0.0055"}

type modelAnswer struct {
	status  int // 0이면 200
	content string
	cost    string
}

type modelCall struct {
	Model  string `json:"model"`
	Effort string `json:"reasoning_effort"`
	header http.Header
	body   string
}

// fakeModel은 준비한 답을 순서대로 돌려주는 LiteLLM이다. 준비한 답이 없으면 시험을 실패시킨다.
type fakeModel struct {
	mu      sync.Mutex
	answers []modelAnswer
	calls   []modelCall
}

func (m *fakeModel) expect(answers ...modelAnswer) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.answers = append(m.answers, answers...)
}

// taken은 지난번에 확인한 뒤의 호출이다.
func (m *fakeModel) taken(t *testing.T) []modelCall {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.answers) != 0 {
		t.Errorf("쓰지 않은 모델의 답 %d개", len(m.answers))
	}
	calls := m.calls
	m.calls, m.answers = nil, nil
	return calls
}

func (m *fakeModel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(r.Body)
	call := modelCall{header: r.Header.Clone(), body: string(raw)}
	if err != nil || json.Unmarshal(raw, &call) != nil || r.URL.Path != "/v1/chat/completions" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = append(m.calls, call)
	if len(m.answers) == 0 {
		http.Error(w, "no answer", http.StatusTeapot)
		return
	}
	answer := m.answers[0]
	m.answers = m.answers[1:]
	if answer.cost != "" {
		w.Header().Set("x-litellm-response-cost", answer.cost)
	}
	w.Header().Set("Content-Type", "application/json")
	if answer.status != 0 {
		w.WriteHeader(answer.status)
		return
	}
	_ = json.NewEncoder(w).Encode(object{"usage": object{"prompt_tokens": 1000, "completion_tokens": 200},
		"choices": []any{object{"finish_reason": "stop", "message": object{"content": answer.content}}}})
}

func serveRates(w http.ResponseWriter, r *http.Request) {
	rows := []object{}
	for currency, rate := range fixtureRates {
		rows = append(rows, object{"date": r.URL.Query().Get("from"), "base": "JPY", "quote": currency, "rate": json.Number(rate)})
	}
	_ = json.NewEncoder(w).Encode(rows)
}

// bookFixture는 운영과 같은 조립으로 띄운 서버이다. 모델과 환율만 가짜이고 저장소는 MinIO이다.
type bookFixture struct {
	defectFixture
	model      *fakeModel
	categories map[string]string
	now        time.Time // 영수증과 거래의 시각. 도쿄 시간으로 오늘
}

// newBookFixture의 settings는 서버에 더할 환경 변수이다.
func newBookFixture(t *testing.T, settings ...string) *bookFixture {
	t.Helper()
	ctx := integrationContext(t)
	dsn := startPostgres(t, ctx)
	storage := startMinIO(t, ctx)
	issuer, token := jwks(t)
	model := &fakeModel{}
	litellm, rates := httptest.NewServer(model), httptest.NewServer(http.HandlerFunc(serveRates))
	t.Cleanup(litellm.Close)
	t.Cleanup(rates.Close)
	// 날씨 서비스는 키가 없어도 연결되므로 시험에서는 응답하지 않는 서버로 바꾼다.
	weather := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }))
	t.Cleanup(weather.Close)
	addr, metrics := launchServer(t, ctx, dsn, issuer, minioFixture{}, append(settings,
		"JOURNEY_R2_ENDPOINT=http://"+storage.endpoint, "JOURNEY_R2_BUCKET="+bucket, "JOURNEY_R2_REGION=us-east-1",
		"JOURNEY_R2_ACCESS_KEY_ID="+storage.user, "JOURNEY_R2_SECRET_ACCESS_KEY="+storage.password,
		"JOURNEY_LITELLM_BASE_URL="+litellm.URL, "JOURNEY_LITELLM_API_KEY=fixture", "JOURNEY_LITELLM_MODEL=gemini-flash",
		"JOURNEY_LITELLM_MODEL_RECEIPT=gemini-flash", "JOURNEY_LITELLM_MODEL_RECEIPT_FALLBACK=openai-lite",
		"JOURNEY_FRANKFURTER_BASE_URL="+rates.URL, "JOURNEY_OPEN_METEO_BASE_URL="+weather.URL, "JOURNEY_JMA_BASE_URL="+weather.URL)...)
	waitReady(t, ctx, addr)
	f := &bookFixture{model: model, categories: map[string]string{}, now: time.Now().In(homeLocation).Truncate(time.Minute)}
	f.defectFixture = defectFixture{addr: addr, metrics: metrics,
		alice: apiClient{t: t, ctx: ctx, addr: addr, token: token("admin-1", "seon")},
		bob:   apiClient{t: t, ctx: ctx, addr: addr, token: token("admin-2", "kkogu")}}
	var err error
	f.db, err = pgx.Connect(ctx, dsn)
	must(t, err)
	t.Cleanup(func() { _ = f.db.Close(context.Background()) })
	f.alice.request("GET", "/api/v1/me", nil, 200, nil)
	f.bob.request("GET", "/api/v1/me", nil, 200, nil)
	var page struct{ Items []gen.LedgerCategory }
	f.alice.request("GET", "/api/v1/ledger/categories?limit=100", nil, 200, &page)
	for _, category := range page.Items {
		f.categories[category.Code] = category.Id.String()
	}
	if len(page.Items) != 38 {
		t.Fatalf("기본 분류 %d건", len(page.Items))
	}
	return f
}

// with는 하위 시험의 t로 바꾼 사본이다.
func (f *bookFixture) with(t *testing.T) *bookFixture {
	copied := *f
	copied.alice.t, copied.bob.t = t, t
	return &copied
}

func (f *bookFixture) today() string { return f.now.Format(time.DateOnly) }

func merged(base object, changes ...object) object {
	result := maps.Clone(base)
	for _, change := range changes {
		maps.Copy(result, change)
	}
	return result
}

func amount(minor int64, currency string) object { return object{"minor": minor, "currency": currency} }

func (f *bookFixture) account(api apiClient, name, kind, currency string, changes ...object) gen.Account {
	api.t.Helper()
	var account gen.Account
	api.request("POST", "/api/v1/ledger/accounts", merged(object{"id": newFixtureID(api.t), "name": name, "kind": kind, "currency": currency},
		changes...), 201, &account)
	return account
}

func (f *bookFixture) balance(api apiClient, id gen.ID) int64 {
	api.t.Helper()
	var page struct{ Items []gen.Account }
	api.request("GET", "/api/v1/ledger/accounts?limit=100", nil, 200, &page)
	for _, account := range page.Items {
		if account.Id == id {
			return account.BalanceMinor
		}
	}
	api.t.Fatalf("계정 %s이 목록에 없습니다", id)
	return 0
}

// expense는 오늘의 지출 요청이다.
func (f *bookFixture) expense(t *testing.T, account gen.ID, category string, minor int64, currency string, changes ...object) object {
	t.Helper()
	return merged(object{"id": newFixtureID(t), "type": "expense", "occurred_at": f.now, "occurred_tz": "Asia/Tokyo",
		"total": amount(minor, currency), "account_id": account, "category_id": f.categories[category]}, changes...)
}

func create(api apiClient, body object) gen.Transaction {
	api.t.Helper()
	var tx gen.Transaction
	api.request("POST", "/api/v1/ledger/transactions", body, 201, &tx)
	checkZero(api.t, tx)
	return tx
}

func patch(api apiClient, tx gen.Transaction, body object) gen.Transaction {
	api.t.Helper()
	var saved gen.Transaction
	api.request("PATCH", "/api/v1/ledger/transactions/"+tx.Id.String(), merged(object{"version": tx.Version}, body), 200, &saved)
	checkZero(api.t, saved)
	return saved
}

// checkZero는 계정 쪽과 분류 쪽의 엔 합이 0인지, 분담이 지출 금액과 같은지 확인한다.
func checkZero(t *testing.T, tx gen.Transaction) {
	t.Helper()
	var sum, spent, owed int64
	for _, entry := range tx.Entries {
		sum += entry.BaseMinorJpy
	}
	for _, split := range tx.Splits {
		sum += split.BaseMinorJpy
		spent += split.BaseMinorJpy
	}
	for _, share := range tx.Shares {
		owed += share.OwedMinorJpy
	}
	if tx.Type != "opening" && sum != 0 || len(tx.Entries) == 0 || len(tx.Shares) > 0 && owed != spent {
		t.Errorf("%s 거래의 합 %d, 분류 %d, 분담 %d", tx.Type, sum, spent, owed)
	}
}

// checkBooks는 DB에 있는 모든 거래의 균형을 확인한다. 휴지통에 있는 거래도 포함한다.
func (f *bookFixture) checkBooks(t *testing.T, atLeast int) {
	t.Helper()
	total := f.count(t, "ledger_transactions")
	broken := f.count(t, `ledger_transactions t
		LEFT JOIN LATERAL (SELECT count(*) AS n, coalesce(sum(base_minor_jpy),0) AS jpy FROM ledger_entries WHERE transaction_id=t.id) e ON true
		LEFT JOIN LATERAL (SELECT coalesce(sum(base_minor_jpy),0) AS jpy FROM ledger_splits WHERE transaction_id=t.id) s ON true
		LEFT JOIN LATERAL (SELECT count(*) AS n, coalesce(sum(owed_minor_jpy),0) AS jpy, sum(share_bps) AS bps FROM ledger_shares WHERE transaction_id=t.id) h ON true
		WHERE e.n=0 OR (t.type<>'opening' AND e.jpy+s.jpy<>0) OR (h.n>0 AND (h.jpy<>s.jpy OR h.bps<>10000))`)
	if total < atLeast || broken != 0 {
		t.Errorf("거래 %d건 가운데 균형이 맞지 않는 거래 %d건", total, broken)
	}
	t.Logf("거래 %d건의 엔 환산 합이 모두 0", total)
}

func (f *bookFixture) list(api apiClient, query string) gen.TransactionPage {
	api.t.Helper()
	var page gen.TransactionPage
	api.request("GET", "/api/v1/ledger/transactions?limit=100&"+query, nil, 200, &page)
	for _, tx := range page.Items {
		checkZero(api.t, tx)
	}
	return page
}

// syncAll은 커서 뒤의 변경을 모두 받는다.
func syncAll(api apiClient, cursor string) ([]gen.SyncChange, string) {
	api.t.Helper()
	var changes []gen.SyncChange
	for {
		var page gen.SyncPage
		api.request("GET", "/api/v1/sync/changes?limit=500&cursor="+cursor, nil, 200, &page)
		changes = append(changes, page.Changes...)
		if cursor = page.NextCursor; !page.HasMore {
			return changes, cursor
		}
	}
}

func value[T any](v nullable.Nullable[T]) T {
	result, _ := v.Get()
	return result
}

// receiptPhoto는 seed마다 다른 무늬의 세로 사진이다. 촬영 위치가 든 EXIF를 넣는다.
func receiptPhoto(t *testing.T, seed int) []byte {
	t.Helper()
	picture := image.NewGray(image.Rect(0, 0, 240, 400))
	for y := range 400 {
		for x := range 240 {
			picture.SetGray(x, y, color.Gray{Y: uint8((x*(seed*5+3) + y*(seed*3+7)) / 4 % 256)})
		}
	}
	var encoded, file bytes.Buffer
	must(t, jpeg.Encode(&encoded, picture, nil))
	exif := fixtureExif()
	file.Write(encoded.Bytes()[:2])
	file.Write([]byte{0xff, 0xe1})
	file.Write(binary.BigEndian.AppendUint16(nil, uint16(len(exif)+2)))
	file.Write(exif)
	file.Write(encoded.Bytes()[2:])
	return file.Bytes()
}

func printedItem(name string, price int64, category string) object {
	return object{"raw": name, "ko": nil, "qty": 1, "unit_price": nil, "amount": price, "discount": nil, "rate": nil, "category": category}
}

// printedReceipt는 모델이 옮겨 적은 영수증이다. 결제는 카드 끝 4자리 1234이다.
func (f *bookFixture) printedReceipt(merchant string, total int64, changes ...object) object {
	return merged(object{"pages": []int{1}, "lang": "ja", "kind": "sale", "merchant": merchant, "branch": nil, "merchant_ko": nil, "tel": nil, "address": nil,
		"reg_no": nil, "issued_date": f.today(), "issued_time": f.now.Format("15:04"), "currency": "JPY", "items": []any{printedItem("品物", total, "same")},
		"discounts": []any{}, "subtotal": nil, "taxes": []any{}, "tax_total": nil, "total": total, "tax_mode": "included",
		"payments":    []any{object{"method": "credit", "brand": "VISA", "last4": "1234", "amount": total, "foreign_amount": nil, "foreign_currency": nil}},
		"points_used": nil, "points_earned": nil, "receipt_no": nil, "approval_no": nil, "people": nil, "handwritten": false, "cut_off": false,
		"unsure": []string{}, "category": "food.grocery"}, changes...)
}

func answer(t *testing.T, kind string, receipts ...object) modelAnswer {
	t.Helper()
	if receipts == nil {
		receipts = []object{}
	}
	content, err := json.Marshal(object{"doc_type": kind, "receipts": receipts})
	must(t, err)
	return modelAnswer{content: string(content), cost: "0.00125"}
}

// upload는 스캔을 등록하고 파일을 올린 뒤 제출한다.
func (f *bookFixture) upload(api apiClient, mime string, data []byte, changes ...object) gen.ReceiptScanCreated {
	api.t.Helper()
	sum := sha256.Sum256(data)
	var created gen.ReceiptScanCreated
	api.request("POST", "/api/v1/receipt-scans", merged(object{"id": newFixtureID(api.t), "source": "camera", "captured_at": f.now, "captured_tz": "Asia/Tokyo",
		"location": object{"lat": 35.512345, "lng": 139.612345},
		"files":    []object{{"page": 1, "mime_type": mime, "byte_size": len(data), "sha256_hex": hex.EncodeToString(sum[:])}}}, changes...), 201, &created)
	if len(created.Uploads) != 1 {
		api.t.Fatalf("업로드 주소 %d개", len(created.Uploads))
	}
	target := created.Uploads[0].Target
	putS3Upload(api.t, api.ctx, target.Url, target.Headers, data)
	api.request("POST", "/api/v1/receipt-scans/"+created.Scan.Id.String()+"/submit", nil, 202, nil)
	return created
}

// finished는 인식이 끝난 스캔이다.
func (f *bookFixture) finished(api apiClient, id gen.ID) gen.ReceiptScan {
	api.t.Helper()
	var scan gen.ReceiptScan
	eventually(api.t, func() bool {
		api.request("GET", "/api/v1/receipt-scans/"+id.String(), nil, 200, &scan)
		return scan.State == "done" || scan.State == "failed"
	})
	return scan
}

// settled는 receipt.match까지 끝난 영수증이다.
func (f *bookFixture) settled(api apiClient, scan gen.ReceiptScan) gen.Receipt {
	api.t.Helper()
	if scan.State != "done" || len(scan.ReceiptIds) != 1 {
		api.t.Fatalf("스캔 상태 %s, 실패 코드 %q, 영수증 %d장", scan.State, value(scan.FailureCode), len(scan.ReceiptIds))
	}
	id := scan.ReceiptIds[0].String()
	eventually(api.t, func() bool {
		return f.count(api.t, "outbox_jobs WHERE job_type='receipt.match' AND payload->>'receipt_id'=$1 AND status<>'done'", id) == 0
	})
	return f.receipt(api, id)
}

func (f *bookFixture) receipt(api apiClient, id string) gen.Receipt {
	api.t.Helper()
	var receipt gen.Receipt
	api.request("GET", "/api/v1/receipts/"+id, nil, 200, &receipt)
	return receipt
}

// scanned는 사진 한 장을 올려 영수증 한 장을 받는다.
func (f *bookFixture) scanned(api apiClient, seed int, printed object, changes ...object) gen.Receipt {
	api.t.Helper()
	f.model.expect(answer(api.t, "receipt", printed))
	return f.settled(api, f.finished(api, f.upload(api, "image/jpeg", receiptPhoto(api.t, seed), changes...).Scan.Id))
}

func (f *bookFixture) confirm(api apiClient, receipt gen.Receipt, body object) gen.ReceiptConfirmResult {
	api.t.Helper()
	var result gen.ReceiptConfirmResult
	api.request("POST", "/api/v1/receipts/"+receipt.Id.String()+"/confirm", merged(object{"version": receipt.Version}, body), 200, &result)
	checkZero(api.t, result.Transaction)
	return result
}

// modelCost는 서버가 내보낸 이번 달 사용 금액이다.
func (f *bookFixture) modelCost(t *testing.T) string {
	t.Helper()
	req, err := http.NewRequestWithContext(f.alice.ctx, http.MethodGet, f.metrics+"/metrics", nil)
	must(t, err)
	resp, err := http.DefaultClient.Do(req)
	must(t, err)
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	must(t, err)
	for line := range strings.Lines(string(raw)) {
		if cost, ok := strings.CutPrefix(line, "journey_model_cost_month_usd "); ok {
			return strings.TrimSpace(cost)
		}
	}
	t.Fatal("journey_model_cost_month_usd가 없습니다")
	return ""
}

func TestLedgerIntegration(t *testing.T) {
	f := newBookFixture(t)
	for _, check := range []struct {
		name string
		run  func(*testing.T, *bookFixture)
	}{
		{"거래와 환율", checkTransactions},
		{"동시 저장", checkConcurrentWrites},
		{"예산과 요약", checkBudgets},
		{"정산", checkSettlement},
		{"영수증", checkReceipts},
		{"예비 모델과 사용 금액", checkModelFallback},
		{"결제 연결과 분리", checkMatchAndSplit},
		{"예약표", checkBookingScan},
		{"기존 지출", checkLegacyExpenses},
	} {
		t.Run(check.name, func(t *testing.T) { check.run(t, f.with(t)) })
	}
	f.checkBooks(t, 50)
	if dead := f.count(t, "outbox_jobs WHERE status='dead'"); dead != 0 {
		t.Errorf("실패한 작업 %d건", dead)
	}
}

func checkTransactions(t *testing.T, f *bookFixture) {
	api := f.alice
	cash := f.account(api, "현금", "cash", "JPY", object{"opening_minor": 100000, "opening_on": f.today()})
	card := f.account(api, "수수료 카드", "credit_card", "JPY", object{"fx_fee_bps": 200})
	dollars := f.account(api, "달러 통장", "bank", "USD")

	split := create(api, f.expense(t, cash.Id, "", 1500, "JPY", object{"category_id": nil, "merchant_name": "서점",
		"splits": []object{{"category_id": f.categories["food.grocery"], "amount_minor": 1000}, {"category_id": f.categories["living"], "amount_minor": 500}}}))
	if len(split.Splits) != 2 || split.BaseMinorJpy != 1500 || len(split.Shares) != 2 {
		t.Errorf("나눈 지출 %+v", split)
	}

	// 12.34달러 / 0.0064 = 1,928.125엔, 수수료 2%를 더하면 1,966.6875엔이다. 마지막에 한 번만 반올림한다.
	fee := create(api, f.expense(t, card.Id, "food.eatout", 1234, "USD"))
	if fee.BaseMinorJpy != 1967 || fee.Entries[0].AmountMinor != -1967 || fee.Entries[0].AmountState != "estimated" || fee.Splits[0].AmountMinor != 1234 {
		t.Errorf("수수료 있는 달러 지출 %+v", fee)
	}
	plain := create(api, f.expense(t, dollars.Id, "food.eatout", 1234, "USD"))
	if plain.BaseMinorJpy != 1928 || plain.Entries[0].AmountMinor != -1234 {
		t.Errorf("달러 계정의 지출 %+v", plain)
	}
	won := create(api, f.expense(t, cash.Id, "food.eatout", 10000, "KRW"))
	if won.BaseMinorJpy != 1081 {
		t.Errorf("원화 지출 %d엔", won.BaseMinorJpy)
	}
	// 고시하지 않는 통화는 엔 금액을 함께 보내야 한다.
	taiwan := f.expense(t, cash.Id, "food.eatout", 12000, "TWD")
	api.request("POST", "/api/v1/ledger/transactions", taiwan, 400, nil)
	delete(taiwan, "account_id")
	taiwan["entries"] = []object{{"account_id": cash.Id, "amount_minor": -560, "original": amount(-12000, "TWD")}}
	if saved := create(api, taiwan); saved.BaseMinorJpy != 560 || saved.Splits[0].AmountMinor != 12000 {
		t.Errorf("대만 달러 지출 %+v", saved)
	}

	transfer := func(body object) object {
		return merged(object{"id": newFixtureID(t), "type": "transfer", "occurred_at": f.now, "occurred_tz": "Asia/Tokyo", "total": amount(2000, "JPY")}, body)
	}
	create(api, transfer(object{"entries": []object{{"account_id": cash.Id, "amount_minor": -2000}, {"account_id": dollars.Id, "amount_minor": 1275}}}))
	withFee := create(api, transfer(object{"entries": []object{{"account_id": cash.Id, "amount_minor": -2110}, {"account_id": card.Id, "amount_minor": 2000}},
		"splits": []object{{"category_id": f.categories["fee"], "amount_minor": 110}}}))
	if len(withFee.Splits) != 1 || withFee.Splits[0].BaseMinorJpy != 110 {
		t.Errorf("수수료 있는 이체 %+v", withFee)
	}
	refund := create(api, f.expense(t, cash.Id, "food.grocery", 300, "JPY", object{"type": "refund", "refund_of": split.Id}))
	if refund.Entries[0].AmountMinor != 300 || refund.Splits[0].AmountMinor != -300 {
		t.Errorf("환불 %+v", refund)
	}
	create(api, f.expense(t, cash.Id, "in.salary", 250000, "JPY", object{"type": "income"}))
	api.request("POST", "/api/v1/ledger/transactions", f.expense(t, cash.Id, "in.salary", 100, "JPY"), 400, nil)
	api.request("POST", "/api/v1/ledger/transactions", f.expense(t, cash.Id, "", 1500, "JPY", object{"category_id": nil,
		"splits": []object{{"category_id": f.categories["food.grocery"], "amount_minor": 1000}}}), 400, nil)

	// 100000 - 1500 - 1081 - 560 - 2000 - 2110 + 300 + 250000
	if got := f.balance(api, cash.Id); got != 343049 {
		t.Errorf("현금 잔액 %d", got)
	}
	if mine, theirs := f.balance(api, dollars.Id), f.balance(f.bob, dollars.Id); mine != 41 || theirs != mine {
		t.Errorf("달러 잔액 %d, %d", mine, theirs)
	}

	_, cursor := syncAll(f.bob, "")
	coffee := create(api, f.expense(t, cash.Id, "food.eatout", 480, "JPY", object{"merchant_name": "새 카페"}))
	changes, _ := syncAll(f.bob, cursor)
	found := map[string]any{}
	for _, change := range changes {
		if change.Data != nil {
			found[string(change.Entity)+" "+change.Id] = (*change.Data)["balance_minor"]
		}
	}
	if balance, ok := found["account "+cash.Id.String()]; !ok || fmt.Sprint(balance) != fmt.Sprint(float64(343049-480)) {
		t.Errorf("거래를 저장한 뒤 계정의 변경 %v", balance)
	}
	if _, ok := found["transaction "+coffee.Id.String()]; !ok {
		t.Error("거래의 변경이 오지 않았습니다")
	}

	// 고친 분류를 배우면 같은 가게의 다음 지출에 적용한다.
	patched := patch(f.bob, coffee, object{"total": amount(520, "JPY"), "category_id": f.categories["leisure"], "learn": true})
	if patched.BaseMinorJpy != 520 || patched.Version != coffee.Version+1 {
		t.Errorf("고친 거래 %+v", patched)
	}
	next := f.expense(t, cash.Id, "", 300, "JPY", object{"merchant_name": "새 카페"})
	delete(next, "category_id")
	if learned := create(api, next); learned.Splits[0].CategoryId.String() != f.categories["leisure"] {
		t.Errorf("배운 분류를 쓰지 않았습니다: %+v", learned.Splits)
	}
	api.request("PATCH", "/api/v1/ledger/transactions/"+coffee.Id.String(), object{"version": coffee.Version, "note": "옛 버전"}, 409, nil)

	before := f.balance(api, cash.Id)
	api.request("DELETE", "/api/v1/ledger/transactions/"+coffee.Id.String(), nil, 204, nil)
	if got := f.balance(api, cash.Id); got != before+520 {
		t.Errorf("지운 뒤의 잔액 %d", got)
	}
	trash := f.list(api, "deleted=true")
	if len(trash.Items) != 1 || trash.Items[0].Id != coffee.Id {
		t.Fatalf("휴지통 %d건", len(trash.Items))
	}
	var batch gen.BatchResult
	api.request("POST", "/api/v1/ledger/transactions:batch", object{"action": "restore",
		"items": []object{{"id": coffee.Id, "version": trash.Items[0].Version}}}, 200, &batch)
	if len(batch.Succeeded) != 1 || f.balance(api, cash.Id) != before {
		t.Errorf("되살리기 %+v", batch)
	}
	api.request("POST", "/api/v1/ledger/transactions:batch", object{"action": "set_category", "category_id": f.categories["beauty"],
		"items": []object{{"id": plain.Id, "version": plain.Version}, {"id": fee.Id, "version": fee.Version + 9}, {"id": newFixtureID(t), "version": 1}}}, 200, &batch)
	if len(batch.Succeeded) != 1 || len(batch.Conflicts) != 1 || len(batch.Missing) != 1 {
		t.Errorf("여러 건 분류 변경 %+v", batch)
	}

	var adjusted gen.Account
	api.request("POST", "/api/v1/ledger/accounts/"+dollars.Id.String()+"/balance", object{"on_date": f.today(), "balance_minor": 5000}, 200, &adjusted)
	if adjusted.BalanceMinor != 5000 {
		t.Errorf("맞춘 잔액 %d", adjusted.BalanceMinor)
	}
	var fx gen.FxRates
	api.request("GET", "/api/v1/ledger/fx?base=JPY&quotes=USD,KRW&date="+f.today(), nil, 200, &fx)
	if fx.Rates["USD"] != "0.0064" || fx.Rates["KRW"] != "9.25" {
		t.Errorf("환율 %+v", fx)
	}
}

// 두 사람이 같은 두 계정을 반대 방향으로 동시에 쓴다. 잠금 순서가 엇갈리면 교착 상태로 실패한다.
func checkConcurrentWrites(t *testing.T, f *bookFixture) {
	left, right := f.account(f.alice, "왼쪽", "bank", "JPY"), f.account(f.alice, "오른쪽", "bank", "JPY")
	const each = 10
	var wg sync.WaitGroup
	for i := range each * 3 {
		api, from, to := f.alice, left.Id, right.Id
		if i%3 == 1 {
			api, from, to = f.bob, right.Id, left.Id
		}
		body := object{"id": newFixtureID(t), "type": "transfer", "occurred_at": f.now, "occurred_tz": "Asia/Tokyo", "total": amount(100, "JPY"),
			"entries": []object{{"account_id": from, "amount_minor": -100}, {"account_id": to, "amount_minor": 100}}}
		if i%3 == 2 {
			body = f.expense(t, left.Id, "food.eatout", 7, "JPY")
		}
		wg.Go(func() {
			if status, raw := api.send(t, http.MethodPost, "/api/v1/ledger/transactions", body, http.Header{}); status != 201 {
				t.Errorf("동시 저장 %d: %s", status, raw)
			}
		})
	}
	wg.Wait()
	if l, r := f.balance(f.alice, left.Id), f.balance(f.bob, right.Id); l != -7*each || r != 0 {
		t.Errorf("잔액 %d, %d", l, r)
	}
}

func checkBudgets(t *testing.T, f *bookFixture) {
	month := f.now.Format("2006-01")
	var budgets struct{ Items []gen.Budget }
	f.alice.request("PUT", "/api/v1/ledger/budgets", object{"month": month + "-01", "budgets": []object{{"amount": amount(300000, "JPY")},
		{"category_id": f.categories["food.grocery"], "amount": amount(50000, "JPY"), "rollover": "both"}}}, 200, &budgets)
	if len(budgets.Items) != 2 {
		t.Fatalf("월 예산 %d건", len(budgets.Items))
	}
	var mine, theirs gen.LedgerSummary
	f.alice.request("GET", "/api/v1/ledger/summary?month="+month, nil, 200, &mine)
	f.bob.request("GET", "/api/v1/ledger/summary?month="+month, nil, 200, &theirs)
	totals := f.list(f.alice, "from="+mine.From.String()+"&to="+mine.To.String()).Totals
	if mine.ExpenseMinorJpy == 0 || mine.ExpenseMinorJpy != totals.ExpenseMinorJpy || mine.IncomeMinorJpy != totals.IncomeMinorJpy ||
		mine.FixedMinorJpy+mine.VariableMinorJpy != mine.ExpenseMinorJpy || value(mine.RemainingMinorJpy) != 300000-mine.ExpenseMinorJpy ||
		theirs.ExpenseMinorJpy != mine.ExpenseMinorJpy || mine.HiddenCount != 0 {
		t.Errorf("월 요약 %+v, 목록 %+v", mine, totals)
	}
	var byCategory, byDay int64
	for _, category := range mine.Categories {
		byCategory += category.SpentMinorJpy
	}
	for _, day := range mine.Days {
		byDay += day.SpentMinorJpy
	}
	if byCategory != mine.ExpenseMinorJpy || byDay != mine.ExpenseMinorJpy {
		t.Errorf("분류 합 %d, 날짜 합 %d, 지출 %d", byCategory, byDay, mine.ExpenseMinorJpy)
	}

	// 여행의 전체 예산과 여행 정보의 예산은 어느 쪽에서 고쳐도 같다.
	trip := f.trip(f.today(), f.today())
	path := "/api/v1/trips/" + trip.Trip.ID
	f.alice.request("PUT", "/api/v1/ledger/budgets", object{"trip_id": trip.Trip.ID, "budgets": []object{{"amount": amount(80000, "JPY")}}}, 200, nil)
	var detail struct{ Trip gen.Trip }
	f.alice.request("GET", path, nil, 200, &detail)
	if value(detail.Trip.BudgetJpy) != 80000 {
		t.Errorf("여행 정보의 예산 %d", value(detail.Trip.BudgetJpy))
	}
	f.alice.request("PATCH", path, object{"version": detail.Trip.Version, "budget_jpy": 90000, "budget_krw": 925000}, 200, nil)
	f.alice.request("GET", "/api/v1/ledger/budgets?trip_id="+trip.Trip.ID, nil, 200, &budgets)
	amounts := map[string]int64{}
	for _, budget := range budgets.Items {
		amounts[string(budget.Amount.Currency)] = budget.Amount.Minor
	}
	if !maps.Equal(amounts, map[string]int64{"JPY": 90000, "KRW": 925000}) {
		t.Errorf("여행 예산 %v", amounts)
	}
	cash := f.account(f.alice, "여행 현금", "cash", "JPY")
	create(f.alice, f.expense(t, cash.Id, "food.eatout", 1234, "USD", object{"trip_id": trip.Trip.ID}))
	create(f.bob, f.expense(t, cash.Id, "travel.transport", 2000, "JPY", object{"trip_id": trip.Trip.ID}))
	var ledger gen.TripLedgerSummary
	f.bob.request("GET", path+"/ledger", nil, 200, &ledger)
	// 90,000엔과 925,000원 / 9.25 = 100,000엔
	if ledger.SpentMinorJpy != 1928+2000 || value(ledger.BudgetMinorJpy) != 190000 {
		t.Errorf("여행 지출 %+v", ledger)
	}
	f.alice.request("GET", path+"/budget-draft", nil, 200, nil)
}

// 정산은 다른 시험의 거래가 없는 지난달로 확인한다.
func checkSettlement(t *testing.T, f *bookFixture) {
	at := f.now.AddDate(0, 0, 1-f.now.Day()).AddDate(0, -1, 4)
	from, to := at.AddDate(0, 0, -4).Format(time.DateOnly), at.AddDate(0, 0, 15).Format(time.DateOnly)
	bank := f.account(f.alice, "앨리스 통장", "bank", "JPY", object{"owner_sub": "admin-1"})
	wallet := f.account(f.bob, "밥 통장", "bank", "JPY", object{"owner_sub": "admin-2"})
	paid := create(f.alice, f.expense(t, bank.Id, "food.grocery", 46000, "JPY", object{"occurred_at": at}))
	path := "/api/v1/ledger/settlement?from=" + from + "&to=" + to
	preview := func(path string) gen.SettlementPreview {
		t.Helper()
		var mine, theirs gen.SettlementPreview
		f.alice.request("GET", path, nil, 200, &mine)
		f.bob.request("GET", path, nil, 200, &theirs)
		if fmt.Sprint(mine) != fmt.Sprint(theirs) {
			t.Errorf("두 사람의 정산이 다릅니다: %+v, %+v", mine, theirs)
		}
		return mine
	}
	if got := preview(path); got.AmountMinorJpy != 23000 || value(got.FromSub) != "admin-2" || value(got.ToSub) != "admin-1" {
		t.Fatalf("정산 미리 보기 %+v", got)
	}
	var settlement gen.Settlement
	f.bob.request("POST", "/api/v1/ledger/settlements", object{"id": newFixtureID(t), "from": from, "to": to,
		"from_account_id": wallet.Id, "to_account_id": bank.Id}, 201, &settlement)
	if settlement.AmountMinorJpy != 23000 || settlement.TransactionId.IsNull() {
		t.Errorf("정산 %+v", settlement)
	}
	if a, b := f.balance(f.bob, bank.Id), f.balance(f.alice, wallet.Id); a != -23000 || b != -23000 {
		t.Errorf("정산 뒤의 잔액 %d, %d", a, b)
	}
	if got := preview(path); got.AmountMinorJpy != 0 {
		t.Errorf("정산한 뒤에 남은 금액 %d", got.AmountMinorJpy)
	}
	// 정산한 뒤에 고친 차이만 다음 정산에 들어간다.
	var current gen.Transaction
	f.alice.request("GET", "/api/v1/ledger/transactions/"+paid.Id.String(), nil, 200, &current)
	patch(f.alice, current, object{"total": amount(50000, "JPY")})
	later := at.AddDate(0, 0, 16).Format(time.DateOnly)
	if got := preview("/api/v1/ledger/settlement?from=" + later + "&to=" + later); got.AmountMinorJpy != 2000 || value(got.FromSub) != "admin-2" {
		t.Errorf("고친 차이 %+v", got)
	}
}

func checkReceipts(t *testing.T, f *bookFixture) {
	card := f.account(f.alice, "영수증 카드", "credit_card", "JPY", object{"mask": "1234"})
	photo := receiptPhoto(t, 1)
	printed := f.printedReceipt("テスト商店", 500, object{"reg_no": "T1234567890123", "items": []any{
		printedItem("牛乳 1000ml", 200, "same"), printedItem("洗剤", 300, "living")}})
	f.model.expect(answer(t, "receipt", printed))
	created := f.upload(f.alice, "image/jpeg", photo)
	if len(created.DuplicateReceiptIds) != 0 {
		t.Errorf("처음 올린 사진의 중복 %v", created.DuplicateReceiptIds)
	}
	receipt := f.settled(f.alice, f.finished(f.alice, created.Scan.Id))
	calls := f.model.taken(t)
	if len(calls) == 0 {
		t.Fatal("모델을 부르지 않았습니다")
	}
	for _, call := range calls {
		if call.Model != "gemini-flash" || call.Effort == "" || call.header.Get("x-litellm-enable-message-redaction") != "true" {
			t.Errorf("모델 요청 %s %s %q", call.Model, call.Effort, call.header.Get("x-litellm-enable-message-redaction"))
		}
		if !strings.Contains(call.body, "receipt_v1") || !strings.Contains(call.body, "unsure") {
			t.Error("실행 파일에 넣은 지시문과 스키마를 보내지 않았습니다")
		}
		for _, private := range []string{"temperature", "35.512", "139.612", "admin-1", "seon", "kkogu", base64Exif} {
			if strings.Contains(call.body, private) {
				t.Errorf("모델 요청에 %q가 있습니다", private)
			}
		}
	}
	if receipt.ReviewState != "needs_review" || value(receipt.TotalMinor) != 500 || len(receipt.Items) != 2 || len(receipt.Images) != 1 ||
		value(receipt.Suggested.AccountId) != card.Id {
		t.Fatalf("인식한 영수증 %+v", receipt)
	}
	image, err := http.Get(receipt.Images[0].Url) //nolint:gosec,noctx // 시험용 MinIO의 서명 주소이다.
	must(t, err)
	body, err := io.ReadAll(image.Body)
	must(t, errors.Join(err, image.Body.Close()))
	if image.StatusCode != 200 || !bytes.Equal(body, photo) {
		t.Errorf("서명 주소의 응답 %d, %d바이트", image.StatusCode, len(body))
	}
	var review gen.ReviewPage
	f.bob.request("GET", "/api/v1/review", nil, 200, &review)
	if review.Counts["receipt"] != 1 {
		t.Errorf("확인함 %v", review.Counts)
	}

	result := f.confirm(f.alice, receipt, object{"split_by_item": true})
	if result.Transaction.BaseMinorJpy != 500 || len(result.Transaction.Splits) != 2 || result.Receipt.ReviewState != "confirmed" ||
		!slices.Equal(result.Transaction.ReceiptIds, []gen.ID{receipt.Id}) {
		t.Errorf("확정 %+v", result)
	}
	if got := f.balance(f.bob, card.Id); got != -500 {
		t.Errorf("확정한 뒤의 잔액 %d", got)
	}
	var prices struct{ Items []gen.PriceHistory }
	f.bob.request("GET", "/api/v1/receipt-items?q=%E7%89%9B%E4%B9%B3", nil, 200, &prices)
	if len(prices.Items) != 1 || len(prices.Items[0].Points) != 1 || prices.Items[0].Points[0].UnitPrice.Minor != 200 {
		t.Errorf("가격 이력 %+v", prices)
	}

	// 같은 영수증을 다시 등록해도 합계가 늘지 않는다.
	transactions := f.count(t, "ledger_transactions")
	f.model.expect(answer(t, "receipt", printed))
	again := f.upload(f.bob, "image/jpeg", photo)
	if !slices.Equal(again.DuplicateReceiptIds, []gen.ID{receipt.Id}) {
		t.Errorf("등록할 때의 중복 %v", again.DuplicateReceiptIds)
	}
	duplicate := f.settled(f.bob, f.finished(f.bob, again.Scan.Id))
	if duplicate.ReviewState != "duplicate" || value(duplicate.DuplicateOf) != receipt.Id || f.count(t, "ledger_transactions") != transactions {
		t.Errorf("중복 영수증 %s", duplicate.ReviewState)
	}

	dollars := f.scanned(f.alice, 2, f.printedReceipt("US SHOP", 1234, object{"currency": "USD", "total": json.Number("12.34"),
		"items": []any{merged(printedItem("BOOK", 0, "same"), object{"amount": json.Number("12.34")})}, "payments": []any{}}))
	// 이 카드는 수수료가 없으므로 12.34 / 0.0064 = 1,928.125엔이다.
	if got := f.confirm(f.alice, dollars, object{"account_id": card.Id}); got.Transaction.BaseMinorJpy != 1928 || got.Transaction.Total.Minor != 1234 {
		t.Errorf("달러 영수증 %+v", got.Transaction)
	}

	wrong := f.scanned(f.alice, 3, f.printedReceipt("取消商店", 900))
	confirmed := f.confirm(f.alice, wrong, nil)
	var rejected gen.Receipt
	f.alice.request("POST", "/api/v1/receipts/"+wrong.Id.String()+"/reject", object{"version": confirmed.Receipt.Version}, 200, &rejected)
	f.alice.request("GET", "/api/v1/ledger/transactions/"+confirmed.Transaction.Id.String(), nil, 404, nil)
	if rejected.ReviewState != "rejected" {
		t.Errorf("제외한 영수증 %s", rejected.ReviewState)
	}
	f.model.taken(t)
}

// base64Exif는 EXIF 머리글을 사진의 처음에 둔 JPEG의 base64이다. 재인코딩한 사진에는 나오지 않는다.
const base64Exif = "RXhpZg"

func checkModelFallback(t *testing.T, f *bookFixture) {
	busy := modelAnswer{status: http.StatusServiceUnavailable, cost: "0.0001"}
	f.model.expect(busy, busy)
	receipt := f.scanned(f.alice, 4, f.printedReceipt("予備商店", 610))
	models := func() (names []string) {
		for _, call := range f.model.taken(t) {
			names = append(names, call.Model)
		}
		return names
	}
	if got := models(); !slices.Equal(got, []string{"gemini-flash", "gemini-flash", "openai-lite"}) || value(receipt.TotalMinor) != 610 {
		t.Errorf("모델 호출 순서 %v", got)
	}

	// PDF는 예비 모델에 보내지 않고 10분 뒤에 다시 시도한다.
	f.model.expect(busy, busy)
	scan := f.upload(f.alice, "application/pdf", []byte("%PDF-1.7\n% fixture\n%%EOF\n")).Scan.Id
	retry := "outbox_jobs WHERE job_type='receipt.parse' AND payload->>'scan_id'=$1 AND status='queued' AND next_run_at BETWEEN now()+interval '9 minutes' AND now()+interval '10 minutes'"
	eventually(t, func() bool { return f.count(t, retry, scan.String()) == 1 })
	if got := models(); !slices.Equal(got, []string{"gemini-flash", "gemini-flash"}) {
		t.Errorf("PDF의 모델 호출 %v", got)
	}

	var saved string
	must(t, f.db.QueryRow(f.alice.ctx, "SELECT sum((usage->>'cost_usd')::numeric)::text FROM receipt_scans").Scan(&saved))
	exported, err := strconv.ParseFloat(f.modelCost(t), 64)
	must(t, err)
	if expected, err := strconv.ParseFloat(saved, 64); err != nil || exported != expected || exported == 0 {
		t.Errorf("사용 금액 지표 %v, 저장한 값 %s", exported, saved)
	}
	// 지난달에 만든 스캔은 이번 달 금액에 넣지 않는다.
	f.exec(t, "INSERT INTO receipt_scans (id,source,owner_sub,state,usage,created_at) VALUES ($1,'web','admin-1','done','{\"cost_usd\":\"5\"}',$2)",
		newFixtureID(t), monthStart(f.now).Add(-time.Second))
	if again, err := strconv.ParseFloat(f.modelCost(t), 64); err != nil || again != exported {
		t.Errorf("지난달을 더한 사용 금액 %v", again)
	}
}

func checkMatchAndSplit(t *testing.T, f *bookFixture) {
	cash := f.account(f.alice, "연결 현금", "cash", "JPY")
	typed := create(f.alice, f.expense(t, cash.Id, "food.grocery", 1270, "JPY", object{"merchant_name": "フレッシュマート"}))
	linked := f.scanned(f.alice, 5, f.printedReceipt("フレッシュマート", 1270, object{"payments": []any{}}))
	if value(linked.TransactionId) != typed.Id || linked.ReviewState != "total_only" {
		t.Fatalf("연결한 영수증 %s, 거래 %s", linked.ReviewState, value(linked.TransactionId))
	}
	if got := f.balance(f.alice, cash.Id); got != -1270 {
		t.Errorf("합친 뒤의 잔액 %d", got)
	}
	var merged gen.Transaction
	f.bob.request("GET", "/api/v1/ledger/transactions/"+typed.Id.String(), nil, 200, &merged)
	if merged.Version != typed.Version+1 || !slices.Equal(merged.ReceiptIds, []gen.ID{linked.Id}) {
		t.Errorf("합친 거래 %+v", merged)
	}
	// 연결된 영수증을 거래 없이 확정하면 새 거래로 나뉜다.
	split := f.confirm(f.alice, linked, object{"account_id": cash.Id})
	f.alice.request("GET", "/api/v1/ledger/transactions/"+typed.Id.String(), nil, 200, &merged)
	if split.Transaction.Id == typed.Id || len(merged.ReceiptIds) != 0 || f.balance(f.bob, cash.Id) != -2540 {
		t.Errorf("나눈 거래 %s, 남은 영수증 %v, 잔액 %d", split.Transaction.Id, merged.ReceiptIds, f.balance(f.bob, cash.Id))
	}
	// 다시 그 거래를 고르면 하나로 합쳐진다. 영수증만으로 만든 거래는 남지 않아야 잔액이 맞다.
	joined := f.confirm(f.alice, split.Receipt, object{"transaction_id": typed.Id})
	if joined.Transaction.Id != typed.Id {
		t.Errorf("다시 합친 거래 %s", joined.Transaction.Id)
	}
	f.model.taken(t)
}

func checkBookingScan(t *testing.T, f *bookFixture) {
	trip := f.trip(f.today(), f.today())
	voucher, err := json.Marshal(object{"category": "lodging", "title": "시험 호텔", "booking_ref": "BK-1", "start_at": nil, "end_at": nil, "place_name": nil,
		"place_name_local": nil, "seat_info": nil, "room_type": nil, "cost_amount": nil, "cost_currency": nil})
	must(t, err)
	f.model.expect(answer(t, "booking"), modelAnswer{content: string(voucher)})
	scan := f.finished(f.alice, f.upload(f.alice, "image/jpeg", receiptPhoto(t, 6), object{"trip_id": trip.Trip.ID}).Scan.Id)
	if scan.State != "done" || value(scan.DocType) != "booking" || scan.Booking.IsNull() || value(scan.Booking).Title != "시험 호텔" {
		t.Fatalf("예약표 스캔 %s, 실패 코드 %q", scan.State, value(scan.FailureCode))
	}
	if n := f.count(t, "media_items WHERE id=$1 AND trip_id=$2 AND media_type='voucher'", value(value(scan.Booking).MediaId).String(), trip.Trip.ID); n != 1 {
		t.Errorf("예약표 원본 %d건", n)
	}
	f.model.taken(t)
}

func checkLegacyExpenses(t *testing.T, f *bookFixture) {
	trip := f.trip(f.today(), f.today())
	path := "/api/v1/trips/" + trip.Trip.ID + "/expenses"
	add := func(price float64, currency, category, method string) gen.Expense {
		t.Helper()
		var saved gen.Expense
		f.alice.request("POST", path, object{"amount": price, "currency": currency, "category": category, "merchant_name": "옛 화면 " + category,
			"payment_method": method, "spent_at": f.now}, 201, &saved)
		if saved.Amount != price || string(saved.Currency) != currency || saved.Category != category || saved.PaymentMethod != method {
			t.Errorf("저장한 지출 %+v", saved)
		}
		return saved
	}
	meal := add(1200, "JPY", "meal", "card")
	add(10000, "KRW", "transport", "ic")
	type expensePage struct {
		Items  []gen.Expense
		Totals gen.ExpenseTotals
	}
	read := func(api apiClient) (page expensePage) {
		t.Helper()
		api.request("GET", path, nil, 200, &page)
		return page
	}
	if got := read(f.bob); len(got.Items) != 2 || got.Totals.JPY != 1200 || got.Totals.KRW != 10000 {
		t.Errorf("기존 지출 목록 %+v", got)
	}
	// 새 가계부에서도 같은 거래이다.
	page := f.list(f.bob, "trip="+trip.Trip.ID)
	if len(page.Items) != 2 || page.Totals.ExpenseMinorJpy != 1200+1081 {
		t.Fatalf("새 가계부의 여행 지출 %+v", page.Totals)
	}
	var saved gen.Expense
	f.bob.request("PATCH", "/api/v1/expenses/"+meal.Id.String(), object{"version": meal.Version, "amount": 1500}, 200, &saved)
	cash := f.account(f.alice, "새 지출", "cash", "JPY")
	create(f.alice, f.expense(t, cash.Id, "food.eatout", 1234, "USD", object{"trip_id": trip.Trip.ID}))
	// 다른 통화의 거래는 기존 화면에 엔 환산액으로 나온다.
	if got := read(f.alice); len(got.Items) != 3 || got.Totals.JPY != 1500+1928 || got.Totals.KRW != 10000 {
		t.Errorf("새 거래를 더한 목록 %+v", got.Totals)
	}
	f.alice.request("DELETE", "/api/v1/expenses/"+meal.Id.String(), nil, 204, nil)
	if got, page := read(f.bob), f.list(f.bob, "trip="+trip.Trip.ID); len(got.Items) != 2 || len(page.Items) != 2 || page.Totals.ExpenseMinorJpy != 1928+1081 {
		t.Errorf("지운 뒤의 목록 %d건, %d건", len(got.Items), len(page.Items))
	}
}

// 2단계까지의 DB에서 기존 화면으로 바꾼 지출과 예산이 0014 뒤의 새 가계부와 기존 목록에 그대로 있는지 확인한다.
func TestLedgerCutover(t *testing.T) {
	ctx := integrationContext(t)
	dsn := startPostgres(t, ctx)
	before := fstest.MapFS{}
	files, err := fs.Glob(migrations.Files, "*.sql")
	must(t, err)
	for _, name := range files {
		if name < "0014" {
			data, err := fs.ReadFile(migrations.Files, name)
			must(t, err)
			before[name] = &fstest.MapFile{Data: data}
		}
	}
	if len(before) != 13 || len(files) != 18 {
		t.Fatalf("마이그레이션 %d개, 전환 전 %d개", len(files), len(before))
	}
	store, err := postgres.Open(ctx, dsn, before)
	must(t, err)
	store.Close()
	db, err := pgx.Connect(ctx, dsn)
	must(t, err)
	defer func() { _ = db.Close(ctx) }()
	trip, moved, added, won := newFixtureID(t), newFixtureID(t), newFixtureID(t), newFixtureID(t)
	runSQL(t, ctx, db, "INSERT INTO users (sub,username,display_name) VALUES ('admin-1','seon','Seon'),('admin-2','kkogu','Kkogu')")
	runSQL(t, ctx, db, `INSERT INTO trips (id,title,start_date,end_date,countries,timezone,status,budget_jpy,created_by,updated_by)
		VALUES ($1,'전환','2026-11-01','2026-11-03','{JP}','Asia/Tokyo','completed',50000,'admin-1','admin-1')`, trip)
	expense := `INSERT INTO expenses (id,trip_id,amount,currency,category,payment_method,merchant_name,spent_at,created_by) VALUES ($1,$2,$3,$4,$5,$6,'가게',$7,'admin-1')`
	at := time.Date(2026, 11, 2, 3, 0, 0, 0, time.UTC)
	runSQL(t, ctx, db, "INSERT INTO fx_rates (rate_date,base,quote,rate,source) VALUES ('2026-11-01','JPY','KRW',9.25,'ecb')")
	runSQL(t, ctx, db, expense, moved, trip, 1000, "JPY", "meal", "card", at)
	runSQL(t, ctx, db, "SELECT journey_backfill_expenses()")
	// 1, 2단계의 화면은 expenses와 trips만 고친다.
	runSQL(t, ctx, db, "UPDATE expenses SET amount=1800,category='transport' WHERE id=$1", moved)
	runSQL(t, ctx, db, expense, added, trip, 700, "JPY", "shopping", "cash", at)
	runSQL(t, ctx, db, expense, won, trip, 10000, "KRW", "etc", "ic", at)
	runSQL(t, ctx, db, "UPDATE trips SET budget_jpy=70000,budget_krw=100000 WHERE id=$1", trip)

	issuer, token := jwks(t)
	addr, _ := launchServer(t, ctx, dsn, issuer, minioFixture{})
	waitReady(t, ctx, addr)
	api := apiClient{t: t, ctx: ctx, addr: addr, token: token("admin-2", "kkogu")}
	var old struct {
		Items  []gen.Expense
		Totals gen.ExpenseTotals
	}
	api.request("GET", "/api/v1/trips/"+trip+"/expenses", nil, 200, &old)
	ids := map[string]string{}
	for _, item := range old.Items {
		ids[item.Id.String()] = item.Category + " " + item.PaymentMethod
	}
	if !maps.Equal(ids, map[string]string{moved: "transport card", added: "shopping cash", won: "etc ic"}) || old.Totals.JPY != 2500 || old.Totals.KRW != 10000 {
		t.Errorf("전환한 뒤의 기존 목록 %v %+v", ids, old.Totals)
	}
	var page gen.TransactionPage
	api.request("GET", "/api/v1/ledger/transactions?trip="+trip, nil, 200, &page)
	for _, tx := range page.Items {
		checkZero(t, tx)
	}
	if len(page.Items) != 3 || page.Totals.ExpenseMinorJpy != 1800+700+1081 {
		t.Errorf("전환한 뒤의 새 가계부 %+v", page.Totals)
	}
	var budgets struct{ Items []gen.Budget }
	api.request("GET", "/api/v1/ledger/budgets?trip_id="+trip, nil, 200, &budgets)
	if len(budgets.Items) != 2 || budgets.Items[0].Amount.Minor+budgets.Items[1].Amount.Minor != 170000 {
		t.Errorf("전환한 뒤의 여행 예산 %+v", budgets.Items)
	}

	// 새 가계부에 직접 입력한 거래가 있으면 다시 옮기지 않고 그대로 둔다.
	runSQL(t, ctx, db, `INSERT INTO ledger_transactions (id,type,occurred_at,occurred_tz,booked_on,total_minor,currency,base_minor_jpy,created_by)
		VALUES ($1,'expense',now(),'Asia/Tokyo','2026-11-02',0,'JPY',0,'admin-1')`, newFixtureID(t))
	cutover, err := fs.ReadFile(migrations.Files, "0014_ledger_cutover.sql")
	must(t, err)
	if _, err := db.Exec(ctx, string(cutover)); err == nil || !strings.Contains(err.Error(), "직접 입력한 거래") {
		t.Errorf("두 번째 전환의 오류 %v", err)
	}
	var count int
	must(t, db.QueryRow(ctx, "SELECT count(*) FROM ledger_transactions").Scan(&count))
	if count != 4 {
		t.Errorf("실패한 전환 뒤의 거래 %d건", count)
	}
}
