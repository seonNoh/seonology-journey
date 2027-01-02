package ledger

import "context"

func (p *Plans) SaveInstallment(context.Context, string, Transaction, *Installment) (*Installment, error) {
	return nil, ErrNotReady
}
