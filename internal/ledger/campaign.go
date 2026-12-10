package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

const (
	// EventCampaignActivity: a user completed one sponsor activity (intent 0037).
	EventCampaignActivity = "campaign.activity_completed"
	SourceCampaign        = "campaign"
	ReasonCampaign        = "Sponsor campaign"
)

// Campaign is what an earn reads of a campaign row (the issue module owns campaigns; the ledger
// reads them through its own query).
type Campaign struct {
	ID             string
	SponsorAccount string // sponsor:{sid}, also the entries' funded_by
	Activity       string
	Rule           earn.CampaignRule // PointsPerAction 0: made before intent 0037, cannot pay
}

// CampaignDecision is one campaign_decisions row: the decided outcome of one action of one user.
type CampaignDecision struct {
	UserID     string
	ActivityID string
	CampaignID string
	LaoDay     time.Time
	Outcome    string
	Amount     int
	EntryID    *int64
	Slice      *int // the one slice drawn; nil when none or several
	EventID    string
}

// CampaignTx is the part of the event transaction a campaign earn needs, next to FunderTx's
// BudgetSlices and DrawSlice (which read and draw any account's slices).
type CampaignTx interface {
	// GateSponsor holds the sponsor account against a campaign end until commit (see the query).
	GateSponsor(ctx context.Context, account string) error
	Campaign(ctx context.Context, id string) (Campaign, bool, error)
	CampaignDecided(ctx context.Context, userID, activityID string) (bool, error)
	// CampaignPaidOnDay is what the user received from the campaign on that Lao day.
	CampaignPaidOnDay(ctx context.Context, campaignID, userID string, day time.Time) (int, error)
	InsertCampaignDecision(ctx context.Context, d CampaignDecision) error
	// LockSponsorSlices locks every slice of the account in slice order and returns the balances.
	LockSponsorSlices(ctx context.Context, account string) ([Slices]int, error)
	// TakeSponsorSlices takes take[i] from slice i; the caller holds the locks.
	TakeSponsorSlices(ctx context.Context, account string, take [Slices]int) error
}

// campaignPauseKeys are the switches that pause a campaign's earns: the rule, the play category
// and the sponsor's games (one active campaign per sponsor account, so it is the campaign's).
func campaignPauseKeys(sponsorAccount string) []string {
	return []string{earn.RuleSwitchKey(earn.RuleSponsorActivity), earn.CategorySwitchKey(earn.CategoryPlay),
		"game.sponsor." + strings.TrimPrefix(sponsorAccount, sponsorPrefix)}
}

func (s *Service) prepareCampaign(ctx context.Context, ev Event) (applyFn, error) {
	var a earn.CampaignActivity
	if err := json.Unmarshal(ev.Data, &a); err != nil {
		return nil, apperr.Validation("data is not a valid campaign.activity_completed payload")
	}
	if a.CampaignID == "" || a.Activity == "" || a.ActivityID == "" || a.UserID == "" {
		return nil, apperr.Validation("data.campaign_id, data.activity, data.activity_id and data.user_id are required")
	}
	if len(a.ActivityID) > MaxIDLen || len(a.PhoneID) > MaxIDLen || len(a.DeviceID) > MaxIDLen {
		return nil, apperr.Validation(fmt.Sprintf("data.activity_id, data.phone_id and data.device_id must be at most %d bytes", MaxIDLen))
	}
	// Configuration bugs, not user outcomes: nothing is stored, the relay dead-letters the event.
	c, ok, err := s.repo.Campaign(ctx, a.CampaignID)
	switch {
	case err != nil:
		return nil, err
	case !ok:
		return nil, apperr.Validation("data.campaign_id is not a known campaign")
	case c.Activity != a.Activity:
		return nil, apperr.Validation("data.activity is not the campaign's activity")
	case c.Rule.PointsPerAction <= 0:
		return nil, apperr.Validation("the campaign has no points_per_action (made before campaign earns)")
	}
	// Read before the transaction: a switch applies to events received after its change commits.
	off, err := s.switches.Off(ctx, campaignPauseKeys(c.SponsorAccount)...)
	if err != nil {
		return nil, err
	}
	paused := len(off) > 0
	return func(ctx context.Context, tx Tx) (EventResult, error) {
		return s.applyCampaign(ctx, tx, ev, a, c, paused)
	}, nil
}

// applyCampaign decides one completed action (intent 0037 req. 3): every outcome but a duplicate
// action is stored as its decision, so the action is never paid later. An award draws the amount
// from the sponsor's slices first (the hard stop, whatever the funder shadow says), then books the
// entry, the wallet and the shadow, all in this transaction.
func (s *Service) applyCampaign(ctx context.Context, tx Tx, ev Event, a earn.CampaignActivity, c Campaign, paused bool) (EventResult, error) {
	occurred := ev.OccurredAt.UTC()
	day := earn.LaoDay(occurred)
	res := EventResult{EventID: ev.EventID, Type: ev.Type, ActionDay: day.Format(time.DateOnly), RuleKey: earn.CampaignRuleKey(a.ActivityID, a.UserID)}

	// Serialises this user's writes, so the quota sum below cannot race.
	w, err := tx.LockWallet(ctx, a.UserID)
	if err != nil {
		return res, err
	}
	now := s.now().UTC() // after the lock: see applyPost

	decided, err := tx.CampaignDecided(ctx, a.UserID, a.ActivityID)
	if err != nil {
		return res, err
	}
	if decided {
		res.Outcome = earn.OutcomeAlreadyProcessed
		return res, s.complete(ctx, tx, res)
	}
	d := CampaignDecision{UserID: a.UserID, ActivityID: a.ActivityID, CampaignID: c.ID, LaoDay: day, EventID: ev.EventID}
	decide := func(outcome string) (EventResult, error) {
		res.Outcome, d.Outcome = outcome, outcome
		if err := tx.InsertCampaignDecision(ctx, d); err != nil {
			return res, err
		}
		return res, s.complete(ctx, tx, res)
	}

	// Sponsor games are 18+ (Spec §3.3).
	refused, err := s.EarnRefusal(ctx, tx, EarnCheck{UserID: a.UserID, Paused: paused, Day: day, MinAge: earn.AgeAdult, Wallet: w, Now: now})
	if err != nil {
		return res, err
	}
	if refused != "" {
		return decide(refused)
	}
	if err := tx.GateSponsor(ctx, c.SponsorAccount); err != nil {
		return res, err
	}
	// Read again after the gate: an end that committed before it is seen here.
	c, ok, err := tx.Campaign(ctx, c.ID)
	if err != nil {
		return res, err
	}
	if !ok {
		return res, fmt.Errorf("campaign %s vanished", d.CampaignID)
	}
	paid, err := tx.CampaignPaidOnDay(ctx, c.ID, a.UserID, day)
	if err != nil {
		return res, err
	}
	dec := earn.DecideCampaign(c.Rule, occurred, paid)
	if dec.Outcome != earn.OutcomeAwarded {
		return decide(dec.Outcome)
	}
	slice, drawn, err := drawSponsor(ctx, tx, c.SponsorAccount, a.UserID, dec.Amount)
	if err != nil {
		return res, err
	}
	if !drawn {
		return decide(earn.OutcomeSponsorEmpty)
	}

	e := NewEntry{
		UserID: a.UserID, Type: TypeEarn, Category: earn.CategoryPlay, Amount: dec.Amount, RuleKey: res.RuleKey,
		ActionDay: day, FundedBy: c.SponsorAccount, Reason: ReasonCampaign, SourceType: SourceCampaign,
		SourceID: a.ActivityID, CreatedAt: now, PhoneID: a.PhoneID, DeviceID: a.DeviceID,
	}
	entry, inserted, err := tx.InsertEntry(ctx, e)
	if err != nil {
		return res, err
	}
	if !inserted { // the rule_key is per (activity, user), as the decision's key checked above
		return res, fmt.Errorf("campaign entry %s exists without its decision", res.RuleKey)
	}
	if err := tx.ApplyToWallet(ctx, a.UserID, dec.Amount, activityAt(TypeEarn, dec.Amount, now)); err != nil {
		return res, err
	}
	if err := applyShadow(ctx, tx, w.Balance, e, entry.ID); err != nil {
		return res, err
	}
	res.Amount, res.EntryID = dec.Amount, &entry.ID
	d.Amount, d.EntryID, d.Slice = dec.Amount, &entry.ID, slice
	return decide(earn.OutcomeAwarded)
}

// drawSponsor takes amount from the sponsor account (intent 0037 req. 5): from one slice, picked
// from the user's home slice (re-picked when another earn emptied it first); when no single slice
// holds it, from all slices together, fullest first, under their locks. false: the slices together
// hold less, nothing moves (no partial pay). slice is nil when several slices paid.
func drawSponsor(ctx context.Context, tx Tx, account, userID string, amount int) (slice *int, drawn bool, err error) {
	for range Slices {
		balances, err := tx.BudgetSlices(ctx, account)
		if err != nil {
			return nil, false, err
		}
		s, err := PickSlice(userID, balances, amount)
		if errors.Is(err, ErrNoSlice) {
			break
		}
		if err != nil {
			return nil, false, err
		}
		ok, err := tx.DrawSlice(ctx, account, s, amount)
		if err != nil || ok {
			return &s, ok, err
		}
	}
	balances, err := tx.LockSponsorSlices(ctx, account)
	if err != nil {
		return nil, false, err
	}
	take, err := TakeSlices(balances, amount)
	if errors.Is(err, ErrSlicesShort) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return nil, true, tx.TakeSponsorSlices(ctx, account, take)
}
