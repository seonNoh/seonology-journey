package ledger

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"golang.org/x/text/encoding/japanese"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

func TestImportAmount(t *testing.T) {
	for _, sample := range []struct {
		value, currency string
		want            int64
		found           bool
	}{
		{"1,234", "JPY", 1234, true}, {"¥1,234円", "JPY", 1234, true}, {"－５００", "JPY", -500, true}, {"▲500", "JPY", -500, true},
		{"(1,000)", "JPY", -1000, true}, {"+20", "JPY", 20, true}, {`\300`, "JPY", 300, true}, {"10.5", "USD", 1050, true},
		{"100.00", "JPY", 100, true}, {"12,000원", "KRW", 12000, true}, {"0", "JPY", 0, true}, {"", "JPY", 0, false}, {" - ", "JPY", 0, false},
	} {
		if got, found, err := importAmount(sample.value, sample.currency); err != nil || got != sample.want || found != sample.found {
			t.Errorf("%q: %d %v %v", sample.value, got, found, err)
		}
	}
	for _, value := range []string{"1回払い", "10.5", "1e5", "--5", "(5", "9999999999999999", "0x10", "999999999999999999999"} {
		if _, _, err := importAmount(value, "JPY"); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%q: %v", value, err)
		}
	}
}

func TestParseImportSpec(t *testing.T) {
	for name, raw := range map[string]string{
		"객체가 아님":         `[]`,
		"날짜가 없음":         `{"header":true,"columns":{"out":"a"}}`,
		"금액이 없음":         `{"header":true,"columns":{"date":"a"}}`,
		"모르는 역할":         `{"header":true,"columns":{"date":"a","out":"b","card":"c"}}`,
		"머리글 없는 이름":      `{"header":false,"columns":{"date":"a","out":1}}`,
		"음수 번호":          `{"header":false,"columns":{"date":-1,"out":1}}`,
		"소수 번호":          `{"header":false,"columns":{"date":0.5,"out":1}}`,
		"빈 이름":           `{"header":true,"columns":{"date":" ","out":"b"}}`,
		"금액의 방향이 두 가지":   `{"header":true,"columns":{"date":"a","out":"b","signed":"c"}}`,
		"모르는 인코딩":        `{"header":true,"encodings":["utf-16"],"columns":{"date":"a","out":"b"}}`,
		"일이 없는 날짜":       `{"header":true,"date_formats":["2006/01"],"columns":{"date":"a","out":"b"}}`,
		"날짜가 아닌 형식":      `{"header":true,"date_formats":["yyyy/MM/dd"],"columns":{"date":"a","out":"b"}}`,
		"지정하지 않은 중복 열":   `{"header":true,"columns":{"date":"a","out":"b"},"dedup":["balance"]}`,
		"너무 큰 형식":        `{"header":true,"columns":{"date":"a","out":"` + strings.Repeat("x", maxImportSpec) + `"}}`,
		"columns가 null":  `{"header":true,"columns":null}`,
		"columns 값 null": `{"header":true,"columns":{"date":null,"out":"b"}}`,
	} {
		if _, err := parseImportSpec(json.RawMessage(raw)); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
	raw := `{"encodings":["cp932"],"header":false,"date_formats":["2006/01/02"],"columns":{"date":0,"out":2}}`
	spec, err := parseImportSpec(json.RawMessage(raw))
	if err != nil {
		t.Fatal(err)
	}
	if body, err := json.Marshal(spec); err != nil || string(body) != raw {
		t.Errorf("다시 쓴 형식 %s, %v", body, err)
	}
}

// importCodes는 머리글이 있는 가상 파일의 줄마다 나온 상태와 코드이다.
func importCodes(t *testing.T, spec, file string) []string {
	t.Helper()
	w := newImportWorld(t)
	preview := w.previewData(t, ImportFile{AccountID: w.yen, Spec: json.RawMessage(spec), Data: []byte(file)})
	var result []string
	for _, row := range preview.Rows {
		code := string(row.Status)
		if row.Message != nil {
			code += ":" + *row.Message
		}
		result = append(result, code)
	}
	return result
}

func TestImportRowCodes(t *testing.T) {
	const columns = `"columns":{"date":"日付","merchant":"店","out":"出金","in":"入金","currency":"通貨","external_id":"番号"}`
	got := importCodes(t, `{"header":true,`+columns+`}`, "作成日 2027年1月31日\n\n日付,店,出金,入金,通貨,番号\n"+
		"2027/1/3,架空,100,,,1\n"+ // 정상
		"2027/1/3,架空,100,,,1\n"+ // 앞줄과 같은 줄
		"2027/1/3,架空,200,,,1\n"+ // 번호는 같고 금액이 다른 줄
		"2027/1/3,架空,100,50,,2\n"+
		"2027/1/3,架空,,,,3\n"+
		"2027/1/3,架空,0,0,,4\n"+
		"2027/1/3,架空,百,,,5\n"+
		"2027/1/3,架空,100,,XYZ,6\n"+
		"3日,架空,100,,,7\n"+
		",合計,500,,,\n"+
		"2027/1/3,架空,カンマ,100,,,8\n"+
		"2027/1/3,架空\"店,100,,,9\n"+
		"2027/1/4,架空,100,,,\n"+ // 번호가 없는 같은 줄 두 개
		"2027/1/4,架空,100,,,\n")
	want := []string{"new", "duplicate:repeated_row", "error:conflicting_id", "error:both_amounts", "error:no_amount", "skipped:zero_amount",
		"error:bad_amount", "error:bad_currency", "error:bad_date", "skipped:no_date", "error:too_many_columns", "error:malformed_row", "new", "new"}
	if !slices.Equal(got, want) {
		t.Errorf("코드\n%v\n원하는 값\n%v", got, want)
	}
}

func importCP932(t *testing.T, text string) []byte {
	t.Helper()
	data, err := japanese.ShiftJIS.NewEncoder().Bytes([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// 머리글이 없는 형식은 모르는 파일에 쉽게 들어맞으므로, 머리글로 보이는 줄이 있으면 고르지 않는다.
func TestImportDetectionIsStrict(t *testing.T) {
	w := newImportWorld(t)
	for name, text := range map[string]string{
		"모르는 머리글":  "ご利用日,ご利用先,ご利用額\n2027/01/03,架空,100\n",
		"금액이 아닌 열": "架空様\n2027/01/03,架空,本人,100\n",
		"날짜가 없음":   "架空,架空,100\n",
	} {
		data := importCP932(t, text)
		if got := w.previewData(t, ImportFile{AccountID: w.yen, Data: data}); got.ProfileID != nil || got.Encoding != encodingCP932 || len(got.Columns) < 3 {
			t.Errorf("%s: %+v", name, got)
		}
	}
	// UTF-8로 다시 저장한 파일도 머리글이 맞으면 읽는다.
	text, _ := importDecode(importFixture(t, "mufg.csv"), encodingCP932)
	if got := w.previewData(t, ImportFile{AccountID: w.yen, Data: []byte(text)}); got.ProfileID == nil || got.Encoding != encodingUTF8 || got.New != 3 {
		t.Errorf("UTF-8로 바꾼 파일 %+v", importCounts(got))
	}
}

// 한 줄이 밀려도 원래 줄의 열 수를 기준으로 찾는다.
func TestImportHeaderlessWidth(t *testing.T) {
	got := importCodes(t, `{"header":false,"columns":{"date":0,"merchant":1,"out":2}}`,
		"2027/1/3,架空,100,メモ\n2027/1/4,架空,100,メモ\n2027/1/5,架空,店,100,メモ\n")
	if want := []string{"new", "new", "error:too_many_columns"}; !slices.Equal(got, want) {
		t.Errorf("코드 %v", got)
	}
}
