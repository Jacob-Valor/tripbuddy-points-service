package ledger_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// Account lifecycle (intents 0041-0043): ages, deletions, the test group.

func lcEvent(eventID, typ, data string) (ledger.Event, []byte) {
	raw := fmt.Sprintf(`{"event_id":%q,"type":%q,"occurred_at":%q,"data":%s}`, eventID, typ, occurred.Format(time.RFC3339), data)
	return ledger.Event{EventID: eventID, Type: typ, OccurredAt: occurred, Data: []byte(data)}, []byte(raw)
}

func mustLCEvent(t *testing.T, svc *ledger.Service, eventID, typ, data string) ledger.EventResult {
	t.Helper()
	ev, raw := lcEvent(eventID, typ, data)
	res, err := svc.HandleEvent(context.Background(), ev, raw)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func ageData(user, t13, t18 string, version int64) string {
	q := func(s string) string {
		if s == "" {
			return "null"
		}
		return fmt.Sprintf("%q", s)
	}
	return fmt.Sprintf(`{"user_id":%q,"turns_13_on":%s,"turns_18_on":%s,"version":%d}`, user, q(t13), q(t18), version)
}

func deletionData(user string, version int64) string {
	return fmt.Sprintf(`{"user_id":%q,"version":%d}`, user, version)
}

// userPost is a qualifying post of user at occurred.
func userPost(t *testing.T, svc *ledger.Service, user, eventID, postID string) ledger.EventResult {
	t.Helper()
	data := fmt.Sprintf(`{"post_id":%q,"user_id":%q,"place_tagged":true,"new_media_count":1,"caption_length":20,"phone_verified":true}`, postID, user)
	raw := fmt.Sprintf(`{"event_id":%q,"type":"post.created","occurred_at":%q,"data":%s}`, eventID, occurred.Format(time.RFC3339Nano), data)
	res, err := svc.HandleEvent(context.Background(), ledger.Event{EventID: eventID, Type: ledger.EventPostCreated, OccurredAt: occurred, Data: []byte(data)}, []byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func svcWith(repo *memRepo, s earn.Settings, now time.Time) *ledger.Service {
	return ledger.NewService(repo, offSwitches{}, s, func() time.Time { return now })
}

// TestAgeRefusesEarn, Spec §3.3: the post's Lao day (2026-11-23) decides; a newer age event
// replaces the old one, an older one is stale; the refused post is never paid.
func TestAgeRefusesEarn(t *testing.T) {
	repo := newMemRepo()
	svc := svcWith(repo, earn.Default, written)
	if res := mustLCEvent(t, svc, "a1", ledger.EventUserAgeChanged, ageData("u1", "2026-11-24", "2031-11-24", 3)); res.Outcome != ledger.OutcomeApplied {
		t.Fatalf("age = %+v", res)
	}
	res := userPost(t, svc, "u1", "e1", "p1")
	if res.Outcome != earn.OutcomeUnderAge || res.Amount != 0 || len(repo.entries) != 0 {
		t.Fatalf("post a day before the 13th birthday = %+v", res)
	}
	if d := repo.decisions["u1|p1"]; d.Qualified || d.Outcome != earn.OutcomeUnderAge {
		t.Errorf("decision %+v", d)
	}
	if res := mustLCEvent(t, svc, "a0", ledger.EventUserAgeChanged, ageData("u1", "2000-01-01", "2005-01-01", 2)); res.Outcome != ledger.OutcomeStaleVersion {
		t.Errorf("older age event = %+v", res)
	}
	mustLCEvent(t, svc, "a2", ledger.EventUserAgeChanged, ageData("u1", "2026-11-23", "2031-11-23", 4))
	if res := userPost(t, svc, "u1", "e2", "p2"); res.Outcome != earn.OutcomeAwarded {
		t.Errorf("post on the 13th birthday = %+v", res)
	}
	if res := userPost(t, svc, "u1", "e3", "p1"); res.Outcome != earn.OutcomeAlreadyProcessed {
		t.Errorf("refused post re-sent = %+v", res)
	}
}

// With RefuseUnknownAge, no row and a row with null dates are both age_unknown; without it both earn.
func TestAgeUnknown(t *testing.T) {
	refuse := earn.Default
	refuse.RefuseUnknownAge = true
	repo := newMemRepo()
	svc := svcWith(repo, refuse, written)
	if res := userPost(t, svc, "u1", "e1", "p1"); res.Outcome != earn.OutcomeAgeUnknown {
		t.Errorf("no row = %+v", res)
	}
	mustLCEvent(t, svc, "a1", ledger.EventUserAgeChanged, ageData("u1", "", "", 1))
	if res := userPost(t, svc, "u1", "e2", "p2"); res.Outcome != earn.OutcomeAgeUnknown {
		t.Errorf("null dates = %+v", res)
	}
	if res := userPost(t, svcWith(newMemRepo(), earn.Default, written), "u1", "e1", "p1"); res.Outcome != earn.OutcomeAwarded {
		t.Errorf("unknown allowed = %+v", res)
	}
}

// Sponsor games are 18+: a 13-17 user is refused a campaign earn and nothing leaves the sponsor.
func TestCampaignNeedsAdult(t *testing.T) {
	r := campaignRepo(1000)
	r.ages["u1"] = ledger.UserAge{UserID: "u1", Age: earn.Age{Known: true, Turns13On: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC),
		Turns18On: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)}, Version: 1}
	if res := campaignHandle(t, campaignSvc(r, nil), "e1", "u1", "chk_1"); res.Outcome != earn.OutcomeUnderAge {
		t.Errorf("16-year-old = %+v", res)
	}
	if res := campaignHandle(t, campaignSvc(r, nil), "e2", "u2", "chk_2"); res.Outcome != earn.OutcomeAwarded {
		t.Errorf("unknown age, allowed = %+v", res)
	}
	if d := r.cdecisions["u1|chk_1"]; d.Outcome != earn.OutcomeUnderAge || sliceSum(r.budgets[sponsor]) != 990 {
		t.Errorf("decision %+v, sponsor %d", d, sliceSum(r.budgets[sponsor]))
	}
}

// TestDeletionPendingRefusesEarn, Spec §3.2: no earning while a deletion stands; a cancel with a
// higher version restores it; an older cancel is stale.
func TestDeletionPendingRefusesEarn(t *testing.T) {
	repo := newMemRepo()
	svc := svcWith(repo, earn.Default, written)
	if res := mustLCEvent(t, svc, "d1", ledger.EventUserDeletionRequested, deletionData("u1", 5)); res.Outcome != ledger.OutcomeApplied {
		t.Fatalf("requested = %+v", res)
	}
	if d := repo.deletions["u1"]; !d.Pending || !d.RequestedAt.Equal(occurred) || d.Version != 5 {
		t.Fatalf("deletion %+v", d)
	}
	if res := userPost(t, svc, "u1", "e1", "p1"); res.Outcome != earn.OutcomeDeletionPending {
		t.Errorf("post while pending = %+v", res)
	}
	if res := mustLCEvent(t, svc, "c0", ledger.EventUserDeletionCancelled, deletionData("u1", 4)); res.Outcome != ledger.OutcomeStaleVersion {
		t.Errorf("older cancel = %+v", res)
	}
	mustLCEvent(t, svc, "c1", ledger.EventUserDeletionCancelled, deletionData("u1", 6))
	if d := repo.deletions["u1"]; d.Pending || !d.RequestedAt.IsZero() {
		t.Errorf("after cancel %+v", d)
	}
	if res := userPost(t, svc, "u1", "e2", "p2"); res.Outcome != earn.OutcomeAwarded {
		t.Errorf("post after cancel = %+v", res)
	}
}

// The refusal order: kill switch, ban, not eligible, deletion pending, age, test group.
func TestEarnRefusalOrder(t *testing.T) {
	young := earn.Age{Known: true, Turns13On: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC), Turns18On: time.Date(2035, 1, 1, 0, 0, 0, 0, time.UTC)}
	tests := []struct {
		name                                  string
		paused                                bool
		banned, noEarn, deleting, under, test bool
		want                                  string
	}{
		{"everything", true, true, true, true, true, true, earn.OutcomePaused},
		{"banned wins", false, true, true, true, true, true, earn.OutcomeUserBanned},
		{"not eligible next", false, false, true, true, true, true, earn.OutcomeNotEligible},
		{"deletion before age", false, false, false, true, true, true, earn.OutcomeDeletionPending},
		{"age before test group", false, false, false, false, true, true, earn.OutcomeUnderAge},
		{"test group last", false, false, false, false, false, true, earn.OutcomeTestGroup},
		{"nothing", false, false, false, false, false, false, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := newMemRepo()
			if tc.banned {
				r.statuses["u1"] = ledger.UserStatus{UserID: "u1", Banned: true, Version: 1}
			}
			if tc.noEarn {
				r.eligible["u1"] = ledger.EarnEligibility{UserID: "u1", Reason: "staff_account", Version: 1}
			}
			if tc.deleting {
				r.deletions["u1"] = ledger.AccountDeletion{UserID: "u1", Pending: true, RequestedAt: occurred, Version: 1}
			}
			if tc.under {
				r.ages["u1"] = ledger.UserAge{UserID: "u1", Age: young, Version: 1}
			}
			if tc.test {
				run := r.startRun(true, earn.SplitSmall)
				r.members["u1"] = ledger.TestGroupMember{UserID: "u1", RunID: run.ID, InTest: true, AssignedAt: written}
			}
			svc := svcWith(r, earn.Default, written)
			got, err := svc.EarnRefusal(context.Background(), r, ledger.EarnCheck{UserID: "u1", Paused: tc.paused, Day: earn.LaoDay(occurred),
				MinAge: earn.AgePoints, Now: written})
			if err != nil || got != tc.want {
				t.Errorf("EarnRefusal = %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}

// SpendRefusal is the per-user part for the voucher spend: the reward's min_age, at least 13.
func TestSpendRefusal(t *testing.T) {
	r := newMemRepo()
	r.ages["teen"] = ledger.UserAge{UserID: "teen", Age: earn.Age{Known: true, Turns13On: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
		Turns18On: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)}, Version: 1}
	r.deletions["gone"] = ledger.AccountDeletion{UserID: "gone", Pending: true, RequestedAt: occurred, Version: 1}
	run := r.startRun(true, earn.SplitSmall)
	r.members["tester"] = ledger.TestGroupMember{UserID: "tester", RunID: run.ID, InTest: true, AssignedAt: written}
	svc := svcWith(r, earn.Default, written)
	day := earn.LaoDay(occurred)
	for _, tc := range []struct {
		user   string
		minAge int
		want   string
	}{
		{"teen", 13, ""}, {"teen", 0, ""}, {"teen", 18, earn.OutcomeUnderAge}, {"gone", 13, earn.OutcomeDeletionPending},
		{"tester", 13, ""}, {"adult", 18, ""},
	} {
		if got, err := svc.SpendRefusal(context.Background(), r, tc.user, tc.minAge, day); err != nil || got != tc.want {
			t.Errorf("SpendRefusal(%s, %d) = %q, %v; want %q", tc.user, tc.minAge, got, err, tc.want)
		}
	}
	if _, err := svc.SpendRefusal(context.Background(), r, "teen", 21, day); !errors.Is(err, earn.ErrAgeUnsupported) {
		t.Errorf("min age 21: %v", err)
	}
}

// TestTestGroupAssignsNewUsersOnce, RM §8.1: during a run each new user is assigned on first sight
// by bucket against the split; a user with activity is not in the test; test users earn nothing
// for 90 days; control users earn; an assignment never changes.
func TestTestGroupAssignsNewUsersOnce(t *testing.T) {
	repo := newMemRepo()
	run := repo.startRun(true, earn.SplitStandard)
	seedWallet(repo, "old", 50, occurred.Add(-48*time.Hour))
	svc := svcWith(repo, earn.Default, written)
	inTest, inCtl := 0, 0
	for i := range 40 {
		u := fmt.Sprintf("u%d", i)
		res := userPost(t, svc, u, "e"+u, "p"+u)
		m, ok := repo.members[u]
		if !ok || m.RunID != run.ID || m.SplitBP != 5000 || m.Bucket != earn.TestGroupBucket(u) || !m.AssignedAt.Equal(written) {
			t.Fatalf("%s member %+v (%v)", u, m, ok)
		}
		want := earn.OutcomeAwarded
		if m.InTest {
			want = earn.OutcomeTestGroup
			inTest++
		} else {
			inCtl++
		}
		if res.Outcome != want {
			t.Errorf("%s (in test %v) = %+v", u, m.InTest, res)
		}
	}
	if inTest == 0 || inCtl == 0 {
		t.Fatalf("split put %d in test, %d in control", inTest, inCtl)
	}
	if res := userPost(t, svc, "old", "e-old", "p-old"); res.Outcome != earn.OutcomeAwarded {
		t.Errorf("existing user = %+v", res)
	}
	if _, ok := repo.members["old"]; ok {
		t.Error("a user with past activity was assigned")
	}
	// A test user's second post, still inside 90 days: same row, still refused.
	for u, m := range repo.members {
		if !m.InTest {
			continue
		}
		if res := userPost(t, svc, u, "f"+u, "q"+u); res.Outcome != earn.OutcomeTestGroup {
			t.Errorf("%s second post = %+v", u, res)
		}
		m.AssignedAt = written.Add(-90 * 24 * time.Hour) // assigned 90 days before this post
		repo.members[u] = m
		if res := userPost(t, svc, u, "g"+u, "r"+u); res.Outcome != earn.OutcomeAwarded {
			t.Errorf("%s after 90 days = %+v", u, res)
		}
		break
	}
}

// Ending the run releases every member; a new run does not take back users of the old one, and a
// user seen when no test runs gets no row.
func TestTestGroupEndAndNewRun(t *testing.T) {
	repo := newMemRepo()
	svc := svcWith(repo, earn.Default, written)
	if res := userPost(t, svc, "before", "e0", "p0"); res.Outcome != earn.OutcomeAwarded || len(repo.members) != 0 {
		t.Fatalf("no test: %+v, members %d", res, len(repo.members))
	}
	run := repo.startRun(true, earn.SplitSmall)
	repo.members["t1"] = ledger.TestGroupMember{UserID: "t1", RunID: run.ID, InTest: true, AssignedAt: written}
	if res := userPost(t, svc, "t1", "e1", "p1"); res.Outcome != earn.OutcomeTestGroup {
		t.Fatalf("member = %+v", res)
	}
	repo.startRun(false, "")
	if res := userPost(t, svc, "t1", "e2", "p2"); res.Outcome != earn.OutcomeAwarded {
		t.Errorf("after end = %+v", res)
	}
	repo.startRun(true, earn.SplitSmall)
	if res := userPost(t, svc, "t1", "e3", "p3"); res.Outcome != earn.OutcomeAwarded {
		t.Errorf("old member in a new run = %+v", res)
	}
}

// Once both groups hold the minimum, the standard split drops to 5%.
func TestTestGroupSplitDropsWhenFull(t *testing.T) {
	repo := newMemRepo()
	run := repo.startRun(true, earn.SplitStandard)
	s := earn.Default
	s.TestGroup.MinPerGroup = 1
	repo.members["a"] = ledger.TestGroupMember{UserID: "a", RunID: run.ID, InTest: true}
	repo.members["b"] = ledger.TestGroupMember{UserID: "b", RunID: run.ID}
	userPost(t, svcWith(repo, s, written), "new", "e1", "p1")
	if m := repo.members["new"]; m.SplitBP != 500 {
		t.Errorf("split after full = %d", m.SplitBP)
	}
}

// A storage failure on any lifecycle read rolls the event back and writes nothing.
func TestLifecycleRepoFailures(t *testing.T) {
	for _, method := range []string{"AccountDeletion", "UserAge", "TestGroupRun", "TestGroupMember", "TestGroupCounts", "InsertTestGroupMember"} {
		t.Run(method, func(t *testing.T) {
			repo := newMemRepo()
			repo.startRun(true, earn.SplitSmall)
			repo.failOn = method
			ev, raw := postEvent("e1", "p1", 20)
			if _, err := svcWith(repo, earn.Default, written).HandleEvent(context.Background(), ev, raw); !errors.Is(err, errFail) {
				t.Fatalf("err = %v", err)
			}
			if len(repo.events) != 0 || len(repo.decisions) != 0 || len(repo.members) != 0 {
				t.Errorf("rolled back: events %d decisions %d members %d", len(repo.events), len(repo.decisions), len(repo.members))
			}
		})
	}
	for _, tc := range []struct{ method, typ, data string }{
		{"ApplyUserAge", ledger.EventUserAgeChanged, ageData("u1", "", "", 1)},
		{"ApplyAccountDeletion", ledger.EventUserDeletionRequested, deletionData("u1", 1)},
	} {
		repo := newMemRepo()
		repo.failOn = tc.method
		ev, raw := lcEvent("x", tc.typ, tc.data)
		if _, err := svcWith(repo, earn.Default, written).HandleEvent(context.Background(), ev, raw); !errors.Is(err, errFail) || len(repo.events) != 0 {
			t.Errorf("%s: err = %v, events %d", tc.method, err, len(repo.events))
		}
	}
}

func TestLifecycleEventRejects(t *testing.T) {
	svc := svcWith(newMemRepo(), earn.Default, written)
	for name, tc := range map[string]struct{ typ, data string }{
		"age not an object":     {ledger.EventUserAgeChanged, `[1]`},
		"age no user":           {ledger.EventUserAgeChanged, ageData("", "", "", 1)},
		"age zero version":      {ledger.EventUserAgeChanged, ageData("u1", "", "", 0)},
		"age missing 18":        {ledger.EventUserAgeChanged, `{"user_id":"u1","turns_13_on":null,"version":1}`},
		"age same day":          {ledger.EventUserAgeChanged, ageData("u1", "2020-01-01", "2020-01-01", 1)},
		"deletion not object":   {ledger.EventUserDeletionRequested, `"x"`},
		"deletion no user":      {ledger.EventUserDeletionCancelled, deletionData("", 1)},
		"deletion zero version": {ledger.EventUserDeletionRequested, deletionData("u1", 0)},
	} {
		ev, raw := lcEvent("x", tc.typ, tc.data)
		_, err := svc.HandleEvent(context.Background(), ev, raw)
		if be, ok := apperr.As(err); !ok || be.Code != "VALIDATION_ERROR" {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}
