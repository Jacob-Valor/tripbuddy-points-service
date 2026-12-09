package ledger_test

import (
	"context"
	"errors"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
)

func TestSpreadEvensOutTheSlices(t *testing.T) {
	got := ledger.Spread(1000) // 62 each, 8 left over on slices 0-7
	sum := 0
	for s, b := range got {
		sum += b
		if want := 62 + map[bool]int{true: 1}[s < 8]; b != want {
			t.Errorf("slice %d = %d, want %d", s, b, want)
		}
	}
	if sum != 1000 || ledger.Spread(0) != [ledger.Slices]int{} {
		t.Errorf("sum %d, Spread(0) %v", sum, ledger.Spread(0))
	}
}

// TestTakeSlicesNeverBelowZero: a staff move takes exactly its amount, never more than a slice
// holds, fullest slices first; more than the account holds is refused.
func TestTakeSlicesNeverBelowZero(t *testing.T) {
	take, err := ledger.TakeSlices([ledger.Slices]int{5, 3, 3}, 4)
	if err != nil || take != [ledger.Slices]int{3, 1} {
		t.Fatalf("take = %v %v, want [3 1 0 …]", take, err)
	}
	if _, err := ledger.TakeSlices([ledger.Slices]int{5, 3, 3}, 12); !errors.Is(err, ledger.ErrSlicesShort) {
		t.Errorf("more than held: %v", err)
	}
	if _, err := ledger.TakeSlices([ledger.Slices]int{5}, 0); !errors.Is(err, ledger.ErrDrawAmount) {
		t.Errorf("zero: %v", err)
	}
	r := rand.New(rand.NewPCG(30, 24)) //nolint:gosec // fixed seed on purpose: the cases are the same every run
	for range 2000 {
		var bal [ledger.Slices]int
		total := 0
		for s := range bal {
			bal[s] = r.IntN(4) * r.IntN(50)
			total += bal[s]
		}
		if total == 0 {
			continue
		}
		amount := 1 + r.IntN(total)
		take, err := ledger.TakeSlices(bal, amount)
		if err != nil {
			t.Fatalf("TakeSlices(%v, %d): %v", bal, amount, err)
		}
		got, top := 0, 0
		for s := range bal {
			got += take[s]
			if take[s] < 0 || take[s] > bal[s] {
				t.Fatalf("TakeSlices(%v, %d) = %v: slice %d below 0", bal, amount, take, s)
			}
			top = max(top, bal[s]-take[s])
		}
		// Levelled: no slice keeps more than one point above a slice that gave points.
		for s := range bal {
			if take[s] > 0 && top > bal[s]-take[s]+1 {
				t.Fatalf("TakeSlices(%v, %d) = %v: not fullest first", bal, amount, take)
			}
		}
		if got != amount {
			t.Fatalf("TakeSlices(%v, %d) took %d", bal, amount, got)
		}
	}
	if take, err := ledger.TakeSlices(ledger.Spread(10_000_000), 9_999_999); err != nil || take[0] != 625_000 || take[15] != 624_999 {
		t.Errorf("large take = %v %v", take, err)
	}
}

func TestCategoryBudget(t *testing.T) {
	for cat, want := range map[string]string{earn.CategoryCreate: "budget:content", earn.CategoryDaily: "budget:habit",
		earn.CategoryVisit: "budget:visits", earn.CategoryPlay: "budget:games"} {
		got, ok := ledger.CategoryBudget(cat)
		if !ok || got != want {
			t.Errorf("%s → %q %v, want %q", cat, got, ok, want)
		}
		if _, err := ledger.ParseAccount(got); err != nil {
			t.Errorf("%s: %v", got, err)
		}
	}
	if _, ok := ledger.CategoryBudget(ledger.CategoryAdmin); ok {
		t.Error("admin draws a budget")
	}
}

const games = "budget:games" // earnEntry's category play

func shadowRepo(budget [ledger.Slices]int) *memRepo {
	repo := newMemRepo()
	repo.shadow = true
	repo.budgets[games] = budget
	return repo
}

func TestEarnDrawsOneBudgetSlice(t *testing.T) {
	repo := shadowRepo(ledger.Spread(160)) // 10 a slice
	p := mustPost(t, repo, earnEntry("earn:1", 5, ledger.FundedTripbuddy))
	home := ledger.HomeSlice("noy")
	if len(repo.draws) != 1 || repo.draws[0].Slice == nil || *repo.draws[0].Slice != home ||
		repo.draws[0].EntryID != p.Entry.ID || repo.draws[0].Amount != 5 || repo.draws[0].Account != games {
		t.Fatalf("draws = %+v", repo.draws)
	}
	if b := repo.budgets[games]; b[home] != 5 || sum(b) != 155 {
		t.Errorf("budget = %v", b)
	}
	mustPost(t, repo, earnEntry("earn:1", 5, ledger.FundedTripbuddy)) // a retry draws nothing again
	if len(repo.draws) != 1 || sum(repo.budgets[games]) != 155 {
		t.Errorf("retry drew: %+v", repo.draws)
	}
}

// TestEmptyBudgetIsAGapNotARefusal: when no slice holds the whole earn (hard stop), A's earn is
// written as before, nothing leaves the budget and the gap is recorded; slices never go below 0
// and are never combined.
func TestEmptyBudgetIsAGapNotARefusal(t *testing.T) {
	for name, budget := range map[string][ledger.Slices]int{"empty": {}, "every slice short": ledger.Spread(64)} {
		t.Run(name, func(t *testing.T) {
			repo := shadowRepo(budget)
			p := mustPost(t, repo, earnEntry("earn:1", 5, ledger.FundedTripbuddy))
			if p.Amount != 5 || repo.wallets["noy"].Balance != 5 || funderSum(repo, "noy") != 5 {
				t.Fatalf("A's earn changed: %+v wallet %d", p, repo.wallets["noy"].Balance)
			}
			if len(repo.draws) != 1 || repo.draws[0].Slice != nil || repo.draws[0].Amount != 5 {
				t.Fatalf("gap = %+v", repo.draws)
			}
			if repo.budgets[games] != budget {
				t.Errorf("budget moved: %v", repo.budgets[games])
			}
			if gaps, _ := repo.BudgetGaps(context.Background(), time.Time{}); len(gaps) != 1 {
				t.Errorf("gaps = %+v", gaps)
			}
		})
	}
}

func TestDrawPicksAgainWhenAnotherEarnTookTheSlice(t *testing.T) {
	repo := shadowRepo(ledger.Spread(160))
	repo.raceSlices = 1
	mustPost(t, repo, earnEntry("earn:1", 5, ledger.FundedTripbuddy))
	next := (ledger.HomeSlice("noy") + 1) % ledger.Slices
	if len(repo.draws) != 1 || repo.draws[0].Slice == nil || *repo.draws[0].Slice != next {
		t.Fatalf("draws = %+v, want slice %d", repo.draws, next)
	}
	repo = shadowRepo(ledger.Spread(160))
	repo.raceSlices = ledger.Slices // every pick lost: a gap, never an error
	mustPost(t, repo, earnEntry("earn:2", 5, ledger.FundedTripbuddy))
	if len(repo.draws) != 1 || repo.draws[0].Slice != nil {
		t.Fatalf("draws = %+v, want a gap", repo.draws)
	}
}

func TestOnlyTripBuddyEarnsDrawWhileTheSwitchIsOn(t *testing.T) {
	repo := shadowRepo(ledger.Spread(160))
	repo.shadow = false
	mustPost(t, repo, earnEntry("earn:off", 5, ledger.FundedTripbuddy))
	repo.shadow = true
	mustPost(t, repo, earnEntry("earn:sponsor", 5, "sponsor:s_cola"))
	admin := earnEntry("admin:1", 5, ledger.FundedTripbuddy)
	admin.Category = ledger.CategoryAdmin
	mustPost(t, repo, admin)
	mustPost(t, repo, debitEntry(ledger.TypeTakeBack, "tb:1", 3))
	if len(repo.draws) != 0 || sum(repo.budgets[games]) != 160 {
		t.Fatalf("draws = %+v budget %v", repo.draws, repo.budgets[games])
	}
}

func TestDrawFailureRollsTheEarnBack(t *testing.T) {
	for _, c := range []struct {
		method string
		budget [ledger.Slices]int
	}{{"BudgetSlices", ledger.Spread(160)}, {"DrawSlice", ledger.Spread(160)}, {"InsertBudgetDraw", ledger.Spread(160)}, {"InsertBudgetDraw", [ledger.Slices]int{}}} {
		repo := shadowRepo(c.budget)
		repo.failOn = c.method
		if _, err := postIn(repo, earnEntry("earn:1", 5, ledger.FundedTripbuddy)); !errors.Is(err, errFail) {
			t.Errorf("%s failing: %v", c.method, err)
		}
		if len(repo.entries) != 0 || len(repo.draws) != 0 || repo.budgets[games] != c.budget {
			t.Errorf("%s failing left a write: %+v", c.method, repo.draws)
		}
	}
}

func TestReconcileAccounts(t *testing.T) {
	ctx := context.Background()
	repo := shadowRepo([ledger.Slices]int{})
	mustPost(t, repo, earnEntry("earn:1", 5, ledger.FundedTripbuddy)) // a gap
	sum, err := ledger.ReconcileAccounts(ctx, repo, time.Time{})
	if err != nil || !sum.OK() || len(sum.Gaps) != 1 {
		t.Fatalf("consistent: %+v %v", sum, err)
	}
	repo.accounts = []ledger.AccountMismatch{{Account: games, Expected: 150, Held: 155}}
	if sum, err := ledger.ReconcileAccounts(ctx, repo, time.Time{}); err != nil || sum.OK() || sum.Mismatches[0].Held != 155 {
		t.Fatalf("mismatch: %+v %v", sum, err)
	}
	for _, method := range []string{"InSnapshot", "AccountMismatches", "BudgetGaps"} {
		repo.failOn = method
		if _, err := ledger.ReconcileAccounts(ctx, repo, time.Time{}); !errors.Is(err, errFail) {
			t.Errorf("%s failing: %v", method, err)
		}
	}
}

func sum(b [ledger.Slices]int) int {
	n := 0
	for _, v := range b {
		n += v
	}
	return n
}
