package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/ai"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/calendar"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/lodging"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/push"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/r2"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/transit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/receipts"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type providerEnvironment func(string) string

func (e providerEnvironment) http(name string) provider.HTTP {
	return provider.HTTP{BaseURL: e(name + "_BASE_URL")}
}

func (e providerEnvironment) fallback(name, fallback string) string {
	if value := e(name); value != "" {
		return value
	}
	return fallback
}

func (e providerEnvironment) list(name string) []string {
	return slices.Sorted(maps.Keys(setOf(e(name))))
}

func providerEnv(name string) string { return os.Getenv("JOURNEY_" + name) }

func configureProviders(cfg config, store *postgres.Store, providers *application.Providers, observeCache func(string, string)) placeProviders {
	env := cfg.ProviderEnv
	cache := provider.Cache{Repository: postgres.Cache{Store: store}, Observe: observeCache}
	google := configureSearch(cfg, store, cache, providers)
	if adapter, err := r2.NewCloudflareR2Adapter(r2.CloudflareR2Config{
		Endpoint: env("R2_ENDPOINT"), Bucket: env("R2_BUCKET"), AccessKeyID: env("R2_ACCESS_KEY_ID"),
		SecretAccessKey: env("R2_SECRET_ACCESS_KEY"), SessionToken: env("R2_SESSION_TOKEN"), Region: env("R2_REGION"),
	}); err == nil {
		providers.Storage = adapter
	}
	if adapter, err := calendar.NewGoogleCalendarV3Adapter(calendar.GoogleCalendarV3Config{
		HTTP: env.http("GOOGLE_CALENDAR"), TokenURL: env("GOOGLE_OAUTH_TOKEN_URL"),
		ClientID: env("GOOGLE_OAUTH_CLIENT_ID"), ClientSecret: env("GOOGLE_OAUTH_CLIENT_SECRET"),
		TokenEncryptionKey: base64.StdEncoding.EncodeToString(cfg.CalendarEncryptionKey),
		DefaultDurations: map[domain.CardCategory]time.Duration{
			domain.CategoryTransit: time.Hour, domain.CategoryLodging: 30 * time.Minute, domain.CategorySchedule: time.Hour,
			domain.CategoryDining: 90 * time.Minute, domain.CategoryEtc: time.Hour, domain.CategoryVisitCandidate: time.Hour,
		},
	}); err == nil {
		providers.Calendar = adapter
		if len(cfg.CalendarStateKey) >= 32 {
			providers.OAuth = calendarOAuth{adapter: adapter, nonces: store, key: cfg.CalendarStateKey, clock: time.Now}
		}
	}
	configureAI(cfg, cache, providers)
	configurePush(env, providers)
	return newPlaceProviders(cfg, cache, google)
}

func configureSearch(cfg config, store *postgres.Store, cache provider.Cache, providers *application.Providers) googleAdapters {
	env := cfg.ProviderEnv
	var google googleAdapters
	// 한도를 세지 못하면 Google을 연결하지 않는다. 두 어댑터가 같은 사용량을 센다.
	budget, budgetErr := places.NewGoogleBudget(postgres.GoogleQuota{Store: store}, cfg.GoogleLimits)
	countries := transit.NaturalEarthCountries{}
	router := transit.CountryTransitRouterConfig{Countries: countries}
	if walk, err := transit.NewTmapPedestrianAdapter(transit.TmapPedestrianConfig{HTTP: env.http("TMAP"), AppKey: env("TMAP_APP_KEY")}, cache); err == nil {
		router.KoreaWalk = walk
	}
	if adapter, err := transit.NewODsayTransitAdapter(transit.ODsayTransitConfig{HTTP: env.http("ODSAY"),
		APIKey: env("ODSAY_API_KEY"), Quota: postgres.ODsayQuota{Store: store}, Walk: router.KoreaWalk}, cache); err == nil {
		router.KoreaTransit, router.KoreaStations = adapter, adapter
	}
	if adapter, err := transit.NewKakaoMobilityAdapter(transit.KakaoMobilityConfig{HTTP: env.http("KAKAO_MOBILITY"), APIKey: env("KAKAO_REST_API_KEY")}, cache); err == nil {
		router.KoreaDrive = adapter
	}
	if adapter, err := transit.NewGoogleRoutesDriveWalkAdapter(transit.GoogleRoutesDriveWalkConfig{HTTP: env.http("GOOGLE_ROUTES"),
		APIKey: env("GOOGLE_MAPS_API_KEY"), Budget: budget}); err == nil && budgetErr == nil {
		router.JapanDriveWalk, google.routes = adapter, adapter
	}
	if adapter, err := transit.NewOdptRealtimeAdapter(transit.OdptRealtimeConfig{
		HTTP: env.http("ODPT"), PublicBaseURL: env("ODPT_PUBLIC_BASE_URL"), ConsumerKey: env("ODPT_CONSUMER_KEY"), SupportContact: env("ODPT_SUPPORT_CONTACT"),
	}, cache); err == nil {
		router.JapanRealtime = adapter
	}
	if adapter, err := transit.NewCountryTransitRouter(router); err == nil {
		providers.Transit = adapter
	}

	composite := lodging.CompositeLodgingConfig{}
	if adapter, err := places.NewGooglePlacesAdapter(places.GooglePlacesConfig{HTTP: env.http("GOOGLE_PLACES"),
		APIKey: env("GOOGLE_MAPS_API_KEY"), Budget: budget}); err == nil && budgetErr == nil {
		providers.Places, google.places = adapter, adapter
		if hotels, err := lodging.NewGooglePlacesLodgingAdapter(lodging.GooglePlacesLodgingConfig{}, adapter); err == nil {
			composite.Google = hotels
		}
	}
	if adapter, err := lodging.NewKoreaTourLodgingAdapter(lodging.KoreaTourLodgingConfig{
		HTTP: env.http("TOURAPI"), KoreanKey: env.fallback("TOURAPI_SERVICE_KEY_KO", env("TOURAPI_SERVICE_KEY")),
		JapaneseKey: env.fallback("TOURAPI_SERVICE_KEY_JA", env("TOURAPI_SERVICE_KEY")), CacheTTL: 24 * time.Hour,
	}, cache); err == nil {
		composite.Korea = adapter
	}
	if adapter, err := lodging.NewRakutenTravelAdapter(lodging.RakutenTravelConfig{
		HTTP: env.http("RAKUTEN"), ApplicationID: env("RAKUTEN_APP_ID"), AccessKey: env("RAKUTEN_ACCESS_KEY"),
		CacheTTL: 24 * time.Hour, Areas: lodging.PlaceAreaResolver{Places: providers.Places, Countries: countries},
	}, cache); err == nil {
		composite.Japan = adapter
	}
	if adapter, err := lodging.NewCompositeLodgingAdapter(composite); err == nil {
		providers.Lodging = adapter
	}
	return google
}

func liteLLM(cfg config) ai.LiteLLMConfig {
	env := cfg.ProviderEnv
	return ai.LiteLLMConfig{HTTP: env.http("LITELLM"), APIKey: env("LITELLM_API_KEY"), Model: env("LITELLM_MODEL"), MaxBytes: cfg.UploadLimit}
}

func configureAI(cfg config, cache provider.Cache, providers *application.Providers) {
	env := cfg.ProviderEnv
	llm := liteLLM(cfg)
	if adapter, err := ai.NewLiteLLMVoucherAdapter(llm, cache); err == nil {
		providers.Parser = adapter
	}
	if adapter, err := ai.NewLiteLLMVisionAdapter(llm, cache); err == nil {
		providers.Vision = adapter
	}
	prefixes := env.list("UIEMBED_ALLOWED_URL_PREFIXES")
	if len(prefixes) == 0 && env("R2_ENDPOINT") != "" && env("R2_BUCKET") != "" {
		// 5단계부터 썸네일과 동영상의 장면은 media/에 있다. trips/에는 그 전에 올린 사진이 있다.
		folder := strings.TrimRight(env("R2_ENDPOINT"), "/") + "/" + env("R2_BUCKET")
		prefixes = []string{folder + "/media/", folder + "/trips/"}
	}
	if adapter, err := ai.NewUIEmbedClipAdapter(ai.UIEmbedClipConfig{
		HTTP: env.http("UIEMBED"), AllowedURLPrefixes: prefixes, ImageSource: signedImageSource{providers.Storage},
	}, cache); err == nil {
		providers.Embedding = adapter
	}
	if adapter, err := ai.NewColabBatchAdapter(ai.ColabBatchConfig{
		HTTP: env.http("COLAB_JOBS"), JobType: env.fallback("COLAB_JOBS_JOB_TYPE", "journey-album-curation"), Format: ai.JourneyAlbumFormat{},
		BearerToken: env("COLAB_JOBS_TOKEN"),
	}, cache); err == nil {
		providers.Curation = adapter
	}
}

// newReceiptRecognizer는 LiteLLM 설정이 없으면 항상 실패하는 인식기를 반환한다. 작업은 다시 시도하다가 스캔을 인식 실패로 남긴다.
func newReceiptRecognizer(env providerEnvironment) receipts.Recognizer {
	adapter, err := ai.NewReceiptAdapter(ai.ReceiptConfig{HTTP: env.http("LITELLM"), APIKey: env("LITELLM_API_KEY"),
		PrimaryModel: env.fallback("LITELLM_MODEL_RECEIPT", env("LITELLM_MODEL")), FallbackModel: env("LITELLM_MODEL_RECEIPT_FALLBACK"),
		Prompt: receipts.Prompt, Schema: receipts.Schema})
	if err != nil {
		return unavailableRecognizer{}
	}
	return receiptRecognizer{adapter}
}

type unavailableRecognizer struct{}

func (unavailableRecognizer) Recognize(context.Context, receipts.RecognizeInput) (receipts.Recognition, error) {
	return receipts.Recognition{}, domain.ErrProviderUnavailable
}

func (unavailableRecognizer) ReceiptHasPDF([]receipts.Page) bool { return false }
func (unavailableRecognizer) ShouldFallback(error, bool) bool    { return false }

// receiptRecognizer는 모델 어댑터를 receipt.parse 작업에 연결한다.
type receiptRecognizer struct{ adapter *ai.ReceiptAdapter }

// Recognize는 오류가 있어도 사용량을 함께 반환한다. 잘리거나 거절된 답에도 비용이 든다.
func (r receiptRecognizer) Recognize(ctx context.Context, in receipts.RecognizeInput) (receipts.Recognition, error) {
	out, err := r.adapter.Recognize(ctx, ai.ReceiptRequest{Model: ai.ReceiptModel(in.Model), Effort: in.Effort, Pages: receiptPages(in.Pages),
		Captured: in.Captured, Country: in.Country, Feedback: in.Feedback})
	return receipts.Recognition{Raw: out.Raw, Usage: receipts.Usage(out.Usage)}, receiptError(err)
}

func (receiptRecognizer) ReceiptHasPDF(pages []receipts.Page) bool {
	return ai.ReceiptHasPDF(receiptPages(pages))
}

func (receiptRecognizer) ShouldFallback(err error, hasPDF bool) bool {
	return ai.ShouldFallback(err, hasPDF)
}

func receiptPages(pages []receipts.Page) []ai.ReceiptPage {
	out := make([]ai.ReceiptPage, len(pages))
	for i, page := range pages {
		out[i] = ai.ReceiptPage(page)
	}
	return out
}

func receiptError(err error) error {
	for _, known := range []struct{ from, to error }{
		{ai.ErrReceiptTruncated, receipts.ErrTruncated}, {ai.ErrReceiptRefused, receipts.ErrRefused}, {ai.ErrReceiptFormat, receipts.ErrFormat},
	} {
		if errors.Is(err, known.from) {
			return fmt.Errorf("%w: %w", known.to, err)
		}
	}
	return err
}

type signedImageSource struct{ storage ports.StoragePort }

func (s signedImageSource) ImageURL(ctx context.Context, image ports.Document) (string, error) {
	if image.ObjectKey == "" {
		return "", domain.ErrValidation
	}
	url, err := s.storage.PresignDownload(ctx, image.ObjectKey, 5*time.Minute)
	return url.URL, err
}

func pushTTL(env providerEnvironment) time.Duration {
	seconds, err := strconv.ParseInt(env.fallback("WEBPUSH_TTL", "3600"), 10, 32)
	if err != nil || seconds < 0 {
		return -1
	}
	return time.Duration(seconds) * time.Second
}

func configurePush(env providerEnvironment, providers *application.Providers) {
	origins := env.list("WEBPUSH_ALLOWED_ORIGINS")
	if len(origins) == 0 {
		origins = []string{"https://fcm.googleapis.com", "https://updates.push.services.mozilla.com", "https://web.push.apple.com"}
	}
	devices := push.Devices{AllowedOrigins: origins}
	devices.FCM, _ = push.NewFCMAdapter(push.FCMConfig{
		HTTP: env.http("FCM"), ServiceAccountJSON: []byte(env("FCM_SERVICE_ACCOUNT_JSON")), TokenURL: env("FCM_TOKEN_URL"),
	})
	devices.Web, _ = push.NewWebPushAdapter(push.WebPushConfig{
		VAPIDPrivateKey: env("VAPID_PRIVATE_KEY"), Contact: env("VAPID_CONTACT"),
		AllowedOrigins: origins, TTL: pushTTL(env),
	})
	providers.Push = devices
}
