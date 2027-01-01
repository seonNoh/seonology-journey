package lodging

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strings"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places"
	shared "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

var ErrNotConfigured = shared.ErrNotConfigured

const (
	TourProvider         = "korea_tourapi"
	TourJapaneseProvider = "korea_tourapi_ja"
	RakutenProvider      = "rakuten_travel"
)

type LodgingMetadata struct {
	domain.LodgingCandidate
	Overview, Facilities, Parking, LastCheckIn, NearestStation, Access, Bath, BreakfastPlace string
	PublicBath, OpenAirBath                                                                  *bool
	WalkingMinutes                                                                           *int
}

type CompositeLodgingConfig struct{ Google, Korea, Japan ports.LodgingPort }

func (cfg CompositeLodgingConfig) Validate() error {
	if cfg.Google == nil && cfg.Korea == nil && cfg.Japan == nil {
		return ErrNotConfigured
	}
	return nil
}

type CompositeLodgingAdapter struct{ cfg CompositeLodgingConfig }

var _ ports.LodgingPort = (*CompositeLodgingAdapter)(nil)

func NewCompositeLodgingAdapter(cfg CompositeLodgingConfig) (*CompositeLodgingAdapter, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &CompositeLodgingAdapter{cfg}, nil
}

type compositeCursor map[int]string

func (a *CompositeLodgingAdapter) SearchLodging(ctx context.Context, q ports.PlaceSearchQuery) (ports.Page[domain.LodgingCandidate], error) {
	var result ports.Page[domain.LodgingCandidate]
	sources := []ports.LodgingPort{a.cfg.Google}
	if q.CountryCode != nil {
		switch *q.CountryCode {
		case domain.CountryKR:
			sources = append(sources, a.cfg.Korea)
		case domain.CountryJP:
			sources = append(sources, a.cfg.Japan)
		}
	}
	var cursor compositeCursor
	if q.Cursor != nil {
		data, err := base64.RawURLEncoding.DecodeString(*q.Cursor)
		if err != nil || json.Unmarshal(data, &cursor) != nil || len(cursor) == 0 {
			return result, domain.ErrValidation
		}
		for slot := range cursor {
			if slot < 0 || slot >= len(sources) || sources[slot] == nil {
				return result, domain.ErrValidation
			}
		}
	}
	if q.Limit != nil && *q.Limit < 1 {
		return result, domain.ErrValidation
	}

	var failures []error
	next := make(compositeCursor)
	success := false
	for i, source := range sources {
		if source == nil {
			continue
		}
		request := q
		request.Cursor = nil
		if cursor != nil {
			value, more := cursor[i]
			if !more {
				continue
			}
			request.Cursor = shared.Text(value)
		}
		page, err := source.SearchLodging(ctx, request)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		success = true
		result.Items = append(result.Items, page.Items...)
		if page.NextCursor != nil {
			next[i] = *page.NextCursor
		}
	}
	if !success {
		if len(failures) == 0 {
			return result, shared.ErrUnavailable
		}
		return result, errors.Join(failures...)
	}
	if len(next) > 0 {
		data, err := json.Marshal(next)
		if err != nil {
			return result, shared.ErrUnavailable
		}
		result.NextCursor = shared.Ptr(base64.RawURLEncoding.EncodeToString(data))
	}
	result.Items = mergeCandidates(result.Items)
	return result, nil
}

func (a *CompositeLodgingAdapter) GetLodgingDetail(ctx context.Context, ref ports.ProviderRef) (domain.LodgingCandidate, error) {
	var selected ports.LodgingPort
	switch ref.Provider {
	case places.GoogleProvider:
		selected = a.cfg.Google
	case TourProvider, TourJapaneseProvider:
		selected = a.cfg.Korea
	case RakutenProvider:
		selected = a.cfg.Japan
	}
	if selected == nil {
		return domain.LodgingCandidate{}, shared.ErrUnavailable
	}
	return selected.GetLodgingDetail(ctx, ref)
}

func mergeCandidates(items []domain.LodgingCandidate) []domain.LodgingCandidate {
	out := make([]domain.LodgingCandidate, 0, len(items))
	for _, item := range items {
		at := slices.IndexFunc(out, func(existing domain.LodgingCandidate) bool {
			return existing.Provider != item.Provider && existing.CountryCode == item.CountryCode &&
				existing.Geom != nil && item.Geom != nil && distanceMeters(*existing.Geom, *item.Geom) <= 80 &&
				normalizePhone(item.Phone, item.CountryCode) != "" && normalizePhone(item.Phone, item.CountryCode) == normalizePhone(existing.Phone, existing.CountryCode)
		})
		if at < 0 {
			out = append(out, item)
			continue
		}
		mergePlace(&out[at], item)
	}
	return out
}

func first[T any](a, b *T) *T {
	if a != nil {
		return a
	}
	return b
}

func mergePlace(out *domain.LodgingCandidate, other domain.LodgingCandidate) {
	// Preserve the local provider's reference so selecting a merged search
	// result can retrieve details absent from Google Places.
	if out.Provider == places.GoogleProvider && (other.Provider == TourProvider || other.Provider == TourJapaneseProvider || other.Provider == RakutenProvider) {
		// 좌표도 함께 바꾼다. Google 좌표에 다른 번호가 붙으면 30일 뒤에 지울 대상에서 빠진다.
		out.Provider, out.ID, out.Geom = other.Provider, other.ID, other.Geom
	}
	out.NameLocal = first(other.NameLocal, out.NameLocal)
	out.Address = first(out.Address, other.Address)
	out.Phone = first(out.Phone, other.Phone)
	out.WebsiteURL = first(out.WebsiteURL, other.WebsiteURL)
	out.Rating = first(out.Rating, other.Rating)
	out.PhotoRefs = slices.Clone(out.PhotoRefs)
	for _, photo := range other.PhotoRefs {
		if !slices.Contains(out.PhotoRefs, photo) {
			out.PhotoRefs = append(out.PhotoRefs, photo)
		}
	}
	if other.Details == nil {
		return
	}
	if out.Details == nil {
		out.Details = other.Details
		return
	}
	details := *out.Details
	details.HotelType = first(other.Details.HotelType, details.HotelType)
	details.CheckInTime = first(other.Details.CheckInTime, details.CheckInTime)
	details.CheckOutTime = first(other.Details.CheckOutTime, details.CheckOutTime)
	details.RoomType = first(other.Details.RoomType, details.RoomType)
	details.MealPlan = first(other.Details.MealPlan, details.MealPlan)
	details.OnsenHours = first(other.Details.OnsenHours, details.OnsenHours)
	details.Phone = first(details.Phone, other.Details.Phone)
	out.Details = &details
}

func normalizePhone(phone *string, country domain.CountryCode) string {
	if phone == nil {
		return ""
	}
	var digits strings.Builder
	for _, ch := range strings.TrimSpace(*phone) {
		switch {
		case ch >= '0' && ch <= '9':
			digits.WriteRune(ch)
		case ch >= '０' && ch <= '９':
			digits.WriteRune(ch - '０' + '0')
		case strings.ContainsRune("+-() .‐‑–−－（）＋　", ch):
		default:
			return ""
		}
	}
	value := digits.String()
	var code string
	switch country {
	case domain.CountryKR:
		code = "82"
	case domain.CountryJP:
		code = "81"
	default:
		return value
	}
	value = strings.TrimPrefix(value, "00")
	if strings.HasPrefix(value, code) && !strings.HasPrefix(value, "0") {
		value = strings.TrimPrefix(strings.TrimPrefix(value, code), "0")
	} else if strings.HasPrefix(value, "0") {
		value = strings.TrimPrefix(value, "0")
	}
	if len(value) < 7 || len(value) > 11 {
		return ""
	}
	return code + value
}

func distanceMeters(a, b domain.Point) float64 {
	const radians = math.Pi / 180
	lat := math.Sin((b.Lat - a.Lat) * radians / 2)
	lng := math.Sin((b.Lng - a.Lng) * radians / 2)
	d := lat*lat + lng*lng*math.Cos(a.Lat*radians)*math.Cos(b.Lat*radians)
	return 2 * 6371008.8 * math.Asin(math.Sqrt(min(1, max(0, d))))
}

type GooglePlacesLodgingConfig struct{ LanguageCode string }

func (cfg GooglePlacesLodgingConfig) Validate() error { return nil }

type GooglePlacesLodgingAdapter struct {
	cfg    GooglePlacesLodgingConfig
	places *places.GooglePlacesAdapter
}

var _ ports.LodgingPort = (*GooglePlacesLodgingAdapter)(nil)

func NewGooglePlacesLodgingAdapter(cfg GooglePlacesLodgingConfig, google *places.GooglePlacesAdapter) (*GooglePlacesLodgingAdapter, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if google == nil {
		return nil, ErrNotConfigured
	}
	return &GooglePlacesLodgingAdapter{cfg, google}, nil
}
func (a *GooglePlacesLodgingAdapter) SearchLodging(ctx context.Context, q ports.PlaceSearchQuery) (ports.Page[domain.LodgingCandidate], error) {
	language := q.Language
	if language == "" {
		language = a.cfg.LanguageCode
	}
	out, err := a.places.SearchLodgingPlaces(ctx, q, language)
	page := ports.Page[domain.LodgingCandidate]{Items: make([]domain.LodgingCandidate, 0, len(out.Items)), NextCursor: out.NextCursor}
	for _, place := range out.Items {
		page.Items = append(page.Items, domain.LodgingCandidate{Place: place})
	}
	return page, err
}
func (a *GooglePlacesLodgingAdapter) GetLodgingDetail(ctx context.Context, ref ports.ProviderRef) (domain.LodgingCandidate, error) {
	if ref.Provider != places.GoogleProvider {
		return domain.LodgingCandidate{}, domain.ErrValidation
	}
	place, err := a.places.GetLodgingPlace(ctx, ref.ID, nil, a.cfg.LanguageCode)
	return domain.LodgingCandidate{Place: place}, err
}
