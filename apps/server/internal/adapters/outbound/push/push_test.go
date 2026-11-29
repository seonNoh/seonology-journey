package push

import (
	"bytes"
	"crypto"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	shared "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider/providertest"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

func TestFCMHTTPv1AndServiceAccountOAuth(t *testing.T) {
	raw := providertest.Fixture(t, "fcm-3.json")
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	key := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(privateKey)})
	serviceAccount, err := json.Marshal(map[string]string{"type": "service_account", "client_email": "fixture@example.test", "private_key": string(key), "private_key_id": "fixture", "project_id": "myproject-b5ae1"})
	if err != nil {
		t.Fatal(err)
	}
	var refreshes atomic.Int32
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			refresh := refreshes.Add(1)
			if r.Method != "POST" || r.ParseForm() != nil || r.Form.Get("grant_type") != "urn:ietf:params:oauth:grant-type:jwt-bearer" {
				t.Error("service account grant")
			}
			jwt := strings.Split(r.Form.Get("assertion"), ".")
			if len(jwt) != 3 {
				t.Error("assertion format")
				return
			}
			decoded, err := base64.RawURLEncoding.DecodeString(jwt[1])
			var claims map[string]any
			if err != nil || json.Unmarshal(decoded, &claims) != nil || claims["scope"] != FirebaseMessagingScope || claims["iss"] != "fixture@example.test" || claims["aud"] != "http://"+r.Host+"/token" {
				t.Error("assertion claims")
			}
			sig, _ := base64.RawURLEncoding.DecodeString(jwt[2])
			hash := sha256.Sum256([]byte(jwt[0] + "." + jwt[1]))
			if rsa.VerifyPKCS1v15(&privateKey.PublicKey, crypto.SHA256, hash[:], sig) != nil {
				t.Error("JWT signature")
			}
			if refresh == 1 {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			providertest.Write(w, []byte(`{"access_token":"fixture-bearer","expires_in":3600,"token_type":"Bearer"}`))
			return
		}
		call := calls.Add(1)
		if r.Method != "POST" || r.URL.Path != "/v1/projects/myproject-b5ae1/messages:send" || r.Header.Get("Authorization") != "Bearer fixture-bearer" {
			t.Error("FCM HTTP v1 request")
		}
		var out struct {
			Message struct {
				Token              string
				Notification, Data map[string]string
			}
		}
		if json.NewDecoder(r.Body).Decode(&out) != nil || out.Message.Token != "fixture-device" || out.Message.Notification["title"] != "FCM Message" || out.Message.Data["trip"] != "test" {
			t.Error("FCM message")
		}
		switch call {
		case 2:
			w.WriteHeader(429)
		case 3:
			w.WriteHeader(401)
		case 4:
			w.WriteHeader(503)
		case 5:
			w.WriteHeader(http.StatusNotFound)
		case 6:
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":{"details":[{"@type":"type.googleapis.com/google.firebase.fcm.v1.FcmError","errorCode":"UNREGISTERED"}]}}`)
		case 7:
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":{"message":"The registration token is not a valid FCM registration token","details":[{"@type":"type.googleapis.com/google.firebase.fcm.v1.FcmError","errorCode":"INVALID_ARGUMENT"}]}}`)
		case 8:
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":{"message":"Invalid data key","details":[{"@type":"type.googleapis.com/google.firebase.fcm.v1.FcmError","errorCode":"INVALID_ARGUMENT"}]}}`)
		default:
			providertest.Write(w, raw)
		}
	}))
	defer server.Close()
	a, err := NewFCMAdapter(FCMConfig{HTTP: shared.HTTP{BaseURL: server.URL}, TokenURL: server.URL + "/token", ServiceAccountJSON: serviceAccount})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.SendToToken(t.Context(), "fixture-device", ports.PushMessage{}); shared.Status(err) != http.StatusNotFound ||
		!errors.Is(err, shared.ErrUnavailable) || calls.Load() != 0 {
		t.Fatalf("OAuth 404: got %v after %d send requests", err, calls.Load())
	}
	for _, want := range []error{nil, shared.ErrRateLimited, shared.ErrUnavailable, shared.ErrUnavailable,
		domain.ErrNotFound, domain.ErrNotFound, domain.ErrNotFound, shared.ErrUnavailable} {
		id, err := a.SendToToken(t.Context(), "fixture-device", ports.PushMessage{Title: "FCM Message", Body: "This is an FCM notification message!", Data: map[string]string{"trip": "test"}})
		if !errors.Is(err, want) || (want == nil && !strings.HasPrefix(id, "projects/myproject-b5ae1/messages/")) {
			t.Errorf("FCM response %d: got %q %v, want %v", calls.Load(), id, err, want)
		}
	}
	if refreshes.Load() != 3 || calls.Load() != 8 {
		t.Fatalf("token requests %d message requests %d", refreshes.Load(), calls.Load())
	}
}

func TestWebPushVAPIDAndEncryptedPayload(t *testing.T) {
	vapidKey, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	deviceKey, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	var auth [16]byte
	if _, err := rand.Read(auth[:]); err != nil {
		t.Fatal(err)
	}
	var count atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/push" || r.Header.Get("Content-Encoding") != "aes128gcm" || r.Header.Get("Content-Type") != "application/octet-stream" ||
			r.Header.Get("TTL") != "30" {
			t.Error("Web Push RFC headers")
		}
		header := strings.Split(strings.TrimPrefix(r.Header.Get("Authorization"), "vapid t="), ", k=")
		if len(header) != 2 || header[1] != b64(vapidKey.PublicKey().Bytes()) {
			t.Error("VAPID authorization")
			return
		}
		verifyVAPID(t, header[0], vapidKey.PublicKey().Bytes(), "https://"+r.Host)
		raw, err := io.ReadAll(r.Body)
		if err != nil || len(raw) > 4096 || len(raw) < 87+16 || bytes.Equal(raw[21:86], vapidKey.PublicKey().Bytes()) {
			t.Error("invalid encryption record")
			return
		}
		payload, err := decryptPush(raw, deviceKey, auth[:])
		var message struct{ Title, Body string }
		if err != nil || json.Unmarshal(payload, &message) != nil || message.Title != "test" || message.Body != "body" {
			t.Errorf("encrypted payload %v %v", message, err)
		}
		switch count.Add(1) {
		case 1:
			w.WriteHeader(http.StatusCreated)
		case 2:
			w.WriteHeader(http.StatusTooManyRequests)
		case 3:
			w.WriteHeader(http.StatusUnauthorized)
		default:
			w.WriteHeader(http.StatusGone)
		}
	}))
	defer server.Close()
	a, err := NewWebPushAdapter(WebPushConfig{Client: server.Client(), TTL: 30 * time.Second, VAPIDPrivateKey: b64(vapidKey.Bytes()), Contact: "mailto:push@example.test", AllowedOrigins: []string{server.URL}})
	if err != nil {
		t.Fatal(err)
	}
	device := WebPushSubscription{Endpoint: server.URL + "/push", P256DH: b64(deviceKey.PublicKey().Bytes()), Auth: b64(auth[:])}
	for _, want := range []error{nil, shared.ErrRateLimited, shared.ErrUnavailable, domain.ErrNotFound} {
		err = a.SendToSubscription(t.Context(), device, ports.PushMessage{Title: "test", Body: "body"})
		if !errors.Is(err, want) {
			t.Fatalf("expected %v, received %v", want, err)
		}
	}
	device.Endpoint = "https://example.test/push"
	if err = a.SendToSubscription(t.Context(), device, ports.PushMessage{}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("disallowed origin %v", err)
	}
}

func b64(data []byte) string { return base64.RawURLEncoding.EncodeToString(data) }

func verifyVAPID(t *testing.T, token string, pub []byte, audience string) {
	t.Helper()
	pieces := strings.Split(token, ".")
	if len(pieces) != 3 {
		t.Error("VAPID JWT format")
		return
	}
	claimsRaw, _ := base64.RawURLEncoding.DecodeString(pieces[1])
	var claims struct {
		Aud, Sub string
		Exp      int64
	}
	if json.Unmarshal(claimsRaw, &claims) != nil || claims.Aud != audience || claims.Sub != "mailto:push@example.test" ||
		claims.Exp <= time.Now().Unix() || claims.Exp > time.Now().Add(24*time.Hour).Unix() {
		t.Errorf("VAPID claims %+v", claims)
	}
	sig, _ := base64.RawURLEncoding.DecodeString(pieces[2])
	key, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), pub)
	hash := sha256.Sum256([]byte(pieces[0] + "." + pieces[1]))
	if err != nil || len(sig) != 64 || !ecdsa.Verify(key, hash[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Error("VAPID signature")
	}
}

func decryptPush(raw []byte, client *ecdh.PrivateKey, auth []byte) ([]byte, error) {
	sender, err := ecdh.P256().NewPublicKey(raw[21:86])
	if err != nil {
		return nil, err
	}
	secret, err := client.ECDH(sender)
	if err != nil {
		return nil, err
	}
	info := "WebPush: info\x00" + string(client.PublicKey().Bytes()) + string(sender.Bytes())
	ikm, err := hkdf.Key(sha256.New, secret, auth, info, 32)
	if err != nil {
		return nil, err
	}
	key, err := hkdf.Key(sha256.New, ikm, raw[:16], "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Key(sha256.New, ikm, raw[:16], "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	body, err := gcm.Open(nil, nonce, raw[86:], nil)
	if err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(bytes.TrimRight(body, "\x00"), []byte{2}), nil
}
