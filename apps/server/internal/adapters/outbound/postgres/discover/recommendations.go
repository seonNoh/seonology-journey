package discover

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/discover"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/place"
)

// 주말 추천의 rank는 nights*10000 + 지역 순번*10 + 코스 순번이다.
const (
	nightsRank    = 10_000
	areaRank      = 10
	excludedFirst = 51
	maxCourse     = 9
)

type savedReason struct {
	Code   place.ReasonCode  `json:"code"`
	Params map[string]string `json:"params"`
}

func encodeReasons(reasons []place.Reason) (string, error) {
	list := make([]savedReason, len(reasons))
	for i, reason := range reasons {
		list[i] = savedReason(reason)
	}
	raw, err := json.Marshal(list)
	return string(raw), err
}

func decodeReasons(raw []byte) ([]place.Reason, error) {
	var list []savedReason
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, err
	}
	reasons := make([]place.Reason, len(list))
	for i, reason := range list {
		reasons[i] = place.Reason(reason)
	}
	return reasons, nil
}

// savedRow는 recommendations의 한 행이다.
type savedRow struct {
	id      domain.ID
	rank    int
	placeID *domain.ID
	area    *string
	score   float64
	reasons []place.Reason
}

var errNoTransaction = errors.New("recommendations require a transaction")

// replace는 kind, 날짜, 사람이 같은 행을 지우고 다시 넣는다. 같은 사람의 요청이 겹쳐도 순번이 부딪히지 않게 먼저 잠근다.
func (r Store) replace(ctx context.Context, kind string, on domain.Date, userSub *string, ranks [2]int, rows []savedRow, at *time.Time) error {
	db := r.DB(ctx)
	if _, ok := db.(pgx.Tx); !ok {
		return errNoTransaction
	}
	batch := &pgx.Batch{}
	batch.Queue("SELECT pg_advisory_xact_lock(hashtextextended('recommendations:' || $1 || ':' || $2 || ':' || coalesce($3::text, ''), 0))", kind, string(on), userSub)
	batch.Queue(`DELETE FROM recommendations WHERE kind = $1 AND for_on = $2::text::date AND user_sub IS NOT DISTINCT FROM $3::text
		AND rank BETWEEN $4 AND $5`, kind, string(on), userSub, ranks[0], ranks[1])
	for _, row := range rows {
		reasons, err := encodeReasons(row.reasons)
		if err != nil {
			return err
		}
		batch.Queue(`INSERT INTO recommendations (id, kind, for_on, user_sub, rank, place_id, area_code, score, reasons, computed_at)
			VALUES ($1, $2, $3::text::date, $4, $5, $6, $7, $8, $9::text::jsonb, coalesce($10::timestamptz, now()))`,
			row.id, kind, string(on), userSub, row.rank, row.placeID, row.area, row.score, reasons, at)
	}
	return kit.DatabaseError(db.SendBatch(ctx, batch).Close())
}

func (r Store) ReplaceNearby(ctx context.Context, userSub string, on domain.Date, items []app.SavedRecommendation) error {
	rows := make([]savedRow, len(items))
	for i, item := range items {
		rows[i] = savedRow{id: item.ID, rank: i + 1, placeID: &item.PlaceID, score: item.Score, reasons: item.Reasons}
	}
	return r.replace(ctx, "nearby", on, &userSub, [2]int{0, 32767}, rows, nil)
}

func (r Store) SaveWeekend(ctx context.Context, plan app.SavedWeekend) error {
	rows, err := weekendRows(plan)
	if err != nil {
		return err
	}
	first := plan.Nights * nightsRank
	return r.replace(ctx, "weekend", plan.Saturday, nil, [2]int{first, first + nightsRank - 1}, rows, &plan.ComputedAt)
}

func weekendRows(plan app.SavedWeekend) ([]savedRow, error) {
	if plan.Nights < 0 || plan.Nights > 1 || len(plan.Areas) >= excludedFirst || len(plan.Excluded) >= nightsRank/areaRank-excludedFirst {
		return nil, domain.ErrValidation
	}
	var rows []savedRow
	add := func(area app.SavedArea, position int) error {
		if len(area.PlaceIDs) > maxCourse {
			return domain.ErrValidation
		}
		rank := plan.Nights*nightsRank + position*areaRank
		rows = append(rows, savedRow{id: area.ID, rank: rank, area: &area.AreaCode, score: area.Score, reasons: area.Reasons})
		for i, id := range area.PlaceIDs {
			row, err := newRowID()
			if err != nil {
				return err
			}
			rows = append(rows, savedRow{id: row, rank: rank + i + 1, placeID: &id, area: &area.AreaCode, score: area.Score})
		}
		return nil
	}
	for i, area := range plan.Areas {
		if err := add(area, i+1); err != nil {
			return nil, err
		}
	}
	for i, area := range plan.Excluded {
		if err := add(area, excludedFirst+i); err != nil {
			return nil, err
		}
	}
	return rows, nil
}

func newRowID() (domain.ID, error) {
	id, err := uuid.NewV7()
	return domain.ID(id), err
}

func (r Store) Weekend(ctx context.Context, saturday domain.Date, nights int) (app.SavedWeekend, error) {
	plan := app.SavedWeekend{Saturday: saturday, Nights: nights}
	first := nights * nightsRank
	rows, err := collect(ctx, r, func(row pgx.CollectableRow) (savedRow, error) {
		var value savedRow
		var raw []byte
		if err := row.Scan(&value.id, &value.rank, &value.placeID, &value.area, &value.score, &raw, &plan.ComputedAt); err != nil {
			return value, err
		}
		var err error
		value.reasons, err = decodeReasons(raw)
		return value, err
	}, `SELECT id, rank::integer, place_id, area_code, score::float8, reasons, computed_at FROM recommendations
		WHERE kind = 'weekend' AND for_on = $1::text::date AND user_sub IS NULL AND rank BETWEEN $2 AND $3 ORDER BY rank`,
		string(saturday), first, first+nightsRank-1)
	if err != nil {
		return plan, err
	}
	if len(rows) == 0 {
		return plan, domain.ErrNotFound
	}
	readWeekend(&plan, rows)
	return plan, nil
}

// readWeekend는 rank 순서의 행을 지역과 코스로 묶는다. 장소가 지워져 코스의 중간이 빠져도 나머지를 쓴다.
func readWeekend(plan *app.SavedWeekend, rows []savedRow) {
	target := &plan.Areas
	for _, row := range rows {
		position := row.rank % nightsRank / areaRank
		if row.rank%areaRank == 0 && row.area != nil {
			if target = &plan.Areas; position >= excludedFirst {
				target = &plan.Excluded
			}
			*target = append(*target, app.SavedArea{ID: row.id, AreaCode: *row.area, Score: row.score, Reasons: row.reasons})
			continue
		}
		if last := len(*target) - 1; last >= 0 && row.placeID != nil {
			(*target)[last].PlaceIDs = append((*target)[last].PlaceIDs, *row.placeID)
		}
	}
}
