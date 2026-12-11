package payout

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/audit"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// Hold kinds and outcomes (the creator_payout_holds CHECKs). The ban kinds come from user.banned
// through the ledger's ban port; fraud_review is placed by one staff member (spec req. 13).
const (
	HoldBanCheating = "ban_cheating"
	HoldBanTimed    = "ban_timed"
	HoldBanUnknown  = "ban_unknown"
	HoldFraudReview = "fraud_review"

	HoldReleased  = "released"
	HoldCancelled = "cancelled"
)

var (
	HoldKinds    = []string{HoldBanCheating, HoldBanTimed, HoldBanUnknown, HoldFraudReview}
	HoldOutcomes = []string{HoldReleased, HoldCancelled}
)

// banHoldKinds maps user.banned's kind (proposal 7: the backend's names) to the hold it opens. A ban
// without a kind is held like a cheating ban (spec req. 15): no cash leaves until a person decides.
var banHoldKinds = map[string]string{"": HoldBanUnknown, "cheating": HoldBanCheating, "timed": HoldBanTimed}

// BanHold is the hold a ban opens or moves to: a timed ban keeps its end; a cheating or unknown ban
// is due for review reviewDays after the ban (CREATOR_BAN_HOLD_DAYS). Nothing moves on that day.
func BanHold(kind string, until *time.Time, bannedAt time.Time, reviewDays int) (Hold, error) {
	k, ok := banHoldKinds[kind]
	if !ok {
		return Hold{}, fmt.Errorf("payout: unknown ban kind %q", kind)
	}
	h := Hold{Kind: k}
	if k == HoldBanTimed {
		h.EndsAt = until
	} else {
		h.ReviewDueAt = new(bannedAt.UTC().AddDate(0, 0, reviewDays))
	}
	return h, nil
}

// Hold is one creator_payout_holds row. An open hold (Outcome nil) keeps the creator out of new
// lines, exports and the plain record. ReviewDue is computed on read.
type Hold struct {
	ID            string     `json:"id"`
	UserID        string     `json:"user_id"`
	Kind          string     `json:"kind"`
	Reason        *string    `json:"reason"`
	EventID       *string    `json:"event_id"`
	PlacedBy      string     `json:"placed_by"`
	PlacedAt      time.Time  `json:"placed_at"`
	EndsAt        *time.Time `json:"ends_at"`
	ReviewDueAt   *time.Time `json:"review_due_at"`
	ReviewDue     bool       `json:"review_due"`
	ReleasedBy    *string    `json:"released_by"`
	ReleasedAt    *time.Time `json:"released_at"`
	ReleaseReason *string    `json:"release_reason"`
	Outcome       *string    `json:"outcome"`
	RequestID     *string    `json:"request_id"`
}

func (h Hold) at(now time.Time) Hold {
	h.ReviewDue = h.ReviewDueAt != nil && !now.Before(*h.ReviewDueAt)
	return h
}

// Release is a staff release of a hold: released lets the creator join the next batch; cancelled
// names the approved intent 0045 fraud_deduction request that confirmed the fraud.
type Release struct {
	HoldID    string
	Outcome   string
	Reason    string
	RequestID string
	Actor     string
}

// Waiting is the creators the identity check keeps out of every batch (spec req. 4.1), with what
// they are owed for the latest closed month, largest first. Month is nil while no month is closed.
type Waiting struct {
	Month    *string          `json:"period_month"`
	TotalLAK int64            `json:"total_lak"`
	Creators []WaitingCreator `json:"creators"`
}

type WaitingCreator struct {
	UserID  string `json:"user_id"`
	OwedLAK int64  `json:"owed_lak"`
	// OwedSince is the Lao date (YYYY-MM-DD) of the oldest row after the creator's last payout.
	OwedSince *string `json:"owed_since"`
}

// HeldList is GET …/payouts/holds: the open holds, oldest first, and the waiting list.
type HeldList struct {
	Holds   []Hold  `json:"holds"`
	Waiting Waiting `json:"waiting"`
}

var (
	errHoldNotFound      = apperr.New(apperr.NotFound, "NOT_FOUND", "payout hold not found")
	errCreatorNotFound   = apperr.New(apperr.NotFound, "CREATOR_NOT_FOUND", "this user has no creator row and no creator cash")
	errHoldReleased      = apperr.New(apperr.Conflict, "HOLD_RELEASED", "this hold was already released")
	errDeductionRequired = apperr.New(apperr.Conflict, "DEDUCTION_NOT_APPROVED", "request_id is not an approved creator cash fraud_deduction for this creator")
	errUserRequired      = apperr.Validation("user_id is required")
	errOutcome           = apperr.Validation("outcome must be released or cancelled")
	errRequestID         = apperr.Validation("request_id is required for outcome cancelled and not allowed for released")
)

// Holds is the held list: open holds with "review due", and the waiting list read the way the build
// reads its candidates.
func (s *Service) Holds(ctx context.Context) (HeldList, error) {
	now := s.now().UTC()
	out := HeldList{Holds: []Hold{}, Waiting: Waiting{Creators: []WaitingCreator{}}}
	err := s.repo.InTx(ctx, func(tx Tx) error {
		holds, err := tx.OpenHolds(ctx)
		if err != nil {
			return err
		}
		for _, h := range holds {
			out.Holds = append(out.Holds, h.at(now))
		}
		m, ok, err := tx.LatestClosedMonth(ctx)
		if err != nil || !ok {
			return err
		}
		ids, err := tx.Candidates(ctx, KindMonthly, m)
		if err != nil {
			return err
		}
		facts, err := tx.Facts(ctx, ids, m, now, s.settings.DeletionGrace)
		if err != nil {
			return err
		}
		out.Waiting = s.settings.waiting(m, facts, now)
		return nil
	})
	return out, err
}

// waiting keeps the creators the build leaves out as not_payout_ready who are owed cash for m.
func (s Settings) waiting(m time.Time, facts []Facts, now time.Time) Waiting {
	w := Waiting{Month: new(FormatMonth(m)), Creators: []WaitingCreator{}}
	for _, f := range facts {
		reason, c := s.gate(KindMonthly, m, f, now)
		if reason != ReasonNotPayoutReady || c.owed <= 0 {
			continue
		}
		wc := WaitingCreator{UserID: f.UserID, OwedLAK: c.owed}
		if f.OwedSince != nil {
			wc.OwedSince = new(f.OwedSince.Format(time.DateOnly))
		}
		w.Creators = append(w.Creators, wc)
		w.TotalLAK += c.owed
	}
	slices.SortStableFunc(w.Creators, func(a, b WaitingCreator) int { return cmp.Compare(b.OwedLAK, a.OwedLAK) })
	return w
}

// PlaceHold opens a fraud_review hold (spec req. 13): one staff member, no money moves. The
// creator's open lines are cancelled by the next build, approve, export or record that meets them.
func (s *Service) PlaceHold(ctx context.Context, userID, reason, actor string) (Hold, error) {
	if userID == "" {
		return Hold{}, errUserRequired
	}
	if err := audit.ValidReason(reason); err != nil {
		return Hold{}, err
	}
	if strings.TrimSpace(actor) == "" {
		return Hold{}, errActorRequired
	}
	reason = strings.TrimSpace(reason)
	now := s.now().UTC()
	var out Hold
	err := s.repo.InTx(ctx, func(tx Tx) error {
		if err := tx.LockCreators(ctx, []string{userID}); err != nil {
			return err
		}
		known, err := tx.KnownCreator(ctx, userID)
		if err != nil {
			return err
		}
		if !known {
			return errCreatorNotFound
		}
		if out, err = tx.InsertHold(ctx, Hold{UserID: userID, Kind: HoldFraudReview, Reason: &reason, PlacedBy: actor, PlacedAt: now}); err != nil {
			return err
		}
		out = out.at(now)
		return tx.Audit(ctx, holdEntry(out, actor, "payout_hold.placed", reason, nil, now))
	})
	return out, err
}

// ReleaseHold ends an open hold of any kind. Cancelled needs an approved fraud_deduction of the
// same creator: that approval is the confirmation (Spec:194).
func (s *Service) ReleaseHold(ctx context.Context, r Release) (Hold, error) {
	if !slices.Contains(HoldOutcomes, r.Outcome) {
		return Hold{}, errOutcome
	}
	if (r.Outcome == HoldCancelled) == (r.RequestID == "") {
		return Hold{}, errRequestID
	}
	if err := audit.ValidReason(r.Reason); err != nil {
		return Hold{}, err
	}
	if strings.TrimSpace(r.Actor) == "" {
		return Hold{}, errActorRequired
	}
	reason := strings.TrimSpace(r.Reason)
	now := s.now().UTC()
	var out Hold
	err := s.repo.InTx(ctx, func(tx Tx) error {
		// The hold's user never changes, so the unlocked read names the creators row to lock first.
		h, ok, err := tx.Hold(ctx, r.HoldID)
		if err != nil {
			return err
		}
		if !ok {
			return errHoldNotFound
		}
		if err := tx.LockCreators(ctx, []string{h.UserID}); err != nil {
			return err
		}
		if h, _, err = tx.LockHold(ctx, r.HoldID); err != nil {
			return err
		}
		if h.Outcome != nil {
			return errHoldReleased
		}
		before := h.at(now)
		if r.Outcome == HoldCancelled {
			approved, err := tx.ApprovedFraudDeduction(ctx, r.RequestID, h.UserID)
			if err != nil {
				return err
			}
			if !approved {
				return errDeductionRequired
			}
			h.RequestID = &r.RequestID
		}
		h.Outcome, h.ReleasedBy, h.ReleasedAt, h.ReleaseReason = &r.Outcome, &r.Actor, &now, &reason
		if out, err = tx.ReleaseHold(ctx, h); err != nil {
			return err
		}
		out = out.at(now)
		return tx.Audit(ctx, holdEntry(out, r.Actor, "payout_hold.released", reason, &before, now))
	})
	return out, err
}

func holdEntry(h Hold, actor, action, reason string, before *Hold, at time.Time) audit.Entry {
	e := audit.Entry{Actor: actor, Action: action, SubjectType: "payout_hold", SubjectID: h.ID, Reason: reason, After: h, At: at}
	if before != nil {
		e.Before = *before
	}
	return e
}
