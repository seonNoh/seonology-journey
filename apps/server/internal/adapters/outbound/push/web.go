package push

import (
	"context"
	"crypto/ecdh"
	"encoding/base64"
	"encoding/json"
	"math"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"

	shared "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type WebPushSubscription struct{ Endpoint, P256DH, Auth string }
type WebPushSubscriptionSource interface {
	WebPushSubscriptions(context.Context, string) ([]WebPushSubscription, error)
}

type WebPushConfig struct {
	Client                   *http.Client
	Timeout, TTL             time.Duration
	VAPIDPrivateKey, Contact string
	AllowedOrigins           []string
	Subscriptions            WebPushSubscriptionSource
	Broadcaster              TripEventBroadcaster
}

func (cfg WebPushConfig) Validate() error {
	if cfg.VAPIDPrivateKey == "" || cfg.Contact == "" || len(cfg.AllowedOrigins) == 0 {
		return ErrNotConfigured
	}
	if _, err := vapidKey(cfg.VAPIDPrivateKey); err != nil {
		return ErrNotConfigured
	}
	if _, err := subscriber(cfg.Contact); err != nil {
		return domain.ErrValidation
	}
	if cfg.TTL < 0 || cfg.TTL/time.Second > math.MaxInt32 || cfg.TTL%time.Second != 0 {
		return domain.ErrValidation
	}
	for _, value := range cfg.AllowedOrigins {
		u, err := url.Parse(value)
		if err != nil || !shared.HTTPURL(value) || u.Scheme != "https" || (u.Path != "" && u.Path != "/") {
			return domain.ErrValidation
		}
	}
	return nil
}

type WebPushAdapter struct {
	cfg                            WebPushConfig
	client                         *http.Client
	timeout                        time.Duration
	publicKey, privateKey, contact string
	origins                        map[string]bool
}

var _ ports.NotificationPort = (*WebPushAdapter)(nil)

func NewWebPushAdapter(cfg WebPushConfig) (*WebPushAdapter, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	key, err := vapidKey(cfg.VAPIDPrivateKey)
	if err != nil {
		return nil, ErrNotConfigured
	}
	contact, err := subscriber(cfg.Contact)
	if err != nil {
		return nil, err
	}
	client := (shared.HTTP{Client: cfg.Client, Timeout: cfg.Timeout}).WithDefault("")
	origins := make(map[string]bool, len(cfg.AllowedOrigins))
	for _, val := range cfg.AllowedOrigins {
		u, _ := url.Parse(val)
		origins[origin(u)] = true
	}
	return &WebPushAdapter{cfg: cfg, client: client.Client, timeout: client.Timeout, publicKey: base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()),
		privateKey: base64.RawURLEncoding.EncodeToString(key.Bytes()), contact: contact, origins: origins}, nil
}

func vapidKey(value string) (*ecdh.PrivateKey, error) {
	raw, err := decodeKey(value)
	if err != nil || len(raw) == 0 || len(raw) > 32 {
		return nil, domain.ErrValidation
	}
	var sized [32]byte
	copy(sized[len(sized)-len(raw):], raw)
	key, err := ecdh.P256().NewPrivateKey(sized[:])
	if err != nil {
		return nil, domain.ErrValidation
	}
	return key, nil
}

func decodeKey(value string) ([]byte, error) {
	for _, enc := range []*base64.Encoding{base64.RawURLEncoding, base64.URLEncoding} {
		if data, err := enc.DecodeString(value); err == nil {
			return data, nil
		}
	}
	return nil, domain.ErrValidation
}
func subscriber(value string) (string, error) {
	if shared.HTTPURL(value) && strings.HasPrefix(value, "https://") {
		return value, nil
	}
	email := strings.TrimPrefix(value, "mailto:")
	if addr, err := mail.ParseAddress(email); err == nil && addr.Address == email {
		return email, nil
	}
	return "", domain.ErrValidation
}

func origin(u *url.URL) string {
	port := u.Port()
	if port == "" {
		port = "443"
	}
	return strings.ToLower(u.Hostname()) + ":" + port
}

func (a *WebPushAdapter) PublicKey() string { return a.publicKey }

func (a *WebPushAdapter) SendToSubscription(ctx context.Context, target WebPushSubscription, message ports.PushMessage) error {
	u, err := url.Parse(target.Endpoint)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Fragment != "" || !a.origins[origin(u)] {
		return domain.ErrValidation
	}
	p256, err := decodeKey(target.P256DH)
	if err != nil {
		return domain.ErrValidation
	}
	if _, err := ecdh.P256().NewPublicKey(p256); err != nil {
		return domain.ErrValidation
	}
	auth, err := decodeKey(target.Auth)
	if err != nil || len(auth) != 16 {
		return domain.ErrValidation
	}
	payload, err := json.Marshal(struct {
		Title string            `json:"title"`
		Body  string            `json:"body"`
		Data  map[string]string `json:"data,omitempty"`
	}{message.Title, message.Body, message.Data})
	if err != nil || len(payload) > 3993 {
		return domain.ErrValidation
	}
	ctx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()
	s := webpush.Subscription{Endpoint: target.Endpoint, Keys: webpush.Keys{P256dh: target.P256DH, Auth: target.Auth}}
	resp, err := webpush.SendNotificationWithContext(ctx, payload, &s, &webpush.Options{HTTPClient: a.client,
		Subscriber: a.contact, TTL: int(a.cfg.TTL / time.Second), VAPIDPublicKey: a.publicKey, VAPIDPrivateKey: a.privateKey})
	if err != nil {
		return shared.TransportError(ctx)
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusGone, http.StatusNotFound:
		return domain.ErrNotFound
	case http.StatusRequestEntityTooLarge:
		return domain.ErrValidation
	default:
		return shared.StatusError(resp.StatusCode)
	}
}
func (a *WebPushAdapter) SendPush(ctx context.Context, userSub string, message ports.PushMessage) error {
	if a.cfg.Subscriptions == nil {
		return ErrNotConfigured
	}
	if userSub == "" {
		return domain.ErrValidation
	}
	targets, err := a.cfg.Subscriptions.WebPushSubscriptions(ctx, userSub)
	if err != nil {
		return err
	}
	return sendAll(ctx, targets, func(ctx context.Context, target WebPushSubscription) error {
		return a.SendToSubscription(ctx, target, message)
	})
}
func (a *WebPushAdapter) BroadcastTripEvent(ctx context.Context, id domain.ID, event domain.TripEvent) error {
	return broadcast(ctx, a.cfg.Broadcaster, id, event)
}
