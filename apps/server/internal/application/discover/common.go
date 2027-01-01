package discover

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/place"
)

// localZone은 일본과 한국의 시간대이다. 두 나라 모두 UTC+9이고 서머타임이 없다.
var localZone = time.FixedZone("UTC+9", 9*60*60)

// externalTimeout은 화면이 기다리는 외부 호출 하나의 제한 시간이다.
const externalTimeout = 4 * time.Second

func (s *Service) local() time.Time { return s.Now().In(localZone) }

func dateOf(at time.Time) domain.Date { return domain.Date(at.Format(time.DateOnly)) }

// dayOf는 날짜를 현지 자정으로 바꾼다. DB의 date 칸에서 온 값이므로 형식이 틀리지 않는다.
func dayOf(date domain.Date) time.Time {
	day, _ := time.ParseInLocation(time.DateOnly, string(date), localZone)
	return day
}

func daysBetween(from, to domain.Date) int {
	return int(math.Round(dayOf(to).Sub(dayOf(from)).Hours() / 24))
}

func discoverID() (domain.ID, error) {
	id, err := uuid.NewV7()
	return domain.ID(id), err
}

func discoverInvalid(field string) error { return fmt.Errorf("%w: %s", domain.ErrValidation, field) }

// coarse는 외부에 보낼 수 있도록 위치를 소수점 셋째 자리로 줄인다. 화면이 이미 줄여 보내지만 서버에서도 지킨다.
func coarse(at domain.Point) domain.Point {
	return domain.Point{Lat: math.Round(at.Lat*1000) / 1000, Lng: math.Round(at.Lng*1000) / 1000}
}

func metersBetween(a, b domain.Point) float64 { return place.Point(a).MetersTo(place.Point(b)) }

// external은 외부 호출 하나를 제한 시간 안에서 실행한다. 실패하면 기록만 남기고 그때까지 받은 값을 반환한다.
func external[T any](ctx context.Context, s *Service, name string, run func(context.Context) (T, error)) T {
	ctx, cancel := context.WithTimeout(ctx, externalTimeout)
	defer cancel()
	value, err := run(ctx)
	if err != nil {
		s.Log.WarnContext(ctx, "discover: 외부 자료를 받지 못함", "source", name, "error", err)
	}
	return value
}

// tastes는 분류마다 두 사람의 취향 점수를 한 번만 계산한다. 별점이 없는 사람은 빈 목록으로 넣는다.
type tastes struct {
	stars   map[string]map[string][]float64
	members []Member
	scores  map[string]float64
}

func (s *Service) tastes(ctx context.Context, members []Member) (*tastes, error) {
	stars, err := s.Candidates.Stars(ctx)
	return &tastes{stars: stars, members: members, scores: map[string]float64{}}, err
}

func (t *tastes) of(category string) float64 {
	score, ok := t.scores[category]
	if !ok {
		people := make([][]float64, len(t.members))
		for i, member := range t.members {
			people[i] = t.stars[category][member.Sub]
		}
		score = place.TasteScore(people)
		t.scores[category] = score
	}
	return score
}

// seasonOf는 벚꽃이나 단풍을 보러 가는 분류이고 지금이 볼 만한 시기일 때의 종류이다.
// 장소 자료에는 명소 표시가 없어 공원, 전망대, 절과 신사를 명소로 본다.
func seasonOf(category string, at domain.Point, day time.Time) place.SeasonKind {
	switch category {
	case place.Park, place.Viewpoint, place.ShrineTemple:
		kind, _ := place.SeasonAt(place.Point(at), day)
		return kind
	}
	return ""
}

// history는 후보의 기록을 새로움 점수의 입력으로 바꾼다.
func (c Candidate) history(today time.Time, season place.SeasonKind) place.History {
	h := place.History{Category: c.Category, Wished: c.Wished, Stars: c.Stars}
	if c.Again != nil {
		h.Again = []int{*c.Again}
	}
	if c.LastOn != nil {
		h.Days = daysBetween(*c.LastOn, dateOf(today))
		h.OtherSeason = season != "" && place.DifferentSeason(dayOf(*c.LastOn), today)
	}
	return h
}
