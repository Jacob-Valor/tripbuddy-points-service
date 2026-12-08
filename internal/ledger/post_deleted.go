package ledger

import (
	"context"
	"encoding/json"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// Outcomes of post.deleted (intent 0032); a second delivery under another event_id answers
// earn.OutcomeAlreadyProcessed.
const (
	OutcomeTakenBack = "taken_back" // the post's points taken back (clamped at 0, the rest written off)
	OutcomeNotEarned = "not_earned" // the post has no earn entry: nothing to take back
	OutcomeUnlocked  = "unlocked"   // deleted after its points unlocked: they stay (Spec §3.1)

	// DecisionDeleted is the post_decisions outcome of a post deleted before its post.created was
	// processed: the late post.created then earns nothing (already_processed).
	DecisionDeleted = "post_deleted"

	ReasonPostDeleted = "PostDeleted"
)

// PostDeleted is the data of post.deleted.
type PostDeleted struct {
	PostID string `json:"post_id"`
	UserID string `json:"user_id"`
}

func (s *Service) preparePostDeleted(_ context.Context, ev Event) (applyFn, error) {
	var p PostDeleted
	if err := json.Unmarshal(ev.Data, &p); err != nil {
		return nil, apperr.Validation("data is not a valid post.deleted payload")
	}
	if p.PostID == "" || p.UserID == "" {
		return nil, apperr.Validation("data.post_id and data.user_id are required")
	}
	return func(ctx context.Context, tx Tx) (EventResult, error) { return s.applyPostDeleted(ctx, tx, ev, p) }, nil
}

// applyPostDeleted takes back the post's earn entry when the post was deleted while its points
// were still locked (Spec §3.1, Business §3 take-backs). Neither a kill switch, a ban nor earn
// eligibility stops it: those refuse earning, and a take-back only removes what was earned.
func (s *Service) applyPostDeleted(ctx context.Context, tx Tx, ev Event, p PostDeleted) (EventResult, error) {
	day := earn.LaoDay(ev.OccurredAt.UTC())
	res := EventResult{EventID: ev.EventID, Type: ev.Type, ActionDay: day.Format(time.DateOnly)}
	key := earn.PostTakeBackRuleKey(p.PostID, p.UserID)

	// Under the wallet lock, as applyPost: a post.created of the same post in flight is either
	// committed before this reads, or waits and then sees the decision recorded below.
	if _, err := tx.LockWallet(ctx, p.UserID); err != nil {
		return res, err
	}
	earned, ok, err := tx.EarnToTakeBack(ctx, earn.PostRuleKey(p.PostID, p.UserID), key)
	if err != nil {
		return res, err
	}
	switch {
	case !ok:
		res.Outcome = OutcomeNotEarned
		return res, s.decideDeleted(ctx, tx, ev, p, day, res)
	case earned.TakenBack:
		res.Outcome, res.RuleKey = earn.OutcomeAlreadyProcessed, key
		return res, s.complete(ctx, tx, res)
	case earned.SpendableAfter == nil || !ev.OccurredAt.Before(*earned.SpendableAfter):
		res.Outcome = OutcomeUnlocked
		return res, s.complete(ctx, tx, res)
	}

	// The entry's own funder and day: the shadow (switch on) takes it from that (funder, day)
	// account first. A retry cannot reach here: EarnToTakeBack has seen this rule_key's entry or
	// write-off under the same wallet lock.
	posted, err := s.PostEntry(ctx, tx, NewEntry{
		UserID: p.UserID, Type: TypeTakeBack, Amount: -earned.Amount, RuleKey: key, ActionDay: day,
		FundedBy: earned.FundedBy, ReversesEntryID: earned.ID, ReversesDay: earned.ActionDay, Reason: ReasonPostDeleted,
		SourceType: SourcePost, SourceID: p.PostID,
	})
	if err != nil {
		return res, err
	}
	res.Outcome, res.RuleKey, res.Amount, res.WrittenOff = OutcomeTakenBack, key, posted.Amount, posted.WrittenOff
	if posted.Entry.ID != 0 {
		res.EntryID = &posted.Entry.ID
	}
	return res, s.complete(ctx, tx, res)
}

// decideDeleted records a post deleted before its post.created was processed (the relay does not
// keep order), so the late post.created gets already_processed instead of paying a deleted post.
func (s *Service) decideDeleted(ctx context.Context, tx Tx, ev Event, p PostDeleted, day time.Time, res EventResult) error {
	decided, err := tx.PostDecidedBefore(ctx, p.UserID, p.PostID)
	if err != nil {
		return err
	}
	if !decided {
		err := tx.RecordPostDecision(ctx, PostDecision{
			UserID: p.UserID, PostID: p.PostID, ActionDay: day, Qualified: false, Outcome: DecisionDeleted, EventID: ev.EventID,
		})
		if err != nil {
			return err
		}
	}
	return s.complete(ctx, tx, res)
}
