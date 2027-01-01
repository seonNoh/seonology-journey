package ai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	shared "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const receiptFixture = `{"doc_type":"receipt","receipts":[{"total":1234.50,"unsure":[]}]}`

func receiptAdapter(t *testing.T, handler http.HandlerFunc, change func(*ReceiptConfig)) *ReceiptAdapter {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	prompt, err := os.ReadFile("../../../application/receipts/prompt/prompt.txt")
	if err != nil {
		t.Fatal(err)
	}
	schema, err := os.ReadFile("../../../application/receipts/prompt/schema.json")
	if err != nil {
		t.Fatal(err)
	}
	cfg := ReceiptConfig{HTTP: shared.HTTP{BaseURL: server.URL}, APIKey: "fixture", FallbackModel: "openai-lite", Prompt: string(prompt), Schema: schema}
	if change != nil {
		change(&cfg)
	}
	a, err := NewReceiptAdapter(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func receiptBody(t *testing.T, finish, content, refusal string) []byte {
	t.Helper()
	message := map[string]any{"content": content, "refusal": nil}
	if refusal != "" {
		message = map[string]any{"content": nil, "refusal": refusal}
	}
	body, err := json.Marshal(map[string]any{
		"choices": []any{map[string]any{"finish_reason": finish, "message": message}},
		"usage":   map[string]int{"prompt_tokens": 2100, "completion_tokens": 640},
	})
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func imageRequest() ReceiptRequest {
	return ReceiptRequest{Model: ReceiptModelPrimary, Pages: []ReceiptPage{{MIMEType: "image/jpeg", Data: []byte("page-1")}}}
}

func dataURL(mimeType, data string) string {
	return "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString([]byte(data))
}

func TestReceiptRequestShape(t *testing.T) {
	captured := time.Date(2027, 1, 9, 18, 24, 0, 0, time.FixedZone("", 9*60*60))
	image := func(data string) any {
		return map[string]any{"type": "image_url", "image_url": map[string]any{"url": dataURL("image/jpeg", data), "detail": "high"}}
	}
	for _, tc := range []struct {
		name          string
		in            ReceiptRequest
		model, effort string
		text          string
		parts         []any
	}{
		{"two images", ReceiptRequest{Model: ReceiptModelPrimary, Captured: &captured, Country: "JP",
			Pages: []ReceiptPage{{"image/jpeg", []byte("page-1")}, {"image/jpeg", []byte("page-2")}}},
			"gemini-flash", "low", "Images: 2. Captured: 2027-01-09T18:24+09:00. Country: JP.", []any{image("page-1"), image("page-2")}},
		{"PDF retry", ReceiptRequest{Model: ReceiptModelPrimary, Effort: "medium", Country: "KR", Feedback: "included: 1200 != 1234, difference 34",
			Pages: []ReceiptPage{{"application/pdf", []byte("%PDF-fixture")}}},
			"gemini-flash", "medium", "Images: 1. Country: KR.\nThe previous transcription failed these checks. Read the printed numbers again.\nincluded: 1200 != 1234, difference 34",
			[]any{map[string]any{"type": "file", "file": map[string]any{"file_data": dataURL("application/pdf", "%PDF-fixture"), "format": "application/pdf"}}}},
		{"fallback", ReceiptRequest{Model: ReceiptModelFallback, Effort: "low", Pages: []ReceiptPage{{"image/jpeg", []byte("page-1")}}},
			"openai-lite", "low", "Images: 1.", []any{image("page-1")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			var body []byte
			var header http.Header
			a := receiptAdapter(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				header = r.Header.Clone()
				if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" {
					t.Errorf("요청 경로 %s %s", r.Method, r.URL.Path)
				}
				body, _ = io.ReadAll(r.Body)
				_, _ = w.Write(receiptBody(t, "stop", receiptFixture, ""))
			}, nil)
			// 같은 파일을 두 번 보내도 캐시하지 않는다.
			for range 2 {
				if _, err := a.Recognize(t.Context(), tc.in); err != nil {
					t.Fatal(err)
				}
			}
			if calls.Load() != 2 {
				t.Errorf("호출 수 %d", calls.Load())
			}
			if header.Get("Authorization") != "Bearer fixture" || header.Get("x-litellm-enable-message-redaction") != "true" {
				t.Error("요청 헤더")
			}
			var got, schema any
			if err := json.Unmarshal(body, &got); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(a.cfg.Schema, &schema); err != nil {
				t.Fatal(err)
			}
			// 전체를 비교하므로 temperature, 위치 좌표, 사용자 이름 같은 다른 칸이 생기면 실패한다.
			want := map[string]any{
				"model": tc.model, "reasoning_effort": tc.effort,
				"messages": []any{
					map[string]any{"role": "system", "content": a.cfg.Prompt},
					map[string]any{"role": "user", "content": append([]any{map[string]any{"type": "text", "text": tc.text}}, tc.parts...)},
				},
				"response_format": map[string]any{"type": "json_schema",
					"json_schema": map[string]any{"name": "receipt_v1", "strict": true, "schema": schema}},
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("요청 본문이 다름\n%s", body)
			}
			for _, banned := range []string{`"temperature"`, `"user":`, `"metadata"`, `"latitude"`, `"longitude"`} {
				if strings.Contains(string(body), banned) {
					t.Errorf("보내지 않는 값 %s", banned)
				}
			}
		})
	}
}

func TestReceiptUsage(t *testing.T) {
	for _, tc := range []struct{ header, want string }{
		{"0.0012345678901234567", "0.0012345678901234567"},
		{"1.2e-05", "1.2e-05"},
		{"0.10", "0.10"},
		{"", ""}, {"None", ""}, {"-0.1", ""}, {"NaN", ""}, {"1/3", ""}, {"1e999999999", ""},
	} {
		a := receiptAdapter(t, func(w http.ResponseWriter, _ *http.Request) {
			if tc.header != "" {
				w.Header().Set("x-litellm-response-cost", tc.header)
			}
			time.Sleep(5 * time.Millisecond)
			_, _ = w.Write(receiptBody(t, "stop", receiptFixture, ""))
		}, nil)
		out, err := a.Recognize(t.Context(), imageRequest())
		if err != nil {
			t.Fatal(err)
		}
		if string(out.Raw) != receiptFixture {
			t.Errorf("원문 %s", out.Raw)
		}
		u := out.Usage
		if u.Model != "gemini-flash" || u.PromptTokens != 2100 || u.CompletionTokens != 640 || u.CostUSD != tc.want || u.ElapsedMS < 5 {
			t.Errorf("비용 헤더 %q: %+v", tc.header, u)
		}
	}
}

func TestReceiptResponseErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		body []byte
		want error
	}{
		{"length", receiptBody(t, "length", `{"doc_type":"rec`, ""), ErrReceiptTruncated},
		{"refusal", receiptBody(t, "stop", "", "refused"), ErrReceiptRefused},
		{"content filter", receiptBody(t, "content_filter", "", ""), ErrReceiptRefused},
		{"unknown finish", receiptBody(t, "tool_calls", receiptFixture, ""), ErrReceiptFormat},
		{"broken content", receiptBody(t, "stop", `{"doc_type":`, ""), ErrReceiptFormat},
		{"trailing text", receiptBody(t, "stop", receiptFixture+" done", ""), ErrReceiptFormat},
		{"array", receiptBody(t, "stop", `[]`, ""), ErrReceiptFormat},
		{"no receipts", receiptBody(t, "stop", `{"doc_type":"receipt"}`, ""), ErrReceiptFormat},
		{"null receipt", receiptBody(t, "stop", `{"doc_type":"receipt","receipts":[null]}`, ""), ErrReceiptFormat},
		{"no choices", []byte(`{"choices":[],"usage":{"prompt_tokens":2100,"completion_tokens":640}}`), ErrReceiptFormat},
		{"broken envelope", []byte(`<html>`), ErrReceiptFormat},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := receiptAdapter(t, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("x-litellm-response-cost", "0.002")
				_, _ = w.Write(tc.body)
			}, nil)
			out, err := a.Recognize(t.Context(), imageRequest())
			if !errors.Is(err, tc.want) || out.Raw != nil {
				t.Fatalf("결과 %s, 오류 %v", out.Raw, err)
			}
			if ShouldFallback(err, false) {
				t.Error("예비 모델 대상이 아님")
			}
			if out.Usage.CostUSD != "0.002" || (tc.name != "broken envelope" && out.Usage.PromptTokens != 2100) {
				t.Errorf("오류 응답의 사용량 %+v", out.Usage)
			}
		})
	}
	a := receiptAdapter(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(receiptBody(t, "stop", `{"doc_type":"booking","receipts":[]}`, ""))
	}, nil)
	if _, err := a.Recognize(t.Context(), imageRequest()); err != nil {
		t.Errorf("영수증이 없는 예약 확인서: %v", err)
	}
}

func TestReceiptFallback(t *testing.T) {
	for _, tc := range []struct {
		status   int
		fallback bool
	}{{500, true}, {502, true}, {503, true}, {504, true}, {400, false}, {401, false}, {403, false}, {429, false}} {
		a := receiptAdapter(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(tc.status) }, nil)
		_, err := a.Recognize(t.Context(), imageRequest())
		if err == nil || shared.Status(err) != tc.status || ShouldFallback(err, false) != tc.fallback || ShouldFallback(err, true) {
			t.Errorf("상태 %d: %v", tc.status, err)
		}
	}
	slow := func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}
	a := receiptAdapter(t, slow, func(cfg *ReceiptConfig) { cfg.Timeout = 30 * time.Millisecond })
	if _, err := a.Recognize(t.Context(), imageRequest()); !errors.Is(err, context.DeadlineExceeded) || !ShouldFallback(err, false) || ShouldFallback(err, true) {
		t.Errorf("시간 초과: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := a.Recognize(ctx, imageRequest()); err == nil || ShouldFallback(err, false) {
		t.Errorf("호출자가 취소: %v", err)
	}
	if ShouldFallback(nil, false) {
		t.Error("오류 없음")
	}
}

func TestReceiptValidation(t *testing.T) {
	var calls atomic.Int32
	count := func(http.ResponseWriter, *http.Request) { calls.Add(1) }
	a := receiptAdapter(t, count, func(cfg *ReceiptConfig) { cfg.MaxBytes = 10; cfg.FallbackModel = "" })
	b := receiptAdapter(t, count, nil)
	page := ReceiptPage{MIMEType: "image/jpeg", Data: []byte("123456")}
	pdf := ReceiptPage{MIMEType: "application/PDF; name=a.pdf", Data: []byte("%PDF")}
	for _, tc := range []struct {
		name    string
		adapter *ReceiptAdapter
		in      ReceiptRequest
		want    error
	}{
		{"model", a, ReceiptRequest{Pages: []ReceiptPage{page}}, domain.ErrValidation},
		{"no fallback model", a, ReceiptRequest{Model: ReceiptModelFallback, Pages: []ReceiptPage{page}}, ErrNotConfigured},
		{"PDF to fallback", b, ReceiptRequest{Model: ReceiptModelFallback, Pages: []ReceiptPage{page, pdf}}, domain.ErrValidation},
		{"no pages", a, ReceiptRequest{Model: ReceiptModelPrimary}, domain.ErrValidation},
		{"too many pages", b, ReceiptRequest{Model: ReceiptModelPrimary, Pages: make([]ReceiptPage, 11)}, domain.ErrValidation},
		{"total size", a, ReceiptRequest{Model: ReceiptModelPrimary, Pages: []ReceiptPage{page, page}}, domain.ErrValidation},
		{"empty page", a, ReceiptRequest{Model: ReceiptModelPrimary, Pages: []ReceiptPage{{MIMEType: "image/jpeg"}}}, domain.ErrValidation},
		{"type", a, ReceiptRequest{Model: ReceiptModelPrimary, Pages: []ReceiptPage{{"text/html", []byte("x")}}}, domain.ErrValidation},
		{"effort", a, ReceiptRequest{Model: ReceiptModelPrimary, Effort: "high", Pages: []ReceiptPage{page}}, domain.ErrValidation},
		{"country", a, ReceiptRequest{Model: ReceiptModelPrimary, Country: "35.0,139.0", Pages: []ReceiptPage{page}}, domain.ErrValidation},
	} {
		if _, err := tc.adapter.Recognize(t.Context(), tc.in); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
	if calls.Load() != 0 {
		t.Errorf("검증에 실패한 요청을 %d번 보냄", calls.Load())
	}
	if !ReceiptHasPDF([]ReceiptPage{page, pdf}) || ReceiptHasPDF([]ReceiptPage{page}) {
		t.Error("PDF 판별")
	}
	valid := ReceiptConfig{HTTP: shared.HTTP{BaseURL: "https://example.test"}, APIKey: "fixture", Prompt: "p", Schema: json.RawMessage(`{}`)}
	for name, change := range map[string]func(*ReceiptConfig){
		"key": func(c *ReceiptConfig) { c.APIKey = "" }, "URL": func(c *ReceiptConfig) { c.HTTP.BaseURL = "" },
		"prompt": func(c *ReceiptConfig) { c.Prompt = " " }, "schema": func(c *ReceiptConfig) { c.Schema = nil },
		"schema JSON": func(c *ReceiptConfig) { c.Schema = json.RawMessage(`{`) }, "schema null": func(c *ReceiptConfig) { c.Schema = json.RawMessage(`null`) },
		"bytes": func(c *ReceiptConfig) { c.MaxBytes = -1 }, "timeout": func(c *ReceiptConfig) { c.Timeout = -1 },
	} {
		cfg := valid
		change(&cfg)
		if _, err := NewReceiptAdapter(cfg); err == nil {
			t.Errorf("잘못된 설정을 받음: %s", name)
		}
	}
	c, err := NewReceiptAdapter(valid)
	if err != nil || c.cfg.PrimaryModel != "gemini-flash" || c.cfg.MaxBytes != 20<<20 || c.cfg.HTTP.Timeout != 90*time.Second {
		t.Errorf("기본값: %v", err)
	}
}

func TestLiteLLMRedactionHeader(t *testing.T) {
	var header string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header = r.Header.Get("x-litellm-enable-message-redaction")
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()
	cfg := LiteLLMConfig{HTTP: shared.HTTP{BaseURL: server.URL}, APIKey: "fixture"}
	voucher, err := NewLiteLLMVoucherAdapter(cfg, shared.Cache{})
	if err != nil {
		t.Fatal(err)
	}
	vision, err := NewLiteLLMVisionAdapter(cfg, shared.Cache{})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = voucher.ParseTravelVoucher(t.Context(), ports.Document{MIMEType: "image/png", Body: strings.NewReader("fixture")})
	if header != "true" {
		t.Errorf("예약표 요청 헤더 %q", header)
	}
	_, _ = vision.AnalyzePhoto(t.Context(), ports.Document{MIMEType: "image/png", Body: strings.NewReader("fixture")})
	if header != "" {
		t.Errorf("사진 설명 요청이 바뀜 %q", header)
	}
}
