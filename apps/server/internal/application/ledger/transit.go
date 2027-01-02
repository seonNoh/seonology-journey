package ledger

import "context"

func (c *Captures) ListStations(context.Context, string) ([]TransitStation, error) {
	return nil, ErrNotReady
}

func (c *Captures) PutStation(context.Context, string, TransitCode, string) (TransitStation, error) {
	return TransitStation{}, ErrNotReady
}
