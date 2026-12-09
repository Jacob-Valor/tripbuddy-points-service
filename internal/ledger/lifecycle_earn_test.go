package ledger_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
)

// Reviews (intent 0050) and the streak (intent 0051) are refused by EarnRefusal like posts: ban,
// eligibility, deletion pending, age and test group (intents 0052-0054).

// lifecycleState puts u1 in one refusing state (nil set: no age known).
type lifecycleState struct {
	name string
	set  func(r *memRepo)
	want string
}

func lifecycleStates() []lifecycleState {
	young := earn.Age{Known: true, Turns13On: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC), Turns18On: time.Date(2035, 1, 1, 0, 0, 0, 0, time.UTC)}
	return []lifecycleState{
		{"banned", func(r *memRepo) { r.statuses["u1"] = ledger.UserStatus{UserID: "u1", Banned: true, Version: 1} }, earn.OutcomeUserBanned},
		{"not eligible", func(r *memRepo) {
			r.eligible["u1"] = ledger.EarnEligibility{UserID: "u1", Reason: "staff_account", Version: 1}
		}, earn.OutcomeNotEligible},
		{"deletion pending", func(r *memRepo) {
			r.deletions["u1"] = ledger.AccountDeletion{UserID: "u1", Pending: true, RequestedAt: occurred, Version: 1}
		}, earn.OutcomeDeletionPending},
		{"under 13", func(r *memRepo) { r.ages["u1"] = ledger.UserAge{UserID: "u1", Age: young, Version: 1} }, earn.OutcomeUnderAge},
		{"age unknown", nil, earn.OutcomeAgeUnknown},
		{"test group", func(r *memRepo) {
			run := r.startRun(true, earn.SplitSmall)
			r.members["u1"] = ledger.TestGroupMember{UserID: "u1", RunID: run.ID, InTest: true, AssignedAt: written}
		}, earn.OutcomeTestGroup},
	}
}

// refuseUnknown is earn.Default with unknown ages refused (EARN_AGE_UNKNOWN=refuse, the Spec §3.3
// rule); every state but "age unknown" gives u1 a known adult age so only its own step refuses.
func refuseUnknown(r *memRepo, st lifecycleState) earn.Settings {
	s := earn.Default
	s.RefuseUnknownAge = true
	if st.want != earn.OutcomeAgeUnknown && st.want != earn.OutcomeUnderAge {
		r.ages["u1"] = ledger.UserAge{UserID: "u1", Age: earn.Age{Known: true, Turns13On: time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC),
			Turns18On: time.Date(2005, 1, 1, 0, 0, 0, 0, time.UTC)}, Version: 1}
	}
	if st.set != nil {
		st.set(r)
	}
	return s
}

func TestReviewLifecycleRefusals(t *testing.T) {
	for _, st := range lifecycleStates() {
		t.Run(st.name, func(t *testing.T) {
			repo := newMemRepo()
			svc := svcWith(repo, refuseUnknown(repo, st), written)
			res := mustReview(t, svc, "e1", fullReview(noSpot))
			r := repo.reviews[noSpot]
			if res.Outcome != st.want || res.Amount != 0 || len(repo.entries) != 0 {
				t.Fatalf("res = %+v, entries %d", res, len(repo.entries))
			}
			if r.Outcome != st.want || r.Status != ledger.ReviewRefused || r.Qualified || r.EntryID != nil {
				t.Errorf("row = %+v", r)
			}
			if again := mustReview(t, svc, "e2", fullReview(noSpot)); again.Outcome != earn.OutcomeAlreadyProcessed {
				t.Errorf("re-sent = %+v", again)
			}
		})
	}
}

// A flagged review approved after the author entered a refusing state is refused, never paid.
func TestDecideFlaggedReviewLifecycleRefusals(t *testing.T) {
	for _, st := range lifecycleStates() {
		if st.want == earn.OutcomeAgeUnknown {
			continue // the review was received with ages allowed; covered by the event path above
		}
		t.Run(st.name, func(t *testing.T) {
			repo := newMemRepo()
			flagged(t, repo, noSpot)
			st.set(repo)
			out, err := decide(t, repo, svcAt(repo, nil, written.Add(30*time.Hour)), ledger.ReviewDecision{ReviewID: noSpot, Approve: true,
				Actor: "staff-1", Reason: "checked by hand"})
			if err != nil {
				t.Fatal(err)
			}
			if r := repo.reviews[noSpot]; out.Outcome != st.want || out.Amount != 0 || r.Outcome != st.want || r.Paid != 0 {
				t.Errorf("out = %+v row %+v", out, r)
			}
		})
	}
}

// A refused open decides the day as refused: no points, not a streak day (as a ban). Paused
// answers first, the user's state decides what is stored.
func TestStreakLifecycleRefusals(t *testing.T) {
	for _, st := range lifecycleStates() {
		for _, paused := range []bool{false, true} {
			name := st.name
			if paused {
				name += ", paused"
			}
			t.Run(name, func(t *testing.T) {
				var off offSwitches
				if paused {
					off = offSwitches{earn.RuleSwitchKey(earn.RuleStreak): true}
				}
				r := newStreakRig(off)
				r.svc = ledger.NewService(r.repo, off, refuseUnknown(r.repo, st), func() time.Time { return r.now })
				res := r.open(t, "u1")
				want := st.want
				if paused {
					want = earn.OutcomePaused
				}
				if res.Outcome != want || res.Amount != 0 || res.StreakDay != 0 || len(r.repo.entries) != 0 {
					t.Fatalf("res = %+v", res)
				}
				if len(r.repo.streaks) != 1 {
					t.Fatalf("rows = %+v", r.repo.streaks)
				}
				if row := r.repo.streaks[0]; row.Kind != earn.StreakRefused || row.Outcome != st.want || row.Days != 0 || row.Points != 0 {
					t.Errorf("row = %+v", row)
				}
				if again := r.open(t, "u1"); again.Outcome != earn.OutcomeAlreadyProcessed {
					t.Errorf("second open = %+v", again)
				}
			})
		}
	}
}

// A paused open assigns nobody to a running test group: every new user's day counts as paused,
// with no test_group_members row, so the user's first paid earn assigns them later.
func TestStreakPausedAssignsNoTestGroup(t *testing.T) {
	r := newStreakRig(offSwitches{earn.RuleSwitchKey(earn.RuleStreak): true})
	r.repo.startRun(true, earn.SplitSmall)
	for i := range 40 {
		u := fmt.Sprintf("u%d", i)
		if res := r.open(t, u); res.Outcome != earn.OutcomePaused || res.Amount != 0 {
			t.Fatalf("%s = %+v", u, res)
		}
	}
	if len(r.repo.members) != 0 {
		t.Errorf("paused opens assigned %d users", len(r.repo.members))
	}
	for _, row := range r.repo.streaks {
		if row.Kind != earn.StreakCounted || row.Outcome != earn.OutcomePaused {
			t.Errorf("row = %+v", row)
		}
	}
}
