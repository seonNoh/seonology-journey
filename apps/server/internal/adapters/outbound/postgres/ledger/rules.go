package ledger

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

var _ app.RuleRepo = Repository{}

// maxRuleTargets는 규칙 하나를 적용할 지난 거래의 한도이다. 최근 거래부터 적용한다.
const maxRuleTargets = 500

func (r Repository) Rules(ctx context.Context, _ string, page ports.PageRequest) (ports.Page[app.CategoryRule], error) {
	limit, cursor, err := kit.CursorParams[kit.OrderCursor](page)
	if err != nil {
		return ports.Page[app.CategoryRule]{}, err
	}
	var order *int64
	var id *domain.ID
	if cursor != nil {
		order, id = &cursor.Order, &cursor.ID
	}
	rows, err := r.DB(ctx).Query(ctx, "SELECT "+ruleColumns+` FROM category_rules r
		WHERE $2::bigint IS NULL OR (r.priority,r.id)>($2,$3::uuid) ORDER BY r.priority,r.id LIMIT $1`, limit+1, order, id)
	items, err := collect(rows, err, ScanRule)
	if err != nil {
		return ports.Page[app.CategoryRule]{}, err
	}
	return kit.MakeCursorPage(items, limit, func(v app.CategoryRule) kit.OrderCursor { return kit.OrderCursor{Order: int64(v.Priority), ID: v.ID} })
}

func (r Repository) Rule(ctx context.Context, _ string, id domain.ID) (app.CategoryRule, error) {
	return ScanRule(r.DB(ctx).QueryRow(ctx, "SELECT "+ruleColumns+" FROM category_rules r WHERE r.id=$1", id))
}

// ruleMatches는 v.value가 규칙에 맞는지 확인하는 조건이다. LIKE를 쓰지 않아 특수 문자를 막을 필요가 없다.
const ruleMatches = `v.value<>'' AND CASE r.operator WHEN 'equals' THEN v.value=r.value_norm
	WHEN 'prefix' THEN starts_with(v.value,r.value_norm) ELSE strpos(v.value,r.value_norm)>0 END`

func (r Repository) MatchRules(ctx context.Context, _ string, in app.ClassifyInput) ([]app.CategoryRule, error) {
	rows, err := r.DB(ctx).Query(ctx, "SELECT "+ruleColumns+` FROM category_rules r
		CROSS JOIN LATERAL (SELECT CASE r.field WHEN 'merchant' THEN $1::text WHEN 'item' THEN $2::text ELSE $3::text END AS value) v
		WHERE r.enabled AND `+ruleMatches+`
		ORDER BY r.source='learned',r.priority,CASE r.operator WHEN 'equals' THEN 0 WHEN 'prefix' THEN 1 ELSE 2 END,length(r.value_norm) DESC,r.id`,
		in.MerchantName, in.ItemName, in.RegNo)
	return collect(rows, err, ScanRule)
}

// SaveRule은 배운 규칙이 이미 있으면 새 분류로 바꾼다. 사람이 만드는 규칙은 같은 조건의 배운 규칙을 대신한다.
func (r Repository) SaveRule(ctx context.Context, _ string, v app.CategoryRule, expected int) (app.CategoryRule, error) {
	db := r.DB(ctx)
	if expected != 0 {
		return kit.UpdateVersion(ctx, db, ScanRule, `UPDATE category_rules r SET operator=$3,value_norm=$4,category_id=$5,scope=$6,priority=$7,enabled=$8,
			version=version+1,updated_at=now() WHERE r.id=$1 AND r.version=$2 RETURNING `+ruleColumns,
			"SELECT version FROM category_rules WHERE id=$1", v.ID, expected, v.Operator, v.Value, v.CategoryID, v.Scope, v.Priority, v.Enabled)
	}
	insert := `INSERT INTO category_rules AS r (id,field,operator,value_norm,category_id,scope,priority,source,hits,enabled)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`
	args := []any{v.ID, v.Field, v.Operator, v.Value, v.CategoryID, v.Scope, v.Priority, v.Source, v.Hits, v.Enabled}
	if v.Source == app.RuleLearned {
		insert += ` ON CONFLICT (field,operator,value_norm) DO UPDATE SET category_id=excluded.category_id,scope=coalesce(excluded.scope,r.scope),
			hits=r.hits+1,enabled=true,version=r.version+1,updated_at=now()`
	} else if _, err := db.Exec(ctx, "DELETE FROM category_rules WHERE field=$1 AND operator=$2 AND value_norm=$3 AND source='learned'",
		v.Field, v.Operator, v.Value); err != nil {
		return app.CategoryRule{}, kit.DatabaseError(err)
	}
	return ScanRule(db.QueryRow(ctx, insert+" RETURNING "+ruleColumns, args...))
}

func (r Repository) DeleteRule(ctx context.Context, _ string, id domain.ID) error {
	tag, err := r.DB(ctx).Exec(ctx, "DELETE FROM category_rules WHERE id=$1", id)
	if err == nil && tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return kit.DatabaseError(err)
}

// ruleTargetSQL은 분류가 하나이고 규칙의 분류와 다른 거래를 찾는다. 분류의 종류와 거래의 종류도 맞아야 한다.
func ruleTargetSQL(columns, extra string) string {
	return "SELECT " + columns + ` FROM ledger_transactions t LEFT JOIN merchants m ON m.id=t.merchant_id
		INNER JOIN ledger_categories c ON c.id=$2
		WHERE ` + kit.VisibleClause("t", 1) + ` AND t.deleted_at IS NULL AND t.status<>'voided'
			AND (t.type IN ('expense','refund') AND c.flow<>'income' OR t.type='income' AND c.flow='income')
			AND (SELECT count(*)=1 AND bool_and(s.category_id<>$2) FROM ledger_splits s WHERE s.transaction_id=t.id)` + extra + `
		ORDER BY t.booked_on DESC,t.id DESC`
}

// RuleTargets의 가게 이름은 DB에 정규화한 값이 없는 거래가 있어 서버에서 비교한다.
func (r Repository) RuleTargets(ctx context.Context, userSub string, rule app.CategoryRule) ([]app.VersionedID, error) {
	db := r.DB(ctx)
	if rule.Field == app.RuleMerchant {
		rows, err := db.Query(ctx, ruleTargetSQL("t.id,t.version,coalesce(m.name_norm,''),coalesce(t.merchant_text,'')",
			" AND (t.merchant_id IS NOT NULL OR t.merchant_text IS NOT NULL)"), userSub, rule.CategoryID)
		if err != nil {
			return nil, kit.DatabaseError(err)
		}
		var targets []app.VersionedID
		var item app.VersionedID
		var norm, typed string
		_, err = pgx.ForEachRow(rows, []any{&item.ID, &item.Version, &norm, &typed}, func() error {
			if len(targets) < maxRuleTargets && (ruleHits(rule, norm) || ruleHits(rule, money.NormalizeMerchant(typed))) {
				targets = append(targets, item)
			}
			return nil
		})
		return targets, kit.DatabaseError(err)
	}
	// 품목 규칙은 영수증의 모든 품목이 맞을 때만, 등록번호 규칙은 가게나 영수증의 번호가 맞을 때 적용한다.
	condition := ` AND (EXISTS (SELECT 1 FROM (SELECT m.reg_no AS value UNION ALL SELECT p.reg_no FROM receipts p
		WHERE p.transaction_id=t.id AND p.deleted_at IS NULL AND ` + kit.VisibleClause("p", 1) + `) v WHERE ` + ruleValueMatches + `))`
	if rule.Field == app.RuleItem {
		condition = ` AND (SELECT coalesce(bool_and(` + ruleValueMatches + `),false) FROM (SELECT i.name_norm AS value FROM receipts p
			INNER JOIN receipt_items i ON i.receipt_id=p.id
			WHERE p.transaction_id=t.id AND p.deleted_at IS NULL AND ` + kit.VisibleClause("p", 1) + `) v)`
	}
	rows, err := db.Query(ctx, ruleTargetSQL("t.id,t.version", condition)+" LIMIT $5", userSub, rule.CategoryID, rule.Operator, rule.Value, maxRuleTargets)
	if err != nil {
		return nil, kit.DatabaseError(err)
	}
	targets, err := pgx.CollectRows(rows, pgx.RowToStructByPos[app.VersionedID])
	return targets, kit.DatabaseError(err)
}

const ruleValueMatches = `(CASE $3::text WHEN 'equals' THEN v.value=$4::text WHEN 'prefix' THEN starts_with(v.value,$4::text) ELSE strpos(v.value,$4::text)>0 END)`

func ruleHits(rule app.CategoryRule, value string) bool {
	switch {
	case value == "":
		return false
	case rule.Operator == app.RuleEquals:
		return value == rule.Value
	case rule.Operator == app.RulePrefix:
		return strings.HasPrefix(value, rule.Value)
	}
	return strings.Contains(value, rule.Value)
}
