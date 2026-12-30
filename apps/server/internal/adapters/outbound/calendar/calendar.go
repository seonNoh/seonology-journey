package calendar

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	shared "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const (
	EventsScope       = "https://www.googleapis.com/auth/calendar.events"
	CalendarListScope = "https://www.googleapis.com/auth/calendar.calendarlist.readonly"
	RedirectURI       = "https://journey.seonology.com/settings/calendar/callback"
)

var ErrNotConfigured = shared.ErrNotConfigured

type GoogleCalendarV3Config struct {
	HTTP                                       shared.HTTP
	TokenURL                                   string
	ClientID, ClientSecret, TokenEncryptionKey string
	DefaultDurations                           map[domain.CardCategory]time.Duration
}

func (cfg GoogleCalendarV3Config) Validate() error {
	if cfg.ClientID == "" || cfg.ClientSecret == "" || decodeKey(cfg.TokenEncryptionKey) == nil ||
		(cfg.HTTP.BaseURL != "" && !shared.HTTPURL(cfg.HTTP.BaseURL)) ||
		(cfg.TokenURL != "" && !shared.HTTPURL(cfg.TokenURL)) {
		return ErrNotConfigured
	}
	for _, d := range cfg.DefaultDurations {
		if d <= 0 {
			return domain.ErrValidation
		}
	}
	return nil
}

type GoogleCalendarV3Adapter struct {
	http, tokenHTTP        shared.HTTP
	clientID, clientSecret string
	cipher                 cipher.AEAD
	defaultDurations       map[domain.CardCategory]time.Duration
}

var _ ports.CalendarPort = (*GoogleCalendarV3Adapter)(nil)

func NewGoogleCalendarV3Adapter(cfg GoogleCalendarV3Config) (*GoogleCalendarV3Adapter, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(decodeKey(cfg.TokenEncryptionKey))
	if err != nil {
		return nil, ErrNotConfigured
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, ErrNotConfigured
	}
	tokenHTTP := cfg.HTTP
	tokenHTTP.BaseURL = cfg.TokenURL
	duration := make(map[domain.CardCategory]time.Duration, len(cfg.DefaultDurations))
	for category, d := range cfg.DefaultDurations {
		duration[category] = d
	}
	return &GoogleCalendarV3Adapter{http: cfg.HTTP.WithDefault("https://www.googleapis.com"), tokenHTTP: tokenHTTP.WithDefault("https://oauth2.googleapis.com/token"),
		clientID: cfg.ClientID, clientSecret: cfg.ClientSecret, cipher: aead, defaultDurations: duration}, nil
}

func decodeKey(raw string) []byte {
	for _, encoding := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if key, err := encoding.DecodeString(raw); err == nil && len(key) == 32 {
			return key
		}
	}
	return nil
}

const tokenAAD = "journey/google-calendar/refresh-token/v1"

func (a *GoogleCalendarV3Adapter) EncryptRefreshToken(token string) ([]byte, error) {
	if token == "" {
		return nil, domain.ErrValidation
	}
	nonce := make([]byte, a.cipher.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, shared.ErrUnavailable
	}
	return a.cipher.Seal(nonce, nonce, []byte(token), []byte(tokenAAD)), nil
}
func (a *GoogleCalendarV3Adapter) DecryptRefreshToken(encrypted []byte) (string, error) {
	n := a.cipher.NonceSize()
	if len(encrypted) < n+a.cipher.Overhead() {
		return "", domain.ErrValidation
	}
	plain, err := a.cipher.Open(nil, encrypted[:n], encrypted[n:], []byte(tokenAAD))
	if err != nil {
		return "", domain.ErrValidation
	}
	return string(plain), nil
}

func (a *GoogleCalendarV3Adapter) AuthorizationURL(state string) (string, error) {
	return a.AuthorizationURLWithChallenge(state, "")
}

func (a *GoogleCalendarV3Adapter) AuthorizationURLWithChallenge(state, challenge string) (string, error) {
	if state == "" {
		return "", domain.ErrValidation
	}
	q := url.Values{"client_id": {a.clientID}, "redirect_uri": {RedirectURI}, "response_type": {"code"}, "scope": {EventsScope + " " + CalendarListScope},
		"access_type": {"offline"}, "prompt": {"consent"}, "state": {state}}
	if challenge != "" {
		q.Set("code_challenge", challenge)
		q.Set("code_challenge_method", "S256")
	}
	return "https://accounts.google.com/o/oauth2/v2/auth?" + q.Encode(), nil
}

type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
}

func (a *GoogleCalendarV3Adapter) ExchangeCode(ctx context.Context, code string) (ports.CalendarCredentials, error) {
	return a.ExchangeCodeWithVerifier(ctx, code, "")
}

func (a *GoogleCalendarV3Adapter) ExchangeCodeWithVerifier(ctx context.Context, code, verifier string) (ports.CalendarCredentials, error) {
	if code == "" {
		return ports.CalendarCredentials{}, domain.ErrValidation
	}
	q := url.Values{"code": {code}, "redirect_uri": {RedirectURI}, "grant_type": {"authorization_code"}}
	if verifier != "" {
		q.Set("code_verifier", verifier)
	}
	token, err := a.token(ctx, q)
	if err != nil {
		return ports.CalendarCredentials{}, err
	}
	if token.RefreshToken == "" {
		return ports.CalendarCredentials{}, shared.ErrUnavailable
	}
	return ports.CalendarCredentials{RefreshToken: token.RefreshToken}, nil
}

func (a *GoogleCalendarV3Adapter) token(ctx context.Context, q url.Values) (tokenResponse, error) {
	q.Set("client_id", a.clientID)
	q.Set("client_secret", a.clientSecret)
	var v tokenResponse
	err := a.tokenHTTP.Request(ctx, http.MethodPost, "", nil, http.Header{"Content-Type": {"application/x-www-form-urlencoded"}}, q, &v)
	if err == nil && v.AccessToken == "" {
		err = shared.ErrUnavailable
	}
	return v, err
}

func (a *GoogleCalendarV3Adapter) authorized(ctx context.Context, credentials ports.CalendarCredentials, method, path string, q url.Values, etag *string, input, out any) error {
	if credentials.RefreshToken == "" {
		return domain.ErrValidation
	}
	// The refresh and API request share one operation deadline.
	ctx, cancel := context.WithTimeout(ctx, a.http.Timeout)
	defer cancel()
	do := func() error {
		token, err := a.token(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {credentials.RefreshToken}})
		if err != nil {
			return err
		}
		headers := http.Header{"Authorization": {"Bearer " + token.AccessToken}}
		if etag != nil && *etag != "" {
			headers.Set("If-Match", *etag)
		}
		return a.http.Request(ctx, method, path, q, headers, input, out)
	}
	err := do()
	if shared.Status(err) == http.StatusUnauthorized {
		err = do()
	}
	return err
}

type eventTime struct {
	Date     string `json:"date,omitempty"`
	DateTime string `json:"dateTime,omitempty"`
	TimeZone string `json:"timeZone,omitempty"`
}
type reminder struct {
	Method  string `json:"method"`
	Minutes int    `json:"minutes"`
}
type reminders struct {
	UseDefault bool       `json:"useDefault"`
	Overrides  []reminder `json:"overrides"`
}
type eventInput struct {
	ID                 string          `json:"id,omitempty"`
	Status             string          `json:"status"`
	Summary            string          `json:"summary"`
	Location           string          `json:"location"`
	Description        string          `json:"description"`
	Start              eventTime       `json:"start"`
	End                eventTime       `json:"end"`
	Reminders          reminders       `json:"reminders"`
	ExtendedProperties eventProperties `json:"extendedProperties"`
}
type eventProperties struct {
	Private map[string]string `json:"private"`
}
type eventResponse struct {
	ID, ETag, Status   string
	ExtendedProperties eventProperties
}

func (a *GoogleCalendarV3Adapter) event(card domain.PlanCard) (eventInput, error) {
	var input eventInput
	if card.StartAt == nil || card.StartAt.IsZero() || !card.Category.Valid() || !card.ID.Valid() {
		return input, domain.ErrValidation
	}
	start := *card.StartAt
	if card.Timezone != "" {
		location, err := time.LoadLocation(card.Timezone)
		if err != nil {
			return input, domain.ErrValidation
		}
		start = start.In(location)
	}
	if card.EndAt == nil && !card.AllDay {
		if lodging, ok := card.Details.(*domain.LodgingDetails); ok && lodging != nil && lodging.CheckInTime != nil {
			if clock, err := time.Parse("15:04", *lodging.CheckInTime); err == nil {
				start = time.Date(start.Year(), start.Month(), start.Day(), clock.Hour(), clock.Minute(), 0, 0, start.Location())
			}
		}
	}
	var end time.Time
	switch {
	case card.EndAt != nil:
		end = card.EndAt.In(start.Location())
	case card.AllDay:
		end = start.AddDate(0, 0, 1)
	default:
		duration := a.defaultDurations[card.Category]
		if transit, ok := card.Details.(*domain.TransitDetails); ok && transit != nil {
			duration = transitDuration(transit, duration)
		}
		if duration <= 0 {
			return input, ErrNotConfigured
		}
		end = start.Add(duration)
	}
	if !end.After(start) {
		return input, domain.ErrValidation
	}
	input.Start = eventTime{DateTime: start.Format(time.RFC3339), TimeZone: card.Timezone}
	input.End = eventTime{DateTime: end.Format(time.RFC3339), TimeZone: card.Timezone}
	if card.AllDay {
		input.Start = eventTime{Date: start.Format(time.DateOnly)}
		input.End = eventTime{Date: end.Format(time.DateOnly)}
		if input.Start.Date >= input.End.Date {
			return eventInput{}, domain.ErrValidation
		}
	}
	// 삭제된 일정은 cancelled로 남아 있으며, confirmed로 고치면 되살아난다.
	input.Status = "confirmed"
	input.Summary = card.Title
	if card.Notes != nil {
		input.Description = *card.Notes
	}
	var location []string
	for _, field := range []*string{card.PlaceName, card.Address} {
		if field != nil && *field != "" {
			location = append(location, *field)
		}
	}
	input.Location = strings.Join(location, ", ")
	input.ExtendedProperties.Private = map[string]string{"card_id": card.ID.String(), "card_version": strconv.Itoa(card.Version)}
	alarms := card.AlarmMinutes
	if alarms == nil {
		alarms = defaultAlarms(card)
	}
	input.Reminders.Overrides = make([]reminder, 0, min(len(alarms), 5))
	for _, alarm := range alarms[:min(len(alarms), 5)] {
		input.Reminders.Overrides = append(input.Reminders.Overrides, reminder{Method: "popup", Minutes: min(40320, max(0, alarm))})
	}
	return input, nil
}

func defaultAlarms(card domain.PlanCard) []int {
	switch card.Category {
	case domain.CategoryTransit:
		if details, ok := card.Details.(*domain.TransitDetails); ok && details != nil && details.Mode != nil {
			switch *details.Mode {
			case domain.TransitFlight:
				return []int{180}
			case domain.TransitRail, domain.TransitShinkansen, domain.TransitSubway:
				return []int{60}
			}
		}
	case domain.CategoryLodging:
		return []int{60}
	case domain.CategorySchedule, domain.CategoryDining:
		return []int{30}
	}
	return nil
}

func eventPath(calendarID string) string {
	return "/calendar/v3/calendars/" + url.PathEscape(calendarID) + "/events"
}

func (a *GoogleCalendarV3Adapter) UpsertCardEvent(ctx context.Context, request ports.CalendarEventRequest) (domain.CalendarEventMapping, error) {
	var mapping domain.CalendarEventMapping
	if request.CalendarID == "" {
		return mapping, domain.ErrValidation
	}
	input, err := a.event(request.Card)
	if err != nil {
		return mapping, err
	}
	method, path := http.MethodPost, eventPath(request.CalendarID)
	var etag *string
	if request.Mapping != nil {
		if request.Mapping.CalendarID != request.CalendarID || request.Mapping.GoogleEventID == "" || request.Mapping.CardID != request.Card.ID {
			return mapping, domain.ErrValidation
		}
		method, path = http.MethodPatch, path+"/"+url.PathEscape(request.Mapping.GoogleEventID)
		etag = request.Mapping.ETag
	} else {
		input.ID = strings.ReplaceAll(request.Card.ID.String(), "-", "")
	}
	var out eventResponse
	err = a.authorized(ctx, request.Credentials, method, path, nil, etag, input, &out)
	if method == http.MethodPost && shared.Status(err) == http.StatusConflict {
		// 삭제한 일정의 ID도 계속 쓰이고 있으므로, 이 카드의 일정이면 그 ID를 고쳐 다시 등록한다.
		path += "/" + url.PathEscape(input.ID)
		err = a.authorized(ctx, request.Credentials, http.MethodGet, path, nil, nil, nil, &out)
		if err == nil {
			private := out.ExtendedProperties.Private
			if private["card_id"] != request.Card.ID.String() {
				return mapping, domain.ErrVersionConflict
			}
			if out.Status == "cancelled" || private["card_version"] != strconv.Itoa(request.Card.Version) {
				current := out.ETag
				input.ID, out = "", eventResponse{}
				err = a.authorized(ctx, request.Credentials, http.MethodPatch, path, nil, &current, input, &out)
			}
		}
	}
	if err != nil {
		return mapping, calendarError(err)
	}
	if out.ID == "" || out.ETag == "" {
		return mapping, shared.ErrUnavailable
	}
	return domain.CalendarEventMapping{CardID: request.Card.ID, CalendarID: request.CalendarID, GoogleEventID: out.ID, ETag: &out.ETag,
		LastSyncedVer: request.Card.Version, LastSyncedAt: time.Now().UTC()}, nil
}

func (a *GoogleCalendarV3Adapter) DeleteCardEvent(ctx context.Context, credentials ports.CalendarCredentials, mapping domain.CalendarEventMapping) error {
	if mapping.CalendarID == "" || mapping.GoogleEventID == "" {
		return domain.ErrValidation
	}
	err := a.authorized(ctx, credentials, http.MethodDelete, eventPath(mapping.CalendarID)+"/"+url.PathEscape(mapping.GoogleEventID), nil, mapping.ETag, nil, nil)
	switch shared.Status(err) {
	case http.StatusNotFound, http.StatusGone:
		return nil
	default:
		return calendarError(err)
	}
}

func calendarError(err error) error {
	switch shared.Status(err) {
	case http.StatusPreconditionFailed, http.StatusConflict:
		return domain.ErrVersionConflict
	case http.StatusNotFound:
		return domain.ErrNotFound
	case http.StatusBadRequest:
		return domain.ErrValidation
	default:
		return err
	}
}

func (a *GoogleCalendarV3Adapter) ListCalendars(ctx context.Context, credentials ports.CalendarCredentials, page ports.PageRequest) (ports.Page[domain.CalendarListEntry], error) {
	var result ports.Page[domain.CalendarListEntry]
	var out struct {
		Items         []domain.CalendarListEntry
		NextPageToken string
	}
	params := url.Values{}
	if page.Limit != nil {
		params.Set("maxResults", strconv.Itoa(min(250, max(1, *page.Limit))))
	}
	if page.Cursor != nil {
		params.Set("pageToken", *page.Cursor)
	}
	if err := a.authorized(ctx, credentials, http.MethodGet, "/calendar/v3/users/me/calendarList", params, nil, nil, &out); err != nil {
		return result, calendarError(err)
	}
	result.Items, result.NextCursor = out.Items, shared.Text(out.NextPageToken)
	return result, nil
}

func (a *GoogleCalendarV3Adapter) PrimaryAccount(ctx context.Context, credentials ports.CalendarCredentials) (string, error) {
	var entry struct {
		ID string
	}
	err := a.authorized(ctx, credentials, http.MethodGet, "/calendar/v3/users/me/calendarList/primary", nil, nil, nil, &entry)
	if err == nil && entry.ID == "" {
		err = shared.ErrUnavailable
	}
	return entry.ID, err
}

func transitDuration(details *domain.TransitDetails, fallback time.Duration) time.Duration {
	for _, minutes := range []*int{details.DurationMin, details.WalkingDurationMin} {
		if minutes != nil && *minutes > 0 {
			return time.Duration(*minutes) * time.Minute
		}
	}
	var total time.Duration
	for _, segment := range details.Segments {
		if segment.DurationMin != nil && *segment.DurationMin > 0 {
			total += time.Duration(*segment.DurationMin) * time.Minute
		}
	}
	if total > 0 {
		return total
	}
	return fallback
}
