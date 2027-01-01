package places

import (
	"context"
	"math"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/place"
)

const (
	visitWalkMeters   = 1500 // 이보다 멀면 차로 계산한다. 「지금 갈 만한 곳」의 걷기 범위와 같다
	visitCityMeters   = 5_000
	visitSuburbMeters = 30_000
)

// visitLegs는 여행의 카드 사이 이동을 직선거리로 어림해 저장한다. 지도 서비스에서 받은 시간과 거리는 저장하지 않는다.
func (r *Recorder) visitLegs(ctx context.Context, payload LegsPayload) error {
	return r.Tx.WithinTx(ctx, func(ctx context.Context) error {
		stops, err := r.Legs.TripStops(ctx, payload.TripID)
		if err != nil {
			return err
		}
		return r.Legs.ReplaceLegs(ctx, payload.TripID, visitEstimateLegs(stops))
	})
}

// visitEstimateLegs는 같은 날 이어지는 카드의 이동이다. 날짜를 정하지 않은 카드와 날짜가 바뀌는 사이는 뺀다.
func visitEstimateLegs(stops []CardStop) []Leg {
	legs := []Leg{}
	for i := 1; i < len(stops); i++ {
		from, to := stops[i-1], stops[i]
		if !visitSame(from.DayID, to.DayID) || from.CardID == to.CardID {
			continue
		}
		meters := visitPoint(from.At).MetersTo(visitPoint(to.At))
		mode, minutes := "walk", place.Walk.Minutes(meters)
		if meters > visitWalkMeters {
			mode, minutes = "car", visitDriveMinutes(meters)
		}
		legs = append(legs, Leg{FromCardID: from.CardID, ToCardID: to.CardID, Mode: mode,
			Minutes: max(1, int(math.Ceil(minutes))), DistanceM: int(math.Round(meters))})
	}
	return legs
}

// visitDriveMinutes는 처음 5km를 시내, 30km까지를 교외, 나머지를 고속도로의 속도로 더한 시간이다.
// 구간마다 더하므로 거리가 늘면 시간도 항상 늘어난다.
func visitDriveMinutes(meters float64) float64 {
	minutes := place.City.Minutes(min(meters, visitCityMeters)) +
		place.Suburb.Minutes(max(0, min(meters, visitSuburbMeters)-visitCityMeters))
	if meters > visitSuburbMeters {
		minutes += place.DriveFallback(meters) - place.DriveFallback(visitSuburbMeters)
	}
	return minutes
}
