package ledger_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

const (
	campID  = "6f1c2b7e-2d1a-4c55-8f0e-5b8f1d2a9c10"
	sponsor = "sponsor:s_cola"
)

// campaignRepo holds one active campaign paying 10 per kiosk check-in, at most 25 per Lao day, and
// a sponsor account of balance points spread over its slices.
func campaignRepo(balance int) *memRepo {
	r := newMemRepo()
	r.camps[campID] = ledger.Campaign{ID: campID, SponsorAccount: sponsor, Activity: "kiosk_checkin",
		Rule: earn.CampaignRule{StartsAt: occurred.Add(-24 * time.Hour), EndsAt: occurred.Add(24 * time.Hour), PointsPerAction: 10, QuotaPerUserDay: 25}}
	r.budgets[sponsor] = ledger.Spread(balance)
	return r
}

func campaignSvc(r *memRepo, off offSwitches) *ledger.Service {
	return ledger.NewService(r, off, earn.Default, func() time.Time { return written })
}

func campaignEvent(eventID, user, activityID string, at time.Time) (ledger.Event, []byte) {
	data := fmt.Sprintf(`{"campaign_id":%q,"activity":"kiosk_checkin","activity_id":%q,"user_id":%q,"device_id":"inst_77"}`, campID, activityID, user)
	raw := fmt.Sprintf(`{"event_id":%q,"type":"campaign.activity_completed","occurred_at":%q,"data":%s}`, eventID, at.Format(time.RFC3339Nano), data)
	return ledger.Event{EventID: eventID, Type: ledger.EventCampaignActivity, OccurredAt: at, Data: []byte(data)}, []byte(raw)
}

func campaignHandle(t *testing.T, svc *ledger.Service, eventID, user, activityID string) ledger.EventResult {
	t.Helper()
	ev, raw := campaignEvent(eventID, user, activityID, occurred)
	res, err := svc.HandleEvent(context.Background(), ev, raw)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func sliceSum(b [ledger.Slices]int) int {
	n := 0
	for _, v := range b {
		n += v
	}
	return n
}

func TestCampaignEarnPaysFromSponsorSlice(t *testing.T) {
	r := campaignRepo(1000)
	res := campaignHandle(t, campaignSvc(r, nil), "e1", "u1", "chk_1")
	if res.Outcome != earn.OutcomeAwarded || res.Amount != 10 || res.RuleKey != "campaign:chk_1:earn:u1:1" || res.EntryID == nil {
		t.Fatalf("res = %+v", res)
	}
	e := r.entries[0]
	if e.Category != earn.CategoryPlay || e.FundedBy != sponsor || e.SpendableAfter != nil || e.SourceType != ledger.SourceCampaign ||
		e.SourceID != "chk_1" || e.DeviceID != "inst_77" || r.wallets["u1"].Balance != 10 || r.wallets["u1"].LastActivityAt == nil {
		t.Errorf("entry %+v wallet %+v", e, r.wallets["u1"])
	}
	d := r.cdecisions["u1|chk_1"]
	if sliceSum(r.budgets[sponsor]) != 990 || d.Outcome != earn.OutcomeAwarded || d.Amount != 10 || d.Slice == nil ||
		*d.Slice != ledger.HomeSlice("u1") || len(r.gated) != 1 {
		t.Errorf("slices %v decision %+v gated %v", r.budgets[sponsor], d, r.gated)
	}
}

// TestCampaignQuotaPerLaoDay: 10 + 10 + the 5 left, then refused; the next Lao day pays again.
func TestCampaignQuotaPerLaoDay(t *testing.T) {
	r := campaignRepo(1000)
	svc := campaignSvc(r, nil)
	var got []string
	for i := range 4 {
		res := campaignHandle(t, svc, fmt.Sprint("e", i), "u1", fmt.Sprint("chk_", i))
		got = append(got, fmt.Sprintf("%s/%d", res.Outcome, res.Amount))
	}
	if want := "[awarded/10 awarded/10 awarded/5 daily_quota_reached/0]"; fmt.Sprint(got) != want {
		t.Errorf("got %v, want %s", got, want)
	}
	nextDay := earn.LaoMidnight(occurred).Add(24 * time.Hour) // 00:00 Vientiane, the next day
	ev, raw := campaignEvent("e9", "u1", "chk_9", nextDay)
	svc = ledger.NewService(r, offSwitches{}, earn.Default, func() time.Time { return nextDay.Add(time.Minute) })
	if res, err := svc.HandleEvent(context.Background(), ev, raw); err != nil || res.Outcome != earn.OutcomeAwarded || res.Amount != 10 {
		t.Errorf("next Lao day: %+v %v", res, err)
	}
}

// TestCampaignSponsorEmptyIsDecidedNeverPaidLater: no partial pay; after a top-up the same action
// under a new event id is already processed.
func TestCampaignSponsorEmptyIsDecidedNeverPaidLater(t *testing.T) {
	r := campaignRepo(9)
	svc := campaignSvc(r, nil)
	if res := campaignHandle(t, svc, "e1", "u1", "chk_1"); res.Outcome != earn.OutcomeSponsorEmpty || res.Amount != 0 {
		t.Fatalf("res = %+v", res)
	}
	if sliceSum(r.budgets[sponsor]) != 9 || len(r.entries) != 0 || r.cdecisions["u1|chk_1"].Outcome != earn.OutcomeSponsorEmpty {
		t.Errorf("slices %v entries %d", r.budgets[sponsor], len(r.entries))
	}
	r.budgets[sponsor] = ledger.Spread(1000)
	if res := campaignHandle(t, svc, "e2", "u1", "chk_1"); res.Outcome != earn.OutcomeAlreadyProcessed || res.Amount != 0 {
		t.Errorf("after top-up: %+v", res)
	}
}

// TestCampaignDrawsSeveralSlicesWhenNoneHoldsIt: 16 slices of 1 point pay a 10-point earn together.
func TestCampaignDrawsSeveralSlicesWhenNoneHoldsIt(t *testing.T) {
	r := campaignRepo(16)
	res := campaignHandle(t, campaignSvc(r, nil), "e1", "u1", "chk_1")
	if res.Outcome != earn.OutcomeAwarded || sliceSum(r.budgets[sponsor]) != 6 || r.cdecisions["u1|chk_1"].Slice != nil {
		t.Errorf("res %+v slices %v decision %+v", res, r.budgets[sponsor], r.cdecisions["u1|chk_1"])
	}
	r = campaignRepo(1000)
	r.raceSlices = 3 // three picks emptied by another earn first: the next pick pays
	if res := campaignHandle(t, campaignSvc(r, nil), "e1", "u1", "chk_1"); res.Outcome != earn.OutcomeAwarded {
		t.Errorf("after races: %+v", res)
	}
}

// TestCampaignRetryPaysOnce (money rule 3): the same event id replays; a new event id for the same
// action is already processed.
func TestCampaignRetryPaysOnce(t *testing.T) {
	r := campaignRepo(1000)
	svc := campaignSvc(r, nil)
	first := campaignHandle(t, svc, "e1", "u1", "chk_1")
	again := campaignHandle(t, svc, "e1", "u1", "chk_1")
	if !again.Duplicate || again.Amount != first.Amount || again.Outcome != earn.OutcomeAwarded {
		t.Errorf("same event: %+v", again)
	}
	if res := campaignHandle(t, svc, "e2", "u1", "chk_1"); res.Outcome != earn.OutcomeAlreadyProcessed || res.Amount != 0 {
		t.Errorf("new event id: %+v", res)
	}
	if len(r.entries) != 1 || r.wallets["u1"].Balance != 10 || sliceSum(r.budgets[sponsor]) != 990 {
		t.Errorf("entries %d wallet %d slices %d", len(r.entries), r.wallets["u1"].Balance, sliceSum(r.budgets[sponsor]))
	}
}

func TestCampaignPausedByEachSwitch(t *testing.T) {
	for _, key := range []string{"earn.rule.sponsor_activity", "earn.category.play", "game.sponsor.s_cola"} {
		r := campaignRepo(1000)
		svc := campaignSvc(r, offSwitches{key: true})
		if res := campaignHandle(t, svc, "e1", "u1", "chk_1"); res.Outcome != earn.OutcomePaused {
			t.Errorf("%s off: %+v", key, res)
		}
		// Decided: never paid later, even with the switch on again.
		if res := campaignHandle(t, campaignSvc(r, nil), "e2", "u1", "chk_1"); res.Outcome != earn.OutcomeAlreadyProcessed {
			t.Errorf("%s back on: %+v", key, res)
		}
		if len(r.entries) != 0 || sliceSum(r.budgets[sponsor]) != 1000 {
			t.Errorf("%s: paid while paused", key)
		}
	}
}

func TestCampaignEndedAndOutsideWindow(t *testing.T) {
	r := campaignRepo(1000)
	c := r.camps[campID]
	c.Rule.StartsAt = occurred.Add(time.Second)
	r.camps[campID] = c
	if res := campaignHandle(t, campaignSvc(r, nil), "e1", "u1", "chk_1"); res.Outcome != earn.OutcomeOutsideWindow {
		t.Errorf("before start: %+v", res)
	}
	c.Rule.Ended = true
	r.camps[campID] = c
	if res := campaignHandle(t, campaignSvc(r, nil), "e2", "u1", "chk_2"); res.Outcome != earn.OutcomeCampaignEnded {
		t.Errorf("ended: %+v", res)
	}
	if len(r.entries) != 0 || len(r.cdecisions) != 2 {
		t.Errorf("entries %d decisions %d", len(r.entries), len(r.cdecisions))
	}
}

func TestCampaignBannedAndNotEligible(t *testing.T) {
	r := campaignRepo(1000)
	r.statuses["u1"] = ledger.UserStatus{UserID: "u1", Banned: true, Version: 1}
	r.eligible["u2"] = ledger.EarnEligibility{UserID: "u2", CanEarn: false, Reason: "sponsor_member", Version: 1}
	svc := campaignSvc(r, nil)
	if res := campaignHandle(t, svc, "e1", "u1", "chk_1"); res.Outcome != earn.OutcomeUserBanned {
		t.Errorf("banned: %+v", res)
	}
	if res := campaignHandle(t, svc, "e2", "u2", "chk_2"); res.Outcome != earn.OutcomeNotEligible {
		t.Errorf("not eligible: %+v", res)
	}
	if len(r.entries) != 0 || len(r.gated) != 0 {
		t.Errorf("entries %d gated %v", len(r.entries), r.gated)
	}
}

func TestCampaignEarnShadowMirrors(t *testing.T) {
	r := campaignRepo(1000)
	r.shadow = true
	campaignHandle(t, campaignSvc(r, nil), "e1", "u1", "chk_1")
	accts := r.funders["u1"]
	if len(accts) != 1 || accts[0].Funder != sponsor || accts[0].Balance != 10 {
		t.Errorf("funder accounts %+v", accts)
	}
	if len(r.moves) != 1 || r.moves[0].From != (ledger.Account{Kind: ledger.KindSponsor, Name: "s_cola"}) {
		t.Errorf("moves %+v", r.moves)
	}
	if len(r.draws) != 0 || sliceSum(r.budgets[sponsor]) != 990 {
		t.Errorf("budget draws %+v, sponsor slices %d", r.draws, sliceSum(r.budgets[sponsor]))
	}
}

func TestCampaignEarnShadowOffStillDrawsSponsor(t *testing.T) {
	r := campaignRepo(1000)
	campaignHandle(t, campaignSvc(r, nil), "e1", "u1", "chk_1")
	if len(r.funders["u1"]) != 0 || len(r.moves) != 0 || sliceSum(r.budgets[sponsor]) != 990 {
		t.Errorf("funders %+v moves %d slices %d", r.funders["u1"], len(r.moves), sliceSum(r.budgets[sponsor]))
	}
}

// TestCampaignEventRejects: configuration bugs are 422 and store nothing.
func TestCampaignEventRejects(t *testing.T) {
	r := campaignRepo(1000)
	old := ledger.Campaign{ID: "11111111-1111-4111-8111-111111111111", SponsorAccount: "sponsor:s_old", Activity: "kiosk_checkin",
		Rule: earn.CampaignRule{StartsAt: occurred.Add(-time.Hour), EndsAt: occurred.Add(time.Hour), QuotaPerUserDay: 25}}
	r.camps[old.ID] = old
	svc := campaignSvc(r, nil)
	for name, data := range map[string]string{
		"no campaign":      `{"activity":"kiosk_checkin","activity_id":"a","user_id":"u1"}`,
		"no activity id":   `{"campaign_id":"` + campID + `","activity":"kiosk_checkin","user_id":"u1"}`,
		"unknown campaign": `{"campaign_id":"22222222-2222-4222-8222-222222222222","activity":"kiosk_checkin","activity_id":"a","user_id":"u1"}`,
		"other activity":   `{"campaign_id":"` + campID + `","activity":"quest_step","activity_id":"a","user_id":"u1"}`,
		"no points":        `{"campaign_id":"` + old.ID + `","activity":"kiosk_checkin","activity_id":"a","user_id":"u1"}`,
		"long activity id": `{"campaign_id":"` + campID + `","activity":"kiosk_checkin","activity_id":"` + string(make([]byte, 129)) + `","user_id":"u1"}`,
	} {
		ev := ledger.Event{EventID: "e-" + name, Type: ledger.EventCampaignActivity, OccurredAt: occurred, Data: []byte(data)}
		_, err := svc.HandleEvent(context.Background(), ev, []byte(`{}`))
		if be, ok := apperr.As(err); !ok || be.Code != "VALIDATION_ERROR" {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(r.events) != 0 || len(r.cdecisions) != 0 {
		t.Errorf("stored %d events %d decisions", len(r.events), len(r.cdecisions))
	}
}

// TestCampaignActivityVectors runs every campaign.activity_completed vector through the real
// validation, against a ledger holding the vectors' campaign.
func TestCampaignActivityVectors(t *testing.T) {
	runVectors(t, "../../contracts/events/vectors/campaign.activity_completed.*.json", 3, func(r *memRepo) {
		r.camps = campaignRepo(1000).camps
	})
}
