package creatorpoints

import (
	"context"
	"math"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

const maxKeyLen = 128

type CashOutInput struct {
	Points         int64
	AccountID      string
	IdempotencyKey string
}

// PayoutAccount is the creator's verified payout account, or nil.
func (s *Service) PayoutAccount(ctx context.Context, userID string) (*Account, error) {
	return s.repo.Account(ctx, userID)
}

func (s *Service) CashOuts(ctx context.Context, userID string) ([]CashOut, error) {
	out, err := s.repo.CashOuts(ctx, userID)
	if out == nil {
		out = []CashOut{}
	}
	return out, err
}

func (s *Service) CashOut(ctx context.Context, userID, id string) (CashOut, error) {
	c, err := s.repo.CashOut(ctx, userID, id)
	if err == nil && c == nil {
		err = apperr.New(apperr.NotFound, "CASH_OUT_NOT_FOUND", "Cash-out request not found")
	}
	if err != nil {
		return CashOut{}, err
	}
	return *c, nil
}

// RequestCashOut debits points and records the request in one transaction under the creator's
// balance lock (contract rules 1-4). replayed is true when the idempotency key was used before: the
// first request comes back and nothing is debited again.
func (s *Service) RequestCashOut(ctx context.Context, userID string, in CashOutInput) (c CashOut, replayed bool, err error) {
	if in.Points > math.MaxInt32 {
		return CashOut{}, false, errInsufficient()
	}
	if in.AccountID == "" || in.IdempotencyKey == "" || len(in.IdempotencyKey) > maxKeyLen {
		return CashOut{}, false, apperr.Validation("accountId and idempotencyKey (1-128 characters) are required")
	}
	off, err := s.sw.Off(ctx, SwitchPayout)
	if err != nil {
		return CashOut{}, false, err
	}
	if len(off) > 0 {
		return CashOut{}, false, errPaused
	}
	err = s.repo.Locked(ctx, userID, func(st Store) error {
		if first, err := st.CashOutByKey(ctx, userID, in.IdempotencyKey); err != nil || first != nil {
			if first != nil {
				c, replayed = *first, true
			}
			return err
		}
		if in.Points < s.set.MinCashOutPoints {
			return errBelowMinimum(s.set.MinCashOutPoints)
		}
		now := s.now().UTC()
		bal, err := st.Balance(ctx, userID, now)
		if err != nil {
			return err
		}
		if in.Points > bal.Available {
			return errInsufficient()
		}
		acct, err := st.Account(ctx, userID)
		if err != nil {
			return err
		}
		if acct == nil || acct.ID != in.AccountID {
			return errNoAccount
		}
		c = CashOut{
			ID: s.id(), Points: in.Points, LAK: in.Points * s.set.LAKPerPoint, Account: *acct, Status: "requested",
			RequestedAt: now.Truncate(time.Microsecond), CheckWithinDays: s.set.PayoutDaysMax, RemainingPoints: bal.Available - in.Points,
		}
		return st.InsertCashOut(ctx, NewCashOut{CashOut: c, UserID: userID, IdempotencyKey: in.IdempotencyKey})
	})
	if err != nil {
		return CashOut{}, false, err
	}
	return c, replayed, nil
}
