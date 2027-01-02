package statistics

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/household"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

const fixtureKey = "fixture"

func serve(t *testing.T, answer func(url.Values) (int, string)) (provider.HTTP, *[]url.Values) {
	t.Helper()
	var seen []url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.URL.Query())
		status, body := answer(r.URL.Query())
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(server.Close)
	return provider.HTTP{BaseURL: server.URL, Client: server.Client(), Timeout: time.Second}, &seen
}

// noSecret은 오류와 로그에 키와 주소가 없는지 확인한다.
func noSecret(t *testing.T, source any, err error) {
	t.Helper()
	var log bytes.Buffer
	slog.New(slog.NewJSONHandler(&log, nil)).Error("실패", "error", err, "source", source)
	for _, text := range []string{fmt.Sprintf("%+v %#v", source, source), fmt.Sprintf("%v %+v", err, err), log.String()} {
		if strings.Contains(text, fixtureKey) || strings.Contains(text, "appId") || strings.Contains(text, "apiKey") || strings.Contains(text, "/getStatsData") || strings.Contains(text, "statisticsParameterData") {
			t.Errorf("키나 주소가 남음: %s", text)
		}
	}
}

func estatBody(rows ...string) string {
	return `{"GET_STATS_DATA":{"RESULT":{"STATUS":0,"ERROR_MSG":"正常に終了しました。"},"STATISTICAL_DATA":{"RESULT_INF":{"TOTAL_NUMBER":2},"DATA_INF":{"NOTE":{"@char":"-","$":"-"},"VALUE":[` +
		strings.Join(rows, ",") + `]}}}}`
}

func estatRow(item, class, month, unit, value string) string {
	return fmt.Sprintf(`{"@tab":"01","@cat01":%q,"@cat02":"03","@cat03":%q,"@area":"00000","@time":%q,"@unit":%q,"$":%q}`, item, class, month, unit, value)
}

func TestEStat(t *testing.T) {
	config, seen := serve(t, func(query url.Values) (int, string) {
		if query.Get("statsDataId") == estatBySize {
			return 200, estatBody(estatRow("060", "01", "2026001010", "円", "81234"), estatRow("152", "01", "2026001010", "円", "-"), estatRow("060", "01", "2026000909", "円", "79999"))
		}
		return 200, estatBody(
			estatRow("001", "206", "2026001010", "一万分比", "100"), estatRow("001", "207", "2026001010", "一万分比", "300"), estatRow("001", "570", "2026001010", "一万分比", "2500"),
			estatRow("060", "206", "2026001010", "円", "60000"), estatRow("060", "207", "2026001010", "円", "70001"), estatRow("060", "570", "2026001010", "円", "75000"),
			estatRow("060", "208", "2026001010", "円", "90000"))
	})
	got, err := NewEStat(config, fixtureKey).Averages(t.Context(), "2025-12", "2026-12")
	if err != nil {
		t.Fatal(err)
	}
	want := []household.Average{
		{Source: "estat", TableID: estatBySize, Period: "2026-09", Household: "two_person", Code: "060", AverageMinor: 79999, Currency: "JPY"},
		{Source: "estat", TableID: estatBySize, Period: "2026-10", Household: "two_person", Code: "060", AverageMinor: 81234, Currency: "JPY"},
		// (60,000×100 + 70,001×300) ÷ 400 = 67,500.75. 가구 수의 비율이 없는 40대는 뺀다.
		{Source: "estat", TableID: estatByAge, Period: "2026-10", Household: "two_or_more_30", Code: "060", AverageMinor: 67501, Currency: "JPY"},
		{Source: "estat", TableID: estatByAge, Period: "2026-10", Household: "two_or_more_70", Code: "060", AverageMinor: 75000, Currency: "JPY"},
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("averages = %+v", got)
	}
	query := (*seen)[0]
	if query.Get("appId") != fixtureKey || query.Get("cdTimeFrom") != "2025001212" || query.Get("cdTimeTo") != "2026001212" || query.Get("cdCat02") != "03" || query.Get("cdCat03") != "01" || query.Get("cdArea") != "00000" {
		t.Error("요청의 조건이 다름")
	}
	if (*seen)[1].Get("cdCat03") != "425,205,206,207,208,209,210,211,212,213,570" || !strings.HasPrefix((*seen)[1].Get("cdCat01"), "001,060,") {
		t.Error("연령대 요청의 조건이 다름")
	}
}

func TestEStatStatus(t *testing.T) {
	for name, sample := range map[string]struct {
		status int
		body   string
		want   error
	}{
		"해당 자료 없음": {200, `{"GET_STATS_DATA":{"RESULT":{"STATUS":1,"ERROR_MSG":"正常に終了しましたが、該当データはありませんでした。"}}}`, nil},
		// 잘못된 키로 2027-01-02에 받은 실제 응답의 형식이다.
		"인증 실패":    {200, `{"GET_STATS_DATA":{"RESULT":{"STATUS":100,"ERROR_MSG":"認証に失敗しました。"},"PARAMETER":{"STATS_DATA_ID":"0002070008","LIMIT":1}}}`, domain.ErrProviderUnavailable},
		"시스템 오류":   {200, `{"GET_STATS_DATA":{"RESULT":{"STATUS":200}}}`, domain.ErrProviderUnavailable},
		"결과 코드 없음": {200, `{"GET_STATS_DATA":{"RESULT":{}}}`, domain.ErrProviderUnavailable},
		"다른 형식":    {200, `{}`, domain.ErrProviderUnavailable},
		"JSON이 아님": {200, `<html>` + fixtureKey, domain.ErrProviderUnavailable},
		"HTTP 오류":  {502, fixtureKey, domain.ErrProviderUnavailable},
		"호출 한도":    {429, "", domain.ErrRateLimited},
		"다른 단위":    {200, estatBody(estatRow("060", "01", "2026001010", "千円", "81")), domain.ErrProviderUnavailable},
		"다른 분류":    {200, estatBody(estatRow("999", "01", "2026001010", "円", "81")), domain.ErrProviderUnavailable},
		"나누어 온 응답": {200, `{"GET_STATS_DATA":{"RESULT":{"STATUS":0},"STATISTICAL_DATA":{"RESULT_INF":{"NEXT_KEY":100001}}}}`, domain.ErrProviderUnavailable},
	} {
		t.Run(name, func(t *testing.T) {
			config, _ := serve(t, func(url.Values) (int, string) { return sample.status, sample.body })
			client := NewEStat(config, fixtureKey)
			got, err := client.Averages(t.Context(), "2026-01", "2026-12")
			if !errors.Is(err, sample.want) || len(got) != 0 {
				t.Errorf("averages = %v, %v", got, err)
			}
			noSecret(t, client, err)
		})
	}
	// 한 건이면 VALUE가 배열이 아니다.
	config, _ := serve(t, func(query url.Values) (int, string) {
		if query.Get("statsDataId") == estatByAge {
			return 200, `{"GET_STATS_DATA":{"RESULT":{"STATUS":1}}}`
		}
		return 200, `{"GET_STATS_DATA":{"RESULT":{"STATUS":0},"STATISTICAL_DATA":{"DATA_INF":{"VALUE":` + estatRow("060", "01", "2026001010", "円", "5") + `}}}}`
	})
	if got, err := NewEStat(config, fixtureKey).Averages(t.Context(), "2026-10", "2026-10"); err != nil || len(got) != 1 || got[0].AverageMinor != 5 {
		t.Errorf("한 건 = %v, %v", got, err)
	}
}

func TestTransportErrorHidesKey(t *testing.T) {
	config, _ := serve(t, func(url.Values) (int, string) { return 200, "" })
	config.BaseURL = "http://127.0.0.1:1"
	for _, client := range []household.Provider{NewEStat(config, fixtureKey), NewKosis(config, fixtureKey)} {
		_, err := client.Averages(t.Context(), "2026-01", "2026-12")
		if !errors.Is(err, domain.ErrProviderUnavailable) {
			t.Errorf("error = %v", err)
		}
		noSecret(t, client, err)
	}
}

// 이 응답은 공개된 사용 예를 본떠 만들었다. 실제 키로 받은 응답이 아니다.
func TestKosis(t *testing.T) {
	row := func(size, item, kind, period, value string) string {
		return fmt.Sprintf(`{"C1_NM":%q,"C2_NM":%q,"ITM_NM":%q,"UNIT_NM":"원","PRD_DE":%q,"DT":%q}`, size, item, kind, period, value)
	}
	body := "[" + strings.Join([]string{
		row("2인", "01.식료품 · 비주류음료", "전체가구", "202603", "450123.6"), row("2인", "01.식료품 · 비주류음료", "근로자가구", "202603", "1"),
		row("2인", "07.교통 · 운송", "전체가구", "202603", "-"), row("1인", "11.음식 · 숙박", "전체가구", "202603", "2"), row("2인", "소득", "전체가구", "202603", "3"),
	}, ",") + "]"
	config, seen := serve(t, func(url.Values) (int, string) { return 200, body })
	got, err := NewKosis(config, fixtureKey).Averages(t.Context(), "2025-12", "2026-09")
	want := household.Average{Source: "kosis", TableID: "DT_1L9U105", Period: "2026-Q3", Household: "two_person", Code: "식료품·비주류음료", AverageMinor: 450124, Currency: "KRW"}
	if err != nil || len(got) != 1 || got[0] != want {
		t.Errorf("averages = %+v, %v", got, err)
	}
	if query := (*seen)[0]; query.Get("apiKey") != fixtureKey || query.Get("startPrdDe") != "202504" || query.Get("endPrdDe") != "202603" || query.Get("prdSe") != "Q" {
		t.Error("요청의 조건이 다름")
	}
	for name, sample := range map[string]struct {
		body string
		want error
	}{
		// 잘못된 키로 2027-01-02에 받은 실제 응답이다.
		"인증 실패":    {`{"err":"11","errMsg":"유효하지 않은 인증KEY입니다."}`, domain.ErrProviderUnavailable},
		"자료 없음":    {`{"err":"30","errMsg":"데이터가 존재하지 않습니다."}`, nil},
		"다른 형식":    {`{}`, domain.ErrProviderUnavailable},
		"HTML":     {"<html>" + fixtureKey, domain.ErrProviderUnavailable},
		"모르는 구분":   {"[" + row("2인", "08.교육", "전체가구", "202603", "1") + "," + row("2인", "08.교육", "도시가구", "202603", "2") + "]", domain.ErrProviderUnavailable},
		"다른 기간":    {"[" + row("2인", "08.교육", "전체가구", "2026", "1") + "]", domain.ErrProviderUnavailable},
		"2인이 없음":   {"[" + row("3인", "08.교육", "전체가구", "202603", "1") + "]", domain.ErrProviderUnavailable},
		"빈 목록":     {"[]", nil},
		"키를 담은 오류": {`{"err":"` + fixtureKey + `"}`, domain.ErrProviderUnavailable},
	} {
		t.Run(name, func(t *testing.T) {
			config, _ := serve(t, func(url.Values) (int, string) { return 200, sample.body })
			client := NewKosis(config, fixtureKey)
			got, err := client.Averages(t.Context(), "2026-01", "2026-12")
			if !errors.Is(err, sample.want) || len(got) != 0 {
				t.Errorf("averages = %v, %v", got, err)
			}
			noSecret(t, client, err)
		})
	}
}
