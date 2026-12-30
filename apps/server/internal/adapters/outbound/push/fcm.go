package push

import (
	"context"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/jwt"

	shared "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const FirebaseMessagingScope = "https://www.googleapis.com/auth/firebase.messaging"
const googleTokenEndpoint = "https://oauth2.googleapis.com/token"

type FCMRegistrationSource interface {
	FCMTokens(context.Context, string) ([]string, error)
}

type FCMConfig struct {
	HTTP               shared.HTTP
	ServiceAccountJSON []byte
	TokenURL           string
	Registrations      FCMRegistrationSource
	Broadcaster        TripEventBroadcaster
}

type serviceAccount struct {
	Type        string
	ProjectID   string `json:"project_id"`
	ClientEmail string `json:"client_email"`
	PrivateKey  string `json:"private_key"`
	KeyID       string `json:"private_key_id"`
}

func (cfg FCMConfig) account() (serviceAccount, error) {
	var sa serviceAccount
	if json.Unmarshal(cfg.ServiceAccountJSON, &sa) != nil || sa.Type != "service_account" || sa.ProjectID == "" || sa.ClientEmail == "" ||
		(cfg.HTTP.BaseURL != "" && !shared.HTTPURL(cfg.HTTP.BaseURL)) ||
		(cfg.TokenURL != "" && !shared.HTTPURL(cfg.TokenURL)) {
		return sa, ErrNotConfigured
	}
	block, _ := pem.Decode([]byte(sa.PrivateKey))
	if block == nil {
		return sa, ErrNotConfigured
	}
	var key *rsa.PrivateKey
	if block.Type == "RSA PRIVATE KEY" {
		key, _ = x509.ParsePKCS1PrivateKey(block.Bytes)
	} else {
		parsed, _ := x509.ParsePKCS8PrivateKey(block.Bytes)
		key, _ = parsed.(*rsa.PrivateKey)
	}
	if key == nil || key.N.BitLen() < 2048 {
		return sa, ErrNotConfigured
	}
	return sa, nil
}
func (cfg FCMConfig) Validate() error { _, err := cfg.account(); return err }

type FCMAdapter struct {
	http          shared.HTTP
	oauth         jwt.Config
	project       string
	registrations FCMRegistrationSource
	broadcaster   TripEventBroadcaster
	refresh       chan struct{}
	token         *oauth2.Token
}

var _ ports.NotificationPort = (*FCMAdapter)(nil)

func NewFCMAdapter(cfg FCMConfig) (*FCMAdapter, error) {
	sa, err := cfg.account()
	if err != nil {
		return nil, err
	}
	cfg.HTTP = cfg.HTTP.WithDefault("https://fcm.googleapis.com")
	if cfg.TokenURL == "" {
		cfg.TokenURL = googleTokenEndpoint
	}
	oauth := jwt.Config{Email: sa.ClientEmail, PrivateKey: []byte(sa.PrivateKey), PrivateKeyID: sa.KeyID, TokenURL: cfg.TokenURL,
		Scopes: []string{FirebaseMessagingScope}}
	return &FCMAdapter{http: cfg.HTTP, oauth: oauth, project: sa.ProjectID, registrations: cfg.Registrations,
		broadcaster: cfg.Broadcaster, refresh: make(chan struct{}, 1)}, nil
}

func (a *FCMAdapter) accessToken(ctx context.Context) (string, error) {
	select {
	case a.refresh <- struct{}{}:
	case <-ctx.Done():
		return "", shared.TransportError(ctx)
	}
	defer func() { <-a.refresh }()
	if a.token.Valid() {
		return a.token.AccessToken, nil
	}
	token, err := a.oauth.TokenSource(context.WithValue(ctx, oauth2.HTTPClient, a.http.Client)).Token()
	if err != nil {
		var status *oauth2.RetrieveError
		if errors.As(err, &status) && status.Response != nil {
			return "", shared.StatusError(status.Response.StatusCode)
		}
		return "", shared.TransportError(ctx)
	}
	if !token.Valid() || token.Expiry.IsZero() {
		return "", shared.ErrUnavailable
	}
	a.token = token
	return token.AccessToken, nil
}

func (a *FCMAdapter) invalidateToken(ctx context.Context, accessToken string) {
	select {
	case a.refresh <- struct{}{}:
		defer func() { <-a.refresh }()
		if a.token != nil && a.token.AccessToken == accessToken {
			a.token = nil
		}
	case <-ctx.Done():
	}
}

func (a *FCMAdapter) SendToToken(ctx context.Context, token string, message ports.PushMessage) (string, error) {
	return a.send(ctx, token, message.Data, map[string]any{"notification": map[string]string{"title": message.Title, "body": message.Body}})
}

// send는 받는 기기와 data를 채운 메시지를 보낸다. fields는 메시지의 나머지 칸이다.
func (a *FCMAdapter) send(ctx context.Context, token string, data map[string]string, fields map[string]any) (string, error) {
	if token == "" {
		return "", domain.ErrValidation
	}
	for key := range data {
		if key == "from" || key == "gcm" || key == "message_type" || strings.HasPrefix(key, "google.") || strings.HasPrefix(key, "gcm.") {
			return "", domain.ErrValidation
		}
	}
	ctx, cancel := context.WithTimeout(ctx, a.http.Timeout)
	defer cancel()
	access, err := a.accessToken(ctx)
	if err != nil {
		return "", err
	}
	message := map[string]any{"token": token, "data": data}
	maps.Copy(message, fields)
	input := map[string]any{"message": message}
	body, err := a.http.Do(ctx, http.MethodPost, "/v1/projects/"+url.PathEscape(a.project)+"/messages:send", nil, http.Header{"Authorization": {"Bearer " + access}}, input)
	if err != nil {
		status := shared.Status(err)
		if status == http.StatusUnauthorized {
			a.invalidateToken(ctx, access)
		}
		if ctx.Err() == nil && isInvalidFCMRegistration(status, body) {
			return "", domain.ErrNotFound
		}
		return "", err
	}
	var out struct{ Name string }
	if json.Unmarshal(body, &out) != nil || out.Name == "" {
		return "", shared.ErrUnavailable
	}
	return out.Name, nil
}

func isInvalidFCMRegistration(status int, body []byte) bool {
	if status == http.StatusNotFound {
		return true
	}
	if status < 400 || status >= 500 || status == http.StatusTooManyRequests {
		return false
	}
	var response struct {
		Error struct {
			Message string
			Details []struct {
				Type string `json:"@type"`
				Code string `json:"errorCode"`
			}
		}
	}
	if json.Unmarshal(body, &response) != nil {
		return false
	}
	for _, detail := range response.Error.Details {
		if detail.Type != "type.googleapis.com/google.firebase.fcm.v1.FcmError" {
			continue
		}
		if detail.Code == "UNREGISTERED" {
			return true
		}
		// INVALID_ARGUMENT also covers payload errors. Require Firebase's token-specific message.
		if status == http.StatusBadRequest && detail.Code == "INVALID_ARGUMENT" &&
			response.Error.Message == "The registration token is not a valid FCM registration token" {
			return true
		}
	}
	return false
}

func (a *FCMAdapter) SendPush(ctx context.Context, userSub string, message ports.PushMessage) error {
	if a.registrations == nil {
		return ErrNotConfigured
	}
	if userSub == "" {
		return domain.ErrValidation
	}
	tokens, err := a.registrations.FCMTokens(ctx, userSub)
	if err != nil {
		return err
	}
	return sendAll(ctx, tokens, func(ctx context.Context, token string) error {
		_, err := a.SendToToken(ctx, token, message)
		return err
	})
}
func (a *FCMAdapter) BroadcastTripEvent(ctx context.Context, id domain.ID, event domain.TripEvent) error {
	return broadcast(ctx, a.broadcaster, id, event)
}
