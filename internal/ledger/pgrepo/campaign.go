package pgrepo

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo/ledgerdb"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
)

// Campaign is a pool read: event validation before the transaction.
func (r *Repo) Campaign(ctx context.Context, id string) (ledger.Campaign, bool, error) {
	c, ok, err := campaign(ctx, r.q, id)
	return c, ok, pgutil.Busy(ctx, err)
}

func (t txRepo) Campaign(ctx context.Context, id string) (ledger.Campaign, bool, error) {
	return campaign(ctx, t.q, id)
}

func campaign(ctx context.Context, q *ledgerdb.Queries, id string) (ledger.Campaign, bool, error) {
	var uid pgtype.UUID
	if err := uid.Scan(id); err != nil {
		return ledger.Campaign{}, false, nil // not a uuid: no such campaign
	}
	row, err := q.CampaignForEarn(ctx, uid)
	if errors.Is(err, pgx.ErrNoRows) {
		return ledger.Campaign{}, false, nil
	}
	if err != nil {
		return ledger.Campaign{}, false, err
	}
	return ledger.Campaign{
		ID: row.ID.String(), SponsorAccount: row.SponsorAccount, Activity: row.Activity,
		Rule: earn.CampaignRule{
			Ended: row.Status == "ended", StartsAt: row.StartsAt.Time.UTC(), EndsAt: row.EndsAt.Time.UTC(),
			PointsPerAction: int(row.PointsPerAction.Int32), QuotaPerUserDay: int(row.QuotaPerUserDay),
		},
	}, true, nil
}

func (t txRepo) GateSponsor(ctx context.Context, account string) error {
	return t.q.GateSponsorSlices(ctx, account)
}

func (t txRepo) CampaignDecided(ctx context.Context, userID, activityID string) (bool, error) {
	return t.q.CampaignDecided(ctx, ledgerdb.CampaignDecidedParams{UserID: userID, ActivityID: activityID})
}

func (t txRepo) CampaignPaidOnDay(ctx context.Context, campaignID, userID string, day time.Time) (int, error) {
	var id pgtype.UUID
	if err := id.Scan(campaignID); err != nil {
		return 0, err
	}
	n, err := t.q.CampaignPaidOnDay(ctx, ledgerdb.CampaignPaidOnDayParams{CampaignID: id, UserID: userID, LaoDay: date(day)})
	return int(n), err
}

func (t txRepo) InsertCampaignDecision(ctx context.Context, d ledger.CampaignDecision) error {
	var id pgtype.UUID
	if err := id.Scan(d.CampaignID); err != nil {
		return err
	}
	amount, err := int4(d.Amount)
	if err != nil {
		return err
	}
	p := ledgerdb.InsertCampaignDecisionParams{UserID: d.UserID, ActivityID: d.ActivityID, CampaignID: id,
		LaoDay: date(d.LaoDay), Outcome: d.Outcome, Amount: amount, EventID: d.EventID}
	if d.EntryID != nil {
		p.EntryID = pgtype.Int8{Int64: *d.EntryID, Valid: true}
	}
	if d.Slice != nil {
		p.Slice = pgtype.Int2{Int16: int16(*d.Slice), Valid: true} //nolint:gosec // slice is 0-15 (PickSlice)
	}
	return t.q.InsertCampaignDecision(ctx, p)
}

func (t txRepo) LockSponsorSlices(ctx context.Context, account string) ([ledger.Slices]int, error) {
	var out [ledger.Slices]int
	rows, err := t.q.LockSponsorSlices(ctx, account)
	for _, r := range rows {
		out[r.Slice] = int(r.Balance)
	}
	return out, err
}

func (t txRepo) TakeSponsorSlices(ctx context.Context, account string, take [ledger.Slices]int) error {
	amounts := make([]int64, ledger.Slices)
	for i, v := range take {
		amounts[i] = int64(v)
	}
	return t.q.TakeSponsorSlices(ctx, ledgerdb.TakeSponsorSlicesParams{AccountID: account, Amounts: amounts})
}
