package postgres

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	pgxvector "github.com/pgvector/pgvector-go/pgx"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const migrationLock int64 = 0x4a4f55524e4559

// 파드마다 열어 두는 연결 수. 최소 2개는 새 연결을 기다리지 않게 하고, 최대 10개는 다른 앱과 함께 쓰는 DB의 한도를 지킨다.
const (
	minConns = 2
	maxConns = 10
)

// ListenChannels로 받는 알림 채널
const (
	TripEventsChannel = "journey_trip_events"
	SyncChannel       = "journey_sync" // DB 트리거가 보내며 내용은 비어 있다.
)

func Migrate(ctx context.Context, pool *pgxpool.Pool, migrations fs.FS) error {
	names, err := fs.Glob(migrations, "*.sql")
	if err != nil {
		return err
	}
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", migrationLock); err != nil {
		return err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := conn.Exec(cleanup, "SELECT pg_advisory_unlock($1)", migrationLock); err != nil {
			_ = conn.Hijack().Close(cleanup)
		}
	}()
	if _, err := conn.Exec(ctx, `CREATE TABLE IF NOT EXISTS journey_schema_migrations (
		name text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now()
	)`); err != nil {
		return err
	}
	for _, name := range names {
		if err := applyMigration(ctx, conn, migrations, name); err != nil {
			return fmt.Errorf("migration %s: %w", name, err)
		}
	}
	return nil
}

func applyMigration(ctx context.Context, conn *pgxpool.Conn, migrations fs.FS, name string) error {
	var applied bool
	if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM journey_schema_migrations WHERE name=$1)", name).Scan(&applied); err != nil || applied {
		return err
	}
	sql, err := fs.ReadFile(migrations, name)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, string(sql)); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "INSERT INTO journey_schema_migrations (name) VALUES ($1)", name)
		return err
	})
}

type Store struct {
	pool *pgxpool.Pool
}

func Open(ctx context.Context, dsn string, migrations fs.FS) (*Store, error) {
	return OpenWithTracer(ctx, dsn, migrations, nil)
}

// OpenWithTracer는 요청마다 DB 왕복을 세는 추적기를 연결한다. 추적기가 pgx.BatchTracer도 구현하면 묶음 실행도 전달된다.
func OpenWithTracer(ctx context.Context, dsn string, migrations fs.FS, tracer pgx.QueryTracer) (*Store, error) {
	initial, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, err
	}
	err = Migrate(ctx, initial, migrations)
	initial.Close()
	if err != nil {
		return nil, err
	}
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	config.MinConns, config.MaxConns = minConns, maxConns
	config.ConnConfig.Tracer = tracer
	config.ConnConfig.RuntimeParams["timezone"] = "UTC"
	config.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		return pgxvector.RegisterTypes(ctx, conn)
	}
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return &Store{pool: pool}, nil
}

func (s *Store) Close()                         { s.pool.Close() }
func (s *Store) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

// PoolStat은 연결 풀의 현재 상태이다.
func (s *Store) PoolStat() *pgxpool.Stat { return s.pool.Stat() }

// Queryer는 연결 풀과 트랜잭션이 함께 지원하는 실행 함수이다.
type Queryer = kit.Queryer
type queryer = Queryer

type txKey struct{}
type transaction struct {
	store *Store
	tx    pgx.Tx
}

// DB는 WithinTx가 연 트랜잭션이 컨텍스트에 있으면 그 트랜잭션을, 없으면 연결 풀을 반환한다.
func (s *Store) DB(ctx context.Context) Queryer { return s.db(ctx) }

func (s *Store) db(ctx context.Context) queryer {
	if value, ok := ctx.Value(txKey{}).(transaction); ok && value.store == s {
		return value.tx
	}
	return s.pool
}

func (s *Store) WithinTx(ctx context.Context, run func(context.Context) error) error {
	if value, ok := ctx.Value(txKey{}).(transaction); ok && value.store == s {
		return run(ctx)
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return run(context.WithValue(ctx, txKey{}, transaction{s, tx}))
	})
}

// Savepoint는 트랜잭션 밖에서 부르면 오류이다. 콜백에서 얻은 행 잠금과 권고 잠금은 되돌릴 때 함께 풀린다.
func (s *Store) Savepoint(ctx context.Context, run func(context.Context) error) error {
	value, ok := ctx.Value(txKey{}).(transaction)
	if !ok || value.store != s {
		return errors.New("savepoint requires a transaction")
	}
	return pgx.BeginFunc(ctx, value.tx, func(tx pgx.Tx) error {
		return run(context.WithValue(ctx, txKey{}, transaction{s, tx}))
	})
}

// LockTrip은 휴지통에 없는 여행을 잠근다.
func (s *Store) LockTrip(ctx context.Context, id domain.ID) error {
	return s.lockTrip(ctx, "SELECT id FROM trips WHERE id=$1 AND deleted_at IS NULL FOR UPDATE", id)
}

// LockTripIncludingDeleted는 휴지통에 있는 여행도 잠근다. 복구와 정리에만 쓴다.
func (s *Store) LockTripIncludingDeleted(ctx context.Context, id domain.ID) error {
	return s.lockTrip(ctx, "SELECT id FROM trips WHERE id=$1 FOR UPDATE", id)
}

func (s *Store) lockTrip(ctx context.Context, sql string, id domain.ID) error {
	if _, ok := s.db(ctx).(pgx.Tx); !ok {
		return errors.New("trip lock requires a transaction")
	}
	var locked domain.ID
	return databaseError(s.db(ctx).QueryRow(ctx, sql, id).Scan(&locked))
}

func databaseError(err error) error { return kit.DatabaseError(err) }

func execute(ctx context.Context, db queryer, sql string, args ...any) error {
	_, err := db.Exec(ctx, sql, args...)
	return databaseError(err)
}

func deleteRow(ctx context.Context, db queryer, sql string, args ...any) error {
	result, err := db.Exec(ctx, sql, args...)
	if err == nil && result.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return databaseError(err)
}

type scanner = pgx.Row

func collect[T any](ctx context.Context, db queryer, scan func(scanner) (T, error), sql string, args ...any) ([]T, error) {
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return nil, databaseError(err)
	}
	defer rows.Close()
	result := []T{}
	for rows.Next() {
		value, err := scan(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, value)
	}
	return result, databaseError(rows.Err())
}

func pageParams(page ports.PageRequest) (int, *domain.ID, error) {
	limit := 50
	if page.Limit != nil {
		limit = *page.Limit
	}
	if limit < 1 || limit > 100 {
		return 0, nil, domain.ErrValidation
	}
	if page.Cursor == nil {
		return limit, nil, nil
	}
	id, err := domain.ParseID(*page.Cursor)
	return limit, &id, err
}

func makePage[T any](items []T, limit int, id func(T) domain.ID) ports.Page[T] {
	page := ports.Page[T]{Items: items}
	if len(items) > limit {
		cursor := id(items[limit-1]).String()
		page.Items = items[:limit]
		page.NextCursor = &cursor
	}
	return page
}

func point(lat, lng *float64) *domain.Point {
	if lat == nil || lng == nil {
		return nil
	}
	return &domain.Point{Lat: *lat, Lng: *lng}
}

func coordinates(p *domain.Point) (lat, lng *float64) {
	if p != nil {
		return &p.Lat, &p.Lng
	}
	return nil, nil
}

func (s *Store) Publish(ctx context.Context, payload string) error {
	return execute(ctx, s.db(ctx), "SELECT pg_notify('journey_trip_events', $1)", payload)
}

// PublishEvent stores the event and sends its reference when the transaction commits.
func (s *Store) PublishEvent(ctx context.Context, payload string) error {
	return s.WithinTx(ctx, func(ctx context.Context) error {
		generated, err := uuid.NewV7()
		if err != nil {
			return err
		}
		id := domain.ID(generated)
		if err := execute(ctx, s.db(ctx), `INSERT INTO outbox_jobs (id,job_type,payload,status)
			VALUES ($1,'realtime.event',$2,'done')`, id, []byte(payload)); err != nil {
			return err
		}
		return execute(ctx, s.db(ctx), "SELECT pg_notify('journey_trip_events', $1)", "@"+id.String())
	})
}

// Listen은 여행 이벤트만 받는다.
func (s *Store) Listen(ctx context.Context, ready func(), receive func(string)) error {
	return s.ListenChannels(ctx, []string{TripEventsChannel}, ready, func(_, payload string) { receive(payload) })
}

// ListenChannels는 풀 연결 하나로 여러 채널을 받는다. ready는 모든 채널을 구독한 뒤 한 번 부르고,
// receive는 알림이 온 순서대로 부른다. 연결이 끊기면 오류를 반환하며, 그동안의 알림은 다시 오지 않는다.
func (s *Store) ListenChannels(ctx context.Context, channels []string, ready func(), receive func(channel, payload string)) error {
	if len(channels) == 0 {
		return errors.New("listen requires a channel")
	}
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := conn.Exec(cleanup, "UNLISTEN *"); err != nil {
			_ = conn.Hijack().Close(cleanup)
		}
	}()
	for _, channel := range channels {
		if _, err := conn.Exec(ctx, "LISTEN "+pgx.Identifier{channel}.Sanitize()); err != nil {
			return err
		}
	}
	ready()
	for {
		n, err := conn.Conn().WaitForNotification(ctx)
		if err != nil {
			return err
		}
		payload := n.Payload
		if n.Channel == TripEventsChannel && len(payload) > 1 && payload[0] == '@' {
			id, err := domain.ParseID(payload[1:])
			if err != nil {
				continue
			}
			if err := conn.QueryRow(ctx, "SELECT payload::text FROM outbox_jobs WHERE id=$1 AND job_type='realtime.event'", id).Scan(&payload); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					continue
				}
				return err
			}
		}
		receive(n.Channel, payload)
	}
}

func defaultJSON(raw []byte) []byte {
	if len(raw) == 0 {
		return []byte("{}")
	}
	return raw
}

func finiteArray[T any](items []T) []T {
	if items == nil {
		return []T{}
	}
	return items
}

func initialVersion(version int) int {
	if version == 0 {
		return 1
	}
	return version
}

func amountText(amount *domain.Amount) *string {
	if amount == nil {
		return nil
	}
	raw, _ := amount.MarshalJSON()
	value := string(raw)
	return &value
}

func updateVersion[T any](ctx context.Context, db queryer, scan func(scanner) (T, error), update, current string, args ...any) (T, error) {
	return kit.UpdateVersion(ctx, db, scan, update, current, args...)
}
