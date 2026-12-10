package ledger_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// The memRepo side of ledger.DeletionRepo.
func (m *memRepo) DeletionsDue(_ context.Context, before time.Time, afterUser string, limit int) ([]ledger.DeletionDue, error) {
	var out []ledger.DeletionDue
	for _, d := range m.deletions {
		w := m.wallets[d.UserID]
		open, _ := m.OpenVouchersOfUser(context.Background(), d.UserID)
		if d.Pending && d.RequestedAt.Before(before) && (w.Balance > 0 || len(open) > 0) && d.UserID > afterUser {
			points := 0
			for _, id := range open {
				points += m.vs.vouchers[id].CostPoints
			}
			out = append(out, ledger.DeletionDue{UserID: d.UserID, RequestedAt: d.RequestedAt, Version: d.Version, Balance: w.Balance,
				OpenVoucherPoints: points})
		}
	}
	slices.SortFunc(out, func(a, b ledger.DeletionDue) int { return strings.Compare(a.UserID, b.UserID) })
	return out[:min(limit, len(out))], m.fail("DeletionsDue")
}

func (m *memRepo) InDeletionTx(ctx context.Context, fn func(ledger.DeletionTx) error) error {
	return m.InTx(ctx, func(ledger.Tx) error { return fn(m) })
}

var deletionNow = laoAt(2026, time.December, 20, 4)

const grace = 30 * 24 * time.Hour

func deleter(m *memRepo) *ledger.Deleter {
	return ledger.NewDeleter(m, func() time.Time { return deletionNow })
}

func requestDeletion(m *memRepo, user string, at time.Time, version int64) {
	m.deletions[user] = ledger.AccountDeletion{UserID: user, Pending: true, RequestedAt: at.UTC(), Version: version}
}

func TestDeletionRuleKey(t *testing.T) {
	if got := ledger.DeletionRuleKey("42", 7, 1); got != "deletion:7:expiry:42:1" {
		t.Errorf("%s", got)
	}
	if c := ledger.DeletionCutoff(deletionNow, grace); !c.Equal(deletionNow.Add(-grace)) {
		t.Errorf("cutoff %v", c)
	}
}

// TestDeletionForfeitsAfterGrace, Spec §3.2: only requests older than the grace lose points; the
// whole balance goes, locked points included; a cancelled request, a request inside the grace and
// an empty wallet keep everything; a second run writes nothing.
func TestDeletionForfeitsAfterGrace(t *testing.T) {
	m := newMemRepo()
	seedWallet(m, "due", 120, deletionNow.Add(-40*24*time.Hour))
	requestDeletion(m, "due", deletionNow.Add(-grace-time.Minute), 3)
	locked := deletionNow.Add(time.Hour)
	m.entries = append(m.entries, ledger.NewEntry{UserID: "due", Type: ledger.TypeEarn, Amount: 10, RuleKey: "seed2:due", SpendableAfter: &locked,
		CreatedAt: deletionNow.Add(-40 * 24 * time.Hour)})
	w := m.wallets["due"]
	w.Balance = 130
	m.wallets["due"] = w
	seedWallet(m, "fresh", 80, deletionNow.Add(-10*24*time.Hour))
	requestDeletion(m, "fresh", deletionNow.Add(-grace+time.Minute), 1)
	seedWallet(m, "undone", 60, deletionNow.Add(-50*24*time.Hour))
	m.deletions["undone"] = ledger.AccountDeletion{UserID: "undone", Version: 2}
	m.wallets["empty"] = ledger.Wallet{UserID: "empty"}
	requestDeletion(m, "empty", deletionNow.Add(-60*24*time.Hour), 1)

	dry, err := deleter(m).Run(context.Background(), ledger.DeletionOptions{Grace: grace, MaxUsers: 100})
	if err != nil || dry.Due != 1 || dry.DuePoints != 130 || dry.Forfeited != 0 || m.wallets["due"].Balance != 130 {
		t.Fatalf("dry run %+v, %v", dry, err)
	}
	r, err := deleter(m).Run(context.Background(), ledger.DeletionOptions{Grace: grace, MaxUsers: 100, Apply: true})
	if err != nil || r.Forfeited != 1 || r.ForfeitedPoints != 130 {
		t.Fatalf("run %+v, %v", r, err)
	}
	for user, want := range map[string]int{"due": 0, "fresh": 80, "undone": 60, "empty": 0} {
		if got := m.wallets[user].Balance; got != want {
			t.Errorf("%s balance %d, want %d", user, got, want)
		}
	}
	e := m.entries[len(m.entries)-1]
	if e.Type != ledger.TypeExpiry || e.Amount != -130 || e.RuleKey != "deletion:3:expiry:due:1" || e.SourceType != ledger.SourceDeletion ||
		e.SourceID != "3" || e.Reason != ledger.DeletionReason {
		t.Errorf("entry %+v", e)
	}
	if m.wallets["due"].LastActivityAt == nil || !m.wallets["due"].LastActivityAt.Equal(deletionNow.Add(-40*24*time.Hour).UTC()) {
		t.Errorf("forfeit moved last_activity_at: %v", m.wallets["due"].LastActivityAt)
	}
	again, err := deleter(m).Run(context.Background(), ledger.DeletionOptions{Grace: grace, MaxUsers: 100, Apply: true})
	if err != nil || again.Due != 0 || again.Forfeited != 0 {
		t.Errorf("second run %+v, %v", again, err)
	}
	// Points credited after the forfeit go with seq 2 of the same request.
	seedWallet(m, "due", 5, deletionNow)
	if _, err := deleter(m).Run(context.Background(), ledger.DeletionOptions{Grace: grace, MaxUsers: 100, Apply: true}); err != nil {
		t.Fatal(err)
	}
	if e := m.entries[len(m.entries)-1]; e.RuleKey != "deletion:3:expiry:due:2" || m.wallets["due"].Balance != 0 {
		t.Errorf("second forfeit %+v", e)
	}
}

// A cancel or a newer request that commits after the candidate read wins under the lock.
func TestDeletionRecheckUnderLock(t *testing.T) {
	m := newMemRepo()
	seedWallet(m, "u1", 50, deletionNow.Add(-40*24*time.Hour))
	requestDeletion(m, "u1", deletionNow.Add(-40*24*time.Hour), 1)
	m.onLock = func() { m.deletions["u1"] = ledger.AccountDeletion{UserID: "u1", Version: 2} }
	r, err := deleter(m).Run(context.Background(), ledger.DeletionOptions{Grace: grace, MaxUsers: 10, Apply: true})
	if err != nil || r.SkippedChanged != 1 || r.Forfeited != 0 || m.wallets["u1"].Balance != 50 {
		t.Errorf("run %+v, %v, balance %d", r, err, m.wallets["u1"].Balance)
	}
	m.onLock = func() { w := m.wallets["u1"]; w.Balance = 0; m.wallets["u1"] = w }
	requestDeletion(m, "u1", deletionNow.Add(-40*24*time.Hour), 3)
	r, err = deleter(m).Run(context.Background(), ledger.DeletionOptions{Grace: grace, MaxUsers: 10, Apply: true})
	if err != nil || r.SkippedEmpty != 1 {
		t.Errorf("emptied under lock: %+v, %v", r, err)
	}
}

func TestDeletionCapAndRefusal(t *testing.T) {
	m := newMemRepo()
	for _, u := range []string{"a", "b", "c"} {
		seedWallet(m, u, 10, deletionNow.Add(-40*24*time.Hour))
		requestDeletion(m, u, deletionNow.Add(-40*24*time.Hour), 1)
	}
	r, err := deleter(m).Run(context.Background(), ledger.DeletionOptions{Grace: grace, MaxUsers: 2, Apply: true})
	if err != nil || r.Forfeited != 2 || !r.Capped || m.wallets["c"].Balance != 10 {
		t.Fatalf("capped run %+v, %v", r, err)
	}
	if _, err := deleter(m).Run(context.Background(), ledger.DeletionOptions{MaxUsers: 1}); err == nil {
		t.Error("zero grace accepted")
	}
	m.mismatches = []ledger.WalletMismatch{{UserID: "c"}}
	if _, err := deleter(m).Run(context.Background(), ledger.DeletionOptions{Grace: grace, MaxUsers: 10, Apply: true}); !errors.Is(err, ledger.ErrDeletionRefused) {
		t.Errorf("mismatch: err = %v", err)
	}
	m.mismatches = nil
	for _, method := range []string{"DeletionsDue", "AccountDeletion", "DeletionForfeits", "InsertEntry"} {
		m.failOn = method
		if _, err := deleter(m).Run(context.Background(), ledger.DeletionOptions{Grace: grace, MaxUsers: 10, Apply: true}); !errors.Is(err, errFail) {
			t.Errorf("%s: err = %v", method, err)
		}
	}
	m.failOn = "LockWallet"
	if _, err := deleter(m).Run(context.Background(), ledger.DeletionOptions{Grace: grace, MaxUsers: 10, Apply: true}); !errors.Is(err, errFail) {
		t.Errorf("LockWallet: err = %v", err)
	}
	if m.wallets["c"].Balance != 10 {
		t.Errorf("failed runs wrote: %d", m.wallets["c"].Balance)
	}
}

// testGroupRepo is an in-memory ledger.TestGroupRepo.
type testGroupRepo struct {
	runs    []ledger.TestGroupRun
	state   ledger.TestGroupState
	failing bool
}

func (r *testGroupRepo) TestGroupState(context.Context) (ledger.TestGroupState, error) {
	if r.failing {
		return ledger.TestGroupState{}, errFail
	}
	return r.state, nil
}

func (r *testGroupRepo) ChangeTestGroup(_ context.Context, c ledger.TestGroupChange, check func(ledger.TestGroupRun, bool) error) (ledger.TestGroupRun, error) {
	var latest ledger.TestGroupRun
	if len(r.runs) > 0 {
		latest = r.runs[len(r.runs)-1]
	}
	if err := check(latest, len(r.runs) > 0); err != nil {
		return ledger.TestGroupRun{}, err
	}
	run := ledger.TestGroupRun{ID: int64(len(r.runs) + 1), Running: c.Running, Split: c.Split, ChangedAt: written}
	r.runs = append(r.runs, run)
	return run, nil
}

func TestTestGroupsChange(t *testing.T) {
	repo := &testGroupRepo{}
	g := ledger.NewTestGroups(repo, earn.Default.TestGroup)
	ctx := context.Background()
	for name, tc := range map[string]struct {
		c    ledger.TestGroupChange
		code string
	}{
		"no actor":        {ledger.TestGroupChange{Running: true, Split: "small", Reason: "launch test"}, "VALIDATION_ERROR"},
		"short reason":    {ledger.TestGroupChange{Running: true, Split: "small", Reason: " ab  ", ActorID: "s1"}, "VALIDATION_ERROR"},
		"unknown split":   {ledger.TestGroupChange{Running: true, Split: "half", Reason: "launch test", ActorID: "s1"}, "VALIDATION_ERROR"},
		"split on end":    {ledger.TestGroupChange{Split: "small", Reason: "day 90 done", ActorID: "s1"}, "VALIDATION_ERROR"},
		"end not running": {ledger.TestGroupChange{Reason: "day 90 done", ActorID: "s1"}, "TEST_GROUP_NOT_RUNNING"},
	} {
		_, err := g.Change(ctx, tc.c)
		if be, ok := apperr.As(err); !ok || be.Code != tc.code {
			t.Errorf("%s: err = %v, want %s", name, err, tc.code)
		}
	}
	run, err := g.Change(ctx, ledger.TestGroupChange{Running: true, Split: earn.SplitStandard, Reason: "  1a launch  ", ActorID: "s1"})
	if err != nil || !run.Running || run.ID != 1 {
		t.Fatalf("start %+v, %v", run, err)
	}
	_, err = g.Change(ctx, ledger.TestGroupChange{Running: true, Split: earn.SplitSmall, Reason: "again please", ActorID: "s1"})
	if be, ok := apperr.As(err); !ok || be.Code != "TEST_GROUP_RUNNING" || be.Kind != apperr.Conflict {
		t.Errorf("second start: %v", err)
	}
	if run, err := g.Change(ctx, ledger.TestGroupChange{Reason: "day 90 done", ActorID: "s1"}); err != nil || run.Running {
		t.Errorf("end %+v, %v", run, err)
	}
}

func TestTestGroupsState(t *testing.T) {
	repo := &testGroupRepo{}
	g := ledger.NewTestGroups(repo, earn.Default.TestGroup)
	v, err := g.State(context.Background())
	if err != nil || v.Running || v.RunID != nil || v.EndedAt != nil || v.MinPerGroup != 1570 || v.LengthDays != 90 || v.SplitBP != 0 {
		t.Fatalf("no test: %+v, %v", v, err)
	}
	start := ledger.TestGroupRun{ID: 4, Running: true, Split: earn.SplitStandard, ChangedAt: occurred}
	repo.state = ledger.TestGroupState{Latest: &start, Start: &start, InTest: 10, InControl: 12}
	v, _ = g.State(context.Background())
	if !v.Running || *v.RunID != 4 || *v.Split != earn.SplitStandard || !v.StartedAt.Equal(occurred) || v.SplitBP != 5000 || v.InTest != 10 || v.InControl != 12 {
		t.Errorf("running: %+v", v)
	}
	end := ledger.TestGroupRun{ID: 5, ChangedAt: written}
	repo.state.Latest = &end
	v, _ = g.State(context.Background())
	if v.Running || v.EndedAt == nil || !v.EndedAt.Equal(written) || v.SplitBP != 0 || *v.RunID != 4 {
		t.Errorf("ended: %+v", v)
	}
	repo.failing = true
	if _, err := g.State(context.Background()); !errors.Is(err, errFail) {
		t.Errorf("err = %v", err)
	}
}
