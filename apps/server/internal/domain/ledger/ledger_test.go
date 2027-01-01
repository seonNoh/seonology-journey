package ledger

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"math"
	"math/big"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// readVectors는 기준 구현 build_ledger.py가 만든 예시이다.
// 소수는 json.Number로만 읽는다.
func readVectors(t *testing.T, target any) {
	t.Helper()
	data, err := os.ReadFile("../testdata/ledger.json")
	if err != nil {
		t.Fatal(err)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(target); err != nil {
		t.Fatal(err)
	}
}

func rat(t *testing.T, value string) *big.Rat {
	t.Helper()
	parsed, ok := new(big.Rat).SetString(value)
	if !ok {
		t.Fatalf("숫자가 아님: %q", value)
	}
	return parsed
}

func wantCount(t *testing.T, got, want int) {
	t.Helper()
	if got != want {
		t.Fatalf("예시 %d개, 기대 %d개", got, want)
	}
}

func TestVectorsMerchant(t *testing.T) {
	var vectors struct {
		Norm []struct {
			In  string `json:"in"`
			Out string `json:"out"`
		} `json:"merchant_norm"`
		Similarity []struct {
			A     string      `json:"a"`
			B     string      `json:"b"`
			Value json.Number `json:"value"`
		} `json:"similarity"`
	}
	readVectors(t, &vectors)
	wantCount(t, len(vectors.Norm), 4)
	wantCount(t, len(vectors.Similarity), 3)
	for _, vector := range vectors.Norm {
		if got := NormalizeMerchant(vector.In); got != vector.Out {
			t.Errorf("NormalizeMerchant(%q) = %q, 기대 %q", vector.In, got, vector.Out)
		}
	}
	for _, vector := range vectors.Similarity {
		// 예시의 값은 소수점 셋째 자리까지 반올림되어 있다.
		thousandths := roundHalfUp(new(big.Rat).Mul(Similarity(vector.A, vector.B), ratInt(1000)))
		if got := new(big.Rat).SetFrac(thousandths, big.NewInt(1000)); got.Cmp(rat(t, vector.Value.String())) != 0 {
			t.Errorf("Similarity(%q, %q) = %s, 기대 %s", vector.A, vector.B, got, vector.Value)
		}
	}
}

func TestVectorsMatch(t *testing.T) {
	var vectors struct {
		Match []struct {
			Minutes *int        `json:"minutes"`
			SameDay bool        `json:"same_day"`
			Last4   bool        `json:"last4"`
			Name    json.Number `json:"name"`
			Score   int         `json:"score"`
		} `json:"match"`
	}
	readVectors(t, &vectors)
	wantCount(t, len(vectors.Match), 5)
	for i, vector := range vectors.Match {
		if got := MatchScore(vector.Minutes, vector.SameDay, vector.Last4, rat(t, vector.Name.String())); got != vector.Score {
			t.Errorf("%d: 점수 %d, 기대 %d", i, got, vector.Score)
		}
	}
}

func TestVectorsBudget(t *testing.T) {
	var vectors struct {
		Budget []struct {
			In struct {
				Budget    int64 `json:"budget"`
				Days      int   `json:"days"`
				Day       int   `json:"day"`
				Variable  int64 `json:"variable"`
				Fixed     int64 `json:"fixed"`
				FixedLeft int64 `json:"fixed_left"`
				PastDaily int64 `json:"past_daily"`
				Months    int   `json:"months"`
			} `json:"in"`
			Out json.RawMessage `json:"out"`
		} `json:"budget"`
	}
	readVectors(t, &vectors)
	wantCount(t, len(vectors.Budget), 3)
	for i, vector := range vectors.Budget {
		in := vector.In
		got, err := ComputeBudget(BudgetInput{
			Budget: in.Budget, Days: in.Days, Day: in.Day, Variable: in.Variable,
			Fixed: in.Fixed, FixedLeft: in.FixedLeft, PastDaily: ratInt(in.PastDaily), Months: in.Months,
		})
		if err != nil {
			t.Fatal(err)
		}
		encoded, err := json.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		var want bytes.Buffer
		if err := json.Compact(&want, vector.Out); err != nil {
			t.Fatal(err)
		}
		if string(encoded) != want.String() {
			t.Errorf("%d: %s, 기대 %s", i, encoded, want.String())
		}
	}
}

func TestVectorsSharesAndSettlement(t *testing.T) {
	var vectors struct {
		Shares []struct {
			Total int64            `json:"total"`
			Bps   map[string]int   `json:"bps"`
			Payer string           `json:"payer"`
			Owed  map[string]int64 `json:"owed"`
		} `json:"shares"`
		Settlement []struct {
			Shared   [][3]json.RawMessage `json:"shared"`
			Personal [][3]json.RawMessage `json:"personal"`
			Out      struct {
				Net    map[string]int64 `json:"net"`
				From   string           `json:"from"`
				Amount int64            `json:"amount"`
			} `json:"out"`
		} `json:"settlement"`
	}
	readVectors(t, &vectors)
	wantCount(t, len(vectors.Shares), 3)
	wantCount(t, len(vectors.Settlement), 1)
	for i, vector := range vectors.Shares {
		got, err := ComputeShares(vector.Total, vector.Bps, vector.Payer)
		if err != nil || !maps.Equal(got, vector.Owed) {
			t.Errorf("%d: %v, %v, 기대 %v", i, got, err, vector.Owed)
		}
	}

	decode := func(raw json.RawMessage, target any) {
		t.Helper()
		if err := json.Unmarshal(raw, target); err != nil {
			t.Fatal(err)
		}
	}
	for i, vector := range vectors.Settlement {
		var shared []SharedExpense
		for _, row := range vector.Shared {
			var expense SharedExpense
			var bps map[string]int
			decode(row[0], &expense.Payer)
			decode(row[1], &expense.Total)
			decode(row[2], &bps)
			var err error
			if expense.Owed, err = ComputeShares(expense.Total, bps, expense.Payer); err != nil {
				t.Fatal(err)
			}
			shared = append(shared, expense)
		}
		var personal []PersonalExpense
		for _, row := range vector.Personal {
			var expense PersonalExpense
			decode(row[0], &expense.Payer)
			decode(row[1], &expense.Beneficiary)
			decode(row[2], &expense.Total)
			personal = append(personal, expense)
		}
		got, err := ComputeSettlement(shared, personal, nil)
		if err != nil {
			t.Fatal(err)
		}
		net := make(map[string]int64)
		for user, person := range got.People {
			net[user] = person.Net
		}
		if !maps.Equal(net, vector.Out.Net) || got.From != vector.Out.From || got.Amount != vector.Out.Amount {
			t.Errorf("%d: %+v, 기대 %+v", i, got, vector.Out)
		}
	}
}

func TestVectorsFX(t *testing.T) {
	var vectors struct {
		FX []struct {
			Minor    int64  `json:"minor"`
			Exponent int    `json:"exponent"`
			Rate     string `json:"rate"`
			FeeBps   int    `json:"fee_bps"`
			JPY      int64  `json:"jpy"`
		} `json:"fx"`
	}
	readVectors(t, &vectors)
	wantCount(t, len(vectors.FX), 3)
	for i, vector := range vectors.FX {
		got, err := ConvertToJPY(vector.Minor, vector.Exponent, vector.Rate, vector.FeeBps)
		if err != nil || got != vector.JPY {
			t.Errorf("%d: %d, %v, 기대 %d", i, got, err, vector.JPY)
		}
		refund, err := ConvertToJPY(-vector.Minor, vector.Exponent, vector.Rate, vector.FeeBps)
		if err != nil || refund != -vector.JPY {
			t.Errorf("%d 환불: %d, %v, 기대 %d", i, refund, err, -vector.JPY)
		}
	}
}

func TestMoneyJSON(t *testing.T) {
	encoded, err := json.Marshal(Money{Minor: 1234, Currency: "USD"})
	if err != nil || string(encoded) != `{"minor":1234,"currency":"USD"}` {
		t.Fatalf("%s, %v", encoded, err)
	}
	var decoded Money
	if err := json.Unmarshal(encoded, &decoded); err != nil || decoded != (Money{Minor: 1234, Currency: "USD"}) {
		t.Fatalf("%v, %v", decoded, err)
	}
	for _, invalid := range []string{
		`{"minor":12.5,"currency":"USD"}`, `{"minor":1e3,"currency":"USD"}`, `{"minor":"1","currency":"USD"}`,
		`{"currency":"USD"}`, `{"minor":1}`, `{"minor":1,"currency":"XXX"}`, `{"minor":9223372036854775808,"currency":"JPY"}`, `null`, `12`,
	} {
		if err := json.Unmarshal([]byte(invalid), &Money{}); !errors.Is(err, ErrValidation) {
			t.Errorf("%s = %v, 기대 ErrValidation", invalid, err)
		}
	}
}

func TestMoneyArithmetic(t *testing.T) {
	yen := func(minor int64) Money { return Money{Minor: minor, Currency: "JPY"} }
	if got, err := yen(1000).Add(yen(-300)); err != nil || got != yen(700) {
		t.Errorf("Add = %v, %v", got.Minor, err)
	}
	if got, err := yen(300).Sub(yen(1000)); err != nil || got != yen(-700) {
		t.Errorf("Sub = %v, %v", got.Minor, err)
	}
	if _, err := yen(1).Add(Money{Minor: 1, Currency: "KRW"}); !errors.Is(err, ErrCurrencyMismatch) {
		t.Errorf("통화가 다른 덧셈 = %v", err)
	}
	if _, err := yen(1).Sub(Money{Minor: 1, Currency: "KRW"}); !errors.Is(err, ErrCurrencyMismatch) {
		t.Errorf("통화가 다른 뺄셈 = %v", err)
	}
	if _, err := yen(math.MaxInt64).Add(yen(1)); !errors.Is(err, ErrOverflow) {
		t.Errorf("덧셈 오버플로 = %v", err)
	}
	if _, err := yen(math.MinInt64).Sub(yen(1)); !errors.Is(err, ErrOverflow) {
		t.Errorf("뺄셈 오버플로 = %v", err)
	}
	if _, err := yen(0).Sub(yen(math.MinInt64)); !errors.Is(err, ErrOverflow) {
		t.Errorf("최솟값의 부호 바꾸기 = %v", err)
	}
	if _, err := NewMoney(1, "ABC"); !errors.Is(err, ErrValidation) {
		t.Errorf("모르는 통화 = %v", err)
	}
	if got := Currencies(); len(got) != 11 || !slices.IsSorted(got) {
		t.Errorf("Currencies() = %v", got)
	}
}

func TestLogsHideMoney(t *testing.T) {
	var out bytes.Buffer
	for _, handler := range []slog.Handler{slog.NewTextHandler(&out, nil), slog.NewJSONHandler(&out, nil)} {
		slog.New(handler).Info("saved", "total", Money{Minor: 987654, Currency: "JPY"})
	}
	if text := out.String(); strings.Contains(text, "987654") || strings.Count(text, "***") != 2 {
		t.Fatalf("로그 = %s", text)
	}
}

func TestConvertToJPY(t *testing.T) {
	tests := []struct {
		name     string
		minor    int64
		exponent int
		rate     string
		fee      int
		want     int64
		err      error
	}{
		{"0.5엔은 올림", 1, 0, "0.5", 0, 1, nil},
		{"0.5엔 환불은 같은 크기", -1, 0, "0.5", 0, -1, nil},
		{"0.5엔 미만은 버림", 1, 0, "0.499999999999999999", 0, 0, nil},
		{"소수 세 자리 통화", 1234, 3, "100", 0, 123, nil},
		{"최솟값", math.MinInt64, 0, "1", 0, math.MinInt64, nil},
		{"오버플로", math.MaxInt64, 0, "1", 1, 0, ErrOverflow},
		{"환율 0", 1, 0, "0", 0, 0, ErrValidation},
		{"음수 환율", 1, 0, "-1", 0, 0, ErrValidation},
		{"분수 환율", 1, 0, "1/3", 0, 0, ErrValidation},
		{"지수 표기", 1, 0, "1e999999999", 0, 0, ErrValidation},
		{"빈 환율", 1, 0, "", 0, 0, ErrValidation},
		{"소수 자리", 1, 4, "1", 0, 0, ErrValidation},
		{"음수 수수료", 1, 0, "1", -1, 0, ErrValidation},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := ConvertToJPY(test.minor, test.exponent, test.rate, test.fee)
			if got != test.want || !errors.Is(err, test.err) {
				t.Fatalf("%d, %v, 기대 %d, %v", got, err, test.want, test.err)
			}
		})
	}

	if got, err := (Money{Minor: 1250, Currency: "USD"}).ToJPY("162.57255", 363); err != nil || got != (Money{Minor: 2106, Currency: "JPY"}) {
		t.Errorf("달러 = %+v, %v", got.Minor, err)
	}
	if got, err := (Money{Minor: 500, Currency: "JPY"}).ToJPY("", 363); err != nil || got.Minor != 500 {
		t.Errorf("엔은 환산하지 않음: %d, %v", got.Minor, err)
	}
	if got, err := ConvertPointsToJPY(333, "0.75"); err != nil || got != 250 {
		t.Errorf("포인트 = %d, %v", got, err)
	}
}

// docs/04.md 「거래 저장 방식」의 예시이다.
func TestCheckBalance(t *testing.T) {
	tests := []struct {
		name            string
		entries, splits []int64
		err             error
	}{
		{"카드로 식비", []int64{-1000}, []int64{1000}, nil},
		{"카드와 포인트", []int64{-900, -100}, []int64{1000}, nil},
		{"월급", []int64{300000}, []int64{-300000}, nil},
		{"카드 대금 출금", []int64{-50000, 50000}, nil, nil},
		{"교통카드 충전", []int64{-3000, 3000}, nil, nil},
		{"환불", []int64{1000}, []int64{-1000}, nil},
		{"현금 인출 수수료", []int64{-10110, 10000}, []int64{110}, nil},
		{"지갑 잔액 부족", []int64{-500}, []int64{500}, nil},
		{"원화 카드 결제", []int64{-6038}, []int64{6038}, nil},
		{"1엔 모자람", []int64{-1000}, []int64{999}, ErrUnbalanced},
		{"환불 부호 오류", []int64{1000}, []int64{1000}, ErrUnbalanced},
		{"더하면 0으로 돌아가는 오버플로", []int64{math.MaxInt64, math.MaxInt64}, []int64{2}, ErrUnbalanced},
		{"범위를 넘었다가 0", []int64{math.MinInt64, math.MinInt64}, []int64{math.MaxInt64, math.MaxInt64, 2}, nil},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := CheckBalance(test.entries, test.splits); !errors.Is(err, test.err) {
				t.Fatalf("%v, 기대 %v", err, test.err)
			}
		})
	}
}

func TestAllocate(t *testing.T) {
	tests := []struct {
		name    string
		total   int64
		weights []int64
		want    []int64
	}{
		{"남는 1엔은 큰 쪽", 100, []int64{1, 2}, []int64{33, 67}},
		{"같으면 앞쪽", 101, []int64{1, 1}, []int64{51, 50}},
		{"환불은 부호만 반대", -101, []int64{1, 1}, []int64{-51, -50}},
		{"음수 비율", -100, []int64{-1, -2}, []int64{-33, -67}},
		{"반품이 섞인 품목", 900, []int64{1100, -100}, []int64{990, -90}},
		{"큰 금액", math.MaxInt64, []int64{math.MaxInt64, math.MaxInt64}, []int64{math.MaxInt64/2 + 1, math.MaxInt64 / 2}},
		{"비율과 금액이 모두 0", 0, []int64{0, 0}, []int64{0, 0}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := Allocate(test.total, test.weights)
			if err != nil || !slices.Equal(got, test.want) {
				t.Fatalf("%v, %v, 기대 %v", got, err, test.want)
			}
		})
	}
	for _, weights := range [][]int64{nil, {0}, {1, -1}} {
		if _, err := Allocate(1, weights); !errors.Is(err, ErrValidation) {
			t.Errorf("Allocate(1, %v) = %v", weights, err)
		}
	}
}

func TestSplitByCategory(t *testing.T) {
	const food, living, alcohol = "food.grocery", "living", "food.alcohol"
	tests := []struct {
		name  string
		items []CategoryAmount
		total int64
		want  []CategoryAmount
	}{
		{"분류 하나", []CategoryAmount{{food, 300}, {food, 700}}, 1080, []CategoryAmount{{food, 1080}}},
		{"전체 할인", []CategoryAmount{{food, 700}, {living, 300}}, 899, []CategoryAmount{{food, 630}, {living, 269}}},
		{"외세", []CategoryAmount{{living, 301}, {food, 700}}, 1101, []CategoryAmount{{food, 770}, {living, 331}}},
		{"5% 미만은 합침", []CategoryAmount{{food, 951}, {living, 49}}, 1000, []CategoryAmount{{food, 1000}}},
		{"정확히 5%는 그대로", []CategoryAmount{{food, 950}, {living, 50}}, 1000, []CategoryAmount{{food, 950}, {living, 50}}},
		{"세 분류는 5% 미만도 그대로", []CategoryAmount{{food, 900}, {living, 90}, {alcohol, 10}}, 1000, []CategoryAmount{{food, 900}, {living, 90}, {alcohol, 10}}},
		{"환불", []CategoryAmount{{food, 700}, {living, 300}}, -899, []CategoryAmount{{food, -630}, {living, -269}}},
		{"환불도 5% 미만은 합침", []CategoryAmount{{food, -951}, {living, -49}}, -1000, []CategoryAmount{{food, -1000}}},
		{"0엔 품목", []CategoryAmount{{food, 500}, {living, 500}, {alcohol, 0}}, 1000, []CategoryAmount{{food, 500}, {living, 500}}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			for range 20 { // 맵의 순서가 결과를 바꾸지 않는지 확인
				got, err := SplitByCategory(test.items, test.total)
				if err != nil || !slices.Equal(got, test.want) {
					t.Fatalf("%v, %v, 기대 %v", got, err, test.want)
				}
			}
		})
	}
	if _, err := SplitByCategory(nil, 100); !errors.Is(err, ErrValidation) {
		t.Errorf("품목 없음 = %v", err)
	}
	if _, err := SplitByCategory([]CategoryAmount{{"", 1}}, 1); !errors.Is(err, ErrValidation) {
		t.Errorf("분류 없음 = %v", err)
	}
}

func TestResolveShareBps(t *testing.T) {
	users := []string{"b", "a"}
	tests := []struct {
		name   string
		mode   ShareMode
		income map[string]int64
		custom map[string]int
		want   map[string]int
	}{
		{"반반", ShareEqual, nil, nil, map[string]int{"a": 5000, "b": 5000}},
		{"소득 비례", ShareIncome, map[string]int64{"a": 500000, "b": 300000}, nil, map[string]int{"a": 6250, "b": 3750}},
		{"나누어떨어지지 않는 소득", ShareIncome, map[string]int64{"a": 1, "b": 2}, nil, map[string]int{"a": 3333, "b": 6667}},
		{"한 사람만 소득", ShareIncome, map[string]int64{"a": 1}, nil, map[string]int{"a": 10000, "b": 0}},
		{"직접 지정", ShareCustom, nil, map[string]int{"a": 7000, "b": 3000}, map[string]int{"a": 7000, "b": 3000}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := ResolveShareBps(test.mode, users, test.income, test.custom)
			if err != nil || !maps.Equal(got, test.want) {
				t.Fatalf("%v, %v, 기대 %v", got, err, test.want)
			}
		})
	}
	for name, call := range map[string]func() (map[string]int, error){
		"소득 없음": func() (map[string]int, error) { return ResolveShareBps(ShareIncome, users, nil, nil) },
		"음수 소득": func() (map[string]int, error) {
			return ResolveShareBps(ShareIncome, users, map[string]int64{"a": -1, "b": 2}, nil)
		},
		"합이 다름": func() (map[string]int, error) {
			return ResolveShareBps(ShareCustom, users, nil, map[string]int{"a": 5000, "b": 4999})
		},
		"모르는 사람": func() (map[string]int, error) {
			return ResolveShareBps(ShareCustom, users, nil, map[string]int{"a": 10000, "c": 0})
		},
		"모르는 방식":  func() (map[string]int, error) { return ResolveShareBps("half", users, nil, nil) },
		"같은 사람 둘": func() (map[string]int, error) { return ResolveShareBps(ShareEqual, []string{"a", "a"}, nil, nil) },
	} {
		if _, err := call(); !errors.Is(err, ErrValidation) {
			t.Errorf("%s = %v", name, err)
		}
	}
}

func TestComputeSharesEdges(t *testing.T) {
	half := map[string]int{"A": 5000, "B": 5000}
	for _, total := range []int64{0, 1, 1001, math.MaxInt64} {
		paid, err := ComputeShares(total, half, "A")
		if err != nil {
			t.Fatal(err)
		}
		refund, err := ComputeShares(-total, half, "A")
		if err != nil {
			t.Fatal(err)
		}
		if paid["A"]-total+paid["B"] != 0 || paid["A"]+refund["A"] != 0 || paid["B"]+refund["B"] != 0 {
			t.Errorf("%d: 지출 %v, 환불 %v", total, paid, refund)
		}
	}
	for name, bps := range map[string]map[string]int{
		"합이 다름":    {"A": 5000, "B": 5001},
		"음수":       {"A": -1, "B": 10001},
		"낸 사람이 빠짐": {"B": 10000},
	} {
		if _, err := ComputeShares(100, bps, "A"); !errors.Is(err, ErrValidation) {
			t.Errorf("%s = %v", name, err)
		}
	}
}

func TestComputeSettlement(t *testing.T) {
	shared := []SharedExpense{
		{Payer: "A", Total: 120000, Owed: map[string]int64{"A": 60000, "B": 60000}},
		{Payer: "B", Total: 80000, Owed: map[string]int64{"A": 40000, "B": 40000}},
	}
	personal := []PersonalExpense{{Payer: "A", Beneficiary: "B", Total: 3000}}

	got, err := ComputeSettlement(shared, personal, []SettlementTransfer{{From: "B", To: "A", Amount: 10000}})
	if err != nil {
		t.Fatal(err)
	}
	if want := (SettlementPerson{Paid: 123000, Owed: 100000, Adjusted: -10000, Net: 13000}); got.People["A"] != want {
		t.Errorf("A = %+v, 기대 %+v", got.People["A"], want)
	}
	if got.From != "B" || got.To != "A" || got.Amount != 13000 {
		t.Errorf("일부 정산 뒤 = %+v", got)
	}

	got, err = ComputeSettlement(shared, personal, []SettlementTransfer{{From: "B", To: "A", Amount: 23000}})
	if err != nil || got.From != "" || got.To != "" || got.Amount != 0 {
		t.Errorf("정산 완료 = %+v, %v", got, err)
	}

	refund := append(slices.Clone(shared), SharedExpense{Payer: "A", Total: -120000, Owed: map[string]int64{"A": -60000, "B": -60000}})
	got, err = ComputeSettlement(refund, nil, nil)
	if err != nil || got.From != "A" || got.To != "B" || got.Amount != 40000 {
		t.Errorf("환불 뒤 = %+v, %v", got, err)
	}

	for name, expenses := range map[string][]SharedExpense{
		"부담액의 합이 다름": {{Payer: "A", Total: 100, Owed: map[string]int64{"A": 50, "B": 49}}},
		"낸 사람 없음":    {{Total: 100, Owed: map[string]int64{"A": 50, "B": 50}}},
		"세 사람":       {{Payer: "A", Total: 100, Owed: map[string]int64{"B": 50, "C": 50}}},
	} {
		if _, err := ComputeSettlement(expenses, nil, nil); !errors.Is(err, ErrValidation) {
			t.Errorf("%s = %v", name, err)
		}
	}
	huge := PersonalExpense{Payer: "A", Beneficiary: "B", Total: math.MaxInt64}
	if _, err := ComputeSettlement(nil, []PersonalExpense{huge, huge}, nil); !errors.Is(err, ErrOverflow) {
		t.Errorf("오버플로 = %v", err)
	}
}

func TestComputeBudgetEdges(t *testing.T) {
	last, err := ComputeBudget(BudgetInput{Budget: 100, Days: 30, Day: 30, Variable: 120, Months: 3})
	if err != nil || last.AllowanceNextDay != nil || last.Remaining != -20 || last.Over != 20 || *last.OverDay != 30 {
		t.Errorf("마지막 날 초과 = %+v, %v", last, err)
	}
	within, err := ComputeBudget(BudgetInput{Budget: 1000, Days: 30, Day: 10, Months: 3})
	if err != nil || within.OverDay != nil || within.Over != 0 || within.Forecast != 0 || *within.AllowanceNextDay != 50 {
		t.Errorf("지출 없음 = %+v, %v", within, err)
	}
	// 하루 중앙값이 반값이어도 중간에 반올림하지 않는다. 0.5 × 2.5 + 0.5 × 0.5 = 1.5, 예상 10 + 1.5 × 4 = 16.
	half, err := ComputeBudget(BudgetInput{Budget: 100, Days: 8, Day: 4, Variable: 10, PastDaily: big.NewRat(1, 2), Months: 1})
	if err != nil || half.PacePerDay != 2 || half.Forecast != 16 {
		t.Errorf("유리수 속도 = %+v, %v", half, err)
	}
	for _, invalid := range []BudgetInput{
		{Days: 30}, {Days: 30, Day: 31}, {Day: 1}, {Budget: -1, Days: 30, Day: 1},
	} {
		if _, err := ComputeBudget(invalid); !errors.Is(err, ErrValidation) {
			t.Errorf("%+v = %v", invalid, err)
		}
	}
	if _, err := ComputeBudget(BudgetInput{Days: 30, Day: 1, Variable: math.MaxInt64}); !errors.Is(err, ErrOverflow) {
		t.Errorf("오버플로 = %v", err)
	}

	// 다음 날의 하루 권장액은 오늘의 결과와 같다.
	if got, err := AllowanceToday(60000, 30, 16); err != nil || got != 4000 {
		t.Errorf("AllowanceToday = %d, %v", got, err)
	}
	if got, err := AllowanceToday(-1, 30, 30); err != nil || got != 0 {
		t.Errorf("초과한 날 = %d, %v", got, err)
	}
}

func TestTripBudget(t *testing.T) {
	today, err := ComputeTripToday(100000, 30000, 20000, 4000, 3)
	if err != nil || today != (TripToday{Allowance: 16666, Left: 12666}) {
		t.Errorf("여행 중 = %+v, %v", today, err)
	}
	over, err := ComputeTripToday(10000, 10001, 0, 500, 2)
	if err != nil || over != (TripToday{Allowance: -1, Left: -501}) {
		t.Errorf("초과 = %+v, %v", over, err)
	}
	if _, err := ComputeTripToday(1, 0, 0, 0, 0); !errors.Is(err, ErrValidation) {
		t.Errorf("남은 날 0 = %v", err)
	}

	draft, err := ComputeTripDraft(50000, 3, map[string]*big.Rat{
		"food.eatout": Median([]int64{4000, 5001}), "travel.activity": Median([]int64{1000}), "souvenir": Median(nil),
	})
	// 50000 + (4500.5 + 1000) × 3 = 66501.5
	if err != nil || draft.Total != 66502 || !maps.Equal(draft.Daily, map[string]int64{"food.eatout": 4501, "travel.activity": 1000}) {
		t.Errorf("초안 = %+v, %v", draft, err)
	}
	if first, err := ComputeTripDraft(50000, 3, nil); err != nil || first.Total != 50000 || len(first.Daily) != 0 {
		t.Errorf("첫 여행 = %+v, %v", first, err)
	}
}

func TestOneOff(t *testing.T) {
	median := Median([]int64{900, 1200, 1000})
	if IsOneOff(10000, median) || !IsOneOff(10001, median) {
		t.Error("중앙값의 10배를 넘어야 일회성 지출이다")
	}
	if IsOneOff(1_000_000, Median(nil)) || IsOneOff(1, new(big.Rat)) {
		t.Error("비교할 자료가 없으면 일회성 지출이 아니다")
	}
}

func TestNFKC(t *testing.T) {
	tests := map[string]string{
		"ABC abc":            "ABC abc",
		"ｶﾞｽﾞﾊﾟﾝ":            "ガズパン",
		"か\u3099":            "が",
		"ＡＢＣ１２３　（株）":         "ABC123 (株)",
		"㍿㈱㌔㎏㎖№①":            "株式会社(株)キロkgmlNo1",
		"\u1112\u1161\u11ab": "한",
		"\ud558\u11ab":       "한",
		"ﾊﾝ":                 "ハン",
		"\uf9ff":             "\u523a",
		"e\u0323\u0302":      "\u1ec7", // 결합 문자의 순서
		"e\u0302\u0323":      "\u1ec7",
		"a\u0315\u0300":      "\u00e0\u0315",
		"\u0958":             "\u0915\u093c", // 합성 제외 문자
		"ー－−":                "ー-\u2212",
	}
	for input, want := range tests {
		if got := nfkc(input); got != want {
			t.Errorf("nfkc(%+q) = %+q, 기대 %+q", input, got, want)
		}
		if again := nfkc(want); again != want {
			t.Errorf("다시 정규화한 %+q = %+q", want, again)
		}
	}
	if !utf8.ValidString(nfkc("가\xff나")) {
		t.Error("잘못된 UTF-8이 남아 있다")
	}
}

func TestNormalizeMerchantKeepsLongVowel(t *testing.T) {
	for input, want := range map[string]string{
		"コーヒー・ルノアール":   "コーヒールノアール",
		"ｺｰﾋｰ":         "コーヒー",
		"㍿ ＬＡＷＳＯＮ":     "lawson",
		"유한회사 A-B_c/D": "abcd",
		"":             "",
		"  \u3000\t\n": "",
	} {
		if got := NormalizeMerchant(input); got != want {
			t.Errorf("NormalizeMerchant(%q) = %q, 기대 %q", input, got, want)
		}
	}
}

func TestExtractSize(t *testing.T) {
	tests := []struct {
		name, rest, value, unit string
	}{
		{"明治おいしい牛乳900ml", "明治おいしい牛乳", "900", "ml"},
		{"ｺｶｺｰﾗ 1.5L", "コカコーラ", "1500", "ml"},
		{"新潟米 5㎏", "新潟米", "5000", "g"},
		{"生수 500ml×6", "生수", "3000", "ml"},
		{"맥주 500ML*4캔", "맥주 캔", "2000", "ml"},
		{"たまご10個入り", "たまご", "10", "ea"},
		{"卵 10個 600g", "卵 10個", "600", "g"},
		{"물티슈 3개", "물티슈", "3", "ea"},
		{"캔디 12EA", "캔디", "12", "ea"},
		{"業務用小麦粉 1,000g", "業務用小麦粉", "1000", "g"},
		{"糖質0g ビール 350ml", "糖質0g ビール", "350", "ml"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, ok := ExtractSize(test.name)
			if !ok || got.Name != test.rest || got.Unit != test.unit || got.Value.Cmp(rat(t, test.value)) != 0 {
				t.Fatalf("%q %v %s, %t, 기대 %q %s %s", got.Name, got.Value, got.Unit, ok, test.rest, test.value, test.unit)
			}
		})
	}
	for _, name := range []string{"おにぎり鮭", "5 lemons", "ビタミン500mg", "糖質0g", "1234567g", ""} {
		if got, ok := ExtractSize(name); ok {
			t.Errorf("%q = %v %s, 용량이 없어야 한다", name, got.Value, got.Unit)
		}
	}
}

func TestMatchScoreRounding(t *testing.T) {
	// 기준 구현과 같이 0.5점은 짝수 쪽으로 반올림한다.
	for name, want := range map[string]int{"0.25": 52, "0.35": 54, "1": 60, "0.249": 52, "0.251": 53} {
		if got := MatchScore(nil, false, false, rat(t, name)); got != want {
			t.Errorf("유사도 %s = %d, 기대 %d", name, got, want)
		}
	}
	before := -8
	if got := MatchScore(&before, true, false, nil); got != 65 {
		t.Errorf("8분 앞선 결제 = %d, 기대 65", got)
	}
}

func TestDecideMatch(t *testing.T) {
	tests := []struct {
		name       string
		candidates []MatchCandidate
		repeated   bool
		link       string
		review     []string
	}{
		{"후보 없음", nil, false, "", nil},
		{"80점 하나", []MatchCandidate{{"a", 80}}, false, "a", nil},
		{"15점 차이", []MatchCandidate{{"b", 65}, {"a", 80}}, false, "a", nil},
		{"14점 차이", []MatchCandidate{{"b", 66}, {"a", 80}}, false, "", []string{"a", "b"}},
		{"같은 금액이 반복됨", []MatchCandidate{{"a", 99}}, true, "", []string{"a"}},
		{"79점과 60점", []MatchCandidate{{"a", 79}, {"b", 60}, {"c", 59}}, false, "", []string{"a", "b"}},
		{"59점", []MatchCandidate{{"a", 59}}, false, "", nil},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := DecideMatch(test.candidates, test.repeated)
			var link string
			if got.Link != nil {
				link = got.Link.ID
			}
			var review []string
			for _, candidate := range got.Review {
				review = append(review, candidate.ID)
			}
			if link != test.link || !slices.Equal(review, test.review) {
				t.Fatalf("연결 %q, 확인 %v, 기대 %q, %v", link, review, test.link, test.review)
			}
		})
	}

	at := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	if !HasRepeatedPayment([]time.Time{at.Add(10 * time.Minute), at.Add(time.Hour), at}) {
		t.Error("10분 간격은 반복이다")
	}
	if HasRepeatedPayment([]time.Time{at, at.Add(10*time.Minute + time.Second)}) || HasRepeatedPayment([]time.Time{at}) {
		t.Error("10분을 넘거나 한 건이면 반복이 아니다")
	}
}
