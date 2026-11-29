package postgres

import (
	"context"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

func (s *Store) ConsumeCalendarNonce(ctx context.Context, nonce string, expiry, now time.Time) error {
	result, err := s.db(ctx).Exec(ctx, `WITH pruned AS (
		DELETE FROM calendar_oauth_nonces WHERE expires_at<=$3
	) INSERT INTO calendar_oauth_nonces (nonce,expires_at) VALUES ($1,$2) ON CONFLICT DO NOTHING`, nonce, expiry, now)
	if err != nil {
		return databaseError(err)
	}
	if result.RowsAffected() != 1 {
		return domain.ErrValidation
	}
	return nil
}
