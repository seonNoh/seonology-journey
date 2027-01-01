package ledger

import (
	"fmt"
	"math/big"
	"slices"
	"strings"

	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
)

const rateDigits = 12 // 엔이 아닌 통화를 기준으로 계산한 환율의 소수 자리

// quoteRates는 저장된 환율을 기준 통화에 맞춰 바꾼다. 기준 통화 1단위의 가격이며, 엔이 기준이면 저장된 값 그대로이다.
// 환율이 없는 통화는 결과에서 빼고, 고시일이 서로 다르면 가장 오래된 날짜를 반환한다.
func quoteRates(query FXQuery, stored map[string]DatedRate) (FXRates, error) {
	result := FXRates{Date: query.Date, Base: query.Base, Rates: map[string]string{}, Source: "ecb"}
	first := true
	use := func(currency string) (*big.Rat, bool, error) {
		if currency == money.BaseCurrency {
			return big.NewRat(1, 1), true, nil
		}
		rate, ok := stored[currency]
		if !ok {
			return nil, false, nil
		}
		value, valid := new(big.Rat).SetString(rate.PerJPY)
		if !valid || value.Sign() <= 0 {
			return nil, false, fmt.Errorf("저장된 %s 환율이 올바르지 않습니다", currency)
		}
		if first || rate.Date < result.Date {
			result.Date, result.Source, first = rate.Date, rate.Source, false
		}
		return value, true, nil
	}
	base, ok, err := use(query.Base)
	if err != nil || !ok {
		return result, err
	}
	for _, quote := range query.Quotes {
		if quote == query.Base {
			result.Rates[quote] = "1"
			continue
		}
		price, ok, err := use(quote)
		if err != nil {
			return FXRates{}, err
		}
		if !ok {
			continue
		}
		if query.Base == money.BaseCurrency {
			result.Rates[quote] = stored[quote].PerJPY
			continue
		}
		value := new(big.Rat).Quo(price, base).FloatString(rateDigits)
		result.Rates[quote] = strings.TrimRight(strings.TrimRight(value, "0"), ".")
	}
	return result, nil
}

func checkFXQuery(query FXQuery) error {
	currencies := money.Currencies()
	if !query.Date.Valid() || len(query.Quotes) == 0 || len(query.Quotes) > len(currencies) || !slices.Contains(currencies, query.Base) {
		return invalid("환율 조건")
	}
	for _, quote := range query.Quotes {
		if !slices.Contains(currencies, quote) {
			return invalid("통화")
		}
	}
	return nil
}
