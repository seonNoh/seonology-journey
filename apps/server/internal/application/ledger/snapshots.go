// 계정마다 하루의 잔액을 기록한다. 사람이 입력한 잔액과 평가액은 바꾸지 않는다.

package ledger

import (
	"context"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

type SnapshotRepo interface {
	// SaveSnapshots는 닫지 않은 모든 계정의 잔액을 한 문장으로 today까지 기록한다.
	// 마지막 기록 뒤에 거래가 바뀐 계정은 가장 이른 거래의 날짜부터 다시 계산한다. 다시 실행해도 행이 늘지 않는다.
	SaveSnapshots(ctx context.Context, today domain.Date) error
}

func (p *Plans) saveSnapshots(ctx context.Context) error { return p.Repo.SaveSnapshots(ctx, p.today()) }
