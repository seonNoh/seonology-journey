package places

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"slices"
	"strings"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/place"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const (
	// visitGoogleTTL은 보관 한도인 30일보다 하루 짧다. 하루에 한 번 실행하므로 30일로 두면 다음 실행까지 한도를 넘는다.
	visitGoogleTTL = 29 * 24 * time.Hour
	visitCardLimit = 500 // 한 번에 읽는 카드 수
	// visitSearchAgain 안에 Google에서 찾아본 카드는 저장한 장소에서만 다시 찾는다. 매일 같은 검색으로 한도를 쓰지 않는다.
	visitSearchAgain    = 7 * 24 * time.Hour
	visitGoogleResults  = 5
	visitGoogleFailures = 3  // 연달아 실패하면 이번 실행에서는 더 부르지 않는다
	visitCardAreas      = 10 // 지역 이름 하나에 맞는 시·군·구의 최대 수. 삿포로시의 구가 10개이다
	visitNameMatch      = .6
	// visitTripMeters보다 같은 날의 다른 카드에서 먼 검색 결과는 이름만 같은 다른 곳으로 본다.
	visitTripMeters = 100_000
)

// visitGoogle은 한 번 실행하는 동안의 Google 호출 수이다.
type visitGoogle struct {
	calls, failures int
	closed          bool
}

// visitCoordinates는 29일이 지난 Google 좌표를 바꾸고 좌표가 없는 카드의 장소를 찾는다.
// 카드마다 따로 저장하므로 중간에 멈춰도 다음 실행이 나머지를 이어서 처리한다.
func (r *Recorder) visitCoordinates(ctx context.Context) error {
	now := r.Now()
	cards, err := r.Coordinates.CardsToLocate(ctx, now.Add(-visitGoogleTTL), visitCardLimit)
	if err != nil {
		return err
	}
	google := visitGoogle{closed: r.Search == nil}
	var stored, searched, cleared, conflicts int
	for _, card := range cards {
		found, done, err := r.visitLocate(ctx, card, &google, now)
		if err != nil {
			return err
		}
		switch {
		case found.Geom != nil && *found.Source == CoordGoogle:
			searched++
		case found.Geom != nil:
			stored++
		case card.Geom != nil:
			cleared++ // 찾지 못했거나 Google을 부르지 못했어도 30일이 지난 좌표는 남기지 않는다
		case !done:
			continue
		}
		err = r.Tx.WithinTx(ctx, func(ctx context.Context) error {
			if err := r.Coordinates.SaveCardCoordinates(ctx, found); err != nil {
				return err
			}
			if card.Geom == nil && found.Geom == nil {
				return nil
			}
			_, err := r.Jobs.EnqueueJob(ctx, NewCardLegsJob(card.TripID, now))
			return err
		})
		if errors.Is(err, domain.ErrVersionConflict) || errors.Is(err, domain.ErrNotFound) {
			conflicts++ // 그사이에 사람이 고친 카드는 다음 실행에서 다시 본다
			continue
		}
		if err != nil {
			return err
		}
	}
	r.Log.InfoContext(ctx, "카드 좌표 갱신", slog.Int("cards", len(cards)), slog.Int("stored", stored), slog.Int("google", searched),
		slog.Int("cleared", cleared), slog.Int("conflicts", conflicts), slog.Int("google_calls", google.calls))
	return nil
}

// visitLocate는 카드에 저장할 좌표이다. Geom이 nil이면 확실한 곳이 없다.
// done이 거짓이면 아직 찾아보지 못했거나 최근에 찾아본 카드이므로 좌표가 없는 카드에는 아무것도 적지 않는다.
func (r *Recorder) visitLocate(ctx context.Context, card CardPlace, google *visitGoogle, now time.Time) (CardCoordinates, bool, error) {
	result := CardCoordinates{CardID: card.CardID, Expected: card.Version, PlaceID: card.PlaceID, FetchedAt: now}
	use := func(spot *visitSpot, source Source) CardCoordinates {
		kind := CoordSource(source)
		result.Geom, result.Source, result.PlaceID = &spot.at, &kind, &spot.id
		return result
	}
	if card.PlaceID != nil {
		saved, err := r.Places.Place(ctx, "", *card.PlaceID)
		if err == nil {
			return use(visitSavedSpot(saved), saved.Source), true, nil
		}
		if !errors.Is(err, domain.ErrNotFound) {
			return result, false, err
		}
	}
	country := visitCardCountry(card)
	row, err := r.visitStored(ctx, card, country)
	if err != nil {
		return result, false, err
	}
	if row != nil {
		return use(visitCatalogSpot(*row), row.Source), true, nil
	}
	if card.Geom != nil && card.CoordFetchedAt != nil {
		result.FetchedAt = *card.CoordFetchedAt // 좌표를 비워도 받은 시각을 남겨 확인함에 표시한다
	}
	if card.Geom == nil && card.CoordFetchedAt != nil && now.Sub(*card.CoordFetchedAt) < visitSearchAgain {
		return result, false, nil
	}
	if r.Search == nil {
		return result, true, nil
	}
	found, asked := r.visitAskGoogle(ctx, card, country, google)
	if err := ctx.Err(); err != nil {
		return result, false, err
	}
	if !asked || found == nil {
		return result, asked, nil
	}
	// Google이 알려 준 번호와 위치로 저장한 장소를 한 번 더 찾는다. 있으면 기한이 없는 좌표를 쓴다.
	at := visitPoint(*found.Geom)
	rows, unique, err := r.visitFind(ctx, "", place.Lookup{Name: found.Name, GooglePlaceID: found.ID, Country: string(country), Point: &at})
	if err != nil {
		return result, false, err
	}
	if unique {
		return use(visitCatalogSpot(rows[0]), rows[0].Source), true, nil
	}
	source := CoordGoogle
	result.Geom, result.Source, result.FetchedAt = found.Geom, &source, now
	return result, true, nil
}

func visitCardCountry(card CardPlace) domain.CountryCode {
	if card.CountryCode != nil {
		return *card.CountryCode
	}
	if len(card.TripCountries) == 1 {
		return domain.CountryCode(card.TripCountries[0])
	}
	return ""
}

// visitCardNames는 카드에 적힌 이름이다. 장소 이름이 없을 때만 제목을 쓴다.
func visitCardNames(card CardPlace) []string {
	var names []string
	for _, name := range []*string{card.PlaceNameLocal, card.PlaceName} {
		if name != nil && strings.TrimSpace(*name) != "" {
			names = append(names, strings.TrimSpace(*name))
		}
	}
	if title := strings.TrimSpace(card.Title); len(names) == 0 && title != "" {
		names = append(names, title)
	}
	return slices.Compact(names)
}

func visitFromGoogle(card CardPlace) bool {
	return card.ExternalProvider != nil && (*card.ExternalProvider == "google" || *card.ExternalProvider == "google_places")
}

// visitStored는 장소 번호, 전화번호, 지금 좌표의 150m 안, 여행 지역의 이름 순서로 저장한 장소를 찾는다. 한 곳이 아니면 nil이다.
func (r *Recorder) visitStored(ctx context.Context, card CardPlace, country domain.CountryCode) (*CatalogPlace, error) {
	base := place.Lookup{Country: string(country)}
	if card.Phone != nil {
		base.Phone = *card.Phone
	}
	if card.ExternalPlaceID != nil && visitFromGoogle(card) {
		base.GooglePlaceID = *card.ExternalPlaceID
	}
	if card.Geom != nil {
		at := visitPoint(*card.Geom)
		base.Point = &at
	}
	names := visitCardNames(card)
	for _, name := range append([]string{""}, names...) {
		lookup := base
		if lookup.Name = name; name == "" {
			lookup.Point = nil
		}
		if lookup.Phone == "" && lookup.GooglePlaceID == "" && lookup.Point == nil {
			continue
		}
		found, unique, err := r.visitFind(ctx, "", lookup)
		if err != nil {
			return nil, err
		}
		if unique {
			return &found[0], nil
		}
	}
	if len(names) == 0 {
		return nil, nil
	}
	areas, err := r.visitCardAreas(ctx, card, country)
	if err != nil {
		return nil, err
	}
	matched := make(map[domain.ID]CatalogPlace)
	for _, area := range areas {
		for _, name := range names {
			found, _, err := r.visitFind(ctx, "", place.Lookup{Name: name, AreaCode: area})
			if err != nil {
				return nil, err
			}
			for _, row := range found {
				matched[row.ID] = row
			}
		}
	}
	if len(matched) != 1 {
		return nil, nil
	}
	for _, row := range matched {
		return &row, nil
	}
	return nil, nil
}

// visitCardAreas는 카드의 주소와 여행 지역에 적힌 시·군·구, 같은 날 다른 카드가 있는 시·군·구이다.
func (r *Recorder) visitCardAreas(ctx context.Context, card CardPlace, country domain.CountryCode) ([]string, error) {
	text := slices.Clone(card.TripRegions)
	if card.Address != nil {
		text = append(text, *card.Address)
	}
	var codes []string
	add := func(area Area) {
		if !slices.Contains(codes, area.Code) {
			codes = append(codes, area.Code)
		}
	}
	for _, at := range card.Nearby { // 저장소가 Google 좌표를 빼고 준다
		area, err := r.Places.AreaAt(ctx, at)
		if err != nil {
			return nil, err
		}
		if area != nil {
			add(*area)
		}
	}
	var limit *domain.CountryCode
	if country != "" {
		limit = &country
	}
	for _, name := range text {
		if strings.TrimSpace(name) == "" {
			continue
		}
		areas, err := r.Places.AreasNamed(ctx, name, limit)
		if err != nil {
			return nil, err
		}
		if len(areas) > visitCardAreas { // 도도부현 이름만 적은 지역은 너무 넓어 이름이 같은 곳을 구분할 수 없다
			continue
		}
		for _, area := range areas {
			add(area)
		}
	}
	return codes, nil
}

// visitAskGoogle은 이름으로 검색해 확실한 한 곳만 반환한다. asked가 거짓이면 한도나 장애로 묻지 못했다.
func (r *Recorder) visitAskGoogle(ctx context.Context, card CardPlace, country domain.CountryCode, google *visitGoogle) (found *domain.Place, asked bool) {
	names := visitCardNames(card)
	if len(names) == 0 {
		return nil, true
	}
	if google.closed || google.calls >= MaxGoogleLookups {
		return nil, false
	}
	query := names[0]
	if card.Address != nil && strings.TrimSpace(*card.Address) != "" {
		query += " " + strings.TrimSpace(*card.Address)
	} else if len(card.TripRegions) > 0 {
		query += " " + card.TripRegions[0]
	}
	limit := visitGoogleResults
	search := ports.PlaceSearchQuery{PageRequest: ports.PageRequest{Limit: &limit}, Query: query}
	if country != "" {
		search.CountryCode = &country
	}
	google.calls++
	page, err := r.Search.SearchPlaces(ctx, search)
	if err != nil {
		google.failures++
		if errors.Is(err, domain.ErrRateLimited) || google.failures >= visitGoogleFailures {
			google.closed = true
		}
		// 오류 문구에는 검색어가 들어 있을 수 있어 종류만 남긴다.
		r.Log.WarnContext(ctx, "카드의 장소를 Google에서 찾지 못했습니다", slog.String("card_id", card.CardID.String()),
			slog.Bool("rate_limited", errors.Is(err, domain.ErrRateLimited)))
		return nil, false
	}
	google.failures = 0
	return visitGoogleMatch(card, names, page.Items), true
}

func visitGoogleMatch(card CardPlace, names []string, items []domain.Place) *domain.Place {
	var matched []domain.Place
	for _, item := range items {
		if item.Geom == nil || !item.Geom.Valid() {
			continue
		}
		if visitFromGoogle(card) && card.ExternalPlaceID != nil && item.ID == *card.ExternalPlaceID {
			return &item
		}
		similarity := 0.0
		for _, name := range names {
			similarity = max(similarity, place.NameSimilarity(name, item.Name))
			if item.NameLocal != nil {
				similarity = max(similarity, place.NameSimilarity(name, *item.NameLocal))
			}
		}
		if similarity < visitNameMatch {
			continue
		}
		if len(card.Nearby) > 0 {
			nearest := math.Inf(1)
			for _, at := range card.Nearby {
				nearest = min(nearest, visitPoint(at).MetersTo(visitPoint(*item.Geom)))
			}
			if nearest > visitTripMeters {
				continue
			}
		}
		matched = append(matched, item)
	}
	if len(matched) != 1 { // 지점이 여러 곳이면 사람이 고른다
		return nil
	}
	return &matched[0]
}
