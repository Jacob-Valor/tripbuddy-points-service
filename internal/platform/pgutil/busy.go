package pgutil

import (
	"context"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// Busy turns a retryable database error into apperr.Busy (503 at the edge) and leaves any other
// error as it is. Every adapter wraps its errors through it, so a lock timeout is never a 500.
func Busy(ctx context.Context, err error) error {
	if Retryable(ctx, err) {
		return apperr.NewBusy(err)
	}
	return err
}
