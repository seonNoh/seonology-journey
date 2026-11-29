package lodging

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	shared "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type KoreaTourLodgingConfig struct {
	HTTP                                 shared.HTTP
	KoreanKey, JapaneseKey, LanguageCode string
	CacheTTL                             time.Duration
}

func (cfg KoreaTourLodgingConfig) Validate() error {
	if cfg.KoreanKey == "" && cfg.JapaneseKey == "" {
		return ErrNotConfigured
	}
	if cfg.HTTP.BaseURL != "" && !shared.HTTPURL(cfg.HTTP.BaseURL) {
		return ErrNotConfigured
	}
	if (cfg.LanguageCode == "ja" && cfg.JapaneseKey == "") || (cfg.LanguageCode == "ko" && cfg.KoreanKey == "") {
		return ErrNotConfigured
	}
	return nil
}

type KoreaTourLodgingAdapter struct {
	cfg   KoreaTourLodgingConfig
	cache shared.Cache
}

var _ ports.LodgingPort = (*KoreaTourLodgingAdapter)(nil)

func NewKoreaTourLodgingAdapter(cfg KoreaTourLodgingConfig, cache shared.Cache) (*KoreaTourLodgingAdapter, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	cfg.HTTP = cfg.HTTP.WithDefault("https://apis.data.go.kr")
	if cfg.LanguageCode == "" && cfg.KoreanKey == "" {
		cfg.LanguageCode = "ja"
	}
	return &KoreaTourLodgingAdapter{cfg, cache}, nil
}

type tourService struct{ name, path, contentType, key string }

func (a *KoreaTourLodgingAdapter) service(language string) tourService {
	if language == "ja" {
		return tourService{TourJapaneseProvider, "/B551011/JpnService2/", "80", a.cfg.JapaneseKey}
	}
	return tourService{TourProvider, "/B551011/KorService2/", "32", a.cfg.KoreanKey}
}

type tourItem struct {
	ContentID, Title, Addr1, Addr2, MapX, MapY, Tel, FirstImage, Overview              string
	CheckInTime, CheckOutTime, Hanok, ParkingLodging, SubFacility, RoomType, FoodPlace string
}
type tourBody struct {
	Items                         json.RawMessage
	NumOfRows, PageNo, TotalCount int
}

func (b tourBody) items() ([]tourItem, error) {
	if len(b.Items) == 0 || bytes.Equal(b.Items, []byte("null")) || bytes.Equal(b.Items, []byte(`""`)) {
		return nil, nil
	}
	var items struct{ Item []tourItem }
	if json.Unmarshal(b.Items, &items) != nil {
		return nil, shared.ErrUnavailable
	}
	return items.Item, nil
}

func (a *KoreaTourLodgingAdapter) get(ctx context.Context, s tourService, operation string, q url.Values) (tourBody, error) {
	if s.key == "" {
		return tourBody{}, ErrNotConfigured
	}
	return shared.Cached(ctx, a.cache, s.name, operation, q.Encode(), a.cfg.CacheTTL, func() (tourBody, error) {
		q.Set("serviceKey", s.key)
		q.Set("MobileOS", "ETC")
		q.Set("MobileApp", "Journey")
		q.Set("_type", "json")
		data, err := a.cfg.HTTP.Do(ctx, http.MethodGet, s.path+operation, q, nil, nil)
		status := shared.Status(err)
		isGatewayResponse := bytes.HasPrefix(bytes.TrimSpace(data), []byte("<")) &&
			(err == nil || status == http.StatusBadRequest || status == http.StatusForbidden)
		if isGatewayResponse {
			var out struct {
				Code string `xml:"cmmMsgHeader>returnReasonCode"`
			}
			if xml.Unmarshal(data, &out) != nil {
				return tourBody{}, shared.ErrUnavailable
			}
			if out.Code == "22" {
				return tourBody{}, shared.ErrRateLimited
			}
			return tourBody{}, shared.ErrUnavailable
		}
		if err != nil {
			return tourBody{}, err
		}
		var out struct {
			Response struct {
				Header struct{ ResultCode string }
				Body   tourBody
			}
		}
		if json.Unmarshal(data, &out) != nil {
			return tourBody{}, shared.ErrUnavailable
		}
		switch out.Response.Header.ResultCode {
		case "0000", "00":
			return out.Response.Body, nil
		case "03", "0003":
			return tourBody{}, nil
		case "22", "0022":
			return tourBody{}, shared.ErrRateLimited
		case "10", "11", "0010", "0011":
			return tourBody{}, domain.ErrValidation
		default:
			return tourBody{}, shared.ErrUnavailable
		}
	})
}

func (a *KoreaTourLodgingAdapter) SearchLodging(ctx context.Context, q ports.PlaceSearchQuery) (ports.Page[domain.LodgingCandidate], error) {
	return a.SearchLodgingInLanguage(ctx, q, a.cfg.LanguageCode)
}

func (a *KoreaTourLodgingAdapter) SearchLodgingInLanguage(ctx context.Context, q ports.PlaceSearchQuery, language string) (ports.Page[domain.LodgingCandidate], error) {
	var page ports.Page[domain.LodgingCandidate]
	if q.CountryCode != nil && *q.CountryCode != domain.CountryKR {
		return page, shared.ErrUnavailable
	}
	if language == "" {
		language = a.cfg.LanguageCode
	}
	s := a.service(language)
	params := url.Values{}
	op := "searchStay2"
	if strings.TrimSpace(q.Query) != "" {
		op = "searchKeyword2"
		params.Set("keyword", q.Query)
		params.Set("contentTypeId", s.contentType)
	}
	params.Set("pageNo", "1")
	if q.Cursor != nil {
		params.Set("pageNo", *q.Cursor)
	}
	if q.Limit != nil {
		params.Set("numOfRows", strconv.Itoa(*q.Limit))
	}
	out, err := a.get(ctx, s, op, params)
	if err != nil {
		return page, err
	}
	items, err := out.items()
	if err != nil {
		return page, err
	}
	for _, item := range items {
		page.Items = append(page.Items, item.metadata(s.name).LodgingCandidate)
	}
	if len(page.Items) > 0 && out.PageNo > 0 && out.NumOfRows > 0 && out.PageNo*out.NumOfRows < out.TotalCount {
		page.NextCursor = shared.Ptr(strconv.Itoa(out.PageNo + 1))
	}
	return page, nil
}
func (a *KoreaTourLodgingAdapter) GetLodgingDetail(ctx context.Context, ref ports.ProviderRef) (domain.LodgingCandidate, error) {
	out, err := a.GetLodgingMetadata(ctx, ref)
	return out.LodgingCandidate, err
}
func (a *KoreaTourLodgingAdapter) GetLodgingMetadata(ctx context.Context, ref ports.ProviderRef) (LodgingMetadata, error) {
	var out LodgingMetadata
	if ref.ID == "" || (ref.Provider != TourProvider && ref.Provider != TourJapaneseProvider) {
		return out, domain.ErrValidation
	}
	language := "ko"
	if ref.Provider == TourJapaneseProvider {
		language = "ja"
	}
	s := a.service(language)
	common, err := a.get(ctx, s, "detailCommon2", url.Values{"contentId": {ref.ID}})
	if err != nil {
		return out, err
	}
	items, err := common.items()
	if err != nil {
		return out, err
	}
	if len(items) == 0 {
		return out, domain.ErrNotFound
	}
	out = items[0].metadata(s.name)
	intro, err := a.get(ctx, s, "detailIntro2", url.Values{"contentId": {ref.ID}, "contentTypeId": {s.contentType}})
	if err != nil {
		return out, err
	}
	details, err := intro.items()
	if err != nil {
		return out, err
	}
	if len(details) > 0 {
		d := details[0]
		out.Parking, out.Facilities, out.BreakfastPlace = d.ParkingLodging, d.SubFacility, d.FoodPlace
		info := d.metadata(s.name).Details
		info.Phone = out.Phone
		out.Details = info
	}
	return out, nil
}

func (r tourItem) metadata(provider string) LodgingMetadata {
	p := domain.Place{ID: r.ContentID, Provider: provider, CountryCode: domain.CountryKR, Name: r.Title, Phone: shared.Text(r.Tel),
		Address: shared.Text(strings.TrimSpace(r.Addr1 + " " + r.Addr2)), Geom: point(r.MapY, r.MapX)}
	if provider == TourProvider {
		p.NameLocal = shared.Text(r.Title)
	}
	if r.FirstImage != "" {
		p.PhotoRefs = []string{r.FirstImage}
	}
	details := &domain.LodgingDetails{CheckInTime: shared.Text(r.CheckInTime), CheckOutTime: shared.Text(r.CheckOutTime), RoomType: shared.Text(r.RoomType), Phone: p.Phone}
	if r.Hanok == "1" || strings.EqualFold(r.Hanok, "Y") {
		details.HotelType = shared.Ptr(domain.Pension)
	}
	return LodgingMetadata{LodgingCandidate: domain.LodgingCandidate{Place: p, Details: details}, Overview: r.Overview}
}
func point(lat, lng string) *domain.Point {
	y, ey := strconv.ParseFloat(lat, 64)
	x, ex := strconv.ParseFloat(lng, 64)
	p := domain.Point{Lat: y, Lng: x}
	if ey != nil || ex != nil || !p.Valid() || (y == 0 && x == 0) {
		return nil
	}
	return &p
}
