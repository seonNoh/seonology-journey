// Package ledger는 가계부의 금액, 균형, 예산, 정산, 결제 연결을 계산한다.
//
// 금액은 통화의 최소 단위 정수이고 중간 계산은 유리수로 한다.
// 항상 100을 곱하는 domain.Amount와 섞어 쓰지 않는다.
package ledger

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math/big"
	"regexp"
	"slices"
)

// 오류 문구에는 금액을 넣지 않는다. 서버 로그에 그대로 남기 때문이다.
var (
	ErrValidation       = errors.New("가계부 값이 올바르지 않습니다")
	ErrCurrencyMismatch = errors.New("통화가 서로 다릅니다")
	ErrOverflow         = errors.New("금액이 저장할 수 있는 범위를 벗어났습니다")
	ErrUnbalanced       = errors.New("계정 금액과 분류 금액의 합이 0이 아닙니다")
)

// BaseCurrency는 합계와 균형 검사에 쓰는 통화이다.
const BaseCurrency = "JPY"

// currencyExponents는 0008_ledger.sql의 currencies와 같다.
var currencyExponents = map[string]int{
	"JPY": 0, "KRW": 0, "USD": 2, "EUR": 2, "TWD": 2, "THB": 2,
	"VND": 0, "HKD": 2, "SGD": 2, "GBP": 2, "AUD": 2,
}

// Currencies는 저장할 수 있는 통화 코드를 알파벳 순서로 돌려준다.
func Currencies() []string {
	return slices.Sorted(maps.Keys(currencyExponents))
}

// CurrencyExponent는 통화의 소수 자리 수이다. 엔과 원은 0, 달러는 2이다.
func CurrencyExponent(currency string) (int, error) {
	exponent, ok := currencyExponents[currency]
	if !ok {
		return 0, fmt.Errorf("%w: 통화", ErrValidation)
	}
	return exponent, nil
}

// Money는 통화의 최소 단위 정수 금액이다.
type Money struct {
	Minor    int64  `json:"minor"`
	Currency string `json:"currency"`
}

// NewMoney는 저장할 수 있는 통화인지 확인한다.
func NewMoney(minor int64, currency string) (Money, error) {
	if _, err := CurrencyExponent(currency); err != nil {
		return Money{}, err
	}
	return Money{Minor: minor, Currency: currency}, nil
}

func (m *Money) UnmarshalJSON(data []byte) error {
	var wire struct {
		Minor    *int64  `json:"minor"`
		Currency *string `json:"currency"`
	}
	if err := json.Unmarshal(data, &wire); err != nil || wire.Minor == nil || wire.Currency == nil {
		return fmt.Errorf("%w: 금액 형식", ErrValidation)
	}
	parsed, err := NewMoney(*wire.Minor, *wire.Currency)
	if err != nil {
		return err
	}
	*m = parsed
	return nil
}

// LogValue는 서버 로그에 금액이 남지 않도록 가린 값을 돌려준다.
func (Money) LogValue() slog.Value {
	return slog.StringValue("***")
}

func (m Money) Add(other Money) (Money, error) {
	if m.Currency != other.Currency {
		return Money{}, ErrCurrencyMismatch
	}
	minor, err := addMinor(m.Minor, other.Minor)
	return Money{Minor: minor, Currency: m.Currency}, err
}

func (m Money) Sub(other Money) (Money, error) {
	if m.Currency != other.Currency {
		return Money{}, ErrCurrencyMismatch
	}
	minor, err := subMinor(m.Minor, other.Minor)
	return Money{Minor: minor, Currency: m.Currency}, err
}

// ToJPY는 통화의 소수 자리를 찾아 엔으로 바꾼다. 이미 엔이면 환율과 수수료를 쓰지 않는다.
func (m Money) ToJPY(rate string, feeBps int) (Money, error) {
	if m.Currency == BaseCurrency {
		return m, nil
	}
	exponent, err := CurrencyExponent(m.Currency)
	if err != nil {
		return Money{}, err
	}
	minor, err := ConvertToJPY(m.Minor, exponent, rate, feeBps)
	if err != nil {
		return Money{}, err
	}
	return Money{Minor: minor, Currency: BaseCurrency}, nil
}

// ConvertToJPY는 최소 단위 금액을 엔으로 바꾼다.
// rate는 그 통화 1단위의 엔 가격이고 feeBps는 해외 결제 수수료이다. 3.63%는 363이다.
func ConvertToJPY(minor int64, exponent int, rate string, feeBps int) (int64, error) {
	if exponent < 0 || exponent > 3 || feeBps < 0 || feeBps > 10000 {
		return 0, fmt.Errorf("%w: 소수 자리 또는 수수료", ErrValidation)
	}
	price, err := parseRate(rate)
	if err != nil {
		return 0, err
	}
	unit := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(exponent)), nil)
	// 환불의 엔 금액이 원래 거래와 정확히 상쇄되도록 부호를 떼고 반올림한다.
	value := new(big.Rat).SetFrac(new(big.Int).Abs(big.NewInt(minor)), unit)
	value.Mul(value, price)
	value.Mul(value, big.NewRat(int64(10000+feeBps), 10000))
	rounded := roundHalfUp(value)
	if minor < 0 {
		rounded.Neg(rounded)
	}
	return toMinor(rounded)
}

// ConvertPointsToJPY는 포인트를 계정의 point_rate로 엔으로 바꾼다.
func ConvertPointsToJPY(points int64, pointRate string) (int64, error) {
	return ConvertToJPY(points, 0, pointRate, 0)
}

// ratePattern은 분수, 지수 표기, 지나치게 긴 값을 막는다. big.Rat은 이런 값도 받아들인다.
var ratePattern = regexp.MustCompile(`^[0-9]{1,12}(\.[0-9]{1,18})?$`)

func parseRate(rate string) (*big.Rat, error) {
	if !ratePattern.MatchString(rate) {
		return nil, fmt.Errorf("%w: 환율", ErrValidation)
	}
	value, ok := new(big.Rat).SetString(rate)
	if !ok || value.Sign() <= 0 {
		return nil, fmt.Errorf("%w: 환율", ErrValidation)
	}
	return value, nil
}

func addMinor(a, b int64) (int64, error) {
	return toMinor(new(big.Int).Add(big.NewInt(a), big.NewInt(b)))
}

func subMinor(a, b int64) (int64, error) {
	return toMinor(new(big.Int).Sub(big.NewInt(a), big.NewInt(b)))
}

func sumMinor(values []int64) *big.Int {
	sum := new(big.Int)
	for _, value := range values {
		sum.Add(sum, big.NewInt(value))
	}
	return sum
}

func toMinor(value *big.Int) (int64, error) {
	if !value.IsInt64() {
		return 0, ErrOverflow
	}
	return value.Int64(), nil
}

func ratInt(value int64) *big.Rat {
	return new(big.Rat).SetInt64(value)
}

// floorRat은 음수도 작은 쪽으로 내린다. big.Int.Div는 나누는 수가 양수이면 내림과 같다.
func floorRat(value *big.Rat) *big.Int {
	return new(big.Int).Div(value.Num(), value.Denom())
}

func ceilRat(value *big.Rat) *big.Int {
	floor := floorRat(new(big.Rat).Neg(value))
	return floor.Neg(floor)
}

func roundHalfUp(value *big.Rat) *big.Int {
	return floorRat(new(big.Rat).Add(value, big.NewRat(1, 2)))
}
