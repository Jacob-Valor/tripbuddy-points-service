package ledger_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
)

// fakePruner has `left` prunable payloads and records each batch call.
type fakePruner struct {
	left  int64
	calls []int
	err   error
}

func (f *fakePruner) PruneInboundPayloads(_ context.Context, _ time.Time, limit int) (int64, error) {
	f.calls = append(f.calls, limit)
	if f.err != nil {
		return 0, f.err
	}
	n := min(f.left, int64(limit))
	f.left -= n
	return n, nil
}

func TestPruneInboundPayloadsLoopsUntilShortBatch(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		left      int64
		wantCalls int
	}{{0, 1}, {3, 1}, {4, 2}, {9, 3}} {
		p := &fakePruner{left: tc.left}
		n, err := ledger.PruneInboundPayloads(ctx, p, time.Now(), 4)
		if err != nil || n != tc.left || len(p.calls) != tc.wantCalls {
			t.Errorf("left %d: pruned %d, calls %d, err %v; want %d, %d", tc.left, n, len(p.calls), err, tc.left, tc.wantCalls)
		}
	}
	boom := errors.New("boom")
	if _, err := ledger.PruneInboundPayloads(ctx, &fakePruner{err: boom}, time.Now(), 4); !errors.Is(err, boom) {
		t.Errorf("error not returned: %v", err)
	}
	if _, err := ledger.PruneInboundPayloads(ctx, &fakePruner{}, time.Now(), 0); err == nil {
		t.Error("batch 0 accepted")
	}
}
