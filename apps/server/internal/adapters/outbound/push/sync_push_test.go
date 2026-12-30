package push

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	shared "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

func TestSyncPushSendsOnlyData(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	account, err := json.Marshal(map[string]string{"type": "service_account", "client_email": "fixture@example.test", "project_id": "fixture", "private_key_id": "fixture",
		"private_key": string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))})
	if err != nil {
		t.Fatal(err)
	}
	status, tokens := http.StatusOK, 0
	var sent map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/token" {
			tokens++
			_, _ = io.WriteString(w, `{"access_token":"fixture-bearer","expires_in":3600,"token_type":"Bearer"}`)
			return
		}
		sent = nil
		if err := json.NewDecoder(r.Body).Decode(&sent); err != nil {
			t.Error(err)
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"name":"projects/fixture/messages/1"}`)
	}))
	defer server.Close()
	adapter, err := NewFCMAdapter(FCMConfig{HTTP: shared.HTTP{BaseURL: server.URL}, TokenURL: server.URL + "/token", ServiceAccountJSON: account})
	if err != nil {
		t.Fatal(err)
	}
	devices := Devices{FCM: adapter}
	if !devices.SyncPushEnabled() || (Devices{}).SyncPushEnabled() {
		t.Fatal("SyncPushEnabled")
	}
	if err := devices.SendSyncPush(t.Context(), "device", 1234); err != nil {
		t.Fatal(err)
	}
	// notification이 있으면 앱이 꺼져 있을 때 앱의 코드 대신 빈 알림이 표시된다.
	want := map[string]any{"message": map[string]any{"token": "device",
		"data":    map[string]any{"type": "sync.changed", "seq": "1234"},
		"android": map[string]any{"collapse_key": "sync", "priority": "normal"}}}
	if !reflect.DeepEqual(sent, want) {
		t.Fatalf("message %v", sent)
	}

	if _, err := adapter.SendDataToToken(t.Context(), "device", DataMessage{Data: map[string]string{"type": "x"}, Priority: DataPriorityHigh}); err != nil {
		t.Fatal(err)
	}
	if android := sent["message"].(map[string]any)["android"]; !reflect.DeepEqual(android, map[string]any{"priority": "high"}) {
		t.Fatalf("android %v", android)
	}

	status = http.StatusNotFound
	if err := devices.SendSyncPush(t.Context(), "device", 1); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("revoked token: %v", err)
	}
	status = http.StatusUnauthorized
	if err := devices.SendSyncPush(t.Context(), "device", 1); !errors.Is(err, shared.ErrUnavailable) {
		t.Fatalf("401: %v", err)
	}
	status = http.StatusOK
	if err := devices.SendSyncPush(t.Context(), "device", 1); err != nil || tokens != 2 {
		t.Fatalf("after 401: %v, %d token requests", err, tokens)
	}

	for _, message := range []DataMessage{{}, {Data: map[string]string{"google.x": "1"}}, {Data: map[string]string{"type": "x"}, Priority: "urgent"}} {
		if _, err := adapter.SendDataToToken(t.Context(), "device", message); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%+v: %v", message, err)
		}
	}
	if err := (Devices{}).SendSyncPush(t.Context(), "device", 1); !errors.Is(err, domain.ErrProviderUnavailable) {
		t.Fatalf("without FCM: %v", err)
	}
}
