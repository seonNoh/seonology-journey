package statistics

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/household"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/secret"
)

const (
	kosisURL    = "https://kosis.kr"
	kosisTable  = "DT_1L9U105" // 가구원수별 가구당 월평균 가계수지(전국, 1인 이상)
	kosisNoData = "30"
)

// kosisItems는 소비지출의 12대 비목이다. 이름은 0012_seed_categories.sql의 kr_code와 같다.
var kosisItems = []string{"식료품·비주류음료", "주류·담배", "의류·신발", "주거·수도·광열", "가정용품·가사서비스", "보건",
	"교통·운송", "정보통신", "오락·문화", "교육", "음식·숙박", "기타상품·서비스"}

// Kosis는 한국 가계동향조사이다.
//
// 미확인: 이 통계표의 분류 코드와 응답을 실제 키로 확인하지 못했다. 그래서 코드를 넣지 않고 모두 받아 이름으로 고른다.
// 키를 발급받으면 가구원 수(C1_NM 「2인」), 비목(C2_NM 「07.교통 · 운송」), 가구 구분(ITM_NM 「전체가구」),
// 분기의 형식(PRD_DE 「202603」)과 자료가 없을 때의 오류 번호 30을 확인한다.
type Kosis struct {
	http provider.HTTP
	key  secret.Text
}

var _ household.Provider = Kosis{}

// NewKosis의 BaseURL이 비어 있으면 공개 주소를 쓴다.
func NewKosis(cfg provider.HTTP, apiKey string) Kosis {
	return Kosis{http: cfg.WithDefault(kosisURL), key: secret.NewText(apiKey)}
}

// Averages는 2인 가구의 분기 평균이다. Period는 2026-Q3이다.
func (k Kosis) Averages(ctx context.Context, from, to string) ([]household.Average, error) {
	query := url.Values{
		"method": {"getList"}, "apiKey": {k.key.Reveal()}, "orgId": {"101"}, "tblId": {kosisTable}, "itmId": {"ALL"}, "objL1": {"ALL"}, "objL2": {"ALL"},
		"format": {"json"}, "jsonVD": {"Y"}, "prdSe": {"Q"}, "startPrdDe": {kosisQuarter(from)}, "endPrdDe": {kosisQuarter(to)},
	}
	body, err := k.http.Do(ctx, http.MethodGet, "/openapi/Param/statisticsParameterData.do", query, nil, nil)
	if err != nil {
		return nil, fmt.Errorf("KOSIS %s: %w", kosisTable, err)
	}
	// 오류는 HTTP 200과 {"err":"11","errMsg":"..."}로 온다.
	var failure struct {
		Code string `json:"err"`
	}
	if json.Unmarshal(body, &failure) == nil {
		if failure.Code == kosisNoData {
			return nil, nil
		}
		if _, err := strconv.Atoi(failure.Code); err != nil {
			return nil, invalidResponse("KOSIS", "형식")
		}
		return nil, invalidResponse("KOSIS", "오류 "+failure.Code)
	}
	var rows []struct {
		Size   string `json:"C1_NM"`
		Item   string `json:"C2_NM"`
		Kind   string `json:"ITM_NM"`
		Unit   string `json:"UNIT_NM"`
		Period string `json:"PRD_DE"`
		Value  string `json:"DT"`
	}
	if json.Unmarshal(body, &rows) != nil {
		return nil, invalidResponse("KOSIS", "형식")
	}
	items := make(map[string]string, len(kosisItems))
	for _, item := range kosisItems {
		items[plainName(item)] = item
	}
	seen := make(map[[2]string]*big.Rat)
	var result []household.Average
	for _, row := range rows {
		item, ok := items[plainName(row.Item)]
		if !ok || plainName(row.Size) != "2인" || strings.Contains(row.Kind, "근로자") {
			continue
		}
		value, ok := amount(row.Value)
		if !ok {
			continue
		}
		period, ok := kosisPeriod(row.Period)
		if !ok || row.Unit != "원" {
			return nil, invalidResponse("KOSIS", "기간이나 단위")
		}
		key := [2]string{period, item}
		if seen[key] != nil {
			// 모르는 구분이 더 있다는 뜻이다. 어느 값이 2인 가구 전체인지 알 수 없으므로 저장하지 않는다.
			return nil, invalidResponse("KOSIS", "같은 비목의 값이 둘 이상")
		}
		seen[key] = value
		result = append(result, household.Average{Source: household.SourceKosis, TableID: kosisTable, Period: period, Household: HouseholdTwo,
			Code: item, AverageMinor: whole(value), Currency: "KRW"})
	}
	if len(rows) > 0 && len(result) == 0 {
		return nil, invalidResponse("KOSIS", "2인 가구의 비목 없음")
	}
	return result, nil
}

var kosisNumber = regexp.MustCompile(`^\s*[0-9]+\.`)

// plainName은 「07.교통 · 운송」의 번호, 공백, 가운뎃점을 지운다.
func plainName(name string) string {
	return strings.NewReplacer(" ", "", "·", "", "ㆍ", "", "・", "").Replace(kosisNumber.ReplaceAllString(name, ""))
}

// kosisQuarter는 2026-09를 202603으로 바꾼다.
func kosisQuarter(month string) string {
	number, _ := strconv.Atoi(month[5:])
	return fmt.Sprintf("%s%02d", month[:4], (number+2)/3)
}

var kosisPeriodPattern = regexp.MustCompile(`^([0-9]{4})0([1-4])$`)

func kosisPeriod(value string) (string, bool) {
	match := kosisPeriodPattern.FindStringSubmatch(value)
	if match == nil {
		return "", false
	}
	return match[1] + "-Q" + match[2], true
}
