package statistics

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/household"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/secret"
)

const (
	estatURL     = "https://api.e-stat.go.jp"
	estatBySize  = "0002070008" // 用途分類（世帯人員別）
	estatByAge   = "0002070010" // 用途分類（世帯主の年齢階級別）. 가구원 수의 구분이 없다
	estatWeights = "001"        // 世帯数分布（抽出率調整）
)

// estatItems는 소비지출의 10대 비목이다. 코드는 0012_seed_categories.sql의 jp_code와 같다.
var estatItems = []string{"060", "102", "107", "112", "122", "140", "145", "152", "156", "165"}

// estatAges는 연령대마다 더할 연령 계급이다. 통계표는 5살 단위이고 20대와 70살 이상만 묶음이 다르다.
var estatAges = []struct {
	household string
	codes     []string
}{
	{"two_or_more_20", []string{"425", "205"}},
	{"two_or_more_30", []string{"206", "207"}},
	{"two_or_more_40", []string{"208", "209"}},
	{"two_or_more_50", []string{"210", "211"}},
	{"two_or_more_60", []string{"212", "213"}},
	{"two_or_more_70", []string{"570"}},
}

// EStat은 일본 가계조사이다. https://www.e-stat.go.jp/api/api-info/e-stat-manual3-0
type EStat struct {
	http provider.HTTP
	key  secret.Text
}

var _ household.Provider = EStat{}

// NewEStat의 BaseURL이 비어 있으면 공개 주소를 쓴다.
func NewEStat(cfg provider.HTTP, appID string) EStat {
	return EStat{http: cfg.WithDefault(estatURL), key: secret.NewText(appID)}
}

// Averages는 2인 가구와, 가구주의 연령대마다 2인 이상 가구의 평균이다.
func (e EStat) Averages(ctx context.Context, from, to string) ([]household.Average, error) {
	two, err := e.table(ctx, estatBySize, estatItems, []string{"01"}, from, to)
	if err != nil {
		return nil, err
	}
	var ages []string
	for _, age := range estatAges {
		ages = append(ages, age.codes...)
	}
	byAge, err := e.table(ctx, estatByAge, append([]string{estatWeights}, estatItems...), ages, from, to)
	if err != nil {
		return nil, err
	}
	var result []household.Average
	add := func(table, period, kind, item string, value *big.Rat) {
		result = append(result, household.Average{Source: household.SourceEStat, TableID: table, Period: period, Household: kind,
			Code: item, AverageMinor: whole(value), Currency: "JPY"})
	}
	for _, period := range periods(two) {
		for _, item := range estatItems {
			if value := two[cell{period, item, "01"}]; value != nil {
				add(estatBySize, period, HouseholdTwo, item, value)
			}
		}
	}
	for _, period := range periods(byAge) {
		for _, age := range estatAges {
			for _, item := range estatItems {
				if value := weighted(byAge, period, item, age.codes); value != nil {
					add(estatByAge, period, age.household, item, value)
				}
			}
		}
	}
	return result, nil
}

// weighted는 연령 계급의 평균을 가구 수의 비율로 합친다. 값이나 비율이 없는 계급은 뺀다.
func weighted(values map[cell]*big.Rat, period, item string, classes []string) *big.Rat {
	total, weights := new(big.Rat), new(big.Rat)
	for _, class := range classes {
		value, weight := values[cell{period, item, class}], values[cell{period, estatWeights, class}]
		if value == nil || weight == nil || weight.Sign() <= 0 {
			continue
		}
		total.Add(total, new(big.Rat).Mul(value, weight))
		weights.Add(weights, weight)
	}
	if weights.Sign() == 0 {
		return nil
	}
	return total.Quo(total, weights)
}

// cell의 period는 YYYY-MM, class는 가구원 수나 연령의 코드이다.
type cell struct{ period, item, class string }

func periods(values map[cell]*big.Rat) []string {
	var found []string
	for key := range values {
		found = append(found, key.period)
	}
	slices.Sort(found)
	return slices.Compact(found)
}

type estatValue struct {
	Item  string `json:"@cat01"`
	Class string `json:"@cat03"`
	Time  string `json:"@time"`
	Unit  string `json:"@unit"`
	Value string `json:"$"`
}

// estatValues는 한 건이면 배열이 아니라 객체로 온다.
type estatValues []estatValue

func (v *estatValues) UnmarshalJSON(data []byte) error {
	if bytes.HasPrefix(bytes.TrimSpace(data), []byte("{")) {
		*v = make(estatValues, 1)
		return json.Unmarshal(data, &(*v)[0])
	}
	return json.Unmarshal(data, (*[]estatValue)(v))
}

// table은 전국, 2인 이상 가구(2000년부터의 구분 03)의 값이다. 결과가 없으면 빈 맵이다.
// HTTP 상태는 오류여도 200이므로 STATUS를 확인한다. 0은 정상, 1은 해당 자료 없음, 100 이상은 오류이다.
func (e EStat) table(ctx context.Context, id string, items, classes []string, from, to string) (map[cell]*big.Rat, error) {
	query := url.Values{
		"appId": {e.key.Reveal()}, "statsDataId": {id}, "metaGetFlg": {"N"}, "cntGetFlg": {"N"},
		"cdTab": {"01"}, "cdCat01": {strings.Join(items, ",")}, "cdCat02": {"03"}, "cdCat03": {strings.Join(classes, ",")}, "cdArea": {"00000"},
		"cdTimeFrom": {estatTime(from)}, "cdTimeTo": {estatTime(to)},
	}
	var body struct {
		Data *struct {
			Result struct {
				Status *int `json:"STATUS"`
			} `json:"RESULT"`
			Statistical struct {
				Result struct {
					Next json.Number `json:"NEXT_KEY"`
				} `json:"RESULT_INF"`
				Inf struct {
					Values estatValues `json:"VALUE"`
				} `json:"DATA_INF"`
			} `json:"STATISTICAL_DATA"`
		} `json:"GET_STATS_DATA"`
	}
	if err := e.http.Request(ctx, http.MethodGet, "/rest/3.0/app/json/getStatsData", query, nil, nil, &body); err != nil {
		return nil, fmt.Errorf("e-Stat %s: %w", id, err)
	}
	switch {
	case body.Data == nil || body.Data.Result.Status == nil:
		return nil, invalidResponse("e-Stat", "형식")
	case *body.Data.Result.Status == 1:
		return nil, nil
	case *body.Data.Result.Status != 0:
		return nil, invalidResponse("e-Stat", fmt.Sprintf("STATUS %d", *body.Data.Result.Status))
	case body.Data.Statistical.Result.Next != "":
		return nil, invalidResponse("e-Stat", "한 번에 받을 수 있는 건수 초과")
	}
	values := make(map[cell]*big.Rat)
	for _, row := range body.Data.Statistical.Inf.Values {
		if len(row.Time) != 10 || !slices.Contains(items, row.Item) || !slices.Contains(classes, row.Class) || row.Item != estatWeights && row.Unit != "円" {
			return nil, invalidResponse("e-Stat", "분류나 단위")
		}
		if value, ok := amount(row.Value); ok {
			values[cell{row.Time[:4] + "-" + row.Time[8:], row.Item, row.Class}] = value
		}
	}
	return values, nil
}

// estatTime은 2026-10을 2026001010으로 바꾼다.
func estatTime(month string) string {
	return month[:4] + "00" + month[5:] + month[5:]
}
