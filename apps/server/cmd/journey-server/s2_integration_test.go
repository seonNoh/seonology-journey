package main

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"image"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/gen2brain/webp"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/calendar"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
	"git.seonology.com/seonology/seonology-journey/apps/server/migrations"
)

func TestSharedODsayQuota(t *testing.T) {
	ctx := integrationContext(t)
	dsn := startPostgres(t, ctx)
	primary, err := postgres.Open(ctx, dsn, migrations.Files)
	must(t, err)
	defer primary.Close()
	secondary, err := postgres.Open(ctx, dsn, migrations.Files)
	must(t, err)
	defer secondary.Close()
	stores := []*postgres.Store{primary, secondary}
	var allowed, limited atomic.Int32
	var group sync.WaitGroup
	const attempts = 80
	for i := range attempts {
		group.Go(func() {
			quota := postgres.ODsayQuota{Store: stores[i%len(stores)]}
			switch err := quota.Take(ctx, "2026-11-29", 30); {
			case err == nil:
				allowed.Add(1)
			case errors.Is(err, domain.ErrRateLimited):
				limited.Add(1)
			default:
				t.Error(err)
			}
		})
	}
	group.Wait()
	if allowed.Load() != 30 || limited.Load() != attempts-30 {
		t.Fatalf("ODsay calls allowed=%d limited=%d", allowed.Load(), limited.Load())
	}
	must(t, (postgres.ODsayQuota{Store: secondary}).Take(ctx, "2026-11-30", 30))
}

func TestSharedGoogleQuota(t *testing.T) {
	ctx := integrationContext(t)
	dsn := startPostgres(t, ctx)
	primary, err := postgres.Open(ctx, dsn, migrations.Files)
	must(t, err)
	defer primary.Close()
	secondary, err := postgres.Open(ctx, dsn, migrations.Files)
	must(t, err)
	defer secondary.Close()
	stores := []*postgres.Store{primary, secondary}
	var allowed atomic.Int32
	var group sync.WaitGroup
	for i := range 40 {
		group.Go(func() {
			switch err := (postgres.GoogleQuota{Store: stores[i%len(stores)]}).TakeN(ctx, "google.matrix", "2026-12-31", 20, 300); {
			case err == nil:
				allowed.Add(1)
			case !errors.Is(err, ports.ErrQuotaExceeded):
				t.Error(err)
			}
		})
	}
	group.Wait()
	if allowed.Load() != 15 {
		t.Fatalf("allowed=%d", allowed.Load())
	}
	quota := postgres.GoogleQuota{Store: primary}
	must(t, quota.TakeN(ctx, "google.text", "2026-12-31", 1, 1))
	must(t, quota.TakeN(ctx, "google.matrix", "2027-01-01", 300, 300))
	for _, tc := range []struct {
		count, limit int
		want         error
	}{{1, 0, ports.ErrQuotaExceeded}, {21, 20, ports.ErrQuotaExceeded}, {0, 1, domain.ErrValidation}} {
		if err := quota.TakeN(ctx, "google.nearby", "2026-12-31", tc.count, tc.limit); !errors.Is(err, tc.want) {
			t.Errorf("count=%d limit=%d: %v", tc.count, tc.limit, err)
		}
	}
}

func TestServerWithoutProviders(t *testing.T) {
	ctx := integrationContext(t)
	dsn := startPostgres(t, ctx)
	issuer, token := jwks(t)
	addr, _ := launchServer(t, ctx, dsn, issuer, minioFixture{})
	waitReady(t, ctx, addr)
	client := apiClient{t: t, ctx: ctx, addr: addr, token: token("admin-1", "seon")}
	client.request("GET", "/healthz", nil, 200, nil)
	client.request("GET", "/readyz", nil, 200, nil)
	for _, entry := range []struct {
		path, method string
		body         any
	}{
		{"/api/v1/integrations/places:search?q=Seoul", "GET", nil},
		{"/api/v1/integrations/lodging:search?q=Seoul", "GET", nil},
		{"/api/v1/integrations/transit:search", "POST", transitRequest("KR", "walk")},
		{"/api/v1/integrations/google-calendar:authorize", "POST", nil},
		{"/api/v1/push/vapid-public-key", "GET", nil},
	} {
		var response struct{ Error struct{ Code string } }
		client.request(entry.method, entry.path, entry.body, 503, &response)
		if response.Error.Code != "PROVIDER_UNAVAILABLE" {
			t.Fatalf("%s returned %q", entry.path, response.Error.Code)
		}
	}
}

func transitRequest(country, mode string) map[string]any {
	origin := map[string]float64{"lat": 37.5665, "lng": 126.978}
	destination := map[string]float64{"lat": 37.5700, "lng": 126.981}
	if country == "JP" {
		origin = map[string]float64{"lat": 35.6812, "lng": 139.7671}
		destination = map[string]float64{"lat": 35.6895, "lng": 139.6917}
	}
	return map[string]any{"country_code": country, "origin": origin, "destination": destination, "modes": []string{mode}}
}

type s2ProviderFixture struct {
	server            *httptest.Server
	exchanges         atomic.Int32
	tmapCalls         atomic.Int32
	googleRoutesCalls atomic.Int32
	placesCalls       atomic.Int32
	rakutenCalls      atomic.Int32
	tourCalls         atomic.Int32
	signedImageCalls  atomic.Int32
	batchCalls        atomic.Int32
	calendarCalls     chan string
	pushCalls         chan string
	challenge         string
	mu                sync.Mutex
	highlights        []string
}

func newS2Providers(t *testing.T) *s2ProviderFixture {
	t.Helper()
	f := &s2ProviderFixture{calendarCalls: make(chan string, 30), pushCalls: make(chan string, 5)}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/token" || strings.HasPrefix(r.URL.Path, "/calendar/"):
			f.calendar(t, w, r)
		case r.URL.Path == "/directions/v2:computeRoutes", r.URL.Path == "/v1/places:searchText", strings.HasPrefix(r.URL.Path, "/tmap/"),
			strings.HasPrefix(r.URL.Path, "/engine/"), strings.HasPrefix(r.URL.Path, "/B551011/KorService2/"):
			f.search(t, w, r)
		case r.URL.Path == "/v1/jobs" || r.URL.Path == "/v1/jobs/s2-album" || r.URL.Path == "/embed/image" || r.URL.Path == "/v1/chat/completions":
			f.photos(t, w, r)
		case r.URL.Path == "/fcm-token":
			writeFixture(w, `{"access_token":"test-fcm-access","token_type":"Bearer","expires_in":3600}`)
		case r.URL.Path == "/v1/projects/fixture/messages:send":
			var body struct {
				Message struct {
					Token string
					Data  map[string]string
				}
			}
			err := json.NewDecoder(r.Body).Decode(&body)
			kind := body.Message.Data["type"]
			if err != nil || kind != "context.alert" && kind != "sync.changed" || r.Header.Get("Authorization") != "Bearer test-fcm-access" {
				t.Errorf("unexpected FCM message %q: %v", kind, err)
			}
			// 변경 신호는 매분 나가므로 알림 수에 넣지 않는다.
			if kind == "context.alert" {
				f.pushCalls <- body.Message.Token
			}
			writeFixture(w, `{"name":"projects/fixture/messages/example"}`)
		default:
			t.Errorf("unexpected provider request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(f.server.Close)
	return f
}

func (f *s2ProviderFixture) calendar(t *testing.T, w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/token":
		if err := r.ParseForm(); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		if r.Form.Get("grant_type") == "authorization_code" {
			f.exchanges.Add(1)
			hash := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
			f.mu.Lock()
			expected := f.challenge
			f.mu.Unlock()
			if base64.RawURLEncoding.EncodeToString(hash[:]) != expected || r.Form.Get("redirect_uri") != calendar.RedirectURI {
				t.Error("PKCE verifier or redirect URI mismatch")
				w.WriteHeader(400)
				return
			}
		}
		writeFixture(w, `{"access_token":"test-access","refresh_token":"test-refresh"}`)
	case "/calendar/v3/users/me/calendarList/primary":
		writeFixture(w, `{"id":"primary@example.test","primary":true,"accessRole":"owner"}`)
	case "/calendar/v3/users/me/calendarList":
		writeFixture(w, `{"items":[{"id":"shared@example.test","summary":"Shared","accessRole":"writer"}]}`)
	default:
		if r.Header.Get("Authorization") != "Bearer test-access" {
			t.Error("Calendar event request missing credential")
		}
		f.calendarCalls <- r.Method + " " + strings.Split(r.URL.Path, "/")[4]
		switch r.Method {
		case http.MethodPost, http.MethodPatch:
			var body struct {
				Start     struct{ DateTime time.Time }
				End       struct{ DateTime time.Time }
				Reminders struct{ Overrides []struct{ Minutes int } }
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil ||
				body.End.DateTime.Sub(body.Start.DateTime) != 21*time.Minute || len(body.Reminders.Overrides) != 1 || body.Reminders.Overrides[0].Minutes != 60 {
				t.Errorf("calendar event duration or alarms do not match: %+v, %v", body, err)
			}
			writeFixture(w, `{"id":"s2-event","etag":"fixture-etag"}`)
		case http.MethodDelete:
			w.WriteHeader(204)
		}
	}
}

func (f *s2ProviderFixture) search(t *testing.T, w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/v1/places:searchText":
		f.placesCalls.Add(1)
		var body struct {
			TextQuery    string
			LanguageCode string
			IncludedType string
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		want := "ja"
		if body.TextQuery == "Seoul" {
			want = "ko"
		}
		if body.LanguageCode != want {
			t.Errorf("Places query %q language %q, want %q", body.TextQuery, body.LanguageCode, want)
		}
		if body.IncludedType == "lodging" {
			writeFixture(w, `{"places":[{"id":"hotel","types":["lodging"],"displayName":{"text":"Hotel"},"location":{"latitude":35.6812,"longitude":139.7671}}]}`)
			return
		}
		if strings.Contains(r.Header.Get("X-Goog-FieldMask"), "PhoneNumber") {
			t.Error("place search requested phone numbers")
		}
		writeFixture(w, `{"places":[{"id":"station","displayName":{"text":"Station"},"formattedAddress":"Station Street","location":{"latitude":35.6812,"longitude":139.7671}}]}`)
	case r.URL.Path == "/directions/v2:computeRoutes":
		f.googleRoutesCalls.Add(1)
		writeFixture(w, `{"routes":[{"duration":"600s","distanceMeters":800,"polyline":{"encodedPolyline":"line"}}]}`)
	case strings.HasPrefix(r.URL.Path, "/tmap/"):
		f.tmapCalls.Add(1)
		data, err := os.ReadFile("../../internal/adapters/outbound/transit/testdata/tmap-pedestrian-9.json")
		if err != nil {
			t.Error(err)
		}
		writeFixture(w, string(data))
	case strings.HasPrefix(r.URL.Path, "/B551011/KorService2/"):
		f.tourCalls.Add(1)
		writeFixture(w, `{"response":{"header":{"resultCode":"0000"},"body":{"items":"","numOfRows":10,"pageNo":1,"totalCount":0}}}`)
	case strings.HasPrefix(r.URL.Path, "/engine/api/Travel/SimpleHotelSearch/"):
		f.rakutenCalls.Add(1)
		q := r.URL.Query()
		if q.Get("latitude") != "35.6812" || q.Get("longitude") != "139.7671" || q.Get("datumType") != "1" || q.Get("searchRadius") != "3" {
			t.Error("Rakuten coordinate search")
		}
		writeFixture(w, `{"pagingInfo":{"page":1,"pageCount":1},"hotels":[{"hotel":[{"hotelBasicInfo":{"hotelNo":123,"hotelName":"Rakuten Hotel","latitude":35.6812,"longitude":139.7671}}]}]}`)
	}
}

func (f *s2ProviderFixture) photos(t *testing.T, w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/v1/jobs") && r.Header.Get("Authorization") != "Bearer fixture-colab" {
		t.Error("Colab request missing authorization")
		w.WriteHeader(401)
		return
	}
	switch r.URL.Path {
	case "/v1/chat/completions":
		writeFixture(w, `{"choices":[{"finish_reason":"stop","message":{"content":"{\"scene\":\"scenery\",\"tags\":[\"test\"],\"caption\":\"Photo\",\"score\":0.8}"}}]}`)
	case "/embed/image":
		var input struct{ Images []struct{ URL string } }
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil || len(input.Images) != 1 {
			t.Errorf("embedding request: %v", err)
			w.WriteHeader(400)
			return
		}
		signed, err := url.Parse(input.Images[0].URL)
		if err != nil || signed.Query().Get("X-Amz-Expires") != "300" || !strings.HasPrefix(signed.Path, "/"+bucket+"/trips/") {
			t.Error("image URL does not have the required prefix and expiration")
			w.WriteHeader(400)
			return
		}
		resp, err := http.Get(signed.String())
		if err != nil {
			t.Error("signed image could not be downloaded")
			w.WriteHeader(500)
			return
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Errorf("signed image returned %d", resp.StatusCode)
		}
		f.signedImageCalls.Add(1)
		vector := make([]float32, 1024)
		vector[0] = 1
		_ = json.NewEncoder(w).Encode(map[string]any{"model": "jinaai/jina-clip-v2", "dimensions": 1024, "embeddings": [][]float32{vector}})
	case "/v1/jobs":
		var input struct {
			JobType string `json:"job_type"`
			Params  struct {
				TripID string `json:"trip_id"`
				Photos []struct {
					MediaID string `json:"media_id"`
					URL     string
				}
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil || input.JobType != "journey-album-curation" || len(input.Params.Photos) != 200 || input.Params.TripID == "" {
			t.Errorf("Colab format: type=%s count=%d err=%v", input.JobType, len(input.Params.Photos), err)
			w.WriteHeader(400)
			return
		}
		f.mu.Lock()
		f.highlights = []string{input.Params.Photos[1].MediaID, input.Params.Photos[0].MediaID}
		f.mu.Unlock()
		f.batchCalls.Add(1)
		writeFixture(w, `{"job_id":"s2-album","job_type":"journey-album-curation","status":"queued"}`)
	case "/v1/jobs/s2-album":
		f.mu.Lock()
		defer f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"job_id": "s2-album", "job_type": "journey-album-curation", "status": "succeeded",
			"result": map[string]any{"highlight_media_ids": f.highlights, "cover_media_id": f.highlights[0], "failed_media_ids": []string{}}})
	}
}

func writeFixture(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, body)
}

func TestS2ProviderAndWorkerIntegration(t *testing.T) {
	ctx := integrationContext(t)
	dsn := startPostgres(t, ctx)
	fixture := startMinIO(t, ctx)
	issuer, token := jwks(t)
	fake := newS2Providers(t)
	var stateKey, encKey [32]byte
	_, err := rand.Read(stateKey[:])
	must(t, err)
	_, err = rand.Read(encKey[:])
	must(t, err)
	fcmKey, err := rsa.GenerateKey(rand.Reader, 2048)
	must(t, err)
	fcmAccount, err := json.Marshal(map[string]string{
		"type": "service_account", "project_id": "fixture", "client_email": "fixture@example.test",
		"private_key": string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(fcmKey)})),
	})
	must(t, err)
	vapid, err := ecdh.P256().GenerateKey(rand.Reader)
	must(t, err)
	base := fake.server.URL
	addr, _ := launchServer(t, ctx, dsn, issuer, minioFixture{},
		"JOURNEY_R2_ENDPOINT=http://"+fixture.endpoint, "JOURNEY_R2_BUCKET="+bucket, "JOURNEY_R2_REGION=us-east-1",
		"JOURNEY_R2_ACCESS_KEY_ID="+fixture.user, "JOURNEY_R2_SECRET_ACCESS_KEY="+fixture.password,
		"JOURNEY_GOOGLE_MAPS_API_KEY=fixture", "JOURNEY_GOOGLE_PLACES_BASE_URL="+base, "JOURNEY_GOOGLE_ROUTES_BASE_URL="+base,
		"JOURNEY_GOOGLE_DAILY_LIMITS=autocomplete=300,text=150,nearby=30,details=30,photo=30,matrix=300",
		"JOURNEY_TMAP_APP_KEY=fixture", "JOURNEY_TMAP_BASE_URL="+base,
		"JOURNEY_RAKUTEN_APP_ID=fixture", "JOURNEY_RAKUTEN_ACCESS_KEY=fixture", "JOURNEY_RAKUTEN_BASE_URL="+base,
		"JOURNEY_TOURAPI_SERVICE_KEY_KO=fixture", "JOURNEY_TOURAPI_BASE_URL="+base,
		"JOURNEY_GOOGLE_OAUTH_CLIENT_ID=fixture", "JOURNEY_GOOGLE_OAUTH_CLIENT_SECRET=fixture", "JOURNEY_GOOGLE_OAUTH_TOKEN_URL="+base+"/token",
		"JOURNEY_GOOGLE_CALENDAR_BASE_URL="+base, "JOURNEY_CALENDAR_STATE_KEY="+base64.StdEncoding.EncodeToString(stateKey[:]),
		"JOURNEY_CALENDAR_TOKEN_ENC_KEY="+base64.StdEncoding.EncodeToString(encKey[:]),
		"JOURNEY_LITELLM_BASE_URL="+base, "JOURNEY_LITELLM_API_KEY=fixture", "JOURNEY_UIEMBED_BASE_URL="+base, "JOURNEY_COLAB_JOBS_BASE_URL="+base,
		"JOURNEY_COLAB_JOBS_TOKEN=fixture-colab",
		"JOURNEY_FCM_SERVICE_ACCOUNT_JSON="+string(fcmAccount), "JOURNEY_FCM_BASE_URL="+base, "JOURNEY_FCM_TOKEN_URL="+base+"/fcm-token",
		"JOURNEY_VAPID_PRIVATE_KEY="+base64.RawURLEncoding.EncodeToString(vapid.Bytes()), "JOURNEY_VAPID_CONTACT=ops@example.test") // gitleaks:allow 테스트마다 새로 만드는 VAPID 키
	waitReady(t, ctx, addr)
	client := apiClient{t: t, ctx: ctx, addr: addr, token: token("admin-1", "seon")}
	other := apiClient{t: t, ctx: ctx, addr: addr, token: token("admin-2", "kkogu")}
	conn, err := pgx.Connect(ctx, dsn)
	must(t, err)
	defer func() { _ = conn.Close(ctx) }()
	var trip struct {
		Trip struct {
			ID      string
			Version int
		}
		Days []struct{ ID string }
	}
	client.request("POST", "/api/v1/trips", map[string]any{"title": "S2", "start_date": "2026-11-29", "end_date": "2026-11-30", "status": "ongoing"}, 201, &trip)
	path := "/api/v1/trips/" + trip.Trip.ID
	t.Run("HTTP search adapters, language, cache and editable snapshots", func(t *testing.T) {
		client.t = t
		verifyS2Search(t, client, conn, ctx, fake, path, trip.Days[0].ID)
	})
	t.Run("OAuth and calendar transition", func(t *testing.T) {
		client.t, other.t = t, t
		verifyS2Calendar(t, client, other, conn, ctx, fake, path, trip.Days[0].ID, stateKey[:])
	})
	t.Run("failed job redaction and retry", func(t *testing.T) {
		client.t = t
		verifyS2FailedJobs(t, client, conn, ctx, path, trip.Trip.ID)
	})
	t.Run("push registration and offline delivery", func(t *testing.T) {
		client.t, other.t = t, t
		verifyS2Push(t, client, other, conn, ctx, vapid, fake, path, trip.Trip.ID)
	})
	t.Run("EXIF, media analysis and highlights", func(t *testing.T) {
		client.t = t
		verifyS2Photo(t, client, conn, ctx, fake, fixture, path, trip.Trip.ID, trip.Days[0].ID, trip.Trip.Version)
	})
}

func eventually(t *testing.T, test func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for !test() {
		if time.Now().After(deadline) {
			t.Fatal("condition did not become true")
		}
		time.Sleep(75 * time.Millisecond)
	}
}

func runSQL(t *testing.T, ctx context.Context, conn *pgx.Conn, sql string, args ...any) {
	t.Helper()
	_, err := conn.Exec(ctx, sql, args...)
	must(t, err)
}

func newFixtureID(t *testing.T) string {
	t.Helper()
	id, err := uuid.NewV7()
	must(t, err)
	return id.String()
}

func nextCalendarCall(t *testing.T, f *s2ProviderFixture, want string) {
	t.Helper()
	select {
	case actual := <-f.calendarCalls:
		if actual != want {
			t.Fatalf("calendar call %q, want %q", actual, want)
		}
	case <-time.After(18 * time.Second):
		t.Fatalf("calendar call timed out: %s", want)
	}
}

func verifyS2Calendar(t *testing.T, client, other apiClient, conn *pgx.Conn, ctx context.Context, f *s2ProviderFixture, trip, day string, key []byte) {
	t.Helper()
	const calendarPath = "/api/v1/integrations/google-calendar"
	var auth struct{ AuthorizationURL string }
	client.request("POST", calendarPath+":authorize", nil, 200, &auth)
	location, err := url.Parse(auth.AuthorizationURL)
	must(t, err)
	q := location.Query()
	state := q.Get("state")
	if q.Get("access_type") != "offline" || q.Get("prompt") != "consent" || q.Get("code_challenge_method") != "S256" ||
		q.Get("scope") != calendar.EventsScope+" "+calendar.CalendarListScope || len(state) == 0 {
		t.Fatal("incorrect authorization URL")
	}
	f.mu.Lock()
	f.challenge = q.Get("code_challenge")
	f.mu.Unlock()
	connect := func(api apiClient, value string, status int) {
		api.request("POST", calendarPath+":connect", map[string]string{"code": "test-code", "state": value}, status, nil)
	}
	connect(other, state, 400)
	connect(client, state+"!", 400)
	expired := calendarOAuth{key: key}
	body := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`{"sub":"admin-1","exp":%d,"nonce":"expired"}`, time.Now().Add(-time.Second).Unix())))
	connect(client, body+"."+base64.RawURLEncoding.EncodeToString(expired.sign("state", body)), 400)
	connect(client, state, 200)
	connect(client, state, 400)
	if f.exchanges.Load() != 1 {
		t.Fatalf("code exchanges = %d", f.exchanges.Load())
	}
	var card struct {
		ID      string
		Version int
	}
	client.request("POST", trip+"/cards", map[string]any{"category": "transit", "title": "Rail", "day_id": day, "start_at": "2026-11-29T10:00:00+09:00",
		"details": map[string]any{"category": "transit", "mode": "rail", "duration_min": 21}}, 201, &card)
	nextCalendarCall(t, f, "POST primary")
	eventually(t, func() bool {
		var count int
		must(t, conn.QueryRow(ctx, "SELECT count(*) FROM calendar_event_mappings WHERE card_id=$1", card.ID).Scan(&count))
		return count == 1
	})
	client.request("PATCH", "/api/v1/cards/"+card.ID, map[string]any{"version": card.Version, "title": "Rail edited"}, 200, nil)
	nextCalendarCall(t, f, "PATCH primary")
	client.request("PATCH", calendarPath, map[string]any{"targetCalendarId": "shared@example.test"}, 200, nil)
	var count int
	must(t, conn.QueryRow(ctx, "SELECT count(*) FROM outbox_jobs WHERE job_type='calendar.move_event' AND trip_id IS NOT NULL").Scan(&count))
	if count != 1 {
		t.Fatalf("move jobs=%d", count)
	}
	nextCalendarCall(t, f, "DELETE primary@example.test")
	nextCalendarCall(t, f, "POST shared@example.test")
	eventually(t, func() bool {
		var pending bool
		must(t, conn.QueryRow(ctx, "SELECT transition_id IS NOT NULL FROM calendar_connections WHERE user_sub='admin-1'").Scan(&pending))
		return !pending
	})
	client.request("DELETE", calendarPath, nil, 204, nil)
	nextCalendarCall(t, f, "DELETE shared@example.test")
	eventually(t, func() bool {
		var count int
		must(t, conn.QueryRow(ctx, "SELECT count(*) FROM calendar_connections").Scan(&count))
		return count == 0
	})
	must(t, conn.QueryRow(ctx, "SELECT count(*) FROM calendar_event_mappings WHERE card_id=$1", card.ID).Scan(&count))
	if count != 0 {
		t.Fatal("calendar mappings survived disconnect")
	}
}

func verifyS2Search(t *testing.T, client apiClient, conn *pgx.Conn, ctx context.Context, f *s2ProviderFixture, trip, day string) {
	t.Helper()
	var place struct {
		Items []struct {
			ID, Name, Address string
			Geom              map[string]float64
		}
	}
	client.requestWithLanguage("GET", "/api/v1/integrations/places:search?q=Tokyo&country=JP", nil, 200, &place, "en-US,ja-JP;q=0.8,ko;q=0.1")
	if len(place.Items) != 1 || place.Items[0].Geom == nil {
		t.Fatalf("place search=%+v", place)
	}
	lodging := "/api/v1/integrations/lodging:search?q=Tokyo&country=JP"
	for range 2 {
		client.requestWithLanguage("GET", lodging, nil, 200, nil, "ja")
		client.request("GET", "/api/v1/integrations/lodging:search?q=Seoul&country=KR", nil, 200, nil)
	}
	var walk, drive struct {
		Items []struct {
			DistanceM   int `json:"distance_m"`
			DurationMin int `json:"duration_min"`
			Polyline    string
		}
	}
	for range 2 {
		client.request("POST", "/api/v1/integrations/transit:search", transitRequest("KR", "walk"), 200, &walk)
		client.request("POST", "/api/v1/integrations/transit:search", transitRequest("JP", "car"), 200, &drive)
	}
	if len(walk.Items) != 1 || walk.Items[0].DistanceM <= 0 || len(drive.Items) != 1 || drive.Items[0].DistanceM != 800 ||
		f.googleRoutesCalls.Load() != 2 || f.tmapCalls.Load() != 1 || f.rakutenCalls.Load() != 1 || f.tourCalls.Load() != 1 {
		t.Fatalf("distance/cache: TMAP=%d Google Routes=%d Rakuten=%d TourAPI=%d", f.tmapCalls.Load(), f.googleRoutesCalls.Load(), f.rakutenCalls.Load(), f.tourCalls.Load())
	}
	var cached int
	must(t, conn.QueryRow(ctx, `SELECT count(*) FROM provider_cache WHERE provider NOT IN ('tmap','rakuten_travel','korea_tourapi')`).Scan(&cached))
	if cached != 0 {
		t.Fatal("unexpected provider cache")
	}
	var routeCard struct {
		ID      string
		Version int
		Details map[string]any
	}
	client.request("POST", trip+"/cards", map[string]any{"category": "transit", "title": "Walk", "day_id": day, "external_provider": "tmap", "details": map[string]any{"category": "transit", "mode": "walk", "walking_duration_min": walk.Items[0].DurationMin, "walking_distance_m": walk.Items[0].DistanceM, "polyline": walk.Items[0].Polyline}}, 201, &routeCard)
	if routeCard.Details["polyline"] != nil || routeCard.Details["walking_distance_m"] != float64(walk.Items[0].DistanceM) {
		t.Fatalf("walking snapshot %+v", routeCard.Details)
	}
	point := place.Items[0]
	var card struct {
		ID, Phone string
		Version   int
	}
	client.request("POST", trip+"/cards", map[string]any{"category": "schedule", "title": point.Name, "place_name": point.Name, "address": point.Address, "phone": "+81300000000", "geom": point.Geom,
		"external_provider": "google_places", "external_place_id": point.ID, "details": map[string]string{"category": "schedule"}}, 201, &card)
	if card.Phone != "+81300000000" {
		t.Fatal("place phone was not saved")
	}
	var fetched time.Time
	source := func(want string) {
		t.Helper()
		var got string
		must(t, conn.QueryRow(ctx, "SELECT coord_source,coord_fetched_at FROM plan_cards WHERE id=$1", card.ID).Scan(&got, &fetched))
		if got != want {
			t.Fatalf("coordinate source=%q, want %q", got, want)
		}
	}
	source("google")
	created := fetched
	client.request("PATCH", "/api/v1/cards/"+card.ID, map[string]any{"version": card.Version, "phone": "edited"}, 200, &card)
	if card.Phone != "edited" {
		t.Fatal("place phone could not be edited")
	}
	source("google")
	if !fetched.Equal(created) {
		t.Fatal("editing a phone number renewed the coordinates")
	}
	// Google 장소와 이어진 저장된 장소로 바꾸고, 다시 직접 찍은 좌표로 바꾼다.
	saved := newFixtureID(t)
	runSQL(t, ctx, conn, `INSERT INTO places (id,source,source_id,name,category,country_code,geom,google_place_id)
		VALUES ($1,'overture','fixture','Saved','other','JP',ST_SetSRID(ST_MakePoint(139.5,35.5),4326)::geography,'saved-google')`, saved)
	client.request("PATCH", "/api/v1/cards/"+card.ID, map[string]any{"version": card.Version, "external_provider": "google", "external_place_id": "saved-google",
		"geom": map[string]float64{"lat": 35.5, "lng": 139.5}}, 200, &card)
	source("google")
	var linked *string
	must(t, conn.QueryRow(ctx, "SELECT place_id::text FROM plan_cards WHERE id=$1", card.ID).Scan(&linked))
	if !fetched.After(created) || linked == nil || *linked != saved {
		t.Fatalf("fetched=%s linked=%v", fetched, linked)
	}
	client.request("PATCH", "/api/v1/cards/"+card.ID, map[string]any{"version": card.Version, "external_provider": nil, "external_place_id": nil,
		"geom": map[string]float64{"lat": 35.6, "lng": 139.6}}, 200, &card)
	source("user")
	client.request("PATCH", "/api/v1/cards/"+card.ID, map[string]any{"version": card.Version, "geom": nil}, 200, &card)
	var cleared bool
	must(t, conn.QueryRow(ctx, "SELECT coord_source IS NULL AND coord_fetched_at IS NULL AND place_id IS NULL FROM plan_cards WHERE id=$1", card.ID).Scan(&cleared))
	if !cleared {
		t.Fatal("removed coordinates kept their source")
	}
}

func verifyS2FailedJobs(t *testing.T, client apiClient, conn *pgx.Conn, ctx context.Context, trip, id string) {
	t.Helper()
	job := newFixtureID(t)
	runSQL(t, ctx, conn, `INSERT INTO outbox_jobs (id,trip_id,job_type,payload,status,attempts,max_attempts,last_error)
	VALUES ($1,$2,'fixture.failure','{}','dead',6,6,'provider private response')`, job, id)
	var jobs struct{ Items []struct{ ID, Reason string } }
	client.request("GET", trip+"/jobs/failed", nil, 200, &jobs)
	if len(jobs.Items) != 1 || jobs.Items[0].ID != job || jobs.Items[0].Reason != "JOB_FAILED" {
		t.Fatalf("failed jobs=%+v", jobs)
	}
	client.request("POST", trip+"/jobs/"+job+"/retry", nil, 202, nil)
	var attempts int
	var status string
	must(t, conn.QueryRow(ctx, "SELECT attempts,status FROM outbox_jobs WHERE id=$1", job).Scan(&attempts, &status))
	if attempts > 1 || status == "dead" {
		t.Fatalf("retry state=%s attempts=%d", status, attempts)
	}
	client.request("POST", trip+"/jobs/"+job+"/retry", nil, 404, nil)
}

func sendLocation(t *testing.T, ctx context.Context, room *websocket.Conn, lat, lng float64) {
	t.Helper()
	body, err := json.Marshal(map[string]any{"type": "presence.location", "data": map[string]any{
		"lat": lat, "lng": lng, "accuracy_m": 10, "recorded_at": time.Now().UTC(),
	}})
	must(t, err)
	must(t, room.Write(ctx, websocket.MessageText, body))
}

func verifyS2Push(t *testing.T, client, other apiClient, conn *pgx.Conn, ctx context.Context, key *ecdh.PrivateKey, f *s2ProviderFixture, tripPath, tripID string) {
	t.Helper()
	var public struct{ PublicKey string }
	client.request("GET", "/api/v1/push/vapid-public-key", nil, 200, &public)
	if public.PublicKey != base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()) {
		t.Fatal("incorrect VAPID public key")
	}
	var native, web struct{ DeviceID string }
	client.request("POST", "/api/v1/push/devices", map[string]string{"provider": "fcm", "token": "fixture_fcm_token"}, 201, &native)
	client.request("POST", "/api/v1/push/devices", map[string]string{"provider": "web_push", "endpoint": "https://fcm.googleapis.com/fcm/send/fixture",
		"p256dh": public.PublicKey, "auth": base64.RawURLEncoding.EncodeToString(make([]byte, 16))}, 201, &web)
	if native.DeviceID == "" || web.DeviceID == "" || native.DeviceID == web.DeviceID {
		t.Fatal("missing device IDs")
	}
	other.request("DELETE", "/api/v1/push/devices/"+native.DeviceID, nil, 404, nil)
	client.request("DELETE", "/api/v1/push/devices/"+web.DeviceID, nil, 204, nil)
	var online struct{ DeviceID string }
	client.request("POST", "/api/v1/push/devices", map[string]string{"provider": "fcm", "token": "fixture_online_token"}, 201, &online)
	room := dialRoom(t, ctx, client.addr, tripID+"?deviceId="+online.DeviceID, client.token)
	defer func() { _ = room.CloseNow() }()
	eventually(t, func() bool {
		var registered bool
		must(t, conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM push_device_sessions WHERE device_id=$1)", online.DeviceID).Scan(&registered))
		return registered
	})
	client.request("POST", tripPath+"/cards", map[string]any{"category": "visit_candidate", "title": "Nearby",
		"geom": map[string]float64{"lat": 35.6812, "lng": 139.7671}, "details": map[string]string{"category": "visit_candidate"}}, 201, nil)
	// 조회는 알림을 만들지 않고, 위치를 보낼 때만 만든다.
	client.request("GET", tripPath+"/context/here?lat=35.6812&lng=139.7671", nil, 200, nil)
	var queued int
	must(t, conn.QueryRow(ctx, "SELECT count(*) FROM outbox_jobs WHERE trip_id=$1 AND job_type='push.context_alert'", tripID).Scan(&queued))
	if queued != 0 {
		t.Fatalf("GET queued %d alerts", queued)
	}
	sendLocation(t, ctx, room, 35.6812, 139.7671)
	select {
	case token := <-f.pushCalls:
		if token != "fixture_fcm_token" {
			t.Fatalf("unexpected push target %s", token)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("FCM delivery timed out")
	}
	eventually(t, func() bool {
		var count int
		must(t, conn.QueryRow(ctx, "SELECT count(*) FROM outbox_jobs WHERE trip_id=$1 AND job_type='push.context_alert' AND status='done'", tripID).Scan(&count))
		return count == 2
	})
	if len(f.pushCalls) != 0 {
		t.Fatal("connected device received a push")
	}
	client.request("DELETE", "/api/v1/push/devices/"+native.DeviceID, nil, 204, nil)
	client.request("DELETE", "/api/v1/push/devices/"+online.DeviceID, nil, 204, nil)
	var remaining int
	must(t, conn.QueryRow(ctx, "SELECT count(*) FROM push_devices").Scan(&remaining))
	if remaining != 0 {
		t.Fatalf("device rows=%d", remaining)
	}
}

func verifyS2Photo(t *testing.T, client apiClient, conn *pgx.Conn, ctx context.Context, f *s2ProviderFixture, fixture minioFixture, path, trip, day string, version int) {
	t.Helper()
	var card struct{ ID string }
	client.request("POST", path+"/cards", map[string]any{"category": "schedule", "title": "Exif match", "day_id": day,
		"start_at": "2026-11-29T10:00:00+09:00", "end_at": "2026-11-29T10:45:00+09:00", "geom": map[string]float64{"lat": 35.5, "lng": 139.5},
		"details": map[string]string{"category": "schedule"}}, 201, &card)
	photoID := newFixtureID(t)
	object := "trips/" + trip + "/" + photoID + "/original.jpg"
	data := fixtureJPEG(t)
	must(t, fixture.storage.PutObject(ctx, object, "image/jpeg", strings.NewReader(string(data))))
	// 4단계까지의 썸네일은 trips/에 있다. 분석은 썸네일이 있는 사진만 처리한다.
	thumbnail := "trips/" + trip + "/" + photoID + "/thumb-1600.webp"
	var encoded strings.Builder
	must(t, webp.Encode(&encoded, image.NewNRGBA(image.Rect(0, 0, 1200, 1600)), webp.Options{Quality: 80}))
	must(t, fixture.storage.PutObject(ctx, thumbnail, "image/webp", strings.NewReader(encoded.String())))
	runSQL(t, ctx, conn, `INSERT INTO media_items (id,trip_id,uploader_sub,media_type,r2_original_key,r2_thumb_lg_key,sha256_hex,mime_type,byte_size,ai_status)
	VALUES ($1,$2,'admin-1','photo',$3,$4,$5,'image/jpeg',$6,'pending')`, photoID, trip, object, thumbnail, fmt.Sprintf("%x", sha256.Sum256(data)), len(data)) // gitleaks:allow 열 이름
	runSQL(t, ctx, conn, `INSERT INTO outbox_jobs (id,job_type,dedup_key,payload) VALUES
		($1,'media.analyze',$3,to_jsonb($3::text)),($2,'media.extract_exif','media.extract_exif:'||$3,to_jsonb($3::text))`, newFixtureID(t), newFixtureID(t), photoID)
	defer func() {
		if !t.Failed() {
			return
		}
		var jobs []string
		if err := conn.QueryRow(ctx, `SELECT coalesce(array_agg(job_type||':'||status||':'||coalesce(last_error,'')),ARRAY[]::text[])
			FROM outbox_jobs WHERE payload=to_jsonb($1::text) OR trip_id=$2`, photoID, trip).Scan(&jobs); err == nil {
			t.Logf("photo and trip jobs: %v", jobs)
		}
	}()
	eventually(t, func() bool {
		var status string
		var matched *string
		var hasEmbedding bool
		must(t, conn.QueryRow(ctx, "SELECT ai_status,card_id::text,embedding IS NOT NULL FROM media_items WHERE id=$1", photoID).Scan(&status, &matched, &hasEmbedding))
		return status == "done" && matched != nil && *matched == card.ID && hasEmbedding
	})
	if f.signedImageCalls.Load() != 1 {
		t.Fatalf("signed photo calls=%d", f.signedImageCalls.Load())
	}
	for i := range 199 {
		id := newFixtureID(t)
		runSQL(t, ctx, conn, `INSERT INTO media_items (id,trip_id,uploader_sub,media_type,r2_original_key,sha256_hex,mime_type,byte_size,ai_status)
		VALUES ($1,$2,'admin-1','photo',$3,$4,'image/jpeg',1,'done')`, id, trip, "trips/"+trip+"/"+id+"/original.jpg", fmt.Sprintf("%064x", i+1))
	}
	client.request("PATCH", path, map[string]any{"version": version, "status": "completed"}, 200, nil)
	eventually(t, func() bool {
		var count int
		must(t, conn.QueryRow(ctx, "SELECT count(*) FROM trip_highlights WHERE trip_id=$1", trip).Scan(&count))
		return count == 2
	})
	var highlights []struct{ ID string }
	client.request("GET", path+"/media/highlights", nil, 200, &highlights)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.batchCalls.Load() != 1 || len(highlights) != 2 || highlights[0].ID != f.highlights[0] || highlights[1].ID != f.highlights[1] {
		t.Fatalf("highlights=%+v", highlights)
	}
}
