package ledger

import (
	"context"
	"encoding/json"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// ReviewDeletion is the data of review.deleted.
type ReviewDeletion struct {
	ReviewID string `json:"review_id"`
	UserID   string `json:"user_id"`
}

func (s *Service) prepareReviewDeleted(_ context.Context, ev Event) (applyFn, error) {
	var d ReviewDeletion
	if err := json.Unmarshal(ev.Data, &d); err != nil {
		return nil, apperr.Validation("data is not a valid review.deleted payload")
	}
	if d.ReviewID == "" || d.UserID == "" {
		return nil, apperr.Validation("data.review_id and data.user_id are required")
	}
	return func(ctx context.Context, tx Tx) (EventResult, error) { return s.applyReviewDeleted(ctx, tx, ev, d) }, nil
}

// applyReviewDeleted takes back a deleted review's points while they are still locked (Spec §3.1),
// takes a flagged review out of the queue, and records a deletion that arrives before its
// review.created. A ban, eligibility or a kill switch never stops it.
func (s *Service) applyReviewDeleted(ctx context.Context, tx Tx, ev Event, d ReviewDeletion) (EventResult, error) {
	at := ev.OccurredAt.UTC()
	day := earn.LaoDay(at)
	res := EventResult{EventID: ev.EventID, Type: ev.Type, ActionDay: day.Format(time.DateOnly)}
	if _, err := tx.LockWallet(ctx, d.UserID); err != nil {
		return res, err
	}
	r, ok, err := tx.LockReview(ctx, d.ReviewID)
	if err != nil {
		return res, err
	}
	if !ok {
		res.Outcome = OutcomeNotEarned
		tomb := Review{
			ReviewID: d.ReviewID, UserID: d.UserID, WrittenAt: at, ActionDay: day, Outcome: DecisionReviewDeleted,
			Status: ReviewDeleted, Flags: []string{}, EventID: ev.EventID,
		}
		if err := tx.InsertReview(ctx, tomb); err != nil {
			return res, err
		}
		return res, s.complete(ctx, tx, res)
	}
	if r.UserID != d.UserID {
		return res, apperr.Validation("data.review_id belongs to another user")
	}
	switch r.Status {
	case ReviewDeleted, ReviewRejected:
		res.Outcome = earn.OutcomeAlreadyProcessed
		return res, s.complete(ctx, tx, res)
	case ReviewRefused:
		res.Outcome = OutcomeNotEarned
		return res, s.complete(ctx, tx, res)
	}
	res.Outcome = OutcomeNotEarned
	if r.EntryID != nil {
		tb, err := s.takeBackReview(ctx, tx, &r, at, true, ReasonReviewDeleted)
		if err != nil {
			return res, err
		}
		res.Outcome, res.Amount, res.WrittenOff, res.EntryID = tb.outcome, tb.amount, tb.writtenOff, tb.entryID
		if tb.outcome != OutcomeNotEarned {
			res.RuleKey = earn.ReviewTakeBackRuleKey(r.ReviewID, r.UserID)
		}
	}
	r.Status = ReviewDeleted
	if err := tx.UpdateReview(ctx, r); err != nil {
		return res, err
	}
	return res, s.complete(ctx, tx, res)
}

type reviewTakeBack struct {
	outcome    string
	amount     int
	writtenOff int
	entryID    *int64
}

// takeBackReview takes back the review's earn entry once (rule_key review:{id}:take_back:{user}:1,
// shared by deletion and staff rejection), clamped at the balance with the rest written off. With
// onlyLocked (a deletion, Spec §3.1 "within [7] days") points already unlocked at `at` stay; a
// staff rejection takes them back at any time (Spec §3.1 "cheating found at any time").
func (s *Service) takeBackReview(ctx context.Context, tx Tx, r *Review, at time.Time, onlyLocked bool, reason string) (reviewTakeBack, error) {
	key := earn.ReviewTakeBackRuleKey(r.ReviewID, r.UserID)
	earned, ok, err := tx.EarnToTakeBack(ctx, earn.ReviewRuleKey(r.ReviewID, r.UserID), key)
	switch {
	case err != nil:
		return reviewTakeBack{}, err
	case !ok:
		return reviewTakeBack{outcome: OutcomeNotEarned}, nil
	case earned.TakenBack:
		return reviewTakeBack{outcome: earn.OutcomeAlreadyProcessed}, nil
	case onlyLocked && (earned.SpendableAfter == nil || !at.Before(*earned.SpendableAfter)):
		return reviewTakeBack{outcome: OutcomeUnlocked}, nil
	}
	posted, err := s.PostEntry(ctx, tx, NewEntry{
		UserID: r.UserID, Type: TypeTakeBack, Amount: -earned.Amount, RuleKey: key, ActionDay: earn.LaoDay(at),
		FundedBy: earned.FundedBy, ReversesEntryID: earned.ID, ReversesDay: earned.ActionDay, Reason: reason,
		SourceType: SourceReview, SourceID: r.ReviewID,
	})
	if err != nil {
		return reviewTakeBack{}, err
	}
	r.TakenBack, r.WrittenOff = posted.Amount, posted.WrittenOff
	tb := reviewTakeBack{outcome: OutcomeTakenBack, amount: posted.Amount, writtenOff: posted.WrittenOff}
	if posted.Entry.ID != 0 {
		tb.entryID = &posted.Entry.ID
	}
	return tb, nil
}
