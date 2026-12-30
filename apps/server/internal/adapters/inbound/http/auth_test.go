package http

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"maps"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const testIssuer = "https://issuer.example/realms/journey"

type authUsers struct {
	ports.UserRepository
	stored  *domain.User
	upserts int
}

func (u *authUsers) Get(context.Context, string) (domain.User, error) {
	if u.stored == nil {
		return domain.User{}, domain.ErrNotFound
	}
	return *u.stored, nil
}

func (u *authUsers) Upsert(_ context.Context, user domain.User) error {
	u.upserts++
	u.stored = &user
	return nil
}

func newKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func newAuthenticator(key *rsa.PrivateKey, users *authUsers) *Authenticator {
	return &Authenticator{
		Issuer: testIssuer, Audience: "seonology-journey", ClientIDs: map[string]bool{"journey-web": true, "journey-android": true}, AdminSubs: map[string]bool{"allowed": true},
		Users: users, JWKS: &KeySet{keys: map[string]*rsa.PublicKey{"test": &key.PublicKey}, expiresAt: time.Now().Add(time.Hour)},
	}
}

func signToken(t *testing.T, key *rsa.PrivateKey, kid string, override jwt.MapClaims) string {
	t.Helper()
	value := jwt.MapClaims{"iss": testIssuer, "sub": "allowed", "preferred_username": domain.UserSeon, "azp": "journey-web",
		"aud": []string{"seonology-journey", "account"}, "exp": time.Now().Add(time.Minute).Unix(),
		"realm_access": map[string][]string{"roles": {"journey-admin"}}}
	maps.Copy(value, override)
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, value)
	if kid != "" {
		token.Header["kid"] = kid
	}
	raw, err := token.SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestVerifyKeycloakClaims(t *testing.T) {
	key, other := newKey(t), newKey(t)
	exp := time.Now().Add(time.Minute).Truncate(time.Second)
	for _, c := range []struct {
		name     string
		signer   *rsa.PrivateKey
		kid      string
		override jwt.MapClaims
		want     error
	}{
		{"web", key, "test", nil, nil},
		{"android", key, "test", jwt.MapClaims{"azp": "journey-android"}, nil},
		{"expired", key, "test", jwt.MapClaims{"exp": time.Now().Add(-time.Minute).Unix()}, domain.ErrUnauthorized},
		{"wrong_audience", key, "test", jwt.MapClaims{"aud": []string{"journey-web", "account"}}, domain.ErrUnauthorized},
		{"wrong_issuer", key, "test", jwt.MapClaims{"iss": "https://other.example"}, domain.ErrUnauthorized},
		{"wrong_signature", other, "test", nil, domain.ErrUnauthorized},
		{"missing_kid", key, "", nil, domain.ErrUnauthorized},
		{"wrong_authorized_party", key, "test", jwt.MapClaims{"azp": "account"}, domain.ErrForbidden},
		{"missing_authorized_party", key, "test", jwt.MapClaims{"azp": ""}, domain.ErrForbidden},
		{"other_subject", key, "test", jwt.MapClaims{"sub": "stranger"}, domain.ErrForbidden},
		{"unknown_username", key, "test", jwt.MapClaims{"preferred_username": "stranger"}, domain.ErrForbidden},
		{"stored_username_mismatch", key, "test", jwt.MapClaims{"preferred_username": domain.UserKkogu}, domain.ErrForbidden},
		{"missing_role", key, "test", jwt.MapClaims{"realm_access": map[string][]string{"roles": {"viewer"}}}, domain.ErrForbidden},
	} {
		t.Run(c.name, func(t *testing.T) {
			a := newAuthenticator(key, &authUsers{stored: &domain.User{Sub: "allowed", Username: domain.UserSeon}})
			value := jwt.MapClaims{"exp": exp.Unix()}
			maps.Copy(value, c.override)
			user, expiresAt, err := a.Verify(t.Context(), signToken(t, c.signer, c.kid, value))
			if !errors.Is(err, c.want) || (err == nil && (user.Sub != "allowed" || !expiresAt.Equal(exp))) {
				t.Fatalf("Verify() = (%q, %v, %v), want error %v", user.Sub, expiresAt, err, c.want)
			}
		})
	}
	for name, raw := range map[string]string{"empty": "", "malformed": "not-a-token", "oversized": strings.Repeat("a", 16*1024+1)} {
		t.Run(name, func(t *testing.T) {
			if _, _, err := newAuthenticator(key, &authUsers{}).Verify(t.Context(), raw); !errors.Is(err, domain.ErrUnauthorized) {
				t.Fatalf("Verify() error = %v, want %v", err, domain.ErrUnauthorized)
			}
		})
	}
}

func TestVerifyKeySetFailures(t *testing.T) {
	key := newKey(t)
	document, err := json.Marshal(map[string]any{"keys": []map[string]string{{
		"kid": "test", "kty": "RSA", "use": "sig", "alg": "RS256",
		"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
		"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
	}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name      string
		status    int
		kid       string
		lastFetch time.Time
		want      error
		fetches   int
	}{
		{"known_after_refresh", http.StatusOK, "test", time.Time{}, nil, 1},
		{"unknown_after_refresh", http.StatusOK, "rotated", time.Time{}, domain.ErrUnauthorized, 1},
		{"fetch_failed", http.StatusInternalServerError, "test", time.Time{}, domain.ErrProviderUnavailable, 1},
		{"refetch_limited", http.StatusOK, "test", time.Now(), domain.ErrProviderUnavailable, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			fetches := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				fetches++
				w.WriteHeader(c.status)
				_, _ = w.Write(document)
			}))
			defer server.Close()
			a := newAuthenticator(key, &authUsers{stored: &domain.User{Sub: "allowed", Username: domain.UserSeon}})
			a.JWKS = &KeySet{URL: server.URL, Client: server.Client(), lastFetch: c.lastFetch}
			_, _, err := a.Verify(t.Context(), signToken(t, key, c.kid, nil))
			if !errors.Is(err, c.want) || errors.Is(err, domain.ErrForbidden) {
				t.Fatalf("Verify() error = %v, want %v", err, c.want)
			}
			if fetches != c.fetches {
				t.Fatalf("fetches = %d, want %d", fetches, c.fetches)
			}
		})
	}
}

func TestVerifyRefreshesLogin(t *testing.T) {
	key := newKey(t)
	issued := time.Now().Add(-time.Minute).Truncate(time.Second)
	before, after := issued.Add(-time.Hour), issued.Add(time.Second)
	for _, c := range []struct {
		name        string
		lastLogin   *time.Time
		issued      time.Time
		tokenName   string
		wantName    string
		wantUpserts int
	}{
		{"never_logged_in", nil, issued, "Seon", "Seon", 1},
		{"newer_token", &before, issued, "Seon", "Seon", 1},
		{"newer_token_without_name", &before, issued, "", "Seon", 1},
		{"renamed", &after, issued, "New Name", "New Name", 1},
		{"unchanged", &after, issued, "Seon", "Seon", 0},
		{"unchanged_without_name", &after, issued, "", "Seon", 0},
		{"issuer_clock_ahead", &before, time.Now().Add(30 * time.Second), "Seon", "Seon", 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			users := &authUsers{stored: &domain.User{Sub: "allowed", Username: domain.UserSeon, DisplayName: "Seon",
				HomeTZ: "Asia/Tokyo", LastLoginAt: c.lastLogin}}
			a := newAuthenticator(key, users)
			raw := signToken(t, key, "test", jwt.MapClaims{"iat": c.issued.Unix(), "name": c.tokenName})
			// 같은 토큰으로 이어지는 요청은 다시 저장하지 않아야 한다.
			for range 3 {
				user, _, err := a.Verify(t.Context(), raw)
				if err != nil || user.DisplayName != c.wantName || user.HomeTZ != "Asia/Tokyo" ||
					user.LastLoginAt == nil || user.LastLoginAt.Unix() < c.issued.Unix() {
					t.Fatalf("Verify() = (%+v, %v)", user, err)
				}
			}
			if users.upserts != c.wantUpserts {
				t.Fatalf("upserts = %d, want %d", users.upserts, c.wantUpserts)
			}
		})
	}
}

func TestVerifyCreatesUserOnce(t *testing.T) {
	key, users := newKey(t), &authUsers{}
	a := newAuthenticator(key, users)
	raw := signToken(t, key, "test", jwt.MapClaims{"iat": time.Now().Unix()})
	for range 2 {
		user, _, err := a.Verify(t.Context(), raw)
		if err != nil || user.DisplayName != string(domain.UserSeon) || user.LastLoginAt == nil {
			t.Fatalf("Verify() = (%+v, %v)", user, err)
		}
	}
	if users.upserts != 1 {
		t.Fatalf("upserts = %d, want 1", users.upserts)
	}
}

func TestRequireJourneyAdminHeader(t *testing.T) {
	key := newKey(t)
	users := &authUsers{stored: &domain.User{Sub: "allowed", Username: domain.UserSeon}}
	handler := newAuthenticator(key, users).RequireJourneyAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if sub(r.Context()) != "allowed" {
			t.Errorf("sub = %q", sub(r.Context()))
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	unauthorized, _, _ := errorResponse(domain.ErrUnauthorized)
	for _, c := range []struct {
		name, header string
		want         int
	}{
		{"missing", "", unauthorized},
		{"no_token", "Bearer", unauthorized},
		{"other_scheme", "Basic abc", unauthorized},
		{"empty_token", "Bearer ", unauthorized},
		{"valid", "Bearer " + signToken(t, key, "test", nil), http.StatusNoContent},
		{"other_account", "Bearer " + signToken(t, key, "test", jwt.MapClaims{"sub": "stranger"}), http.StatusForbidden},
	} {
		t.Run(c.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/api/v1/trips", nil)
			if c.header != "" {
				request.Header.Set("Authorization", c.header)
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != c.want {
				t.Fatalf("status = %d, want %d", response.Code, c.want)
			}
		})
	}
}
