package pgrepo_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/issue"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	ledgerpg "github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/testpg"
)

// allOn is a ledger.Switches with every switch on (00028 seeds the campaign rule off).
type allOn struct{}

func (allOn) Off(context.Context, ...string) ([]string, error) { return nil, nil }

// TestCampaignEndWaitsForAnEarnInFlight: the real EndCampaign locks the campaign, then waits on the
// sponsor slice 0 an earn holds (its gate) while that earn still has to insert its decision, whose
// foreign key locks the campaign row FOR KEY SHARE. Locking the campaign FOR UPDATE deadlocked
// them; FOR NO KEY UPDATE lets the earn finish first. Both succeed and the refund is exactly what
// is left. A third transaction holding the earn's home slice keeps the order deterministic.
func TestCampaignEndWaitsForAnEarnInFlight(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	s, sp := service(), sponsor()
	buy := request(t, s, issue.NewRequest{Kind: issue.KindIssue, AccountID: sp, Amount: 1000, RequestedBy: "bd_a"})
	if _, err := s.Approve(ctx, buy.ID, "finance_a"); err != nil {
		t.Fatal(err)
	}
	c, err := s.CreateCampaign(ctx, issue.NewCampaign{SponsorAccount: sp, Activity: "kiosk_checkin", QuotaPerUserDay: 20,
		PointsPerAction: 10, StartsAt: at, EndsAt: at.Add(time.Hour), CreatedBy: "bd_a"})
	if err != nil {
		t.Fatal(err)
	}
	u := fmt.Sprintf("u-end-race-%d", seq.Add(1))

	blocker, err := owner.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = blocker.Rollback(ctx) }()
	if _, err := blocker.Exec(ctx, `SELECT 1 FROM account_slices WHERE account_id = $1 AND slice = $2 FOR NO KEY UPDATE`, sp, ledger.HomeSlice(u)); err != nil {
		t.Fatal(err)
	}

	svc := ledger.NewService(ledgerpg.New(owner), allOn{}, earn.Default, func() time.Time { return at })
	type earned struct {
		res ledger.EventResult
		err error
	}
	earnDone := make(chan earned, 1)
	go func() {
		body := fmt.Sprintf(`{"event_id":"%s:e","type":"campaign.activity_completed","occurred_at":%q,"data":{"campaign_id":%q,"activity":"kiosk_checkin","activity_id":"chk","user_id":%q}}`,
			u, at.Format(time.RFC3339), c.ID, u)
		data := fmt.Sprintf(`{"campaign_id":%q,"activity":"kiosk_checkin","activity_id":"chk","user_id":%q}`, c.ID, u)
		res, err := svc.HandleEvent(ctx, ledger.Event{EventID: u + ":e", Type: ledger.EventCampaignActivity, OccurredAt: at, Data: []byte(data)}, []byte(body))
		earnDone <- earned{res, err}
	}()
	waitForLockWaiters(t, 1) // the earn holds its gate and waits on its home slice

	endDone := make(chan error, 1)
	var end issue.Ended
	go func() {
		var err error
		end, err = s.EndCampaign(ctx, c.ID, "bd_a", "campaign over")
		endDone <- err
	}()
	waitForLockWaiters(t, 2) // the end holds the campaign and waits on slice 0

	if err := blocker.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	e := <-earnDone
	if e.err != nil || e.res.Outcome != earn.OutcomeAwarded || e.res.Amount != 10 {
		t.Fatalf("earn = %+v %v", e.res, e.err)
	}
	if err := <-endDone; err != nil {
		t.Fatalf("end: %v", err)
	}
	if len(end.Refunds) != 1 || end.Refunds[0].Amount != -990 || balance(t, sp) != 990 {
		t.Errorf("refunds %+v, sponsor holds %d", end.Refunds, balance(t, sp))
	}
}

// waitForLockWaiters waits until n backends of this database wait on a row or transaction lock.
func waitForLockWaiters(t *testing.T, n int) {
	t.Helper()
	for range 200 {
		var waiting int
		err := owner.QueryRow(context.Background(), `SELECT count(*)::int FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting)
		if err != nil {
			t.Fatal(err)
		}
		if waiting >= n {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("fewer than %d lock waiters after 2 s", n)
}
