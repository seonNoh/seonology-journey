// Package discover는 추천, 근처 알림, 날씨의 PostgreSQL 저장소이다.
//
// 장소, 방문, 찜은 두 사람이 함께 본다. 금액을 더하는 조회에는 kit.VisibleClause를 넣는다.
// 집 위치와 기록 제외 구역의 좌표는 오류와 로그에 넣지 않는다.
package discover

import (
	"context"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/discover"
)

// Store는 application/discover의 저장소 인터페이스를 모두 구현한다.
type Store struct{ kit.Source }

var (
	_ app.CandidateRepo      = Store{}
	_ app.RecommendationRepo = Store{}
	_ app.WeatherRepo        = Store{}
)

func collect[T any](ctx context.Context, r Store, scan pgx.RowToFunc[T], sql string, args ...any) ([]T, error) {
	rows, err := r.DB(ctx).Query(ctx, sql, args...)
	if err != nil {
		return nil, kit.DatabaseError(err)
	}
	values, err := pgx.CollectRows(rows, scan)
	return values, kit.DatabaseError(err)
}

// undecided는 소속이 정해지지 않은 지역이다. 방문 지도, 날씨, 추천에서 모두 뺀다.
const undecided = "所属未定地"
