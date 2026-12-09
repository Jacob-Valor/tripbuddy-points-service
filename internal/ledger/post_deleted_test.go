package ledger_test

import (
	"context"
	"fmt"
	"maps"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// deletedAt is a post.deleted two hours after the post: its points (written at `written`) are
// still locked.
var deletedAt = occurred.Add(2 * time.Hour)

func deleteEvent(eventID, postID string, at time.Time) (ledger.Event, []byte) {
	data := fmt.Sprintf(`{"post_id":%q,"user_id":"u1"}`, postID)
	raw := fmt.Sprintf(`{"event_id":%q,"type":"post.deleted","occurred_at":%q,"data":%s}`, eventID, at.Format(time.RFC3339Nano), data)
	return ledger.Event{EventID: eventID, Type: ledger.EventPostDeleted, OccurredAt: at, Data: []byte(data)}, []byte(raw)
}

func mustDelete(t *testing.T, repo *memRepo, eventID, postID string, at time.Time) ledger.EventResult {
	t.Helper()
	svc := ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return at.Add(time.Minute) })
	ev, raw := deleteEvent(eventID, postID, at)
	res, err := svc.HandleEvent(context.Background(), ev, raw)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// debit lowers u1's balance by amount with a spend, as a voucher redeem would.
func debit(t *testing.T, repo *memRepo, key string, amount int) {
	t.Helper()
	mustPost(t, repo, ledger.NewEntry{UserID: "u1", Type: ledger.TypeSpend, Amount: -amount, RuleKey: key,
		FundedBy: ledger.FundedTripbuddy, Reason: "Voucher", SourceType: "voucher", SourceID: key})
}

func writtenOff(repo *memRepo) int {
	n := 0
	for _, w := range repo.writeOffs {
		n += w.Amount
	}
	return n
}

// TestPostDeletedRule: post.deleted takes back the post's earn entry, clamped at 0 with the rest
// written off (money rule 2), only while the points are still locked (Spec §3.1); a ban does not
// stop it; a post that earned nothing has nothing to take back.
func TestPostDeletedRule(t *testing.T) {
	tests := []struct {
		name       string
		setup      func(t *testing.T, repo *memRepo, svc *ledger.Service)
		at         time.Time
		outcome    string
		amount     int
		writtenOff int
		balance    int
		entry      bool
	}{
		{"earned, balance holds it", earned, deletedAt, ledger.OutcomeTakenBack, -10, 0, 0, true},
		{"balance dropped below it", func(t *testing.T, repo *memRepo, svc *ledger.Service) {
			earned(t, repo, svc)
			debit(t, repo, "v1", 7)
		}, deletedAt, ledger.OutcomeTakenBack, -3, 7, 0, true},
		{"balance empty", func(t *testing.T, repo *memRepo, svc *ledger.Service) {
			earned(t, repo, svc)
			debit(t, repo, "v1", 10)
		}, deletedAt, ledger.OutcomeTakenBack, 0, 10, 0, false},
		{"author banned since", func(t *testing.T, repo *memRepo, svc *ledger.Service) {
			earned(t, repo, svc)
			mustUserEvent(t, svc, "b1", ledger.EventUserBanned, 1)
		}, deletedAt, ledger.OutcomeTakenBack, -10, 0, 0, true},
		{"deleted after unlock", earned, written.Add(earn.Default.PostLock), ledger.OutcomeUnlocked, 0, 0, 10, false},
		{"post refused by the earn rule", func(t *testing.T, _ *memRepo, svc *ledger.Service) {
			if res := mustHandle(t, svc, "e1", "p1", 3); res.Outcome != earn.OutcomeCaptionTooShort {
				t.Fatalf("setup post = %+v", res)
			}
		}, deletedAt, ledger.OutcomeNotEarned, 0, 0, 0, false},
		{"unknown post", func(*testing.T, *memRepo, *ledger.Service) {}, deletedAt, ledger.OutcomeNotEarned, 0, 0, 0, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := newMemRepo()
			tc.setup(t, repo, ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return written }))
			before := len(repo.entries)

			res := mustDelete(t, repo, "d1", "p1", tc.at)
			if res.Outcome != tc.outcome || res.Amount != tc.amount || res.WrittenOff != tc.writtenOff || (res.EntryID != nil) != tc.entry {
				t.Fatalf("result = %+v, want %s %d written off %d entry %v", res, tc.outcome, tc.amount, tc.writtenOff, tc.entry)
			}
			if got := repo.wallets["u1"].Balance; got != tc.balance {
				t.Errorf("balance = %d, want %d", got, tc.balance)
			}
			if got := writtenOff(repo); got != tc.writtenOff {
				t.Errorf("fraud_write_offs = %d, want %d", got, tc.writtenOff)
			}
			if !tc.entry {
				if len(repo.entries) != before {
					t.Errorf("entries %d → %d, want none added", before, len(repo.entries))
				}
				return
			}
			tb := repo.entries[*res.EntryID-1]
			want := ledger.NewEntry{UserID: "u1", Type: ledger.TypeTakeBack, Amount: tc.amount, RuleKey: "post:p1:take_back:u1:1",
				ActionDay: earn.LaoDay(tc.at), FundedBy: ledger.FundedTripbuddy, ReversesEntryID: 1, ReversesDay: earn.LaoDay(occurred),
				Reason:     ledger.ReasonPostDeleted,
				SourceType: ledger.SourcePost, SourceID: "p1", CreatedAt: tb.CreatedAt}
			if tb != want {
				t.Errorf("take-back entry\n got %+v\nwant %+v", tb, want)
			}
			if res.RuleKey != want.RuleKey {
				t.Errorf("rule_key = %q", res.RuleKey)
			}
		})
	}
}

// earned books post p1 for u1: +10, locked 7 days from written.
func earned(t *testing.T, _ *memRepo, svc *ledger.Service) {
	t.Helper()
	if res := mustHandle(t, svc, "e1", "p1", 20); res.Outcome != earn.OutcomeAwarded || res.Amount != 10 {
		t.Fatalf("setup post = %+v", res)
	}
}

// TestPostDeletedTakesNothingTwice: a redelivery replays the first result; another post.deleted
// for the same post (new event_id) is already_processed: no second entry, no second write-off
// (money rule 3), also when the first take-back was clamped to nothing.
func TestPostDeletedTakesNothingTwice(t *testing.T) {
	for _, spent := range []int{0, 7, 10} {
		t.Run(fmt.Sprintf("spent %d", spent), func(t *testing.T) {
			repo := newMemRepo()
			earned(t, repo, ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return written }))
			if spent > 0 {
				debit(t, repo, "v1", spent)
			}
			first := mustDelete(t, repo, "d1", "p1", deletedAt)
			entries, balance := len(repo.entries), repo.wallets["u1"].Balance
			if first.Outcome != ledger.OutcomeTakenBack || first.Amount != spent-10 || first.WrittenOff != spent {
				t.Fatalf("first post.deleted = %+v", first)
			}

			replay := mustDelete(t, repo, "d1", "p1", deletedAt)
			if !replay.Duplicate || replay.Outcome != first.Outcome || replay.Amount != first.Amount ||
				replay.WrittenOff != first.WrittenOff || entryID(replay) != entryID(first) {
				t.Errorf("replay = %+v, want the first result %+v", replay, first)
			}
			again := mustDelete(t, repo, "d2", "p1", deletedAt.Add(time.Minute))
			if again.Outcome != earn.OutcomeAlreadyProcessed || again.Amount != 0 || again.WrittenOff != 0 || again.EntryID != nil || again.Duplicate {
				t.Errorf("second post.deleted = %+v", again)
			}
			if len(repo.entries) != entries || repo.wallets["u1"].Balance != balance || writtenOff(repo) != spent {
				t.Errorf("moved again: entries %d→%d, balance %d→%d, written off %d (want %d)",
					entries, len(repo.entries), balance, repo.wallets["u1"].Balance, writtenOff(repo), spent)
			}
			if len(repo.writeOffs) > 1 {
				t.Errorf("write-offs = %+v, want at most one", repo.writeOffs)
			}
		})
	}
}

func entryID(r ledger.EventResult) int64 {
	if r.EntryID == nil {
		return 0
	}
	return *r.EntryID
}

// TestPostDeletedBeforeCreated: the relay does not keep order. A post.deleted processed first takes
// nothing and decides the post, so its late post.created earns nothing (already_processed).
func TestPostDeletedBeforeCreated(t *testing.T) {
	repo := newMemRepo()
	if res := mustDelete(t, repo, "d1", "p1", deletedAt); res.Outcome != ledger.OutcomeNotEarned || res.Amount != 0 || res.RuleKey != "" {
		t.Fatalf("delete first = %+v", res)
	}
	if d := repo.decisions["u1|p1"]; d.Qualified || d.Outcome != ledger.DecisionDeleted || d.EventID != "d1" {
		t.Fatalf("decision = %+v", d)
	}
	svc := ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return deletedAt.Add(time.Minute) })
	if res := mustHandle(t, svc, "e1", "p1", 20); res.Outcome != earn.OutcomeAlreadyProcessed || res.Amount != 0 {
		t.Fatalf("late post.created = %+v", res)
	}
	if len(repo.entries) != 0 || repo.wallets["u1"].Balance != 0 {
		t.Errorf("entries %d, balance %d", len(repo.entries), repo.wallets["u1"].Balance)
	}
	// A refused post keeps its own decision.
	mustHandle(t, svc, "e2", "p2", 3)
	mustDelete(t, repo, "d2", "p2", deletedAt)
	if d := repo.decisions["u1|p2"]; d.Outcome != earn.OutcomeCaptionTooShort {
		t.Errorf("refused post decision = %+v", d)
	}
}

// TestPostDeletedShadowAndLocked: the taken-back points no longer count as locked, and the
// shadow (switch on) takes them from the entry's own funder account, still equal to the wallet.
func TestPostDeletedShadowAndLocked(t *testing.T) {
	repo := newMemRepo()
	repo.shadow = true
	svc := ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return written })
	earned(t, repo, svc)
	mustHandle(t, svc, "e2", "p2", 20)
	mustDelete(t, repo, "d1", "p1", deletedAt)

	view, err := svc.Wallet(context.Background(), "u1")
	if err != nil {
		t.Fatal(err)
	}
	if view.Balance != 10 || view.Locked != 10 || view.Spendable != 0 {
		t.Errorf("wallet = %+v, want 10 locked", view)
	}
	if got := funderSum(repo, "u1"); got != 10 || len(repo.gaps) != 0 {
		t.Errorf("funder accounts = %d (gaps %+v), want 10", got, repo.gaps)
	}
}

// TestPostDeletedFailureRollsBack: a failing write stores nothing, so the relay's retry of the same
// event takes the points back once.
func TestPostDeletedFailureRollsBack(t *testing.T) {
	for _, method := range []string{"LockWallet", "EarnToTakeBack", "InsertEntry", "PostDecidedBefore", "RecordPostDecision", "CompleteInboundEvent"} {
		t.Run(method, func(t *testing.T) {
			repo := newMemRepo()
			post := "p1"
			if method == "PostDecidedBefore" || method == "RecordPostDecision" {
				post = "p9" // never posted: the not_earned path
			} else {
				earned(t, repo, ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return written }))
			}
			entries, events := len(repo.entries), len(repo.events)
			repo.failOn = method
			svc := ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return deletedAt })
			ev, raw := deleteEvent("d1", post, deletedAt)
			if _, err := svc.HandleEvent(context.Background(), ev, raw); err == nil {
				t.Fatal("want the injected failure")
			}
			if len(repo.entries) != entries || len(repo.events) != events || len(repo.writeOffs) != 0 {
				t.Fatalf("failed write left entries %d→%d, events %d→%d", entries, len(repo.entries), events, len(repo.events))
			}
			repo.failOn = ""
			if res := mustDelete(t, repo, "d1", post, deletedAt); res.Duplicate {
				t.Errorf("retry = %+v, want a first processing", res)
			}
		})
	}
}

func TestPostDeletedRejects(t *testing.T) {
	svc := ledger.NewService(nil, offSwitches{}, earn.Default, func() time.Time { return deletedAt })
	for name, data := range map[string]string{
		"not an object": `[1]`,
		"no post id":    `{"user_id":"u1"}`,
		"no user id":    `{"post_id":"p1"}`,
	} {
		t.Run(name, func(t *testing.T) {
			ev := ledger.Event{EventID: "d1", Type: ledger.EventPostDeleted, OccurredAt: deletedAt, Data: []byte(data)}
			if _, err := svc.HandleEvent(context.Background(), ev, nil); !isCode(err, "VALIDATION_ERROR") {
				t.Errorf("err = %v, want VALIDATION_ERROR", err)
			}
		})
	}
}

func isCode(err error, code string) bool {
	be, ok := apperr.As(err)
	return ok && be.Code == code
}

// adjust posts a staff adjustment of amount for u1 (credit or debit).
func adjust(t *testing.T, repo *memRepo, key string, amount int) {
	t.Helper()
	mustPost(t, repo, ledger.NewEntry{UserID: "u1", Type: ledger.TypeAdmin, Category: ledger.CategoryAdmin, Amount: amount,
		RuleKey: key, FundedBy: ledger.FundedTripbuddy, Reason: "Correction", SourceType: ledger.SourceAdjustment, SourceID: key})
}

// TestPostDeletedUnlocksWrittenOffPart: after a clamped take-back the written-off rest no longer
// counts as locked either, so a later credit is spendable at once (spec req. 10).
func TestPostDeletedUnlocksWrittenOffPart(t *testing.T) {
	for _, debited := range []int{7, 10} {
		t.Run(fmt.Sprintf("debited %d", debited), func(t *testing.T) {
			repo := newMemRepo()
			svc := ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return written })
			earned(t, repo, svc)
			adjust(t, repo, "a1", -debited)
			if res := mustDelete(t, repo, "d1", "p1", deletedAt); res.WrittenOff != debited {
				t.Fatalf("post.deleted = %+v", res)
			}
			adjust(t, repo, "a2", 20)
			view, err := ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return deletedAt.Add(time.Hour) }).
				Wallet(context.Background(), "u1")
			if err != nil {
				t.Fatal(err)
			}
			if view.Balance != 20 || view.Locked != 0 || view.Spendable != 20 {
				t.Errorf("wallet = %+v, want 20 spendable", view)
			}
		})
	}
}

// TestPostDeletedShadowTakesItsOwnDay: with the shadow on, deleting the day-2 post takes its
// points from the day-2 TripBuddy account, not the older day-1 one.
func TestPostDeletedShadowTakesItsOwnDay(t *testing.T) {
	repo := newMemRepo()
	repo.shadow = true
	day2 := occurred.Add(24 * time.Hour)
	earned(t, repo, ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return written }))
	svc := ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return day2.Add(time.Minute) })
	ev, raw := postEventAt("e2", "p2", 20, day2)
	if res, err := svc.HandleEvent(context.Background(), ev, raw); err != nil || res.Amount != 10 {
		t.Fatalf("day-2 post = %+v, %v", res, err)
	}
	if res := mustDelete(t, repo, "d2", "p2", day2.Add(time.Hour)); res.Amount != -10 {
		t.Fatalf("post.deleted = %+v", res)
	}
	got := map[string]int{}
	for _, b := range repo.funders["u1"] {
		got[b.LaoDay.Format(time.DateOnly)] = b.Balance
	}
	want := map[string]int{earn.LaoDay(occurred).Format(time.DateOnly): 10, earn.LaoDay(day2).Format(time.DateOnly): 0}
	if !maps.Equal(got, want) || len(repo.gaps) != 0 {
		t.Errorf("funder accounts by day = %v (gaps %+v), want %v", got, repo.gaps, want)
	}
}
