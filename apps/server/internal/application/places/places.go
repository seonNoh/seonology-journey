package places

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/place"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

var (
	_ UseCases = (*Service)(nil)
	_ Lookup   = (*Service)(nil)
)

const (
	placesURLTTL         = time.Hour
	placesExternalLimit  = 4 * time.Second // Google과 Hot Pepper를 기다리는 시간
	placesPhotoWidth     = 1200
	placesTransactionMax = 50

	placesNameLimit = 200
	placesMemoLimit = 2000
	placesTagLimit  = 30
	placesTagCount  = 20
	placesURLLimit  = 2000
	placesIDLimit   = 300
)

// placesHome은 지난 날짜를 셀 때의 시간대이다. 가계부의 기준 시간대와 같다.
var placesHome = time.FixedZone("Asia/Tokyo", 9*60*60)

var placesCategories = []string{place.Restaurant, place.Cafe, place.Bakery, place.Bar, place.Grocery, place.Shopping, place.Onsen,
	place.Park, place.Viewpoint, place.Museum, place.Attraction, place.ShrineTemple, place.AquariumZoo, place.Ski, place.Camp,
	place.Waterside, place.Activity, place.Lodging, place.Station, place.RoadStation, place.Clinic, place.Other}

// placesDining은 Hot Pepper에서 찾는 분류이다.
var placesDining = []string{place.Restaurant, place.Cafe, place.Bakery, place.Bar}

func (s *Service) ListPlaces(ctx context.Context, userSub string, query PlaceQuery) (ports.Page[SavedPlace], error) {
	if query.Status == "" {
		query.Status = StatusAll
	}
	if query.Sort == "" {
		query.Sort = SortRecent
	}
	switch {
	case !slices.Contains([]Status{StatusVisited, StatusWished, StatusAll}, query.Status):
		return ports.Page[SavedPlace]{}, placesInvalid("상태")
	case !slices.Contains([]Sort{SortRecent, SortStars, SortVisits, SortDistance, SortName}, query.Sort):
		return ports.Page[SavedPlace]{}, placesInvalid("정렬")
	case query.Sort == SortDistance && query.Near == nil, query.Near != nil && !query.Near.Valid():
		return ports.Page[SavedPlace]{}, placesInvalid("기준 위치")
	case query.Category != nil && !slices.Contains(placesCategories, *query.Category):
		return ports.Page[SavedPlace]{}, placesInvalid("분류")
	}
	if query.Q = strings.TrimSpace(query.Q); utf8.RuneCountInString(query.Q) > placesNameLimit || strings.ContainsRune(query.Q, 0) {
		return ports.Page[SavedPlace]{}, placesInvalid("검색어")
	}
	page, err := s.Places.Places(ctx, userSub, query)
	if err != nil {
		return page, err
	}
	for i := range page.Items {
		s.placesSignCover(ctx, &page.Items[i])
	}
	return page, nil
}

// PlacesByID는 추천이 쓰는 조회이다.
func (s *Service) PlacesByID(ctx context.Context, userSub string, ids []domain.ID) (map[domain.ID]SavedPlace, error) {
	found, err := s.Places.PlacesByID(ctx, userSub, ids)
	if err != nil {
		return nil, err
	}
	for id, value := range found {
		s.placesSignCover(ctx, &value)
		found[id] = value
	}
	return found, nil
}

func (s *Service) CreatePlace(ctx context.Context, userSub string, in PlaceInput) (SavedPlace, error) {
	if err := placesCheckInput(&in); err != nil {
		return SavedPlace{}, err
	}
	var saved SavedPlace
	err := s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		existing, err := s.placesExisting(ctx, userSub, in)
		if err != nil {
			return err
		}
		if existing != nil {
			saved, err = s.Places.StartUsing(ctx, userSub, *existing, in.GooglePlaceID)
			if errors.Is(err, domain.ErrNotFound) {
				return placesInvalid("장소")
			}
		} else {
			saved, err = s.placesInsert(ctx, userSub, in)
		}
		if err != nil || in.Memo == nil && len(in.Tags) == 0 {
			return err
		}
		profile, err := s.Places.LockProfile(ctx, userSub, saved.ID)
		if err != nil {
			return err
		}
		if !placesFillProfile(&profile, in) {
			return nil
		}
		if _, err := s.Places.SaveProfile(ctx, userSub, profile, profile.Version); err != nil {
			return err
		}
		saved, err = s.Places.Place(ctx, userSub, saved.ID)
		return err
	})
	if err != nil {
		return SavedPlace{}, err
	}
	s.placesSignCover(ctx, &saved)
	return saved, nil
}

// placesExisting은 새로 만들지 않고 쓸 장소를 찾는다.
func (s *Service) placesExisting(ctx context.Context, userSub string, in PlaceInput) (*domain.ID, error) {
	if in.CatalogID != nil {
		return in.CatalogID, nil
	}
	if in.GooglePlaceID == nil {
		return nil, nil
	}
	rows, err := s.Places.Catalog(ctx, userSub, place.Lookup{GooglePlaceID: *in.GooglePlaceID})
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if row.GooglePlaceID != nil && *row.GooglePlaceID == *in.GooglePlaceID {
			return &row.ID, nil
		}
	}
	return nil, nil
}

// placesInsert의 좌표는 사용자가 지도에서 확인한 핀이므로 시·군·구를 정할 때 쓴다.
func (s *Service) placesInsert(ctx context.Context, userSub string, in PlaceInput) (SavedPlace, error) {
	area, err := s.Places.AreaAt(ctx, in.Geom)
	if err != nil {
		return SavedPlace{}, err
	}
	var code *string
	if area != nil {
		code = &area.Code
	}
	return s.Places.InsertPlace(ctx, userSub, in, code)
}

// placesFillProfile은 이미 있는 메모를 덮어쓰지 않고 빈 칸과 없는 태그만 채운다. 바뀐 것이 없으면 거짓이다.
func placesFillProfile(profile *Profile, in PlaceInput) bool {
	changed := false
	if profile.Memo == nil && in.Memo != nil {
		profile.Memo, changed = in.Memo, true
	}
	for _, tag := range in.Tags {
		if !slices.Contains(profile.Tags, tag) && len(profile.Tags) < placesTagCount {
			profile.Tags, changed = append(slices.Clone(profile.Tags), tag), true
		}
	}
	return changed
}

func placesCheckInput(in *PlaceInput) error {
	var err error
	if !in.ID.Valid() || in.CatalogID != nil && !in.CatalogID.Valid() {
		return placesInvalid("장소 번호")
	}
	if in.Name, err = placesText(in.Name, "이름", placesNameLimit); err != nil {
		return err
	}
	if !slices.Contains(placesCategories, in.Category) {
		return placesInvalid("분류")
	}
	if !in.CountryCode.Valid() {
		return placesInvalid("국가")
	}
	if !placesPoint(in.Geom) {
		return placesInvalid("좌표")
	}
	for _, field := range []struct {
		value **string
		name  string
		limit int
	}{
		{&in.Address, "주소", placesMemoLimit}, {&in.Phone, "전화번호", placesTagLimit}, {&in.GooglePlaceID, "Google 장소 번호", placesIDLimit},
		{&in.Memo, "메모", placesMemoLimit},
	} {
		if *field.value, err = placesOptionalText(*field.value, field.name, field.limit); err != nil {
			return err
		}
	}
	if in.Website, err = placesWebURL(in.Website, "웹사이트"); err != nil {
		return err
	}
	in.Tags, err = placesTags(in.Tags)
	return err
}

func (s *Service) GetPlace(ctx context.Context, userSub string, id domain.ID) (Detail, error) {
	saved, err := s.Places.Place(ctx, userSub, id)
	if err != nil {
		return Detail{}, err
	}
	today := domain.Date(s.Now().In(placesHome).Format(time.DateOnly))
	detail := Detail{Place: saved}
	if detail.History, err = s.Places.History(ctx, userSub, saved.ID, today); err != nil {
		return Detail{}, err
	}
	limit := placesTransactionMax
	page, err := s.Transactions.ListTransactions(ctx, userSub, ledger.TransactionQuery{PageRequest: ports.PageRequest{Limit: &limit}, PlaceID: &saved.ID})
	if err != nil {
		return Detail{}, err
	}
	detail.Transactions = page.Items
	s.placesExternal(ctx, &detail)
	s.placesSignCover(ctx, &detail.Place)
	s.placesSignHistory(ctx, &detail.History)
	return detail, nil
}

// placesExternal은 Hot Pepper와 Google을 동시에 부른다. 실패하거나 한도를 넘으면 그 구역을 비운다.
// 받은 값은 응답에만 넣고 저장하지 않는다.
func (s *Service) placesExternal(ctx context.Context, detail *Detail) {
	ctx, cancel := context.WithTimeout(ctx, placesExternalLimit)
	defer cancel()
	saved := detail.Place
	var wait sync.WaitGroup
	if s.HotPepper != nil && saved.CountryCode == domain.CountryJP && slices.Contains(placesDining, saved.Category) {
		wait.Go(func() {
			shop, err := s.HotPepper.FindShop(ctx, HotPepperQuery{Name: saved.Name.Original, At: saved.Geom})
			if err != nil {
				s.placesSkip(ctx, "hotpepper", saved.ID, err)
				return
			}
			detail.HotPepper = shop
		})
	}
	if s.Google != nil && saved.GooglePlaceID != nil {
		wait.Go(func() {
			found, err := s.Google.GetDetails(ctx, *saved.GooglePlaceID, "")
			if err != nil {
				s.placesSkip(ctx, "google_details", saved.ID, err)
				return
			}
			if len(found.Photos) > 0 {
				// 사진은 일부만 받아도 보여 준다.
				if found.Photos, err = s.Google.GetPhotos(ctx, found.Photos, placesPhotoWidth); err != nil {
					s.placesSkip(ctx, "google_photo", saved.ID, err)
				}
			}
			detail.Google = &found
		})
	}
	wait.Wait()
}

// placesSkip은 건너뛴 외부 호출을 남긴다. 하루 한도를 다 쓴 것은 정상이므로 경고하지 않는다.
func (s *Service) placesSkip(ctx context.Context, provider string, id domain.ID, err error) {
	if errors.Is(err, ports.ErrQuotaExceeded) {
		s.Log.DebugContext(ctx, "place section skipped", "provider", provider, "place_id", id.String(), "reason", "quota")
		return
	}
	s.Log.WarnContext(ctx, "place section skipped", "provider", provider, "place_id", id.String(), "reason", placesReason(err))
}

// placesReason은 오류의 종류이다. 오류의 글에는 요청한 주소나 이름이 들어 있을 수 있어 남기지 않는다.
func placesReason(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return "timeout"
	case errors.Is(err, domain.ErrRateLimited):
		return "rate_limited"
	case errors.Is(err, domain.ErrProviderUnavailable):
		return "unavailable"
	case errors.Is(err, domain.ErrValidation), errors.Is(err, domain.ErrNotFound):
		return "not_found"
	}
	return "error"
}

func (s *Service) PatchPlace(ctx context.Context, userSub string, id domain.ID, in PlacePatch) (SavedPlace, error) {
	var saved SavedPlace
	err := s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		current, err := s.Places.Place(ctx, userSub, id)
		if err != nil {
			return err
		}
		if in.MergeInto != nil {
			saved, err = s.placesMerge(ctx, userSub, id, current, in)
			return err
		}
		profile, err := s.Places.LockProfile(ctx, userSub, current.ID)
		if err != nil {
			return err
		}
		expected := 0
		if in.ProfileVersion != nil {
			if expected = *in.ProfileVersion; expected < 1 {
				return placesInvalid("버전")
			}
		}
		if profile.Version != expected {
			return domain.VersionConflictError{CurrentVersion: profile.Version}
		}
		if err := placesApply(&profile, in); err != nil {
			return err
		}
		if _, err := s.Places.SaveProfile(ctx, userSub, profile, expected); err != nil {
			return err
		}
		saved, err = s.Places.Place(ctx, userSub, current.ID)
		return err
	})
	if err != nil {
		return SavedPlace{}, err
	}
	s.placesSignCover(ctx, &saved)
	return saved, nil
}

// placesMerge의 current는 id를 읽은 결과이다. 이미 같은 곳에 합친 장소이면 그대로 반환해 다시 보낸 요청이 실패하지 않게 한다.
func (s *Service) placesMerge(ctx context.Context, userSub string, id domain.ID, current SavedPlace, in PlacePatch) (SavedPlace, error) {
	if *in.MergeInto == id {
		return SavedPlace{}, placesInvalid("합칠 장소")
	}
	if in.Alias.Set || in.Memo.Set || in.Tags != nil || in.Cuisine.Set || in.CoverMediaID.Set || in.Hidden != nil {
		return SavedPlace{}, placesInvalid("합치기와 메모 수정을 함께 요청")
	}
	into, err := s.Places.Place(ctx, userSub, *in.MergeInto)
	if errors.Is(err, domain.ErrNotFound) {
		return SavedPlace{}, placesInvalid("합칠 장소")
	} else if err != nil {
		return SavedPlace{}, err
	}
	if into.ID == current.ID {
		if current.ID == id { // 상대를 이미 이 장소에 합쳤다. 방향이 반대인 요청이다
			return SavedPlace{}, placesInvalid("합칠 장소")
		}
		return current, nil
	}
	if err := s.Places.MergePlace(ctx, userSub, current.ID, into.ID); err != nil {
		return SavedPlace{}, err
	}
	return s.Places.Place(ctx, userSub, into.ID)
}

func placesApply(profile *Profile, in PlacePatch) error {
	for _, field := range []struct {
		target **string
		patch  ports.PatchField[string]
		name   string
		limit  int
	}{
		{&profile.Alias, in.Alias, "별칭", placesNameLimit}, {&profile.Memo, in.Memo, "메모", placesMemoLimit}, {&profile.Cuisine, in.Cuisine, "음식 종류", placesNameLimit},
	} {
		if err := placesPatchText(field.target, field.patch, field.name, field.limit); err != nil {
			return err
		}
	}
	if in.Tags != nil {
		tags, err := placesTags(*in.Tags)
		if err != nil {
			return err
		}
		profile.Tags = tags
	}
	placesPatch(&profile.CoverMediaID, in.CoverMediaID)
	if in.Hidden != nil {
		profile.Hidden = *in.Hidden
	}
	return nil
}

// placesSign은 R2 키를 서명 주소로 바꾼다. 사진 주소는 선택 값이므로 실패하면 비워 둔다.
func (s *Service) placesSign(ctx context.Context, key *string) *string {
	if s.Storage == nil || key == nil {
		return nil
	}
	signed, err := s.Storage.PresignDownload(ctx, *key, placesURLTTL)
	if err != nil {
		s.Log.WarnContext(ctx, "place image not signed", "reason", placesReason(err))
		return nil
	}
	return &signed.URL
}

func (s *Service) placesSignCover(ctx context.Context, value *SavedPlace) {
	value.CoverURL = s.placesSign(ctx, value.CoverKey)
}

func (s *Service) placesSignHistory(ctx context.Context, history *History) {
	for i := range history.Dishes {
		history.Dishes[i].CoverURL = s.placesSign(ctx, history.Dishes[i].CoverKey)
	}
	for i := range history.Media {
		item := &history.Media[i]
		item.OriginalURL = s.placesSign(ctx, &item.Value.R2OriginalKey)
		item.ThumbSMURL = s.placesSign(ctx, item.Value.R2ThumbSMKey)
		item.ThumbLGURL = s.placesSign(ctx, item.Value.R2ThumbLGKey)
	}
}

// 아래는 이 패키지의 places, visits, wishes, zones, resolve가 함께 쓰는 함수이다.

func placesInvalid(field string) error { return fmt.Errorf("%w: %s", domain.ErrValidation, field) }

// placesPoint는 유한한 WGS 84 좌표인지 확인한다. 0, 0은 위치를 모르는 기기가 보내는 값이라 거절한다.
func placesPoint(value domain.Point) bool {
	return value.Valid() && !math.IsNaN(value.Lat) && !math.IsNaN(value.Lng) && value != domain.Point{}
}

// placesText는 앞뒤 공백을 떼고 길이를 확인한다.
func placesText(value, field string, limit int) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" || !utf8.ValidString(value) || utf8.RuneCountInString(value) > limit || strings.ContainsRune(value, 0) {
		return "", placesInvalid(field)
	}
	return value, nil
}

// placesOptionalText는 빈 글을 nil로 바꾼다.
func placesOptionalText(value *string, field string, limit int) (*string, error) {
	if value == nil || strings.TrimSpace(*value) == "" {
		return nil, nil
	}
	result, err := placesText(*value, field, limit)
	if err != nil {
		return nil, err
	}
	return &result, nil
}

func placesPatchText(target **string, patch ports.PatchField[string], field string, limit int) error {
	if !patch.Set {
		return nil
	}
	value, err := placesOptionalText(patch.Value, field, limit)
	if err == nil {
		*target = value
	}
	return err
}

func placesPatch[T any](target **T, patch ports.PatchField[T]) {
	if patch.Set {
		*target = patch.Value
	}
}

func placesTags(values []string) ([]string, error) {
	tags := make([]string, 0, len(values))
	for _, value := range values {
		tag, err := placesText(value, "태그", placesTagLimit)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(tags, tag) {
			tags = append(tags, tag)
		}
	}
	if len(tags) > placesTagCount {
		return nil, placesInvalid("태그 수")
	}
	return tags, nil
}

// placesWebURL은 화면에서 여는 주소이므로 http와 https만 받는다.
func placesWebURL(value *string, field string) (*string, error) {
	text, err := placesOptionalText(value, field, placesURLLimit)
	if err != nil || text == nil {
		return nil, err
	}
	parsed, err := url.Parse(*text)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil || parsed.Scheme != "https" && parsed.Scheme != "http" {
		return nil, placesInvalid(field)
	}
	return text, nil
}

// placesMember는 목록에 사람을 넣거나 뺀 새 목록이다.
func placesMember(subs []string, userSub string, included bool) []string {
	result := slices.DeleteFunc(slices.Clone(subs), func(sub string) bool { return sub == userSub })
	if included {
		result = append(result, userSub)
	}
	slices.Sort(result)
	return result
}
