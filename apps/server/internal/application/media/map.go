package media

import (
	"context"
	"fmt"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

const maxMapZoom = 24

type ClusterReader interface {
	// ListClusters는 예약표를 빼고 64픽셀 칸마다 묶는다.
	ListClusters(ctx context.Context, query ClusterQuery) ([]ClusterRow, error)
}

// ClusterRow의 ThumbKey는 대표 사진의 sm이다. 칸에 썸네일이 있는 사진이 있으면 그 사진이 대표가 된다.
type ClusterRow struct {
	Cluster
	ThumbKey *string
}

func (q ClusterQuery) validate() error {
	// NaN은 모든 비교가 거짓이므로 범위 밖으로 처리된다.
	if !(q.West >= -180 && q.West <= q.East && q.East <= 180 && q.South >= -90 && q.South <= q.North && q.North <= 90) {
		return fmt.Errorf("%w: 지도 범위", domain.ErrValidation)
	}
	if q.Zoom < 0 || q.Zoom > maxMapZoom {
		return fmt.Errorf("%w: 지도 배율", domain.ErrValidation)
	}
	return validateDays(q.From, q.To)
}

func (l *Library) ListClusters(ctx context.Context, _ string, query ClusterQuery) ([]Cluster, error) {
	if err := query.validate(); err != nil {
		return nil, err
	}
	rows, err := l.Store.ListClusters(ctx, query)
	if err != nil {
		return nil, err
	}
	clusters := make([]Cluster, 0, len(rows))
	for _, row := range rows {
		if row.ThumbURL, err = l.thumbURL(ctx, row.ThumbKey); err != nil {
			return nil, err
		}
		clusters = append(clusters, row.Cluster)
	}
	return clusters, nil
}
