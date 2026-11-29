package lodging

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	shared "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// RakutenArea resolves a place search to one of the API's supported search conditions.
type RakutenArea struct {
	Center                                           *domain.Point
	RadiusKM                                         *float64
	MiddleClassCode, SmallClassCode, DetailClassCode string
}
type RakutenAreaResolver interface {
	ResolveRakutenArea(context.Context, ports.PlaceSearchQuery) (RakutenArea, error)
}

type RakutenTravelConfig struct {
	HTTP                     shared.HTTP
	ApplicationID, AccessKey string
	CacheTTL                 time.Duration
	Areas                    RakutenAreaResolver
}

func (cfg RakutenTravelConfig) Validate() error {
	if cfg.ApplicationID == "" || cfg.AccessKey == "" || (cfg.HTTP.BaseURL != "" && !shared.HTTPURL(cfg.HTTP.BaseURL)) {
		return ErrNotConfigured
	}
	return nil
}

type RakutenTravelAdapter struct {
	cfg      RakutenTravelConfig
	cache    shared.Cache
	mu       sync.Mutex
	lastCall time.Time
}

var _ ports.LodgingPort = (*RakutenTravelAdapter)(nil)

func NewRakutenTravelAdapter(cfg RakutenTravelConfig, cache shared.Cache) (*RakutenTravelAdapter, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	cfg.HTTP = cfg.HTTP.WithDefault("https://openapi.rakuten.co.jp")
	return &RakutenTravelAdapter{cfg: cfg, cache: cache}, nil
}

type rakutenBasic struct {
	HotelNo                                                                                                      int64
	HotelName, TelephoneNo, Address1, Address2, HotelImageURL, NearestStation, Access, CheckinTime, CheckoutTime string
	Latitude, Longitude, ReviewAverage                                                                           *float64
}
type rakutenBlock struct {
	HotelBasicInfo      *rakutenBasic
	HotelDetailInfo     *struct{ CheckinTime, CheckoutTime, LastCheckinTime string }
	HotelFacilitiesInfo *struct{ AboutBath, BathType, HotelFacilities, BreakfastPlace any }
}
type rakutenHotels struct {
	PagingInfo struct{ Page, PageCount int }
	Hotels     []struct{ Hotel []rakutenBlock }
}

func (a *RakutenTravelAdapter) request(ctx context.Context, op string, q url.Values) (rakutenHotels, error) {
	return shared.Cached(ctx, a.cache, RakutenProvider, op, q.Encode(), a.cfg.CacheTTL, func() (rakutenHotels, error) {
		var out rakutenHotels
		if err := a.reserve(ctx); err != nil {
			return out, err
		}
		q.Set("applicationId", a.cfg.ApplicationID)
		q.Set("accessKey", a.cfg.AccessKey)
		q.Set("format", "json")
		q.Set("formatVersion", "2")
		q.Set("datumType", "1")
		q.Set("responseType", "large")
		data, err := a.cfg.HTTP.Do(ctx, http.MethodGet, "/engine/api/Travel/"+op+"/20170426", q, nil, nil)
		if shared.Status(err) == http.StatusNotFound {
			return out, domain.ErrNotFound
		}
		if err != nil {
			return out, err
		}
		return decodeRakuten(data)
	})
}

func (a *RakutenTravelAdapter) reserve(ctx context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	wait := time.Until(a.lastCall.Add(time.Second))
	if wait > 0 {
		return shared.ErrRateLimited
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	a.lastCall = time.Now()
	return nil
}

func (a *RakutenTravelAdapter) SearchLodging(ctx context.Context, q ports.PlaceSearchQuery) (ports.Page[domain.LodgingCandidate], error) {
	var result ports.Page[domain.LodgingCandidate]
	if q.CountryCode != nil && *q.CountryCode != domain.CountryJP {
		return result, shared.ErrUnavailable
	}
	if a.cfg.Areas == nil {
		return result, ErrNotConfigured
	}
	area, err := a.cfg.Areas.ResolveRakutenArea(ctx, q)
	if err != nil {
		return result, err
	}
	return a.SearchLodgingByArea(ctx, q.PageRequest, area)
}

func (a *RakutenTravelAdapter) SearchLodgingByArea(ctx context.Context, page ports.PageRequest, area RakutenArea) (ports.Page[domain.LodgingCandidate], error) {
	var result ports.Page[domain.LodgingCandidate]
	params := url.Values{"page": {"1"}}
	if area.Center != nil && area.Center.Valid() {
		params.Set("latitude", strconv.FormatFloat(area.Center.Lat, 'f', -1, 64))
		params.Set("longitude", strconv.FormatFloat(area.Center.Lng, 'f', -1, 64))
		if area.RadiusKM != nil {
			params.Set("searchRadius", strconv.FormatFloat(*area.RadiusKM, 'f', -1, 64))
		}
	} else if area.MiddleClassCode != "" {
		params.Set("largeClassCode", "japan")
		params.Set("middleClassCode", area.MiddleClassCode)
		if area.SmallClassCode != "" {
			params.Set("smallClassCode", area.SmallClassCode)
		}
		if area.DetailClassCode != "" {
			params.Set("detailClassCode", area.DetailClassCode)
		}
	} else {
		return result, domain.ErrValidation
	}
	if page.Limit != nil {
		params.Set("hits", strconv.Itoa(min(30, max(1, *page.Limit))))
	}
	if page.Cursor != nil {
		value, err := strconv.Atoi(*page.Cursor)
		if err != nil || value < 1 {
			return result, domain.ErrValidation
		}
		params.Set("page", strconv.Itoa(value))
	}
	out, err := a.request(ctx, "SimpleHotelSearch", params)
	if errors.Is(err, domain.ErrNotFound) {
		return result, nil
	}
	if err != nil {
		return result, err
	}
	for _, h := range out.Hotels {
		if place := rakutenMetadata(h.Hotel); place.ID != "" {
			result.Items = append(result.Items, place.LodgingCandidate)
		}
	}
	if out.PagingInfo.Page > 0 && out.PagingInfo.Page < out.PagingInfo.PageCount {
		result.NextCursor = shared.Ptr(strconv.Itoa(out.PagingInfo.Page + 1))
	}
	return result, nil
}

func (a *RakutenTravelAdapter) GetLodgingDetail(ctx context.Context, ref ports.ProviderRef) (domain.LodgingCandidate, error) {
	out, err := a.GetLodgingMetadata(ctx, ref)
	return out.LodgingCandidate, err
}
func (a *RakutenTravelAdapter) GetLodgingMetadata(ctx context.Context, ref ports.ProviderRef) (LodgingMetadata, error) {
	number, err := strconv.ParseInt(ref.ID, 10, 64)
	if ref.Provider != RakutenProvider || err != nil || number <= 0 {
		return LodgingMetadata{}, domain.ErrValidation
	}
	out, err := a.request(ctx, "HotelDetailSearch", url.Values{"hotelNo": {ref.ID}})
	if err != nil {
		return LodgingMetadata{}, err
	}
	for _, h := range out.Hotels {
		if item := rakutenMetadata(h.Hotel); item.ID == ref.ID {
			return item, nil
		}
	}
	return LodgingMetadata{}, domain.ErrNotFound
}

var stationWalk = regexp.MustCompile(`(?:駅|停留所)[^。]{0,15}徒歩[ 　]*([0-9０-９]+)[ 　]*分`)

func rakutenMetadata(blocks []rakutenBlock) LodgingMetadata {
	out := LodgingMetadata{LodgingCandidate: domain.LodgingCandidate{Place: domain.Place{Provider: RakutenProvider, CountryCode: domain.CountryJP}, Details: &domain.LodgingDetails{}}}
	for _, block := range blocks {
		if b := block.HotelBasicInfo; b != nil && b.HotelNo > 0 {
			out.ID, out.Name, out.NameLocal = strconv.FormatInt(b.HotelNo, 10), b.HotelName, shared.Text(b.HotelName)
			out.Phone, out.Details.Phone = shared.Text(b.TelephoneNo), shared.Text(b.TelephoneNo)
			out.Address, out.Rating = shared.Text(strings.TrimSpace(b.Address1+" "+b.Address2)), b.ReviewAverage
			out.NearestStation, out.Access = b.NearestStation, b.Access
			if b.HotelImageURL != "" {
				out.PhotoRefs = []string{b.HotelImageURL}
			}
			if b.Latitude != nil && b.Longitude != nil {
				p := domain.Point{Lat: *b.Latitude, Lng: *b.Longitude}
				if p.Valid() {
					out.Geom = &p
				}
			}
			out.Details.CheckInTime = first(out.Details.CheckInTime, shared.Text(b.CheckinTime))
			out.Details.CheckOutTime = first(out.Details.CheckOutTime, shared.Text(b.CheckoutTime))
			if m := stationWalk.FindStringSubmatch(b.Access); len(m) == 2 {
				digits := strings.Map(func(r rune) rune {
					if r >= '０' && r <= '９' {
						return r - '０' + '0'
					}
					return r
				}, m[1])
				if n, e := strconv.Atoi(digits); e == nil {
					out.WalkingMinutes = &n
				}
			}
		}
		if d := block.HotelDetailInfo; d != nil {
			out.Details.CheckInTime = first(shared.Text(d.CheckinTime), out.Details.CheckInTime)
			out.Details.CheckOutTime = first(shared.Text(d.CheckoutTime), out.Details.CheckOutTime)
			out.LastCheckIn = d.LastCheckinTime
		}
		if f := block.HotelFacilitiesInfo; f != nil {
			out.Bath = strings.TrimSpace(textValue(f.AboutBath) + " " + textValue(f.BathType))
			out.Facilities = textValue(f.HotelFacilities)
			out.BreakfastPlace = textValue(f.BreakfastPlace)
			bath := out.Bath + " " + out.Facilities
			out.PublicBath = bathMention(bath, "大浴場")
			out.OpenAirBath = bathMention(bath, "露天風呂")
		}
	}
	return out
}

func bathMention(value, term string) *bool {
	i := strings.Index(value, term)
	if i < 0 {
		return nil
	}
	following := strings.TrimLeft(value[i+len(term):], " :：・")
	return shared.Ptr(!strings.HasPrefix(following, "なし") && !strings.HasPrefix(following, "無し") && !strings.HasPrefix(following, "はありません"))
}

func textValue(v any) string {
	switch value := v.(type) {
	case string:
		return value
	case []any:
		var texts []string
		for _, item := range value {
			if t := textValue(item); t != "" {
				texts = append(texts, t)
			}
		}
		return strings.Join(texts, " ")
	case map[string]any:
		var texts []string
		for _, key := range []string{"bathType", "bath", "type", "name", "breakfastPlace", "breakfast"} {
			if t := textValue(value[key]); t != "" {
				texts = append(texts, t)
			}
		}
		return strings.Join(texts, " ")
	default:
		return ""
	}
}

func decodeRakuten(data []byte) (rakutenHotels, error) {
	var out rakutenHotels
	if json.Unmarshal(data, &out) != nil {
		return out, shared.ErrUnavailable
	}
	return out, nil
}
