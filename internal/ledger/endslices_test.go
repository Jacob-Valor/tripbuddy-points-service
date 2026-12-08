package ledger_test

import (
	"context"
	"errors"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
)

var (
	redeemed  = ledger.Account{Kind: ledger.KindEnd, Name: ledger.EndRedeemed}
	expired   = ledger.Account{Kind: ledger.KindEnd, Name: ledger.EndExpired}
	takenBack = ledger.Account{Kind: ledger.KindEnd, Name: ledger.EndTakenBack}
)

func userTB(id string) ledger.Account {
	return ledger.Account{Kind: ledger.KindUser, UserID: id, Funder: ledger.FundedTripbuddy}
}

func move(from, to ledger.Account, amount int) ledger.EntryMove {
	return ledger.EntryMove{Move: ledger.Move{From: from, To: to, Amount: amount}, Funder: ledger.FundedTripbuddy}
}

func TestEndChangeOneAccountPerEntry(t *testing.T) {
	cola := ledger.Account{Kind: ledger.KindUser, UserID: "noy", Funder: "sponsor:s_cola"}
	opening := ledger.Account{Kind: ledger.KindBudget, Name: ledger.OpeningBudget}
	for name, c := range map[string]struct {
		moves  []ledger.EntryMove
		end    ledger.Account
		change int
	}{
		"spend 20 / 480":       {[]ledger.EntryMove{move(cola, redeemed, 20), move(userTB("noy"), redeemed, 480)}, redeemed, 500},
		"expiry":               {[]ledger.EntryMove{move(userTB("noy"), expired, 30)}, expired, 30},
		"take-back":            {[]ledger.EntryMove{move(userTB("noy"), takenBack, 7)}, takenBack, 7},
		"refund after opening": {[]ledger.EntryMove{move(opening, userTB("noy"), 90), move(redeemed, userTB("noy"), 500)}, redeemed, -500},
		"lifted ban":           {[]ledger.EntryMove{move(takenBack, userTB("noy"), 12)}, takenBack, -12},
		"earn":                 {[]ledger.EntryMove{move(ledger.Account{Kind: ledger.KindBudget, Name: "games"}, userTB("noy"), 5)}, ledger.Account{}, 0},
	} {
		end, change, err := ledger.EndChange(c.moves)
		if err != nil || end != c.end || change != c.change {
			t.Errorf("%s: %v %d %v, want %v %d", name, end, change, err, c.end, c.change)
		}
	}
	if _, _, err := ledger.EndChange([]ledger.EntryMove{move(userTB("noy"), redeemed, 5), move(userTB("noy"), expired, 5)}); !errors.Is(err, ledger.ErrTwoEndAccounts) {
		t.Errorf("two end accounts: %v", err)
	}
}

func TestTakeEndHomeSliceFirst(t *testing.T) {
	bal := [ledger.Slices]int{3: 10, 5: 40, 9: 40}
	if take, missing := ledger.TakeEnd(bal, 3, 10); take != [ledger.Slices]int{3: 10} || missing != 0 {
		t.Errorf("home holds it: %v %d", take, missing)
	}
	// The home slice is short: the fullest slices give it, levelled; the home slice keeps its 10.
	if take, missing := ledger.TakeEnd(bal, 3, 20); take != [ledger.Slices]int{5: 10, 9: 10} || missing != 0 {
		t.Errorf("home short: %v %d", take, missing)
	}
	if take, missing := ledger.TakeEnd(bal, 3, 100); take != bal || missing != 10 {
		t.Errorf("account short: %v %d, want everything and 10 missing", take, missing)
	}
	if take, missing := ledger.TakeEnd([ledger.Slices]int{}, 3, 8); take != [ledger.Slices]int{} || missing != 8 {
		t.Errorf("empty: %v %d", take, missing)
	}
}

// TestTakeEndNeverBelowZero (money rule 2): whatever the slices hold, no slice gives more than it
// holds and what is taken plus what is missing is exactly the need.
func TestTakeEndNeverBelowZero(t *testing.T) {
	r := rand.New(rand.NewPCG(36, 16)) //nolint:gosec // fixed seed on purpose: the cases are the same every run
	for range 2000 {
		var bal [ledger.Slices]int
		total := 0
		for s := range bal {
			bal[s] = r.IntN(3) * r.IntN(60)
			total += bal[s]
		}
		home, need := r.IntN(ledger.Slices), 1+r.IntN(total+40)
		take, missing := ledger.TakeEnd(bal, home, need)
		got := 0
		for s := range bal {
			if take[s] < 0 || take[s] > bal[s] {
				t.Fatalf("TakeEnd(%v, %d, %d) = %v: slice %d below 0", bal, home, need, take, s)
			}
			got += take[s]
		}
		if got+missing != need || missing < 0 || (missing > 0 && got != total) {
			t.Fatalf("TakeEnd(%v, %d, %d) = %v, missing %d", bal, home, need, take, missing)
		}
	}
}

// endRepo is a memRepo with the shadow on; noy holds 20 sponsor and 480 TripBuddy points.
func endRepo(t *testing.T) *memRepo {
	t.Helper()
	repo := newMemRepo()
	repo.shadow = true
	mustPost(t, repo, earnEntry("earn:cola", 20, "sponsor:s_cola"))
	mustPost(t, repo, earnEntry("earn:tb", 480, ledger.FundedTripbuddy))
	return repo
}

func spendOf(user, key string, amount int) ledger.NewEntry {
	return ledger.NewEntry{UserID: user, Type: ledger.TypeSpend, Amount: -amount, RuleKey: key, FundedBy: ledger.FundedTripbuddy, Reason: "Voucher"}
}

func refundOf(user, key string, amount int) ledger.NewEntry {
	return ledger.NewEntry{UserID: user, Type: ledger.TypeRefund, Amount: amount, RuleKey: key, FundedBy: ledger.FundedTripbuddy, Reason: "Voucher refused"}
}

// otherUser is a user whose home slice is not noy's.
func otherUser(t *testing.T) string {
	t.Helper()
	for _, u := range []string{"lee", "kham", "vee", "bee"} {
		if ledger.HomeSlice(u) != ledger.HomeSlice("noy") {
			return u
		}
	}
	t.Fatal("every candidate shares noy's home slice")
	return ""
}

func assertEndsReconcile(t *testing.T, repo *memRepo) {
	t.Helper()
	sum, err := ledger.ReconcileEndAccounts(context.Background(), repo, time.Time{})
	if err != nil || !sum.OK() {
		t.Fatalf("end accounts: %+v %v", sum, err)
	}
}

func TestShadowSpendCreditsOneEndSlice(t *testing.T) {
	repo := endRepo(t)
	mustPost(t, repo, spendOf("noy", "spend:1", 500)) // 20 sponsor + 480 TripBuddy, both to end:redeemed
	want := [ledger.Slices]int{}
	want[ledger.HomeSlice("noy")] = 500
	if got := repo.ends["end:redeemed"]; got != want {
		t.Fatalf("end:redeemed = %v, want 500 on slice %d", got, ledger.HomeSlice("noy"))
	}
	if len(repo.endGaps) != 0 || repo.endLocks != 0 {
		t.Errorf("gaps %+v, locks %d", repo.endGaps, repo.endLocks)
	}
	assertEndsReconcile(t, repo)
}

// TestShadowRefundTakesHomeSliceThenFullest: every move out of an end account locks its 16 slices
// (never one slice first), then takes the home slice when it holds all of it, else the fullest.
func TestShadowRefundTakesHomeSliceThenFullest(t *testing.T) {
	repo := endRepo(t)
	home := ledger.HomeSlice("noy")
	mustPost(t, repo, spendOf("noy", "spend:1", 500))
	mustPost(t, repo, refundOf("noy", "refund:1", 200))
	if got := repo.ends["end:redeemed"]; got[home] != 300 || sum(got) != 300 || repo.endLocks != 1 {
		t.Fatalf("end:redeemed %v after a 200 refund, locks %d; want 300 left on the home slice, one lock of all 16", got, repo.endLocks)
	}
	// lee's points never reached the end in its own slice: the fullest slice (noy's) gives them.
	lee := otherUser(t)
	mustPost(t, repo, refundOf(lee, "refund:2", 100))
	if got := repo.ends["end:redeemed"]; got[home] != 200 || sum(got) != 200 || repo.endLocks != 2 || len(repo.endGaps) != 0 {
		t.Fatalf("end:redeemed %v, locks %d, gaps %+v", got, repo.endLocks, repo.endGaps)
	}
	assertEndsReconcile(t, repo)
}

// TestShadowRefundOfPreShadowSpendIsAGap: a spend made before the shadow never reached a slice; its
// refund takes what the slices hold and records the rest. A's refund is unchanged.
func TestShadowRefundOfPreShadowSpendIsAGap(t *testing.T) {
	repo := newMemRepo()
	mustPost(t, repo, earnEntry("earn:1", 500, ledger.FundedTripbuddy))
	mustPost(t, repo, spendOf("noy", "spend:1", 500)) // switch off: no move, no slice
	repo.shadow = true
	lee := otherUser(t) // lee spends 120 with the shadow on: 120 reach lee's slice
	earned := earnEntry("earn:lee", 120, ledger.FundedTripbuddy)
	earned.UserID = lee
	mustPost(t, repo, earned)
	mustPost(t, repo, spendOf(lee, "spend:lee", 120))
	p := mustPost(t, repo, refundOf("noy", "refund:1", 500))
	if p.Amount != 500 || repo.wallets["noy"].Balance != 500 {
		t.Fatalf("A's refund changed: %+v wallet %d", p, repo.wallets["noy"].Balance)
	}
	if got := repo.ends["end:redeemed"]; got != ([ledger.Slices]int{}) {
		t.Errorf("end:redeemed = %v, want every slice at 0", got)
	}
	if len(repo.endGaps) != 1 || repo.endGaps[0] != (ledger.EndSliceGap{EntryID: p.Entry.ID, Account: "end:redeemed", Missing: 380}) {
		t.Fatalf("gaps = %+v, want 380 missing for entry %d", repo.endGaps, p.Entry.ID)
	}
	assertEndsReconcile(t, repo)
}

// TestShadowRetryMovesNoEndSliceTwice (money rule 3): a retried rule_key moves no slice and writes
// no second gap.
func TestShadowRetryMovesNoEndSliceTwice(t *testing.T) {
	repo := endRepo(t)
	mustPost(t, repo, spendOf("noy", "spend:1", 500))
	if again := mustPost(t, repo, spendOf("noy", "spend:1", 500)); !again.Duplicate {
		t.Fatalf("retry: %+v", again)
	}
	if got := sum(repo.ends["end:redeemed"]); got != 500 {
		t.Fatalf("end:redeemed = %d after a retried spend, want 500", got)
	}
	lee := otherUser(t)
	mustPost(t, repo, refundOf(lee, "refund:1", 800)) // 500 from the slices, 300 a gap
	mustPost(t, repo, refundOf(lee, "refund:1", 800))
	if len(repo.endGaps) != 1 || repo.endGaps[0].Missing != 300 || sum(repo.ends["end:redeemed"]) != 0 {
		t.Fatalf("after a retried refund: gaps %+v, slices %v", repo.endGaps, repo.ends["end:redeemed"])
	}
	assertEndsReconcile(t, repo)
}

func TestShadowOffTouchesNoEndSlice(t *testing.T) {
	repo := newMemRepo() // switch off
	mustPost(t, repo, earnEntry("earn:1", 50, ledger.FundedTripbuddy))
	mustPost(t, repo, spendOf("noy", "spend:1", 30))
	mustPost(t, repo, refundOf("noy", "refund:1", 30))
	mustPost(t, repo, debitEntry(ledger.TypeTakeBack, "tb:1", 10))
	if len(repo.ends) != 0 || len(repo.endGaps) != 0 || repo.endLocks != 0 {
		t.Fatalf("switch off moved end slices: %v gaps %+v", repo.ends, repo.endGaps)
	}
}

// One transaction per write: an end slice that cannot be written rolls the whole entry back.
func TestEndSliceFailureRollsTheEntryBack(t *testing.T) {
	for _, c := range []struct {
		method string
		refund int // 0: a spend of 500 (credit); else a refund from a slice holding 500
	}{{"CreditEndSlice", 0}, {"LockEndSlices", 50}, {"DebitEndSlice", 50}, {"InsertEndSliceGap", 800}} {
		repo := endRepo(t)
		e := spendOf("noy", "spend:1", 500)
		if c.refund > 0 {
			mustPost(t, repo, e)
			e = refundOf(otherUser(t), "refund:1", c.refund)
		}
		entries, held := len(repo.entries), sum(repo.ends["end:redeemed"])
		repo.failOn = c.method
		if _, err := postIn(repo, e); !errors.Is(err, errFail) {
			t.Errorf("%s failing: %v", c.method, err)
		}
		if len(repo.entries) != entries || len(repo.endGaps) != 0 || sum(repo.ends["end:redeemed"]) != held {
			t.Errorf("%s failing left a write: entries %d gaps %+v", c.method, len(repo.entries), repo.endGaps)
		}
	}
}

func TestReconcileEndAccounts(t *testing.T) {
	ctx := context.Background()
	repo := endRepo(t)
	mustPost(t, repo, spendOf("noy", "spend:1", 500))
	mustPost(t, repo, refundOf(otherUser(t), "refund:1", 600)) // a gap of 100
	sum, err := ledger.ReconcileEndAccounts(ctx, repo, time.Time{})
	if err != nil || !sum.OK() || len(sum.Gaps) != 1 || sum.Gaps[0].Missing != 100 {
		t.Fatalf("consistent: %+v %v", sum, err)
	}
	b := repo.ends["end:expired"]
	b[4] = 3 // behind the shadow's back
	repo.ends["end:expired"] = b
	sum, err = ledger.ReconcileEndAccounts(ctx, repo, time.Time{})
	if err != nil || sum.OK() || sum.Mismatches[0] != (ledger.EndMismatch{Account: "end:expired", Slices: 3}) {
		t.Fatalf("mismatch: %+v %v", sum, err)
	}
	for _, method := range []string{"InSnapshot", "EndAccountMismatches", "EndSliceGaps"} {
		repo.failOn = method
		if _, err := ledger.ReconcileEndAccounts(ctx, repo, time.Time{}); !errors.Is(err, errFail) {
			t.Errorf("%s failing: %v", method, err)
		}
	}
}
