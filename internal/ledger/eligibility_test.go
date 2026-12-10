package ledger_test

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/creatorcash"
	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

func earningEvent(eventID, userID string, canEarn bool, reason string, version int64) (ledger.Event, []byte) {
	data := fmt.Sprintf(`{"user_id":%q,"can_earn":%t,"reason":%q,"version":%d}`, userID, canEarn, reason, version)
	raw := fmt.Sprintf(`{"event_id":%q,"type":%q,"occurred_at":%q,"data":%s}`,
		eventID, ledger.EventUserEarningChanged, occurred.Format(time.RFC3339), data)
	return ledger.Event{EventID: eventID, Type: ledger.EventUserEarningChanged, OccurredAt: occurred, Data: []byte(data)}, []byte(raw)
}

func mustEarningEvent(t *testing.T, svc *ledger.Service, eventID string, canEarn bool, reason string, version int64) ledger.EventResult {
	t.Helper()
	ev, raw := earningEvent(eventID, "u1", canEarn, reason, version)
	res, err := svc.HandleEvent(context.Background(), ev, raw)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// A user with no earn_eligibility row earns.
func TestEligibleByDefault(t *testing.T) {
	svc := ledger.NewService(newMemRepo(), offSwitches{}, earn.Default, func() time.Time { return written })
	if res := mustHandle(t, svc, "e1", "p1", 20); res.Outcome != earn.OutcomeAwarded || res.Amount != 10 {
		t.Errorf("post = %+v", res)
	}
}

// TestNotEligibleRefusesEarn: can_earn=false → the post is decided as not_eligible (no points, not
// qualified); a stale re-enable changes nothing; a newer can_earn=true lets later posts earn, and
// the refused post is never paid.
func TestNotEligibleRefusesEarn(t *testing.T) {
	repo := newMemRepo()
	svc := ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return written })

	if res := mustEarningEvent(t, svc, "x1", false, "vendor_member", 5); res.Outcome != ledger.OutcomeApplied || res.Amount != 0 {
		t.Fatalf("earning_changed = %+v", res)
	}
	res := mustHandle(t, svc, "e1", "p1", 20)
	if res.Outcome != earn.OutcomeNotEligible || res.Amount != 0 || res.EntryID != nil {
		t.Fatalf("post = %+v", res)
	}
	if d := repo.decisions["u1|p1"]; d.Qualified || d.Outcome != earn.OutcomeNotEligible || len(repo.entries) != 0 {
		t.Fatalf("decision %+v, entries %d", d, len(repo.entries))
	}

	for _, v := range []int64{4, 5} {
		if res := mustEarningEvent(t, svc, fmt.Sprintf("old%d", v), true, "none", v); res.Outcome != ledger.OutcomeStaleVersion {
			t.Errorf("can_earn v%d after v5 = %+v, want stale_version", v, res)
		}
	}
	if e := repo.eligible["u1"]; e.CanEarn || e.Reason != "vendor_member" || e.Version != 5 || e.EventID != "x1" {
		t.Fatalf("eligibility after stale events = %+v", e)
	}
	if res := mustHandle(t, svc, "e2", "p2", 20); res.Outcome != earn.OutcomeNotEligible {
		t.Errorf("post after stale event = %+v", res)
	}

	if res := mustEarningEvent(t, svc, "x6", true, "none", 6); res.Outcome != ledger.OutcomeApplied {
		t.Fatalf("can_earn v6 = %+v", res)
	}
	if res := mustHandle(t, svc, "e3", "p1", 20); res.Outcome != earn.OutcomeAlreadyProcessed || res.Amount != 0 {
		t.Errorf("refused post re-sent = %+v, want already_processed", res)
	}
	// The refused posts used no bracket slot: the next three posts each earn 10.
	for _, post := range []string{"p3", "p4", "p5"} {
		if res := mustHandle(t, svc, "n"+post, post, 20); res.Outcome != earn.OutcomeAwarded || res.Amount != 10 {
			t.Errorf("%s after re-enable = %+v", post, res)
		}
	}
}

// Banned wins over not_eligible; a kill switch wins over both.
func TestBannedBeforeNotEligible(t *testing.T) {
	svc := ledger.NewService(newMemRepo(), offSwitches{}, earn.Default, func() time.Time { return written })
	mustEarningEvent(t, svc, "x1", false, "staff_account", 1)
	mustUserEvent(t, svc, "b2", ledger.EventUserBanned, 2)
	if res := mustHandle(t, svc, "e1", "p1", 20); res.Outcome != earn.OutcomeUserBanned {
		t.Errorf("post = %+v, want user_banned", res)
	}

	paused := ledger.NewService(newMemRepo(), offSwitches{"earn.rule.post": true}, earn.Default, func() time.Time { return written })
	mustEarningEvent(t, paused, "x1", false, "sponsor_member", 1)
	if res := mustHandle(t, paused, "e1", "p1", 20); res.Outcome != earn.OutcomePaused {
		t.Errorf("post = %+v, want paused", res)
	}
}

func TestEarningEventReplayAndReuse(t *testing.T) {
	repo := newMemRepo()
	svc := ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return written })
	mustEarningEvent(t, svc, "x1", false, "vendor_member", 5)
	mustEarningEvent(t, svc, "x6", true, "none", 6)

	if res := mustEarningEvent(t, svc, "x1", false, "vendor_member", 5); !res.Duplicate || res.Outcome != ledger.OutcomeApplied {
		t.Errorf("replay = %+v", res)
	}
	if e := repo.eligible["u1"]; !e.CanEarn || e.Version != 6 {
		t.Errorf("eligibility after replay = %+v", e)
	}
	ev, raw := earningEvent("x1", "u1", false, "vendor_member", 7)
	_, err := svc.HandleEvent(context.Background(), ev, raw)
	if be, ok := apperr.As(err); !ok || be.Code != "VALIDATION_ERROR" || be.Message != "event_id reused with a different payload" {
		t.Fatalf("reused event_id = %v", err)
	}
	if e := repo.eligible["u1"]; !e.CanEarn || e.Version != 6 {
		t.Errorf("eligibility after refused reuse = %+v", e)
	}
}

func TestEarningEventRejects(t *testing.T) {
	svc := ledger.NewService(nil, offSwitches{}, earn.Default, func() time.Time { return written })
	for name, data := range map[string]string{
		"data not an object": `[1]`,
		"no user id":         `{"can_earn":false,"reason":"none","version":1}`,
		"no can_earn":        `{"user_id":"u1","reason":"none","version":1}`,
		"can_earn as string": `{"user_id":"u1","can_earn":"false","reason":"none","version":1}`,
		"no reason":          `{"user_id":"u1","can_earn":false,"version":1}`,
		"unknown reason":     `{"user_id":"u1","can_earn":false,"reason":"admin","version":1}`,
		"no version":         `{"user_id":"u1","can_earn":false,"reason":"none"}`,
		"zero version":       `{"user_id":"u1","can_earn":false,"reason":"none","version":0}`,
		"fractional version": `{"user_id":"u1","can_earn":false,"reason":"none","version":1.5}`,
		"negative version":   `{"user_id":"u1","can_earn":false,"reason":"none","version":-1}`,
	} {
		t.Run(name, func(t *testing.T) {
			ev := ledger.Event{EventID: "e", Type: ledger.EventUserEarningChanged, OccurredAt: occurred, Data: []byte(data)}
			_, err := svc.HandleEvent(context.Background(), ev, nil)
			if be, ok := apperr.As(err); !ok || be.Code != "VALIDATION_ERROR" {
				t.Fatalf("err = %v, want VALIDATION_ERROR", err)
			}
		})
	}
}

func TestEarningEventRepoFailureRollsBack(t *testing.T) {
	for _, method := range []string{"ApplyEarnEligibility", "CompleteInboundEvent"} {
		t.Run(method, func(t *testing.T) {
			repo := newMemRepo()
			repo.failOn = method
			svc := ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return written })
			ev, raw := earningEvent("x1", "u1", false, "vendor_member", 1)
			if _, err := svc.HandleEvent(context.Background(), ev, raw); err != errFail { //nolint:errorlint // the fake returns the sentinel itself
				t.Fatalf("err = %v", err)
			}
			if len(repo.events) != 0 || len(repo.eligible) != 0 {
				t.Errorf("written despite the failure: events %d, eligibility %d", len(repo.events), len(repo.eligible))
			}
		})
	}
	t.Run("UserCanEarn", func(t *testing.T) {
		repo := newMemRepo()
		repo.failOn = "UserCanEarn"
		svc := ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return written })
		if _, err := handle(t, svc, "e1", "p1", 20); err != errFail { //nolint:errorlint // the fake returns the sentinel itself
			t.Fatalf("err = %v", err)
		}
		if len(repo.events) != 0 || len(repo.decisions) != 0 {
			t.Errorf("written despite the failure")
		}
	})
}

// The user.earning_changed schema names its type, lists exactly the fields of
// ledger.EarningEvent (all required), and its reason enum is ledger.EarnReasons.
func TestEarningEventSchemaMatchesPayload(t *testing.T) {
	b, _ := json.Marshal(ledger.EarningEvent{})
	var data map[string]any
	_ = json.Unmarshal(b, &data)
	want := slices.Sorted(maps.Keys(data))
	raw, err := os.ReadFile("../../contracts/events/" + ledger.EventUserEarningChanged + ".v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Properties struct {
			Type struct {
				Const string `json:"const"`
			} `json:"type"`
			Data struct {
				Properties map[string]json.RawMessage `json:"properties"`
				Required   []string                   `json:"required"`
			} `json:"data"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	if schema.Properties.Type.Const != ledger.EventUserEarningChanged {
		t.Errorf("type const = %q", schema.Properties.Type.Const)
	}
	if got := slices.Sorted(maps.Keys(schema.Properties.Data.Properties)); !slices.Equal(got, want) {
		t.Errorf("data properties %v, EarningEvent fields %v", got, want)
	}
	if got := slices.Sorted(slices.Values(schema.Properties.Data.Required)); !slices.Equal(got, want) {
		t.Errorf("data required %v, EarningEvent fields %v", got, want)
	}
	var reason struct {
		Enum []string `json:"enum"`
	}
	if err := json.Unmarshal(schema.Properties.Data.Properties["reason"], &reason); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(slices.Sorted(slices.Values(reason.Enum)), slices.Sorted(slices.Values(ledger.EarnReasons))) {
		t.Errorf("reason enum %v, ledger.EarnReasons %v", reason.Enum, ledger.EarnReasons)
	}
}

// The OpenAPI EventResult.outcome enum lists every outcome the service answers.
func TestEventOutcomeEnumMatchesConstants(t *testing.T) {
	raw, err := os.ReadFile("../../contracts/http/api.openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Components struct {
			Schemas map[string]struct {
				Properties map[string]struct {
					Enum []string `json:"enum"`
				} `json:"properties"`
			} `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	got := slices.Sorted(slices.Values(doc.Components.Schemas["EventResult"].Properties["outcome"].Enum))
	// creator.views_qualified's outcomes (intent 0042) share already_processed, paused, user_banned,
	// not_eligible and outside_window with the points ones.
	want := slices.Sorted(slices.Values(slices.Concat(creatorcash.Outcomes, []string{
		earn.OutcomeAwarded, earn.OutcomePhoneUnverified, earn.OutcomeNoPlaceTag, earn.OutcomeNoNewMedia,
		earn.OutcomeCaptionTooShort, earn.OutcomeDailyPostLimit, earn.OutcomeDailyCapReached,
		earn.OutcomeAlreadyProcessed, earn.OutcomePaused, earn.OutcomeUserBanned, earn.OutcomeNotEligible,
		ledger.OutcomeApplied, ledger.OutcomeStaleVersion,
		ledger.OutcomeTakenBack, ledger.OutcomeNotEarned, ledger.OutcomeUnlocked,
		earn.OutcomeCampaignEnded, earn.OutcomeOutsideWindow, earn.OutcomeDailyQuotaReached, earn.OutcomeSponsorEmpty,
		earn.OutcomeOwnVenue, earn.OutcomePlaceReviewLimit, earn.OutcomeDailyReviewLimit, earn.OutcomeHeldForReview,
		earn.OutcomeNotCounted, earn.OutcomeStaleDay,
		earn.OutcomeDeletionPending, earn.OutcomeUnderAge, earn.OutcomeAgeUnknown, earn.OutcomeTestGroup,
	})))
	want = slices.Compact(want)
	if !slices.Equal(got, want) {
		t.Errorf("EventResult.outcome enum %v, constants %v", got, want)
	}
}
