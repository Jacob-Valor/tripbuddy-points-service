package pgrepo_test

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paperplanehq/tripbuddy-points-service/internal/adjust"
	adjustpg "github.com/paperplanehq/tripbuddy-points-service/internal/adjust/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	ledgerpg "github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/monitor"
	"github.com/paperplanehq/tripbuddy-points-service/internal/monitor/pgrepo"
)

// forgedEntry writes an admin entry the way no staff flow does: straight into the ledger, with the
// approval_id it is given ("" for none).
func forgedEntry(t *testing.T, owner *pgxpool.Pool, user string, amount int, approvalID string, at time.Time) int64 {
	t.Helper()
	var id int64
	err := owner.QueryRow(context.Background(), `
		INSERT INTO point_entries (user_id, type, category, amount, rule_key, action_day, reason, approval_id, source_type, source_id, created_at)
		VALUES ($1, 'admin', 'admin', $2, 'adjustment:' || gen_random_uuid(), ($4::timestamptz AT TIME ZONE 'Asia/Vientiane')::date,
		        'test', NULLIF($3, ''), 'adjustment', 'forged', $4)
		RETURNING id`, user, amount, approvalID, at).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// applyingRequest records an approved request that names entry as the one it applied.
func applyingRequest(t *testing.T, owner *pgxpool.Pool, entry int64, user string, amount int, requester, decider string, needsApproval bool) string {
	t.Helper()
	var id string
	err := owner.QueryRow(context.Background(), `
		INSERT INTO adjustment_requests (user_id, amount, reason, requested_by, requested_at, needs_approval, status, decided_by, decided_at, entry_id)
		VALUES ($1, $2, 'test fixture', $3, now(), $4, 'approved', $5, now(), $6)
		RETURNING id::text`, user, amount, requester, needsApproval, decider, entry).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// TestAdminEntryMetrics: real staff adjustments (the adjust service on Postgres) next to entries
// that skipped the second person; points_app reads them only through v_admin_entries.
func TestAdminEntryMetrics(t *testing.T) {
	d := setup(t, "pgrepo_admin_entries")
	ctx := context.Background()
	now := lao(2026, 11, 23, 10, 0) // Monday
	at := now
	clock := func() time.Time { return at }
	staff := adjust.NewService(adjustpg.New(d.owner, ledger.NewService(ledgerpg.New(d.owner), nil, earn.Default, clock)),
		adjust.Settings{ApprovalThreshold: int(monitor.Default.ApprovalThreshold)}, clock)
	twoPerson := func(user string, amount int, requester string, when time.Time) adjust.Request {
		t.Helper()
		at = when
		r, err := staff.Request(ctx, adjust.NewRequest{UserID: user, Amount: amount, Reason: "event prize", RequestedBy: requester})
		if err != nil || !r.NeedsApproval {
			t.Fatalf("request %d: %+v %v", amount, r, err)
		}
		if r, err = staff.Approve(ctx, r.ID, "staff-b", ""); err != nil || r.EntryID == nil {
			t.Fatalf("approve: %+v %v", r, err)
		}
		return r
	}

	// staff-a: two approved two-person adjustments today, 1500 + 1600 = 3100 > 3000.
	approved := twoPerson("u-approved-1", 1500, "staff-a", lao(2026, 11, 23, 9, 0))
	twoPerson("u-approved-2", 1600, "staff-a", lao(2026, 11, 23, 9, 10))
	// staff-d: 2000 at 23:30 Lao yesterday and 1500 at 00:30 today: 3500, but on two Lao days.
	lateYesterday := twoPerson("u-late", 2000, "staff-d", lao(2026, 11, 22, 23, 30))
	twoPerson("u-early", 1500, "staff-d", lao(2026, 11, 23, 0, 30))
	// staff-c: 400 applied at once, without a second person (at or below the threshold).
	at = lao(2026, 11, 23, 9, 30)
	small, err := staff.Request(ctx, adjust.NewRequest{UserID: "u-small", Amount: 400, Reason: "goodwill", RequestedBy: "staff-c"})
	if err != nil || small.NeedsApproval || small.EntryID == nil {
		t.Fatalf("small request: %+v %v", small, err)
	}

	// A forged approval_id: a real approved request's id on an entry no request applied.
	forged := forgedEntry(t, d.owner, "u-forged", 2000, approved.ID, lao(2026, 11, 23, 9, 40))
	// Applied by its own request, but approval_id names another one.
	mismatched := forgedEntry(t, d.owner, "u-mismatch", -1500, approved.ID, lao(2026, 11, 23, 9, 45))
	applyingRequest(t, d.owner, mismatched, "u-mismatch", -1500, "staff-e", "staff-f", true)
	// Above the threshold, yet its request applied at once (needs_approval false).
	alone := forgedEntry(t, d.owner, "u-alone", 1200, "", lao(2026, 11, 23, 9, 50))
	applyingRequest(t, d.owner, alone, "u-alone", 1200, "staff-x", "staff-x", false)
	// Before AdminSince (00:00 Lao on 16 Nov): not read.
	forgedEntry(t, d.owner, "u-old", 5000, "", lao(2026, 11, 15, 23, 59))

	m, err := pgrepo.New(d.app).Metrics(ctx, monitor.Default, now)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[int64]monitor.AdminEntry{}
	for _, e := range m.AdminEntries {
		byID[e.EntryID] = e
	}
	for _, c := range []struct {
		id                   int64
		amount               int64
		requestedBy, problem string
	}{
		{*approved.EntryID, 1500, "staff-a", ""},
		{*small.EntryID, 400, "staff-c", "approval_not_required"},
		{forged, 2000, "", "no_request"},
		{mismatched, -1500, "staff-e", "approval_id_mismatch"},
		{alone, 1200, "staff-x", "approval_not_required"},
	} {
		if e := byID[c.id]; e.Amount != c.amount || e.RequestedBy != c.requestedBy || e.Problem != c.problem {
			t.Errorf("entry %d: %+v, want amount %d requested_by %q problem %q", c.id, e, c.amount, c.requestedBy, c.problem)
		}
	}
	if e := byID[*lateYesterday.EntryID]; earn.LaoDay(e.CreatedAt) != date(2026, 11, 22) {
		t.Errorf("late entry on Lao day %v", earn.LaoDay(e.CreatedAt))
	}
	if len(m.AdminEntries) != 8 { // 5 from the adjust service + 3 written by hand since AdminSince
		t.Errorf("%d admin entries, want 8: %+v", len(m.AdminEntries), m.AdminEntries)
	}

	var got []string
	for _, b := range monitor.Default.Evaluate(now, m).Breaches {
		if b.Rule == monitor.RuleUnapprovedAdminChange || b.Rule == monitor.RuleAdminAdjustDayHigh {
			got = append(got, b.Fingerprint)
		}
	}
	fp := func(id int64) string { return monitor.RuleUnapprovedAdminChange + ":" + strconv.FormatInt(id, 10) }
	want := []string{fp(forged), fp(mismatched), fp(alone), monitor.RuleAdminAdjustDayHigh + ":staff-a:2026-11-23"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("admin breaches %v, want %v", got, want)
	}
}
