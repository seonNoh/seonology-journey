// Package ledger는 가계부의 PostgreSQL 저장소이다.
//
// visible_to가 있는 표를 읽는 SQL에는 모두 kit.VisibleClause를 넣는다. 계정 잔액만 예외이며 이유는 accountBalance에 있다.
package ledger

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// Repository는 application/ledger의 저장소 인터페이스를 구현한다.
type Repository struct{ kit.Source }

var (
	_ app.SettingsRepo = Repository{}
	_ app.HistoryRepo  = Repository{}
)

func (r Repository) Settings(ctx context.Context, _ string) (app.HouseholdSettings, error) {
	return ScanSettings(r.DB(ctx).QueryRow(ctx, "SELECT "+settingsColumns+" FROM household_settings r WHERE r.id=1"))
}

func (r Repository) SaveSettings(ctx context.Context, userSub string, v app.HouseholdSettings, expected int) (app.HouseholdSettings, error) {
	bps, err := json.Marshal(v.ShareBps)
	if err != nil {
		return app.HouseholdSettings{}, err
	}
	home := v.Home
	if home == nil {
		home = new(domain.Point)
	}
	return kit.UpdateVersion(ctx, r.DB(ctx), ScanSettings, `UPDATE household_settings r SET base_currency=$3,month_start_day=$4,share_mode=$5,
		share_bps=$6,income_gross=$7,home_geom=CASE WHEN $8::boolean THEN ST_SetSRID(ST_MakePoint($9,$10),4326)::geography END,
		updated_by=$11,version=version+1,updated_at=now() WHERE r.id=$1 AND r.version=$2 RETURNING `+settingsColumns,
		"SELECT version FROM household_settings WHERE id=$1",
		1, expected, v.BaseCurrency, v.MonthStartDay, v.ShareMode, bps, v.IncomeGross, v.Home != nil, home.Lng, home.Lat, userSub)
}

func (r Repository) Members(ctx context.Context, _ string) ([]string, error) {
	rows, err := r.DB(ctx).Query(ctx, "SELECT sub FROM users ORDER BY sub")
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func (r Repository) SharedIncome(ctx context.Context, _ string, from, to domain.Date) (map[string]int64, error) {
	rows, err := r.DB(ctx).Query(ctx, `SELECT a.owner_sub,sum(e.base_minor_jpy)::bigint FROM ledger_transactions t
		INNER JOIN ledger_entries e ON e.transaction_id=t.id INNER JOIN ledger_accounts a ON a.id=e.account_id
		WHERE t.type='income' AND t.visible_to IS NULL AND t.deleted_at IS NULL AND t.status='posted' AND a.owner_sub IS NOT NULL
			AND t.booked_on BETWEEN $1::text::date AND $2::text::date
		GROUP BY a.owner_sub`, string(from), string(to))
	if err != nil {
		return nil, err
	}
	income := make(map[string]int64)
	var sub string
	var amount int64
	_, err = pgx.ForEachRow(rows, []any{&sub, &amount}, func() error {
		income[sub] = amount
		return nil
	})
	return income, err
}

// collect는 조회한 행을 모두 읽는다.
func collect[T any](rows pgx.Rows, err error, scan func(pgx.Row) (T, error)) ([]T, error) {
	if err != nil {
		return nil, kit.DatabaseError(err)
	}
	values, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (T, error) { return scan(row) })
	return values, kit.DatabaseError(err)
}

// byID는 값을 식별자로 찾을 수 있게 한다.
func byID[T any](values []T, id func(T) domain.ID) map[domain.ID]T {
	result := make(map[domain.ID]T, len(values))
	for _, value := range values {
		result[id(value)] = value
	}
	return result
}

// conditions는 WHERE 절과 인자를 함께 모은다. add의 물음표는 새 인자의 자리로 바뀐다.
type conditions struct {
	parts []string
	args  []any
}

func (c *conditions) add(clause string, value any) {
	c.args = append(c.args, value)
	c.parts = append(c.parts, strings.ReplaceAll(clause, "?", "$"+strconv.Itoa(len(c.args))))
}

// after는 오름차순 목록에서 커서 뒤의 행만 남긴다.
func (c *conditions) after(columns string, value any, id domain.ID) {
	c.args = append(c.args, value, id)
	c.parts = append(c.parts, fmt.Sprintf("(%s)>($%d,$%d)", columns, len(c.args)-1, len(c.args)))
}

func (c *conditions) where() string { return " WHERE " + strings.Join(c.parts, " AND ") }

// likePattern은 글자 그대로 찾도록 LIKE의 특수 문자를 막는다.
func likePattern(value string) string {
	return "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(value) + "%"
}

// runBatch는 묶음을 한 번에 보내고 마지막 문장의 결과를 last로 읽는다. last가 nil이면 모두 실행만 한다.
func runBatch(ctx context.Context, db kit.Queryer, batch *pgx.Batch, last func(pgx.BatchResults) error) error {
	results := db.SendBatch(ctx, batch)
	count := batch.Len()
	if last != nil {
		count--
	}
	for range count {
		if _, err := results.Exec(); err != nil {
			_ = results.Close() // 같은 오류를 다시 돌려준다.
			return kit.DatabaseError(err)
		}
	}
	if last != nil {
		if err := last(results); err != nil {
			_ = results.Close()
			return kit.DatabaseError(err)
		}
	}
	return kit.DatabaseError(results.Close())
}
