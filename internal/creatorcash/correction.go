package creatorcash

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// Kinds an approved creator cash request writes (intent 0045 req. 8). hold_release is KindHoldRelease.
const (
	KindAdjustment     = "adjustment"
	KindFraudDeduction = "fraud_deduction"
)

// HoldRequestTTL is how long a hold's pending request stays live: adjust.RequestTTL (72 h), which
// this module cannot import (adjust's tests pin the two together).
const HoldRequestTTL = 72 * time.Hour

// Correction is one approved creator cash request that writes a creator_earnings row: an adjustment,
// a fraud deduction or a hold release. HoldID and HoldMonth are set for a hold release only.
type Correction struct {
	RequestID  string
	UserID     string
	Kind       string
	Amount     int64
	HoldID     int64
	HoldMonth  time.Time
	Reason     string
	ApprovedBy string
	At         time.Time
}

// CorrectionTx is the creator_earnings side of the approval transaction adjust/pgrepo owns, after
// it locked the creators row.
type CorrectionTx interface {
	// GuaranteeTopup is the creator's Founding Creator top-up T for month (0 when none); pending is
	// true while that month's guarantee line waits for a decision (0044).
	GuaranteeTopup(ctx context.Context, userID string, month time.Time) (topup int64, pending bool, err error)
	// InsertCorrection appends the row and returns its id; ErrKeyTaken when its key exists.
	InsertCorrection(ctx context.Context, c Correction, amount int64, key string) (int64, error)
}

var (
	// ErrGuaranteePending refuses a hold release while the month's guarantee line is pending.
	ErrGuaranteePending = apperr.New(apperr.Conflict, "GUARANTEE_PENDING", "this month's Founding Creator guarantee is still pending; decide it first")
	// ErrKeyTaken: the row's key exists while its request is still pending, so someone else wrote it.
	// It is a money bug (500), never a retry.
	ErrKeyTaken = errors.New("money bug: creator_earnings key already used by a row no approval wrote")
)

// CorrectionKey is the row's idempotency key: <kind>:<request id>, or hold_release:<hold id>.
func CorrectionKey(c Correction) string {
	if c.Kind == KindHoldRelease {
		return KindHoldRelease + ":" + strconv.FormatInt(c.HoldID, 10)
	}
	return c.Kind + ":" + c.RequestID
}

// NetRelease is what a release of hold h pays when the month has a guarantee top-up t (0044 req. 13):
// the top-up already paid the part of the hold it covers.
func NetRelease(h, t int64) int64 { return h - min(h, max(t, 0)) }

// ApplyCorrection writes c's row and returns its id; nil when a hold release nets to 0 (no row).
func ApplyCorrection(ctx context.Context, tx CorrectionTx, c Correction) (*int64, error) {
	amount := c.Amount
	switch c.Kind {
	case KindAdjustment, KindFraudDeduction:
	case KindHoldRelease:
		t, pending, err := tx.GuaranteeTopup(ctx, c.UserID, c.HoldMonth)
		switch {
		case err != nil:
			return nil, err
		case pending:
			return nil, ErrGuaranteePending
		}
		if amount = NetRelease(amount, t); amount == 0 {
			return nil, nil
		}
	default:
		return nil, fmt.Errorf("creator cash kind %q writes no row", c.Kind)
	}
	id, err := tx.InsertCorrection(ctx, c, amount, CorrectionKey(c))
	if err != nil {
		return nil, err
	}
	return &id, nil
}
