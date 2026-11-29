package main

import (
	"encoding/base64"
	"errors"
	"net/url"
	"os"
	"strconv"
	"strings"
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
