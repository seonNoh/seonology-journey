// 명세서와 형식의 SQL.

package ledger

import (
	"context"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/secret"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

var _ app.ImportRepo = Repository{}

func scanImportProfile(row pgx.Row) (app.ImportProfile, error) {
	var v app.ImportProfile
	err := row.Scan(&v.ID, &v.Name, &v.Builtin, &v.Spec)
	return v, kit.DatabaseError(err)
}

func (r Repository) ImportProfiles(ctx context.Context) ([]app.ImportProfile, error) {
	rows, err := r.DB(ctx).Query(ctx, "SELECT p.id,p.name,p.builtin,p.spec FROM import_profiles p ORDER BY p.builtin DESC,p.id")
	return collect(rows, err, scanImportProfile)
}

func (r Repository) SaveImportProfile(ctx context.Context, v app.ImportProfile) (app.ImportProfile, error) {
	rows, err := r.DB(ctx).Query(ctx, `INSERT INTO import_profiles AS p (id,name,builtin,spec) VALUES ($1,$2,false,$3)
		ON CONFLICT (name) DO UPDATE SET spec=excluded.spec,updated_at=now() WHERE NOT p.builtin
		RETURNING p.id,p.name,p.builtin,p.spec`, v.ID, v.Name, v.Spec)
	saved, err := collect(rows, err, scanImportProfile)
	if err != nil {
		return app.ImportProfile{}, err
	}
	if len(saved) == 0 {
		return app.ImportProfile{}, domain.ErrAlreadyExists
	}
	return saved[0], nil
}

// SaveImport는 같은 파일을 같은 계정에 다시 올리면 확정하지 않은 이전 미리 보기를 지운다. 두 문장은 한 트랜잭션으로 실행된다.
func (r Repository) SaveImport(ctx context.Context, userSub string, v app.StoredImport) error {
	var raw []byte
	var key, spec *string // 형식을 찾지 못한 명세서의 spec은 NULL이다
	if v.Raw != nil {
		raw, key = v.Raw.Data, &v.Raw.KeyID
	}
	if len(v.Spec) > 0 {
		text := string(v.Spec)
		spec = &text
	}
	batch := new(pgx.Batch)
	batch.Queue("DELETE FROM ledger_imports WHERE owner_sub=$1 AND account_id=$2 AND sha256=$3 AND state='previewed'", userSub, v.AccountID, v.SHA256)
	batch.Queue(`INSERT INTO ledger_imports (id,owner_sub,account_id,profile_id,spec,encoding,sha256,raw_enc,raw_key_id,raw_expires_at,state)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		v.ID, userSub, v.AccountID, v.ProfileID, spec, v.Encoding, v.SHA256, raw, key, v.RawExpiresAt, v.State)
	return runBatch(ctx, r.DB(ctx), batch, nil)
}

func (r Repository) LockImport(ctx context.Context, userSub string, id domain.ID) (app.StoredImport, error) {
	var v app.StoredImport
	var raw []byte
	var key *string
	err := r.DB(ctx).QueryRow(ctx, `SELECT i.id,i.account_id,i.profile_id,i.spec,i.encoding,i.sha256,i.raw_enc,i.raw_key_id,i.raw_expires_at,i.state,i.excluded_lines
		FROM ledger_imports i WHERE i.id=$1 AND i.owner_sub=$2 FOR UPDATE`, id, userSub).
		Scan(&v.ID, &v.AccountID, &v.ProfileID, &v.Spec, &v.Encoding, &v.SHA256, &raw, &key, &v.RawExpiresAt, &v.State, &v.ExcludedLines)
	if err != nil {
		return app.StoredImport{}, kit.DatabaseError(err)
	}
	if key != nil {
		v.Raw = &secret.Sealed{Data: raw, KeyID: *key}
	}
	return v, nil
}

func (r Repository) CommitImport(ctx context.Context, userSub string, v app.StoredImport) error {
	lines := v.ExcludedLines
	if lines == nil {
		lines = []int{}
	}
	tag, err := r.DB(ctx).Exec(ctx, `UPDATE ledger_imports SET state='committed',profile_id=$3,excluded_lines=$4,raw_expires_at=$5,committed_at=now(),updated_at=now()
		WHERE id=$1 AND owner_sub=$2 AND state='previewed'`, v.ID, userSub, v.ProfileID, lines, v.RawExpiresAt)
	if err == nil && tag.RowsAffected() != 1 {
		return domain.ErrNotFound
	}
	return kit.DatabaseError(err)
}

func (r Repository) FinishImport(ctx context.Context, userSub string, id domain.ID, state app.ImportState) error {
	// 작업이 두 번 실행되면 이미 끝난 명세서이다. 바뀐 행이 없어도 오류가 아니다.
	_, err := r.DB(ctx).Exec(ctx, "UPDATE ledger_imports SET state=$3,updated_at=now() WHERE id=$1 AND owner_sub=$2 AND state='committed'",
		id, userSub, state)
	return kit.DatabaseError(err)
}

func (r Repository) ImportCaptures(ctx context.Context, userSub string, id domain.ID, fresh bool) ([]domain.ID, error) {
	rows, err := r.DB(ctx).Query(ctx, `SELECT c.id FROM ledger_captures c WHERE c.import_id=$2 AND `+kit.VisibleClause("c", 1)+`
		AND (NOT $3::boolean OR c.state='new') ORDER BY c.id`, userSub, id, fresh)
	if err != nil {
		return nil, kit.DatabaseError(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[domain.ID])
	return ids, kit.DatabaseError(err)
}
