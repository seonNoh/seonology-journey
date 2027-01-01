package fx

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

func serve(t *testing.T, status int, body string) (Frankfurter, *http.Request) {
	t.Helper()
	seen := new(http.Request)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*seen = *r
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(server.Close)
	return NewFrankfurter(provider.HTTP{BaseURL: server.URL, Client: server.Client(), Timeout: time.Second}), seen
}

func TestRates(t *testing.T) {
	// 2026-12-20은 일요일이라 실제 응답도 직전 고시일인 18일부터 온다.
	client, seen := serve(t, http.StatusOK, `[{"date":"2026-12-18","base":"JPY","quote":"KRW","rate":8.3285},
		{"date":"2026-12-18","base":"JPY","quote":"USD","rate":0.0061919},{"date":"2026-12-18","base":"JPY","quote":"JPY","rate":1.0},
		{"date":"2026-12-21","base":"JPY","quote":"KRW","rate":8.2492}]`)
	rates, err := client.Rates(t.Context(), time.Date(2026, 12, 20, 15, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	want := []application.FXRate{
		{Date: day, Base: "JPY", Quote: "KRW", Source: "ecb", Rate: "8.3285"},
		{Date: day, Base: "JPY", Quote: "USD", Source: "ecb", Rate: "0.0061919"},
		{Date: day.AddDate(0, 0, 3), Base: "JPY", Quote: "KRW", Source: "ecb", Rate: "8.2492"},
	}
	if len(rates) != len(want) {
		t.Fatalf("rates = %+v", rates)
	}
	for i := range want {
		if rates[i] != want[i] {
			t.Errorf("rate %d = %+v, want %+v", i, rates[i], want[i])
		}
	}
	query := seen.URL.Query()
	if seen.URL.Path != "/v2/rates" || query.Get("base") != "JPY" || query.Get("quotes") != "AUD,EUR,GBP,HKD,KRW,SGD,THB,USD" || query.Get("providers") != "ecb" || query.Get("from") != "2026-12-20" {
		t.Fatalf("request = %s", seen.URL)
	}
}

// 2026-12-24의 실제 응답이다. 가계부의 통화 가운데 유럽중앙은행이 고시하는 8개가 모두 있다.
func TestRatesOfAllQuotes(t *testing.T) {
	client, _ := serve(t, http.StatusOK, `[{"date":"2026-12-24","base":"JPY","quote":"AUD","rate":0.0094752},
		{"date":"2026-12-24","base":"JPY","quote":"EUR","rate":0.0057733},{"date":"2026-12-24","base":"JPY","quote":"GBP","rate":0.0048333},
		{"date":"2026-12-24","base":"JPY","quote":"HKD","rate":0.048395},{"date":"2026-12-24","base":"JPY","quote":"KRW","rate":8.2416},
		{"date":"2026-12-24","base":"JPY","quote":"SGD","rate":0.0080215},{"date":"2026-12-24","base":"JPY","quote":"THB","rate":0.20938},
		{"date":"2026-12-24","base":"JPY","quote":"USD","rate":6.1746e-3}]`)
	rates, err := client.Rates(t.Context(), time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC))
	if err != nil || len(rates) != len(quotes) {
		t.Fatalf("rates = %+v, %v", rates, err)
	}
	for i, quote := range quotes {
		if rates[i].Quote != quote {
			t.Errorf("rate %d = %s, want %s", i, rates[i].Quote, quote)
		}
	}
}

func TestRatesFailures(t *testing.T) {
	for _, sample := range []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{"서버 오류", http.StatusBadGateway, "", domain.ErrProviderUnavailable},
		{"잘못된 요청", http.StatusUnprocessableEntity, `{"status":422,"message":"invalid currency: ZZZ"}`, domain.ErrProviderUnavailable},
		{"호출 한도", http.StatusTooManyRequests, "", domain.ErrRateLimited},
		{"JSON이 아님", http.StatusOK, "<html>", domain.ErrProviderUnavailable},
		{"다른 형식", http.StatusOK, `{"base":"JPY","rates":{"KRW":8.1}}`, domain.ErrProviderUnavailable},
		{"빈 목록", http.StatusOK, "[]", domain.ErrProviderUnavailable},
		{"날짜 오류", http.StatusOK, `[{"date":"12/29","base":"JPY","quote":"KRW","rate":8.1}]`, domain.ErrProviderUnavailable},
		{"0인 환율", http.StatusOK, `[{"date":"2026-12-29","base":"JPY","quote":"KRW","rate":0}]`, domain.ErrProviderUnavailable},
		{"지수가 큰 환율", http.StatusOK, `[{"date":"2026-12-29","base":"JPY","quote":"KRW","rate":1e999999999}]`, domain.ErrProviderUnavailable},
		{"고시하지 않는 통화", http.StatusOK, `[{"date":"2026-12-29","base":"JPY","quote":"TWD","rate":0.2}]`, domain.ErrProviderUnavailable},
		{"환율 없음", http.StatusOK, `[{"date":"2026-12-29","base":"JPY","quote":"KRW"}]`, domain.ErrProviderUnavailable},
		{"다른 기준 통화", http.StatusOK, `[{"date":"2026-12-29","base":"EUR","quote":"KRW","rate":1500}]`, domain.ErrProviderUnavailable},
		{"일부만 잘못됨", http.StatusOK, `[{"date":"2026-12-29","base":"JPY","quote":"KRW","rate":8.1},{"date":"2026-12-29","base":"JPY","quote":"USD","rate":-1}]`, domain.ErrProviderUnavailable},
	} {
		t.Run(sample.name, func(t *testing.T) {
			client, _ := serve(t, sample.status, sample.body)
			if rates, err := client.Rates(t.Context(), time.Now()); !errors.Is(err, sample.want) || rates != nil {
				t.Fatalf("rates = %v, %v", rates, err)
			}
		})
	}
	client, _ := serve(t, http.StatusOK, "[]")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := client.Rates(ctx, time.Now()); !errors.Is(err, domain.ErrProviderUnavailable) {
		t.Fatalf("canceled = %v", err)
	}
}
