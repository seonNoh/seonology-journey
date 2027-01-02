// Package syncer는 변경 순번과 항목의 현재 행을 읽는 SQL이다.
package syncer

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/syncer"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// Repository는 변경 목록을 읽는다.
type Repository struct{ kit.Source }

var _ app.Repository = Repository{}

const headSQL = "SELECT first_seq,last_seq FROM sync_head"

func scanHead(row pgx.Row) (app.Head, error) {
	var head app.Head
	err := row.Scan(&head.First, &head.Last)
	return head, kit.DatabaseError(err)
}

func (r Repository) Head(ctx context.Context) (app.Head, error) {
	return scanHead(r.DB(ctx).QueryRow(ctx, headSQL))
}

// logSQL은 한 문장이라 순번의 범위와 변경을 같은 스냅샷에서 읽는다. 두 문장으로 나누면 그 사이에
// 지난 순번이 정리되었을 때 빠진 변경을 알아채지 못한다.
// 읽을 줄이 더 있는지와 마지막 순번은 같은 항목을 합치기 전의 줄로 계산한다.
var logSQL = `WITH raw AS (
		SELECT seq,entity,entity_id,op,version FROM sync_changes
		WHERE seq > $1 AND ` + kit.VisibleClause("", 2) + `
		ORDER BY seq LIMIT $3::int + 1
	), page AS (
		SELECT * FROM raw ORDER BY seq LIMIT $3::int
	), latest AS (
		SELECT DISTINCT ON (entity,entity_id) seq,entity,entity_id,version
		FROM page ORDER BY entity,entity_id,seq DESC
	)
	SELECT h.first_seq,h.last_seq,(SELECT count(*) FROM raw) > $3::int,coalesce((SELECT max(seq) FROM page),0),
		l.seq,l.entity,l.entity_id,l.version
	FROM sync_head h LEFT JOIN latest l ON true ORDER BY l.seq`

func (r Repository) Log(ctx context.Context, userSub string, after int64, limit int) (app.LogPage, error) {
	var page app.LogPage
	rows, err := r.DB(ctx).Query(ctx, logSQL, after, userSub, limit)
	if err != nil {
		return page, kit.DatabaseError(err)
	}
	defer rows.Close()
	found := false
	for rows.Next() {
		var seq *int64
		var entity, id *string
		var version *int
		if err := rows.Scan(&page.Head.First, &page.Head.Last, &page.HasMore, &page.LastSeq, &seq, &entity, &id, &version); err != nil {
			return app.LogPage{}, err
		}
		found = true
		if seq != nil && entity != nil && id != nil {
			page.Entries = append(page.Entries, app.LogEntry{Key: app.Key{Entity: app.Entity(*entity), ID: *id}, Seq: *seq, Version: version})
		}
	}
	if err := rows.Err(); err != nil {
		return app.LogPage{}, kit.DatabaseError(err)
	}
	if !found {
		return app.LogPage{}, errors.New("sync_head has no row")
	}
	return page, nil
}

// Keys는 순번과 키를 한 번의 왕복으로 읽는다. 묶음의 첫 문장이 순번이므로 뒤의 문장에는 그 순번까지의 변경이 모두 보인다.
func (r Repository) Keys(ctx context.Context, userSub string, order []app.Entity, afterID string, limit int) (app.Head, []app.Key, error) {
	batch := new(pgx.Batch)
	batch.Queue(headSQL)
	for i, entity := range order {
		source, ok := sources[entity]
		if !ok {
			return app.Head{}, nil, fmt.Errorf("no reader for %s", entity)
		}
		after := ""
		if i == 0 {
			after = afterID
		}
		sql, args := source.keys(userSub, after, limit)
		batch.Queue(sql, args...)
	}
	results := r.DB(ctx).SendBatch(ctx, batch)
	defer func() { _ = results.Close() }()
	head, err := scanHead(results.QueryRow())
	if err != nil {
		return head, nil, err
	}
	var keys []app.Key
	for _, entity := range order {
		rows, err := results.Query()
		if err != nil {
			return head, nil, kit.DatabaseError(err)
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return head, nil, kit.DatabaseError(err)
		}
		for _, id := range ids[:min(len(ids), limit-len(keys))] {
			keys = append(keys, app.Key{Entity: entity, ID: id})
		}
	}
	return head, keys, results.Close()
}

// Items는 종류마다 한 문장을 묶어 한 번의 왕복으로 읽는다.
func (r Repository) Items(ctx context.Context, userSub string, keys []app.Key) (map[app.Key]app.Item, error) {
	items := make(map[app.Key]app.Item, len(keys))
	ids := make(map[app.Entity][]string)
	var order []app.Entity
	for _, key := range keys {
		if _, ok := sources[key.Entity]; !ok {
			return nil, fmt.Errorf("no reader for %s", key.Entity)
		}
		if !slices.Contains(order, key.Entity) {
			order = append(order, key.Entity)
		}
		ids[key.Entity] = append(ids[key.Entity], key.ID)
	}
	if len(order) == 0 {
		return items, nil
	}
	batch := new(pgx.Batch)
	for _, entity := range order {
		sql, args := sources[entity].items(userSub, ids[entity])
		batch.Queue(sql, args...)
	}
	results := r.DB(ctx).SendBatch(ctx, batch)
	defer func() { _ = results.Close() }()
	for _, entity := range order {
		rows, err := results.Query()
		if err != nil {
			return nil, kit.DatabaseError(err)
		}
		for rows.Next() {
			id, item, err := sources[entity].scan(rows)
			if err != nil {
				rows.Close()
				return nil, fmt.Errorf("read %s: %w", entity, err)
			}
			items[app.Key{Entity: entity, ID: id}] = item
		}
		if err := rows.Err(); err != nil {
			return nil, kit.DatabaseError(err)
		}
	}
	return items, results.Close()
}

// Phones는 FCM에 등록된 휴대폰을 읽는다.
type Phones struct{ kit.Source }

var _ app.PhoneRepository = Phones{}

func (r Phones) PhoneIDs(ctx context.Context) ([]domain.ID, error) {
	rows, err := r.DB(ctx).Query(ctx, "SELECT id FROM push_devices WHERE provider='fcm' ORDER BY id")
	if err != nil {
		return nil, kit.DatabaseError(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[domain.ID])
	return ids, kit.DatabaseError(err)
}

// Phone은 /ws/v1/sync의 접속만 연결로 본다. 여행 화면의 접속은 변경 신호를 받지 않으며,
// 위치를 공유하는 동안에는 앱이 꺼져 있어도 유지된다.
func (r Phones) Phone(ctx context.Context, id domain.ID, at time.Time) (app.Phone, error) {
	var phone app.Phone
	err := r.DB(ctx).QueryRow(ctx, `SELECT d.endpoint,EXISTS (SELECT 1 FROM push_device_sessions s
			WHERE s.device_id=d.id AND s.expires_at>$2 AND starts_with(s.session_id,$3))
		FROM push_devices d WHERE d.id=$1 AND d.provider='fcm'`, id, at, app.SessionPrefix).Scan(&phone.Token, &phone.Connected)
	return phone, kit.DatabaseError(err)
}

func (r Phones) ForgetPhone(ctx context.Context, id domain.ID, token string) error {
	_, err := r.DB(ctx).Exec(ctx, "DELETE FROM push_devices WHERE id=$1 AND provider='fcm' AND endpoint=$2", id, token)
	return kit.DatabaseError(err)
}

// source는 항목 종류의 현재 행을 읽는 방법이다. 테이블의 별칭은 r, 부모 여행의 별칭은 t이다. 앨범과 이동 경로는 from에 적은 별칭을 쓴다.
type source struct {
	from string
	// alive는 휴지통에 없는 행의 조건이다. 여행을 휴지통으로 옮기면 하위 행의 deleted_at은 그대로이므로 부모도 확인한다.
	alive   string
	key     string
	keyType string
	// scoped는 visible_to 열이 있는 테이블이다.
	scoped  bool
	columns string
	scan    func(pgx.Row) (string, app.Item, error)
}

func (s source) conditions(args []any, userSub string) (string, []any) {
	where := s.alive
	if s.scoped {
		args = append(args, userSub)
		where += " AND " + kit.VisibleClause("r", len(args))
	}
	return where, args
}

func (s source) keys(userSub, after string, limit int) (string, []any) {
	where, args := s.conditions([]any{limit}, userSub)
	if after != "" {
		args = append(args, after)
		where += fmt.Sprintf(" AND %s > $%d::text::%s", s.key, len(args), s.keyType)
	}
	return "SELECT " + s.key + "::text FROM " + s.from + " WHERE " + where + " ORDER BY " + s.key + " LIMIT $1", args
}

func (s source) items(userSub string, ids []string) (string, []any) {
	where, args := s.conditions([]any{ids}, userSub)
	return "SELECT " + s.columns + " FROM " + s.from + " WHERE " + where + " AND " + s.key + " = ANY($1::text[]::" + s.keyType + "[])", args
}

// prefixed는 쉼표로 나열한 열 이름에 별칭 r을 붙인다.
func prefixed(columns string) string {
	return "r." + strings.Join(strings.Split(columns, ","), ",r.")
}
