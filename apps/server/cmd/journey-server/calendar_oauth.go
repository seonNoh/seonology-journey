package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strings"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/calendar"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type calendarNonceStore interface {
	ConsumeCalendarNonce(context.Context, string, time.Time, time.Time) error
}

type calendarOAuth struct {
	adapter *calendar.GoogleCalendarV3Adapter
	nonces  calendarNonceStore
	key     []byte
	clock   func() time.Time
}

type calendarState struct {
	Subject string `json:"sub"`
	Expires int64  `json:"exp"`
	Nonce   string `json:"nonce"`
}

func (a calendarOAuth) sign(purpose, data string) []byte {
	mac := hmac.New(sha256.New, a.key)
	_, _ = mac.Write([]byte(purpose + "\x00" + data))
	return mac.Sum(nil)
}

func (a calendarOAuth) verifier(nonce string) string {
	return base64.RawURLEncoding.EncodeToString(a.sign("pkce", nonce))
}

func (a calendarOAuth) Authorize(_ context.Context, sub string) (string, error) {
	var nonce [32]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return "", err
	}
	value := calendarState{Subject: sub, Expires: a.clock().Add(10 * time.Minute).Unix(), Nonce: base64.RawURLEncoding.EncodeToString(nonce[:])}
	data, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	body := base64.RawURLEncoding.EncodeToString(data)
	state := body + "." + base64.RawURLEncoding.EncodeToString(a.sign("state", body))
	challenge := sha256.Sum256([]byte(a.verifier(value.Nonce)))
	return a.adapter.AuthorizationURLWithChallenge(state, base64.RawURLEncoding.EncodeToString(challenge[:]))
}

func (a calendarOAuth) Exchange(ctx context.Context, sub string, input ports.CalendarConnectInput) (string, string, error) {
	now := a.clock()
	body, signature, ok := strings.Cut(input.State, ".")
	raw, rawErr := base64.RawURLEncoding.DecodeString(body)
	mac, macErr := base64.RawURLEncoding.DecodeString(signature)
	var state calendarState
	if !ok || len(input.State) > 4096 || rawErr != nil || macErr != nil || !hmac.Equal(mac, a.sign("state", body)) ||
		json.Unmarshal(raw, &state) != nil || state.Subject != sub || state.Nonce == "" || state.Expires <= now.Unix() {
		return "", "", domain.ErrValidation
	}
	if err := a.nonces.ConsumeCalendarNonce(ctx, state.Nonce, time.Unix(state.Expires, 0), now); err != nil {
		return "", "", err
	}
	credentials, err := a.adapter.ExchangeCodeWithVerifier(ctx, input.Code, a.verifier(state.Nonce))
	if err != nil {
		return "", "", err
	}
	email, err := a.adapter.PrimaryAccount(ctx, credentials)
	return email, credentials.RefreshToken, err
}
