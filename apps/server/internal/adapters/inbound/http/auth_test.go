package http

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type authUsers struct{ ports.UserRepository }

func (authUsers) Get(_ context.Context, sub string) (domain.User, error) {
	return domain.User{Sub: sub, Username: domain.UserSeon}, nil
}

func TestVerifyKeycloakClaims(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	const issuer = "https://issuer.example/realms/journey"
	a := Authenticator{
		Issuer: issuer, Audience: "seonology-journey", ClientIDs: map[string]bool{"journey-web": true, "journey-android": true}, AdminSubs: map[string]bool{"allowed": true},
		Users: authUsers{}, JWKS: &KeySet{keys: map[string]*rsa.PublicKey{"test": &key.PublicKey}, expiresAt: time.Now().Add(time.Hour)},
	}
	exp := time.Now().Add(time.Minute).Truncate(time.Second)
	for _, c := range []struct {
		name string
		aud  []string
		azp  string
		want error
	}{
		{"web", []string{"seonology-journey", "account"}, "journey-web", nil},
		{"android", []string{"seonology-journey", "account"}, "journey-android", nil},
		{"wrong_audience", []string{"journey-web", "account"}, "journey-web", domain.ErrForbidden},
		{"wrong_authorized_party", []string{"seonology-journey", "account"}, "account", domain.ErrForbidden},
		{"missing_authorized_party", []string{"seonology-journey", "account"}, "", domain.ErrForbidden},
	} {
		t.Run(c.name, func(t *testing.T) {
			value := jwt.MapClaims{"iss": issuer, "sub": "allowed", "preferred_username": domain.UserSeon,
				"aud": c.aud, "exp": exp.Unix(), "realm_access": map[string][]string{"roles": {"journey-admin"}}}
			if c.azp != "" {
				value["azp"] = c.azp
			}
			token := jwt.NewWithClaims(jwt.SigningMethodRS256, value)
			token.Header["kid"] = "test"
			raw, err := token.SignedString(key)
			if err != nil {
				t.Fatal(err)
			}
			user, expiresAt, err := a.Verify(t.Context(), raw)
			if !errors.Is(err, c.want) || (err == nil && (user.Sub != "allowed" || !expiresAt.Equal(exp))) {
				t.Fatalf("Verify() = (%q, %v, %v), want error %v", user.Sub, expiresAt, err, c.want)
			}
		})
	}
}
