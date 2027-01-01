// Package review는 사람이 확인할 영수증, 거래, 방문, 일정의 장소, 실패한 작업을 한 목록으로 모은다.
//
// 확정, 수정, 제외는 항목마다 있는 요청이 맡고 이 패키지는 조회만 한다.
package review

import (
	"context"
	"fmt"
	"slices"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/receipts"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const imageURLTTL = time.Hour

// 예약과 결제 수집은 항목을 만드는 기능이 생길 때까지 0건이다.
var kinds = []receipts.ReviewKind{receipts.ReviewReceipt, receipts.ReviewReceiptFailed, receipts.ReviewBooking,
	receipts.ReviewCapture, receipts.ReviewTransaction, receipts.ReviewVisit, receipts.ReviewCardPlace}

type Signer interface {
	PresignDownload(ctx context.Context, key string, ttl time.Duration) (ports.SignedURL, error)
}

type Service struct {
	Repository receipts.ReviewRepo
	// Storage가 nil이면 사진 주소를 비운다.
	Storage Signer
}

var _ receipts.ReviewUseCases = (*Service)(nil)

func (s *Service) ListReview(ctx context.Context, userSub string, query receipts.ReviewQuery) (receipts.ReviewPage, error) {
	if query.Kind != nil && !slices.Contains(kinds, *query.Kind) {
		return receipts.ReviewPage{}, fmt.Errorf("%w: 확인함 종류", domain.ErrValidation)
	}
	page, err := s.Repository.ReviewItems(ctx, userSub, query)
	if err != nil || s.Storage == nil {
		return page, err
	}
	for i := range page.Items {
		item := &page.Items[i]
		if item.ImageKey == nil {
			continue
		}
		signed, err := s.Storage.PresignDownload(ctx, *item.ImageKey, imageURLTTL)
		if err != nil {
			break // 사진 주소는 선택 값이다. 저장소를 쓸 수 없으면 나머지도 비워 두고 목록은 보낸다.
		}
		item.ImageURL = &signed.URL
	}
	return page, nil
}
