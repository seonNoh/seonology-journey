package receipts

import (
	"context"
	"math/big"
	"slices"
	"strings"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const maxPriceQuery = 100

// SearchItems는 품목별 가격 이력이다. 두 사람에게 모두 공개된 영수증만 쓴다.
func (s *Service) SearchItems(ctx context.Context, userSub string, query PriceQuery) (ports.Page[PriceHistory], error) {
	query.Q = money.NormalizeMerchant(query.Q)
	if query.Q == "" || len(query.Q) > maxPriceQuery || strings.ContainsRune(query.Q, 0) {
		return ports.Page[PriceHistory]{}, invalid("검색어")
	}
	return s.Repo.Prices(ctx, userSub, query)
}

// PriceSample은 품목 한 줄의 구매 기록이다. Rate는 산 날의 환율이고 엔이거나 환율이 없으면 nil이다.
type PriceSample struct {
	NameRaw       string
	NameNorm      string
	Quantity      *string
	AmountMinor   int64
	DiscountMinor int64
	SizeValue     *string
	SizeUnit      *string
	ReceiptID     domain.ID
	BoughtOn      domain.Date
	MerchantName  *string
	Currency      string
	Rate          *ledger.DatedRate
}

// price는 할인한 뒤 품목 하나의 가격과 기준 용량의 가격이다. 단위는 통화의 최소 단위이다.
type price struct {
	one     *big.Rat
	perUnit *big.Rat // 100g이나 100ml, 1개의 가격. 용량을 모르면 nil
}

func (v PriceSample) price() (price, bool) {
	total := new(big.Rat).SetInt64(v.AmountMinor)
	total.Sub(total, new(big.Rat).SetInt64(v.DiscountMinor))
	quantity := big.NewRat(1, 1)
	if v.Quantity != nil {
		if _, ok := quantity.SetString(*v.Quantity); !ok {
			return price{}, false
		}
	}
	if total.Sign() <= 0 || quantity.Sign() <= 0 {
		return price{}, false
	}
	result := price{one: total.Quo(total, quantity)}
	// 무게로 파는 품목은 이름의 용량이 단가의 기준이므로 산 양과 관계가 없다.
	if v.SizeValue == nil || v.SizeUnit == nil || !quantity.IsInt() {
		return result, true
	}
	size, ok := new(big.Rat).SetString(*v.SizeValue)
	if !ok || size.Sign() <= 0 {
		return result, true
	}
	result.perUnit = new(big.Rat).Quo(result.one, size)
	if *v.SizeUnit != "ea" {
		result.perUnit.Mul(result.perUnit, big.NewRat(100, 1))
	}
	return result, true
}

// inJPY는 최소 단위 가격을 산 날의 환율로 엔으로 바꾼다. 환율이 없으면 거짓이다.
func (v PriceSample) inJPY(value *big.Rat) (*big.Rat, bool) {
	if value == nil || v.Currency == money.BaseCurrency {
		return value, true
	}
	exponent, err := money.CurrencyExponent(v.Currency)
	if err != nil || v.Rate == nil {
		return nil, false
	}
	text, err := v.Rate.Price()
	if err != nil {
		return nil, false
	}
	rate, ok := new(big.Rat).SetString(text)
	if !ok {
		return nil, false
	}
	return rate.Mul(rate, value).Quo(rate, minorUnit(exponent)), true
}

func minorUnit(exponent int) *big.Rat {
	return new(big.Rat).SetInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(exponent)), nil))
}

// Point는 인쇄된 통화로 나타낸 가격이다.
func (v PriceSample) Point() (PricePoint, bool) {
	found, ok := v.price()
	if !ok {
		return PricePoint{}, false
	}
	return v.point(found, v.Currency)
}

func (v PriceSample) point(found price, currency string) (PricePoint, bool) {
	exponent, err := money.CurrencyExponent(currency)
	if err != nil {
		return PricePoint{}, false
	}
	one := new(big.Rat).Add(found.one, big.NewRat(1, 2))
	minor := new(big.Int).Quo(one.Num(), one.Denom())
	if !minor.IsInt64() {
		return PricePoint{}, false
	}
	point := PricePoint{BoughtOn: v.BoughtOn, MerchantName: v.MerchantName, UnitPrice: money.Money{Minor: minor.Int64(), Currency: currency}, ReceiptID: v.ReceiptID}
	if found.perUnit != nil {
		point.PerUnit = pointer(decimal(new(big.Rat).Quo(found.perUnit, minorUnit(exponent)), exponent+1))
	}
	return point, true
}

// decimal은 소수를 digits 자리에서 반올림하고 끝의 0을 지운다.
func decimal(value *big.Rat, digits int) string {
	text := value.FloatString(digits)
	if strings.Contains(text, ".") {
		text = strings.TrimSuffix(strings.TrimRight(text, "0"), ".")
	}
	return text
}

var sameItem = big.NewRat(7, 10)

// GroupPrices는 최근 순서로 읽은 구매 기록을 같은 품목끼리 묶어 이름 순서로 정렬한다.
// 이름 유사도가 0.7 이상이고 용량 단위가 같으면 같은 품목이다. 통화가 섞인 품목은 산 날의 환율로 바꿔 엔으로 비교한다.
func GroupPrices(samples []PriceSample) []PriceHistory {
	type group struct {
		first   PriceSample
		samples []PriceSample
		mixed   bool
	}
	var groups []*group
	for _, sample := range samples {
		if _, ok := sample.price(); !ok {
			continue
		}
		at := slices.IndexFunc(groups, func(g *group) bool {
			return sameValue(g.first.SizeUnit, sample.SizeUnit) &&
				(g.first.NameNorm == sample.NameNorm || money.Similarity(g.first.NameNorm, sample.NameNorm).Cmp(sameItem) >= 0)
		})
		if at < 0 {
			groups = append(groups, &group{first: sample, samples: []PriceSample{sample}})
			continue
		}
		groups[at].samples = append(groups[at].samples, sample)
		groups[at].mixed = groups[at].mixed || sample.Currency != groups[at].first.Currency
	}

	histories := make([]PriceHistory, 0, len(groups))
	for _, group := range groups {
		history := PriceHistory{Name: group.first.NameRaw}
		byUnit := !slices.ContainsFunc(group.samples, func(v PriceSample) bool { p, _ := v.price(); return p.perUnit == nil })
		var lowest *big.Rat
		for _, sample := range group.samples {
			found, _ := sample.price()
			currency, comparable := sample.Currency, true
			if group.mixed {
				one, ok := sample.inJPY(found.one)
				perUnit, unitOK := sample.inJPY(found.perUnit)
				if comparable = ok && unitOK; comparable {
					found, currency = price{one: one, perUnit: perUnit}, money.BaseCurrency
				}
			}
			point, ok := sample.point(found, currency)
			if !ok {
				continue
			}
			history.Points = append(history.Points, point)
			value := found.one
			if byUnit {
				value = found.perUnit
			}
			if comparable && (lowest == nil || value.Cmp(lowest) < 0) {
				lowest, history.Lowest = value, pointer(point)
			}
		}
		if len(history.Points) > 0 {
			histories = append(histories, history)
		}
	}
	slices.SortFunc(histories, func(a, b PriceHistory) int {
		if order := strings.Compare(a.Name, b.Name); order != 0 {
			return order
		}
		return slices.Compare(a.Points[0].ReceiptID[:], b.Points[0].ReceiptID[:])
	})
	return histories
}
