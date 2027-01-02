package household

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"slices"
	"strconv"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	household "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/household"
)

const (
	// BenchmarkJob은 공공 통계를 받아 저장한다. 매월 10일 04:00에 실행한다. 키가 없는 통계는 건너뛰고 성공으로 끝낸다.
	BenchmarkJob = "household.benchmark"
	// benchmarkMonths는 한 번에 받는 달 수이다. 발표가 늦거나 나중에 고친 값도 다시 받는다.
	benchmarkMonths = 13
	// EStatCredit은 e-Stat의 이용 조건에 있는 문구이다. 번역하거나 고치지 않는다. https://www.e-stat.go.jp/api/api-info/credit
	EStatCredit = "このサービスは、政府統計総合窓口(e-Stat)のAPI機能を使用していますが、サービスの内容は国によって保証されたものではありません。"
	kosisCredit = "자료: KOSIS 국가통계포털, 가계동향조사"
)

// Provider는 통계 하나를 받는다. 키가 주소에 들어가므로 오류에 주소를 넣지 않는다. outbound/statistics가 구현한다.
// from과 to는 YYYY-MM이고 둘 다 포함한다. 발표한 값이 없으면 빈 목록이다.
type Provider interface {
	Averages(ctx context.Context, from, to string) ([]Average, error)
}

type sourceSpec struct {
	credit   string
	currency string
	items    []BenchmarkItem
	group    func(code string) string // 분류의 코드를 비목의 코드로 바꾼다
}

// japaneseItems는 코드의 오름차순이다.
var japaneseItems = []BenchmarkItem{
	{Code: "060", NameKo: "식비(외식 포함)", NameJa: "食料"}, {Code: "102", NameKo: "주거", NameJa: "住居"},
	{Code: "107", NameKo: "전기·가스·수도", NameJa: "光熱・水道"}, {Code: "112", NameKo: "가구·생활용품", NameJa: "家具・家事用品"},
	{Code: "122", NameKo: "옷·신발", NameJa: "被服及び履物"}, {Code: "140", NameKo: "의료", NameJa: "保健医療"},
	{Code: "145", NameKo: "교통·통신", NameJa: "交通・通信"}, {Code: "152", NameKo: "교육", NameJa: "教育"},
	{Code: "156", NameKo: "교양·오락", NameJa: "教養娯楽"}, {Code: "165", NameKo: "그 밖의 소비지출", NameJa: "その他の消費支出"},
}

var sources = map[Source]sourceSpec{
	SourceEStat: {credit: EStatCredit, currency: "JPY", group: japaneseItem, items: japaneseItems},
	SourceKosis: {credit: kosisCredit, currency: "KRW", group: func(code string) string { return code }, items: []BenchmarkItem{
		{Code: "식료품·비주류음료", NameJa: "食料品・非酒類飲料"}, {Code: "주류·담배", NameJa: "酒類・たばこ"}, {Code: "의류·신발", NameJa: "衣類・履物"},
		{Code: "주거·수도·광열", NameJa: "住居・水道・光熱"}, {Code: "가정용품·가사서비스", NameJa: "家庭用品・家事サービス"}, {Code: "보건", NameJa: "保健"},
		{Code: "교통·운송", NameJa: "交通・運送"}, {Code: "정보통신", NameJa: "情報通信"}, {Code: "오락·문화", NameJa: "娯楽・文化"},
		{Code: "교육", NameJa: "教育"}, {Code: "음식·숙박", NameJa: "飲食・宿泊"}, {Code: "기타상품·서비스", NameJa: "その他の商品・サービス"},
	}},
}

// japaneseItem은 하위 비목을 10대 비목으로 묶는다. 통계표의 코드는 큰 비목 뒤에 그 하위 비목이 이어진다.
// 소비지출은 060(食料)부터 181(仕送り金)까지이다.
func japaneseItem(code string) string {
	if code > "181" {
		return ""
	}
	found := ""
	for _, item := range japaneseItems {
		if item.Code <= code {
			found = item.Code
		}
	}
	return found
}

// FetchBenchmarks는 통계마다 따로 받아 저장한다. 하나가 실패해도 나머지를 저장하고, 실패한 통계는 작업을 다시 실행할 때 받는다.
func (s *Service) FetchBenchmarks(ctx context.Context) error {
	to := domain.Date(monthName(s.today()) + "-01")
	from := addMonths(to, 1-benchmarkMonths)
	var failures []error
	for _, source := range []Source{SourceEStat, SourceKosis} {
		provider := s.Providers[source]
		if provider == nil {
			continue
		}
		averages, err := provider.Averages(ctx, monthName(from), monthName(to))
		if err == nil && len(averages) > 0 {
			err = s.Repo.SaveAverages(ctx, averages)
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("%s 통계: %w", source, err))
			continue
		}
		if len(averages) == 0 {
			s.log().WarnContext(ctx, "받은 가계 통계가 없습니다", slog.String("source", string(source)))
		}
	}
	return errors.Join(failures...)
}

// GetBenchmarks는 통계의 대상 기간과 같은 기간의 우리 집 지출을 함께 반환한다. 분기 통계는 한 달 평균이다.
func (s *Service) GetBenchmarks(ctx context.Context, userSub string, source Source, month string) ([]Benchmark, error) {
	first, err := firstOf(month)
	if err != nil {
		return nil, err
	}
	spec, ok := sources[source]
	if !ok {
		return nil, invalid("통계")
	}
	if s.Providers[source] == nil {
		return nil, ledger.ErrNotReady
	}
	averages, err := s.Repo.LatestAverages(ctx, source, periodOf(source, first))
	if err != nil {
		return nil, err
	}
	if len(averages) == 0 {
		return nil, ledger.ErrNotReady
	}
	type group struct{ period, household string }
	var groups []group
	values := make(map[group]map[string]int64)
	for _, average := range averages {
		key := group{average.Period, average.Household}
		if values[key] == nil {
			values[key] = make(map[string]int64)
			groups = append(groups, key)
		}
		values[key][average.Code] = average.AverageMinor
	}
	ours := make(map[string]map[string]int64)
	result := make([]Benchmark, 0, len(groups))
	for _, key := range groups {
		if ours[key.period] == nil {
			if ours[key.period], err = s.ours(ctx, userSub, source, spec, key.period); err != nil {
				return nil, err
			}
		}
		benchmark := Benchmark{Source: source, Period: key.period, Household: key.household, Credit: spec.credit}
		for _, item := range spec.items {
			average, ok := values[key][item.Code]
			if !ok {
				continue
			}
			if item.NameKo == "" {
				item.NameKo = item.Code
			}
			item.AverageMinor, item.OursMinor, item.Currency = average, ours[key.period][item.Code], spec.currency
			benchmark.Items = append(benchmark.Items, item)
		}
		result = append(result, benchmark)
	}
	return result, nil
}

// ours는 통계의 비목으로 다시 묶은 우리 집 한 달 지출이다. 엔이 아닌 통계는 기간 마지막 날의 환율로 바꾼다.
func (s *Service) ours(ctx context.Context, userSub string, source Source, spec sourceSpec, period string) (map[string]int64, error) {
	from, months, err := periodRange(period)
	if err != nil {
		return nil, err
	}
	figures, err := s.Repo.Comparable(ctx, userSub, source, from, addDays(addMonths(from, months), -1))
	if err != nil {
		return nil, err
	}
	sums := make(map[string]int64)
	for code, spent := range figures.SpentJPY {
		item := spec.group(code)
		if sums[item], err = household.Sum(sums[item], spent); err != nil {
			return nil, calculated(err)
		}
	}
	factor := big.NewRat(1, int64(months))
	if spec.currency != "JPY" {
		if figures.Rate == nil {
			return nil, ledger.ErrNotReady
		}
		rate, ok := new(big.Rat).SetString(figures.Rate.PerJPY)
		if !ok {
			return nil, fmt.Errorf("저장된 %s 환율이 올바르지 않습니다", spec.currency)
		}
		factor.Mul(factor, rate)
	}
	for item, sum := range sums {
		if sums[item], err = household.Round(new(big.Rat).Mul(factor, new(big.Rat).SetInt64(sum))); err != nil {
			return nil, calculated(err)
		}
	}
	return sums, nil
}

// periodOf는 그 달이 들어 있는 통계의 기간이다. 2026-09는 e-Stat에서 2026-09, KOSIS에서 2026-Q3이다.
func periodOf(source Source, month domain.Date) string {
	if source != SourceKosis {
		return monthName(month)
	}
	return fmt.Sprintf("%s-Q%d", month[:4], (int(timeOf(month).Month())+2)/3)
}

func periodRange(period string) (from domain.Date, months int, err error) {
	if first, err := firstOf(period); err == nil {
		return first, 1, nil
	}
	if len(period) == len("2026-Q3") && period[4:6] == "-Q" {
		if quarter, err := strconv.Atoi(period[6:]); err == nil && slices.Contains([]int{1, 2, 3, 4}, quarter) {
			first, err := firstOf(fmt.Sprintf("%s-%02d", period[:4], quarter*3-2))
			return first, 3, err
		}
	}
	return "", 0, fmt.Errorf("저장된 통계의 기간이 올바르지 않습니다: %q", period)
}
