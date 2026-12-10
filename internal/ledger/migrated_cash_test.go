package ledger_test

import (
	"math"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
)

// TestDecideReturn is spec req. 3, 5 and 6: the first skip that applies, else min(migration,
// balance) LAK at 10 LAK a point rounded up.
func TestDecideReturn(t *testing.T) {
	deadline := time.Date(2027, 6, 16, 17, 0, 0, 0, time.UTC) // 2027-06-17 00:00 Lao
	before, at := deadline.Add(-time.Second), deadline
	due := func(f ledger.ReturnFacts) ledger.ReturnFacts { f.UserID = "u1"; return f }
	cases := []struct {
		name                       string
		f                          ledger.ReturnFacts
		skip                       string
		returned, points, rounding int64
	}{
		{"never a creator: all of it", due(ledger.ReturnFacts{MigrationLAK: 12_345, BalanceLAK: 12_345}), "", 12_345, 1_235, 5},
		{"whole points: no rounding", due(ledger.ReturnFacts{MigrationLAK: 50_000, BalanceLAK: 50_000}), "", 50_000, 5_000, 0},
		{"one LAK is one point", due(ledger.ReturnFacts{MigrationLAK: 1, BalanceLAK: 1}), "", 1, 1, 9},
		{"a deduction lowers it to the balance", due(ledger.ReturnFacts{MigrationLAK: 50_000, BalanceLAK: 30_001}), "", 30_001, 3_001, 9},
		{"earned view cash stays cash", due(ledger.ReturnFacts{MigrationLAK: 50_000, BalanceLAK: 80_000}), "", 50_000, 5_000, 0},
		{"payout-ready only at the deadline: too late", due(ledger.ReturnFacts{MigrationLAK: 100, BalanceLAK: 100, PayoutReadyFirstAt: &at}), "", 100, 10, 0},
		{"payout-ready before the deadline", ledger.ReturnFacts{MigrationLAK: 100, BalanceLAK: 100, PayoutReadyFirstAt: &before}, ledger.SkipQualified, 0, 0, 0},
		{"already returned", ledger.ReturnFacts{MigrationLAK: 100, BalanceLAK: 0, Returned: true}, ledger.SkipReturned, 0, 0, 0},
		{"banned", ledger.ReturnFacts{MigrationLAK: 100, BalanceLAK: 100, Banned: true}, ledger.SkipBanned, 0, 0, 0},
		{"deletion pending", ledger.ReturnFacts{MigrationLAK: 100, BalanceLAK: 100, Deleting: true}, ledger.SkipDeleted, 0, 0, 0},
		{"open hold", ledger.ReturnFacts{MigrationLAK: 100, BalanceLAK: 100, Held: true}, ledger.SkipHeld, 0, 0, 0},
		{"open payout line", ledger.ReturnFacts{MigrationLAK: 100, BalanceLAK: 100, OpenLine: true}, ledger.SkipOpenLine, 0, 0, 0},
		{"balance 0", ledger.ReturnFacts{MigrationLAK: 100, BalanceLAK: 0}, ledger.SkipNothingOwed, 0, 0, 0},
		{"balance below 0", ledger.ReturnFacts{MigrationLAK: 100, BalanceLAK: -5}, ledger.SkipNothingOwed, 0, 0, 0},
		{"no migration row", ledger.ReturnFacts{}, ledger.SkipNothingOwed, 0, 0, 0},
		{"returned beats qualified and banned", ledger.ReturnFacts{MigrationLAK: 100, Returned: true, Banned: true, PayoutReadyFirstAt: &before}, ledger.SkipReturned, 0, 0, 0},
		{"qualified beats banned", ledger.ReturnFacts{MigrationLAK: 100, BalanceLAK: 100, Banned: true, PayoutReadyFirstAt: &before}, ledger.SkipQualified, 0, 0, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, skip, err := ledger.DecideReturn(c.f, deadline)
			if err != nil || skip != c.skip {
				t.Fatalf("skip %q (%v), want %q", skip, err, c.skip)
			}
			if got.ReturnedLAK != c.returned || got.Points != c.points || got.RoundingLAK() != c.rounding {
				t.Errorf("returned %d LAK, %d points, rounding %d; want %d, %d, %d", got.ReturnedLAK, got.Points, got.RoundingLAK(),
					c.returned, c.points, c.rounding)
			}
			if c.skip == "" && got.UserID != "u1" {
				t.Errorf("user %q", got.UserID)
			}
		})
	}
	big := int64(math.MaxInt32)*10 + 1
	if _, _, err := ledger.DecideReturn(ledger.ReturnFacts{MigrationLAK: big, BalanceLAK: big}, deadline); err == nil {
		t.Error("points above the ledger's integer: want error")
	}
}
