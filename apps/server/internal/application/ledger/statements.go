package ledger

import (
	"context"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

func (p *Plans) ListStatements(context.Context, string, StatementQuery) (ports.Page[CardStatement], error) {
	return ports.Page[CardStatement]{}, ErrNotReady
}

func (p *Plans) PatchStatement(context.Context, string, domain.ID, CardStatementPatch) (CardStatement, error) {
	return CardStatement{}, ErrNotReady
}
