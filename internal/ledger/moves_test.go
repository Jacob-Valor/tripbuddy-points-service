package ledger_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
)

// row is a stored move as text, for comparing whole move lists.
type row struct {
	entry         int64
	seq           int
	from, to      string
	funder        string
	amount        int
	ruleVersion   ledger.RuleVersion
	sameTimeAsRow bool
}

func movesOf(repo *memRepo, entry int64) []row {
	var out []row
	for _, m := range repo.moves {
		if m.EntryID == entry {
			out = append(out, row{m.EntryID, m.Seq, m.From.String(), m.To.String(), m.Funder, m.Amount, m.RuleVersion,
				m.At.Equal(repo.entries[m.EntryID-1].CreatedAt)})
		}
	}
	return out
}

func equalRows(a, b []row) bool { return slices.Equal(a, b) }

// Design §6: a TripBuddy earn moves from its category budget, a sponsor earn from the sponsor's
// account; a 500 spend of S_cola 20 + TripBuddy 480 is paid sponsor first (v1) into end:redeemed,
// stamped rule_version 1. Money rule 3: the retried spend writes no move again. Reconcile finds
// every funder account equal to its moves.
func TestShadowMovesEarnSponsorSpend(t *testing.T) {
	repo := newMemRepo()
	repo.shadow = true
	mustPost(t, repo, ledger.NewEntry{UserID: "noy", Type: ledger.TypeEarn, Category: earn.CategoryCreate, Amount: 480,
		RuleKey: "earn:1", FundedBy: ledger.FundedTripbuddy})
	mustPost(t, repo, earnEntry("earn:2", 20, ledger.SponsorFunder("s_cola")))
	spend := mustPost(t, repo, debitEntry(ledger.TypeSpend, "spend:1", 500))

	want := map[int64][]row{
		1: {{1, 1, "budget:content", "user:noy:tripbuddy", "tripbuddy", 480, 0, true}},
		2: {{2, 1, "sponsor:s_cola", "user:noy:sponsor:s_cola", "sponsor:s_cola", 20, 0, true}},
		3: {
			{3, 1, "user:noy:sponsor:s_cola", "end:redeemed", "sponsor:s_cola", 20, ledger.SponsorFirst, true},
			{3, 2, "user:noy:tripbuddy", "end:redeemed", "tripbuddy", 480, ledger.SponsorFirst, true},
		},
	}
	for id, w := range want {
		if got := movesOf(repo, id); !equalRows(got, w) {
			t.Errorf("entry %d moves %+v, want %+v", id, got, w)
		}
	}
	if again := mustPost(t, repo, debitEntry(ledger.TypeSpend, "spend:1", 500)); !again.Duplicate || again.Entry != spend.Entry {
		t.Fatalf("retry: %+v", again)
	}
	if len(repo.moves) != 4 {
		t.Fatalf("%d moves after the retry, want 4", len(repo.moves))
	}
	sum, err := ledger.ReconcileFunders(context.Background(), repo, time.Time{})
	if err != nil || !sum.OK() {
		t.Fatalf("reconcile: %v %+v", err, sum)
	}
}

// Each kind of entry moves between the user account and the account design §6 names, and a debit
// clamped by A moves only what it took.
func TestShadowMoveAccounts(t *testing.T) {
	cola := ledger.SponsorFunder("s_cola")
	for _, c := range []struct {
		name  string
		entry ledger.NewEntry
		want  []row
	}{
		{"take-back", debitEntry(ledger.TypeTakeBack, "x", 4),
			[]row{{3, 1, "user:noy:tripbuddy", "end:taken_back", "tripbuddy", 4, 0, true}}},
		{"take-back clamped at the balance", debitEntry(ledger.TypeTakeBack, "x", 50), []row{
			{3, 1, "user:noy:tripbuddy", "end:taken_back", "tripbuddy", 10, 0, true},
			{3, 2, "user:noy:sponsor:s_cola", "end:taken_back", "sponsor:s_cola", 5, 0, true},
		}},
		{"expiry of the whole balance", debitEntry(ledger.TypeExpiry, "x", 15), []row{
			{3, 1, "user:noy:tripbuddy", "end:expired", "tripbuddy", 10, 0, true},
			{3, 2, "user:noy:sponsor:s_cola", "end:expired", "sponsor:s_cola", 5, 0, true},
		}},
		{"staff debit", ledger.NewEntry{UserID: "noy", Type: ledger.TypeAdmin, Category: ledger.CategoryAdmin, Amount: -3, RuleKey: "x", FundedBy: ledger.FundedTripbuddy},
			[]row{{3, 1, "user:noy:tripbuddy", "end:taken_back", "tripbuddy", 3, 0, true}}},
		{"staff credit", ledger.NewEntry{UserID: "noy", Type: ledger.TypeAdmin, Category: ledger.CategoryAdmin, Amount: 3, RuleKey: "x", FundedBy: ledger.FundedTripbuddy},
			[]row{{3, 1, "budget:system", "user:noy:tripbuddy", "tripbuddy", 3, 0, true}}},
		{"refund of a sponsor-paid spend", ledger.NewEntry{UserID: "noy", Type: ledger.TypeRefund, Amount: 2, RuleKey: "x", FundedBy: cola},
			[]row{{3, 1, "end:redeemed", "user:noy:sponsor:s_cola", "sponsor:s_cola", 2, 0, true}}},
	} {
		repo := newMemRepo()
		repo.shadow = true
		mustPost(t, repo, earnEntry("earn:1", 10, ledger.FundedTripbuddy))
		mustPost(t, repo, earnEntry("earn:2", 5, cola))
		mustPost(t, repo, c.entry)
		if got := movesOf(repo, 3); !equalRows(got, c.want) {
			t.Errorf("%s: moves %+v, want %+v", c.name, got, c.want)
		}
		if sum, err := ledger.ReconcileFunders(context.Background(), repo, time.Time{}); err != nil || !sum.OK() {
			t.Errorf("%s: reconcile %v %+v", c.name, err, sum)
		}
	}
}

// The first shadow write of a user who already held points moves that balance in from the opening
// budget before the entry's own move; reconcile then agrees.
func TestShadowOpeningMove(t *testing.T) {
	repo := newMemRepo()
	mustPost(t, repo, earnEntry("earn:1", 10, ledger.FundedTripbuddy)) // switch off: no move
	if len(repo.moves) != 0 {
		t.Fatalf("switch off wrote moves %+v", repo.moves)
	}
	repo.shadow = true
	mustPost(t, repo, debitEntry(ledger.TypeSpend, "spend:1", 4))
	want := []row{
		{2, 1, "budget:opening", "user:noy:tripbuddy", "tripbuddy", 10, 0, true},
		{2, 2, "user:noy:tripbuddy", "end:redeemed", "tripbuddy", 4, ledger.SponsorFirst, true},
	}
	if got := movesOf(repo, 2); !equalRows(got, want) {
		t.Fatalf("moves %+v, want %+v", got, want)
	}
	if sum, err := ledger.ReconcileFunders(context.Background(), repo, time.Time{}); err != nil || !sum.OK() {
		t.Fatalf("reconcile %v %+v", err, sum)
	}
}

// A funder account changed without a move (or a move without its account change) is reported per
// user and funder.
func TestReconcileFindsAccountsThatDisagreeWithMoves(t *testing.T) {
	repo := newMemRepo()
	repo.shadow = true
	mustPost(t, repo, earnEntry("earn:1", 10, ledger.FundedTripbuddy))
	repo.funders["noy"][0].Balance = 7
	repo.wallets["noy"] = ledger.Wallet{UserID: "noy", Balance: 7} // the wallet check alone passes
	sum, err := ledger.ReconcileFunders(context.Background(), repo, time.Time{})
	want := ledger.MoveMismatch{UserID: "noy", Funder: ledger.FundedTripbuddy, AccountBalance: 7, MovesNet: 10}
	if err != nil || sum.OK() || len(sum.Mismatches) != 0 || len(sum.MoveMismatches) != 1 || sum.MoveMismatches[0] != want {
		t.Fatalf("reconcile %v %+v, want only %+v", err, sum, want)
	}
}

// A shadow debit with nothing left to take (shadow behind A) writes the gap and no move.
func TestShadowShortDebitWritesNoMove(t *testing.T) {
	repo := newMemRepo()
	repo.shadow = true
	mustPost(t, repo, earnEntry("earn:1", 10, ledger.FundedTripbuddy))
	repo.funders["noy"][0].Balance = 0
	mustPost(t, repo, debitEntry(ledger.TypeTakeBack, "tb:1", 3))
	if got := movesOf(repo, 2); len(got) != 0 || len(repo.gaps) != 1 || repo.gaps[0].Missing != 3 {
		t.Fatalf("moves %+v, gaps %+v", got, repo.gaps)
	}
}

// A user id the key grammar refuses (':') never fails A's write: the shadow still debits and moves,
// unlike DrawMoves, which validates the key.
func TestShadowMovesAcceptAnyUserID(t *testing.T) {
	repo := newMemRepo()
	repo.shadow = true
	credit := earnEntry("earn:1", 10, ledger.FundedTripbuddy)
	credit.UserID = "n:oy"
	mustPost(t, repo, credit)
	spend := debitEntry(ledger.TypeSpend, "spend:1", 4)
	spend.UserID = "n:oy"
	mustPost(t, repo, spend)
	want := []row{{2, 1, "user:n:oy:tripbuddy", "end:redeemed", "tripbuddy", 4, ledger.SponsorFirst, true}}
	if got := movesOf(repo, 2); !equalRows(got, want) || repo.wallets["n:oy"].Balance != 6 {
		t.Fatalf("moves %+v, want %+v; wallet %+v", got, want, repo.wallets["n:oy"])
	}
}
