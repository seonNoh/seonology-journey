package discover

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"slices"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/place"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const (
	defaultRevisits = 50
	maxRevisits     = 100
	dismissDays     = 14
)

// revisitCursor는 마지막 항목의 위치이다. 점수는 날마다 바뀌므로 첫 쪽의 날짜로 계속 계산한다.
type revisitCursor struct {
	On    domain.Date `json:"d"`
	Score float64     `json:"s"`
	ID    domain.ID   `json:"i"`
}

func compareRevisit(a, b revisitCursor) int {
	return cmp.Or(cmp.Compare(b.Score, a.Score), bytes.Compare(a.ID[:], b.ID[:]))
}

// ListRevisits는 새로움이 0.6을 넘은 곳을 높은 순으로 반환한다. 추천을 저장하지 않으므로 ID는 장소 번호이다.
func (s *Service) ListRevisits(ctx context.Context, userSub string, page ports.PageRequest) (ports.Page[Recommendation], error) {
	var none ports.Page[Recommendation]
	limit, start := defaultRevisits, revisitCursor{On: dateOf(s.local())}
	if page.Limit != nil {
		limit = *page.Limit
	}
	if limit < 1 || limit > maxRevisits {
		return none, discoverInvalid("항목 수")
	}
	if page.Cursor != nil {
		start = revisitCursor{}
		raw, err := base64.RawURLEncoding.DecodeString(*page.Cursor)
		if err != nil || json.Unmarshal(raw, &start) != nil || !start.On.Valid() || !start.ID.Valid() {
			return none, discoverInvalid("커서")
		}
	}
	candidates, err := s.Candidates.RevisitCandidates(ctx, userSub, start.On)
	if err != nil {
		return none, err
	}
	members, err := s.Candidates.Members(ctx)
	if err != nil {
		return none, err
	}
	taste, err := s.tastes(ctx, members)
	if err != nil {
		return none, err
	}

	today := dayOf(start.On)
	type item struct {
		Recommendation
		position revisitCursor
	}
	var items []item
	for _, c := range candidates {
		season := seasonOf(c.Category, c.Geom, today)
		h := c.history(today, season)
		h.Wished = false // 찜한 곳이라는 이유만으로 어제 다녀온 곳을 다시 권하지 않는다
		novelty, ok := h.Novelty()
		if !ok || novelty <= place.RevisitThreshold {
			continue
		}
		position := revisitCursor{On: start.On, Score: novelty, ID: c.PlaceID}
		if page.Cursor != nil && compareRevisit(position, start) <= 0 {
			continue
		}
		facts := place.NearbyFacts{Today: today, Season: season, BothAgain: c.BothAgain}
		if c.LastOn != nil {
			last := dayOf(*c.LastOn)
			facts.LastVisit = &last
		}
		reasons := place.NearbyReasons(place.NearbyScores{Novelty: novelty, Taste: taste.of(c.Category)}, facts)
		items = append(items, item{Recommendation{ID: c.PlaceID, Score: novelty, Reasons: reasons}, position})
	}
	slices.SortFunc(items, func(a, b item) int { return compareRevisit(a.position, b.position) })

	result := ports.Page[Recommendation]{Items: []Recommendation{}}
	if len(items) > limit {
		items = items[:limit]
		raw, err := json.Marshal(items[limit-1].position)
		if err != nil {
			return none, err
		}
		next := base64.RawURLEncoding.EncodeToString(raw)
		result.NextCursor = &next
	}
	ids := make([]domain.ID, len(items))
	for i, item := range items {
		ids[i] = item.ID
	}
	found, err := s.Places.PlacesByID(ctx, userSub, ids)
	if err != nil {
		return none, err
	}
	for _, item := range items {
		if value, ok := found[item.ID]; ok {
			item.Place = value
			result.Items = append(result.Items, item.Recommendation)
		}
	}
	return result, nil
}

// Dismiss는 오늘부터 14일 동안 뺀다. 조회는 until_on이 오늘보다 뒤인 행만 본다.
func (s *Service) Dismiss(ctx context.Context, userSub string, placeID domain.ID) error {
	return s.Candidates.Dismiss(ctx, userSub, placeID, dateOf(s.local().AddDate(0, 0, dismissDays)))
}
