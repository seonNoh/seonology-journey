package main

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/mail"
	"net/url"
	"os"
	"strconv"
	"strings"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/mailimport"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/secret"
	mediafile "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/media"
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
	// MediaLimit은 /uploads로 올리는 동영상의 최대 크기이다. 사진은 domain/media.MaxPhotoBytes까지이다.
	MediaLimit int64
	// ShareBaseURL은 공유 화면의 주소이며 /로 끝난다. 뒤에 토큰을 붙인다.
	ShareBaseURL string
	// APIBaseURL은 이 서버의 공개 주소이며 /로 끝나지 않는다. 로그인 없이 받는 zip의 주소를 만든다.
	APIBaseURL string
	// LedgerSecret은 결제 알림, 명세서, 메일의 원문을 암호화한다. 키가 없으면 그 기능만 503으로 답한다.
	LedgerSecret *secret.Box
	// Mail은 값이 모두 있을 때만 켜진다.
	Mail mailimport.Config
	// EStatAppID와 KosisAPIKey는 가계 통계를 받는 키이다. 비어 있으면 그 나라의 비교를 뺀다.
	EStatAppID  string
	KosisAPIKey string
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
		UploadMIME: setOf(env("JOURNEY_UPLOAD_MIME_TYPES", "image/jpeg,image/png,image/webp,image/heic,image/heif,image/avif,video/mp4,video/webm,video/quicktime,application/pdf")),

		HotPepperKey:  os.Getenv("JOURNEY_HOTPEPPER_API_KEY"),
		BoundariesURL: env("JOURNEY_BOUNDARIES_URL", "https://journey.seonology.com/areas/"),
		ShareBaseURL:  env("JOURNEY_SHARE_BASE_URL", "https://journey.seonology.com/s/"),
		APIBaseURL:    strings.TrimRight(env("JOURNEY_API_BASE_URL", "https://journey-api.seonology.com"), "/"),
		EStatAppID:    os.Getenv("JOURNEY_ESTAT_APP_ID"),
		KosisAPIKey:   os.Getenv("JOURNEY_KOSIS_API_KEY"),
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
	for name, folder := range map[string]string{"JOURNEY_BOUNDARIES_URL": cfg.BoundariesURL, "JOURNEY_SHARE_BASE_URL": cfg.ShareBaseURL} {
		if value, err := url.Parse(folder); err != nil || value.Host == "" || (value.Scheme != "http" && value.Scheme != "https") || value.User != nil ||
			!strings.HasSuffix(value.Path, "/") || value.RawQuery != "" || value.Fragment != "" {
			return config{}, errors.New(name)
		}
	}
	if value, err := url.Parse(cfg.APIBaseURL); err != nil || value.Host == "" || (value.Scheme != "http" && value.Scheme != "https") || value.User != nil ||
		value.RawQuery != "" || value.Fragment != "" {
		return config{}, errors.New("JOURNEY_API_BASE_URL")
	}
	cfg.JSONLimit, err = positiveBytes("JOURNEY_MAX_JSON_BYTES", 1<<20, 16<<20)
	if err != nil {
		return config{}, err
	}
	cfg.UploadLimit, err = positiveBytes("JOURNEY_MAX_UPLOAD_BYTES", 50<<20, 512<<20)
	if err != nil {
		return config{}, err
	}
	cfg.MediaLimit, err = positiveBytes("JOURNEY_MAX_MEDIA_BYTES", mediafile.MaxVideoBytes, mediafile.MaxVideoBytes)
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
	if cfg.LedgerSecret, err = ledgerSecret(); err != nil {
		return config{}, err
	}
	if cfg.Mail, err = mailConfig(); err != nil {
		return config{}, err
	}
	return cfg, nil
}

// ledgerSecret의 오류에는 변수 이름만 넣는다.
func ledgerSecret() (*secret.Box, error) {
	const name, previousName = "JOURNEY_LEDGER_ENC_KEY", "JOURNEY_LEDGER_ENC_KEY_PREVIOUS"
	keys := map[string][]byte{}
	for _, name := range []string{name, previousName} {
		raw := os.Getenv(name)
		if raw == "" {
			continue
		}
		key, err := secret.ParseKey(raw)
		if err != nil {
			return nil, errors.New(name)
		}
		keys[name] = key
	}
	box, err := secret.New(keys[name], keys[previousName])
	if err != nil {
		return nil, errors.New(name)
	}
	return box, nil
}

// mailConfig는 적은 값의 형식만 확인한다. 일부만 적었으면 메일을 읽지 않고 시작한다.
func mailConfig() (mailimport.Config, error) {
	cfg := mailimport.Config{
		SessionURL: os.Getenv("JOURNEY_MAIL_JMAP_URL"), Username: os.Getenv("JOURNEY_MAIL_USERNAME"),
		Password: os.Getenv("JOURNEY_MAIL_PASSWORD"), AuthservID: strings.ToLower(strings.TrimSpace(os.Getenv("JOURNEY_MAIL_AUTHSERV_ID"))),
		Senders: map[string]string{},
	}
	if cfg.SessionURL != "" {
		if value, err := url.Parse(cfg.SessionURL); err != nil || value.Host == "" || (value.Scheme != "http" && value.Scheme != "https") || value.User != nil ||
			value.Fragment != "" {
			return mailimport.Config{}, errors.New("JOURNEY_MAIL_JMAP_URL")
		}
	}
	if strings.ContainsAny(cfg.AuthservID, " ;\t") {
		return mailimport.Config{}, errors.New("JOURNEY_MAIL_AUTHSERV_ID")
	}
	for pair := range setOf(os.Getenv("JOURNEY_MAIL_ALLOWED_SENDERS")) {
		address, user, found := strings.Cut(pair, "=")
		address, user = strings.ToLower(strings.TrimSpace(address)), strings.TrimSpace(user)
		parsed, err := mail.ParseAddress(address)
		if !found || user == "" || err != nil || parsed.Address != address || cfg.Senders[address] != "" {
			return mailimport.Config{}, errors.New("JOURNEY_MAIL_ALLOWED_SENDERS")
		}
		cfg.Senders[address] = user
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
