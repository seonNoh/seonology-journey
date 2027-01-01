package ledger

import (
	"context"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

var _ app.MerchantRepo = Repository{}

// Merchants의 가게에는 visible_to가 없다. 비공개 거래의 새 가게는 저장하지 않으므로 여기에 나오지 않는다.
func (r Repository) Merchants(ctx context.Context, _ string, query app.MerchantQuery) (ports.Page[app.Merchant], error) {
	limit, cursor, err := kit.CursorParams[kit.TextCursor](query.PageRequest)
	if err != nil {
		return ports.Page[app.Merchant]{}, err
	}
	c := conditions{args: []any{limit + 1}, parts: []string{"true"}}
	if query.Q != "" {
		if norm := money.NormalizeMerchant(query.Q); norm != "" {
			c.add(`(r.name_norm LIKE ? OR EXISTS (SELECT 1 FROM merchant_aliases a WHERE a.merchant_id=r.id AND a.alias_norm LIKE ?)
				OR replace(coalesce(r.name_ko,''),' ','') ILIKE ?)`, likePattern(norm))
		} else {
			c.add("r.name ILIKE ?", likePattern(query.Q))
		}
	}
	if cursor != nil {
		c.after("r.name,r.id", cursor.Text, cursor.ID)
	}
	rows, err := r.DB(ctx).Query(ctx, "SELECT "+merchantColumns+" FROM merchants r"+c.where()+" ORDER BY r.name,r.id LIMIT $1", c.args...)
	items, err := collect(rows, err, ScanMerchant)
	if err != nil {
		return ports.Page[app.Merchant]{}, err
	}
	return kit.MakeCursorPage(items, limit, func(v app.Merchant) kit.TextCursor { return kit.TextCursor{Text: v.Name, ID: v.ID} })
}

func (r Repository) Merchant(ctx context.Context, _ string, id domain.ID) (app.Merchant, error) {
	return ScanMerchant(r.DB(ctx).QueryRow(ctx, "SELECT "+merchantColumns+" FROM merchants r WHERE r.id=$1", id))
}

// FindMerchants는 같은 등록번호를 여러 지점이 함께 쓰므로 순위가 같으면 이름이 비슷한 가게를 앞에 둔다.
func (r Repository) FindMerchants(ctx context.Context, _ string, lookup app.MerchantLookup) ([]app.Merchant, error) {
	rows, err := r.DB(ctx).Query(ctx, `WITH found AS (
			SELECT id,1 AS rank FROM merchants WHERE $1::text<>'' AND reg_no=$1
			UNION ALL SELECT id,2 FROM merchants WHERE $2::text<>'' AND phone_norm=$2
			UNION ALL SELECT merchant_id,3 FROM merchant_aliases WHERE $3::text<>'' AND alias_norm=$3
			UNION ALL SELECT id,4 FROM merchants WHERE $3::text<>'' AND name_norm=$3
			UNION ALL (SELECT id,5 FROM merchants WHERE $3::text<>'' AND name_norm % $3 ORDER BY similarity(name_norm,$3) DESC,id LIMIT 10)
		), ranked AS (SELECT id,min(rank) AS rank FROM found GROUP BY id)
		SELECT `+merchantColumns+` FROM merchants r INNER JOIN ranked ON ranked.id=r.id
		ORDER BY ranked.rank,similarity(r.name_norm,$3) DESC,r.id LIMIT 20`, lookup.RegNo, lookup.PhoneNorm, lookup.NameNorm)
	return collect(rows, err, ScanMerchant)
}

// SaveMerchant는 별칭을 저장하지 않는다. 별칭은 AddAlias로 넣는다.
func (r Repository) SaveMerchant(ctx context.Context, _ string, v app.Merchant, expected int) (app.Merchant, error) {
	db := r.DB(ctx)
	if v.CountryCode == "" {
		v.CountryCode = "JP"
	}
	args := []any{v.ID, v.Name, v.NameNorm, v.NameKo, v.RegNo, v.PhoneNorm, v.CountryCode, v.PlaceID, v.DefaultCategoryID, v.DefaultScope}
	if expected == 0 {
		return ScanMerchant(db.QueryRow(ctx, `INSERT INTO merchants AS r (id,name,name_norm,name_ko,reg_no,phone_norm,country_code,place_id,
			default_category_id,default_scope) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING `+merchantColumns, args...))
	}
	return kit.UpdateVersion(ctx, db, ScanMerchant, `UPDATE merchants r SET name=$2,name_norm=$3,name_ko=$4,reg_no=$5,phone_norm=$6,country_code=$7,
		place_id=$8,default_category_id=$9,default_scope=$10,version=version+1,updated_at=now() WHERE r.id=$1 AND r.version=$11 RETURNING `+merchantColumns,
		"SELECT version FROM merchants WHERE id=$1", append(args, expected)...)
}

// AddAlias는 다른 가게의 별칭을 사람이 다시 연결한 경우에만 가게를 바꾸고, 두 가게의 version을 모두 올린다.
func (r Repository) AddAlias(ctx context.Context, _ string, merchantID domain.ID, aliasNorm string, source app.AliasSource) error {
	if aliasNorm == "" {
		return nil
	}
	_, err := r.DB(ctx).Exec(ctx, `WITH before AS (SELECT merchant_id FROM merchant_aliases WHERE alias_norm=$2),
		saved AS (INSERT INTO merchant_aliases AS a (alias_norm,merchant_id,source) VALUES ($2,$1,$3)
			ON CONFLICT (alias_norm) DO UPDATE SET hits=a.hits+1,
				merchant_id=CASE WHEN excluded.source='user' THEN excluded.merchant_id ELSE a.merchant_id END,
				source=CASE WHEN excluded.source='user' THEN excluded.source ELSE a.source END
			RETURNING merchant_id)
		UPDATE merchants m SET version=version+1,updated_at=now()
		WHERE m.id IN (SELECT merchant_id FROM before UNION SELECT merchant_id FROM saved)
			AND (SELECT merchant_id FROM before) IS DISTINCT FROM (SELECT merchant_id FROM saved)`, merchantID, aliasNorm, source)
	return kit.DatabaseError(err)
}

// MergeMerchant는 상대의 비공개 거래도 옮긴다. 옮기지 않으면 없어진 가게를 가리키는 거래가 남는다.
func (r Repository) MergeMerchant(ctx context.Context, userSub string, from, into domain.ID, expected int) (app.Merchant, error) {
	db := r.DB(ctx)
	rows, err := db.Query(ctx, "SELECT id,version FROM merchants WHERE id=ANY($1::uuid[]) ORDER BY id FOR UPDATE", []domain.ID{from, into})
	if err != nil {
		return app.Merchant{}, kit.DatabaseError(err)
	}
	versions := make(map[domain.ID]int, 2)
	var id domain.ID
	var version int
	if _, err := pgx.ForEachRow(rows, []any{&id, &version}, func() error {
		versions[id] = version
		return nil
	}); err != nil {
		return app.Merchant{}, kit.DatabaseError(err)
	}
	current, ok := versions[from]
	if !ok {
		return app.Merchant{}, domain.ErrNotFound
	}
	if _, ok := versions[into]; !ok || from == into {
		return app.Merchant{}, domain.ErrValidation
	}
	if current != expected {
		return app.Merchant{}, domain.VersionConflictError{CurrentVersion: current}
	}
	batch := new(pgx.Batch)
	for _, sql := range []string{
		"UPDATE ledger_transactions SET merchant_id=$2,version=version+1,updated_at=now() WHERE merchant_id=$1",
		"UPDATE receipts SET merchant_id=$2,version=version+1,updated_at=now() WHERE merchant_id=$1",
		"UPDATE recurring_rules SET merchant_id=$2,version=version+1,updated_at=now() WHERE merchant_id=$1",
		"UPDATE merchant_aliases SET merchant_id=$2 WHERE merchant_id=$1",
		`INSERT INTO merchant_aliases (alias_norm,merchant_id,source) SELECT name_norm,$2::uuid,'user' FROM merchants WHERE id=$1 AND name_norm<>''
			ON CONFLICT (alias_norm) DO UPDATE SET merchant_id=excluded.merchant_id`,
		`UPDATE merchants m SET reg_no=coalesce(m.reg_no,o.reg_no),phone_norm=coalesce(m.phone_norm,o.phone_norm),name_ko=coalesce(m.name_ko,o.name_ko),
			place_id=coalesce(m.place_id,o.place_id),default_category_id=coalesce(m.default_category_id,o.default_category_id),
			default_scope=coalesce(m.default_scope,o.default_scope),version=m.version+1,updated_at=now()
			FROM merchants o WHERE m.id=$2 AND o.id=$1`,
	} {
		batch.Queue(sql, from, into)
	}
	batch.Queue("DELETE FROM merchants WHERE id=$1", from)
	if err := runBatch(ctx, db, batch, nil); err != nil {
		return app.Merchant{}, err
	}
	return r.Merchant(ctx, userSub, into)
}
