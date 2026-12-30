package http

import (
	"context"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type Authenticator struct {
	Issuer    string
	Audience  string
	ClientIDs map[string]bool
	AdminSubs map[string]bool
	Users     ports.UserRepository
	JWKS      *KeySet
}

type claims struct {
	jwt.RegisteredClaims
	AuthorizedParty string          `json:"azp"`
	Username        domain.Username `json:"preferred_username"`
	Name            string          `json:"name"`
	RealmAccess     struct {
		Roles []string `json:"roles"`
	} `json:"realm_access"`
}

func (a *Authenticator) Verify(ctx context.Context, raw string) (domain.User, time.Time, error) {
	if raw == "" || len(raw) > 16*1024 {
		return domain.User{}, time.Time{}, domain.ErrUnauthorized
	}
	value := new(claims)
	token, err := jwt.ParseWithClaims(raw, value, func(token *jwt.Token) (any, error) {
		kid, _ := token.Header["kid"].(string)
		return a.JWKS.key(ctx, kid)
	}, jwt.WithValidMethods([]string{"RS256"}), jwt.WithExpirationRequired(),
		jwt.WithIssuer(a.Issuer), jwt.WithAudience(a.Audience))
	if errors.Is(err, domain.ErrProviderUnavailable) {
		// 앱은 401을 받으면 로그아웃하므로 공개 키 조회 장애를 토큰 오류와 구분한다.
		return domain.User{}, time.Time{}, domain.ErrProviderUnavailable
	}
	if err != nil || !token.Valid {
		return domain.User{}, time.Time{}, domain.ErrUnauthorized
	}
	if !value.Username.Valid() || !a.AdminSubs[value.Subject] ||
		value.AuthorizedParty == "" || !a.ClientIDs[value.AuthorizedParty] {
		return domain.User{}, time.Time{}, domain.ErrForbidden
	}
	hasRole := false
	for _, role := range value.RealmAccess.Roles {
		if role == string(domain.RoleJourneyAdmin) {
			hasRole = true
			break
		}
	}
	if !hasRole {
		return domain.User{}, time.Time{}, domain.ErrForbidden
	}
	user, err := a.resolveUser(ctx, value)
	if err != nil {
		return domain.User{}, time.Time{}, err
	}
	return user, value.ExpiresAt.Time, nil
}

func (a *Authenticator) resolveUser(ctx context.Context, value *claims) (domain.User, error) {
	user, err := a.Users.Get(ctx, value.Subject)
	if err == nil {
		if user.Username != value.Username {
			return domain.User{}, domain.ErrForbidden
		}
		return a.refreshLogin(ctx, user, value)
	}
	if !errors.Is(err, domain.ErrNotFound) {
		return user, err
	}
	stamp := time.Now().UTC()
	name := value.Name
	if name == "" {
		name = string(value.Username)
	}
	user = domain.User{Sub: value.Subject, Username: value.Username, DisplayName: name, Role: domain.RoleJourneyAdmin,
		HomeTZ: "Asia/Seoul", CreatedAt: stamp, LastLoginAt: &stamp}
	err = a.Users.Upsert(ctx, user)
	if errors.Is(err, domain.ErrAlreadyExists) {
		return domain.User{}, domain.ErrForbidden
	}
	if err != nil {
		return domain.User{}, err
	}
	user, err = a.Users.Get(ctx, user.Sub)
	if err == nil && user.Username != value.Username {
		return domain.User{}, domain.ErrForbidden
	}
	return user, err
}

// 모든 요청에서 불리므로 새로 발급된 토큰이거나 이름이 바뀐 때에만 저장한다.
func (a *Authenticator) refreshLogin(ctx context.Context, user domain.User, value *claims) (domain.User, error) {
	issued := value.IssuedAt != nil && (user.LastLoginAt == nil || value.IssuedAt.After(*user.LastLoginAt))
	renamed := value.Name != "" && value.Name != user.DisplayName
	if !issued && !renamed {
		return user, nil
	}
	stamp := time.Now().UTC()
	if value.IssuedAt != nil && value.IssuedAt.After(stamp) {
		// 인증 서버 시계가 빠르면 같은 토큰으로 요청마다 다시 저장하게 된다.
		stamp = value.IssuedAt.UTC()
	}
	user.LastLoginAt = &stamp
	if renamed {
		user.DisplayName = value.Name
	}
	if err := a.Users.Upsert(ctx, user); err != nil {
		return domain.User{}, err
	}
	return user, nil
}

type userKey struct{}

func sub(ctx context.Context) string {
	user, _ := ctx.Value(userKey{}).(domain.User)
	return user.Sub
}

func (a *Authenticator) RequireJourneyAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/v1/") {
			next.ServeHTTP(w, r)
			return
		}
		scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
		if !ok || !strings.EqualFold(scheme, "Bearer") {
			WriteError(w, r, domain.ErrUnauthorized)
			return
		}
		user, _, err := a.Verify(r.Context(), token)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userKey{}, user)))
	})
}

type KeySet struct {
	URL       string
	Client    *http.Client
	mu        sync.Mutex
	keys      map[string]*rsa.PublicKey
	expiresAt time.Time
	lastFetch time.Time
}

func (s *KeySet) key(ctx context.Context, id string) (*rsa.PublicKey, error) {
	if id == "" {
		return nil, domain.ErrUnauthorized
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if key := s.keys[id]; key != nil && now.Before(s.expiresAt) {
		return key, nil
	}
	if now.Sub(s.lastFetch) < 5*time.Second {
		return nil, domain.ErrProviderUnavailable
	}
	s.lastFetch = now
	if err := s.refresh(ctx); err != nil {
		return nil, domain.ErrProviderUnavailable
	}
	if key := s.keys[id]; key != nil {
		return key, nil
	}
	return nil, domain.ErrUnauthorized
}

func (s *KeySet) refresh(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.URL, nil)
	if err != nil {
		return err
	}
	resp, err := s.Client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return domain.ErrProviderUnavailable
	}
	var jwks struct {
		Keys []struct {
			ID        string `json:"kid"`
			Type      string `json:"kty"`
			Use       string `json:"use"`
			Algorithm string `json:"alg"`
			Modulus   string `json:"n"`
			Exponent  string `json:"e"`
		} `json:"keys"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&jwks); err != nil {
		return err
	}
	keys := make(map[string]*rsa.PublicKey)
	for _, k := range jwks.Keys {
		if k.ID == "" || k.Type != "RSA" || (k.Use != "" && k.Use != "sig") || (k.Algorithm != "" && k.Algorithm != "RS256") {
			continue
		}
		modulus, errN := base64.RawURLEncoding.DecodeString(k.Modulus)
		exponent, errE := base64.RawURLEncoding.DecodeString(k.Exponent)
		if errN != nil || errE != nil || len(exponent) > 4 {
			continue
		}
		n, e := new(big.Int).SetBytes(modulus), new(big.Int).SetBytes(exponent).Int64()
		if n.BitLen() < 2048 || n.BitLen() > 8192 || e < 3 || e > 2147483647 || e%2 == 0 {
			continue
		}
		if _, exists := keys[k.ID]; exists {
			return domain.ErrForbidden
		}
		keys[k.ID] = &rsa.PublicKey{N: n, E: int(e)}
	}
	if len(keys) == 0 {
		return domain.ErrProviderUnavailable
	}
	s.keys, s.expiresAt = keys, time.Now().Add(5*time.Minute)
	return nil
}
