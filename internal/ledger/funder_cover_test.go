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

var postAt = time.Date(2026, 12, 3, 3, 0, 0, 0, time.UTC)

func postIn(repo *memRepo, e ledger.NewEntry) (ledger.Posted, error) {
	svc := ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return postAt })
	var p ledger.Posted
	err := repo.InTx(context.Background(), func(tx ledger.Tx) error {
		var err error
		p, err = svc.PostEntry(context.Background(), tx, e)
		return err
	})
	return p, err
}

func mustPost(t *testing.T, repo *memRepo, e ledger.NewEntry) ledger.Posted {
	t.Helper()
	p, err := postIn(repo, e)
	if err != nil {
		t.Fatalf("PostEntry(%s): %v", e.RuleKey, err)
	}
	return p
}

func earnEntry(key string, amount int, funder string) ledger.NewEntry {
	return ledger.NewEntry{UserID: "noy", Type: ledger.TypeEarn, Category: earn.CategoryPlay, Amount: amount, RuleKey: key, FundedBy: funder}
}

func debitEntry(typ, key string, amount int) ledger.NewEntry {
	return ledger.NewEntry{UserID: "noy", Type: typ, Amount: -amount, RuleKey: key, FundedBy: ledger.FundedTripbuddy, Reason: "Fraud"}
}

func funderSum(repo *memRepo, user string) int {
	n := 0
	for _, b := range repo.funders[user] {
		n += b.Balance
	}
	return n
}

func TestPostEntryRetryReturnsFirstResult(t *testing.T) {
	repo := newMemRepo()
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	e := earnEntry("earn:1", 10, ledger.FundedTripbuddy)
	e.ActionDay = day // a producer's own action day is kept
	first := mustPost(t, repo, e)
	again := mustPost(t, repo, e)
	if first.Duplicate || !again.Duplicate || again.Amount != 10 || again.Entry != first.Entry {
		t.Fatalf("first %+v, retry %+v", first, again)
	}
	if len(repo.entries) != 1 || repo.wallets["noy"].Balance != 10 || !repo.entries[0].ActionDay.Equal(day) {
		t.Fatalf("entries %+v, wallet %+v", repo.entries, repo.wallets["noy"])
	}
}

func TestPostEntryRefusesDebitBelowZero(t *testing.T) {
	repo := newMemRepo()
	mustPost(t, repo, earnEntry("earn:1", 10, ledger.FundedTripbuddy))
	_, err := postIn(repo, debitEntry(ledger.TypeSpend, "spend:1", 11))
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != "INSUFFICIENT_BALANCE" {
		t.Fatalf("spend 11 of 10: %v, want INSUFFICIENT_BALANCE", err)
	}
	if len(repo.entries) != 1 || repo.wallets["noy"].Balance != 10 {
		t.Fatalf("refused spend left entries %d, wallet %+v", len(repo.entries), repo.wallets["noy"])
	}
}

func TestPostEntryTakeBackClampsAndWritesOffOnce(t *testing.T) {
	repo := newMemRepo()
	mustPost(t, repo, earnEntry("earn:1", 30, ledger.FundedTripbuddy))
	if p := mustPost(t, repo, debitEntry(ledger.TypeTakeBack, "tb:1", 100)); p.Amount != -30 || p.WrittenOff != 70 {
		t.Fatalf("take-back 100 of 30: %+v", p)
	}
	if p := mustPost(t, repo, debitEntry(ledger.TypeTakeBack, "tb:1", 100)); !p.Duplicate || p.WrittenOff != 70 {
		t.Fatalf("retry: %+v", p)
	}
	// Balance 0: no entry at all, only the write-off, still recognised on retry.
	if p := mustPost(t, repo, debitEntry(ledger.TypeTakeBack, "tb:2", 5)); p.Amount != 0 || p.WrittenOff != 5 || p.Entry.ID != 0 {
		t.Fatalf("clamped to nothing: %+v", p)
	}
	if p := mustPost(t, repo, debitEntry(ledger.TypeTakeBack, "tb:2", 5)); !p.Duplicate || p.WrittenOff != 5 {
		t.Fatalf("retry of clamped to nothing: %+v", p)
	}
	if len(repo.entries) != 2 || len(repo.writeOffs) != 2 || repo.wallets["noy"].Balance != 0 {
		t.Fatalf("entries %d, write-offs %+v, wallet %+v", len(repo.entries), repo.writeOffs, repo.wallets["noy"])
	}
}

// Any failing step rolls back the whole write: wallet, entries, write-offs and funder accounts.
func TestPostEntryFailureRollsBackEverything(t *testing.T) {
	for _, c := range []struct {
		failOn string
		entry  ledger.NewEntry
		setup  func(*memRepo)
	}{
		{"LockWallet", earnEntry("e", 5, ledger.FundedTripbuddy), nil},
		{"PriorPosting", earnEntry("e", 5, ledger.FundedTripbuddy), nil},
		{"InsertWriteOff", debitEntry(ledger.TypeTakeBack, "tb", 50), nil},
		{"InsertEntry", earnEntry("e", 5, ledger.FundedTripbuddy), nil},
		{"ApplyToWallet", earnEntry("e", 5, ledger.FundedTripbuddy), nil},
		{"ShadowOn", earnEntry("e", 5, ledger.FundedTripbuddy), nil},
		{"LockFunderAccounts", earnEntry("e", 5, ledger.FundedTripbuddy), nil},
		{"CreditFunder", earnEntry("e", 5, ledger.FundedTripbuddy), nil},
		{"CreditFunder", earnEntry("e", 5, ledger.FundedTripbuddy), func(m *memRepo) { delete(m.funders, "noy") }}, // opening
		{"DebitFunder", debitEntry(ledger.TypeSpend, "s", 3), nil},
		{"InsertShadowGap", debitEntry(ledger.TypeTakeBack, "tb", 3), func(m *memRepo) { m.funders["noy"][0].Balance = 0 }},
		{"InsertEntryMoves", earnEntry("e", 5, ledger.FundedTripbuddy), nil},
		{"InsertEntryMoves", debitEntry(ledger.TypeSpend, "s", 3), nil},
	} {
		repo := newMemRepo()
		repo.shadow = true
		mustPost(t, repo, earnEntry("seed", 10, ledger.FundedTripbuddy))
		if c.setup != nil {
			c.setup(repo)
		}
		funders := funderSum(repo, "noy")
		repo.failOn = c.failOn
		if _, err := postIn(repo, c.entry); !errors.Is(err, errFail) {
			t.Errorf("%s: err %v, want errFail", c.failOn, err)
		}
		if len(repo.entries) != 1 || repo.wallets["noy"].Balance != 10 || len(repo.writeOffs) != 0 ||
			funderSum(repo, "noy") != funders || len(repo.gaps) != 0 || len(repo.moves) != 1 {
			t.Errorf("%s: not rolled back: entries %d wallet %+v write-offs %d funders %d gaps %d moves %d",
				c.failOn, len(repo.entries), repo.wallets["noy"], len(repo.writeOffs), funderSum(repo, "noy"), len(repo.gaps), len(repo.moves))
		}
	}
}

// A user with points from before the switch opens them as one spendable TripBuddy account on
// OpeningDay, next to the new entry's own account.
func TestShadowOpensPreSwitchBalance(t *testing.T) {
	repo := newMemRepo()
	mustPost(t, repo, earnEntry("earn:1", 10, ledger.FundedTripbuddy)) // switch off
	if len(repo.funders) != 0 {
		t.Fatalf("switch off wrote %+v", repo.funders)
	}
	repo.shadow = true
	mustPost(t, repo, earnEntry("earn:2", 20, ledger.SponsorFunder("s_cola")))
	got := repo.funders["noy"]
	if len(got) != 2 || got[0].Funder != ledger.FundedTripbuddy || !got[0].LaoDay.Equal(ledger.OpeningDay) ||
		got[0].Balance != 10 || got[0].SpendableAfter != nil || got[1].Funder != "sponsor:s_cola" || got[1].Balance != 20 {
		t.Fatalf("funder accounts %+v", got)
	}
}

// Shadow behind A: the debit A booked is never refused; what the accounts lack becomes a short gap.
func TestShadowShortfallRecordsGap(t *testing.T) {
	repo := newMemRepo()
	repo.shadow = true
	mustPost(t, repo, earnEntry("earn:1", 10, ledger.FundedTripbuddy))
	repo.funders["noy"][0].Balance = 3
	p := mustPost(t, repo, debitEntry(ledger.TypeAdmin, "adj:1", 5))
	if p.Amount != -5 || repo.wallets["noy"].Balance != 5 || funderSum(repo, "noy") != 0 {
		t.Fatalf("posted %+v, wallet %+v, funders %d", p, repo.wallets["noy"], funderSum(repo, "noy"))
	}
	if len(repo.gaps) != 1 || repo.gaps[0].Reason != ledger.GapShort || repo.gaps[0].Missing != 2 || repo.gaps[0].EntryID != p.Entry.ID {
		t.Fatalf("gaps %+v", repo.gaps)
	}
	sum, err := ledger.ReconcileFunders(context.Background(), repo, time.Time{})
	if err != nil || sum.OK() || len(sum.Mismatches) != 1 || sum.Mismatches[0].FunderBalance != 0 || sum.Mismatches[0].WalletBalance != 5 || len(sum.Gaps) != 1 {
		t.Fatalf("reconcile: %+v %v", sum, err)
	}
}

func TestReconcileFunders(t *testing.T) {
	ctx := context.Background()
	repo := newMemRepo()
	repo.shadow = true
	mustPost(t, repo, earnEntry("earn:1", 10, ledger.FundedTripbuddy))
	if sum, err := ledger.ReconcileFunders(ctx, repo, time.Time{}); err != nil || !sum.OK() {
		t.Fatalf("consistent: %+v %v", sum, err)
	}
	// A negative account is a finding even when the sum matches.
	repo.funders["noy"] = append(repo.funders["noy"], ledger.FunderBalance{Funder: "sponsor:s_cola", LaoDay: postAt, Balance: -2})
	repo.funders["noy"][0].Balance = 12
	sum, err := ledger.ReconcileFunders(ctx, repo, time.Time{})
	if err != nil || sum.OK() || len(sum.Mismatches) != 1 || sum.Mismatches[0].NegativeAccounts != 1 {
		t.Fatalf("negative: %+v %v", sum, err)
	}
	for _, method := range []string{"InSnapshot", "ShadowOn", "FunderMismatches", "ShadowGaps"} {
		repo.failOn = method
		if _, err := ledger.ReconcileFunders(ctx, repo, time.Time{}); !errors.Is(err, errFail) {
			t.Errorf("%s failing: %v", method, err)
		}
	}
}

// With the switch off in the snapshot nothing is checked, however far the accounts are off.
func TestReconcileFundersSkipsWhileOff(t *testing.T) {
	repo := newMemRepo()
	repo.funders["noy"] = []ledger.FunderBalance{{Funder: ledger.FundedTripbuddy, LaoDay: ledger.OpeningDay, Balance: 7}}
	sum, err := ledger.ReconcileFunders(context.Background(), repo, time.Time{}) // repo.shadow false: off
	if err != nil || !sum.Skipped || !sum.OK() || len(sum.Gaps) != 0 {
		t.Fatalf("switch off: %+v %v", sum, err)
	}
	repo.shadow = true
	if sum, err := ledger.ReconcileFunders(context.Background(), repo, time.Time{}); err != nil || sum.Skipped || sum.OK() {
		t.Fatalf("switch on: %+v %v", sum, err)
	}
}

func TestDrawMovesEdges(t *testing.T) {
	end := mustAcct(t, "end:taken_back")
	cola := ledger.SponsorFunder("s_cola")
	draws := []ledger.Draw{
		{Funder: cola, LaoDay: day1, Amount: 4},
		{Funder: ledger.FundedTripbuddy, LaoDay: day1, Amount: 3},
		{Funder: cola, LaoDay: day2, Amount: 6},
	}
	moves, err := ledger.DrawMoves("noy", draws, end)
	if err != nil || len(moves) != 2 || moves[0].From.String() != "user:noy:sponsor:s_cola" || moves[0].Amount != 10 || moves[1].Amount != 3 {
		t.Fatalf("days of one funder must merge into one move: %+v %v", moves, err)
	}
	if _, err := ledger.DrawMoves("n:oy", draws, end); !errors.Is(err, ledger.ErrAccountKey) {
		t.Errorf("bad user id: %v", err)
	}
	if _, err := ledger.DrawMoves("noy", []ledger.Draw{{Funder: cola, LaoDay: day1}}, end); !errors.Is(err, ledger.ErrMoveAmount) {
		t.Errorf("zero draw: %v", err)
	}
	if _, err := ledger.DrawMoves("noy", draws, mustAcct(t, "user:ken:tripbuddy")); !errors.Is(err, ledger.ErrMoveUserToUser) {
		t.Errorf("to another user: %v", err)
	}
}

func TestTakeRefusesBadInput(t *testing.T) {
	accts := []ledger.FunderBalance{{Funder: ledger.FundedTripbuddy, LaoDay: day1, Balance: 5}}
	if _, _, err := ledger.RuleVersion(0).Take(accts, 1); !errors.Is(err, ledger.ErrRuleVersion) {
		t.Errorf("Take v0: %v", err)
	}
	if _, _, err := ledger.RuleVersion(9).TakeFirst(ledger.FundedTripbuddy, time.Time{}, accts, 1); !errors.Is(err, ledger.ErrRuleVersion) {
		t.Errorf("TakeFirst v9: %v", err)
	}
	if _, _, err := ledger.SponsorFirst.TakeFirst(ledger.FundedTripbuddy, time.Time{}, accts, 0); !errors.Is(err, ledger.ErrDrawAmount) {
		t.Errorf("TakeFirst 0: %v", err)
	}
}

// A staff adjustment moves the funder accounts with the wallet when the switch is on, and a failing
// wallet or shadow step refuses the adjustment as a whole.
func TestApplyAdjustmentShadow(t *testing.T) {
	ctx := context.Background()
	apply := func(repo *memRepo, id string, amount int) error {
		svc := ledger.NewService(repo, nil, earn.Default, func() time.Time { return postAt })
		return repo.InTx(ctx, func(tx ledger.Tx) error {
			_, err := svc.ApplyAdjustment(ctx, tx, ledger.Adjustment{ID: id, UserID: "noy", Amount: amount, Reason: "Correction"})
			return err
		})
	}
	repo := newMemRepo()
	repo.shadow = true
	if err := apply(repo, "a1", 8); err != nil {
		t.Fatal(err)
	}
	if err := apply(repo, "a2", -3); err != nil {
		t.Fatal(err)
	}
	if funderSum(repo, "noy") != 5 || repo.wallets["noy"].Balance != 5 {
		t.Fatalf("funders %+v, wallet %+v", repo.funders["noy"], repo.wallets["noy"])
	}
	for _, method := range []string{"ApplyToWallet", "DebitFunder"} {
		repo.failOn = method
		if err := apply(repo, "a3-"+method, -1); !errors.Is(err, errFail) {
			t.Errorf("%s failing: %v", method, err)
		}
		if repo.wallets["noy"].Balance != 5 || funderSum(repo, "noy") != 5 || len(repo.entries) != 2 {
			t.Errorf("%s failing left wallet %+v funders %d entries %d", method, repo.wallets["noy"], funderSum(repo, "noy"), len(repo.entries))
		}
	}
}
