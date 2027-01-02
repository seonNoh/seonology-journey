package ledger

import (
	"context"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

func (c *Captures) PreviewCaptures(context.Context, string, []NewCapture) ([]CapturePreview, error) {
	return nil, ErrNotReady
}

func (c *Captures) MatchCapture(context.Context, string, domain.ID) error { return ErrNotReady }

// TransactionSaved는 금액이 같은 대기 결제의 CaptureMatchJob을 등록한다. Service.TransactionSaved에 넣는다.
func (c *Captures) TransactionSaved(context.Context, string, Transaction) error { return nil }
