package transit

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	shared "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const ODPTSource = "公共交通オープンデータセンター"
const ODPTLicenseCCBY = "https://creativecommons.org/licenses/by/4.0/"
const odptOperatorPrefix = "odpt.Operator:"

type OdptRealtimeConfig struct {
	HTTP                                       shared.HTTP
	PublicBaseURL, ConsumerKey, SupportContact string
}

func (cfg OdptRealtimeConfig) Validate() error {
	if cfg.SupportContact == "" {
		return ErrNotConfigured
	}
	for _, endpoint := range []string{cfg.HTTP.BaseURL, cfg.PublicBaseURL} {
		if endpoint == "" {
			continue
		}
		u, err := url.Parse(endpoint)
		if err != nil || !shared.HTTPURL(endpoint) || strings.EqualFold(u.Hostname(), "api-challenge.odpt.org") {
			return ErrNotConfigured
		}
	}
	return nil
}

type OdptRealtimeAdapter struct {
	cfg    OdptRealtimeConfig
	public shared.HTTP
	cache  shared.Cache
}

func NewOdptRealtimeAdapter(cfg OdptRealtimeConfig, cache shared.Cache) (*OdptRealtimeAdapter, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	pub := cfg.HTTP
	pub.BaseURL = cfg.PublicBaseURL
	return &OdptRealtimeAdapter{cfg: OdptRealtimeConfig{HTTP: cfg.HTTP.WithDefault("https://api.odpt.org/api/v4"), ConsumerKey: cfg.ConsumerKey, SupportContact: cfg.SupportContact},
		public: pub.WithDefault("https://api-public.odpt.org/api/v4"), cache: cache}, nil
}

type RealtimeWithAttribution struct {
	ports.RealtimeStatus
	Source, Attribution, LicenseURL, Disclaimer, SupportContact string
	GeneratedAt, ValidUntil                                     time.Time
	RefreshEvery                                                time.Duration
	Operator, Railway                                           string
	DelaySeconds                                                *int
}

type odptResponse struct {
	Date      time.Time         `json:"dc:date"`
	Valid     time.Time         `json:"dct:valid"`
	Frequency int               `json:"odpt:frequency"`
	Operator  string            `json:"odpt:operator"`
	Railway   string            `json:"odpt:railway"`
	Number    string            `json:"odpt:trainNumber"`
	Delay     *int              `json:"odpt:delay"`
	Status    map[string]string `json:"odpt:trainInformationStatus"`
	Text      map[string]string `json:"odpt:trainInformationText"`
}

func (a *OdptRealtimeAdapter) GetRealtimeStatus(ctx context.Context, q ports.RealtimeStatusQuery) (ports.RealtimeStatus, error) {
	out, err := a.GetRealtimeWithAttribution(ctx, q)
	return out.RealtimeStatus, err
}

func (a *OdptRealtimeAdapter) GetRealtimeWithAttribution(ctx context.Context, q ports.RealtimeStatusQuery) (RealtimeWithAttribution, error) {
	var empty RealtimeWithAttribution
	if q.CountryCode != domain.CountryJP {
		return empty, shared.ErrUnavailable
	}
	op := strings.TrimPrefix(q.Operator, odptOperatorPrefix)
	switch op {
	case "Toei", "TokyoMetro", "YokohamaMunicipal", "TamaMonorail", "TWR", "MIR":
	default:
		return empty, shared.ErrUnavailable
	}
	httpCfg := a.cfg.HTTP
	params := url.Values{"odpt:operator": {odptOperatorPrefix + op}}
	if q.LineName != "" {
		line := strings.TrimPrefix(q.LineName, "odpt.Railway:")
		if !strings.HasPrefix(line, op+".") {
			line = op + "." + line
		}
		params.Set("odpt:railway", "odpt.Railway:"+line)
	}
	endpoint := "/odpt:TrainInformation"
	if q.TrainOrFlightNo != "" {
		endpoint = "/odpt:Train"
	}
	key := [3]string{endpoint, params.Encode(), q.TrainOrFlightNo}
	if op == "Toei" {
		httpCfg = a.public
	} else {
		if a.cfg.ConsumerKey == "" {
			return empty, ErrNotConfigured
		}
		params.Set("acl:consumerKey", a.cfg.ConsumerKey)
	}
	return shared.CachedUntil(ctx, a.cache, "odpt", "realtime", key, func(status RealtimeWithAttribution, now time.Time) time.Time {
		until := now.Add(3 * time.Minute)
		if !status.ValidUntil.IsZero() && status.ValidUntil.Before(until) {
			until = status.ValidUntil
		}
		if status.RefreshEvery > 0 && now.Add(status.RefreshEvery).Before(until) {
			until = now.Add(status.RefreshEvery)
		}
		return until
	}, func() (RealtimeWithAttribution, error) {
		var raw []odptResponse
		if err := httpCfg.Request(ctx, http.MethodGet, endpoint, params, nil, nil, &raw); err != nil {
			return empty, err
		}
		now := a.cache.Time()
		for _, item := range raw {
			if item.Operator != odptOperatorPrefix+op || item.Date.IsZero() || (!item.Valid.IsZero() && !now.Before(item.Valid)) {
				continue
			}
			if line := params.Get("odpt:railway"); line != "" && item.Railway != line {
				continue
			}
			if q.TrainOrFlightNo != "" && item.Number != q.TrainOrFlightNo {
				continue
			}
			status := item.Text["ja"]
			if status == "" {
				status = item.Status["ja"]
			}
			if status == "" {
				status = item.Text["en"]
			}
			if status == "" {
				status = item.Status["en"]
			}
			if item.Delay != nil {
				status = fmt.Sprintf("%d秒", *item.Delay)
			}
			out := RealtimeWithAttribution{RealtimeStatus: ports.RealtimeStatus{DelayStatus: status, UpdatedAt: item.Date},
				Source: ODPTSource, Attribution: ODPTSource, GeneratedAt: item.Date, ValidUntil: item.Valid,
				Disclaimer: "データの正確性・完全性は保証されません。", SupportContact: a.cfg.SupportContact,
				Operator: item.Operator, Railway: item.Railway, DelaySeconds: item.Delay}
			if item.Frequency > 0 {
				out.RefreshEvery = time.Duration(item.Frequency) * time.Second
			}
			if op == "Toei" {
				out.Attribution += " / 東京都交通局"
				out.LicenseURL = ODPTLicenseCCBY
			}
			return out, nil
		}
		return empty, domain.ErrNotFound
	})
}
