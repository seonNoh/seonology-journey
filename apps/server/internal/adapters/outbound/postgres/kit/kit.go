// Package kit은 기능별 PostgreSQL 저장소가 함께 쓰는 SQL이다.
//
// postgres 패키지와 그 아래의 기능별 패키지가 모두 가져다 쓰므로 이 패키지는 postgres를 가져오지 않는다.
package kit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// Queryer는 연결 풀과 트랜잭션이 함께 지원하는 실행 함수이다.
type Queryer interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
	SendBatch(context.Context, *pgx.Batch) pgx.BatchResults
}

// Source는 컨텍스트에 열린 트랜잭션이 있으면 그 트랜잭션을, 없으면 연결 풀을 준다. postgres.Store가 구현한다.
type Source interface {
	DB(ctx context.Context) Queryer
}

// New는 한 저장소를 쓰는 저장 부품을 만든다.
func New(store interface {
	Source
	ports.TxManager
}) app.Kit {
	return app.Kit{Tx: store, Idempotency: Idempotency{store}, Jobs: Jobs{store}}
}

// VisibleClause는 두 사람이 함께 쓰는 행과 내 행만 남기는 조건이다. 모든 목록과 합계 조회에 넣는다.
// alias는 테이블 별칭이며 비우면 붙이지 않는다. param은 내 식별자를 넘기는 자리 번호이다.
func VisibleClause(alias string, param int) string {
	column := "visible_to"
	if alias != "" {
		column = alias + ".visible_to"
	}
	return "(" + column + " IS NULL OR " + column + " = $" + strconv.Itoa(param) + ")"
}

// OpenPageClause는 상대의 개인 영수증이 함께 찍힌 쪽을 빼는 조건이다. 영수증의 사진을 읽는 모든 조회에 넣는다.
// file은 receipt_files의 별칭이고 param은 내 식별자를 넘기는 자리 번호이다.
func OpenPageClause(file string, param int) string {
	return "NOT EXISTS (SELECT 1 FROM receipts hidden WHERE hidden.scan_id = " + file + ".scan_id AND hidden.deleted_at IS NULL AND " +
		file + ".page = ANY(hidden.pages) AND NOT " + VisibleClause("hidden", param) + ")"
}

// DatabaseError는 PostgreSQL 오류를 도메인 오류로 바꾼다.
func DatabaseError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "22001", "22003", "22P02", "23502", "23503", "23514":
			return domain.ErrValidation
		case "23505":
			return domain.ErrAlreadyExists
		}
	}
	return err
}

// UpdateVersion은 버전 조건이 있는 UPDATE ... RETURNING을 실행한다. 바뀐 행이 없으면 current로 버전을 다시 읽어
// 행이 없을 때는 ErrNotFound를, 있을 때는 VersionConflictError를 반환한다. args의 첫 값은 두 SQL이 함께 쓰는 키이다.
// deleted_at이 있는 테이블은 두 SQL에 모두 deleted_at IS NULL을 넣는다.
func UpdateVersion[T any](ctx context.Context, db Queryer, scan func(pgx.Row) (T, error), update, current string, args ...any) (T, error) {
	value, err := scan(db.QueryRow(ctx, update, args...))
	if err = DatabaseError(err); !errors.Is(err, domain.ErrNotFound) {
		return value, err
	}
	var version int
	if err := db.QueryRow(ctx, current, args[0]).Scan(&version); err != nil {
		return value, DatabaseError(err)
	}
	return value, domain.VersionConflictError{CurrentVersion: version}
}

// Idempotency는 idempotency_keys에 요청과 응답을 저장한다.
type Idempotency struct{ Source }

var _ app.IdempotencyStore = Idempotency{}

func (r Idempotency) Reserve(ctx context.Context, request app.Request) (*app.StoredResponse, error) {
	db := r.DB(ctx)
	if _, ok := db.(pgx.Tx); !ok {
		return nil, errors.New("idempotency key requires a transaction")
	}
	for {
		tag, err := db.Exec(ctx, `INSERT INTO idempotency_keys (user_sub,key,method,path,request_hash)
			VALUES ($1,$2,$3,$4,$5) ON CONFLICT (user_sub,key) DO NOTHING`,
			request.UserSub, request.Key, request.Method, request.Path, request.Hash)
		if err != nil {
			return nil, DatabaseError(err)
		}
		if tag.RowsAffected() == 1 {
			return nil, nil
		}
		// 앞 요청이 방금 커밋한 행은 INSERT의 스냅샷에 없으므로 새 문장으로 읽는다.
		var stored app.StoredResponse
		err = db.QueryRow(ctx, `SELECT method,path,request_hash,status_code,response FROM idempotency_keys
			WHERE user_sub=$1 AND key=$2`, request.UserSub, request.Key).
			Scan(&stored.Method, &stored.Path, &stored.Hash, &stored.Status, &stored.Body)
		if errors.Is(err, pgx.ErrNoRows) {
			continue // 두 문장 사이에 보관 기간이 지나 지워졌다.
		}
		if err != nil {
			return nil, err
		}
		return &stored, nil
	}
}

func (r Idempotency) Complete(ctx context.Context, userSub string, key domain.ID, status int, body []byte) error {
	tag, err := r.DB(ctx).Exec(ctx, "UPDATE idempotency_keys SET status_code=$3,response=$4 WHERE user_sub=$1 AND key=$2",
		userSub, key, status, body)
	if err == nil && tag.RowsAffected() != 1 {
		return domain.ErrNotFound
	}
	return DatabaseError(err)
}

const defaultMaxAttempts = 6

// Jobs는 outbox_jobs에 작업을 등록한다.
type Jobs struct{ Source }

var _ app.JobQueue = Jobs{}

func (r Jobs) EnqueueJob(ctx context.Context, job app.Job) (bool, error) {
	if job.Type == "" || job.MaxAttempts < 0 {
		return false, fmt.Errorf("%w: 작업", domain.ErrValidation)
	}
	payload, err := json.Marshal(job.Payload)
	if err != nil {
		return false, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return false, err
	}
	var dedupKey *string
	if job.DedupKey != "" {
		dedupKey = &job.DedupKey
	}
	var runAt *time.Time
	if !job.RunAt.IsZero() {
		runAt = &job.RunAt
	}
	attempts := job.MaxAttempts
	if attempts == 0 {
		attempts = defaultMaxAttempts
	}
	tag, err := r.DB(ctx).Exec(ctx, `INSERT INTO outbox_jobs (id,job_type,dedup_key,payload,trip_id,owner_sub,next_run_at,max_attempts)
		VALUES ($1,$2,$3,$4,$5,$6,coalesce($7,now()),$8) ON CONFLICT (dedup_key) DO NOTHING`,
		domain.ID(id), job.Type, dedupKey, payload, job.TripID, job.OwnerSub, runAt, attempts)
	return tag.RowsAffected() == 1, DatabaseError(err)
}
