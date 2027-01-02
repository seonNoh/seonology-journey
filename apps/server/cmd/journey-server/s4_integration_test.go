package main

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/push"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application"
)

func TestInvalidPushRegistrationCleanup(t *testing.T) {
	ctx := integrationContext(t)
	dsn := startPostgres(t, ctx)
	issuer, token := jwks(t)
	type response struct {
		status    int
		body      string
		retryCode string
	}
	fcm := map[string]response{
		"unregistered": {status: 404, body: `{"error":{"status":"NOT_FOUND","details":[{"@type":"type.googleapis.com/google.firebase.fcm.v1.FcmError","errorCode":"UNREGISTERED"}]}}`},
		"not-found":    {status: 404},
		"invalid-token": {status: 400, body: `{"error":{"status":"INVALID_ARGUMENT","message":"The registration token is not a valid FCM registration token",` +
			`"details":[{"@type":"type.googleapis.com/google.firebase.fcm.v1.FcmError","errorCode":"INVALID_ARGUMENT"}]}}`},
		"invalid-payload": {status: 400, body: `{"error":{"status":"INVALID_ARGUMENT","details":[{"@type":"type.googleapis.com/google.rpc.BadRequest",` +
			`"fieldViolations":[{"field":"message.data[0].value"}]}]}}`, retryCode: "PROVIDER_UNAVAILABLE"},
		"rate-limited": {status: 429, retryCode: "RATE_LIMITED"},
		"unavailable":  {status: 503, retryCode: "PROVIDER_UNAVAILABLE"},
		"timeout":      {retryCode: "PROVIDER_UNAVAILABLE"},
	}
	web := map[string]response{
		"gone":         {status: 410},
		"not-found":    {status: 404},
		"rate-limited": {status: 429, retryCode: "RATE_LIMITED"},
		"unavailable":  {status: 503, retryCode: "PROVIDER_UNAVAILABLE"},
		"timeout":      {retryCode: "PROVIDER_UNAVAILABLE"},
	}
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var entry response
		var ok bool
		switch r.URL.Path {
		case "/token":
			writeFixture(w, `{"access_token":"test-fcm-access","token_type":"Bearer","expires_in":3600}`)
			return
		case "/v1/projects/fixture/messages:send":
			var body struct {
				Message struct{ Token string }
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || r.Header.Get("Authorization") != "Bearer test-fcm-access" {
				t.Errorf("invalid FCM request: %v", err)
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			entry, ok = fcm[body.Message.Token]
		default:
			name, webPush := strings.CutPrefix(r.URL.Path, "/web/")
			if webPush && r.Header.Get("Content-Encoding") == "aes128gcm" {
				entry, ok = web[name]
			}
		}
		if !ok || r.Method != http.MethodPost {
			t.Errorf("unexpected push request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			t.Error(err)
			return
		}
		if entry.status == 0 {
			<-r.Context().Done()
			return
		}
		w.WriteHeader(entry.status)
		_, _ = io.WriteString(w, entry.body)
	}))
	t.Cleanup(upstream.Close)

	fcmKey, err := rsa.GenerateKey(rand.Reader, 2048)
	must(t, err)
	account, err := json.Marshal(map[string]string{
		"type": "service_account", "project_id": "fixture", "client_email": "fixture@example.test",
		"private_key": string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(fcmKey)})),
	})
	must(t, err)
	vapid, err := ecdh.P256().GenerateKey(rand.Reader)
	must(t, err)
	deviceKey, err := ecdh.P256().GenerateKey(rand.Reader)
	must(t, err)
	origins := []string{upstream.URL}
	fcmAdapter, err := push.NewFCMAdapter(push.FCMConfig{
		HTTP:     provider.HTTP{Client: upstream.Client(), BaseURL: upstream.URL, Timeout: time.Second},
		TokenURL: upstream.URL + "/token", ServiceAccountJSON: account,
	})
	must(t, err)
	webAdapter, err := push.NewWebPushAdapter(push.WebPushConfig{
		Client: upstream.Client(), Timeout: time.Second, TTL: time.Minute, AllowedOrigins: origins,
		VAPIDPrivateKey: base64.RawURLEncoding.EncodeToString(vapid.Bytes()), Contact: "ops@example.test",
	})
	must(t, err)
	cfg := config{
		DatabaseURL: dsn, HTTPAddr: freePort(t), MetricsAddr: "127.0.0.1:0",
		Issuer: issuer, JWKSURL: issuer + "/protocol/openid-connect/certs", Audience: "seonology-journey",
		ClientIDs: setOf("journey-web,journey-android"), AdminSubs: setOf("admin-1,admin-2"), JSONLimit: 1 << 20,
		ProviderEnv: func(string) string { return "" }, BoundariesURL: "https://journey.example/areas/",
		ShareBaseURL: "https://journey.example/s/", APIBaseURL: "https://api.journey.example",
	}
	serverCtx, stop := context.WithCancel(ctx)
	stopped := make(chan error, 1)
	go func() {
		stopped <- run(serverCtx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), func(p *application.Providers) {
			p.Push = push.Devices{FCM: fcmAdapter, Web: webAdapter, AllowedOrigins: origins}
		})
	}()
	t.Cleanup(func() {
		stop()
		must(t, <-stopped)
	})
	addr := "http://" + cfg.HTTPAddr
	waitReady(t, ctx, addr)
	client := apiClient{t: t, ctx: ctx, addr: addr, token: token("admin-1", "seon")}
	conn, err := pgx.Connect(ctx, dsn)
	must(t, err)
	defer func() { _ = conn.Close(ctx) }()

	type registered struct {
		name, id, retryCode string
	}
	var devices []registered
	register := func(name, retryCode string, payload map[string]string) {
		var out struct{ DeviceID string }
		client.request(http.MethodPost, "/api/v1/push/devices", payload, http.StatusCreated, &out)
		var exists bool
		must(t, conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM push_devices WHERE id=$1)", out.DeviceID).Scan(&exists))
		if !exists {
			t.Fatalf("%s device registration was not saved", name)
		}
		devices = append(devices, registered{name, out.DeviceID, retryCode})
	}
	for name, entry := range fcm {
		register("fcm/"+name, entry.retryCode, map[string]string{"provider": "fcm", "token": name})
	}
	for name, entry := range web {
		register("web/"+name, entry.retryCode, map[string]string{
			"provider": "web_push", "endpoint": upstream.URL + "/web/" + name,
			"p256dh": base64.RawURLEncoding.EncodeToString(deviceKey.PublicKey().Bytes()), "auth": base64.RawURLEncoding.EncodeToString(make([]byte, 16)),
		})
	}
	var trip struct{ Trip struct{ ID string } }
	client.request(http.MethodPost, "/api/v1/trips", map[string]string{
		"title": "S4", "start_date": "2026-11-29", "end_date": "2026-11-30", "status": "ongoing",
	}, http.StatusCreated, &trip)
	path := "/api/v1/trips/" + trip.Trip.ID
	client.request(http.MethodPost, path+"/cards", map[string]any{"category": "visit_candidate", "title": "Nearby",
		"geom": map[string]float64{"lat": 35.6812, "lng": 139.7671}, "details": map[string]string{"category": "visit_candidate"},
	}, http.StatusCreated, nil)
	sendLocation(t, ctx, dialRoom(t, ctx, addr, trip.Trip.ID, client.token), 35.6812, 139.7671)

	for _, device := range devices {
		t.Run(device.name, func(t *testing.T) {
			var status, code string
			eventually(t, func() bool {
				var attempts int
				err := conn.QueryRow(ctx, `SELECT status, attempts, coalesce(last_error, '') FROM outbox_jobs
					WHERE job_type='push.context_alert' AND payload->>'DeviceID'=$1`, device.id).Scan(&status, &attempts, &code)
				if errors.Is(err, pgx.ErrNoRows) { // 위치는 WebSocket으로 보내므로 작업이 조금 뒤에 등록된다
					return false
				}
				must(t, err)
				return attempts > 0 && (status == "done" || status == "queued")
			})
			var exists bool
			must(t, conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM push_devices WHERE id=$1)", device.id).Scan(&exists))
			wantStatus := "done"
			if device.retryCode != "" {
				wantStatus = "queued"
			}
			if status != wantStatus || code != device.retryCode || exists != (device.retryCode != "") {
				t.Errorf("job status=%s last_error=%q device exists=%t, want status=%s last_error=%q device exists=%t",
					status, code, exists, wantStatus, device.retryCode, device.retryCode != "")
			}
		})
	}
}
