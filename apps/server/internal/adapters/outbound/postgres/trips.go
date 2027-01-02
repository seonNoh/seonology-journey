package postgres

import (
	"context"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type Trips struct{ *Store }

var _ ports.TripRepository = Trips{}

const tripsColumns = `id, title, summary, countries, regions, start_date::text, end_date::text, timezone, status, cover_media_id, budget_krw, budget_jpy, live_share_on, tags, created_by, updated_by, version, created_at, updated_at, deleted_at`

func scanTrip(row scanner) (domain.Trip, error) {
	var value domain.Trip

	if err := row.Scan(&value.ID, &value.Title, &value.Summary, &value.Countries, &value.Regions, &value.StartDate, &value.EndDate, &value.Timezone, &value.Status, &value.CoverMediaID, &value.BudgetKRW, &value.BudgetJPY, &value.LiveShareOn, &value.Tags, &value.CreatedBy, &value.UpdatedBy, &value.Version, &value.CreatedAt, &value.UpdatedAt, &value.DeletedAt); err != nil {
		return value, databaseError(err)
	}

	return value, nil
}

// liveTrip은 여행이 휴지통에 없는 행만 남기는 조건이다. 여행을 거치지 않는 조회와 수정에 넣는다.
func liveTrip(table string) string {
	return "EXISTS (SELECT 1 FROM trips WHERE trips.id=" + table + ".trip_id AND trips.deleted_at IS NULL)"
}

func (r Trips) Get(ctx context.Context, id domain.ID) (domain.Trip, error) {
	return scanTrip(r.db(ctx).QueryRow(ctx, `SELECT `+tripsColumns+` FROM trips WHERE id=$1 AND deleted_at IS NULL`, id))
}

func (r Trips) GetIncludingDeleted(ctx context.Context, id domain.ID) (domain.Trip, error) {
	return scanTrip(r.db(ctx).QueryRow(ctx, `SELECT `+tripsColumns+` FROM trips WHERE id=$1`, id))
}

func (r Trips) Create(ctx context.Context, value domain.Trip) error {

	return execute(ctx, r.db(ctx), `INSERT INTO trips (id, title, summary, countries, regions, start_date, end_date, timezone, status, cover_media_id, budget_krw, budget_jpy, live_share_on, tags, created_by, updated_by, version, created_at, updated_at)
 VALUES ($1, $2, $3, $4, $5, $6::text::date, $7::text::date, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19)`, value.ID, value.Title, value.Summary, finiteArray(value.Countries), finiteArray(value.Regions), string(value.StartDate), string(value.EndDate), value.Timezone, value.Status, value.CoverMediaID, value.BudgetKRW, value.BudgetJPY, value.LiveShareOn, finiteArray(value.Tags), value.CreatedBy, value.UpdatedBy, initialVersion(value.Version), value.CreatedAt, value.UpdatedAt)
}

func (r Trips) Update(ctx context.Context, value domain.Trip, expectedVersion int) (domain.Trip, error) {

	return updateVersion(ctx, r.db(ctx), scanTrip, `UPDATE trips SET
 title=$2, summary=$3, countries=$4, regions=$5, start_date=$6::text::date, end_date=$7::text::date, timezone=$8, status=$9, cover_media_id=$10, budget_krw=$11, budget_jpy=$12, live_share_on=$13, tags=$14, updated_by=$15, updated_at=$16, version=version+1
 WHERE id=$1 AND version=$17 AND deleted_at IS NULL RETURNING `+tripsColumns,
		`SELECT version FROM trips WHERE id=$1 AND deleted_at IS NULL`, value.ID, value.Title, value.Summary, finiteArray(value.Countries), finiteArray(value.Regions), string(value.StartDate), string(value.EndDate), value.Timezone, value.Status, value.CoverMediaID, value.BudgetKRW, value.BudgetJPY, value.LiveShareOn, finiteArray(value.Tags), value.UpdatedBy, value.UpdatedAt, expectedVersion)
}
func (r Trips) Delete(ctx context.Context, id domain.ID) error {
	return r.WithinTx(ctx, func(ctx context.Context) error {
		if err := deleteRow(ctx, r.db(ctx), "UPDATE trips SET deleted_at=now(), updated_at=now(), version=version+1 WHERE id=$1 AND deleted_at IS NULL", id); err != nil {
			return err
		}
		return r.bumpChildren(ctx, id)
	})
}

// bumpChildren은 여행을 휴지통에 옮기거나 되살릴 때 하위 자료의 버전을 올린다. 변경 순번은 바뀐 행에만 생기므로,
// 올리지 않으면 다른 기기에 하위 자료의 삭제와 복구가 전달되지 않는다. 카드는 Cards.BumpVersions가 올린다.
func (r Trips) bumpChildren(ctx context.Context, id domain.ID) error {
	for _, sql := range []string{
		"UPDATE trip_days SET updated_at=now(), version=version+1 WHERE trip_id=$1",
		"UPDATE checklists SET updated_at=now(), version=version+1 WHERE trip_id=$1 AND deleted_at IS NULL",
		"UPDATE media_items SET updated_at=now(), version=version+1 WHERE trip_id=$1 AND deleted_at IS NULL",
		"UPDATE budgets SET updated_at=now(), version=version+1 WHERE trip_id=$1",
		// 다른 앨범에 넣은 이 여행의 사진도 앨범의 사진 목록에서 빠지거나 돌아온다.
		`UPDATE albums SET updated_at=now(), version=version+1 WHERE trip_id=$1 OR id IN (
			SELECT i.album_id FROM album_items i JOIN media_items m ON m.id=i.media_id WHERE m.trip_id=$1 AND m.deleted_at IS NULL)`,
		"UPDATE trip_tracks SET version=version+1 WHERE trip_id=$1",
	} {
		if err := execute(ctx, r.db(ctx), sql, id); err != nil {
			return err
		}
	}
	return nil
}

func (r Trips) Restore(ctx context.Context, id domain.ID, userSub string, deletedAfter time.Time) (domain.Trip, error) {
	var trip domain.Trip
	err := r.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		trip, err = scanTrip(r.db(ctx).QueryRow(ctx, `UPDATE trips SET deleted_at=NULL, updated_at=now(), updated_by=$2, version=version+1
			WHERE id=$1 AND deleted_at>$3 RETURNING `+tripsColumns, id, userSub, deletedAfter))
		if err != nil {
			return err
		}
		return r.bumpChildren(ctx, id)
	})
	return trip, err
}

func (r Trips) ClearCover(ctx context.Context, mediaID domain.ID) error {
	return execute(ctx, r.db(ctx), "UPDATE trips SET cover_media_id=NULL, updated_at=now(), version=version+1 WHERE cover_media_id=$1", mediaID)
}

func (r Trips) List(ctx context.Context, query ports.TripListQuery) (ports.Page[domain.Trip], error) {
	limit, cursor, err := pageParams(query.PageRequest)
	if err != nil {
		return ports.Page[domain.Trip]{}, err
	}
	items, err := collect(ctx, r.db(ctx), scanTrip, `SELECT `+tripsColumns+` FROM trips
		WHERE deleted_at IS NULL AND ($1::text IS NULL OR status=$1)
			AND ($2::int IS NULL OR extract(year from start_date)=$2)
			AND ($3::text IS NULL OR $3=ANY(tags))
			AND ($4::uuid IS NULL OR id<$4)
		ORDER BY id DESC LIMIT $5`, query.Status, query.Year, query.Tag, cursor, limit+1)
	return makePage(items, limit, func(value domain.Trip) domain.ID { return value.ID }), err
}
