package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

type ODsayQuota struct{ *Store }

func (r ODsayQuota) Take(ctx context.Context, day string, limit int) error {
	if limit < 1 {
		return domain.ErrRateLimited
	}
	var count int
	err := r.db(ctx).QueryRow(ctx, `INSERT INTO provider_quota (provider,kst_date,count) VALUES ('odsay',$1::text::date,1)
		ON CONFLICT (provider,kst_date) DO UPDATE SET count=provider_quota.count+1
		WHERE provider_quota.count<$2 RETURNING count`, day, limit).Scan(&count)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrRateLimited
	}
	return databaseError(err)
}
