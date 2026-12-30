package kit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

type memoryKey struct {
	sub string
	key domain.ID
}

// memory는 실패하면 키를 되돌리는 트랜잭션을 흉내 낸다.
type memory struct {
	rows   map[memoryKey]*StoredResponse
	inside bool
}

func (m *memory) WithinTx(ctx context.Context, run func(context.Context) error) error {
	before := make(map[memoryKey]*StoredResponse, len(m.rows))
	for key, row := range m.rows {
		before[key] = row
	}
	m.inside = true
	err := run(ctx)
	m.inside = false
	if err != nil {
		m.rows = before
	}
	return err
}

func (m *memory) Reserve(_ context.Context, request Request) (*StoredResponse, error) {
	key := memoryKey{request.UserSub, *request.Key}
	if row := m.rows[key]; row != nil {
		return row, nil
	}
	m.rows[key] = &StoredResponse{Method: request.Method, Path: request.Path, Hash: request.Hash}
	return nil, nil
}

func (m *memory) Complete(_ context.Context, sub string, key domain.ID, status int, body []byte) error {
	row := *m.rows[memoryKey{sub, key}]
	row.Status, row.Body = &status, body
	m.rows[memoryKey{sub, key}] = &row
	return nil
}

type item struct {
	Name string `json:"name"`
	URL  string `json:"url,omitempty"`
}

func testKit() (*memory, Kit) {
	m := &memory{rows: make(map[memoryKey]*StoredResponse)}
	return m, Kit{Tx: m, Idempotency: m}
}

func testRequest(t *testing.T, body string) Request {
	t.Helper()
	key, err := domain.ParseID("0193a5b0-0000-7000-8000-000000000001")
	if err != nil {
		t.Fatal(err)
	}
	hash, err := RequestHash(json.RawMessage(body))
	if err != nil {
		t.Fatal(err)
	}
	return Request{UserSub: "admin-1", Key: &key, Method: "POST", Path: "/api/v1/trips", Hash: hash}
}

func TestSaveReplaysFirstResponse(t *testing.T) {
	_, k := testKit()
	request := testRequest(t, `{"name":"a"}`)
	runs := 0
	save := func(request Request) (Response[item], error) {
		return Save(t.Context(), k, request, func(context.Context) (Response[item], error) {
			runs++
			return Response[item]{Status: 201, Body: item{Name: "a"}}, nil
		})
	}
	first, err := save(request)
	if err != nil || first.Replayed || first.Status != 201 || first.Body.Name != "a" {
		t.Fatalf("first = %+v, %v", first, err)
	}
	second, err := save(request)
	if err != nil || !second.Replayed || second.Status != first.Status || second.Body != first.Body || runs != 1 {
		t.Fatalf("second = %+v, %v, runs %d", second, err, runs)
	}

	for name, change := range map[string]func(*Request){
		"hash":   func(r *Request) { r.Hash = testRequest(t, `{"name":"b"}`).Hash },
		"method": func(r *Request) { r.Method = "PATCH" },
		"path":   func(r *Request) { r.Path = "/api/v1/other" },
	} {
		changed := request
		change(&changed)
		if _, err := save(changed); !errors.Is(err, domain.ErrIdempotencyMismatch) {
			t.Errorf("%s: %v", name, err)
		}
	}
	other := request
	other.UserSub = "admin-2"
	if result, err := save(other); err != nil || result.Replayed || runs != 2 {
		t.Fatalf("other user = %+v, %v, runs %d", result, err, runs)
	}
}

func TestSaveWithoutKeyRunsEveryTime(t *testing.T) {
	m, k := testKit()
	runs := 0
	for range 2 {
		result, err := Save(t.Context(), k, Request{}, func(context.Context) (Response[item], error) {
			if !m.inside {
				t.Error("run outside a transaction")
			}
			runs++
			return Response[item]{Status: 200}, nil
		})
		if err != nil || result.Replayed {
			t.Fatalf("result = %+v, %v", result, err)
		}
	}
	if runs != 2 || len(m.rows) != 0 {
		t.Fatalf("runs %d, keys %d", runs, len(m.rows))
	}
}

func TestSaveReleasesKeyOnFailure(t *testing.T) {
	m, k := testKit()
	request := testRequest(t, `{}`)
	conflict := domain.VersionConflictError{CurrentVersion: 3}
	for name, run := range map[string]func(context.Context) (Response[item], error){
		"error":  func(context.Context) (Response[item], error) { return Response[item]{Status: 200}, conflict },
		"status": func(context.Context) (Response[item], error) { return Response[item]{}, nil },
	} {
		result, err := Save(t.Context(), k, request, run)
		if err == nil || result != (Response[item]{}) || len(m.rows) != 0 {
			t.Errorf("%s: %+v, %v, keys %d", name, result, err, len(m.rows))
		}
		if name == "error" && !errors.Is(err, domain.ErrVersionConflict) {
			t.Error(err)
		}
	}
	result, err := Save(t.Context(), k, request, func(context.Context) (Response[item], error) {
		return Response[item]{Status: 200, Body: item{Name: "retry"}}, nil
	})
	if err != nil || result.Replayed || result.Body.Name != "retry" {
		t.Fatalf("retry = %+v, %v", result, err)
	}
}

func TestSaveSkipStoreResponseRebuilds(t *testing.T) {
	m, k := testKit()
	request := testRequest(t, `{}`)
	run := func(context.Context) (Response[item], error) {
		return Response[item]{Status: 201, Body: item{Name: "a", URL: "signed-1"}}, nil
	}
	rebuild := SkipStoreResponse(func(context.Context) (item, error) {
		if m.inside {
			t.Error("rebuild inside the transaction")
		}
		return item{Name: "a", URL: "signed-2"}, nil
	})
	first, err := Save(t.Context(), k, request, run, rebuild)
	if err != nil || first.Body.URL != "signed-1" {
		t.Fatalf("first = %+v, %v", first, err)
	}
	for _, row := range m.rows {
		if row.Body != nil {
			t.Fatalf("stored body = %s", row.Body)
		}
	}
	second, err := Save(t.Context(), k, request, run, rebuild)
	if err != nil || !second.Replayed || second.Status != 201 || second.Body.URL != "signed-2" {
		t.Fatalf("second = %+v, %v", second, err)
	}
	if _, err := Save(t.Context(), k, request, run); err == nil {
		t.Fatal("missing stored response was accepted")
	}
}

func TestSaveRejectsIncompleteRequest(t *testing.T) {
	_, k := testKit()
	for name, change := range map[string]func(*Request){
		"key":  func(r *Request) { r.Key = &domain.ID{} },
		"user": func(r *Request) { r.UserSub = "" },
		"hash": func(r *Request) { r.Hash = nil },
	} {
		request := testRequest(t, `{}`)
		change(&request)
		_, err := Save(t.Context(), k, request, func(context.Context) (Response[item], error) {
			t.Errorf("%s: run called", name)
			return Response[item]{Status: 200}, nil
		})
		if !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestRequestHash(t *testing.T) {
	hash := func(body any) []byte {
		t.Helper()
		value, err := RequestHash(body)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	base := hash(json.RawMessage(`{"a":1,"b":{"c":null,"d":"x"}}`))
	if len(base) != 32 || !bytes.Equal(base, hash(json.RawMessage(" {\"b\": {\"d\":\"x\",\"c\":null}, \"a\":1}\n"))) {
		t.Fatal("equivalent bodies have different hashes")
	}
	for _, body := range []string{`{"a":2,"b":{"c":null,"d":"x"}}`, `{"a":1,"b":{"d":"x"}}`, `{"a":"1","b":{"c":null,"d":"x"}}`} {
		if bytes.Equal(base, hash(json.RawMessage(body))) {
			t.Errorf("same hash for %s", body)
		}
	}
	// 2의 53제곱보다 큰 정수도 구분한다.
	if bytes.Equal(hash(json.RawMessage(`9007199254740992`)), hash(json.RawMessage(`9007199254740993`))) {
		t.Fatal("large integers collapsed")
	}
	if !bytes.Equal(hash(nil), hash(json.RawMessage(nil))) {
		t.Fatal("empty bodies differ")
	}
	if _, err := RequestHash(json.RawMessage(`{`)); !errors.Is(err, domain.ErrValidation) {
		t.Fatal(err)
	}
}

func TestCheckVersion(t *testing.T) {
	if err := CheckVersion(2, 2); err != nil {
		t.Fatal(err)
	}
	if err := CheckVersion(2, 0); !errors.Is(err, domain.ErrValidation) {
		t.Fatal(err)
	}
	var conflict domain.VersionConflictError
	if err := CheckVersion(3, 2); !errors.As(err, &conflict) || conflict.CurrentVersion != 3 {
		t.Fatal(err)
	}
}
