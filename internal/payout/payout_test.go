package payout

import (
	"testing"
	"time"
)

var lao = time.FixedZone("Asia/Vientiane", 7*3600)

var settings = Settings{MinimumLAK: 100_000, DeletionMinimumLAK: 20_000, CarryMonths: 6, BuildDay: 21,
	LaunchDay: time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC), Loc: lao}

var (
	jan       = time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	buildTime = time.Date(2027, 2, 21, 3, 0, 0, 0, time.UTC)
	account   = &Account{Bank: "BCEL", AccountName: "Noy", AccountNumber: "0101000123456789"}
	ready     = Facts{UserID: "u1", Creator: true, PayoutReady: true, OwedLAK: 150_000, OldestUnpaid: new(jan)}
)

func with(f Facts, change func(*Facts)) Facts {
	change(&f)
	return f
}

// TestDecideRules: the first rule that applies leaves the creator out (spec req. 4), in the order
// of the table; a creator none applies to gets a line of Owed(M) with its flags.
func TestDecideRules(t *testing.T) {
	for name, tc := range map[string]struct {
		kind   string
		f      Facts
		acct   *Account
		reason string
		line   *Line
	}{
		"no creators row":                 {KindMonthly, with(ready, func(f *Facts) { f.Creator, f.PayoutReady = false, false }), account, ReasonNotPayoutReady, nil},
		"not payout-ready, even held":     {KindMonthly, with(ready, func(f *Facts) { f.PayoutReady, f.Held = false, true }), account, ReasonNotPayoutReady, nil},
		"held before open line":           {KindMonthly, with(ready, func(f *Facts) { f.Held, f.OpenLineBatch = true, "b-0" }), account, ReasonHeld, nil},
		"open line elsewhere":             {KindMonthly, with(ready, func(f *Facts) { f.OpenLineBatch = "b-0" }), account, ReasonOpenLine, nil},
		"owes money":                      {KindMonthly, with(ready, func(f *Facts) { f.OwedLAK = -5_000 }), account, ReasonNothingOwed, nil},
		"nothing owed beats no account":   {KindExtra, with(ready, func(f *Facts) { f.OwedLAK = 0 }), nil, ReasonNothingOwed, nil},
		"final deletion below 20,000":     {KindExtra, with(ready, func(f *Facts) { f.OwedLAK, f.DeletionFinal = 19_999, true }), account, ReasonDeletedBelowMinimum, nil},
		"monthly below the minimum":       {KindMonthly, with(ready, func(f *Facts) { f.OwedLAK, f.OldestUnpaid = 99_999, new(jan.AddDate(0, -4, 0)) }), account, ReasonBelowMinimum, nil},
		"below the minimum, no account":   {KindMonthly, with(ready, func(f *Facts) { f.OwedLAK = 50_000 }), nil, ReasonBelowMinimum, nil},
		"no verified account":             {KindMonthly, ready, nil, ReasonNoBankAccount, nil},
		"separators, fewer than 4 digits": {KindMonthly, ready, &Account{Bank: "BCEL", AccountNumber: "1-2-3"}, ReasonNoBankAccount, nil},
		"account number without 4 digits": {KindMonthly, ready, &Account{Bank: "BCEL", AccountNumber: "123"}, ReasonNoBankAccount, nil},
		"paid":                            {KindMonthly, ready, account, "", &Line{GrossLAK: 150_000, NetLAK: 150_000}},
		"exactly the minimum":             {KindMonthly, with(ready, func(f *Facts) { f.OwedLAK = 100_000 }), account, "", &Line{GrossLAK: 100_000, NetLAK: 100_000}},
		"carried six months (M-5)":        {KindMonthly, with(ready, func(f *Facts) { f.OwedLAK, f.OldestUnpaid = 30_000, new(jan.AddDate(0, -5, 0)) }), account, "", &Line{GrossLAK: 30_000, NetLAK: 30_000, PaidAnyway: true}},
		"final deletion at 20,000":        {KindMonthly, with(ready, func(f *Facts) { f.OwedLAK, f.DeletionFinal = 20_000, true }), account, "", &Line{GrossLAK: 20_000, NetLAK: 20_000, Deletion: true}},
		"extra ignores the minimum":       {KindExtra, with(ready, func(f *Facts) { f.OwedLAK = 7_000 }), account, "", &Line{GrossLAK: 7_000, NetLAK: 7_000, Late: true}},
		"released hold shown to approver": {KindMonthly, with(ready, func(f *Facts) { f.ReleasedHoldID = "h-1" }), account, "", &Line{GrossLAK: 150_000, NetLAK: 150_000, ReleasedHoldID: new("h-1")}},
	} {
		t.Run(name, func(t *testing.T) {
			d := settings.decide(tc.kind, jan, tc.f, tc.acct, buildTime)
			if d.Reason != tc.reason {
				t.Fatalf("reason = %q, want %q", d.Reason, tc.reason)
			}
			if tc.line == nil {
				if d.Line != nil {
					t.Fatalf("line = %+v, want none", d.Line)
				}
				return
			}
			want := *tc.line
			want.UserID, want.Bank, want.AccountLast4, want.Status = "u1", "BCEL", "6789", LineOpen
			got := *d.Line
			if (got.ReleasedHoldID == nil) != (want.ReleasedHoldID == nil) || (got.ReleasedHoldID != nil && *got.ReleasedHoldID != *want.ReleasedHoldID) {
				t.Fatalf("released hold = %v, want %v", got.ReleasedHoldID, want.ReleasedHoldID)
			}
			got.ReleasedHoldID, want.ReleasedHoldID = nil, nil
			if got != want {
				t.Errorf("line = %+v\nwant   %+v", got, want)
			}
		})
	}
}

// TestOwedMigratedCashRule (spec req. 2): from CREATOR_LAUNCH_DAY + 6 months (2027-06-17 00:00
// Lao), the migration rows of a creator not payout-ready before it belong to points, unless intent
// 0046 already returned them.
func TestOwedMigratedCashRule(t *testing.T) {
	deadline := time.Date(2027, 6, 16, 17, 0, 0, 0, time.UTC)
	f := Facts{OwedLAK: 500_000, MigrationLAK: 300_000}
	for name, tc := range map[string]struct {
		f    Facts
		now  time.Time
		want int64
	}{
		"before the deadline":                    {f, deadline.Add(-time.Second), 500_000},
		"never payout-ready, at the deadline":    {f, deadline, 200_000},
		"ready only at the deadline":             {with(f, func(f *Facts) { f.PayoutReadyFirstAt = new(deadline) }), deadline.Add(time.Hour), 200_000},
		"ready a second before the deadline":     {with(f, func(f *Facts) { f.PayoutReadyFirstAt = new(deadline.Add(-time.Second)) }), deadline.Add(time.Hour), 500_000},
		"returned to points by 0046 (to_points)": {with(f, func(f *Facts) { f.ToPoints = true }), deadline.Add(time.Hour), 500_000},
	} {
		if got := settings.Owed(tc.f, tc.now); got != tc.want {
			t.Errorf("%s: Owed = %d, want %d", name, got, tc.want)
		}
	}
}

// TestAccountLast4: the line stores the last 4 digits of identity's number; separators are not
// digits, and a number with fewer than 4 digits has no last 4 (no_bank_account).
func TestAccountLast4(t *testing.T) {
	for number, want := range map[string]string{
		"0101000123456789": "6789",
		"0100-1234-5":      "2345",
		"0100 1234 5678":   "5678",
		"1234":             "1234",
		"12-3":             "",
		"123":              "",
		"":                 "",
	} {
		if got := (Account{AccountNumber: number}).last4(); got != want {
			t.Errorf("last4(%q) = %q, want %q", number, got, want)
		}
	}
}

// A monthly batch for M opens on the 21st of M+1 at 00:00 Lao time, not UTC.
func TestBuildOpensOnTheLaoBuildDay(t *testing.T) {
	want := time.Date(2027, 2, 20, 17, 0, 0, 0, time.UTC)
	if got := settings.buildOpens(jan); !got.Equal(want) {
		t.Errorf("January opens %v, want %v", got, want)
	}
	if got := settings.buildOpens(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)); !got.Equal(time.Date(2027, 1, 20, 17, 0, 0, 0, time.UTC)) {
		t.Errorf("December opens %v", got)
	}
}
