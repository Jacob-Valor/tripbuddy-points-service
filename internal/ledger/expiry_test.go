package ledger_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
)

// The memRepo side of ledger.ExpiryRepo.
func (m *memRepo) ExpiryCandidates(_ context.Context, before time.Time, afterUser string, limit int) ([]ledger.ExpiryCandidate, error) {
	var out []ledger.ExpiryCandidate
	for _, w := range m.wallets {
		if w.Balance > 0 && w.LastActivityAt != nil && w.LastActivityAt.Before(before) && w.UserID > afterUser {
			out = append(out, ledger.ExpiryCandidate{UserID: w.UserID, Balance: w.Balance, LastActivityAt: *w.LastActivityAt})
		}
	}
	slices.SortFunc(out, func(a, b ledger.ExpiryCandidate) int { return strings.Compare(a.UserID, b.UserID) })
	return out[:min(limit, len(out))], m.fail("ExpiryCandidates")
}

func (m *memRepo) InExpiryTx(ctx context.Context, fn func(ledger.ExpiryTx) error) error {
	return m.InTx(ctx, func(ledger.Tx) error { return fn(m) })
}

func (m *memRepo) LockedPoints(ctx context.Context, userID string, now time.Time) (int, error) {
	_, locked, _, err := m.Wallet(ctx, userID, now)
	return locked, err
}

func (m *memRepo) ExpiryCount(_ context.Context, userID string) (int, error) {
	n := 0
	for _, e := range m.entries {
		if e.UserID == userID && e.Type == ledger.TypeExpiry {
			n++
		}
	}
	return n, nil
}

// laoAt is a Lao wall-clock instant.
func laoAt(y int, mo time.Month, d, h int) time.Time {
	return time.Date(y, mo, d, h, 0, 0, 0, time.FixedZone("Asia/Vientiane", 7*3600))
}

// Whole Lao dates count: activity at 23:30 Lao on 8 Dec 2025 (16:30 UTC, still 8 Dec in UTC too)
// and at 00:30 Lao on 9 Dec 2025 (17:30 UTC on 8 Dec) fall on different sides of the 8 Dec 2026
// cutoff although their UTC dates are the same.
func TestExpiryCutoffLaoDate(t *testing.T) {
	now := laoAt(2026, time.December, 8, 4)
	cutoff, end := ledger.ExpiryCutoff(now, 12)
	if want := laoAt(2025, time.December, 9, 0).UTC(); !cutoff.Equal(want) {
		t.Fatalf("cutoff %v, want %v", cutoff, want)
	}
	if end.Format(time.DateOnly) != "2025-12-08" {
		t.Errorf("window end %v", end)
	}
	lateOnDay := laoAt(2025, time.December, 8, 23).Add(30 * time.Minute)
	earlyNextDay := laoAt(2025, time.December, 9, 0).Add(30 * time.Minute)
	if lateOnDay.UTC().YearDay() != earlyNextDay.UTC().YearDay() {
		t.Fatal("test setup: both instants should share a UTC date")
	}
	if !lateOnDay.Before(cutoff) || earlyNextDay.Before(cutoff) {
		t.Errorf("Lao 8 Dec must expire, Lao 9 Dec must not (cutoff %v)", cutoff)
	}
	// 00:30 Lao on 9 Dec 2026 is 17:30 UTC on 8 Dec: the run is on Lao 9 Dec, so Lao 9 Dec 2025 expires.
	if c, _ := ledger.ExpiryCutoff(laoAt(2026, time.December, 9, 0).Add(30*time.Minute), 12); !earlyNextDay.Before(c) {
		t.Errorf("run on Lao 9 Dec: cutoff %v must pass Lao 9 Dec 2025", c)
	}
}

func TestExpiryRuleKey(t *testing.T) {
	if got := ledger.ExpiryRuleKey("42", 1); got != "wallet:42:expiry:42:1" {
		t.Errorf("%s, want the Spec B.1 example", got)
	}
}

// seedWallet gives user a balance from one earn at at (activity), as the API would.
func seedWallet(m *memRepo, user string, balance int, at time.Time) {
	at = at.UTC()
	m.entries = append(m.entries, ledger.NewEntry{UserID: user, Type: ledger.TypeEarn, Amount: balance, RuleKey: "seed:" + user, CreatedAt: at})
	m.wallets[user] = ledger.Wallet{UserID: user, Balance: balance, LastActivityAt: &at}
}

var expiryNow = laoAt(2026, time.December, 8, 4)

func expirer(m *memRepo) *ledger.Expirer {
	return ledger.NewExpirer(m, func() time.Time { return expiryNow })
}

func TestExpiryInactiveOnly(t *testing.T) {
	m := newMemRepo()
	seedWallet(m, "old", 120, laoAt(2025, time.November, 1, 10))
	seedWallet(m, "edge", 30, laoAt(2025, time.December, 8, 23))
	seedWallet(m, "active", 50, laoAt(2025, time.December, 9, 1))
	m.wallets["empty"] = ledger.Wallet{UserID: "empty", LastActivityAt: m.wallets["old"].LastActivityAt}

	r, err := expirer(m).Run(context.Background(), ledger.ExpiryOptions{Months: 12, MaxUsers: 100, Apply: true})
	if err != nil {
		t.Fatal(err)
	}
	if r.Expired != 2 || r.ExpiredPoints != 150 || r.Capped {
		t.Fatalf("run %+v", r)
	}
	for user, want := range map[string]int{"old": 0, "edge": 0, "active": 50, "empty": 0} {
		if got := m.wallets[user].Balance; got != want {
			t.Errorf("%s balance %d, want %d", user, got, want)
		}
	}
	var keys []string
	for _, e := range m.entries {
		if e.Type == ledger.TypeExpiry {
			keys = append(keys, e.RuleKey)
			if e.SourceType != ledger.SourceWallet || e.FundedBy != ledger.FundedTripbuddy || e.Category != "" {
				t.Errorf("entry %+v", e)
			}
		}
	}
	slices.Sort(keys)
	if !slices.Equal(keys, []string{"wallet:edge:expiry:edge:1", "wallet:old:expiry:old:1"}) {
		t.Errorf("keys %v", keys)
	}
	// Expiry is not activity (money rule 9): last_activity_at stays.
	if got := m.wallets["old"].LastActivityAt; !got.Equal(laoAt(2025, time.November, 1, 10)) {
		t.Errorf("last_activity_at moved to %v", got)
	}
}

// A second run finds nothing (balances are 0); a user who earns again and goes quiet again gets seq 2.
func TestExpiryIdempotentRerun(t *testing.T) {
	m := newMemRepo()
	seedWallet(m, "u", 80, laoAt(2025, time.January, 5, 9))
	x := expirer(m)
	opts := ledger.ExpiryOptions{Months: 12, MaxUsers: 100, Apply: true}
	if r, err := x.Run(context.Background(), opts); err != nil || r.Expired != 1 {
		t.Fatalf("first run %+v %v", r, err)
	}
	n := len(m.entries)
	if r, err := x.Run(context.Background(), opts); err != nil || r.Due != 0 || r.Expired != 0 || len(m.entries) != n {
		t.Fatalf("re-run %+v %v, entries %d → %d", r, err, n, len(m.entries))
	}
	at := laoAt(2025, time.March, 1, 9).UTC()
	m.entries = append(m.entries, ledger.NewEntry{UserID: "u", Type: ledger.TypeEarn, Amount: 5, RuleKey: "seed2", CreatedAt: at})
	m.wallets["u"] = ledger.Wallet{UserID: "u", Balance: 5, LastActivityAt: &at}
	if r, err := x.Run(context.Background(), opts); err != nil || r.Expired != 1 {
		t.Fatalf("second expiry %+v %v", r, err)
	}
	if last := m.entries[len(m.entries)-1]; last.RuleKey != "wallet:u:expiry:u:2" || last.Amount != -5 {
		t.Errorf("second expiry %+v", last)
	}
}

func TestExpiryDryRunWritesNothing(t *testing.T) {
	m := newMemRepo()
	seedWallet(m, "a", 10, laoAt(2025, time.June, 1, 9))
	seedWallet(m, "b", 25, laoAt(2025, time.July, 1, 9))
	n := len(m.entries)
	r, err := expirer(m).Run(context.Background(), ledger.ExpiryOptions{Months: 12, MaxUsers: 100})
	if err != nil {
		t.Fatal(err)
	}
	if r.Due != 2 || r.DuePoints != 35 || r.Expired != 0 || len(m.entries) != n || m.wallets["a"].Balance != 10 {
		t.Errorf("dry run %+v, entries %d → %d", r, n, len(m.entries))
	}
}

func TestExpiryCap(t *testing.T) {
	m := newMemRepo()
	for _, u := range []string{"a", "b", "c"} {
		seedWallet(m, u, 10, laoAt(2025, time.June, 1, 9))
	}
	x := expirer(m)
	opts := ledger.ExpiryOptions{Months: 12, MaxUsers: 2, Apply: true}
	r, err := x.Run(context.Background(), opts)
	if err != nil || r.Expired != 2 || !r.Capped || m.wallets["c"].Balance != 10 {
		t.Fatalf("capped run %+v %v", r, err)
	}
	if r, err = x.Run(context.Background(), opts); err != nil || r.Expired != 1 || r.Capped || m.wallets["c"].Balance != 0 {
		t.Fatalf("next run %+v %v", r, err)
	}
}

// Spec B.2: under the lock, a user whose last activity moved or who holds locked points is skipped.
func TestExpirySkipsChangedUnderLock(t *testing.T) {
	m := newMemRepo()
	seedWallet(m, "moved", 10, laoAt(2025, time.June, 1, 9))
	seedWallet(m, "locked", 10, laoAt(2025, time.June, 1, 9))
	lockUntil := expiryNow.Add(time.Hour).UTC()
	m.entries = append(m.entries, ledger.NewEntry{UserID: "locked", Type: ledger.TypeRefund, Amount: 4, RuleKey: "r", SpendableAfter: &lockUntil})
	m.onLock = func() {
		if w := m.wallets["moved"]; w.LastActivityAt.Equal(laoAt(2025, time.June, 1, 9)) {
			at := expiryNow.UTC()
			w.LastActivityAt = &at
			m.wallets["moved"] = w
		}
	}
	r, err := expirer(m).Run(context.Background(), ledger.ExpiryOptions{Months: 12, MaxUsers: 10, Apply: true})
	if err != nil {
		t.Fatal(err)
	}
	if r.Expired != 0 || r.SkippedActive != 1 || r.SkippedLocked != 1 || m.wallets["locked"].Balance != 10 {
		t.Errorf("run %+v", r)
	}
}

func TestExpiryRefusesOnMismatch(t *testing.T) {
	m := newMemRepo()
	seedWallet(m, "a", 10, laoAt(2025, time.June, 1, 9))
	m.mismatches = []ledger.WalletMismatch{{UserID: "a"}}
	n := len(m.entries)
	_, err := expirer(m).Run(context.Background(), ledger.ExpiryOptions{Months: 12, MaxUsers: 10, Apply: true})
	if !errors.Is(err, ledger.ErrExpiryRefused) || len(m.entries) != n {
		t.Errorf("err %v, entries %d → %d", err, n, len(m.entries))
	}
}

// With the shadow on, the expiry empties every funder account (design §6: each to end:expired).
func TestExpiryShadowEmptiesFunders(t *testing.T) {
	m := newMemRepo()
	m.shadow = true
	seedWallet(m, "u", 30, laoAt(2025, time.June, 1, 9))
	m.funders["u"] = []ledger.FunderBalance{
		{Funder: ledger.FundedTripbuddy, LaoDay: ledger.OpeningDay, Balance: 10},
		{Funder: "sponsor:cola", LaoDay: time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC), Balance: 20},
	}
	if _, err := expirer(m).Run(context.Background(), ledger.ExpiryOptions{Months: 12, MaxUsers: 10, Apply: true}); err != nil {
		t.Fatal(err)
	}
	for _, b := range m.funders["u"] {
		if b.Balance != 0 {
			t.Errorf("funder %s left %d", b.Funder, b.Balance)
		}
	}
	if mm, _ := m.FunderMismatches(context.Background()); len(mm) != 0 || len(m.gaps) != 0 {
		t.Errorf("mismatches %v gaps %v", mm, m.gaps)
	}
}

func TestExpiryOptionsRefused(t *testing.T) {
	for _, o := range []ledger.ExpiryOptions{{Months: 0, MaxUsers: 1}, {Months: 12, MaxUsers: 0}} {
		if _, err := expirer(newMemRepo()).Run(context.Background(), o); err == nil {
			t.Errorf("%+v accepted", o)
		}
	}
}

// Month ends clamp to the last day of the earlier month, so expiry is never early.
func TestExpiryCutoffMonthEnds(t *testing.T) {
	for _, c := range []struct {
		run    time.Time
		months int
		end    string
	}{
		{laoAt(2028, time.February, 29, 4), 12, "2027-02-28"},
		{laoAt(2027, time.March, 31, 4), 1, "2027-02-28"},
		{laoAt(2028, time.January, 31, 4), 12, "2027-01-31"},
		{laoAt(2029, time.February, 28, 4), 12, "2028-02-28"},
		{laoAt(2029, time.March, 1, 4), 12, "2028-03-01"},
	} {
		if _, end := ledger.ExpiryCutoff(c.run, c.months); end.Format(time.DateOnly) != c.end {
			t.Errorf("run %v months %d: window end %v, want %s", c.run, c.months, end, c.end)
		}
	}
	expires := func(activity, run time.Time) bool {
		cutoff, _ := ledger.ExpiryCutoff(run, 12)
		return activity.Before(cutoff)
	}
	jan31 := laoAt(2027, time.January, 31, 15)
	if expires(jan31, laoAt(2028, time.January, 30, 4)) || !expires(jan31, laoAt(2028, time.January, 31, 4)) {
		t.Error("activity 31 Jan 2027 must expire on 31 Jan 2028, not before")
	}
	feb29 := laoAt(2028, time.February, 29, 15)
	if expires(feb29, laoAt(2029, time.February, 28, 4)) || !expires(feb29, laoAt(2029, time.March, 1, 4)) {
		t.Error("activity 29 Feb 2028 must expire on 1 Mar 2029, not before")
	}
}
