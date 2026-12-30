package calendar

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	shared "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider/providertest"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

func calendarConfig(t *testing.T) GoogleCalendarV3Config {
	t.Helper()
	var key [32]byte
	if _, err := rand.Read(key[:]); err != nil {
		t.Fatal(err)
	}
	return GoogleCalendarV3Config{ClientID: "fixture-client", ClientSecret: "fixture-secret", TokenEncryptionKey: base64.RawStdEncoding.EncodeToString(key[:]),
		DefaultDurations: map[domain.CardCategory]time.Duration{domain.CategoryTransit: 90 * time.Minute, domain.CategorySchedule: 30 * time.Minute}}
}

func TestCalendarRefreshTokenEncryption(t *testing.T) {
	cfg := calendarConfig(t)
	a, err := NewGoogleCalendarV3Adapter(cfg)
	if err != nil {
		t.Fatal(err)
	}
	token := "synthetic-test-input"
	sealed, err := a.EncryptRefreshToken(token)
	if err != nil {
		t.Fatal(err)
	}
	again, err := a.EncryptRefreshToken(token)
	if err != nil || bytes.Equal(sealed, again) || bytes.Contains(sealed, []byte(token)) {
		t.Fatal("encryption nonce or plaintext exposure")
	}
	wrong, err := NewGoogleCalendarV3Adapter(calendarConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	tampered := bytes.Clone(sealed)
	tampered[len(tampered)-1] ^= 1
	for _, tc := range []struct {
		name       string
		adapter    *GoogleCalendarV3Adapter
		ciphertext []byte
		want       string
		valid      bool
	}{
		{"valid", a, sealed, token, true}, {"tampered", a, tampered, "", false}, {"truncated", a, sealed[:3], "", false},
		{"empty", a, nil, "", false}, {"wrong key", wrong, sealed, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.adapter.DecryptRefreshToken(tc.ciphertext)
			if got != tc.want || (err == nil) != tc.valid {
				t.Fatalf("result valid=%v error=%v", got == tc.want, err)
			}
		})
	}
	cfg.TokenEncryptionKey = "short"
	if _, err := NewGoogleCalendarV3Adapter(cfg); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("invalid key: %v", err)
	}
}

func calendarCard(t *testing.T) domain.PlanCard {
	t.Helper()
	id, err := domain.ParseID("01890a82-0d79-7000-8000-000000000001")
	if err != nil {
		t.Fatal(err)
	}
	start, err := time.Parse(time.RFC3339, "2026-12-01T09:00:00+09:00")
	if err != nil {
		t.Fatal(err)
	}
	return domain.PlanCard{ID: id, Category: domain.CategoryTransit, Title: "도쿄역 → 교토역", StartAt: &start, Timezone: "Asia/Tokyo", Version: 2,
		Details: &domain.TransitDetails{Mode: shared.Ptr(domain.TransitShinkansen)}}
}

func TestCalendarEventsAndOAuth(t *testing.T) {
	token := providertest.Fixture(t, "google-calendar-2.json")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			if r.Method != "POST" || r.ParseForm() != nil || r.Form.Get("client_id") != "fixture-client" || r.Form.Get("client_secret") != "fixture-secret" {
				t.Error("OAuth form")
			}
			switch r.Form.Get("grant_type") {
			case "authorization_code":
				if r.Form.Get("code") != "fixture-code" || r.Form.Get("redirect_uri") != RedirectURI {
					t.Error("OAuth redirect")
				}
			case "refresh_token":
				if r.Form.Get("refresh_token") != "fixture-refresh-token" {
					t.Error("OAuth refresh")
				}
			default:
				t.Error("OAuth grant")
			}
			providertest.Write(w, token)
			return
		}
		if r.Header.Get("Authorization") != "Bearer fixture-access-token" {
			t.Error("Calendar Bearer authorization")
		}
		if r.Method == "GET" {
			if r.URL.Path != "/calendar/v3/users/me/calendarList" || r.URL.Query().Get("maxResults") != "250" || r.URL.Query().Get("pageToken") != "fixture-page" {
				t.Error("list request")
			}
			providertest.Write(w, []byte(`{"kind":"calendar#calendarList","nextPageToken":"next","items":[{"id":"primary@example.test","summary":"Calendar","primary":true,"timeZone":"Asia/Tokyo","accessRole":"owner"}]}`))
			return
		}
		if !strings.HasPrefix(r.URL.EscapedPath(), "/calendar/v3/calendars/shared%2Fcalendar/events") {
			t.Error("calendar path escaping")
		}
		if r.Method == "PATCH" || r.Method == "DELETE" {
			if r.Header.Get("If-Match") != `"etag-1"` || !strings.HasSuffix(r.URL.Path, "/event-id") {
				t.Error("If-Match or event ID")
			}
		}
		if r.Method == "DELETE" {
			w.WriteHeader(204)
			return
		}
		var body eventInput
		if json.NewDecoder(r.Body).Decode(&body) != nil || body.Start.DateTime != "2026-12-01T09:00:00+09:00" || body.End.DateTime != "2026-12-01T10:30:00+09:00" ||
			body.Start.TimeZone != "Asia/Tokyo" || body.Reminders.UseDefault || body.Status != "confirmed" || body.ExtendedProperties.Private["card_version"] != "2" {
			t.Error("event shape")
		}
		if r.Method == "POST" {
			if body.ID == "" || len(body.Reminders.Overrides) != 1 || body.Reminders.Overrides[0].Minutes != 60 {
				t.Error("event ID/default reminder")
			}
		} else if r.Method != "PATCH" || body.ID != "" || len(body.Reminders.Overrides) != 5 || body.Reminders.Overrides[0].Minutes != 0 ||
			body.Reminders.Overrides[1].Minutes != 40320 {
			t.Error("patch reminders")
		}
		providertest.Write(w, []byte(`{"id":"event-id","etag":"\"etag-1\""}`))
	}))
	defer server.Close()
	cfg := calendarConfig(t)
	cfg.HTTP.BaseURL = server.URL
	cfg.TokenURL = server.URL + "/token"
	a, err := NewGoogleCalendarV3Adapter(cfg)
	if err != nil {
		t.Fatal(err)
	}
	endpoint, err := a.AuthorizationURL("fixture-state")
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Query().Get("scope") != EventsScope+" "+CalendarListScope || u.Query().Get("state") != "fixture-state" || u.Query().Get("access_type") != "offline" {
		t.Fatal("OAuth URL")
	}
	creds, err := a.ExchangeCode(context.Background(), "fixture-code")
	if err != nil {
		t.Fatal(err)
	}
	request := ports.CalendarEventRequest{Credentials: creds, CalendarID: "shared/calendar", Card: calendarCard(t)}
	m, err := a.UpsertCardEvent(context.Background(), request)
	if err != nil || m.GoogleEventID != "event-id" || *m.ETag != `"etag-1"` || m.LastSyncedVer != 2 {
		t.Fatalf("mapping %v %v", m, err)
	}
	request.Card.AlarmMinutes = []int{-1, 40321, 90, 0, 40320, 15}
	request.Mapping = &m
	m, err = a.UpsertCardEvent(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.DeleteCardEvent(context.Background(), creds, m); err != nil {
		t.Fatal(err)
	}
	list, err := a.ListCalendars(context.Background(), creds, ports.PageRequest{Limit: shared.Ptr(251), Cursor: shared.Ptr("fixture-page")})
	if err != nil || len(list.Items) != 1 || !list.Items[0].Primary || *list.Items[0].Timezone != "Asia/Tokyo" || *list.NextCursor != "next" {
		t.Fatalf("calendar list %#v %v", list, err)
	}
}

func TestCalendarExistingEvent(t *testing.T) {
	const card, eventID = "01890a82-0d79-7000-8000-000000000001", "01890a820d7970008000000000000001"
	for _, tc := range []struct {
		name, status, card, version string
		patchStatus                 int
		want                        error
		calls                       string
	}{
		{"되살린 여행의 삭제된 일정", "cancelled", card, "1", 200, nil, "POST GET PATCH"},
		{"버전이 같은 삭제된 일정", "cancelled", card, "2", 200, nil, "POST GET PATCH"},
		{"앞선 버전의 일정", "confirmed", card, "1", 200, nil, "POST GET PATCH"},
		{"응답만 받지 못한 같은 일정", "confirmed", card, "2", 200, nil, "POST GET"},
		{"다른 카드의 일정", "confirmed", "01890a82-0d79-7000-8000-000000000002", "2", 200, domain.ErrVersionConflict, "POST GET"},
		{"조회한 뒤 바뀐 일정", "cancelled", card, "1", 412, domain.ErrVersionConflict, "POST GET PATCH"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/token" {
					providertest.Write(w, []byte(`{"access_token":"fixture"}`))
					return
				}
				calls = append(calls, r.Method)
				if r.Method != http.MethodPost && r.URL.Path != "/calendar/v3/calendars/primary/events/"+eventID {
					t.Errorf("event path %s", r.URL.Path)
				}
				switch r.Method {
				case http.MethodPost:
					w.WriteHeader(http.StatusConflict)
				case http.MethodGet:
					raw, err := json.Marshal(map[string]any{"id": eventID, "etag": "found", "status": tc.status,
						"extendedProperties": map[string]any{"private": map[string]string{"card_id": tc.card, "card_version": tc.version}}})
					if err != nil {
						t.Error(err)
					}
					providertest.Write(w, raw)
				case http.MethodPatch:
					var body eventInput
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.ID != "" || body.Status != "confirmed" ||
						body.ExtendedProperties.Private["card_version"] != "2" || r.Header.Get("If-Match") != "found" {
						t.Errorf("patch %+v, If-Match %q, %v", body, r.Header.Get("If-Match"), err)
					}
					w.WriteHeader(tc.patchStatus)
					providertest.Write(w, []byte(`{"id":"`+eventID+`","etag":"patched"}`))
				}
			}))
			defer server.Close()
			cfg := calendarConfig(t)
			cfg.HTTP.BaseURL, cfg.TokenURL = server.URL, server.URL+"/token"
			a, err := NewGoogleCalendarV3Adapter(cfg)
			if err != nil {
				t.Fatal(err)
			}
			mapping, err := a.UpsertCardEvent(context.Background(), ports.CalendarEventRequest{
				Credentials: ports.CalendarCredentials{RefreshToken: "fixture"}, CalendarID: "primary", Card: calendarCard(t)})
			if !errors.Is(err, tc.want) || strings.Join(calls, " ") != tc.calls {
				t.Fatalf("calls %v, error %v", calls, err)
			}
			if err == nil && (mapping.GoogleEventID != eventID || mapping.LastSyncedVer != 2) {
				t.Fatalf("mapping %+v", mapping)
			}
		})
	}
}

func TestCalendarCategoryAndAllDay(t *testing.T) {
	a, err := NewGoogleCalendarV3Adapter(calendarConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		category domain.CardCategory
		allDay   bool
		offset   time.Duration
		alarm    int
	}{
		{domain.CategoryTransit, false, 90 * time.Minute, 60},
		{domain.CategorySchedule, false, 30 * time.Minute, 30},
		{domain.CategoryLodging, true, 24 * time.Hour, 60},
	} {
		card := calendarCard(t)
		card.Category, card.AllDay = tc.category, tc.allDay
		out, err := a.event(card)
		if err != nil || len(out.Reminders.Overrides) != 1 || out.Reminders.Overrides[0].Minutes != tc.alarm {
			t.Fatalf("event %#v %v", out, err)
		}
		end := card.StartAt.Add(tc.offset)
		if tc.allDay && (out.End.Date != end.Format(time.DateOnly) || out.End.DateTime != "") {
			t.Fatalf("all day %#v", out.End)
		}
		if !tc.allDay && out.End.DateTime != end.Format(time.RFC3339) {
			t.Fatalf("end %#v", out.End)
		}
	}
}

func TestCalendarHTTPFailures(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		want   error
	}{
		{401, "", shared.ErrUnavailable}, {403, `{"error":{"errors":[{"reason":"rateLimitExceeded"}]}}`, shared.ErrRateLimited},
		{412, "", domain.ErrVersionConflict}, {429, "", shared.ErrRateLimited}, {503, "", shared.ErrUnavailable},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/token" {
				providertest.Write(w, []byte(`{"access_token":"fixture"}`))
				return
			}
			w.WriteHeader(tc.status)
			providertest.Write(w, []byte(tc.body))
		}))
		cfg := calendarConfig(t)
		cfg.HTTP.BaseURL = server.URL
		cfg.TokenURL = server.URL + "/token"
		a, err := NewGoogleCalendarV3Adapter(cfg)
		if err != nil {
			server.Close()
			t.Fatal(err)
		}
		err = a.DeleteCardEvent(context.Background(), ports.CalendarCredentials{RefreshToken: "fixture"}, domain.CalendarEventMapping{CalendarID: "primary", GoogleEventID: "fixture"})
		server.Close()
		if !errors.Is(err, tc.want) {
			t.Errorf("status %d: %v", tc.status, err)
		}
	}
}
