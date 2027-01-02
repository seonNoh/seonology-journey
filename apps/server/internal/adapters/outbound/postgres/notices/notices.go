// Package notices는 알림함의 저장과 발송 상태를 기록한다.
package notices

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"

	pgkit "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/notices"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

type Store struct{ pgkit.Source }

var _ app.Repo = Store{}

func (s Store) Insert(ctx context.Context, notice app.Saved) (bool, error) {
	params := notice.Params
	if params == nil {
		params = map[string]string{}
	}
	raw, err := json.Marshal(params)
	if err != nil {
		return false, err
	}
	var link *string
	if notice.Link != "" {
		link = &notice.Link
	}
	tag, err := s.DB(ctx).Exec(ctx, `INSERT INTO notifications (id,user_sub,kind,dedup_key,params,link,created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7) ON CONFLICT (user_sub,dedup_key) DO NOTHING`,
		notice.ID, notice.UserSub, notice.Kind, notice.DedupKey, raw, link, notice.CreatedAt)
	return tag.RowsAffected() == 1, pgkit.DatabaseError(err)
}

func (s Store) Claim(ctx context.Context, userSub string, selection app.Selection, at time.Time) ([]app.Saved, error) {
	muted := selection.Muted
	if muted == nil {
		muted = []app.Kind{}
	}
	rows, err := s.DB(ctx).Query(ctx, `WITH claimed AS (
			UPDATE notifications SET sent_at=$2,version=version+1
			WHERE user_sub=$1 AND sent_at IS NULL AND read_at IS NULL AND kind<>ALL($3::text[])
				AND CASE WHEN $4::uuid IS NOT NULL THEN id=$4 ELSE created_at>=$5 AND created_at<$6 AND ($7='' OR kind=$7) END
			RETURNING id,user_sub,kind,dedup_key,params,link,created_at
		)
		SELECT id,user_sub,kind,dedup_key,params,coalesce(link,''),created_at FROM claimed ORDER BY created_at,id`,
		userSub, at, muted, selection.ID, selection.From, selection.Until, string(selection.Kind))
	if err != nil {
		return nil, pgkit.DatabaseError(err)
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (app.Saved, error) {
		var item app.Saved
		var params []byte
		if err := row.Scan(&item.ID, &item.UserSub, &item.Kind, &item.DedupKey, &params, &item.Link, &item.CreatedAt); err != nil {
			return item, err
		}
		return item, json.Unmarshal(params, &item.Params)
	})
	return items, pgkit.DatabaseError(err)
}

func (s Store) Release(ctx context.Context, userSub string, ids []domain.ID) error {
	_, err := s.DB(ctx).Exec(ctx, `UPDATE notifications SET sent_at=NULL,version=version+1 WHERE user_sub=$1 AND id=ANY($2::uuid[])`, userSub, ids)
	return pgkit.DatabaseError(err)
}
