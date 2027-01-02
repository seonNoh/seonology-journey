package http

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
)

type fakeImports struct {
	file    ledger.ImportFile
	commit  ledger.ImportCommit
	commits int
	err     error
}

func (f *fakeImports) ListProfiles(context.Context, string) ([]ledger.ImportProfile, error) {
	return []ledger.ImportProfile{{ID: mustID(ledgerKey), Name: "PayPay", Builtin: true, Spec: json.RawMessage(`{"header":true}`)}}, f.err
}
func (f *fakeImports) Preview(_ context.Context, _ string, in ledger.ImportFile) (ledger.ImportPreview, error) {
	f.file = in
	id, on, name, code := mustID(ledgerKey), domain.Date("2027-01-03"), "架空", "no_date"
	return ledger.ImportPreview{ID: id, Encoding: "cp932", Sample: [][]string{nil}, New: 1, Skipped: 1, Rows: []ledger.ImportRow{
		{Line: 2, Status: ledger.ImportNew, OccurredOn: &on, Amount: &money.Money{Minor: 540, Currency: "JPY"}, MerchantText: &name},
		{Line: 3, Status: ledger.ImportSkipped, Message: &code}}}, f.err
}
func (f *fakeImports) Commit(_ context.Context, _ string, in ledger.ImportCommit) (ledger.BatchResult, error) {
	f.commit = in
	f.commits++
	return ledger.BatchResult{Succeeded: []domain.ID{in.ImportID}}, f.err
}

func mustID(value string) domain.ID {
	id, err := domain.ParseID(value)
	if err != nil {
		panic(err)
	}
	return id
}

type importPart struct{ name, value string }

func importRequest(t *testing.T, api *API, parts ...importPart) (int, map[string]any) {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	for _, part := range parts {
		create := form.CreateFormField
		if part.name == "file" {
			create = func(name string) (io.Writer, error) { return form.CreateFormFile(name, "statement.csv") }
		}
		target, err := create(part.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := target.Write([]byte(part.value)); err != nil {
			t.Fatal(err)
		}
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/api/v1/ledger/imports:preview", &body)
	r.Header.Set("Content-Type", form.FormDataContentType())
	r.Header.Set("Idempotency-Key", ledgerKey)
	return importSend(t, api, r)
}

func importSend(t *testing.T, api *API, r *http.Request) (int, map[string]any) {
	t.Helper()
	w := httptest.NewRecorder()
	r = r.WithContext(context.WithValue(r.Context(), userKey{}, domain.User{Sub: "sub-a"}))
	testMiddleware().Wrap(api.Handler()).ServeHTTP(w, r)
	var result map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	return w.Code, result
}

func TestImportPreviewRoute(t *testing.T) {
	fake := &fakeImports{}
	api := &API{Imports: fake}
	file, account := importPart{"file", "a,b\n\x83\x5c,1\n"}, importPart{"account_id", ledgerKey}
	status, body := importRequest(t, api, file, account, importPart{"profile", `{"header":true}`}, importPart{"extra", "x"})
	if status != 200 || string(fake.file.Data) != file.value || fake.file.AccountID != mustID(ledgerKey) || string(fake.file.Spec) != `{"header":true}` {
		t.Fatalf("%d %+v", status, fake.file)
	}
	rows := body["rows"].([]any)
	if want := map[string]any{"line": 2.0, "status": "new", "occurred_on": "2027-01-03", "amount": map[string]any{"minor": 540.0, "currency": "JPY"},
		"merchant_text": "架空", "transaction_id": nil, "message": nil}; !reflect.DeepEqual(rows[0], want) {
		t.Errorf("줄 %v", rows[0])
	}
	if body["profile_id"] != nil || body["new_count"] != 1.0 || body["skipped_count"] != 1.0 || !reflect.DeepEqual(body["columns"], []any{}) ||
		!reflect.DeepEqual(body["sample"], []any{[]any{}}) || rows[1].(map[string]any)["message"] != "no_date" {
		t.Errorf("미리 보기 %v", body)
	}
	if status, _ := importRequest(t, api, account, file, importPart{"profile_id", ledgerKey}); status != 200 || fake.file.ProfileID == nil {
		t.Errorf("형식 번호 %d", status)
	}
	for name, sample := range map[string]struct {
		want  int
		parts []importPart
	}{
		"파일 없음":    {400, []importPart{account}},
		"계정 없음":    {400, []importPart{file}},
		"잘못된 계정":   {400, []importPart{file, {"account_id", "1"}}},
		"형식 두 개":   {400, []importPart{file, account, {"profile", "{}"}, {"profile_id", ledgerKey}}},
		"JSON 아님":  {400, []importPart{file, account, {"profile", "{"}}},
		"파일 두 개":   {400, []importPart{file, file, account}},
		"5MiB 초과":  {413, []importPart{account, {"file", strings.Repeat("1", ledger.MaxImportBytes+1)}}},
		"긴 형식":     {400, []importPart{file, account, {"profile", strings.Repeat(" ", importFieldLimit+1)}}},
		"본문 제한 초과": {413, []importPart{account, {"file", strings.Repeat("1", importLimit+1)}}},
	} {
		if status, body := importRequest(t, api, sample.parts...); status != sample.want {
			t.Errorf("%s: %d %v", name, status, body)
		}
	}
	for err, want := range map[error]int{ledger.ErrNotReady: 503, ledger.ErrTooLarge: 413, domain.ErrForbidden: 403} {
		fake.err = err
		if status, _ := importRequest(t, api, file, account); status != want {
			t.Errorf("%v: %d", err, status)
		}
	}
}

func TestImportCommitRoute(t *testing.T) {
	fake, store := &fakeImports{}, &fakeLedger{keys: map[domain.ID]kit.StoredResponse{}}
	api := &API{Imports: fake, Service: &application.Service{Repositories: application.Repositories{Kit: kit.Kit{Tx: store, Idempotency: store}}}}
	send := func(body string) (int, map[string]any) {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/ledger/imports", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Idempotency-Key", ledgerKey)
		return importSend(t, api, r)
	}
	body := `{"import_id":"` + ledgerKey + `","exclude_lines":[3,5],"save_profile":{"name":"가상","spec":{"header":true}}}`
	for range 2 {
		status, result := send(body)
		if status != 200 || !reflect.DeepEqual(result["succeeded"], []any{ledgerKey}) {
			t.Errorf("%d %v", status, result)
		}
	}
	if fake.commits != 1 || !reflect.DeepEqual(fake.commit.ExcludeLines, []int{3, 5}) || !strings.Contains(string(fake.commit.SaveProfile), `"name":"가상"`) {
		t.Errorf("확정 %d번 %+v", fake.commits, fake.commit)
	}
	store.keys = map[domain.ID]kit.StoredResponse{}
	fake.err = domain.ErrConflict
	if status, _ := send(body); status != 409 {
		t.Errorf("충돌 %d", status)
	}
	fake.err = nil
	status, page := importSend(t, api, httptest.NewRequest(http.MethodGet, "/api/v1/ledger/import-profiles", nil))
	items, _ := page["items"].([]any)
	if status != 200 || len(items) != 1 || page["nextCursor"] != nil {
		t.Errorf("형식 목록 %d %v", status, page)
	}
}
