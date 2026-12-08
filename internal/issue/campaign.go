package issue

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/audit"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// Campaign statuses (the campaigns.status CHECK).
const (
	CampaignActive = "active"
	CampaignEnded  = "ended"

	campaignSubject = "campaign"
)

var CampaignStatuses = []string{CampaignActive, CampaignEnded}

// MaxQuotaPerUserDay caps a campaign's points per user per Lao day: the daily earn cap of the
// counting categories is [150] (Business §3), a sponsor quota far above it is a typo.
const MaxQuotaPerUserDay = 10_000

// activityRe is the campaigns.activity CHECK.
var activityRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// Campaign pays users from one sponsor account for one activity, at most QuotaPerUserDay points per
// user per Lao day (the campaign earn that pays it is a later producer). Ending it asks for the
// refund of what the sponsor account still holds (RefundID).
type Campaign struct {
	ID              string     `json:"id"`
	SponsorAccount  string     `json:"sponsor_account"`
	Activity        string     `json:"activity"`
	QuotaPerUserDay int        `json:"quota_per_user_day"`
	StartsAt        time.Time  `json:"starts_at"`
	EndsAt          time.Time  `json:"ends_at"`
	Status          string     `json:"status"`
	CreatedBy       string     `json:"created_by"`
	CreatedAt       time.Time  `json:"created_at"`
	EndedBy         string     `json:"ended_by,omitempty"`
	EndedAt         *time.Time `json:"ended_at,omitempty"`
	EndReason       string     `json:"end_reason,omitempty"`
	RefundID        string     `json:"refund_id,omitempty"`
}

type NewCampaign struct {
	SponsorAccount  string
	Activity        string
	QuotaPerUserDay int
	StartsAt        time.Time
	EndsAt          time.Time
	CreatedBy       string
}

// Ended is what ending a campaign did: the campaign as stored and the refund request it made (nil
// when the sponsor account held nothing).
type Ended struct {
	Campaign Campaign `json:"campaign"`
	Refund   *Request `json:"refund"`
}

// CampaignTx is the part of a transaction the campaigns need, next to Tx (one transaction for the
// campaign row, the refund request and their audit rows).
type CampaignTx interface {
	// InsertCampaign answers ErrCampaignRunning when the sponsor account has an active campaign,
	// and a validation error when the sponsor account does not exist.
	InsertCampaign(ctx context.Context, c Campaign) (Campaign, error)
	LockCampaign(ctx context.Context, id string) (Campaign, bool, error)
	EndCampaign(ctx context.Context, c Campaign) (Campaign, error)
	// Balance locks account's slices and returns what they hold.
	Balance(ctx context.Context, account string) (int, error)
}

var (
	// ErrCampaignRunning: one active campaign per sponsor account, so its end refunds exactly its
	// unused points (intent 0030 open question).
	ErrCampaignRunning = apperr.New(apperr.Conflict, "CAMPAIGN_RUNNING", "this sponsor account already has an active campaign")
	errCampaignEnded   = apperr.New(apperr.Conflict, "CAMPAIGN_ENDED", "this campaign has already ended")
	errNoCampaign      = apperr.New(apperr.NotFound, "NOT_FOUND", "campaign not found")
)

// CreateCampaign records an active campaign for a sponsor account that exists (it is added by the
// first purchase request).
func (s *Service) CreateCampaign(ctx context.Context, n NewCampaign) (Campaign, error) {
	acct, err := ledger.ParseAccount(n.SponsorAccount)
	switch {
	case err != nil || acct.Kind != ledger.KindSponsor:
		return Campaign{}, apperr.Validation("sponsor_account must be a sponsor:{sid} account")
	case !activityRe.MatchString(n.Activity):
		return Campaign{}, apperr.Validation("activity must be lower-case letters, digits and _ (1-64), starting with a letter")
	case n.QuotaPerUserDay <= 0 || n.QuotaPerUserDay > MaxQuotaPerUserDay:
		return Campaign{}, apperr.Validation(fmt.Sprintf("quota_per_user_day must be from 1 to %d", MaxQuotaPerUserDay))
	case n.StartsAt.IsZero() || !n.EndsAt.After(n.StartsAt):
		return Campaign{}, apperr.Validation("ends_at must be after starts_at")
	case n.CreatedBy == "":
		return Campaign{}, apperr.Validation("creator is required")
	}
	now := s.now().UTC()
	c := Campaign{SponsorAccount: acct.String(), Activity: n.Activity, QuotaPerUserDay: n.QuotaPerUserDay,
		StartsAt: n.StartsAt.UTC(), EndsAt: n.EndsAt.UTC(), Status: CampaignActive, CreatedBy: n.CreatedBy, CreatedAt: now}
	var out Campaign
	err = s.repo.InTx(ctx, func(tx Tx) error {
		var err error
		if out, err = tx.InsertCampaign(ctx, c); err != nil {
			return err
		}
		return tx.Audit(ctx, campaignEntry(out, out.CreatedBy, "campaign.created", "campaign "+out.Activity+" created", nil, now))
	})
	return out, err
}

// EndCampaign ends an active campaign and, when its sponsor account still holds points, records a
// pending refund of exactly that balance, requested by the actor: a second person approves it
// like any refund, so the LAK goes back only then.
func (s *Service) EndCampaign(ctx context.Context, id, actor, reason string) (Ended, error) {
	if err := audit.ValidReason(reason); err != nil {
		return Ended{}, err
	}
	if actor == "" {
		return Ended{}, errApproverRequired
	}
	reason = strings.TrimSpace(reason)
	now := s.now().UTC()
	var out Ended
	err := s.repo.InTx(ctx, func(tx Tx) error {
		c, ok, err := tx.LockCampaign(ctx, id)
		switch {
		case err != nil:
			return err
		case !ok:
			return errNoCampaign
		case c.Status != CampaignActive:
			return errCampaignEnded
		}
		unused, err := tx.Balance(ctx, c.SponsorAccount)
		if err != nil {
			return err
		}
		before := c
		c.Status, c.EndedBy, c.EndedAt, c.EndReason = CampaignEnded, actor, &now, reason
		if unused > 0 {
			r, err := Prepare(NewRequest{Kind: KindRefund, AccountID: c.SponsorAccount, Amount: unused,
				Reason: "campaign " + c.ID + " ended: " + reason, RequestedBy: actor})
			if err != nil {
				return err
			}
			r.CreatedAt = now
			if r, err = tx.Insert(ctx, r); err != nil {
				return err
			}
			if err := tx.Audit(ctx, entry(r, actor, "issue.requested", r.Reason, nil, now)); err != nil {
				return err
			}
			out.Refund, c.RefundID = &r, r.ID
		}
		if out.Campaign, err = tx.EndCampaign(ctx, c); err != nil {
			return err
		}
		return tx.Audit(ctx, campaignEntry(out.Campaign, actor, "campaign.ended", reason, &before, now))
	})
	if err != nil {
		return Ended{}, err
	}
	return out, nil
}

// Campaigns lists campaigns newest first, optionally of one status.
func (s *Service) Campaigns(ctx context.Context, status string) ([]Campaign, error) {
	return s.repo.Campaigns(ctx, status, MaxListLimit)
}

func campaignEntry(c Campaign, actor, action, reason string, before *Campaign, at time.Time) audit.Entry {
	e := audit.Entry{Actor: actor, Action: action, SubjectType: campaignSubject, SubjectID: c.ID, Reason: reason, After: c, At: at}
	if before != nil {
		e.Before = *before
	}
	return e
}
