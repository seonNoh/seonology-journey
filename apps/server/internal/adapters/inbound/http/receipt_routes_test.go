package http

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/receipts"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/receipt"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const (
	receiptTestID  = "01941f29-7c00-7000-8000-000000000001"
	receiptTestKey = "01941f29-7c00-7000-8000-0000000000aa"
)

// savedKeys는 멱등 키를 메모리에 저장한다. 실패한 요청의 키는 남기지 않는다.
type savedKeys struct {
	rows map[domain.ID]kit.StoredResponse
}

type insideTx struct{}

func (s *savedKeys) WithinTx(ctx context.Context, run func(context.Context) error) error {
	before := make(map[domain.ID]kit.StoredResponse, len(s.rows))
	for key, row := range s.rows {
		before[key] = row
	}
	err := run(context.WithValue(ctx, insideTx{}, true))
	if err != nil {
		s.rows = before
	}
	return err
}

func (s *savedKeys) Reserve(_ context.Context, request kit.Request) (*kit.StoredResponse, error) {
	if row, ok := s.rows[*request.Key]; ok {
		return &row, nil
	}
	s.rows[*request.Key] = kit.StoredResponse{Method: request.Method, Path: request.Path, Hash: request.Hash}
	return nil, nil
}

func (s *savedKeys) Complete(_ context.Context, _ string, key domain.ID, status int, body []byte) error {
	row := s.rows[key]
	row.Status, row.Body = &status, body
	s.rows[key] = row
	return nil
}

// fakeReceipts는 부를 때마다 다른 서명 주소를 준다.
type fakeReceipts struct {
	receipts.UseCases
	calls   []string
	signed  int
	scan    receipts.ScanInput
	patch   receipts.ReceiptPatch
	confirm receipts.ConfirmInput
	list    receipts.ReceiptQuery
	err     error
}

func (f *fakeReceipts) url() string {
	f.signed++
	return fmt.Sprintf("https://storage.invalid/a?X-Amz-Signature=%d", f.signed)
}

func (f *fakeReceipts) call(name string) error {
	f.calls = append(f.calls, name)
	return f.err
}

func (f *fakeReceipts) id() domain.ID {
	id, _ := domain.ParseID(receiptTestID)
	return id
}

func (f *fakeReceipts) receipt() receipts.Receipt {
	total, on, approval := int64(500), domain.Date("2027-01-01"), "SECRET-APPROVAL"
	return receipts.Receipt{ID: f.id(), ScanID: f.id(), Seq: 1, Kind: receipt.KindSale, TotalMinor: &total, IssuedOn: &on, ApprovalNo: &approval,
		ReviewState: receipts.ReviewNeeded, Visibility: ledger.VisibilityShared, OwnerSub: "sub-a", Version: 3,
		Images: []receipts.PageImage{{Page: 1, URL: f.url()}}, Suggested: receipts.Suggestion{Scope: ledger.ScopeShared}}
}

func (f *fakeReceipts) scanOf(state receipts.ScanState) receipts.Scan {
	return receipts.Scan{ID: f.id(), Source: receipts.SourceCamera, OwnerSub: "sub-a", Visibility: ledger.VisibilityShared, State: state, Version: 2,
		Location: &domain.Point{Lat: 12.5, Lng: 34.5}, Files: []receipts.ScanFile{{R2Key: "receipts/secret"}}}
}

func (f *fakeReceipts) CreateScan(_ context.Context, _ string, in receipts.ScanInput) (receipts.ScanCreated, error) {
	f.scan = in
	return receipts.ScanCreated{Scan: f.scanOf(receipts.ScanUploading), Uploads: []receipts.PageUpload{{Page: 1, Target: ports.SignedURL{URL: f.url()}}}}, f.call("create")
}

func (f *fakeReceipts) GetScan(context.Context, string, domain.ID) (receipts.Scan, error) {
	return f.scanOf(receipts.ScanReading), f.call("scan")
}

func (f *fakeReceipts) SubmitScan(context.Context, string, domain.ID) (receipts.Scan, error) {
	return f.scanOf(receipts.ScanQueued), f.call("submit")
}

func (f *fakeReceipts) RetryScan(context.Context, string, domain.ID) (receipts.Scan, error) {
	return f.scanOf(receipts.ScanQueued), f.call("retry")
}

func (f *fakeReceipts) DeleteScan(context.Context, string, domain.ID) error { return f.call("delete") }

func (f *fakeReceipts) ListReceipts(_ context.Context, _ string, query receipts.ReceiptQuery) (ports.Page[receipts.Receipt], error) {
	f.list = query
	return ports.Page[receipts.Receipt]{Items: []receipts.Receipt{f.receipt()}}, f.call("list")
}

func (f *fakeReceipts) GetReceipt(context.Context, string, domain.ID) (receipts.Receipt, error) {
	return f.receipt(), f.call("get")
}

func (f *fakeReceipts) PatchReceipt(_ context.Context, _ string, _ domain.ID, in receipts.ReceiptPatch) (receipts.Receipt, error) {
	f.patch = in
	return f.receipt(), f.call("patch")
}

func (f *fakeReceipts) result() receipts.ConfirmResult {
	return receipts.ConfirmResult{Receipt: f.receipt(), Transaction: ledger.Transaction{ID: f.id(), Type: ledger.TypeExpense, Status: ledger.StatusPosted,
		Total: money.Money{Minor: 500, Currency: "JPY"}, BookedOn: "2027-01-01", Version: 1}}
}

func (f *fakeReceipts) PrepareConfirm(ctx context.Context, _ string, _ domain.ID) error {
	if ctx.Value(insideTx{}) != nil {
		return fmt.Errorf("트랜잭션 안에서 환율을 받았습니다")
	}
	return f.call("prepare")
}

func (f *fakeReceipts) ConfirmReceipt(_ context.Context, _ string, _ domain.ID, in receipts.ConfirmInput) (receipts.ConfirmResult, error) {
	f.confirm = in
	return f.result(), f.call("confirm")
}

func (f *fakeReceipts) GetConfirmed(context.Context, string, domain.ID) (receipts.ConfirmResult, error) {
	return f.result(), f.call("confirmed")
}

func (f *fakeReceipts) RejectReceipt(context.Context, string, domain.ID, int) (receipts.Receipt, error) {
	return f.receipt(), f.call("reject")
}

func (f *fakeReceipts) SearchItems(_ context.Context, _ string, query receipts.PriceQuery) (ports.Page[receipts.PriceHistory], error) {
	point := receipts.PricePoint{BoughtOn: "2027-01-01", UnitPrice: money.Money{Minor: 250, Currency: "JPY"}, ReceiptID: f.id()}
	return ports.Page[receipts.PriceHistory]{Items: []receipts.PriceHistory{{Name: query.Q, Points: []receipts.PricePoint{point}, Lowest: &point}}}, f.call("prices")
}

type receiptServer struct {
	fake *fakeReceipts
	keys *savedKeys
	api  *API
}

func newReceiptServer() receiptServer {
	keys := &savedKeys{rows: map[domain.ID]kit.StoredResponse{}}
	fake := &fakeReceipts{}
	return receiptServer{fake, keys, &API{Receipts: fake, Service: &application.Service{Repositories: application.Repositories{Kit: kit.Kit{Tx: keys, Idempotency: keys}}}}}
}

func (s receiptServer) send(method, path, key, body string) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	r := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body))
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		r.Header.Set("Idempotency-Key", key)
	}
	s.api.Handler().ServeHTTP(recorder, r.WithContext(context.WithValue(r.Context(), userKey{}, domain.User{Sub: "sub-a"})))
	return recorder
}

var createScanBody = `{"id":"` + receiptTestID + `","source":"camera","visibility":"private","captured_at":"2027-01-01T03:00:00Z","captured_tz":"Asia/Tokyo",` +
	`"location":{"lat":12.5,"lng":34.5},"device_draft":{"total":500},"files":[{"page":1,"mime_type":"image/jpeg","byte_size":10,"sha256_hex":"` + strings.Repeat("a", 64) + `"}]}`

// 만료되는 주소가 멱등 키에 남으면, 다시 온 요청이 쓸 수 없는 주소를 받는다.
func TestReceiptSignedURLsAreNotStored(t *testing.T) {
	for name, test := range map[string]struct {
		method, path, body string
		status             int
		again              string // 같은 키로 다시 왔을 때 부르는 기능
		signature          func(map[string]any) any
	}{
		"CreateReceiptScan": {http.MethodPost, "/receipt-scans", createScanBody, http.StatusCreated, "create", func(body map[string]any) any {
			return body["uploads"].([]any)[0].(map[string]any)["target"].(map[string]any)["url"]
		}},
		"PatchReceipt":   {http.MethodPatch, "/receipts/" + receiptTestID, `{"version":3}`, http.StatusOK, "get", firstImage},
		"RejectReceipt":  {http.MethodPost, "/receipts/" + receiptTestID + "/reject", `{"version":3}`, http.StatusOK, "get", firstImage},
		"ConfirmReceipt": {http.MethodPost, "/receipts/" + receiptTestID + "/confirm", `{"version":3}`, http.StatusOK, "confirmed", func(body map[string]any) any { return firstImage(body["receipt"].(map[string]any)) }},
	} {
		t.Run(name, func(t *testing.T) {
			server := newReceiptServer()
			var urls []any
			for range 2 {
				response := server.send(test.method, test.path, receiptTestKey, test.body)
				if response.Code != test.status {
					t.Fatalf("%d %s", response.Code, response.Body)
				}
				var body map[string]any
				if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
					t.Fatal(err)
				}
				if strings.Contains(response.Body.String(), "SECRET-APPROVAL") || strings.Contains(response.Body.String(), "receipts/secret") {
					t.Error("승인 번호나 R2 키를 보냈습니다")
				}
				urls = append(urls, test.signature(body))
			}
			if urls[0] == urls[1] || !strings.Contains(urls[1].(string), "X-Amz-") {
				t.Errorf("주소를 새로 발급하지 않았습니다: %v", urls)
			}
			for _, row := range server.keys.rows {
				if row.Status == nil || len(row.Body) != 0 {
					t.Errorf("저장한 응답 %s", row.Body)
				}
			}
			if last := server.fake.calls[len(server.fake.calls)-1]; last != test.again {
				t.Errorf("부른 기능 %v", server.fake.calls)
			}
		})
	}
}

func firstImage(body map[string]any) any {
	return body["images"].([]any)[0].(map[string]any)["url"]
}

func TestReceiptScanSavesOnce(t *testing.T) {
	for name, test := range map[string]struct {
		method, path string
		status       int
	}{
		"submit": {http.MethodPost, "/receipt-scans/" + receiptTestID + "/submit", http.StatusAccepted},
		"retry":  {http.MethodPost, "/receipt-scans/" + receiptTestID + "/retry", http.StatusAccepted},
		"delete": {http.MethodDelete, "/receipt-scans/" + receiptTestID, http.StatusNoContent},
	} {
		t.Run(name, func(t *testing.T) {
			server := newReceiptServer()
			first := server.send(test.method, test.path, receiptTestKey, "")
			second := server.send(test.method, test.path, receiptTestKey, "")
			if first.Code != test.status || second.Code != test.status || first.Body.String() != second.Body.String() || len(server.fake.calls) != 1 {
				t.Errorf("%d %d, 부른 횟수 %d: %s", first.Code, second.Code, len(server.fake.calls), first.Body)
			}
			// 다른 요청에 같은 키를 쓰면 거절한다.
			if response := server.send(http.MethodPost, "/receipts/"+receiptTestID+"/reject", receiptTestKey, `{"version":3}`); response.Code < 400 {
				t.Errorf("다른 요청의 같은 키 %d", response.Code)
			}
		})
	}
}

func TestReceiptInputs(t *testing.T) {
	server := newReceiptServer()
	if response := server.send(http.MethodPost, "/receipt-scans", "", createScanBody); response.Code != http.StatusCreated ||
		strings.Contains(response.Body.String(), "12.5") {
		t.Fatalf("%d %s", response.Code, response.Body)
	}
	if in := server.fake.scan; *in.Visibility != ledger.VisibilityPrivate || in.Location == nil || in.Location.Lat != 12.5 || string(in.DeviceDraft) != `{"total":500}` ||
		in.Files[0].ByteSize != 10 || !in.CapturedAt.Equal(time.Date(2027, 1, 1, 3, 0, 0, 0, time.UTC)) {
		t.Error("스캔 요청을 그대로 넘기지 않았습니다")
	}

	body := `{"version":3,"merchant_name":null,"people":2,"total_minor":510,"issued_on":"2026-12-31","items":[{"name_raw":"a","amount_minor":510,"quantity":"1.5"}]}`
	if response := server.send(http.MethodPatch, "/receipts/"+receiptTestID, "", body); response.Code != http.StatusOK {
		t.Fatalf("%d %s", response.Code, response.Body)
	}
	if in := server.fake.patch; !in.MerchantName.Set || in.MerchantName.Value != nil || in.Branch.Set || *in.People.Value != 2 || *in.TotalMinor != 510 ||
		*in.IssuedOn != "2026-12-31" || *(*in.Items)[0].Quantity != "1.5" || (*in.Items)[0].DiscountMinor != 0 {
		t.Error("수정 요청을 그대로 넘기지 않았습니다")
	}

	for body, split := range map[string]bool{
		`{"version":3}`: true,
		`{"version":3,"category_id":"` + receiptTestID + `"}`:                      false,
		`{"version":3,"category_id":"` + receiptTestID + `","split_by_item":true}`: true,
		`{"version":3,"split_by_item":false,"our_share_minor":250}`:                false,
	} {
		if response := server.send(http.MethodPost, "/receipts/"+receiptTestID+"/confirm", "", body); response.Code != http.StatusOK || server.fake.confirm.SplitByItem != split {
			t.Errorf("%s: %d, 품목별 %t", body, response.Code, server.fake.confirm.SplitByItem)
		}
	}

	if response := server.send(http.MethodGet, "/receipts?state=needs_review&from=2026-12-01&trip="+receiptTestID, "", ""); response.Code != http.StatusOK ||
		*server.fake.list.State != receipts.ReviewNeeded || *server.fake.list.From != "2026-12-01" || server.fake.list.TripID == nil || server.fake.list.To != nil {
		t.Errorf("목록 %d", response.Code)
	}
	if response := server.send(http.MethodGet, "/receipt-items?q=milk", "", ""); response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"minor":250`) {
		t.Errorf("가격 이력 %d %s", response.Code, response.Body)
	}
	for _, path := range []string{"/receipt-scans/" + receiptTestID, "/receipts/" + receiptTestID} {
		if response := server.send(http.MethodGet, path, "", ""); response.Code != http.StatusOK || strings.Contains(response.Body.String(), "SECRET-APPROVAL") {
			t.Errorf("%s: %d", path, response.Code)
		}
	}
}

func TestReceiptErrors(t *testing.T) {
	for err, want := range map[error]int{
		domain.ErrNotFound: http.StatusNotFound, domain.ErrForbidden: http.StatusForbidden, domain.ErrValidation: http.StatusBadRequest,
		domain.VersionConflictError{CurrentVersion: 4}: http.StatusConflict,
	} {
		server := newReceiptServer()
		server.fake.err = err
		if response := server.send(http.MethodPatch, "/receipts/"+receiptTestID, receiptTestKey, `{"version":3}`); response.Code != want || len(server.keys.rows) != 0 {
			t.Errorf("%v: %d, 남은 키 %d개", err, response.Code, len(server.keys.rows))
		}
	}
}
