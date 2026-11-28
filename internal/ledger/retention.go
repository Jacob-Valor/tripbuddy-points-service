package ledger

import (
	"context"
	"errors"
	"time"
)

// PayloadPruner drops raw inbound event bodies; internal/ledger/pgrepo implements it.
type PayloadPruner interface {
	// PruneInboundPayloads nulls the payload of up to limit events received before cutoff, in one
	// short transaction, and returns how many it changed.
	PruneInboundPayloads(ctx context.Context, before time.Time, limit int) (int64, error)
}

// PruneBatch keeps each retention transaction short: row locks on inbound_events are held only for
// one batch, so a duplicate delivery waits at most that long.
const PruneBatch = 5000

// PruneInboundPayloads nulls the raw payload of every inbound event received before cutoff, batch
// by batch until none is left (draft 16 review #1, #6). Dedupe replay needs only result and
// payload_sha256, which stay. Running it again changes nothing.
func PruneInboundPayloads(ctx context.Context, p PayloadPruner, cutoff time.Time, batch int) (int64, error) {
	if batch <= 0 {
		return 0, errors.New("ledger: prune batch must be > 0")
	}
	var total int64
	for {
		n, err := p.PruneInboundPayloads(ctx, cutoff, batch)
		total += n
		if err != nil {
			return total, err
		}
		if n < int64(batch) {
			return total, nil
		}
	}
}
