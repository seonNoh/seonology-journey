// Package hotpepper는 일본 음식점의 예산과 쉬는 날을 Hot Pepper에서 읽는다.
//
// 결과는 24시간만 보관하며 화면에는 출처 문구를 함께 표시한다.
package hotpepper

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	shared "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/place"
)

const (
	Provider    = "hotpepper"
	Attribution = "Powered by ホットペッパーグルメ Webサービス"

	shopTTL       = 24 * time.Hour
	rangeWithin   = "1" // 300m
	maxShops      = "100"
	minSimilarity = .6
)

type Config struct {
	HTTP   shared.HTTP
	APIKey string
}

func (cfg Config) Validate() error {
	if cfg.APIKey == "" || cfg.HTTP.BaseURL != "" && !shared.HTTPURL(cfg.HTTP.BaseURL) {
		return shared.ErrNotConfigured
	}
	return nil
}

// Adapter는 places.HotPepper를 구현한다.
type Adapter struct {
	cfg   Config
	cache shared.Cache
}

var _ places.HotPepper = (*Adapter)(nil)

func New(cfg Config, cache shared.Cache) (*Adapter, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	cfg.HTTP = cfg.HTTP.WithDefault("https://webservice.recruit.co.jp")
	return &Adapter{cfg, cache}, nil
}

type shop struct {
	Name   string
	Budget struct{ Name, Average string }
	Open   string
	Close  string
	URLs   struct{ PC string }
}

// FindShop은 300m 안에서 이름이 가장 비슷한 가게를 찾는다. 찾지 못한 결과도 24시간 보관해 다시 묻지 않는다.
func (a *Adapter) FindShop(ctx context.Context, query places.HotPepperQuery) (*places.HotPepperShop, error) {
	if strings.TrimSpace(query.Name) == "" || !query.At.Valid() {
		return nil, domain.ErrValidation
	}
	return shared.Cached(ctx, a.cache, Provider, "shop", query, shopTTL, func() (*places.HotPepperShop, error) {
		shops, err := a.search(ctx, query.At)
		if err != nil {
			return nil, err
		}
		var found *shop
		best := minSimilarity
		for i, candidate := range shops {
			if !shared.HTTPURL(withoutQuery(candidate.URLs.PC)) {
				continue
			}
			if similarity := place.NameSimilarity(query.Name, candidate.Name); similarity >= best && (found == nil || similarity > best) {
				found, best = &shops[i], similarity
			}
		}
		if found == nil {
			return nil, nil
		}
		return &places.HotPepperShop{Budget: shared.Text(found.Budget.Name), BudgetAverage: shared.Text(found.Budget.Average),
			ClosedDays: shared.Text(found.Close), OpeningHours: shared.Text(found.Open), URL: found.URLs.PC, Attribution: Attribution}, nil
	})
}

// withoutQuery는 주소의 형식을 확인할 때 쓴다. 가게 주소에는 추적 값이 붙어 온다.
func withoutQuery(value string) string {
	base, _, _ := strings.Cut(value, "?")
	return base
}

// search는 오류도 HTTP 200으로 오므로 본문의 error를 먼저 확인한다.
func (a *Adapter) search(ctx context.Context, at domain.Point) ([]shop, error) {
	query := url.Values{"key": {a.cfg.APIKey}, "format": {"json"}, "range": {rangeWithin}, "count": {maxShops},
		"lat": {strconv.FormatFloat(at.Lat, 'f', 6, 64)}, "lng": {strconv.FormatFloat(at.Lng, 'f', 6, 64)}}
	var out struct {
		Results *struct {
			Error []struct{ Code int }
			Shop  []shop
		}
	}
	if err := a.cfg.HTTP.Request(ctx, http.MethodGet, "/hotpepper/gourmet/v1/", query, nil, nil, &out); err != nil {
		return nil, err
	}
	if out.Results == nil {
		return nil, shared.ErrUnavailable
	}
	if len(out.Results.Error) > 0 {
		switch out.Results.Error[0].Code {
		case 2000: // 키 인증
			return nil, shared.ErrNotConfigured
		case 3000: // 요청 값
			return nil, domain.ErrValidation
		}
		return nil, shared.ErrUnavailable
	}
	return out.Results.Shop, nil
}
