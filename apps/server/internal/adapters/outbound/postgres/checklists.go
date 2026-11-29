package postgres

import (
	"context"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type Checklists struct{ *Store }

var _ ports.ChecklistRepository = Checklists{}

const checklistsColumns = `id, trip_id, group_name, title, is_checked, sort_order, updated_by, updated_at, version`

func scanChecklist(row scanner) (domain.Checklist, error) {
	var value domain.Checklist

	if err := row.Scan(&value.ID, &value.TripID, &value.GroupName, &value.Title, &value.IsChecked, &value.SortOrder, &value.UpdatedBy, &value.UpdatedAt, &value.Version); err != nil {
		return value, databaseError(err)
	}

	return value, nil
}

func (r Checklists) Get(ctx context.Context, id domain.ID) (domain.Checklist, error) {
	return scanChecklist(r.db(ctx).QueryRow(ctx, `SELECT `+checklistsColumns+` FROM checklists WHERE id=$1`, id))
}

func (r Checklists) Create(ctx context.Context, value domain.Checklist) error {

	return execute(ctx, r.db(ctx), `INSERT INTO checklists (id, trip_id, group_name, title, is_checked, sort_order, updated_by, updated_at, version)
 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`, value.ID, value.TripID, value.GroupName, value.Title, value.IsChecked, value.SortOrder, value.UpdatedBy, value.UpdatedAt, initialVersion(value.Version))
}

func (r Checklists) Update(ctx context.Context, value domain.Checklist) error {
	_, err := r.update(ctx, value, value.Version)
	return err
}
func (r Checklists) update(ctx context.Context, value domain.Checklist, expectedVersion int) (domain.Checklist, error) {

	return updateVersion(ctx, r.db(ctx), scanChecklist, `UPDATE checklists SET
 group_name=$2, title=$3, is_checked=$4, sort_order=$5, updated_by=$6, updated_at=$7, version=version+1
 WHERE id=$1 AND version=$8 RETURNING `+checklistsColumns,
		`SELECT version FROM checklists WHERE id=$1`, value.ID, value.GroupName, value.Title, value.IsChecked, value.SortOrder, value.UpdatedBy, value.UpdatedAt, expectedVersion)
}
func (r Checklists) Delete(ctx context.Context, id domain.ID) error {
	return deleteRow(ctx, r.db(ctx), "DELETE FROM checklists WHERE id=$1", id)
}

func (r Checklists) List(ctx context.Context, tripID domain.ID, query ports.ChecklistListQuery) (ports.Page[domain.Checklist], error) {
	limit, cursor, err := pageParams(query.PageRequest)
	if err != nil {
		return ports.Page[domain.Checklist]{}, err
	}
	values, err := collect(ctx, r.db(ctx), scanChecklist, `SELECT `+checklistsColumns+` FROM checklists WHERE trip_id=$1
		AND ($2::text IS NULL OR group_name=$2)
		AND ($3::uuid IS NULL OR (sort_order,id)>(SELECT sort_order,id FROM checklists WHERE id=$3 AND trip_id=$1))
		ORDER BY sort_order,id LIMIT $4`, tripID, query.Group, cursor, limit+1)
	return makePage(values, limit, func(value domain.Checklist) domain.ID { return value.ID }), err
}
