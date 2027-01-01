package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/receipt"
)

const (
	testKey   = "sk-test-not-a-real-key"
	promptDir = "../../internal/application/receipts/prompt"
)

// gpsJPEG은 위치가 든 EXIF를 붙인 JPEG이다. 회색의 밝기로 표본을 구별한다.
func gpsJPEG(t *testing.T, width, height int, shade uint8) []byte {
	t.Helper()
	picture := image.NewGray(image.Rect(0, 0, width, height))
	for i := range picture.Pix {
		picture.Pix[i] = shade
	}
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, picture, nil); err != nil {
		t.Fatal(err)
	}
	entry := func(tag, kind uint16, count, value uint32) []byte {
		out := binary.BigEndian.AppendUint16(nil, tag)
		out = binary.BigEndian.AppendUint16(out, kind)
		out = binary.BigEndian.AppendUint32(out, count)
		return binary.BigEndian.AppendUint32(out, value)
	}
	tiff := []byte("MM\x00\x2a\x00\x00\x00\x08")
	tiff = append(tiff, 0, 1)
	tiff = append(tiff, entry(0x8825, 4, 1, 26)...) // GPS IFD의 위치
	tiff = append(tiff, 0, 0, 0, 0)
	tiff = append(tiff, 0, 1)
	tiff = append(tiff, entry(0x0001, 2, 2, uint32('N')<<24)...)
	tiff = append(tiff, 0, 0, 0, 0)
	tiff = append(tiff, "GPSMARK-35.0"...)
	segment := append([]byte("Exif\x00\x00"), tiff...)
	out := []byte{0xff, 0xd8, 0xff, 0xe1}
	out = binary.BigEndian.AppendUint16(out, uint16(len(segment)+2))
	out = append(out, segment...)
	return append(out, encoded.Bytes()[2:]...)
}

func hasAPP1(data []byte) bool {
	for rest := data[2:]; len(rest) >= 4 && rest[0] == 0xff && rest[1] != 0xda; {
		if rest[1] == 0xe1 {
			return true
		}
		rest = rest[2+int(binary.BigEndian.Uint16(rest[2:])):]
	}
	return false
}

func parsedJSON(t *testing.T, changes map[string]any) string {
	t.Helper()
	values := map[string]any{"pages": []int{1}, "lang": "ja", "kind": "sale", "merchant": "テスト商店", "branch": nil, "merchant_ko": nil, "tel": nil,
		"address": nil, "reg_no": nil, "issued_date": "2026-01-06", "issued_time": "12:00", "currency": "JPY", "items": []any{}, "discounts": []any{},
		"subtotal": nil, "taxes": []any{}, "tax_total": nil, "total": 300, "tax_mode": "included", "payments": []any{}, "points_used": nil,
		"points_earned": nil, "receipt_no": nil, "approval_no": nil, "people": nil, "handwritten": false, "cut_off": false, "unsure": []string{},
		"category": "food.grocery"}
	for name, value := range changes {
		values[name] = value
	}
	data, err := json.Marshal(map[string]any{"doc_type": "receipt", "receipts": []any{values}})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func readItem(raw string, amount int) map[string]any {
	return map[string]any{"raw": raw, "ko": nil, "qty": nil, "unit_price": nil, "amount": amount, "discount": nil, "rate": nil, "category": "same"}
}

type sentRequest struct {
	body   map[string]any
	header http.Header
	image  []byte
	shade  uint8
}

// fakeLiteLLM은 사진의 밝기마다 정한 답을 차례로 준다. 답이 하나 남으면 그 답을 되풀이한다.
type fakeLiteLLM struct {
	*httptest.Server
	mu      sync.Mutex
	answers map[uint8][]string
	sent    []sentRequest
	status  int
}

func newFake(t *testing.T, answers map[uint8][]string) *fakeLiteLLM {
	t.Helper()
	fake := &fakeLiteLLM{answers: answers}
	fake.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		if fake.status != 0 {
			fake.sent = append(fake.sent, sentRequest{})
			w.WriteHeader(fake.status)
			return
		}
		request := sentRequest{header: r.Header.Clone()}
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &request.body); err != nil {
			t.Error(err)
			return
		}
		messages := request.body["messages"].([]any)
		parts := messages[1].(map[string]any)["content"].([]any)
		url := parts[1].(map[string]any)["image_url"].(map[string]any)["url"].(string)
		data, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(url, "data:image/jpeg;base64,"))
		if err != nil {
			t.Error(err)
			return
		}
		picture, err := jpeg.Decode(bytes.NewReader(data))
		if err != nil {
			t.Error(err)
			return
		}
		request.image = data
		request.shade = (color.GrayModel.Convert(picture.At(5, 5)).(color.Gray).Y + 5) / 10 * 10
		fake.sent = append(fake.sent, request)
		queue := fake.answers[request.shade]
		if len(queue) == 0 {
			t.Errorf("정하지 않은 사진 %d", request.shade)
			return
		}
		if len(queue) > 1 {
			fake.answers[request.shade] = queue[1:]
		}
		w.Header().Set("x-litellm-response-cost", "0.0012")
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]any{"content": queue[0]}}},
			"usage": map[string]int{"prompt_tokens": 10, "completion_tokens": 5}})
	}))
	t.Cleanup(fake.Close)
	return fake
}

func writeFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

const testManifest = `{"samples":[
{"id":"jawildtext-001","dataset":"jawildtext","country":"JP","images":["jawildtext/001.jpg"],"truth":{"merchant":"テスト商店 本店","reg_no":"T8-0300-0106-5552","issued_date":"2026-01-06","currency":"JPY","total":300,"items":[{"raw":"おにぎり 鮭","amount":100},{"raw":"緑茶 500ml","amount":200},{"raw":"値引","amount":-20},{"raw":"レジ袋","amount":null}]}},
{"id":"jawildtext-069","dataset":"jawildtext","country":"JP","images":["jawildtext/069.jpg"],"truth":{"merchant":"テスト商店","reg_no":null,"issued_date":"2016-01-06","currency":"JPY","total":300,"items":[{"raw":"パン","amount":300}]}},
{"id":"korie-001","dataset":"korie","country":"KR","images":["korie/001.jpg"],"truth":{"merchant":"시험마트","reg_no":null,"issued_date":"2026-01-06","currency":"KRW","total":5000,"items":[{"raw":"[123] 우유 1, 5,000","amount":5000}]}}
]}`

// testFolder는 표본 세 장과 그에 대한 가짜 답이다. korie-001은 첫 답의 계산이 틀려 한 번 더 인식한다.
func testFolder(t *testing.T) (string, map[uint8][]string) {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "manifest.json"), []byte(testManifest))
	writeFile(t, filepath.Join(dir, "jawildtext/001.jpg"), gpsJPEG(t, 2500, 100, 50))
	writeFile(t, filepath.Join(dir, "jawildtext/069.jpg"), gpsJPEG(t, 60, 80, 100))
	writeFile(t, filepath.Join(dir, "korie/001.jpg"), gpsJPEG(t, 60, 80, 150))
	korean := map[string]any{"lang": "ko", "merchant": "다른가게", "currency": "KRW", "total": 5000, "items": []any{readItem("우유", 4000)}}
	wrong := parsedJSON(t, korean)
	korean["items"] = []any{readItem("우유", 5000)}
	return dir, map[uint8][]string{
		50: {parsedJSON(t, map[string]any{"branch": "本店", "reg_no": "Ｔ8030001065552",
			"items": []any{readItem("おにぎり 鮭", 100), readItem("緑茶 500ml", 200), readItem("レジ袋", 0)}})},
		100: {parsedJSON(t, map[string]any{"items": []any{readItem("パン", 300)}, "reg_no": "T1234567890123"})},
		150: {wrong, parsedJSON(t, korean)},
	}
}

func env(url string) func(string) string {
	return func(name string) string {
		return map[string]string{"JOURNEY_LITELLM_BASE_URL": url, "JOURNEY_LITELLM_API_KEY": testKey}[name]
	}
}

func TestRun(t *testing.T) {
	dir, answers := testFolder(t)
	fake := newFake(t, answers)
	out := filepath.Join(t.TempDir(), "report.json")
	var stdout, stderr bytes.Buffer
	if err := run(t.Context(), []string{"-dir", dir, "-prompt-dir", promptDir, "-out", out}, env(fake.URL), nil, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}

	t.Run("requests", func(t *testing.T) {
		if len(fake.sent) != 4 {
			t.Fatalf("호출 %d회, 기대 4회", len(fake.sent))
		}
		for i, request := range fake.sent {
			if hasAPP1(request.image) || bytes.Contains(request.image, []byte("Exif")) || bytes.Contains(request.image, []byte("GPSMARK")) {
				t.Errorf("%d번째 요청의 사진에 EXIF가 남아 있습니다", i+1)
			}
			config, err := jpeg.DecodeConfig(bytes.NewReader(request.image))
			if err != nil || max(config.Width, config.Height) > 2400 {
				t.Errorf("%d번째 사진 %dx%d, %v", i+1, config.Width, config.Height, err)
			}
			effort := "low"
			if i == 3 {
				effort = "medium"
			}
			if request.body["reasoning_effort"] != effort || request.body["model"] != "gemini-flash" {
				t.Errorf("%d번째 요청: %v, %v", i+1, request.body["reasoning_effort"], request.body["model"])
			}
			if _, ok := request.body["temperature"]; ok {
				t.Error("temperature를 보냈습니다")
			}
			if request.header.Get("x-litellm-enable-message-redaction") != "true" {
				t.Error("redaction 헤더가 없습니다")
			}
			user, _ := json.Marshal(request.body["messages"].([]any)[1].(map[string]any)["content"].([]any)[0])
			if bytes.Contains(user, []byte("2026")) || bytes.Contains(user, []byte(evalOwner)) {
				t.Errorf("정답 날짜나 사용자를 보냈습니다: %s", user)
			}
		}
		if !hasAPP1(gpsJPEG(t, 8, 8, 0)) {
			t.Error("시험용 원본에 EXIF가 없습니다")
		}
	})

	t.Run("table", func(t *testing.T) {
		for _, want := range []string{
			"표본 3/3장, 인식 실패 0장, 모델 호출 4회, 비용을 모르는 호출 0회",
			"| 표본 |  | 2 | 1 | 0 | 3 |  |",
			"| 합계, 날짜 | 98% 이상 | 100.0% (2/2) | 100.0% (1/1) | - | 100.0% (3/3) | 충족 |",
			"| - 날짜 |  | 100.0% (1/1) | 100.0% (1/1) | - | 100.0% (2/2) |  |",
			"| 가게 이름 | 90% 이상 | 100.0% (2/2) | 0.0% (0/1) | - | 100.0% (2/2) | 충족 |",
			"| 등록번호 | 97% 이상 | 100.0% (1/1) | - | - | 100.0% (1/1) | 충족 |",
			"| 품목 F1 | 0.90 이상 | 1.000 | 0.000 | - | 0.750 | 미달 |",
			"| - 금액만 비교 |  | 1.000 | 1.000 | - | 1.000 |  |",
			"| 자동 확정 오류 | 0.5% 이하 |",
			"| 비용 (USD) |  | 0.002400 | 0.002400 | - | 0.004800 |  |",
			"| 목표보다 낮음 |",
			"| 품목 이름 | 1 | korie-001 |",
			"jawildtext-069: 날짜와 자동 확정 채점에서 제외. 데이터셋 레이블 오류",
			"할인 줄 2개 제외",
		} {
			if !strings.Contains(stdout.String(), want) {
				t.Errorf("표에 없습니다: %s", want)
			}
		}
		if t.Failed() {
			t.Log(stdout.String())
		}
	})

	t.Run("json", func(t *testing.T) {
		data, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		var saved report
		if err := json.Unmarshal(data, &saved); err != nil {
			t.Fatal(err)
		}
		if len(saved.Samples) != 3 || saved.Samples[1].Date != nil || saved.Samples[1].RegNo != nil || saved.Samples[1].AutoConfirmed != nil {
			t.Errorf("저장한 표본: %+v", saved.Samples)
		}
		if passed := saved.Passed["item_f1"]; passed == nil || *passed {
			t.Error("품목 F1 판정이 다릅니다")
		}
		for _, text := range []string{string(data), stdout.String(), stderr.String()} {
			if strings.Contains(text, testKey) {
				t.Fatal("키가 출력되었습니다")
			}
		}
	})
}

func TestRunStopsOnRejectedKey(t *testing.T) {
	dir, answers := testFolder(t)
	fake := newFake(t, answers)
	fake.status = http.StatusUnauthorized
	var stdout bytes.Buffer
	err := run(t.Context(), []string{"-dir", dir, "-prompt-dir", promptDir, "-api-key-stdin"}, env(fake.URL), strings.NewReader(testKey+"\n"), &stdout, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "401") || len(fake.sent) != 1 {
		t.Fatalf("%v, 호출 %d회", err, len(fake.sent))
	}
	if !strings.Contains(stdout.String(), "| 평가 미완료 |") || strings.Contains(err.Error(), testKey) {
		t.Error(stdout.String(), err)
	}
}

func TestEvaluatorStopsAfterBrokenCalls(t *testing.T) {
	dir, answers := testFolder(t)
	fake := newFake(t, answers)
	fake.status = http.StatusTooManyRequests
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	samples, err := loadSamples(root, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	adapter, err := newAdapter(options{promptDir: promptDir, model: "gemini-flash"}, env(fake.URL), nil)
	if err != nil {
		t.Fatal(err)
	}
	eval := evaluator{root: root, recognizer: recognizer{adapter}}
	scores, err := eval.all(t.Context(), samples, io.Discard)
	if err == nil || len(scores) != 0 || len(fake.sent) != 9 {
		t.Errorf("점수 %d, 호출 %d회, %v", len(scores), len(fake.sent), err)
	}

	stopped, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := eval.all(stopped, samples, io.Discard); err == nil {
		t.Error("중단한 평가가 정상으로 끝났습니다")
	}
}

func TestOptions(t *testing.T) {
	for _, args := range [][]string{{"-limit", "-1"}, {"-dataset", "other"}, {"extra"}, {"-dir", "/a/b", "-out", "/a/b/c/report.json"}} {
		if _, err := parseOptions(args, func(string) string { return "" }, io.Discard); err == nil {
			t.Errorf("%v를 받았습니다", args)
		}
	}
	opts, err := parseOptions(nil, func(string) string { return "/w" }, io.Discard)
	if err != nil || opts.dir != "/w/receipt-eval" || opts.model != "gemini-flash" {
		t.Errorf("%+v, %v", opts, err)
	}
	if _, err := newAdapter(options{promptDir: promptDir, keyStdin: true}, env("http://127.0.0.1:1"), strings.NewReader("vault:secret/x")); err == nil {
		t.Error("Vault 참조를 키로 받았습니다")
	}
}

func TestLoadSamples(t *testing.T) {
	dir, _ := testFolder(t)
	photo := gpsJPEG(t, 8, 8, 0)
	writeFile(t, filepath.Join(dir, "custom/a.JPG"), photo)
	writeFile(t, filepath.Join(dir, "custom/a.json"), []byte(`{"merchant":"가게","currency":"USD","total":12.5,"issued_date":"2026-12-01","items":[{"raw":"x","amount":12.50}]}`))
	writeFile(t, filepath.Join(dir, "custom/b.jpg"), photo)
	writeFile(t, filepath.Join(dir, "custom/b-2.jpg"), photo)
	writeFile(t, filepath.Join(dir, "custom/b.json"), []byte(`{"country":"JP","images":["b.jpg","b-2.jpg"],"truth":{"currency":"JPY","total":100}}`))
	load := func(dataset string, limit int) ([]sample, error) {
		root, err := os.OpenRoot(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = root.Close() }()
		return loadSamples(root, dataset, limit)
	}
	samples, err := load(datasetCustom, 0)
	if err != nil || len(samples) != 2 {
		t.Fatalf("%+v, %v", samples, err)
	}
	if samples[1].ID != "custom-b" && samples[0].ID != "custom-b" {
		t.Errorf("ID %s, %s", samples[0].ID, samples[1].ID)
	}
	for _, item := range samples {
		if item.ID == "custom-a" && (item.total != 1250 || *item.Truth.Items[0].minor != 1250) || item.ID == "custom-b" && len(item.Images) != 2 {
			t.Errorf("%+v", item)
		}
	}
	if all, err := load("", 4); err != nil || len(all) != 4 {
		t.Errorf("%d장, %v", len(all), err)
	}
	writeFile(t, filepath.Join(dir, "custom/c.jpg"), photo)
	if _, err := load("", 0); err == nil {
		t.Error("정답이 없는 사진을 지나쳤습니다")
	}
}

func lines(values ...any) []line {
	var out []line
	for i := 0; i < len(values); i += 2 {
		item := line{raw: values[i].(string)}
		if amount, ok := values[i+1].(int); ok {
			minor := int64(amount)
			item.minor = &minor
		}
		out = append(out, item)
	}
	return out
}

func TestPairFindsMostMatches(t *testing.T) {
	// 앞에서부터 차례로 이으면 하나만 이어지는 조합
	accepts := map[string]string{"a": "xy", "b": "x"}
	matched, left, right := pair(lines("a", 1, "b", 1, "c", 1), lines("x", 1, "y", 1, "z", 1), func(a, b line) bool { return strings.Contains(accepts[a.raw], b.raw) })
	if matched != 2 || len(left) != 1 || left[0].raw != "c" || len(right) != 1 || right[0].raw != "z" {
		t.Errorf("%d, %v, %v", matched, left, right)
	}
}

func TestScore(t *testing.T) {
	var manifest struct{ Samples []sample }
	if err := json.Unmarshal([]byte(testManifest), &manifest); err != nil {
		t.Fatal(err)
	}
	item := manifest.Samples[0]
	if err := item.prepare(); err != nil {
		t.Fatal(err)
	}
	decode := func(changes map[string]any) outcome {
		document, err := receipt.DecodeDocument([]byte(parsedJSON(t, changes)))
		if err != nil {
			t.Fatal(err)
		}
		return outcome{document: document}
	}

	wrong := newScore(item, decode(map[string]any{"issued_date": "2025-01-06", "total": 310, "currency": "KRW", "merchant": "他店",
		"reg_no": nil, "items": []any{readItem("おにぎり 鮭", 110), readItem("全然違う", 200), readItem("別の品", 7)}}))
	want := []string{wrongTotal, wrongCurrency, wrongYear, wrongMerchant, wrongRegNo, wrongItemAmount, wrongItemName, wrongItemExtra, wrongChecks}
	if !slices.Equal(wrong.Errors, want) || wrong.correct() || wrong.Items != (matches{0, 3, 2}) || wrong.ItemAmounts != (matches{1, 2, 1}) {
		t.Errorf("%+v", wrong)
	}

	auto := newScore(item, decode(map[string]any{"total": 280, "items": []any{readItem("品", 280)}}))
	if auto.AutoConfirmed == nil || !*auto.AutoConfirmed {
		t.Errorf("자동 확정 조건을 통과하지 못했습니다: %+v", auto)
	}
	if g := newGroup([]score{auto}, func(score) bool { return false }); g.AutoErrors != (fraction{1, 1}) || *newReport("m", 1, []score{auto}).Passed["auto_error"] {
		t.Errorf("자동 확정 오류 %+v", g.AutoErrors)
	}

	failed := newScore(item, outcome{failure: failUnavailable})
	if !slices.Equal(failed.Errors, []string{failUnavailable}) || failed.Items.Missing != 2 || *failed.RegNo || *failed.Date || *failed.AutoConfirmed {
		t.Errorf("%+v", failed)
	}

	item.Dataset = datasetCustom
	if private := newScore(item, decode(nil)); len(private.Errors) == 0 || private.Details != nil {
		t.Errorf("직접 찍은 영수증의 내용이 결과에 남았습니다: %+v", private)
	}
}

func TestStatistics(t *testing.T) {
	values := make([]int64, 150)
	for i := range values {
		values[i] = int64(i + 1)
	}
	if percentile(values, 50) != 75 || percentile(values, 95) != 143 || percentile(values[:1], 95) != 1 || percentile(nil, 95) != 0 {
		t.Error(percentile(values, 50), percentile(values, 95))
	}
	m := matches{Matched: 9, Extra: 1, Missing: 1}
	if m.f1().rate().Cmp(big.NewRat(9, 10)) != 0 || m.String() != "0.900" || (fraction{98, 100}).String() != "98.0% (98/100)" {
		t.Error(m, fmt.Sprint(m.f1()))
	}
	tenths := newGroup([]score{{CostUSD: "0.1"}, {CostUSD: "0.2"}, {CostUSD: ""}}, func(score) bool { return false })
	if tenths.CostUSD != "0.300000" {
		t.Error(tenths.CostUSD)
	}
}
