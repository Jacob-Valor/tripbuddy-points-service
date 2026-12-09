package pgrepo_test

import (
	"context"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// TestStaffUserStatus (intent 0046): as points_admin (the grants of db/roles.sql), the staff view
// reads every seeded row of one user in one snapshot, and only that user's; a user with a single
// row gets nulls elsewhere; a user with none is NOT_FOUND.
func TestStaffUserStatus(t *testing.T) {
	requireDB(t)
	ctx := context.Background()
	u, other, lone := user(t), user(t), user(t)
	if res := send(t, service(t0), u, post{eventID: "e1", postID: "p1", at: t0}); res.Outcome != earn.OutcomeAwarded {
		t.Fatalf("seed earn = %+v", res)
	}
	requested := time.Date(2026, 12, 1, 5, 0, 0, 0, time.UTC)
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO user_status (user_id, banned, version, event_id, updated_at) VALUES ($1, true, 9, 'ev-ban', now())`, []any{u}},
		{`INSERT INTO earn_eligibility (user_id, can_earn, reason, version, event_id, updated_at) VALUES ($1, false, 'staff_account', 4, 'ev-el', now())`, []any{u}},
		{`INSERT INTO account_deletions (user_id, pending, requested_at, version, event_id, updated_at) VALUES ($1, true, $2, 2, 'ev-del', now())`, []any{u, requested}},
		{`INSERT INTO user_ages (user_id, turns_13_on, turns_18_on, version, event_id, updated_at) VALUES ($1, '2020-03-01', '2025-03-01', 3, 'ev-age', now())`, []any{u}},
		{`INSERT INTO user_ages (user_id, turns_13_on, turns_18_on, version, event_id, updated_at) VALUES ($1, NULL, NULL, 1, 'ev-age2', now())`, []any{other}},
		{`INSERT INTO user_status (user_id, banned, version, event_id, updated_at) VALUES ($1, false, 1, 'ev-ban2', now())`, []any{lone}},
		// A run started and ended at once: the member keeps its row, the run is no longer running.
		{`INSERT INTO test_group_changes (running, split, reason, changed_by) VALUES (true, 'small', 'status view test', 'staff-a')`, nil},
		{`INSERT INTO test_group_members (user_id, run_id, in_test, bucket, split_bp, assigned_at)
			SELECT $1, max(id), true, 10, 2000, now() FROM test_group_changes WHERE running`, []any{u}},
		{`INSERT INTO test_group_changes (running, split, reason, changed_by) VALUES (false, NULL, 'status view test end', 'staff-a')`, nil},
	} {
		if _, err := pool.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatalf("%s: %v", q.sql, err)
		}
	}

	now := time.Date(2026, 12, 9, 3, 0, 0, 0, time.UTC)
	statuses := ledger.NewUserStatuses(pgrepo.New(adminPool(t)), earn.Default.TestGroup, 30*24*time.Hour, func() time.Time { return now })
	v, err := statuses.Status(ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	if v.Ban == nil || !v.Ban.Banned || v.Ban.Version != 9 {
		t.Errorf("ban = %+v", v.Ban)
	}
	if v.Eligibility == nil || v.Eligibility.CanEarn || v.Eligibility.Reason != "staff_account" || v.Eligibility.Version != 4 {
		t.Errorf("eligibility = %+v", v.Eligibility)
	}
	if d := v.Deletion; d == nil || !d.Pending || !d.RequestedAt.Equal(requested) || !d.ForfeitDueAt.Equal(requested.Add(30*24*time.Hour)) {
		t.Errorf("deletion = %+v", d)
	}
	if a := v.Age; a == nil || !a.Known || *a.Turns13On != "2020-03-01" || *a.Turns18On != "2025-03-01" || !*a.Is13Plus || !*a.Is18Plus {
		t.Errorf("age = %+v", a)
	}
	if g := v.TestGroup; g == nil || !g.InTest || g.RunRunning || g.WithheldNow || g.WithheldUntil == nil {
		t.Errorf("test group = %+v", g)
	}
	if w := v.Wallet; w == nil || w.Balance != wallet(t, service(t0), u).Balance || w.Balance <= 0 {
		t.Errorf("wallet = %+v", w)
	}

	v, err = statuses.Status(ctx, other)
	if err != nil || v.Age == nil || v.Age.Known || v.Age.Is13Plus != nil || v.Ban != nil || v.Wallet != nil || v.TestGroup != nil || v.Deletion != nil {
		t.Errorf("unknown age only: %+v %v", v, err)
	}
	v, err = statuses.Status(ctx, lone)
	if err != nil || v.Ban == nil || v.Ban.Banned || v.Age != nil || v.Eligibility != nil {
		t.Errorf("unbanned only: %+v %v", v, err)
	}
	if _, err := statuses.Status(ctx, user(t)); err == nil {
		t.Error("no record: no error")
	} else if e, ok := apperr.As(err); !ok || e.Kind != apperr.NotFound {
		t.Errorf("no record: %v", err)
	}
}
