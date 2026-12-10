package adjust

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/creatorcash"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// Targets of an adjustment request (intent 0045 req. 8): points in a wallet, or LAK a creator is owed.
const (
	TargetWallet      = "wallet"
	TargetCreatorCash = "creator_cash"
)

// Creator cash kinds (req. 8). Every kind but CashCancelHold writes a creator_earnings row of the
// same kind on approval.
const (
	CashAdjustment     = creatorcash.KindAdjustment
	CashFraudDeduction = creatorcash.KindFraudDeduction
	CashHoldRelease    = creatorcash.KindHoldRelease
	CashCancelHold     = "cancel_hold"
)

// Targets and CashKinds are the vocabularies the migration CHECKs and the staff contract repeat.
var (
	Targets   = []string{TargetWallet, TargetCreatorCash}
	CashKinds = []string{CashAdjustment, CashFraudDeduction, CashHoldRelease, CashCancelHold}
)

// MaxCreatorAmount caps one creator cash request in LAK either way: the cap per creator per month
// (Spec A :426), so one correction never exceeds a month's legal maximum.
const MaxCreatorAmount = 2_000_000

// Hold is a creator_budget_holds row (intent 0042) as a request sees it.
type Hold struct {
	ID        int64
	Month     time.Time
	UserID    string
	AmountLAK int64
}

// CashTx is the creator cash side of the request transaction.
type CashTx interface {
	// LockKey takes a transaction advisory lock on key.
	LockKey(ctx context.Context, key string) error
	Hold(ctx context.Context, id int64) (Hold, bool, error)
	// HoldRequest is the status of the hold's approved or pending request, "" when none.
	HoldRequest(ctx context.Context, holdID int64) (string, error)
	// Status reads request id's status without locking it ("" when there is none).
	Status(ctx context.Context, id string) (string, error)
	// LockCreator ensures and locks the creator's creators row (0041's lock, always first).
	LockCreator(ctx context.Context, userID string, now time.Time) error
	// WriteCash runs creatorcash.ApplyCorrection in this transaction: the row's id, nil for none.
	WriteCash(ctx context.Context, c creatorcash.Correction) (*int64, error)
	// NeedsCorrection is true while v_creator_cash_unapproved lists creator_earnings row entryID of
	// userID: no approved request wrote it and no approved correction names it yet.
	NeedsCorrection(ctx context.Context, entryID int64, userID string) (bool, error)
}

var (
	errHoldDecided       = apperr.New(apperr.Conflict, "HOLD_DECIDED", "this hold was already released or cancelled")
	errHoldPending       = apperr.New(apperr.Conflict, "HOLD_PENDING", "this hold already has a request waiting for approval")
	errCorrectionPending = apperr.New(apperr.Conflict, "CORRECTION_PENDING", "this dispute already has a correction waiting for approval")
	errEntryCorrected    = apperr.New(apperr.Conflict, "ENTRY_CORRECTED", "another approved request already corrected this creator cash row")
	errNotCorrectable    = apperr.Validation("corrects_entry_id must name a creator cash row of this user_id that reconcile lists as unapproved")
)

// checkCash validates a creator cash request before any transaction (req. 9). Amounts of hold kinds
// are checked against the hold inside it.
func checkCash(n NewRequest) error {
	switch n.CreatorKind {
	case CashAdjustment, CashFraudDeduction:
		switch {
		case n.HoldID != nil:
			return apperr.Validation("hold_id is only for hold_release and cancel_hold")
		case n.DisputeID != "" && n.CreatorKind != CashAdjustment:
			return apperr.Validation("dispute_id is only for an adjustment")
		case n.Amount == 0:
			return apperr.Validation("amount must not be 0")
		case n.Amount > MaxCreatorAmount || n.Amount < -MaxCreatorAmount:
			return apperr.Validation("amount must be within ±2,000,000 LAK")
		case n.CreatorKind == CashFraudDeduction && n.Amount > 0:
			return apperr.Validation("a fraud deduction is negative")
		}
	case CashHoldRelease, CashCancelHold:
		switch {
		case n.HoldID == nil:
			return apperr.Validation("hold_id is required to release or cancel a hold")
		case n.DisputeID != "":
			return apperr.Validation("dispute_id is only for an adjustment")
		case n.CorrectsEntryID != nil:
			return apperr.Validation("corrects_entry_id is only for adjustment and fraud_deduction")
		}
	default:
		return apperr.Validation("creator_kind must be adjustment, fraud_deduction, hold_release or cancel_hold")
	}
	return nil
}

// requestCash records a creator cash request: always pending, for a second person (Spec :308).
// Stale requests expire first, so an expired one never blocks its dispute or hold.
func (s *Service) requestCash(ctx context.Context, n NewRequest) (Request, error) {
	if err := checkCash(n); err != nil {
		return Request{}, err
	}
	if err := s.expireStale(ctx); err != nil {
		return Request{}, err
	}
	now := s.now().UTC()
	var out Request
	err := s.repo.InTx(ctx, func(tx Tx) error {
		r := Request{UserID: n.UserID, Amount: n.Amount, Reason: strings.TrimSpace(n.Reason), RequestedBy: n.RequestedBy, RequestedAt: now,
			NeedsApproval: true, Status: StatusPending, Target: TargetCreatorCash, CreatorKind: n.CreatorKind, HoldID: n.HoldID,
			CorrectsEntryID: n.CorrectsEntryID}
		var d Dispute
		if n.DisputeID != "" {
			var err error
			if d, err = lockOpenDispute(ctx, tx, n.DisputeID); err != nil {
				return err
			}
			if d.UserID != n.UserID {
				return apperr.Validation("the dispute is for another user_id")
			}
			if err := noPendingCorrection(ctx, tx, d); err != nil {
				return err
			}
		}
		if n.CorrectsEntryID != nil {
			switch listed, err := tx.NeedsCorrection(ctx, *n.CorrectsEntryID, n.UserID); {
			case err != nil:
				return err
			case !listed:
				return errNotCorrectable
			}
		}
		if n.HoldID != nil {
			amount, err := checkHold(ctx, tx, *n.HoldID, n.UserID, n.Amount)
			if err != nil {
				return err
			}
			r.Amount = amount
		}
		r, err := tx.Insert(ctx, r)
		if err != nil {
			return err
		}
		if d.ID != "" {
			if err := tx.LinkDispute(ctx, d.ID, r.ID); err != nil {
				return err
			}
			r.DisputeID = d.ID
		}
		out = r
		return tx.Audit(ctx, actedBy(entry(r, n.RequestedBy, "adjustment.requested", r.Reason, nil, now), r, n.RequesterAppUser))
	})
	return out, err
}

// checkHold: the hold exists for userID and has no live request; the amount is the hold's whole
// amount (0 in the body means "the hold's").
func checkHold(ctx context.Context, tx Tx, holdID int64, userID string, amount int) (int, error) {
	if err := tx.LockKey(ctx, "adjust:hold:"+strconv.FormatInt(holdID, 10)); err != nil {
		return 0, err
	}
	h, ok, err := tx.Hold(ctx, holdID)
	switch {
	case err != nil:
		return 0, err
	case !ok || h.UserID != userID:
		return 0, apperr.Validation("no such hold for this user_id")
	case amount != 0 && int64(amount) != h.AmountLAK:
		return 0, apperr.Validation("amount must be the hold's whole amount_lak")
	}
	switch status, err := tx.HoldRequest(ctx, holdID); {
	case err != nil:
		return 0, err
	case status == StatusApproved:
		return 0, errHoldDecided
	case status == StatusPending:
		return 0, errHoldPending
	}
	return int(h.AmountLAK), nil
}

// approveCash is req. 10 after the creators lock and the request checks: the linked dispute, the
// creator_earnings row (none for cancel_hold), the decision, the dispute's correction and the audit.
// A correction names a row of its own user, so the creators lock also serialises two corrections
// of one row: the second sees the first approved and is refused.
func approveCash(ctx context.Context, tx Tx, r Request, approver, approverAppUser string, now time.Time) (Request, error) {
	if r.CorrectsEntryID != nil {
		switch listed, err := tx.NeedsCorrection(ctx, *r.CorrectsEntryID, r.UserID); {
		case err != nil:
			return Request{}, err
		case !listed:
			return Request{}, errEntryCorrected
		}
	}
	d, linked, err := tx.LockDisputeByRequest(ctx, r.ID)
	if err != nil {
		return Request{}, err
	}
	var entryID *int64
	if r.CreatorKind != CashCancelHold {
		c := creatorcash.Correction{RequestID: r.ID, UserID: r.UserID, Kind: r.CreatorKind, Amount: int64(r.Amount), Reason: r.Reason,
			ApprovedBy: approver, At: now}
		if r.HoldID != nil {
			h, ok, err := tx.Hold(ctx, *r.HoldID)
			if err != nil || !ok {
				return Request{}, errorsOr(err, "hold of an approved request is missing")
			}
			c.HoldID, c.HoldMonth = h.ID, h.Month
		}
		if entryID, err = tx.WriteCash(ctx, c); err != nil {
			return Request{}, err
		}
	}
	before := r
	r.Status, r.DecidedBy, r.DecidedAt, r.CreatorEntryID = StatusApproved, approver, &now, entryID
	if r, err = tx.Decide(ctx, r); err != nil {
		return Request{}, err
	}
	if err := tx.Audit(ctx, actedBy(entry(r, approver, "adjustment.approved", r.Reason, &before, now), r, approverAppUser)); err != nil {
		return Request{}, err
	}
	if !linked {
		return r, nil
	}
	r.DisputeID = d.ID
	return r, correctDispute(ctx, tx, d, r, approver, now)
}

func correctDispute(ctx context.Context, tx Tx, d Dispute, r Request, approver string, now time.Time) error {
	before := d
	payBy := PayBy(d.Month, now)
	d.Status, d.ResolvedBy, d.ResolvedAt, d.DecisionReason, d.PayBy = DisputeCorrected, approver, &now, r.Reason, &payBy
	d, err := tx.CloseDispute(ctx, d)
	if err != nil {
		return err
	}
	return tx.Audit(ctx, disputeEntry(d, approver, "creator_dispute.corrected", r.Reason, &before, now))
}

func errorsOr(err error, msg string) error {
	if err != nil {
		return err
	}
	return errors.New(msg)
}

// noPendingCorrection refuses while the dispute's current request waits for a decision.
func noPendingCorrection(ctx context.Context, tx Tx, d Dispute) error {
	if d.RequestID == "" {
		return nil
	}
	switch status, err := tx.Status(ctx, d.RequestID); {
	case err != nil:
		return err
	case status == StatusPending:
		return errCorrectionPending
	}
	return nil
}
