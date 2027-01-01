package ledger

import (
	"context"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

var _ app.CategoryRepo = Repository{}

func (r Repository) Categories(ctx context.Context, _ string, page ports.PageRequest) (ports.Page[app.Category], error) {
	limit, cursor, err := kit.CursorParams[kit.OrderCursor](page)
	if err != nil {
		return ports.Page[app.Category]{}, err
	}
	var order *int64
	var id *domain.ID
	if cursor != nil {
		order, id = &cursor.Order, &cursor.ID
	}
	rows, err := r.DB(ctx).Query(ctx, "SELECT "+categoryColumns+` FROM ledger_categories r
		WHERE $2::bigint IS NULL OR (r.sort_order,r.id)>($2,$3::uuid) ORDER BY r.sort_order,r.id LIMIT $1`, limit+1, order, id)
	items, err := collect(rows, err, ScanCategory)
	if err != nil {
		return ports.Page[app.Category]{}, err
	}
	return kit.MakeCursorPage(items, limit, func(v app.Category) kit.OrderCursor { return kit.OrderCursor{Order: int64(v.SortOrder), ID: v.ID} })
}

func (r Repository) Category(ctx context.Context, _ string, id domain.ID) (app.Category, error) {
	return ScanCategory(r.DB(ctx).QueryRow(ctx, "SELECT "+categoryColumns+" FROM ledger_categories r WHERE r.id=$1", id))
}

func (r Repository) CategoriesByID(ctx context.Context, _ string, ids []domain.ID) (map[domain.ID]app.Category, error) {
	rows, err := r.DB(ctx).Query(ctx, "SELECT "+categoryColumns+" FROM ledger_categories r WHERE r.id=ANY($1::uuid[])", ids)
	values, err := collect(rows, err, ScanCategory)
	return byID(values, func(v app.Category) domain.ID { return v.ID }), err
}

func (r Repository) CategoriesByCode(ctx context.Context, _ string, codes []string) (map[string]app.Category, error) {
	rows, err := r.DB(ctx).Query(ctx, "SELECT "+categoryColumns+" FROM ledger_categories r WHERE r.code=ANY($1::text[])", codes)
	values, err := collect(rows, err, ScanCategory)
	result := make(map[string]app.Category, len(values))
	for _, value := range values {
		result[value.Code] = value
	}
	return result, err
}

func (r Repository) SaveCategory(ctx context.Context, _ string, v app.Category, expected int) (app.Category, error) {
	db := r.DB(ctx)
	if expected == 0 {
		return ScanCategory(db.QueryRow(ctx, `INSERT INTO ledger_categories AS r (id,parent_id,code,name_ko,name_ja,flow,cost_type,icon,sort_order)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,coalesce(nullif($9::integer,0),(SELECT coalesce(max(c.sort_order),0)+10 FROM ledger_categories c)))
			RETURNING `+categoryColumns, v.ID, v.ParentID, v.Code, v.NameKo, v.NameJa, v.Flow, v.CostType, v.Icon, v.SortOrder))
	}
	return kit.UpdateVersion(ctx, db, ScanCategory, `UPDATE ledger_categories r SET name_ko=$3,name_ja=$4,cost_type=$5,icon=$6,sort_order=$7,
		archived_at=$8,version=version+1 WHERE r.id=$1 AND r.version=$2 RETURNING `+categoryColumns,
		"SELECT version FROM ledger_categories WHERE id=$1",
		v.ID, expected, v.NameKo, v.NameJa, v.CostType, v.Icon, v.SortOrder, v.ArchivedAt)
}
