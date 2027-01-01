package hotpepper

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	shared "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider/providertest"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

var query = places.HotPepperQuery{Name: "スープカレー ガラク", At: domain.Point{Lat: 43.0553, Lng: 141.3553}}

func adapter(t *testing.T, cache shared.Cache, body func() string) (*Adapter, *atomic.Int32) {
	t.Helper()
	calls := new(atomic.Int32)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		q := r.URL.Query()
		if r.URL.Path != "/hotpepper/gourmet/v1/" || q.Get("key") != "secret-key" || q.Get("range") != "1" || q.Get("lat") != "43.055300" || q.Get("format") != "json" {
			t.Error("요청 값이 다름")
		}
		_, _ = w.Write([]byte(body())) // 오류도 항상 200이다
	}))
	t.Cleanup(server.Close)
	a, err := New(Config{HTTP: shared.HTTP{BaseURL: server.URL}, APIKey: "secret-key"}, cache)
	if err != nil {
		t.Fatal(err)
	}
	return a, calls
}

func TestFindShopForOneDay(t *testing.T) {
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	a, calls := adapter(t, shared.Cache{Repository: &providertest.Repository{}, Now: func() time.Time { return now }}, func() string {
		return `{"results":{"shop":[{"name":"居酒屋 北海道","urls":{"pc":"https://www.hotpepper.jp/strJ1/"}},
			{"name":"ｽｰﾌﾟｶﾚｰ ガラク","budget":{"code":"B001","name":"1001～1500円","average":"1200円"},"open":"月～日: 11:30～15:30","close":"不定休","urls":{"pc":"https://www.hotpepper.jp/strJ2/?vos=nhppalsa000016"}},
			{"name":"スープカレー ガラク","urls":{"pc":"javascript:alert(1)"}}]}}`
	})
	for range 2 {
		shop, err := a.FindShop(t.Context(), query)
		if err != nil || shop == nil || *shop.Budget != "1001～1500円" || *shop.BudgetAverage != "1200円" || *shop.ClosedDays != "不定休" ||
			!strings.Contains(shop.URL, "strJ2") || shop.Attribution != Attribution {
			t.Fatal(err, shop == nil)
		}
	}
	if calls.Load() != 1 {
		t.Error("24시간 안에 다시 물음")
	}
	now = now.Add(24 * time.Hour)
	if _, err := a.FindShop(t.Context(), query); err != nil || calls.Load() != 2 {
		t.Error("24시간이 지나도 다시 묻지 않음", err)
	}
}

func TestMissingShopIsCached(t *testing.T) {
	a, calls := adapter(t, shared.Cache{Repository: &providertest.Repository{}}, func() string {
		return `{"results":{"shop":[{"name":"別の店","urls":{"pc":"https://www.hotpepper.jp/"}}]}}`
	})
	for range 2 {
		if shop, err := a.FindShop(t.Context(), query); err != nil || shop != nil {
			t.Fatal(err)
		}
	}
	if calls.Load() != 1 {
		t.Error("찾지 못한 가게를 다시 물음")
	}
}

// 오류는 HTTP 200으로 오며 보관하지 않는다. 오류 문장에 키가 남지 않는다.
func TestErrorsInsideOK(t *testing.T) {
	repository := &providertest.Repository{}
	for body, want := range map[string]error{
		`{"results":{"error":[{"code":1000,"message":"障害"}]}}`:                shared.ErrUnavailable,
		`{"results":{"error":[{"code":2000,"message":"APIキーが正しくありません"}]}}`:    shared.ErrNotConfigured,
		`{"results":{"error":[{"code":3000,"message":"パラメータ不正"}],"shop":[]}}`: domain.ErrValidation,
		`{}`: shared.ErrUnavailable, `<html>`: shared.ErrUnavailable,
	} {
		a, _ := adapter(t, shared.Cache{Repository: repository}, func() string { return body })
		if _, err := a.FindShop(t.Context(), query); !errors.Is(err, want) || strings.Contains(err.Error(), "secret-key") {
			t.Errorf("%s: %v", body, err)
		}
	}
	if len(repository.Entries()) != 0 {
		t.Error("오류를 보관함")
	}
}

func TestInputs(t *testing.T) {
	if _, err := New(Config{}, shared.Cache{}); !errors.Is(err, shared.ErrNotConfigured) {
		t.Error(err)
	}
	a, calls := adapter(t, shared.Cache{}, func() string { return "" })
	if _, err := a.FindShop(t.Context(), places.HotPepperQuery{Name: " ", At: query.At}); !errors.Is(err, domain.ErrValidation) || calls.Load() != 0 {
		t.Error("이름 없이 물음", err)
	}
}
