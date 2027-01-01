package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type ODsayQuota struct{ *Store }

func (r ODsayQuota) Take(ctx context.Context, day string, limit int) error {
	return takeQuota(ctx, r.Store, "odsay", day, 1, limit)
}

// GoogleQuota는 Google API별 하루 사용량을 모든 파드가 함께 센다.
type GoogleQuota struct{ *Store }

var _ ports.DailyQuota = GoogleQuota{}

// TakeN의 day는 태평양 시간 날짜이다. 열 이름 kst_date는 ODsay만 세던 때의 것이며 공급자마다 기준 시간대가 다르다.
func (r GoogleQuota) TakeN(ctx context.Context, key, day string, count, limit int) error {
	return takeQuota(ctx, r.Store, key, day, count, limit)
}

// takeQuota는 한도 안에서만 사용량을 더한다. 확인과 증가가 SQL 하나이므로 동시에 불러도 한도를 넘지 않는다.
func takeQuota(ctx context.Context, store *Store, key, day string, count, limit int) error {
	if count < 1 {
		return domain.ErrValidation
	}
	if count > limit {
		return ports.ErrQuotaExceeded
	}
	var used int
	err := store.db(ctx).QueryRow(ctx, `INSERT INTO provider_quota (provider,kst_date,count) VALUES ($1,$2::text::date,$3)
		ON CONFLICT (provider,kst_date) DO UPDATE SET count=provider_quota.count+excluded.count
		WHERE provider_quota.count+excluded.count<=$4 RETURNING count`, key, day, count, limit).Scan(&used)
	if errors.Is(err, pgx.ErrNoRows) {
		return ports.ErrQuotaExceeded
	}
	return databaseError(err)
}
