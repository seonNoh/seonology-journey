// Package mailimport는 처리한 메일의 저장이다.
package mailimport

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"

	pgkit "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/mailimport"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/secret"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// Store의 모든 조회는 owner_sub로 거른다. 메일은 전달한 본인만 볼 수 있다.
type Store struct{ pgkit.Source }

var _ app.Repo = Store{}

func (s Store) Owner(ctx context.Context, username string) (string, error) {
	var sub string
	err := s.DB(ctx).QueryRow(ctx, "SELECT sub FROM users WHERE username=$1", username).Scan(&sub)
	return sub, pgkit.DatabaseError(err)
}

func (s Store) Create(ctx context.Context, message app.NewMessage) (bool, error) {
	if len(message.Keys) == 0 {
		return false, domain.ErrValidation
	}
	tag, err := s.DB(ctx).Exec(ctx, `INSERT INTO mail_messages (id,message_key,owner_sub,received_at,raw_expires_at)
		SELECT $1::uuid,$2::bytea,$3::text,$4::timestamptz,$5::timestamptz WHERE NOT EXISTS (SELECT 1 FROM mail_messages
			WHERE owner_sub=$3 AND message_key=ANY($6::bytea[]))
		ON CONFLICT (owner_sub,message_key) DO NOTHING`, message.ID, message.Keys[0], message.OwnerSub, message.ReceivedAt, message.ExpiresAt, message.Keys)
	return tag.RowsAffected() == 1, pgkit.DatabaseError(err)
}

func (s Store) Message(ctx context.Context, userSub string, id domain.ID) (app.Message, error) {
	return s.read(ctx, userSub, id, "")
}

func (s Store) Lock(ctx context.Context, userSub string, id domain.ID) (app.Message, error) {
	if _, ok := s.DB(ctx).(pgx.Tx); !ok {
		return app.Message{}, errors.New("mail write requires a transaction")
	}
	return s.read(ctx, userSub, id, " FOR UPDATE")
}

func (s Store) read(ctx context.Context, userSub string, id domain.ID, lock string) (app.Message, error) {
	message := app.Message{ID: id}
	err := s.DB(ctx).QueryRow(ctx, "SELECT received_at,kind,state,failure_code FROM mail_messages WHERE id=$1 AND owner_sub=$2"+lock, id, userSub).
		Scan(&message.ReceivedAt, &message.Kind, &message.State, &message.FailureCode)
	return message, pgkit.DatabaseError(err)
}

func (s Store) Finish(ctx context.Context, userSub string, outcome app.Outcome) error {
	var raw, subject []byte
	var keyID *string
	if outcome.Raw != nil {
		raw, keyID = outcome.Raw.Data, &outcome.Raw.KeyID
		if outcome.Subject != nil {
			subject = outcome.Subject.Data
		}
	}
	tag, err := s.DB(ctx).Exec(ctx, `UPDATE mail_messages SET kind=$3,state=$4,failure_code=$5,subject_enc=$6,raw_enc=$7,raw_key_id=$8,updated_at=now()
		WHERE id=$1 AND owner_sub=$2`, outcome.ID, userSub, outcome.Kind, outcome.State, outcome.FailureCode, subject, raw, keyID)
	if err == nil && tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return pgkit.DatabaseError(err)
}

// listSQL은 본문, 메일의 해시, 보낸 사람을 읽지 않는다.
var listSQL = `SELECT m.id,m.received_at,m.kind,m.state,m.failure_code,m.subject_enc,m.raw_key_id,
	(SELECT coalesce(jsonb_agg(r.id ORDER BY r.id),'[]') FROM receipt_scans r WHERE r.mail_id=m.id AND r.deleted_at IS NULL AND ` + pgkit.VisibleClause("r", 1) + `),
	(SELECT coalesce(jsonb_agg(c.id ORDER BY c.id),'[]') FROM ledger_captures c WHERE c.mail_id=m.id AND ` + pgkit.VisibleClause("c", 1) + `)
	FROM mail_messages m
	WHERE m.owner_sub=$1 AND ($2::timestamptz IS NULL OR (m.received_at,m.id)<($2,$3::uuid))
	ORDER BY m.received_at DESC,m.id DESC LIMIT $4`

func (s Store) List(ctx context.Context, userSub string, page ports.PageRequest) (ports.Page[app.Stored], error) {
	limit, cursor, err := pgkit.CursorParams[pgkit.TimeCursor](page)
	if err != nil {
		return ports.Page[app.Stored]{}, err
	}
	args := []any{userSub, nil, nil, limit + 1}
	if cursor != nil {
		args[1], args[2] = cursor.Time(), cursor.ID
	}
	rows, err := s.DB(ctx).Query(ctx, listSQL, args...)
	if err != nil {
		return ports.Page[app.Stored]{}, pgkit.DatabaseError(err)
	}
	items, err := pgx.CollectRows(rows, scanStored)
	if err != nil {
		return ports.Page[app.Stored]{}, pgkit.DatabaseError(err)
	}
	return pgkit.MakeCursorPage(items, limit, func(item app.Stored) pgkit.TimeCursor { return pgkit.NewTimeCursor(item.ReceivedAt, item.ID) })
}

func scanStored(row pgx.CollectableRow) (app.Stored, error) {
	var item app.Stored
	var subject, scans, captures []byte
	var keyID *string
	if err := row.Scan(&item.ID, &item.ReceivedAt, &item.Kind, &item.State, &item.FailureCode, &subject, &keyID, &scans, &captures); err != nil {
		return item, err
	}
	if subject != nil && keyID != nil {
		item.SealedSubject = &secret.Sealed{Data: subject, KeyID: *keyID}
	}
	return item, errors.Join(json.Unmarshal(scans, &item.ScanIDs), json.Unmarshal(captures, &item.CaptureIDs))
}
