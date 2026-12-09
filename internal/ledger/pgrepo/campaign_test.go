package pgrepo_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
)

// ruleOn turns a rule seeded off (earn.rule.sponsor_activity by 00028, earn.rule.review by 00054,
// earn.rule.streak by 00056)
// on for the test and off again after it, as the migration left it.
func ruleOn(t *testing.T, rule string) {
	t.Helper()
	key := earn.RuleSwitchKey(rule)
	set := func(off bool) error {
		_, err := pool.Exec(context.Background(), `UPDATE kill_switches SET off = $1 WHERE key = $2`, off, key)
		return err
	}
	if err := set(false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := set(true); err != nil {
			t.Error(err)
		}
	})
}

// newCampaign creates a sponsor account unique to the test holding balance points (spread over its
// 16 slices, as an approved purchase) and its active campaign paying 10 per kiosk check-in, at most 25 per user per Lao day,
// open around at. It returns the campaign id and the sponsor account.
func newCampaign(t *testing.T, balance int, at time.Time) (string, string) {
	t.Helper()
	ctx := context.Background()
	account := "sponsor:s" + strconv.FormatInt(time.Now().UnixNano(), 36)
	if _, err := pool.Exec(ctx, `INSERT INTO point_accounts (id, kind, unit) VALUES ($1, 'sponsor', 'points')`, account); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO issue_log (kind, account_id, amount, lak_paid, reason, requested_by, created_at, status, decided_by, decided_at)
		VALUES ('issue', $1, $2::int, $2::int * 12::bigint, 'sponsor purchase', 'bd_a', now(), 'approved', 'finance_b', now())`, account, balance); err != nil {
		t.Fatal(err)
	}
	spread := ledger.Spread(balance)
	amounts := make([]int64, ledger.Slices)
	for i, v := range spread {
		amounts[i] = int64(v)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO account_slices (account_id, slice, balance)
		SELECT $1, (u.ord - 1)::smallint, u.amount FROM unnest($2::bigint[]) WITH ORDINALITY AS u(amount, ord)`, account, amounts); err != nil {
		t.Fatal(err)
	}
	var id string
	err := pool.QueryRow(ctx, `INSERT INTO campaigns (sponsor_account, activity, quota_per_user_day, points_per_action, starts_at, ends_at, status, created_by, created_at)
		VALUES ($1, 'kiosk_checkin', 25, 10, $2, $3, 'active', 'bd_a', now()) RETURNING id::text`,
		account, at.Add(-time.Hour), at.Add(24*time.Hour)).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id, account
}

func campaignBody(campaignID, userID, eventID, activityID string, occurred time.Time) string {
	return fmt.Sprintf(`{"event_id":%q,"type":"campaign.activity_completed","occurred_at":%q,"data":`+
		`{"campaign_id":%q,"activity":"kiosk_checkin","activity_id":%q,"user_id":%q}}`,
		eventID, occurred.UTC().Format(time.RFC3339), campaignID, activityID, userID)
}

func campaignEvent(campaignID, userID, eventID, activityID string, occurred time.Time) (ledger.Event, []byte) {
	raw := campaignBody(campaignID, userID, eventID, activityID, occurred)
	data := raw[strings.Index(raw, `"data":`)+len(`"data":`) : len(raw)-1]
	return ledger.Event{EventID: eventID, Type: ledger.EventCampaignActivity, OccurredAt: occurred, Data: []byte(data)}, []byte(raw)
}

func sponsorHeld(t *testing.T, account string) int {
	t.Helper()
	return countRows(t, `SELECT COALESCE(sum(balance), 0)::int FROM account_slices WHERE account_id = $1`, account)
}

func noAccountMismatch(t *testing.T, account string) {
	t.Helper()
	if n := countRows(t, `SELECT count(*)::int FROM v_account_mismatch WHERE account_id = $1`, account); n != 0 {
		t.Errorf("v_account_mismatch lists %s", account)
	}
}

// TestCampaignEventThroughHTTP: a signed campaign event is awarded from the sponsor's slices, a
// redelivery is a duplicate, the same action under a new event id is already processed, and the
// quota stops the third action.
func TestCampaignEventThroughHTTP(t *testing.T) {
	requireDB(t)
	ruleOn(t, earn.RuleSponsorActivity)
	at := time.Now().Add(-time.Minute)
	id, account := newCampaign(t, 1000, at)
	u := user(t)
	h := router(pool)
	send := func(eventID, activityID string) ledger.EventResult {
		return eventResult(t, h, signedBody(eventID, campaignBody(id, u, eventID, activityID, at)))
	}

	res := send(u+":e1", "chk_1")
	if res.Outcome != earn.OutcomeAwarded || res.Amount != 10 || res.EntryID == nil || res.RuleKey != "campaign:chk_1:earn:"+u+":1" {
		t.Fatalf("first = %+v", res)
	}
	if again := send(u+":e1", "chk_1"); !again.Duplicate || again.Amount != 10 {
		t.Errorf("redelivery = %+v", again)
	}
	if res := send(u+":e1b", "chk_1"); res.Outcome != earn.OutcomeAlreadyProcessed || res.Amount != 0 {
		t.Errorf("new event id, same action = %+v", res)
	}
	if res := send(u+":e2", "chk_2"); res.Outcome != earn.OutcomeAwarded || res.Amount != 10 {
		t.Errorf("second = %+v", res)
	}
	if res := send(u+":e3", "chk_3"); res.Outcome != earn.OutcomeAwarded || res.Amount != 5 {
		t.Errorf("third (partial) = %+v", res)
	}
	if res := send(u+":e4", "chk_4"); res.Outcome != earn.OutcomeDailyQuotaReached || res.Amount != 0 {
		t.Errorf("fourth = %+v", res)
	}
	if w, _ := do(t, h, walletGet(t, u)); !strings.Contains(w.Body.String(), `"balance":25`) || !strings.Contains(w.Body.String(), `"locked":0`) {
		t.Errorf("wallet = %s", w.Body)
	}
	var category, funded, source string
	if err := pool.QueryRow(context.Background(), `SELECT category, funded_by, source_type FROM point_entries WHERE rule_key = $1`, "campaign:chk_1:earn:"+u+":1").
		Scan(&category, &funded, &source); err != nil || category != earn.CategoryPlay || funded != account || source != ledger.SourceCampaign {
		t.Errorf("entry = %s %s %s %v", category, funded, source, err)
	}
	if held := sponsorHeld(t, account); held != 975 {
		t.Errorf("sponsor holds %d, want 975", held)
	}
	if n := countRows(t, `SELECT count(*)::int FROM campaign_decisions WHERE user_id = $1`, u); n != 4 {
		t.Errorf("decisions = %d, want 4", n)
	}
	noAccountMismatch(t, account)

	// A campaign id that is not a campaign is a configuration bug: 422, nothing stored.
	bad := u + ":bad"
	w, env := do(t, h, signedBody(bad, campaignBody("00000000-0000-4000-8000-000000000000", u, bad, "chk_9", at)))
	if w.Code != http.StatusUnprocessableEntity || env.Error.Code != "VALIDATION_ERROR" {
		t.Errorf("unknown campaign: %d %s", w.Code, w.Body)
	}
}

// TestCampaignSponsorNeverBelowZeroOnPostgres (money rule 2): 50 users race a sponsor holding 95
// points at 10 per action, as points_app. No slice holds 10, so every award takes several slices
// under their locks: exactly 9 are awarded, the rest find the sponsor empty, 5 points stay.
func TestCampaignSponsorNeverBelowZeroOnPostgres(t *testing.T) {
	requireDB(t)
	ruleOn(t, earn.RuleSponsorActivity)
	svc := appService(t)
	id, account := newCampaign(t, 95, t0)
	base := user(t)
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		outcomes = map[string]int{}
	)
	for i := range 50 {
		wg.Go(func() {
			u := fmt.Sprintf("%s-%d", base, i)
			ev, raw := campaignEvent(id, u, u+":e", "chk", t0)
			res, err := svc.HandleEvent(context.Background(), ev, raw)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				outcomes["error: "+err.Error()]++
				return
			}
			outcomes[res.Outcome]++
		})
	}
	wg.Wait()
	if outcomes[earn.OutcomeAwarded] != 9 || outcomes[earn.OutcomeSponsorEmpty] != 41 {
		t.Errorf("outcomes = %v, want 9 awarded and 41 sponsor_empty", outcomes)
	}
	if held := sponsorHeld(t, account); held != 5 {
		t.Errorf("sponsor holds %d, want 5", held)
	}
	if n := countRows(t, `SELECT count(*)::int FROM account_slices WHERE account_id = $1 AND balance < 0`, account); n != 0 {
		t.Errorf("%d slices below 0", n)
	}
	noAccountMismatch(t, account)
}

// homeUser is a user id unique to the test whose home slice is home.
func homeUser(t *testing.T, home int) string {
	t.Helper()
	for {
		if u := user(t); ledger.HomeSlice(u) == home {
			return u
		}
	}
}

// TestCampaignFallbackDrawNeverDeadlocks: slices 3 and 9 hold 10 each, the rest 0, 10 per action.
// Another transaction takes both slices while A (home 3) and B (home 9) wait on their home slice's
// draw; its commit makes both re-checks fail, so both fall back to locking every slice in order. A
// failed draw must hold no slice, or A and B wait on each other (40P01).
func TestCampaignFallbackDrawNeverDeadlocks(t *testing.T) {
	requireDB(t)
	ruleOn(t, earn.RuleSponsorActivity)
	svc := appService(t)
	ctx := context.Background()
	id, account := newCampaign(t, 20, t0)
	if _, err := pool.Exec(ctx, `UPDATE account_slices SET balance = CASE WHEN slice IN (3, 9) THEN 10 ELSE 0 END WHERE account_id = $1`, account); err != nil {
		t.Fatal(err)
	}
	taker, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = taker.Rollback(ctx) }()
	var takerPID int
	if err := taker.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&takerPID); err != nil {
		t.Fatal(err)
	}
	if _, err := taker.Exec(ctx, `UPDATE account_slices SET balance = 0 WHERE account_id = $1 AND slice IN (3, 9)`, account); err != nil {
		t.Fatal(err)
	}

	type result struct {
		res ledger.EventResult
		err error
	}
	results := make(chan result, 2)
	for _, u := range []string{homeUser(t, 3), homeUser(t, 9)} {
		go func() {
			ev, raw := campaignEvent(id, u, u+":e", "chk", t0)
			res, err := svc.HandleEvent(ctx, ev, raw)
			results <- result{res, err}
		}()
	}
	wait, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	for waiting := 0; waiting < 2; time.Sleep(10 * time.Millisecond) {
		if err := pool.QueryRow(wait, `SELECT count(*)::int FROM pg_stat_activity WHERE $1::int = ANY(pg_blocking_pids(pid))`, takerPID).Scan(&waiting); err != nil {
			t.Fatalf("waiting for both draws to block on the taker: %v", err)
		}
	}
	if err := taker.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if r := <-results; r.err != nil || r.res.Outcome != earn.OutcomeSponsorEmpty {
			t.Errorf("earn = %+v, %v (%v); want sponsor_empty", r.res, r.err, errors.Unwrap(r.err))
		}
	}
	if held := sponsorHeld(t, account); held != 0 {
		t.Errorf("sponsor holds %d, want 0", held)
	}
}

// TestCampaignEndRacesEarnOnPostgres: ending a campaign (campaign row FOR NO KEY UPDATE, then every
// slice FOR UPDATE, as internal/issue does) while users earn: the refund is exactly what the slices hold at the end,
// and nothing is awarded after it.
func TestCampaignEndRacesEarnOnPostgres(t *testing.T) {
	requireDB(t)
	ruleOn(t, earn.RuleSponsorActivity)
	svc := appService(t)
	id, account := newCampaign(t, 1000, t0)
	base := user(t)
	ctx := context.Background()
	var (
		wg     sync.WaitGroup
		unused int
		endErr error
	)
	for i := range 40 {
		wg.Go(func() {
			u := fmt.Sprintf("%s-%d", base, i)
			ev, raw := campaignEvent(id, u, u+":e", "chk", t0)
			if _, err := svc.HandleEvent(ctx, ev, raw); err != nil {
				t.Errorf("earn %s: %v", u, err)
			}
		})
		if i == 20 {
			wg.Go(func() {
				endErr = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
					if _, err := tx.Exec(ctx, `SELECT 1 FROM campaigns WHERE id = $1 FOR NO KEY UPDATE`, id); err != nil {
						return err
					}
					if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(balance), 0)::int FROM
						(SELECT balance FROM account_slices WHERE account_id = $1 ORDER BY slice FOR UPDATE) s`, account).Scan(&unused); err != nil {
						return err
					}
					_, err := tx.Exec(ctx, `UPDATE campaigns SET status = 'ended', ended_by = 'bd_a', ended_at = now(), end_reason = 'race test' WHERE id = $1`, id)
					return err
				})
			})
		}
	}
	wg.Wait()
	if endErr != nil {
		t.Fatal(endErr)
	}
	if held := sponsorHeld(t, account); held != unused {
		t.Errorf("refund sized %d, slices hold %d after every earn", unused, held)
	}
	paid := countRows(t, `SELECT COALESCE(sum(amount), 0)::int FROM campaign_decisions WHERE campaign_id = $1 AND outcome = 'awarded'`, id)
	ended := countRows(t, `SELECT count(*)::int FROM campaign_decisions WHERE campaign_id = $1 AND outcome = 'campaign_ended'`, id)
	if paid+unused != 1000 || paid/10+ended != 40 {
		t.Errorf("paid %d + unused %d, %d awarded + %d ended", paid, unused, paid/10, ended)
	}
	noAccountMismatch(t, account)
}

func TestCampaignDecisionsAreAppendOnly(t *testing.T) {
	requireDB(t)
	ruleOn(t, earn.RuleSponsorActivity)
	id, _ := newCampaign(t, 100, t0)
	u := user(t)
	ev, raw := campaignEvent(id, u, u+":e", "chk", t0)
	if _, err := service(t0).HandleEvent(context.Background(), ev, raw); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`UPDATE campaign_decisions SET amount = 99 WHERE user_id = $1`, `DELETE FROM campaign_decisions WHERE user_id = $1`} {
		if _, err := pool.Exec(context.Background(), q, u); err == nil || !strings.Contains(err.Error(), "append-only") {
			t.Errorf("%s: %v", q, err)
		}
	}
	if _, err := pool.Exec(context.Background(), `INSERT INTO campaign_decisions (user_id, activity_id, campaign_id, lao_day, outcome, amount, event_id)
		VALUES ($1, 'x', $2, '2026-11-23', 'awarded', 10, 'e')`, u, id); err == nil {
		t.Error("an awarded decision without its entry was stored")
	}
}
