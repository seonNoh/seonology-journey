package places

import (
	"context"
	"errors"
	"slices"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

var _ VisitUseCases = (*Service)(nil)

const (
	visitsCommentLimit = 1000
	visitsKeyLimit     = 300
	visitsPeopleLimit  = 10
)

var (
	visitsSources = []VisitSource{VisitManual, VisitPhoto, VisitGeofence, VisitTimeline, VisitReceipt, VisitCard}
	visitsStates  = []VisitState{VisitSuggested, VisitConfirmed, VisitRejected}
)

func (s *Service) ListVisits(ctx context.Context, userSub string, query VisitQuery) (ports.Page[Visit], error) {
	switch {
	case query.State != nil && !slices.Contains(visitsStates, *query.State):
		return ports.Page[Visit]{}, placesInvalid("방문 상태")
	case query.From != nil && !query.From.Valid(), query.To != nil && !query.To.Valid(),
		query.From != nil && query.To != nil && *query.From > *query.To:
		return ports.Page[Visit]{}, placesInvalid("기간")
	}
	return s.Visits.Visits(ctx, userSub, query)
}

// CreateVisit의 구역 제외, 중복, 합치기, 신뢰도는 RecordVisit이 정한다.
func (s *Service) CreateVisit(ctx context.Context, userSub string, in VisitInput) (Visit, error) {
	if err := visitsCheckInput(&in); err != nil {
		return Visit{}, err
	}
	recorded, err := s.Recorder.RecordVisit(ctx, userSub, Signal{VisitInput: in})
	if err != nil {
		return Visit{}, err
	}
	switch {
	case recorded.Outcome == OutcomePrivate:
		return Visit{}, ErrPrivateZone
	case recorded.Visit == nil: // 지운 방문과 같은 신호이다. 다시 만들지 않는다
		return Visit{}, domain.ErrAlreadyExists
	}
	return *recorded.Visit, nil
}

func visitsCheckInput(in *VisitInput) error {
	var err error
	switch {
	case !in.ID.Valid():
		return placesInvalid("방문 번호")
	case !slices.Contains(visitsSources, in.Source):
		return placesInvalid("방문 출처")
	case in.State != nil && !slices.Contains(visitsStates, *in.State):
		return placesInvalid("방문 상태")
	case in.Geom != nil && !placesPoint(*in.Geom):
		return placesInvalid("좌표")
	case in.Confidence != nil && !(*in.Confidence >= 0 && *in.Confidence <= 1):
		return placesInvalid("신뢰도")
	case in.PhotoCount != nil && *in.PhotoCount < 0:
		return placesInvalid("사진 수")
	}
	if err := visitsCheckTimes(in.ArrivedAt, in.LeftAt); err != nil {
		return err
	}
	if _, err := visitsDate(in.ArrivedAt, in.Timezone); err != nil {
		return err
	}
	if in.PlaceName, err = placesOptionalText(in.PlaceName, "장소 이름", placesNameLimit); err != nil {
		return err
	}
	if in.Note, err = placesOptionalText(in.Note, "메모", placesMemoLimit); err != nil {
		return err
	}
	if in.DedupKey, err = placesOptionalText(in.DedupKey, "중복 방지 키", visitsKeyLimit); err != nil {
		return err
	}
	if in.GooglePlaceID, err = placesOptionalText(in.GooglePlaceID, "Google 장소 번호", placesIDLimit); err != nil {
		return err
	}
	if in.PlaceID == nil && in.PlaceName == nil && in.GooglePlaceID == nil && in.Geom == nil {
		return placesInvalid("장소")
	}
	in.Visitors, err = visitsPeople(in.Visitors)
	return err
}

func visitsCheckTimes(arrived time.Time, left *time.Time) error {
	if arrived.IsZero() || left != nil && left.Before(arrived) {
		return placesInvalid("방문 시각")
	}
	return nil
}

// visitsDate는 방문한 곳의 현지 날짜이다.
func visitsDate(at time.Time, timezone string) (domain.Date, error) {
	location, err := time.LoadLocation(timezone)
	if err != nil || timezone == "" || timezone == "Local" {
		return "", placesInvalid("시간대")
	}
	return domain.Date(at.In(location).Format(time.DateOnly)), nil
}

func visitsPeople(subs []string) ([]string, error) {
	result := slices.Clone(subs)
	slices.Sort(result)
	result = slices.Compact(result)
	if slices.Contains(result, "") || len(result) > visitsPeopleLimit {
		return nil, placesInvalid("함께 간 사람")
	}
	return result, nil
}

func (s *Service) PatchVisit(ctx context.Context, userSub string, id domain.ID, in VisitPatch) (Visit, error) {
	var saved Visit
	err := s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		visit, err := s.Visits.LockVisit(ctx, userSub, id)
		if err != nil {
			return err
		}
		if err := kit.CheckVersion(visit.Version, in.Version); err != nil {
			return err
		}
		if in.PlaceID.Set {
			if err := s.visitsSetPlace(ctx, userSub, &visit, in.PlaceID.Value); err != nil {
				return err
			}
		}
		if err := visitsApply(&visit, in); err != nil {
			return err
		}
		saved, err = s.Visits.SaveVisit(ctx, userSub, visit, in.Version)
		return err
	})
	return saved, err
}

// visitsSetPlace는 방문의 좌표가 없을 때만 장소의 시·군·구를 쓴다. 방문의 좌표는 휴대폰에서 온 값이라 더 정확하다.
func (s *Service) visitsSetPlace(ctx context.Context, userSub string, visit *Visit, id *domain.ID) error {
	if id == nil {
		visit.PlaceID = nil
		return nil
	}
	saved, err := s.Places.Place(ctx, userSub, *id)
	if errors.Is(err, domain.ErrNotFound) {
		return placesInvalid("장소")
	} else if err != nil {
		return err
	}
	visit.PlaceID, visit.PlaceName = &saved.ID, saved.Name.Original
	if visit.Geom == nil || visit.AreaCode == nil {
		visit.AreaCode = saved.AreaCode
	}
	return nil
}

func visitsApply(visit *Visit, in VisitPatch) error {
	if in.State != nil {
		if !slices.Contains(visitsStates, *in.State) {
			return placesInvalid("방문 상태")
		}
		visit.State = *in.State
	}
	if visit.State == VisitConfirmed {
		visit.Candidates = nil // 확인하기 전에만 쓰는 값이다
	}
	if in.ArrivedAt != nil {
		visit.ArrivedAt = *in.ArrivedAt
	}
	placesPatch(&visit.LeftAt, in.LeftAt)
	if err := visitsCheckTimes(visit.ArrivedAt, visit.LeftAt); err != nil {
		return err
	}
	on, err := visitsDate(visit.ArrivedAt, visit.Timezone)
	if err != nil {
		return err
	}
	if in.TripID.Set && !visitsSameID(visit.TripID, in.TripID.Value) {
		visit.TripID, visit.DayID, visit.CardID = in.TripID.Value, nil, nil
	}
	if on != visit.VisitedOn {
		visit.VisitedOn, visit.DayID = on, nil // 저장소가 여행과 날짜로 다시 정한다
	}
	if in.Visitors != nil {
		if visit.Visitors, err = visitsPeople(*in.Visitors); err != nil {
			return err
		}
		if len(visit.Visitors) == 0 {
			return placesInvalid("함께 간 사람")
		}
	}
	return placesPatchText(&visit.Note, in.Note, "메모", placesMemoLimit)
}

func visitsSameID(a, b *domain.ID) bool {
	return a == b || a != nil && b != nil && *a == *b
}

func (s *Service) DeleteVisit(ctx context.Context, userSub string, id domain.ID) error {
	return s.Tx.WithinTx(ctx, func(ctx context.Context) error { return s.Visits.DeleteVisit(ctx, userSub, id) })
}

func (s *Service) RateVisit(ctx context.Context, userSub string, id domain.ID, rating Rating) (Visit, error) {
	if rating.Stars != nil && (*rating.Stars < 1 || *rating.Stars > 5) {
		return Visit{}, placesInvalid("별점")
	}
	if rating.Again != nil && (*rating.Again < -1 || *rating.Again > 1) {
		return Visit{}, placesInvalid("재방문 의사")
	}
	var err error
	if rating.Comment, err = placesOptionalText(rating.Comment, "한마디", visitsCommentLimit); err != nil {
		return Visit{}, err
	}
	rating.UserSub = userSub
	var saved Visit
	err = s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		// SaveRating은 평가와 방문의 version을 한 트랜잭션에서 바꾼다.
		if _, err := s.Visits.LockVisit(ctx, userSub, id); err != nil {
			return err
		}
		var err error
		saved, err = s.Visits.SaveRating(ctx, userSub, id, rating)
		return err
	})
	return saved, err
}

func (s *Service) AddDish(ctx context.Context, userSub string, visitID domain.ID, in DishInput) (Dish, error) {
	dish := Dish{ID: in.ID, VisitID: visitID, Price: in.Price, MediaID: in.MediaID, ReceiptItemID: in.ReceiptItemID}
	var err error
	if !in.ID.Valid() {
		return Dish{}, placesInvalid("메뉴 번호")
	}
	if dish.Name, err = placesText(in.Name, "메뉴 이름", placesNameLimit); err != nil {
		return Dish{}, err
	}
	if dish.NameKo, err = placesOptionalText(in.NameKo, "메뉴 이름", placesNameLimit); err != nil {
		return Dish{}, err
	}
	if in.Price != nil && in.Price.Minor < 0 {
		return Dish{}, placesInvalid("가격")
	}
	var saved Dish
	err = s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if _, err := s.Visits.LockVisit(ctx, userSub, visitID); err != nil {
			return err
		}
		var err error
		saved, err = s.Visits.SaveDish(ctx, userSub, dish, 0)
		return err
	})
	return saved, err
}

func (s *Service) PatchDish(ctx context.Context, userSub string, id domain.ID, in DishPatch) (Dish, error) {
	var saved Dish
	err := s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		dish, err := s.Visits.LockDish(ctx, userSub, id)
		if err != nil {
			return err
		}
		if err := kit.CheckVersion(dish.Version, in.Version); err != nil {
			return err
		}
		if in.Name != nil {
			if dish.Name, err = placesText(*in.Name, "메뉴 이름", placesNameLimit); err != nil {
				return err
			}
		}
		if err := placesPatchText(&dish.NameKo, in.NameKo, "메뉴 이름", placesNameLimit); err != nil {
			return err
		}
		if err := placesPatchText(&dish.Comment, in.Comment, "한마디", visitsCommentLimit); err != nil {
			return err
		}
		placesPatch(&dish.MediaID, in.MediaID)
		if in.Verdict.Set {
			if err := visitsVerdict(&dish, userSub, in.Verdict.Value); err != nil {
				return err
			}
		}
		saved, err = s.Visits.SaveDish(ctx, userSub, dish, in.Version)
		return err
	})
	return saved, err
}

// visitsVerdict는 요청한 사람만 두 목록에 넣거나 뺀다. 상대의 평가는 그대로 둔다.
func visitsVerdict(dish *Dish, userSub string, verdict *int) error {
	value := 0
	if verdict != nil {
		value = *verdict
	}
	if value < -1 || value > 1 {
		return placesInvalid("메뉴 평가")
	}
	dish.LikedBy = placesMember(dish.LikedBy, userSub, value == 1)
	dish.DislikedBy = placesMember(dish.DislikedBy, userSub, value == -1)
	return nil
}

func (s *Service) DeleteDish(ctx context.Context, userSub string, id domain.ID) error {
	return s.Tx.WithinTx(ctx, func(ctx context.Context) error { return s.Visits.DeleteDish(ctx, userSub, id) })
}
