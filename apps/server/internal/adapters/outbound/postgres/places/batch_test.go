package places

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	pgkit "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
)

// sigPool은 트랜잭션이 아닌 연결이다. SQL을 실행하면 시험이 실패한다.
type sigPool struct{ t *testing.T }

func (p sigPool) DB(context.Context) pgkit.Queryer { return p }
func (p sigPool) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	p.t.Error("SQL ran outside a transaction")
	return pgconn.CommandTag{}, nil
}
func (p sigPool) Query(context.Context, string, ...any) (pgx.Rows, error) {
	p.t.Error("SQL ran outside a transaction")
	return nil, pgx.ErrNoRows
}
func (p sigPool) QueryRow(context.Context, string, ...any) pgx.Row       { return nil }
func (p sigPool) SendBatch(context.Context, *pgx.Batch) pgx.BatchResults { return nil }

// 잠금은 트랜잭션이 끝나면 풀리므로 트랜잭션 밖에서는 방문을 읽거나 저장하지 않는다.
func TestVisitLockNeedsTransaction(t *testing.T) {
	store := SignalStore{sigPool{t}}
	if _, err := store.VisitsByKey(t.Context(), "sub-a", nil); err == nil {
		t.Error("VisitsByKey ran without a transaction")
	}
	if _, err := store.LockMergeTargets(t.Context(), "sub-a", app.MergeQuery{}); err == nil {
		t.Error("LockMergeTargets ran without a transaction")
	}
	if err := store.SaveCardCoordinates(t.Context(), app.CardCoordinates{}); err == nil {
		t.Error("SaveCardCoordinates ran without a transaction")
	}
}

func TestSignalSQL(t *testing.T) {
	if !strings.Contains(sigMergeSQL, "v.deleted_at IS NULL") || strings.Contains(sigKeySQL, "v.deleted_at IS NULL") {
		t.Error("deleted visits must be skipped when merging and found by key")
	}
	for _, part := range []string{"uploader_sub = $3", "visit_id IS NULL", "version = version + 1"} {
		if !strings.Contains(sigLinkSQL, part) {
			t.Errorf("link media: %q is missing", part)
		}
	}
}
