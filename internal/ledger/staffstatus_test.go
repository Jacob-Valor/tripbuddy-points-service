package ledger_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

type recordRepo struct {
	rec ledger.UserRecord
	err error
}

func (r recordRepo) UserRecord(context.Context, string, time.Time) (ledger.UserRecord, error) {
	return r.rec, r.err
}

// TestUserStatusTestGroup (intent 0046): the membership says withheld exactly when the earn rule
// would refuse test_group for an assigned user.
func TestUserStatusTestGroup(t *testing.T) {
	now := time.Date(2026, 12, 9, 3, 0, 0, 0, time.UTC)
	tg := earn.Default.TestGroup
	assigned := now.Add(-24 * time.Hour)
	cases := []struct {
		name     string
		member   ledger.TestGroupMember
		latest   *ledger.TestGroupRun
		running  bool
		withheld bool
		until    bool
	}{
		{"test, running", ledger.TestGroupMember{RunID: 5, InTest: true, AssignedAt: assigned}, &ledger.TestGroupRun{ID: 5, Running: true}, true, true, true},
		{"control", ledger.TestGroupMember{RunID: 5, AssignedAt: assigned}, &ledger.TestGroupRun{ID: 5, Running: true}, true, false, false},
		{"run ended", ledger.TestGroupMember{RunID: 5, InTest: true, AssignedAt: assigned}, &ledger.TestGroupRun{ID: 6}, false, false, true},
		{"older run, new one running", ledger.TestGroupMember{RunID: 5, InTest: true, AssignedAt: assigned}, &ledger.TestGroupRun{ID: 7, Running: true}, false, false, true},
		{"length passed", ledger.TestGroupMember{RunID: 5, InTest: true, AssignedAt: now.Add(-tg.Length)}, &ledger.TestGroupRun{ID: 5, Running: true}, true, false, true},
	}
	for _, c := range cases {
		s := ledger.NewUserStatuses(recordRepo{rec: ledger.UserRecord{Member: &c.member, LatestRun: c.latest}}, tg, 30*24*time.Hour,
			func() time.Time { return now })
		v, err := s.Status(context.Background(), "u1")
		if err != nil || v.TestGroup == nil {
			t.Fatalf("%s: %v %+v", c.name, err, v)
		}
		g := v.TestGroup
		if g.RunRunning != c.running || g.WithheldNow != c.withheld || (g.WithheldUntil != nil) != c.until {
			t.Errorf("%s: %+v", c.name, g)
		}
	}
}

func TestUserStatusErrors(t *testing.T) {
	s := ledger.NewUserStatuses(recordRepo{}, earn.Default.TestGroup, time.Hour, nil)
	if _, err := s.Status(context.Background(), ""); !isKind(err, apperr.Invalid) {
		t.Errorf("empty id: %v", err)
	}
	if _, err := s.Status(context.Background(), "nobody"); !isKind(err, apperr.NotFound) {
		t.Errorf("no record: %v", err)
	}
	boom := errors.New("boom")
	s = ledger.NewUserStatuses(recordRepo{err: boom}, earn.Default.TestGroup, time.Hour, nil)
	if _, err := s.Status(context.Background(), "u1"); !errors.Is(err, boom) {
		t.Errorf("store error: %v", err)
	}
	// A cancelled deletion has no due date.
	s = ledger.NewUserStatuses(recordRepo{rec: ledger.UserRecord{Deletion: &ledger.DeletionRecord{Version: 2}}}, earn.Default.TestGroup, time.Hour, nil)
	if v, err := s.Status(context.Background(), "u1"); err != nil || v.Deletion.Pending || v.Deletion.ForfeitDueAt != nil || v.Deletion.RequestedAt != nil {
		t.Errorf("cancelled: %+v %v", v.Deletion, err)
	}
}

func isKind(err error, k apperr.Kind) bool {
	e, ok := apperr.As(err)
	return ok && e.Kind == k
}

// TestUserStatusSections: every section from its row; ages read on the Lao date (17:00 UTC is
// already the next Lao day); the wallet's locked points clamp to the balance.
func TestUserStatusSections(t *testing.T) {
	now := time.Date(2026, 12, 8, 17, 0, 0, 0, time.UTC) // Lao 2026-12-09 00:00
	requested := now.Add(-10 * 24 * time.Hour)
	day := func(s string) time.Time { d, _ := time.Parse(time.DateOnly, s); return d }
	rec := ledger.UserRecord{
		Ban:         &ledger.BanRecord{Banned: true, Version: 3, RecordedAt: now},
		Eligibility: &ledger.EligibilityRecord{CanEarn: false, Reason: "sponsor_member", Version: 2, RecordedAt: now},
		Deletion:    &ledger.DeletionRecord{Pending: true, RequestedAt: &requested, Version: 5, RecordedAt: now},
		Age:         &ledger.AgeRecord{Version: 1, Age: earn.Age{Known: true, Turns13On: day("2026-12-09"), Turns18On: day("2031-12-09")}},
		Wallet:      &ledger.Wallet{Balance: 40},
		Locked:      55,
	}
	s := ledger.NewUserStatuses(recordRepo{rec: rec}, earn.Default.TestGroup, 30*24*time.Hour, func() time.Time { return now })
	v, err := s.Status(context.Background(), "u1")
	if err != nil {
		t.Fatal(err)
	}
	if v.LaoDate != "2026-12-09" || !v.Ban.Banned || v.Ban.Version != 3 || v.Eligibility.CanEarn || v.Eligibility.Reason != "sponsor_member" {
		t.Errorf("view = %+v", v)
	}
	if d := v.Deletion; !d.Pending || d.GraceDays != 30 || !d.ForfeitDueAt.Equal(requested.Add(30*24*time.Hour)) {
		t.Errorf("deletion = %+v", d)
	}
	if a := v.Age; !a.Known || !*a.Is13Plus || *a.Is18Plus || *a.Turns13On != "2026-12-09" {
		t.Errorf("age = %+v", a)
	}
	if w := v.Wallet; w.Balance != 40 || w.Locked != 40 || w.Spendable != 0 {
		t.Errorf("wallet = %+v", w)
	}
	if v.TestGroup != nil {
		t.Errorf("test group = %+v", v.TestGroup)
	}
	rec.Age = &ledger.AgeRecord{Version: 2}
	s = ledger.NewUserStatuses(recordRepo{rec: rec}, earn.Default.TestGroup, time.Hour, func() time.Time { return now })
	if v, _ := s.Status(context.Background(), "u1"); v.Age.Known || v.Age.Is13Plus != nil || v.Age.Turns13On != nil {
		t.Errorf("unknown age = %+v", v.Age)
	}
}
