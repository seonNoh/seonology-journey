package main

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places"
)

type config struct {
	DatabaseURL           string
	HTTPAddr              string
	MetricsAddr           string
	Issuer                string
	JWKSURL               string
	Audience              string
	ClientIDs             map[string]bool
	WSOriginPatterns      []string
	AdminSubs             map[string]bool
	Origins               map[string]bool
	JSONLimit             int64
	UploadLimit           int64
	UploadMIME            map[string]bool
	CalendarEncryptionKey []byte
	CalendarStateKey      []byte
	ProviderEnv           providerEnvironment
	// GoogleLimits는 Google API별 하루 한도이다. 비어 있으면 장소와 이동 시간의 Google 호출을 모두 막는다.
	GoogleLimits places.GoogleDailyLimits
	// HotPepperKey가 비어 있으면 장소 상세에서 Hot Pepper 구역을 뺀다.
	HotPepperKey string
	// BoundariesURL은 시·군·구 경계 파일 폴더의 주소이며 /로 끝난다.
	BoundariesURL string
}

func loadConfig() (config, error) {
	issuer := strings.TrimRight(env("JOURNEY_ISSUER_URL", "https://auth.seonology.com/realms/seonology-journey"), "/")
	cfg := config{
		ProviderEnv: providerEnv,
		DatabaseURL: os.Getenv("JOURNEY_DATABASE_URL"),
		HTTPAddr:    env("JOURNEY_HTTP_ADDR", ":8080"),
		MetricsAddr: env("JOURNEY_METRICS_ADDR", ":9090"),
		Issuer:      issuer, JWKSURL: env("JOURNEY_JWKS_URL", issuer+"/protocol/openid-connect/certs"),
		Audience: env("JOURNEY_AUDIENCE", "seonology-journey"),
		ClientIDs: map[string]bool{
			env("JOURNEY_WEB_CLIENT_ID", "journey-web"):         true,
			env("JOURNEY_ANDROID_CLIENT_ID", "journey-android"): true,
		},
		AdminSubs:  setOf(os.Getenv("JOURNEY_ALLOWED_ADMIN_SUBS")),
		Origins:    setOf(env("JOURNEY_ALLOWED_ORIGINS", "https://journey.seonology.com")),
		UploadMIME: setOf(env("JOURNEY_UPLOAD_MIME_TYPES", "image/jpeg,image/png,video/mp4,video/webm,video/quicktime,application/pdf")),

		HotPepperKey:  os.Getenv("JOURNEY_HOTPEPPER_API_KEY"),
		BoundariesURL: env("JOURNEY_BOUNDARIES_URL", "https://journey.seonology.com/areas/"),
	}
	for pattern := range setOf(env("JOURNEY_WS_ORIGIN_PATTERNS", "journey.seonology.com")) {
		cfg.WSOriginPatterns = append(cfg.WSOriginPatterns, pattern)
	}
	if cfg.DatabaseURL == "" {
		return config{}, errors.New("JOURNEY_DATABASE_URL")
	}
	if len(cfg.AdminSubs) != 2 {
		return config{}, errors.New("JOURNEY_ALLOWED_ADMIN_SUBS")
	}
	for origin := range cfg.Origins {
		value, err := url.Parse(origin)
		if err != nil || value.Host == "" || (value.Scheme != "http" && value.Scheme != "https") || value.User != nil ||
			value.Path != "" || value.RawQuery != "" || value.Fragment != "" {
			return config{}, errors.New("JOURNEY_ALLOWED_ORIGINS")
		}
	}
	var err error
	if cfg.GoogleLimits, err = places.ParseGoogleDailyLimits(os.Getenv("JOURNEY_GOOGLE_DAILY_LIMITS")); err != nil {
		return config{}, fmt.Errorf("JOURNEY_GOOGLE_DAILY_LIMITS: %w", err)
	}
	if boundaries, err := url.Parse(cfg.BoundariesURL); err != nil || boundaries.Host == "" || (boundaries.Scheme != "http" && boundaries.Scheme != "https") ||
		!strings.HasSuffix(boundaries.Path, "/") || boundaries.RawQuery != "" || boundaries.Fragment != "" {
		return config{}, errors.New("JOURNEY_BOUNDARIES_URL")
	}
	cfg.JSONLimit, err = positiveBytes("JOURNEY_MAX_JSON_BYTES", 1<<20, 16<<20)
	if err != nil {
		return config{}, err
	}
	cfg.UploadLimit, err = positiveBytes("JOURNEY_MAX_UPLOAD_BYTES", 50<<20, 512<<20)
	if err != nil {
		return config{}, err
	}
	if raw := os.Getenv("JOURNEY_CALENDAR_TOKEN_ENC_KEY"); raw != "" {
		cfg.CalendarEncryptionKey, err = base64.StdEncoding.DecodeString(raw)
		if err != nil || len(cfg.CalendarEncryptionKey) != 32 {
			return config{}, errors.New("JOURNEY_CALENDAR_TOKEN_ENC_KEY")
		}
	}
	if raw := os.Getenv("JOURNEY_CALENDAR_STATE_KEY"); raw != "" {
		cfg.CalendarStateKey, err = base64.StdEncoding.DecodeString(raw)
		if err != nil || len(cfg.CalendarStateKey) < 32 {
			return config{}, errors.New("JOURNEY_CALENDAR_STATE_KEY")
		}
	}
	return cfg, nil
}

func env(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func setOf(raw string) map[string]bool {
	items := map[string]bool{}
	for _, item := range strings.Split(raw, ",") {
		if item = strings.TrimSpace(item); item != "" {
			items[item] = true
		}
	}
	return items
}

func positiveBytes(name string, fallback, maximum int64) (int64, error) {
	raw := os.Getenv(name)
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || value < 1 || value > maximum {
		return 0, errors.New(name)
	}
	return value, nil
}
