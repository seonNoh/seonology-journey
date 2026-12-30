package kit

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

func TestVisibleClause(t *testing.T) {
	for _, sample := range []struct {
		alias string
		param int
		want  string
	}{
		{"", 1, "(visible_to IS NULL OR visible_to = $1)"},
		{"t", 12, "(t.visible_to IS NULL OR t.visible_to = $12)"},
	} {
		if got := VisibleClause(sample.alias, sample.param); got != sample.want {
			t.Errorf("clause = %s, want %s", got, sample.want)
		}
	}
}

func TestDatabaseError(t *testing.T) {
	other := errors.New("other")
	for _, sample := range []struct{ err, want error }{
		{nil, nil},
		{pgx.ErrNoRows, domain.ErrNotFound},
		{&pgconn.PgError{Code: "23503"}, domain.ErrValidation},
		{&pgconn.PgError{Code: "23505"}, domain.ErrAlreadyExists},
		{other, other},
	} {
		if got := DatabaseError(sample.err); !errors.Is(got, sample.want) {
			t.Errorf("DatabaseError(%v) = %v, want %v", sample.err, got, sample.want)
		}
	}
}

type row struct {
	value int
	err   error
}

func (r row) Scan(target ...any) error {
	if r.err == nil {
		*target[0].(*int) = r.value
	}
	return r.err
}

// rows는 QueryRow를 부를 때마다 다음 행을 준다.
type rows struct {
	Queryer
	next []row
	keys []any
}

func (r *rows) QueryRow(_ context.Context, _ string, args ...any) pgx.Row {
	r.keys = append(r.keys, args[0])
	value := r.next[0]
	r.next = r.next[1:]
	return value
}

func (r *rows) DB(context.Context) Queryer { return r }

func TestUpdateVersion(t *testing.T) {
	broken := errors.New("connection lost")
	for name, sample := range map[string]struct {
		next     []row
		want     error
		conflict int
	}{
		"updated":  {next: []row{{value: 4}}},
		"conflict": {next: []row{{err: pgx.ErrNoRows}, {value: 7}}, want: domain.ErrVersionConflict, conflict: 7},
		"missing":  {next: []row{{err: pgx.ErrNoRows}, {err: pgx.ErrNoRows}}, want: domain.ErrNotFound},
		"broken":   {next: []row{{err: broken}}, want: broken},
	} {
		db := &rows{next: sample.next}
		updated, err := UpdateVersion(t.Context(), db, func(row pgx.Row) (int, error) {
			var version int
			err := row.Scan(&version)
			return version, err
		}, "update", "current", "id", 3)
		if !errors.Is(err, sample.want) {
			t.Errorf("%s: %v", name, err)
		}
		if err == nil && updated != 4 {
			t.Errorf("%s: value %d", name, updated)
		}
		var conflict domain.VersionConflictError
		if errors.As(err, &conflict) && conflict.CurrentVersion != sample.conflict {
			t.Errorf("%s: current version %d", name, conflict.CurrentVersion)
		}
		for _, key := range db.keys {
			if key != "id" {
				t.Errorf("%s: key %v", name, key)
			}
		}
		if len(db.next) != 0 {
			t.Errorf("%s: unread rows %d", name, len(db.next))
		}
	}
}

func TestReserveRequiresTransaction(t *testing.T) {
	if _, err := (Idempotency{&rows{}}).Reserve(t.Context(), app.Request{}); err == nil {
		t.Fatal("reserved a key without a transaction")
	}
}

func TestEnqueueJobValidation(t *testing.T) {
	for _, job := range []app.Job{{}, {Type: "test", MaxAttempts: -1}} {
		if _, err := (Jobs{&rows{}}).EnqueueJob(t.Context(), job); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%+v: %v", job, err)
		}
	}
}
