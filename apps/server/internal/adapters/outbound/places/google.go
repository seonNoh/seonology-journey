package places

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	shared "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const GoogleProvider = "google_places"

var ErrNotConfigured = shared.ErrNotConfigured

// 전화번호를 넣으면 이름 검색이 Enterprise 등급으로 올라가므로 숙소 검색에만 쓴다.
const generalFields = "id,displayName,formattedAddress,addressComponents,location,photos"
const lodgingFields = generalFields + ",internationalPhoneNumber,nationalPhoneNumber,types,rating,websiteUri"

type GooglePlacesConfig struct {
	HTTP         shared.HTTP
	APIKey       string
	LanguageCode string
	// Budget은 API별 하루 한도이다. nil이면 세지 않는다.
	Budget *GoogleBudget
}

func (cfg GooglePlacesConfig) Validate() error {
	if cfg.APIKey == "" || (cfg.HTTP.BaseURL != "" && !shared.HTTPURL(cfg.HTTP.BaseURL)) {
		return ErrNotConfigured
	}
	return nil
}

type GooglePlacesAdapter struct{ cfg GooglePlacesConfig }

func NewGooglePlacesAdapter(cfg GooglePlacesConfig) (*GooglePlacesAdapter, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	cfg.HTTP = cfg.HTTP.WithDefault("https://places.googleapis.com")
	if cfg.LanguageCode == "" {
		cfg.LanguageCode = "ko"
	}
	return &GooglePlacesAdapter{cfg}, nil
}

func (a *GooglePlacesAdapter) SearchPlaces(ctx context.Context, q ports.PlaceSearchQuery) (ports.Page[domain.Place], error) {
	return a.SearchPlacesInLanguage(ctx, q, q.Language)
}

func (a *GooglePlacesAdapter) SearchPlacesInLanguage(ctx context.Context, q ports.PlaceSearchQuery, language string) (ports.Page[domain.Place], error) {
	return a.search(ctx, q, language, "", generalFields)
}

func (a *GooglePlacesAdapter) SearchLodgingPlaces(ctx context.Context, q ports.PlaceSearchQuery, language string) (ports.Page[domain.Place], error) {
	return a.search(ctx, q, language, "lodging", lodgingFields)
}

func (a *GooglePlacesAdapter) GetLodgingPlace(ctx context.Context, id string, country *domain.CountryCode, language string) (domain.Place, error) {
	if id == "" {
		return domain.Place{}, domain.ErrValidation
	}
	if language == "" {
		language = a.cfg.LanguageCode
	}
	if err := a.cfg.Budget.Take(ctx, GoogleDetails, 1); err != nil {
		return domain.Place{}, err
	}
	var out placeResponse
	err := a.cfg.HTTP.Request(ctx, http.MethodGet, "/v1/places/"+url.PathEscape(id), url.Values{"languageCode": {language}}, a.headers(lodgingFields), nil, &out)
	if err != nil {
		return domain.Place{}, err
	}
	return out.place(country, language), nil
}

func (a *GooglePlacesAdapter) search(ctx context.Context, q ports.PlaceSearchQuery, language, kind, fields string) (ports.Page[domain.Place], error) {
	var page ports.Page[domain.Place]
	if strings.TrimSpace(q.Query) == "" {
		return page, domain.ErrValidation
	}
	if language == "" {
		language = a.cfg.LanguageCode
	}
	input := map[string]any{"textQuery": q.Query, "languageCode": language}
	if kind != "" {
		input["includedType"] = kind
	}
	if q.CountryCode != nil && (*q.CountryCode == domain.CountryKR || *q.CountryCode == domain.CountryJP) {
		input["regionCode"] = string(*q.CountryCode)
	}
	if q.Limit != nil {
		input["pageSize"] = min(20, max(1, *q.Limit))
	}
	if q.Cursor != nil {
		input["pageToken"] = *q.Cursor
	}
	if err := a.cfg.Budget.Take(ctx, GoogleText, 1); err != nil {
		return page, err
	}
	var out struct {
		Places        []placeResponse
		NextPageToken string
	}
	mask := "places." + strings.ReplaceAll(fields, ",", ",places.") + ",nextPageToken"
	if err := a.cfg.HTTP.Request(ctx, http.MethodPost, "/v1/places:searchText", nil, a.headers(mask), input, &out); err != nil {
		return page, err
	}
	page.Items = make([]domain.Place, 0, len(out.Places))
	for _, item := range out.Places {
		if kind == "lodging" && !item.isLodging() {
			continue
		}
		value := item.place(q.CountryCode, language)
		if q.CountryCode == nil || value.CountryCode == *q.CountryCode {
			page.Items = append(page.Items, value)
		}
	}
	page.NextCursor = shared.Text(out.NextPageToken)
	return page, nil
}

func (a *GooglePlacesAdapter) headers(mask string) http.Header {
	return http.Header{"X-Goog-Api-Key": {a.cfg.APIKey}, "X-Goog-Fieldmask": {mask}}
}

type placeResponse struct {
	Types             []string
	ID                string
	DisplayName       struct{ Text, LanguageCode string }
	FormattedAddress  string
	AddressComponents []struct {
		ShortText string
		Types     []string
	}
	Location                                                  *struct{ Latitude, Longitude float64 }
	InternationalPhoneNumber, NationalPhoneNumber, WebsiteURI string
	Rating                                                    *float64
	Photos                                                    []struct{ Name string }
}

func (r placeResponse) isLodging() bool {
	for _, kind := range r.Types {
		switch kind {
		case "bed_and_breakfast", "budget_japanese_inn", "campground", "camping_cabin", "cottage", "extended_stay_hotel",
			"farmstay", "guest_house", "hostel", "hotel", "inn", "japanese_inn", "lodging", "mobile_home_park", "motel", "private_guest_room", "resort_hotel", "rv_park":
			return true
		}
	}
	return false
}

func (r placeResponse) place(country *domain.CountryCode, language string) domain.Place {
	out := domain.Place{ID: r.ID, Provider: GoogleProvider, Name: r.DisplayName.Text, CountryCode: domain.CountryOther,
		Address: shared.Text(r.FormattedAddress), Phone: shared.Text(r.InternationalPhoneNumber), WebsiteURL: shared.Text(r.WebsiteURI), Rating: r.Rating}
	if out.Phone == nil {
		out.Phone = shared.Text(r.NationalPhoneNumber)
	}
	if country != nil {
		out.CountryCode = *country
	}
	for _, part := range r.AddressComponents {
		for _, kind := range part.Types {
			if kind != "country" {
				continue
			}
			out.CountryCode = domain.CountryCode(part.ShortText)
			if !out.CountryCode.Valid() {
				out.CountryCode = domain.CountryOther
			}
		}
	}
	lang := r.DisplayName.LanguageCode
	if lang == "" {
		lang = language
	}
	if (strings.HasPrefix(lang, "ko") && out.CountryCode == domain.CountryKR) || (strings.HasPrefix(lang, "ja") && out.CountryCode == domain.CountryJP) {
		out.NameLocal = shared.Text(out.Name)
	}
	if r.Location != nil {
		p := domain.Point{Lat: r.Location.Latitude, Lng: r.Location.Longitude}
		if p.Valid() {
			out.Geom = &p
		}
	}
	for _, p := range r.Photos {
		if p.Name != "" {
			out.PhotoRefs = append(out.PhotoRefs, p.Name)
		}
	}
	return out
}
