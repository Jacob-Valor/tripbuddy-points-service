package payout

import (
	"testing"
	"time"
)

// TestBanHold: user.banned's kind picks the hold (no kind is held like cheating); a timed ban keeps
// its end, the others are due for review the configured number of days after the ban.
func TestBanHold(t *testing.T) {
	banned := time.Date(2026, 12, 20, 17, 30, 0, 0, lao)
	until := time.Date(2027, 1, 15, 17, 0, 0, 0, time.UTC)
	due := time.Date(2027, 3, 20, 10, 30, 0, 0, time.UTC) // 90 days after the ban, in UTC
	for name, tc := range map[string]struct {
		kind       string
		until      *time.Time
		want       string
		ends, revw *time.Time
	}{
		"no kind":  {"", nil, HoldBanUnknown, nil, &due},
		"cheating": {"cheating", nil, HoldBanCheating, nil, &due},
		"timed":    {"timed", &until, HoldBanTimed, &until, nil},
	} {
		t.Run(name, func(t *testing.T) {
			h, err := BanHold(tc.kind, tc.until, banned, 90)
			if err != nil {
				t.Fatal(err)
			}
			if h.Kind != tc.want || !sameTime(h.EndsAt, tc.ends) || !sameTime(h.ReviewDueAt, tc.revw) {
				t.Errorf("hold = %s ends %v due %v", h.Kind, h.EndsAt, h.ReviewDueAt)
			}
		})
	}
	if _, err := BanHold("spam", nil, banned, 90); err == nil {
		t.Error("unknown ban kind: no error")
	}
}

func sameTime(a, b *time.Time) bool { return (a == nil) == (b == nil) && (a == nil || a.Equal(*b)) }

// TestWaitingList: only creators the build leaves out as not_payout_ready who are owed cash wait
// for the identity check, largest first, with the migrated cash rule applied and the total.
func TestWaitingList(t *testing.T) {
	since := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	afterDeadline := time.Date(2027, 7, 1, 0, 0, 0, 0, time.UTC) // CREATOR_LAUNCH_DAY + 6 months has passed
	notReady := with(ready, func(f *Facts) { f.PayoutReady = false; f.OwedSince = &since })
	facts := []Facts{
		with(notReady, func(f *Facts) { f.UserID, f.OwedLAK = "a-small", 40_000 }),
		with(notReady, func(f *Facts) { f.UserID, f.Creator, f.OwedLAK, f.OwedSince = "b-no-row", false, 250_000, nil }),
		with(notReady, func(f *Facts) { f.UserID, f.OwedLAK, f.MigrationLAK = "c-migrated", 90_000, 60_000 }),
		with(notReady, func(f *Facts) { f.UserID, f.OwedLAK = "d-owes", -5_000 }),
		with(notReady, func(f *Facts) { f.UserID, f.OwedLAK, f.MigrationLAK = "e-only-migrated", 60_000, 60_000 }),
		with(ready, func(f *Facts) { f.UserID = "f-ready" }),
		with(notReady, func(f *Facts) { f.UserID, f.Held = "g-held", true }),
	}
	w := settings.waiting(jan, facts, afterDeadline)
	got := []string{}
	for _, c := range w.Creators {
		s := "-"
		if c.OwedSince != nil {
			s = *c.OwedSince
		}
		got = append(got, c.UserID+" "+s)
	}
	want := []string{"b-no-row -", "g-held 2026-12-03", "a-small 2026-12-03", "c-migrated 2026-12-03"}
	if w.Month == nil || *w.Month != "2027-01" || w.TotalLAK != 250_000+150_000+40_000+30_000 || len(got) != len(want) {
		t.Fatalf("waiting = %v %d %v", w.Month, w.TotalLAK, got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("creator %d = %q, want %q", i, got[i], want[i])
		}
	}
	if w.Creators[3].OwedLAK != 30_000 {
		t.Errorf("c-migrated owed %d, want 30000 (migrated cash belongs to points after the deadline)", w.Creators[3].OwedLAK)
	}
}

// TestReviewDue: "review due" once review_due_at is reached; never for a hold without one.
func TestReviewDue(t *testing.T) {
	due := time.Date(2027, 3, 20, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		h    Hold
		now  time.Time
		want bool
	}{
		{Hold{ReviewDueAt: &due}, due.Add(-time.Second), false},
		{Hold{ReviewDueAt: &due}, due, true},
		{Hold{}, due.AddDate(1, 0, 0), false},
	} {
		if got := tc.h.at(tc.now).ReviewDue; got != tc.want {
			t.Errorf("due %v at %v = %v", tc.h.ReviewDueAt, tc.now, got)
		}
	}
}
