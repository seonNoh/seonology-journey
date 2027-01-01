// Package fx는 유럽중앙은행의 고시 환율을 Frankfurter v2에서 받는다.
package fx

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application"
)

const (
	defaultURL = "https://api.frankfurter.dev"
	base       = "JPY"
	source     = "ecb"
)

// quotes는 유럽중앙은행이 고시하는 통화이다. 가계부의 통화 가운데 TWD와 VND는 고시하지 않아 넣지 않는다.
var quotes = []string{"AUD", "EUR", "GBP", "HKD", "KRW", "SGD", "THB", "USD"}

// ratePattern은 지수가 지나치게 큰 값을 막는다. big.Rat은 그런 값도 받아들여 메모리를 많이 쓴다.
var ratePattern = regexp.MustCompile(`^[0-9]{1,20}(\.[0-9]{1,30})?([eE][+-]?[0-9]{1,2})?$`)

func validRate(value string) bool {
	if !ratePattern.MatchString(value) {
		return false
	}
	rate, ok := new(big.Rat).SetString(value)
	return ok && rate.Sign() > 0
}

// Frankfurter는 https://api.frankfurter.dev/v2/rates를 부른다. 인증 키가 없다.
type Frankfurter struct{ http provider.HTTP }

var _ application.FXProvider = Frankfurter{}

// NewFrankfurter의 BaseURL이 비어 있으면 공개 주소를 쓴다.
func NewFrankfurter(cfg provider.HTTP) Frankfurter {
	return Frankfurter{http: cfg.WithDefault(defaultURL)}
}

// Rates는 from부터 가장 최근 고시일까지의 엔 기준 환율이다. from이 휴일이면 직전 고시일부터 온다.
// 응답에 잘못된 값이 하나라도 있으면 일부만 저장하지 않도록 전체를 버리고 ErrProviderUnavailable을 반환한다.
func (f Frankfurter) Rates(ctx context.Context, from time.Time) ([]application.FXRate, error) {
	query := url.Values{"base": {base}, "quotes": {strings.Join(quotes, ",")}, "providers": {source}, "from": {from.Format(time.DateOnly)}}
	var rows []struct {
		Date  string      `json:"date"`
		Base  string      `json:"base"`
		Quote string      `json:"quote"`
		Rate  json.Number `json:"rate"`
	}
	if err := f.http.Request(ctx, http.MethodGet, "/v2/rates", query, nil, nil, &rows); err != nil {
		return nil, err
	}
	rates := make([]application.FXRate, 0, len(rows))
	for _, row := range rows {
		if row.Base == base && row.Quote == base {
			continue // 기준 통화 자신의 환율 1
		}
		date, err := time.Parse(time.DateOnly, row.Date)
		if err != nil || row.Base != base || !slices.Contains(quotes, row.Quote) || !validRate(row.Rate.String()) {
			return nil, fmt.Errorf("환율 응답의 값이 올바르지 않습니다: %w", provider.ErrUnavailable)
		}
		rates = append(rates, application.FXRate{Date: date, Base: base, Quote: row.Quote, Source: source, Rate: row.Rate.String()})
	}
	if len(rates) == 0 {
		return nil, fmt.Errorf("환율 응답이 비어 있습니다: %w", provider.ErrUnavailable)
	}
	return rates, nil
}
