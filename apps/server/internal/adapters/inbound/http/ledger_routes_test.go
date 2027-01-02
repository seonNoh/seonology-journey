package http

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const ledgerKey = "01941f29-7c00-7000-8000-000000000001"

// fakeLedger는 부른 순서와 받은 입력을 기록한다. 요약 기능은 fakeReports로 시험한다.
type fakeLedger struct {
	ledger.UseCases
	calls  []string
	input  any
	err    error
	keys   map[domain.ID]kit.StoredResponse
	tx     ledger.Transaction
	insert int
}

func (f *fakeLedger) seen(name, userSub string, input any) error {
	if userSub != "sub-a" {
		name += "?" + userSub
	}
	f.calls, f.input = append(f.calls, name), input
	return f.err
}

func (f *fakeLedger) WithinTx(ctx context.Context, run func(context.Context) error) error {
	f.calls = append(f.calls, "begin")
	return run(ctx)
}
func (f *fakeLedger) Reserve(_ context.Context, request kit.Request) (*kit.StoredResponse, error) {
	if stored, ok := f.keys[*request.Key]; ok {
		return &stored, nil
	}
	f.keys[*request.Key] = kit.StoredResponse{Method: request.Method, Path: request.Path, Hash: request.Hash}
	return nil, nil
}
func (f *fakeLedger) Complete(_ context.Context, _ string, key domain.ID, status int, body []byte) error {
	stored := f.keys[key]
	stored.Status, stored.Body = &status, body
	f.keys[key] = stored
	return nil
}

func (f *fakeLedger) GetSettings(_ context.Context, user string) (ledger.HouseholdSettings, error) {
	return ledger.HouseholdSettings{BaseCurrency: "JPY", MonthStartDay: 1, ShareMode: money.ShareEqual, Version: 1}, f.seen("GetSettings", user, nil)
}
func (f *fakeLedger) PatchSettings(_ context.Context, user string, in ledger.HouseholdSettingsPatch) (ledger.HouseholdSettings, error) {
	return ledger.HouseholdSettings{Version: 2}, f.seen("PatchSettings", user, in)
}
func (f *fakeLedger) ListAccounts(_ context.Context, user string, in ledger.AccountQuery) (ports.Page[ledger.Account], error) {
	return ports.Page[ledger.Account]{Items: []ledger.Account{{Name: "현금", BalanceMinor: -5, BalanceOn: "2026-05-10", PaymentMonthOffset: 1}}}, f.seen("ListAccounts", user, in)
}
func (f *fakeLedger) CreateAccount(_ context.Context, user string, in ledger.AccountInput) (ledger.Account, error) {
	return ledger.Account{ID: in.ID, BalanceOn: "2026-05-10"}, f.seen("CreateAccount", user, in)
}
func (f *fakeLedger) PatchAccount(_ context.Context, user string, id domain.ID, in ledger.AccountPatch) (ledger.Account, error) {
	return ledger.Account{ID: id, BalanceOn: "2026-05-10"}, f.seen("PatchAccount", user, in)
}
func (f *fakeLedger) AdjustBalance(_ context.Context, user string, id domain.ID, in ledger.BalanceInput) (ledger.Account, error) {
	return ledger.Account{ID: id, BalanceOn: "2026-05-10"}, f.seen("AdjustBalance", user, in)
}
func (f *fakeLedger) ListCategories(_ context.Context, user string, in ports.PageRequest) (ports.Page[ledger.Category], error) {
	return ports.Page[ledger.Category]{}, f.seen("ListCategories", user, in)
}
func (f *fakeLedger) CreateCategory(_ context.Context, user string, in ledger.CategoryInput) (ledger.Category, error) {
	return ledger.Category{}, f.seen("CreateCategory", user, in)
}
func (f *fakeLedger) PatchCategory(_ context.Context, user string, _ domain.ID, in ledger.CategoryPatch) (ledger.Category, error) {
	return ledger.Category{}, f.seen("PatchCategory", user, in)
}
func (f *fakeLedger) ListMerchants(_ context.Context, user string, in ledger.MerchantQuery) (ports.Page[ledger.Merchant], error) {
	return ports.Page[ledger.Merchant]{Items: []ledger.Merchant{{Name: "a"}}}, f.seen("ListMerchants", user, in)
}
func (f *fakeLedger) PatchMerchant(_ context.Context, user string, _ domain.ID, in ledger.MerchantPatch) (ledger.Merchant, error) {
	return ledger.Merchant{}, f.seen("PatchMerchant", user, in)
}
func (f *fakeLedger) ListRules(_ context.Context, user string, in ports.PageRequest) (ports.Page[ledger.CategoryRule], error) {
	return ports.Page[ledger.CategoryRule]{}, f.seen("ListRules", user, in)
}
func (f *fakeLedger) CreateRule(_ context.Context, user string, in ledger.CategoryRuleInput) (ledger.CategoryRule, error) {
	return ledger.CategoryRule{}, f.seen("CreateRule", user, in)
}
func (f *fakeLedger) PatchRule(_ context.Context, user string, _ domain.ID, in ledger.CategoryRulePatch) (ledger.CategoryRule, error) {
	return ledger.CategoryRule{}, f.seen("PatchRule", user, in)
}
func (f *fakeLedger) DeleteRule(_ context.Context, user string, _ domain.ID) error {
	return f.seen("DeleteRule", user, nil)
}
func (f *fakeLedger) ListTransactions(_ context.Context, user string, in ledger.TransactionQuery) (ledger.TransactionPage, error) {
	return ledger.TransactionPage{Items: []ledger.Transaction{f.tx}, Totals: ledger.TransactionTotals{Count: 1, ExpenseJPY: 1000, HiddenCount: 2}}, f.seen("ListTransactions", user, in)
}
func (f *fakeLedger) GetTransaction(_ context.Context, user string, _ domain.ID) (ledger.Transaction, error) {
	return f.tx, f.seen("GetTransaction", user, nil)
}
func (f *fakeLedger) CreateTransaction(_ context.Context, user string, in ledger.TransactionInput) (ledger.Transaction, error) {
	f.insert++
	return f.tx, f.seen("Create", user, in)
}
func (f *fakeLedger) Patch(_ context.Context, user string, _ domain.ID, in ledger.TransactionPatch) (ledger.Transaction, error) {
	return f.tx, f.seen("Patch", user, in)
}
func (f *fakeLedger) Delete(_ context.Context, user string, _ domain.ID) error {
	return f.seen("Delete", user, nil)
}
func (f *fakeLedger) BatchTransactions(_ context.Context, user string, in ledger.BatchRequest) (ledger.BatchResult, error) {
	return ledger.BatchResult{Succeeded: []domain.ID{in.Items[0].ID}}, f.seen("BatchTransactions", user, in)
}
func (f *fakeLedger) PrepareCreate(_ context.Context, user string, in ledger.TransactionInput) error {
	return f.seen("PrepareCreate", user, in)
}
func (f *fakeLedger) PreparePatch(_ context.Context, user string, _ domain.ID, in ledger.TransactionPatch) error {
	return f.seen("PreparePatch", user, in)
}

func newFakeLedger(t *testing.T) (*fakeLedger, func(method, target, key, body string) (int, string)) {
	t.Helper()
	fake := &fakeLedger{keys: map[domain.ID]kit.StoredResponse{}, tx: ledger.Transaction{OccurredAt: time.Unix(0, 0).UTC(), BookedOn: "2026-05-10", CreatedBy: "sub-a"}}
	api := &API{Ledger: fake, Service: &application.Service{Repositories: application.Repositories{Kit: kit.Kit{Tx: fake, Idempotency: fake}}}}
	return fake, func(method, target, key, body string) (int, string) {
		fake.calls, fake.input = nil, nil
		recorder := httptest.NewRecorder()
		r := httptest.NewRequest(method, "/api/v1"+target, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if key != "" {
			r.Header.Set("Idempotency-Key", key)
		}
		api.Handler().ServeHTTP(recorder, r.WithContext(context.WithValue(r.Context(), userKey{}, domain.User{Sub: "sub-a"})))
		return recorder.Code, recorder.Body.String()
	}
}

const newTransaction = `{"id":"` + ledgerKey + `","type":"expense","occurred_at":"2026-05-10T03:00:00Z","occurred_tz":"Asia/Tokyo","total":{"minor":48000,"currency":"KRW"},"account_id":"` + ledgerKey + `"}`

func TestLedgerRoutes(t *testing.T) {
	fake, request := newFakeLedger(t)
	const id = "/" + ledgerKey
	for _, sample := range []struct {
		method, target, body string
		status               int
		calls                []string
	}{
		{"GET", "/household/settings", "", 200, []string{"GetSettings"}},
		{"PATCH", "/household/settings", `{"version":1,"month_start_day":25}`, 200, []string{"PatchSettings"}},
		{"GET", "/ledger/accounts?include_closed=true&limit=5", "", 200, []string{"ListAccounts"}},
		{"POST", "/ledger/accounts", `{"id":"` + ledgerKey + `","name":"a","kind":"cash","currency":"JPY"}`, 201, []string{"CreateAccount"}},
		{"PATCH", "/ledger/accounts" + id, `{"version":1,"closed_at":null}`, 200, []string{"PatchAccount"}},
		{"POST", "/ledger/accounts" + id + "/balance", `{"on_date":"2026-05-10","balance_minor":-7}`, 200, []string{"AdjustBalance"}},
		{"GET", "/ledger/categories", "", 200, []string{"ListCategories"}},
		{"POST", "/ledger/categories", `{"id":"` + ledgerKey + `","code":"pet","name_ko":"a","name_ja":"b","flow":"expense"}`, 201, []string{"CreateCategory"}},
		{"PATCH", "/ledger/categories" + id, `{"version":1}`, 200, []string{"PatchCategory"}},
		{"GET", "/ledger/merchants?q=law", "", 200, []string{"ListMerchants"}},
		{"PATCH", "/ledger/merchants" + id, `{"version":1,"merge_into":"` + ledgerKey + `"}`, 200, []string{"PatchMerchant"}},
		{"GET", "/ledger/rules", "", 200, []string{"ListRules"}},
		{"POST", "/ledger/rules", `{"id":"` + ledgerKey + `","field":"merchant","operator":"equals","value":"a","category_id":"` + ledgerKey + `","apply_to_past":true}`, 201, []string{"CreateRule"}},
		{"PATCH", "/ledger/rules" + id, `{"version":1,"enabled":false}`, 200, []string{"PatchRule"}},
		{"DELETE", "/ledger/rules" + id, "", 204, []string{"DeleteRule"}},
		{"GET", "/ledger/transactions", "", 200, []string{"ListTransactions"}},
		{"GET", "/ledger/transactions" + id, "", 200, []string{"GetTransaction"}},
		{"POST", "/ledger/transactions", newTransaction, 201, []string{"PrepareCreate", "Create"}},
		{"PATCH", "/ledger/transactions" + id, `{"version":1}`, 200, []string{"PreparePatch", "Patch"}},
		{"DELETE", "/ledger/transactions" + id, "", 204, []string{"Delete"}},
		{"POST", "/ledger/transactions:batch", `{"action":"delete","items":[{"id":"` + ledgerKey + `","version":1}]}`, 200, []string{"BatchTransactions"}},
	} {
		t.Run(sample.method+" "+sample.target, func(t *testing.T) {
			status, body := request(sample.method, sample.target, "", sample.body)
			if status != sample.status || !slices.Equal(fake.calls, sample.calls) {
				t.Fatalf("%d %v %s", status, fake.calls, body)
			}
			for err, want := range map[error]int{domain.ErrNotFound: 404, domain.ErrValidation: 400, domain.ErrForbidden: 403, domain.VersionConflictError{CurrentVersion: 4}: 409} {
				fake.err = err
				if status, body := request(sample.method, sample.target, "", sample.body); status != want {
					t.Errorf("%v = %d %s", err, status, body)
				}
			}
			fake.err = nil
			// 저장 요청은 모두 멱등 키를 쓴다. 다시 보내면 사용 사례를 부르지 않는다.
			if sample.method == "GET" {
				return
			}
			clear(fake.keys)
			first, firstBody := request(sample.method, sample.target, ledgerKey, sample.body)
			if last := fake.calls[len(fake.calls)-1]; first != sample.status || !slices.Contains(fake.calls, "begin") || last != sample.calls[len(sample.calls)-1] {
				t.Fatalf("첫 요청 %d %v", first, fake.calls)
			}
			again, againBody := request(sample.method, sample.target, ledgerKey, sample.body)
			if again != first || firstBody != againBody || slices.Contains(fake.calls, sample.calls[len(sample.calls)-1]) {
				t.Fatalf("다시 보낸 요청 %d %v %s", again, fake.calls, againBody)
			}
		})
	}
}

// 외부 환율은 트랜잭션을 열기 전에 받는다.
func TestLedgerRatesBeforeTx(t *testing.T) {
	fake, request := newFakeLedger(t)
	if status, body := request("POST", "/ledger/transactions", ledgerKey, newTransaction); status != 201 || !slices.Equal(fake.calls, []string{"PrepareCreate", "begin", "Create"}) {
		t.Fatalf("%d %v %s", status, fake.calls, body)
	}
	if status, _ := request("POST", "/ledger/transactions", ledgerKey, strings.Replace(newTransaction, "48000", "48001", 1)); status == 201 || fake.insert != 1 {
		t.Fatalf("같은 키의 다른 본문 %d, 저장 %d회", status, fake.insert)
	}
}

// 생략한 칸은 그대로 두고 null은 지운다.
func TestTransactionPatchInput(t *testing.T) {
	fake, request := newFakeLedger(t)
	patch := func(body string) ledger.TransactionPatch {
		t.Helper()
		if status, text := request("PATCH", "/ledger/transactions/"+ledgerKey, "", body); status != 200 {
			t.Fatalf("%d %s", status, text)
		}
		return fake.input.(ledger.TransactionPatch)
	}
	if in := patch(`{"version":3}`); !reflect.DeepEqual(in, ledger.TransactionPatch{Version: 3}) {
		t.Fatalf("생략 %+v", in)
	}
	in := patch(`{"version":3,"note":null,"trip_id":null,"merchant_name":"a","tags":[],"total":{"minor":0,"currency":"USD"},"learn":true}`)
	if !in.Note.Set || in.Note.Value != nil || !in.TripID.Set || in.TripID.Value != nil || *in.MerchantName.Value != "a" || in.Tags == nil || len(*in.Tags) != 0 ||
		*in.Total != (money.Money{Currency: "USD"}) || !in.Learn || in.ReviewState != nil || in.WarrantyUntil.Set {
		t.Fatalf("null %+v", in)
	}
	category := `{"version":3,"category_id":"` + ledgerKey + `"`
	if in := patch(category + `}`); in.ReviewState == nil || *in.ReviewState != ledger.ReviewConfirmed {
		t.Fatal("사람이 고친 분류를 확정하지 않음")
	}
	if in := patch(category + `,"reviewer_sub":"sub-b"}`); in.ReviewState != nil || *in.ReviewerSub.Value != "sub-b" {
		t.Fatal("물어본 거래를 확정함")
	}
	in = patch(`{"version":3,"entries":[{"account_id":"` + ledgerKey + `","amount_minor":-6038,"original":{"minor":-48000,"currency":"KRW"}}],"splits":[],"shares":[{"user_sub":"sub-a","share_bps":10000}]}`)
	if entry := (*in.Entries)[0]; entry.AmountMinor != -6038 || *entry.Original != (money.Money{Minor: -48000, Currency: "KRW"}) || len(*in.Splits) != 0 || (*in.Shares)[0].ShareBps != 10000 {
		t.Fatalf("줄 %+v", in)
	}
}

func TestTransactionQueryInput(t *testing.T) {
	fake, request := newFakeLedger(t)
	target := "/ledger/transactions?from=2026-05-01&to=2026-05-31&trip=" + ledgerKey + "&category=" + ledgerKey + "&account=" + ledgerKey +
		"&payer=shared&type=refund&review=needs_review&min_minor_jpy=1000&q=caf%C3%A9&deleted=true&limit=20"
	status, body := request("GET", target, "", "")
	if status != 200 {
		t.Fatalf("%d %s", status, body)
	}
	in := fake.input.(ledger.TransactionQuery)
	if *in.From != "2026-05-01" || *in.To != "2026-05-31" || in.TripID.String() != ledgerKey || in.CategoryID == nil || in.AccountID == nil || *in.PayerSub != "shared" ||
		*in.Type != ledger.TypeRefund || *in.ReviewState != ledger.ReviewNeeded || *in.MinJPY != 1000 || in.Q != "café" || !in.Deleted || *in.Limit != 20 || in.PlaceID != nil {
		t.Fatalf("%+v", in)
	}
}

// 목록의 빈 배열과 null은 계약에 적힌 대로 항상 나온다.
func TestTransactionModel(t *testing.T) {
	fake, request := newFakeLedger(t)
	id := domain.ID{}
	if err := id.UnmarshalText([]byte(ledgerKey)); err != nil {
		t.Fatal(err)
	}
	rate, source, on := "8.2386993", "ecb", domain.Date("2026-05-08")
	fake.tx.ID, fake.tx.Total, fake.tx.BaseJPY = id, money.Money{Minor: 48000, Currency: "KRW"}, 6038
	fake.tx.Entries = []ledger.TransactionEntry{{ID: id, AccountID: id, AmountMinor: -6038, Original: &money.Money{Minor: -48000, Currency: "KRW"}, BaseJPY: -6038,
		FXRate: &rate, FXDate: &on, FXSource: &source, AmountState: ledger.AmountEstimated}}
	_, body := request("GET", "/ledger/transactions", "", "")
	var page struct{ Items []map[string]any }
	if err := json.Unmarshal([]byte(body), &page); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, `"hidden_count":2`) {
		t.Fatal(body)
	}
	item := page.Items[0]
	for _, name := range []string{"splits", "shares", "tags", "receipt_ids", "media_ids", "capture_ids"} {
		if list, ok := item[name].([]any); !ok || len(list) != 0 {
			t.Errorf("%s = %v", name, item[name])
		}
	}
	for _, name := range []string{"trip_id", "note", "merchant_id", "reviewer_sub", "deleted_at", "warranty_until"} {
		if value, ok := item[name]; !ok || value != nil {
			t.Errorf("%s = %v, %v", name, value, ok)
		}
	}
	if !strings.Contains(body, `"fx_rate":"8.2386993"`) || !strings.Contains(body, `"original":{"currency":"KRW","minor":-48000}`) {
		t.Fatal(body)
	}
}

func TestMoneyInputRejects(t *testing.T) {
	_, request := newFakeLedger(t)
	for _, total := range []string{`{"minor":1,"currency":"XXX"}`, `{"minor":1.5,"currency":"JPY"}`} {
		body := strings.Replace(newTransaction, `{"minor":48000,"currency":"KRW"}`, total, 1)
		if status, text := request("POST", "/ledger/transactions", "", body); status != 400 {
			t.Errorf("%s = %d %s", total, status, text)
		}
	}
}
