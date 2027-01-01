package places

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	shared "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// 필드를 더하면 요금 등급이 올라갈 수 있다. 선택은 Essentials, 주변 검색과 상세는 Enterprise 등급이다.
const (
	suggestFields = "suggestions.placePrediction.placeId,suggestions.placePrediction.text,suggestions.placePrediction.structuredFormat,suggestions.placePrediction.types"
	nearbyFields  = "places.id,places.displayName,places.location,places.formattedAddress,places.primaryType,places.googleMapsUri," +
		"places.rating,places.userRatingCount,places.currentOpeningHours"
	selectFields = "id,location,types,formattedAddress"
	detailFields = "id,googleMapsUri,regularOpeningHours,currentOpeningHours,rating,userRatingCount,websiteUri,nationalPhoneNumber,photos"
)

const (
	maxGoogleRadius = 50000
	maxGooglePhotos = 3
)

var (
	sessionToken = regexp.MustCompile(`^[A-Za-z0-9_-]{1,36}$`)
	photoName    = regexp.MustCompile(`^places/[^/?#%\s]+/photos/[^/?#%\s]+$`)
)

// Autocomplete는 입력 중인 글자에 맞는 장소를 받은 순서대로 돌려준다.
// 하나를 고르면 같은 세션 번호로 GetSelection을 불러 세션을 끝낸다.
func (a *GooglePlacesAdapter) Autocomplete(ctx context.Context, q ports.GoogleSuggestQuery) ([]ports.GoogleSuggestion, error) {
	if strings.TrimSpace(q.Input) == "" || !sessionToken.MatchString(q.SessionToken) || (q.Near != nil && !q.Near.Valid()) {
		return nil, domain.ErrValidation
	}
	input := map[string]any{"input": q.Input, "sessionToken": q.SessionToken, "languageCode": a.language(q.Language)}
	if q.CountryCode != nil && (*q.CountryCode == domain.CountryKR || *q.CountryCode == domain.CountryJP) {
		input["includedRegionCodes"] = []string{strings.ToLower(string(*q.CountryCode))}
	}
	if q.Near != nil {
		input["locationBias"] = googleCircle(*q.Near, maxGoogleRadius)
	}
	if err := a.cfg.Budget.Take(ctx, GoogleAutocomplete, 1); err != nil {
		return nil, err
	}
	type text struct{ Text string }
	var out struct {
		Suggestions []struct {
			PlacePrediction *struct {
				PlaceID          string
				Text             text
				StructuredFormat struct{ MainText, SecondaryText text }
				Types            []string
			}
		}
	}
	if err := a.cfg.HTTP.Request(ctx, http.MethodPost, "/v1/places:autocomplete", nil, a.headers(suggestFields), input, &out); err != nil {
		return nil, err
	}
	result := make([]ports.GoogleSuggestion, 0, len(out.Suggestions))
	for _, item := range out.Suggestions {
		p := item.PlacePrediction
		if p == nil || p.PlaceID == "" {
			continue
		}
		name := p.StructuredFormat.MainText.Text
		if name == "" {
			name = p.Text.Text
		}
		result = append(result, ports.GoogleSuggestion{PlaceID: p.PlaceID, Name: name, Address: shared.Text(p.StructuredFormat.SecondaryText.Text), Types: p.Types})
	}
	return result, nil
}

// GetSelection은 자동완성에서 고른 장소의 좌표, 종류, 주소만 받고 세션을 끝낸다. 이름은 자동완성 결과를 쓴다.
func (a *GooglePlacesAdapter) GetSelection(ctx context.Context, id, session, language string) (ports.GooglePlace, error) {
	if !sessionToken.MatchString(session) {
		return ports.GooglePlace{}, domain.ErrValidation
	}
	return a.details(ctx, googleSelect, id, selectFields, url.Values{"languageCode": {a.language(language)}, "sessionToken": {session}})
}

// GetDetails는 영업시간, 평점, 연락처와 사진 번호를 받는다. 사진 번호는 만료되므로 저장하지 않고 바로 GetPhotos에 넘긴다.
func (a *GooglePlacesAdapter) GetDetails(ctx context.Context, id, language string) (ports.GooglePlace, error) {
	return a.details(ctx, GoogleDetails, id, detailFields, url.Values{"languageCode": {a.language(language)}})
}

func (a *GooglePlacesAdapter) details(ctx context.Context, api GoogleAPI, id, fields string, query url.Values) (ports.GooglePlace, error) {
	if id == "" {
		return ports.GooglePlace{}, domain.ErrValidation
	}
	if err := a.cfg.Budget.Take(ctx, api, 1); err != nil {
		return ports.GooglePlace{}, err
	}
	var out googlePlace
	if err := a.cfg.HTTP.Request(ctx, http.MethodGet, "/v1/places/"+url.PathEscape(id), query, a.headers(fields), nil, &out); err != nil {
		return ports.GooglePlace{}, err
	}
	return out.place(), nil
}

// SearchNearby는 한 지점 주변의 장소를 Google이 준 순서대로 돌려준다.
func (a *GooglePlacesAdapter) SearchNearby(ctx context.Context, q ports.GoogleNearbyQuery) ([]ports.GooglePlace, error) {
	if !q.Center.Valid() || !(q.RadiusM > 0 && q.RadiusM <= maxGoogleRadius) || q.Limit < 0 || len(q.Types) > 50 {
		return nil, domain.ErrValidation
	}
	input := map[string]any{"locationRestriction": googleCircle(q.Center, q.RadiusM), "languageCode": a.language(q.Language)}
	if len(q.Types) > 0 {
		input["includedTypes"] = q.Types
	}
	if q.Limit > 0 {
		input["maxResultCount"] = min(20, q.Limit)
	}
	if err := a.cfg.Budget.Take(ctx, GoogleNearby, 1); err != nil {
		return nil, err
	}
	var out struct{ Places []googlePlace }
	if err := a.cfg.HTTP.Request(ctx, http.MethodPost, "/v1/places:searchNearby", nil, a.headers(nearbyFields), input, &out); err != nil {
		return nil, err
	}
	result := make([]ports.GooglePlace, len(out.Places))
	for i, item := range out.Places {
		result[i] = item.place()
	}
	return result, nil
}

// GetPhotos는 앞의 사진 3장까지 주소를 채운다. 한 장마다 한도를 하나씩 쓴다.
// 도중에 실패하면 그때까지 받은 사진과 오류를 함께 반환한다.
func (a *GooglePlacesAdapter) GetPhotos(ctx context.Context, photos []ports.GooglePhoto, maxWidthPx int) ([]ports.GooglePhoto, error) {
	if maxWidthPx < 1 || maxWidthPx > 4800 {
		return nil, domain.ErrValidation
	}
	photos = photos[:min(len(photos), maxGooglePhotos)]
	result := make([]ports.GooglePhoto, 0, len(photos))
	for _, photo := range photos {
		if !photoName.MatchString(photo.Name) {
			return result, domain.ErrValidation
		}
		if err := a.cfg.Budget.Take(ctx, GooglePhotos, 1); err != nil {
			return result, err
		}
		// 리다이렉트 대신 주소를 받아야 API 키가 화면으로 나가지 않는다.
		query := url.Values{"maxWidthPx": {strconv.Itoa(maxWidthPx)}, "skipHttpRedirect": {"true"}}
		var out struct{ PhotoURI string }
		if err := a.cfg.HTTP.Request(ctx, http.MethodGet, "/v1/"+photo.Name+"/media", query, http.Header{"X-Goog-Api-Key": {a.cfg.APIKey}}, nil, &out); err != nil {
			return result, err
		}
		if out.PhotoURI == "" {
			return result, shared.ErrUnavailable
		}
		photo.URL = out.PhotoURI
		result = append(result, photo)
	}
	return result, nil
}

func (a *GooglePlacesAdapter) language(value string) string {
	if value == "" {
		return a.cfg.LanguageCode
	}
	return value
}

func googleCircle(center domain.Point, radius float64) map[string]any {
	return map[string]any{"circle": map[string]any{"center": map[string]float64{"latitude": center.Lat, "longitude": center.Lng}, "radius": radius}}
}

type googleHours struct {
	OpenNow                     *bool
	NextOpenTime, NextCloseTime *time.Time
	WeekdayDescriptions         []string
}

func (h *googleHours) hours() *ports.GoogleHours {
	if h == nil {
		return nil
	}
	return &ports.GoogleHours{OpenNow: h.OpenNow, NextOpenAt: h.NextOpenTime, NextCloseAt: h.NextCloseTime, WeekdayDescriptions: h.WeekdayDescriptions}
}

type googlePlace struct {
	ID                                                                            string
	DisplayName                                                                   struct{ Text string }
	Location                                                                      *struct{ Latitude, Longitude float64 }
	FormattedAddress, PrimaryType, GoogleMapsURI, NationalPhoneNumber, WebsiteURI string
	Types                                                                         []string
	Rating                                                                        *float64
	UserRatingCount                                                               *int
	CurrentOpeningHours, RegularOpeningHours                                      *googleHours
	Photos                                                                        []struct {
		Name               string
		WidthPx, HeightPx  int
		AuthorAttributions []struct{ DisplayName, URI string }
	}
}

func (r googlePlace) place() ports.GooglePlace {
	out := ports.GooglePlace{ID: r.ID, Name: r.DisplayName.Text, Address: shared.Text(r.FormattedAddress), PrimaryType: shared.Text(r.PrimaryType),
		Types: r.Types, MapsURL: shared.Text(r.GoogleMapsURI), Phone: shared.Text(r.NationalPhoneNumber), WebsiteURL: shared.Text(r.WebsiteURI),
		Rating: r.Rating, UserRatingCount: r.UserRatingCount, CurrentHours: r.CurrentOpeningHours.hours(), RegularHours: r.RegularOpeningHours.hours()}
	if r.Location != nil {
		if p := (domain.Point{Lat: r.Location.Latitude, Lng: r.Location.Longitude}); p.Valid() {
			out.Geom = &p
		}
	}
	for _, item := range r.Photos {
		if item.Name == "" {
			continue
		}
		photo := ports.GooglePhoto{Name: item.Name, WidthPx: item.WidthPx, HeightPx: item.HeightPx}
		for _, author := range item.AuthorAttributions {
			photo.Authors = append(photo.Authors, ports.GooglePhotoAuthor{Name: author.DisplayName, URL: shared.Text(author.URI)})
		}
		out.Photos = append(out.Photos, photo)
	}
	return out
}
