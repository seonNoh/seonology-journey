package places

import (
	"cmp"
	"context"
	"errors"
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/place"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const (
	resolveTextLimit     = 5000
	resolveNameLimit     = 40 // 이보다 길면 이름이 아니라 글로 본다
	resolveMaxLinks      = 2
	resolveMaxPhones     = 3
	resolveMaxMentions   = 5
	resolveMaxPerMention = 3
	resolveMaxGoogle     = 3 // 한 요청에서 쓰는 Google 이름 검색 수
	resolveMaxAreas      = 3 // 이보다 많은 지역이 맞으면 이름으로 먼저 찾은 뒤 지역으로 거른다

	resolveSimilarity     = .6 // 같은 시·군·구의 이름 기준과 같다
	resolveUnknownArea    = .7 // 지역을 모르고 이름만 같은 후보의 신뢰도에 곱하는 값
	resolveLinkConfidence = .9 // 링크에 적힌 장소
)

var (
	resolveLinkPattern = regexp.MustCompile(`https?://[^\s<>"'「」『』()（）\[\]]+`)
	// 숫자 묶음 2~4개. 앞뒤에 숫자가 이어지면 전화번호로 보지 않는다.
	resolvePhonePattern = regexp.MustCompile(`(?:^|[^0-9+])(\+?[0-9]{1,4}(?:[-‐‑–−ー. ()（）]{1,2}[0-9]{1,4}){1,4}|0[0-9]{8,10}|\+[0-9]{9,13})(?:$|[^0-9])`)
	resolvePhoneMark    = regexp.MustCompile(`(?i)(?:tel|phone|전화번호|전화|電話番号|電話|\x{260E}|\x{2121}|\x{1F4DE})\s*[:：.]?\s*`)
)

// resolving은 요청 하나에서 모은 후보와 남은 Google 검색 수이다.
type resolving struct {
	userSub string
	country *domain.CountryCode
	near    *domain.Point
	google  int
	area    *Area // near가 든 시·군·구
	found   []Candidate
}

// ResolvePlaces는 외부 서비스를 부르므로 트랜잭션 밖에서 호출한다.
// Google에서 받은 글, 링크에서 읽은 이름은 Extractor에 넘기지 않는다.
func (s *Service) ResolvePlaces(ctx context.Context, userSub string, in ResolveInput) ([]Candidate, error) {
	text, links, given, err := resolveInput(in)
	if err != nil {
		return nil, err
	}
	state := &resolving{userSub: userSub, country: in.Country, near: in.Near, google: resolveMaxGoogle}

	text, phones := resolvePhones(text)
	for _, phone := range phones {
		if err := s.resolvePhone(ctx, state, phone); err != nil {
			return nil, err
		}
	}
	if len(state.found) > 0 {
		return state.found, nil
	}

	var linkErr error
	for _, link := range links {
		if s.Links == nil {
			break
		}
		resolved, err := s.Links.ResolveLink(ctx, link)
		if err != nil {
			if ctx.Err() != nil {
				return nil, err
			}
			if link == given {
				linkErr = err
			}
			continue // 글이 있으면 글로 찾는다. 글 속의 주소는 지도가 아닌 경우가 많다
		}
		if err := s.resolveLink(ctx, state, resolved); err != nil {
			return nil, err
		}
	}
	if len(state.found) > 0 {
		return state.found, nil
	}
	if strings.TrimSpace(text) == "" {
		return state.found, linkErr
	}
	if err := s.resolveText(ctx, state, text); err != nil {
		return nil, err
	}
	return state.found, nil
}

// resolveInput은 글에서 주소를 떼어 낸다. given은 url 칸으로 받은 주소이다.
func resolveInput(in ResolveInput) (text string, links []string, given string, err error) {
	if in.ImageUploadID != nil {
		return "", nil, "", placesInvalid("화면 캡처는 글자로 바꿔 보내야 합니다")
	}
	if in.Near != nil && !placesPoint(*in.Near) {
		return "", nil, "", placesInvalid("좌표")
	}
	if in.Country != nil && !in.Country.Valid() {
		return "", nil, "", placesInvalid("국가")
	}
	value, err := placesOptionalText(in.Text, "글", resolveTextLimit)
	if err != nil {
		return "", nil, "", err
	}
	address, err := placesOptionalText(in.URL, "주소", placesURLLimit)
	if err != nil {
		return "", nil, "", err
	}
	if value == nil && address == nil {
		return "", nil, "", placesInvalid("글이나 주소")
	}
	if address != nil {
		given = *address
		links = append(links, given)
	}
	if value != nil {
		for _, link := range resolveLinkPattern.FindAllString(*value, -1) {
			if link = strings.TrimRight(link, ".,!?。、，！？…"); !slices.Contains(links, link) {
				links = append(links, link)
			}
		}
		text = strings.TrimSpace(resolveLinkPattern.ReplaceAllString(*value, "\n"))
		if given == "" && text == "" && len(links) > 0 {
			given = links[0]
		}
	}
	return text, links[:min(len(links), resolveMaxLinks)], given, nil
}

// resolvePhones는 글에서 전화번호를 떼어 낸다. 날짜와 금액을 번호로 잘못 읽지 않도록 국내 번호나 국가 번호로 시작하고 9자리 이상인 것만 쓴다.
func resolvePhones(text string) (rest string, phones []string) {
	rest = text
	for _, match := range resolvePhonePattern.FindAllStringSubmatch(text, -1) {
		phone := strings.TrimSpace(match[1])
		digits := strings.Count(strings.Map(func(char rune) rune {
			if char >= '0' && char <= '9' {
				return 'd'
			}
			return -1
		}, phone), "d")
		prefixed := strings.HasPrefix(phone, "0") || strings.HasPrefix(phone, "+") || strings.HasPrefix(phone, "81") || strings.HasPrefix(phone, "82")
		if digits < 9 || digits > 13 || !prefixed {
			continue
		}
		rest = strings.Replace(rest, phone, " ", 1)
		if !slices.Contains(phones, phone) && len(phones) < resolveMaxPhones {
			phones = append(phones, phone)
		}
	}
	if len(phones) > 0 {
		rest = resolvePhoneMark.ReplaceAllString(rest, " ")
	}
	return strings.TrimSpace(rest), phones
}

// resolveCountries는 국내 번호를 비교할 국가이다. 모르면 두 나라의 번호로 모두 찾는다.
func resolveCountries(country *domain.CountryCode) []string {
	if country != nil && (*country == domain.CountryJP || *country == domain.CountryKR) {
		return []string{string(*country)}
	}
	return []string{string(domain.CountryJP), string(domain.CountryKR)}
}

func (s *Service) resolvePhone(ctx context.Context, state *resolving, phone string) error {
	for _, country := range resolveCountries(state.country) {
		if err := s.resolveLookup(ctx, state, place.Lookup{Phone: phone, Country: country}, nil); err != nil {
			return err
		}
	}
	return nil
}

// resolveLink의 좌표는 Google에서 온 값일 수 있으므로 150m 안의 이름을 비교할 때만 쓰고 시·군·구는 정하지 않는다.
func (s *Service) resolveLink(ctx context.Context, state *resolving, link ResolvedLink) error {
	lookup := place.Lookup{Country: resolveCountry(state.country), Point: resolvePoint(link.At)}
	if link.Name != nil {
		lookup.Name = *link.Name
	}
	if link.GooglePlaceID != nil {
		lookup.GooglePlaceID = *link.GooglePlaceID
	}
	before := len(state.found)
	if lookup.GooglePlaceID != "" || lookup.Point != nil {
		if err := s.resolveLookup(ctx, state, lookup, nil); err != nil || len(state.found) > before {
			return err
		}
	}
	if link.Name == nil {
		return nil
	}
	if link.At != nil || link.GooglePlaceID != nil {
		// 링크만으로 등록할 수 있으므로 Google 이름 검색을 쓰지 않는다.
		state.add(Candidate{Name: Name{Original: *link.Name}, Geom: link.At, GooglePlaceID: link.GooglePlaceID, Confidence: resolveLinkConfidence})
		return nil
	}
	return s.resolveMention(ctx, state, Mention{Name: *link.Name})
}

// resolveText는 짧은 한 줄이면 이름으로 먼저 찾고, 없으면 글에서 가게를 뽑는다.
func (s *Service) resolveText(ctx context.Context, state *resolving, text string) error {
	name, single := resolveTitle(text)
	if single {
		if err := s.resolveSaved(ctx, state, Mention{Name: name}); err != nil || len(state.found) > 0 {
			return err
		}
	}
	mentions := []Mention{{Name: name}}
	if s.Extractor != nil {
		extracted, err := s.Extractor.ExtractPlaces(ctx, text)
		switch {
		case err != nil && ctx.Err() != nil:
			return err
		case err != nil:
			s.Log.WarnContext(ctx, "place extraction skipped", "reason", placesReason(err))
			if !single { // 긴 글의 첫 줄은 가게 이름이 아닌 경우가 많아 Google 한도를 쓰지 않는다
				return err
			}
		case len(extracted) > 0:
			mentions = extracted[:min(len(extracted), resolveMaxMentions)]
		case !single:
			return nil // 글에 가게가 없다
		}
	}
	for _, mention := range mentions {
		if err := s.resolveMention(ctx, state, mention); err != nil {
			return err
		}
	}
	return nil
}

// resolveTitle은 글자가 있는 첫 줄이다. 그 줄뿐이고 짧으면 single이 참이다.
func resolveTitle(text string) (title string, single bool) {
	lines := 0
	for line := range strings.Lines(text) {
		if line = strings.TrimSpace(line); !strings.ContainsFunc(line, func(char rune) bool { return unicode.IsLetter(char) || unicode.IsDigit(char) }) {
			continue
		}
		if lines++; lines == 1 {
			title = line
		}
	}
	return title, lines == 1 && utf8.RuneCountInString(title) <= resolveNameLimit
}

// resolveMention은 저장한 장소에서 먼저 찾고 없을 때만 Google 이름 검색을 쓴다.
func (s *Service) resolveMention(ctx context.Context, state *resolving, mention Mention) error {
	if mention.Name = strings.TrimSpace(mention.Name); mention.Name == "" {
		return nil
	}
	before := len(state.found)
	if err := s.resolveSaved(ctx, state, mention); err != nil || len(state.found) > before {
		return err
	}
	return s.resolveGoogle(ctx, state, mention)
}

// resolveSaved는 전화번호, 150m 안의 이름, 같은 시·군·구의 이름, 지역을 모르는 이름 순서로 찾는다.
func (s *Service) resolveSaved(ctx context.Context, state *resolving, mention Mention) error {
	before := len(state.found)
	if mention.Phone != nil {
		if err := s.resolvePhone(ctx, state, *mention.Phone); err != nil || len(state.found) > before {
			return err
		}
	}
	areas, named, err := s.resolveAreas(ctx, state, mention.Area)
	if err != nil {
		return err
	}
	lookup := place.Lookup{Name: mention.Name, Country: resolveCountry(state.country)}
	if !named {
		lookup.Point = resolvePoint(state.near)
	}
	if len(areas) > 0 && len(areas) <= resolveMaxAreas {
		for _, area := range areas {
			lookup.AreaCode = area.Code
			if err := s.resolveLookup(ctx, state, lookup, &mention.Name); err != nil {
				return err
			}
		}
	} else if lookup.Point != nil {
		if err := s.resolveLookup(ctx, state, lookup, &mention.Name); err != nil {
			return err
		}
	}
	if len(state.found) > before || named && len(areas) <= resolveMaxAreas {
		return nil // 글에 적힌 지역에 없으면 다른 지역의 같은 이름을 보여 주지 않는다
	}
	return s.resolveAnywhere(ctx, state, mention, areas)
}

// resolveAreas는 글에 적힌 지역을 먼저 쓰고, 없으면 지금 있는 시·군·구를 쓴다. 글에 적힌 지역이면 named가 참이다.
func (s *Service) resolveAreas(ctx context.Context, state *resolving, text *string) (areas []Area, named bool, err error) {
	if text != nil && strings.TrimSpace(*text) != "" {
		if areas, err = s.Places.AreasNamed(ctx, *text, state.country); err != nil || len(areas) > 0 {
			return areas, true, err
		}
	}
	if state.near == nil {
		return nil, false, nil
	}
	if state.area == nil {
		if state.area, err = s.Places.AreaAt(ctx, *state.near); err != nil || state.area == nil {
			return nil, false, err
		}
	}
	return []Area{*state.area}, false, nil
}

// resolveAnywhere는 이름만 아는 장소를 전체 자료에서 찾는다. 지역이 여러 곳이면 그 지역의 장소만 남긴다.
func (s *Service) resolveAnywhere(ctx context.Context, state *resolving, mention Mention, areas []Area) error {
	rows, err := s.Places.Catalog(ctx, state.userSub, place.Lookup{Name: mention.Name, Country: resolveCountry(state.country)})
	if err != nil {
		return err
	}
	type scored struct {
		CatalogPlace
		similarity float64
	}
	var matched []scored
	for _, row := range rows {
		inArea := len(areas) <= resolveMaxAreas || row.AreaCode != nil && slices.ContainsFunc(areas, func(area Area) bool { return area.Code == *row.AreaCode })
		similarity := resolveNameScore(mention.Name, row)
		if similarity < resolveSimilarity || !inArea || state.country != nil && row.CountryCode != *state.country {
			continue
		}
		matched = append(matched, scored{row, similarity})
	}
	slices.SortStableFunc(matched, func(a, b scored) int {
		return cmp.Or(cmp.Compare(b.similarity, a.similarity), cmp.Compare(resolveRank(a.CatalogPlace), resolveRank(b.CatalogPlace)))
	})
	for _, item := range matched[:min(len(matched), resolveMaxPerMention)] {
		state.add(resolveCandidate(item.CatalogPlace, item.similarity*resolveUnknownArea, &mention.Name))
	}
	return nil
}

// resolveRank는 전에 갔거나 찜한 장소를 앞에 둔다.
func resolveRank(row CatalogPlace) int {
	if row.InUse {
		return 0
	}
	return 1
}

func (s *Service) resolveLookup(ctx context.Context, state *resolving, lookup place.Lookup, source *string) error {
	rows, err := s.Places.Catalog(ctx, state.userSub, lookup)
	if err != nil {
		return err
	}
	byID := make(map[string]CatalogPlace, len(rows))
	candidates := make([]place.Candidate, len(rows))
	for i, row := range rows {
		byID[row.ID.String()] = row
		candidates[i] = resolveDomain(row)
	}
	found, _ := place.FindCandidates(lookup, candidates)
	for _, item := range found {
		row := byID[item.ID]
		state.add(resolveCandidate(row, resolveConfidence(lookup, item, row), source))
	}
	return nil
}

func resolveDomain(row CatalogPlace) place.Candidate {
	return place.Candidate{ID: row.ID.String(), Names: resolveNames(row), Phone: resolveValue(row.Phone), Country: string(row.CountryCode),
		GooglePlaceID: resolveValue(row.GooglePlaceID), Point: place.Point(row.Geom), AreaCode: resolveValue(row.AreaCode)}
}

func resolveNames(row CatalogPlace) []string {
	names := []string{row.Name.Original}
	for _, name := range []*string{row.Name.Ko, row.Name.Ja, row.Alias} {
		if name != nil {
			names = append(names, *name)
		}
	}
	return names
}

func resolveNameScore(name string, row CatalogPlace) float64 {
	best := 0.0
	for _, other := range resolveNames(row) {
		best = max(best, place.NameSimilarity(name, other))
	}
	return best
}

// resolveConfidence는 전화번호나 장소 번호가 같으면 정해진 값, 이름으로 찾았으면 유사도이다.
func resolveConfidence(lookup place.Lookup, item place.Candidate, row CatalogPlace) float64 {
	phone := place.NormalizePhone(lookup.Phone, lookup.Country)
	switch {
	case phone != "" && phone == place.NormalizePhone(item.Phone, cmp.Or(item.Country, lookup.Country)):
		return place.ReceiptPhoneConfidence
	case lookup.GooglePlaceID != "" && lookup.GooglePlaceID == item.GooglePlaceID:
		return 1
	}
	return resolveNameScore(lookup.Name, row)
}

func resolveCandidate(row CatalogPlace, confidence float64, source *string) Candidate {
	id, category, at := row.ID, row.Category, row.Geom
	return Candidate{Name: row.Name, Category: &category, Address: row.Address, Geom: &at, CatalogID: &id, GooglePlaceID: row.GooglePlaceID,
		Confidence: resolveRound(confidence), SourceText: source}
}

// resolveGoogle의 결과는 받은 순서대로 응답에만 넣는다. 한도를 다 썼거나 실패하면 저장한 장소만으로 답한다.
func (s *Service) resolveGoogle(ctx context.Context, state *resolving, mention Mention) error {
	if s.Search == nil || state.google == 0 {
		return nil
	}
	state.google--
	query, limit := mention.Name, resolveMaxPerMention
	if mention.Area != nil && strings.TrimSpace(*mention.Area) != "" {
		query += " " + strings.TrimSpace(*mention.Area)
	} else if state.area != nil {
		query += " " + state.area.Name
	}
	page, err := s.Search.SearchPlaces(ctx, ports.PlaceSearchQuery{PageRequest: ports.PageRequest{Limit: &limit}, Query: query, CountryCode: state.country})
	if err != nil {
		if ctx.Err() != nil {
			return err
		}
		if !errors.Is(err, ports.ErrQuotaExceeded) {
			s.Log.WarnContext(ctx, "place search skipped", "reason", placesReason(err))
		}
		return nil
	}
	for _, item := range page.Items[:min(len(page.Items), limit)] {
		if item.ID == "" || item.Name == "" {
			continue
		}
		id, source := item.ID, mention.Name
		state.add(Candidate{Name: Name{Original: item.Name}, Address: item.Address, Geom: item.Geom, GooglePlaceID: &id,
			Confidence: resolveRound(place.NameSimilarity(mention.Name, item.Name)), SourceText: &source})
	}
	return nil
}

// add는 이미 찾은 장소를 다시 넣지 않는다.
func (r *resolving) add(candidate Candidate) {
	if slices.ContainsFunc(r.found, func(other Candidate) bool {
		return candidate.CatalogID != nil && other.CatalogID != nil && *candidate.CatalogID == *other.CatalogID ||
			candidate.GooglePlaceID != nil && other.GooglePlaceID != nil && *candidate.GooglePlaceID == *other.GooglePlaceID
	}) {
		return
	}
	r.found = append(r.found, candidate)
}

func resolveCountry(country *domain.CountryCode) string {
	if country == nil || *country == domain.CountryOther {
		return ""
	}
	return string(*country)
}

func resolvePoint(at *domain.Point) *place.Point {
	if at == nil {
		return nil
	}
	point := place.Point(*at)
	return &point
}

func resolveValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func resolveRound(value float64) float64 { return math.Round(value*100) / 100 }
