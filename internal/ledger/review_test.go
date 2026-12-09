package ledger_test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
)

func sha(n int) string { return fmt.Sprintf("%064x", n) }

// hashOf is a distinct lowercase hex SHA-256 per string, so fixtures never collide by accident.
func hashOf(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }

// noSpot and spot are review ids outside and inside the [10%] spot-check sample.
var noSpot, spot = sampleIDs()

func sampleIDs() (out, in string) {
	for i := 0; out == "" || in == ""; i++ {
		id := fmt.Sprintf("r%d", i)
		if earn.DefaultReview.SpotCheck(id) {
			in = cmpOr(in, id)
		} else {
			out = cmpOr(out, id)
		}
	}
	return out, in
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// fullReview is worth 40: 5 stars, text 64, 4 photos, visited.
func fullReview(id string) earn.ReviewCreated {
	return earn.ReviewCreated{ReviewID: id, UserID: "u1", PlaceID: "pl_" + id, PhoneVerified: true, Stars: 5, TextLength: 64,
		TextSHA256: hashOf("text " + id), PhotoSHA256: []string{hashOf("p1 " + id), hashOf("p2 " + id), hashOf("p3 " + id), hashOf("p4 " + id)},
		VideoSHA256: []string{}, Visited: true}
}

func reviewEvent(eventID string, at time.Time, c earn.ReviewCreated) (ledger.Event, []byte) {
	data, _ := json.Marshal(c)
	raw := fmt.Sprintf(`{"event_id":%q,"type":"review.created","occurred_at":%q,"data":%s}`, eventID, at.Format(time.RFC3339Nano), data)
	return ledger.Event{EventID: eventID, Type: ledger.EventReviewCreated, OccurredAt: at, Data: data}, []byte(raw)
}

func reviewDeleteEvent(eventID, reviewID string, at time.Time) (ledger.Event, []byte) {
	data := fmt.Sprintf(`{"review_id":%q,"user_id":"u1"}`, reviewID)
	raw := fmt.Sprintf(`{"event_id":%q,"type":"review.deleted","occurred_at":%q,"data":%s}`, eventID, at.Format(time.RFC3339Nano), data)
	return ledger.Event{EventID: eventID, Type: ledger.EventReviewDeleted, OccurredAt: at, Data: []byte(data)}, []byte(raw)
}

func svcAt(repo *memRepo, sw offSwitches, now time.Time) *ledger.Service {
	return ledger.NewService(repo, sw, earn.Default, func() time.Time { return now })
}

func mustReview(t *testing.T, svc *ledger.Service, eventID string, c earn.ReviewCreated) ledger.EventResult {
	t.Helper()
	ev, raw := reviewEvent(eventID, occurred, c)
	res, err := svc.HandleEvent(context.Background(), ev, raw)
	if err != nil {
		t.Fatalf("review.created %s: %v", eventID, err)
	}
	return res
}

func mustDeleteReview(t *testing.T, svc *ledger.Service, eventID, reviewID string, at time.Time) ledger.EventResult {
	t.Helper()
	ev, raw := reviewDeleteEvent(eventID, reviewID, at)
	res, err := svc.HandleEvent(context.Background(), ev, raw)
	if err != nil {
		t.Fatalf("review.deleted %s: %v", eventID, err)
	}
	return res
}

func entryByKey(repo *memRepo, key string) (ledger.NewEntry, bool) {
	i := slices.IndexFunc(repo.entries, func(e ledger.NewEntry) bool { return e.RuleKey == key })
	if i < 0 {
		return ledger.NewEntry{}, false
	}
	return repo.entries[i], true
}

// TestReviewCreatedRule: the refusal order (switch → ban → eligibility), the review rules and the
// automatic check, each through HandleEvent (Spec §1.3, §4.1, §4.4; intent 0050 spec req. 3–4).
func TestReviewCreatedRule(t *testing.T) {
	other := func(id string) earn.ReviewCreated { c := fullReview(id); c.UserID = "u2"; return c }
	tests := []struct {
		name     string
		switches offSwitches
		setup    func(t *testing.T, repo *memRepo, svc *ledger.Service)
		review   func(c *earn.ReviewCreated)
		outcome  string
		amount   int
		status   string
		flags    []string
	}{
		{"full review earns 40", nil, nil, nil, earn.OutcomeAwarded, 40, ledger.ReviewApproved, nil},
		{"stars only earns 5", nil, nil, func(c *earn.ReviewCreated) {
			c.TextLength, c.PhotoSHA256, c.Visited = 12, nil, false
		}, earn.OutcomeAwarded, 5, ledger.ReviewApproved, nil},
		{"review rule switched off", offSwitches{"earn.rule.review": true}, nil, nil, earn.OutcomePaused, 0, ledger.ReviewRefused, nil},
		{"create category switched off", offSwitches{"earn.category.create": true}, nil, nil, earn.OutcomePaused, 0, ledger.ReviewRefused, nil},
		{"post switch does not pause reviews", offSwitches{"earn.rule.post": true}, nil, nil, earn.OutcomeAwarded, 40, ledger.ReviewApproved, nil},
		{"switch wins over a ban", offSwitches{"earn.rule.review": true}, func(t *testing.T, _ *memRepo, svc *ledger.Service) {
			mustUserEvent(t, svc, "b1", ledger.EventUserBanned, 1)
		}, nil, earn.OutcomePaused, 0, ledger.ReviewRefused, nil},
		{"banned", nil, func(t *testing.T, _ *memRepo, svc *ledger.Service) {
			mustUserEvent(t, svc, "b1", ledger.EventUserBanned, 1)
		}, nil, earn.OutcomeUserBanned, 0, ledger.ReviewRefused, nil},
		{"may not earn", nil, func(_ *testing.T, repo *memRepo, _ *ledger.Service) {
			repo.eligible["u1"] = ledger.EarnEligibility{UserID: "u1", CanEarn: false, Reason: "vendor_member", Version: 1}
		}, nil, earn.OutcomeNotEligible, 0, ledger.ReviewRefused, nil},
		{"phone unverified", nil, nil, func(c *earn.ReviewCreated) { c.PhoneVerified = false }, earn.OutcomePhoneUnverified, 0, ledger.ReviewRefused, nil},
		{"own venue", nil, func(_ *testing.T, repo *memRepo, _ *ledger.Service) { repo.staff["v9|u1"] = true },
			func(c *earn.ReviewCreated) { c.VendorID = "v9" }, earn.OutcomeOwnVenue, 0, ledger.ReviewRefused, nil},
		{"staff of another vendor earns", nil, func(_ *testing.T, repo *memRepo, _ *ledger.Service) { repo.staff["v8|u1"] = true },
			func(c *earn.ReviewCreated) { c.VendorID = "v9" }, earn.OutcomeAwarded, 40, ledger.ReviewApproved, nil},
		{"place reviewed 29 days before", nil, func(t *testing.T, repo *memRepo, svc *ledger.Service) {
			c := fullReview("old")
			c.PlaceID = "pl_x"
			ev, raw := reviewEvent("old", occurred.Add(-29*24*time.Hour), c)
			if _, err := svcAt(repo, nil, occurred.Add(-29*24*time.Hour)).HandleEvent(context.Background(), ev, raw); err != nil {
				t.Fatal(err)
			}
		}, func(c *earn.ReviewCreated) { c.PlaceID = "pl_x" }, earn.OutcomePlaceReviewLimit, 0, ledger.ReviewRefused, nil},
		{"4th review of the day", nil, func(t *testing.T, _ *memRepo, svc *ledger.Service) {
			for _, id := range []string{"a", "b", "c"} {
				c := fullReview(id)
				c.TextLength = 0
				mustReview(t, svc, id, c)
			}
		}, nil, earn.OutcomeDailyReviewLimit, 0, ledger.ReviewRefused, nil},
		{"same text by another user", nil, func(t *testing.T, _ *memRepo, svc *ledger.Service) {
			c := other("o1")
			c.TextSHA256 = sha(77)
			mustReview(t, svc, "o1", c)
		}, func(c *earn.ReviewCreated) { c.TextSHA256 = sha(77) }, earn.OutcomeHeldForReview, 0, ledger.ReviewFlagged, []string{earn.FlagDuplicateText}},
		{"same short text is not checked", nil, func(t *testing.T, _ *memRepo, svc *ledger.Service) {
			c := other("o1")
			c.TextSHA256, c.TextLength = sha(77), 5
			mustReview(t, svc, "o1", c)
		}, func(c *earn.ReviewCreated) { c.TextSHA256, c.TextLength = sha(77), 5 }, earn.OutcomeAwarded, 30, ledger.ReviewApproved, nil},
		{"same text 31 days before", nil, func(t *testing.T, repo *memRepo, _ *ledger.Service) {
			c := other("o1")
			c.TextSHA256 = sha(77)
			ev, raw := reviewEvent("o1", occurred.Add(-31*24*time.Hour), c)
			if _, err := svcAt(repo, nil, occurred.Add(-31*24*time.Hour)).HandleEvent(context.Background(), ev, raw); err != nil {
				t.Fatal(err)
			}
		}, func(c *earn.ReviewCreated) { c.TextSHA256 = sha(77) }, earn.OutcomeAwarded, 40, ledger.ReviewApproved, nil},
		{"own photo used before", nil, func(t *testing.T, _ *memRepo, svc *ledger.Service) {
			c := fullReview("mine")
			c.PhotoSHA256 = []string{sha(4)}
			mustReview(t, svc, "mine", c)
		}, func(c *earn.ReviewCreated) { c.PhotoSHA256[3] = sha(4) }, earn.OutcomeHeldForReview, 0, ledger.ReviewFlagged, []string{earn.FlagPhotoReused}},
		{"another user's photo is not checked (Phase 1b)", nil, func(t *testing.T, _ *memRepo, svc *ledger.Service) {
			c := other("o1")
			c.PhotoSHA256 = []string{sha(4)}
			mustReview(t, svc, "o1", c)
		}, func(c *earn.ReviewCreated) { c.PhotoSHA256[3] = sha(4) }, earn.OutcomeAwarded, 40, ledger.ReviewApproved, nil},
		{"both flags", nil, func(t *testing.T, _ *memRepo, svc *ledger.Service) {
			c := fullReview("mine")
			c.TextSHA256, c.PhotoSHA256 = sha(77), []string{sha(4)}
			mustReview(t, svc, "mine", c)
		}, func(c *earn.ReviewCreated) { c.TextSHA256, c.PhotoSHA256[3] = sha(77), sha(4) }, earn.OutcomeHeldForReview, 0, ledger.ReviewFlagged,
			[]string{earn.FlagDuplicateText, earn.FlagPhotoReused}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := newMemRepo()
			svc := svcAt(repo, tc.switches, written)
			if tc.setup != nil {
				tc.setup(t, repo, svcAt(repo, nil, written))
			}
			c := fullReview(noSpot)
			if tc.review != nil {
				tc.review(&c)
			}
			res := mustReview(t, svc, "ev", c)
			if res.Outcome != tc.outcome || res.Amount != tc.amount || res.RuleKey != earn.ReviewRuleKey(noSpot, "u1") || res.ActionDay != "2026-11-23" {
				t.Fatalf("result = %+v, want %s %d", res, tc.outcome, tc.amount)
			}
			r := repo.reviews[noSpot]
			if r.Status != tc.status || r.Outcome != tc.outcome || !slices.Equal(r.Flags, append([]string{}, tc.flags...)) {
				t.Errorf("row = %+v, want status %s flags %v", r, tc.status, tc.flags)
			}
			e, ok := entryByKey(repo, earn.ReviewRuleKey(noSpot, "u1"))
			if ok != (tc.amount > 0) {
				t.Fatalf("entry %v, amount %d", ok, tc.amount)
			}
			if ok {
				lock := occurred.Add(7 * 24 * time.Hour)
				if e.Amount != tc.amount || e.Category != earn.CategoryCreate || e.Type != ledger.TypeEarn || e.Reason != ledger.ReasonReview ||
					e.SourceType != ledger.SourceReview || e.SourceID != noSpot || !e.SpendableAfter.Equal(lock) || !e.ActionDay.Equal(earn.LaoDay(occurred)) ||
					r.EntryID == nil || r.Paid != tc.amount {
					t.Errorf("entry = %+v row %+v", e, r)
				}
			}
			if tc.status == ledger.ReviewFlagged && (r.QueuedAt == nil || !r.QueuedAt.Equal(written) || r.Queue() != ledger.QueueFlagged || r.Points == 0) {
				t.Errorf("flagged row = %+v", r)
			}
		})
	}
}

// TestReviewCapClamps: a review written on a day already at 135 earns 15 (counts toward the
// [150] cap of the day written).
func TestReviewCapClamps(t *testing.T) {
	repo := newMemRepo()
	svc := svcAt(repo, nil, written)
	mustPost(t, repo, ledger.NewEntry{UserID: "u1", Type: ledger.TypeEarn, Category: earn.CategoryDaily, Amount: 135, RuleKey: "seed",
		ActionDay: earn.LaoDay(occurred), FundedBy: ledger.FundedTripbuddy, Reason: "Streak", SourceType: "streak", SourceID: "s"})
	if res := mustReview(t, svc, "ev", fullReview(noSpot)); res.Outcome != earn.OutcomeAwarded || res.Amount != 15 {
		t.Fatalf("result = %+v", res)
	}
	c := fullReview(noSpot + "x")
	if res := mustReview(t, svc, "ev2", c); res.Outcome != earn.OutcomeDailyCapReached || res.Amount != 0 {
		t.Fatalf("second = %+v", res)
	}
	if repo.reviews[noSpot+"x"].Qualified {
		t.Error("a review that earned nothing holds a slot")
	}
}

// TestReviewDecidedOnce: a redelivery replays; a new event for the same review earns nothing (an
// edit); another user's id is refused; money rule 3.
func TestReviewDecidedOnce(t *testing.T) {
	repo := newMemRepo()
	svc := svcAt(repo, nil, written)
	first := mustReview(t, svc, "ev1", fullReview(noSpot))
	ev, raw := reviewEvent("ev1", occurred, fullReview(noSpot))
	if again, err := svc.HandleEvent(context.Background(), ev, raw); err != nil || !again.Duplicate || again.Amount != first.Amount {
		t.Fatalf("redelivery = %+v %v", again, err)
	}
	if edit := mustReview(t, svc, "ev2", fullReview(noSpot)); edit.Outcome != earn.OutcomeAlreadyProcessed || edit.Amount != 0 {
		t.Fatalf("edit = %+v", edit)
	}
	c := fullReview(noSpot)
	c.UserID = "u2"
	ev, raw = reviewEvent("ev3", occurred, c)
	if _, err := svc.HandleEvent(context.Background(), ev, raw); !isCode(err, "VALIDATION_ERROR") {
		t.Fatalf("other user = %v", err)
	}
	if n := len(repo.entries); n != 1 || repo.wallets["u1"].Balance != 40 {
		t.Errorf("entries %d, wallet %+v", n, repo.wallets["u1"])
	}
}

// TestReviewSpotCheckSample: an approved review in the sample is paid and queued for the spot
// check; one outside is not.
func TestReviewSpotCheckSample(t *testing.T) {
	repo := newMemRepo()
	svc := svcAt(repo, nil, written)
	mustReview(t, svc, "e1", fullReview(spot))
	mustReview(t, svc, "e2", fullReview(noSpot))
	in, out := repo.reviews[spot], repo.reviews[noSpot]
	if !in.SpotCheck || in.QueuedAt == nil || in.Queue() != ledger.QueueSpotCheck || in.Paid != 40 {
		t.Errorf("sampled = %+v", in)
	}
	if out.SpotCheck || out.QueuedAt != nil || out.Queue() != "" {
		t.Errorf("not sampled = %+v", out)
	}
	list, err := svc.Reviews(context.Background(), ledger.ReviewFilter{})
	if err != nil || len(list) != 1 || list[0].ReviewID != spot {
		t.Errorf("queue = %+v %v", list, err)
	}
}

func TestReviewRejects(t *testing.T) {
	ok := fullReview("r")
	tests := map[string]func(c *earn.ReviewCreated){
		"no review id":     func(c *earn.ReviewCreated) { c.ReviewID = "" },
		"no place":         func(c *earn.ReviewCreated) { c.PlaceID = "" },
		"0 stars":          func(c *earn.ReviewCreated) { c.Stars = 0 },
		"6 stars":          func(c *earn.ReviewCreated) { c.Stars = 6 },
		"negative text":    func(c *earn.ReviewCreated) { c.TextLength = -1 },
		"upper-case hash":  func(c *earn.ReviewCreated) { c.TextSHA256 = "AB" + sha(1)[2:] },
		"short photo hash": func(c *earn.ReviewCreated) { c.PhotoSHA256 = []string{"abc"} },
		"21 videos": func(c *earn.ReviewCreated) {
			c.VideoSHA256 = nil
			for i := range 21 {
				c.VideoSHA256 = append(c.VideoSHA256, sha(i))
			}
		},
		"long device id": func(c *earn.ReviewCreated) { c.DeviceID = string(make([]byte, 129)) },
	}
	for name, f := range tests {
		t.Run(name, func(t *testing.T) {
			c := ok
			f(&c)
			ev, raw := reviewEvent("e", occurred, c)
			if _, err := svcAt(nil, nil, written).HandleEvent(context.Background(), ev, raw); !isCode(err, "VALIDATION_ERROR") {
				t.Errorf("err = %v", err)
			}
		})
	}
	ev := ledger.Event{EventID: "e", Type: ledger.EventReviewDeleted, OccurredAt: occurred, Data: []byte(`{"review_id":"r"}`)}
	if _, err := svcAt(nil, nil, written).HandleEvent(context.Background(), ev, nil); !isCode(err, "VALIDATION_ERROR") {
		t.Errorf("review.deleted without user = %v", err)
	}
	ev = ledger.Event{EventID: "e", Type: ledger.EventReviewCreated, OccurredAt: occurred, Data: []byte(`[1]`)}
	if _, err := svcAt(nil, nil, written).HandleEvent(context.Background(), ev, nil); !isCode(err, "VALIDATION_ERROR") {
		t.Errorf("not an object = %v", err)
	}
	ev = ledger.Event{EventID: "e", Type: ledger.EventReviewDeleted, OccurredAt: occurred, Data: []byte(`[1]`)}
	if _, err := svcAt(nil, nil, written).HandleEvent(context.Background(), ev, nil); !isCode(err, "VALIDATION_ERROR") {
		t.Errorf("deleted not an object = %v", err)
	}
}

// TestReviewFailureRollsBack: a storage failure after the entry leaves nothing behind (rule 4).
func TestReviewFailureRollsBack(t *testing.T) {
	for _, method := range []string{"InsertReview", "ReviewSlots", "ReviewTextUsed", "ReviewMediaUsed", "Review", "ActiveVendorStaff"} {
		t.Run(method, func(t *testing.T) {
			repo := newMemRepo()
			repo.failOn = method
			c := fullReview(noSpot)
			c.VendorID = "v1"
			ev, raw := reviewEvent("e", occurred, c)
			if _, err := svcAt(repo, nil, written).HandleEvent(context.Background(), ev, raw); err == nil {
				t.Fatal("no error")
			}
			if len(repo.entries) != 0 || len(repo.reviews) != 0 || len(repo.events) != 0 || repo.wallets["u1"].Balance != 0 {
				t.Errorf("left behind: %d entries, %d reviews, %d events", len(repo.entries), len(repo.reviews), len(repo.events))
			}
		})
	}
	repo := newMemRepo()
	ev, raw := reviewEvent("e", occurred, fullReview(noSpot))
	if _, err := svcAt(repo, offSwitches{failing: true}, written).HandleEvent(context.Background(), ev, raw); err == nil {
		t.Error("a failing switch read let the review through")
	}
}

// TestReviewDeletedRule: review.deleted takes back a locked paid review (clamped, the rest
// written off), keeps unlocked points, takes a flagged review out of the queue, and records a
// deletion that comes first (Spec §3.1; intent 0050 spec req. 6).
func TestReviewDeletedRule(t *testing.T) {
	paid := func(t *testing.T, _ *memRepo, svc *ledger.Service) { mustReview(t, svc, "c1", fullReview(spot)) }
	tests := []struct {
		name       string
		setup      func(t *testing.T, repo *memRepo, svc *ledger.Service)
		at         time.Time
		outcome    string
		amount     int
		writtenOff int
		balance    int
		status     string
	}{
		{"paid and locked", paid, deletedAt, ledger.OutcomeTakenBack, -40, 0, 0, ledger.ReviewDeleted},
		{"spent in part", func(t *testing.T, repo *memRepo, svc *ledger.Service) {
			paid(t, repo, svc)
			debit(t, repo, "v1", 30)
		}, deletedAt, ledger.OutcomeTakenBack, -10, 30, 0, ledger.ReviewDeleted},
		{"banned since", func(t *testing.T, repo *memRepo, svc *ledger.Service) {
			paid(t, repo, svc)
			mustUserEvent(t, svc, "b1", ledger.EventUserBanned, 1)
		}, deletedAt, ledger.OutcomeTakenBack, -40, 0, 0, ledger.ReviewDeleted},
		{"deleted 7 days after writing", paid, occurred.Add(7 * 24 * time.Hour), ledger.OutcomeUnlocked, 0, 0, 40, ledger.ReviewDeleted},
		{"flagged", func(t *testing.T, repo *memRepo, svc *ledger.Service) {
			c := fullReview("mine")
			c.PhotoSHA256 = []string{hashOf("p1 " + spot)}
			mustReview(t, svc, "m", c)
			if res := mustReview(t, svc, "c1", fullReview(spot)); res.Outcome != earn.OutcomeHeldForReview {
				t.Fatalf("setup = %+v", res)
			}
		}, deletedAt, ledger.OutcomeNotEarned, 0, 0, 5 + 10 + 10, ledger.ReviewDeleted},
		{"refused", func(t *testing.T, _ *memRepo, svc *ledger.Service) {
			c := fullReview(spot)
			c.PhoneVerified = false
			mustReview(t, svc, "c1", c)
		}, deletedAt, ledger.OutcomeNotEarned, 0, 0, 0, ledger.ReviewRefused},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := newMemRepo()
			tc.setup(t, repo, svcAt(repo, nil, written))
			res := mustDeleteReview(t, svcAt(repo, nil, tc.at.Add(time.Minute)), "d1", spot, tc.at)
			if res.Outcome != tc.outcome || res.Amount != tc.amount || res.WrittenOff != tc.writtenOff {
				t.Fatalf("result = %+v", res)
			}
			if b := repo.wallets["u1"].Balance; b != tc.balance {
				t.Errorf("balance %d, want %d", b, tc.balance)
			}
			r := repo.reviews[spot]
			if r.Status != tc.status || r.Queue() != "" {
				t.Errorf("row = %+v", r)
			}
			if tc.outcome == ledger.OutcomeTakenBack {
				tb, ok := entryByKey(repo, earn.ReviewTakeBackRuleKey(spot, "u1"))
				if (tc.amount != 0) != ok || (ok && (tb.ReversesEntryID != *r.EntryID || tb.Reason != ledger.ReasonReviewDeleted)) {
					t.Errorf("take-back %+v (%v)", tb, ok)
				}
				if r.TakenBack != tc.amount || r.WrittenOff != tc.writtenOff {
					t.Errorf("row taken back %d written off %d", r.TakenBack, r.WrittenOff)
				}
			}
			if again := mustDeleteReview(t, svcAt(repo, nil, tc.at), "d2", spot, tc.at); tc.status == ledger.ReviewDeleted && again.Outcome != earn.OutcomeAlreadyProcessed {
				t.Errorf("second delete = %+v", again)
			}
			if writtenOff(repo) != tc.writtenOff {
				t.Errorf("written off %d", writtenOff(repo))
			}
		})
	}
}

// TestReviewDeletedFirst: a deletion processed before its review.created stops it earning.
func TestReviewDeletedFirst(t *testing.T) {
	repo := newMemRepo()
	if res := mustDeleteReview(t, svcAt(repo, nil, written), "d1", noSpot, occurred); res.Outcome != ledger.OutcomeNotEarned {
		t.Fatalf("delete = %+v", res)
	}
	if res := mustReview(t, svcAt(repo, nil, written), "c1", fullReview(noSpot)); res.Outcome != earn.OutcomeAlreadyProcessed || len(repo.entries) != 0 {
		t.Fatalf("late create = %+v", res)
	}
	if _, err := svcAt(repo, nil, written).ReviewByID(context.Background(), noSpot); !isCode(err, ledger.CodeReviewNotFound) {
		t.Errorf("tombstone read = %v", err)
	}
	ev, _ := reviewDeleteEvent("d2", noSpot, occurred)
	ev.Data = []byte(`{"review_id":"` + noSpot + `","user_id":"u2"}`)
	raw := []byte(`{"event_id":"d2","other":"user"}`)
	if _, err := svcAt(repo, nil, written).HandleEvent(context.Background(), ev, raw); !isCode(err, "VALIDATION_ERROR") {
		t.Errorf("another user's delete = %v", err)
	}
}

func decide(t *testing.T, repo *memRepo, svc *ledger.Service, d ledger.ReviewDecision) (ledger.ReviewDecided, error) {
	t.Helper()
	var out ledger.ReviewDecided
	err := repo.InTx(context.Background(), func(tx ledger.Tx) error {
		var err error
		out, err = svc.DecideReview(context.Background(), tx, d)
		return err
	})
	return out, err
}

// flagged makes u1's review id flagged (its photo used before by u1's review "mine") worth 40.
func flagged(t *testing.T, repo *memRepo, id string) {
	t.Helper()
	svc := svcAt(repo, nil, written)
	c := fullReview("mine")
	c.PhotoSHA256, c.TextLength, c.Visited = []string{hashOf("p1 " + id)}, 0, false // worth 5
	mustReview(t, svc, "m", c)
	if res := mustReview(t, svc, "f-"+id, fullReview(id)); res.Outcome != earn.OutcomeHeldForReview {
		t.Fatalf("setup = %+v", res)
	}
}

// TestDecideReviewFlagged: approving a flagged review pays its points as at receipt (locked from
// writing), re-checked for ban, eligibility and the day's room; rejecting it pays nothing; a
// switched-off rule refuses the approval (intent 0050 spec req. 7).
func TestDecideReviewFlagged(t *testing.T) {
	later := written.Add(30 * time.Hour)
	tests := []struct {
		name    string
		setup   func(t *testing.T, repo *memRepo)
		d       ledger.ReviewDecision
		code    string
		outcome string
		amount  int
		status  string
	}{
		{"approve", nil, ledger.ReviewDecision{Approve: true}, "", earn.OutcomeAwarded, 40, ledger.ReviewApproved},
		{"approve while paused", nil, ledger.ReviewDecision{Approve: true, Paused: true}, ledger.CodeEarnPaused, "", 0, ledger.ReviewFlagged},
		{"reject while paused", nil, ledger.ReviewDecision{Paused: true}, "", ledger.OutcomeNotEarned, 0, ledger.ReviewRejected},
		{"approve, banned since", func(t *testing.T, repo *memRepo) {
			mustUserEvent(t, svcAt(repo, nil, written), "b1", ledger.EventUserBanned, 1)
		}, ledger.ReviewDecision{Approve: true}, "", earn.OutcomeUserBanned, 0, ledger.ReviewApproved},
		{"approve, may not earn since", func(_ *testing.T, repo *memRepo) {
			repo.eligible["u1"] = ledger.EarnEligibility{UserID: "u1", CanEarn: false, Reason: "staff_account", Version: 1}
		}, ledger.ReviewDecision{Approve: true}, "", earn.OutcomeNotEligible, 0, ledger.ReviewApproved},
		{"approve, day filled since", func(t *testing.T, repo *memRepo) {
			mustPost(t, repo, ledger.NewEntry{UserID: "u1", Type: ledger.TypeEarn, Category: earn.CategoryDaily, Amount: 130, RuleKey: "seed",
				ActionDay: earn.LaoDay(occurred), FundedBy: ledger.FundedTripbuddy, Reason: "Streak", SourceType: "streak", SourceID: "s"})
		}, ledger.ReviewDecision{Approve: true}, "", earn.OutcomeAwarded, 15, ledger.ReviewApproved},
		{"approve, day full", func(t *testing.T, repo *memRepo) {
			mustPost(t, repo, ledger.NewEntry{UserID: "u1", Type: ledger.TypeEarn, Category: earn.CategoryDaily, Amount: 145, RuleKey: "seed",
				ActionDay: earn.LaoDay(occurred), FundedBy: ledger.FundedTripbuddy, Reason: "Streak", SourceType: "streak", SourceID: "s"})
		}, ledger.ReviewDecision{Approve: true}, "", earn.OutcomeDailyCapReached, 0, ledger.ReviewApproved},
		{"reject", nil, ledger.ReviewDecision{}, "", ledger.OutcomeNotEarned, 0, ledger.ReviewRejected},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := newMemRepo()
			flagged(t, repo, noSpot)
			if tc.setup != nil {
				tc.setup(t, repo)
			}
			before := repo.wallets["u1"].Balance
			tc.d.ReviewID, tc.d.Actor, tc.d.Reason = noSpot, "staff-1", "checked by hand"
			out, err := decide(t, repo, svcAt(repo, nil, later), tc.d)
			if tc.code != "" {
				if !isCode(err, tc.code) || repo.reviews[noSpot].Status != tc.status {
					t.Fatalf("err = %v, row %+v", err, repo.reviews[noSpot])
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			r := repo.reviews[noSpot]
			if out.Outcome != tc.outcome || out.Amount != tc.amount || r.Status != tc.status || out.Queue != ledger.QueueFlagged ||
				r.DecidedBy != "staff-1" || r.DecisionReason != "checked by hand" || r.DecidedAt == nil || r.Queue() != "" {
				t.Fatalf("out = %+v row %+v", out, r)
			}
			if got := repo.wallets["u1"].Balance - before; got != tc.amount {
				t.Errorf("wallet moved %d", got)
			}
			if e, ok := entryByKey(repo, earn.ReviewRuleKey(noSpot, "u1")); ok != (tc.amount > 0) ||
				(ok && (!e.SpendableAfter.Equal(occurred.Add(7*24*time.Hour)) || !e.ActionDay.Equal(earn.LaoDay(occurred)) || r.Paid != tc.amount)) {
				t.Errorf("entry %+v (%v), row %+v", e, ok, r)
			}
			if _, err := decide(t, repo, svcAt(repo, nil, later), tc.d); !isCode(err, ledger.CodeReviewNotInQueue) {
				t.Errorf("second decision = %v", err)
			}
		})
	}
}

// TestDecideReviewSpotCheck: approving marks it checked; rejecting takes the points back whatever
// the lock, clamped, the rest written off, once; a later deletion takes nothing again.
func TestDecideReviewSpotCheck(t *testing.T) {
	for _, tc := range []struct {
		name               string
		spent              int
		at                 time.Time
		amount, writtenOff int
	}{
		{"locked", 0, written.Add(time.Hour), -40, 0},
		{"unlocked and partly spent", 25, occurred.Add(8 * 24 * time.Hour), -15, 25},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := newMemRepo()
			mustReview(t, svcAt(repo, nil, written), "c1", fullReview(spot))
			if tc.spent > 0 {
				debit(t, repo, "v1", tc.spent)
			}
			out, err := decide(t, repo, svcAt(repo, nil, tc.at), ledger.ReviewDecision{ReviewID: spot, Actor: "staff-1", Reason: "copied from a blog"})
			if err != nil {
				t.Fatal(err)
			}
			r := repo.reviews[spot]
			if out.Outcome != ledger.OutcomeTakenBack || out.Amount != tc.amount || out.WrittenOff != tc.writtenOff ||
				r.Status != ledger.ReviewRejected || r.SpotCheckedAt == nil || r.TakenBack != tc.amount || out.Queue != ledger.QueueSpotCheck {
				t.Fatalf("out = %+v row %+v", out, r)
			}
			if repo.wallets["u1"].Balance != 0 || writtenOff(repo) != tc.writtenOff {
				t.Errorf("wallet %+v written off %d", repo.wallets["u1"], writtenOff(repo))
			}
			tb, _ := entryByKey(repo, earn.ReviewTakeBackRuleKey(spot, "u1"))
			if tb.Reason != ledger.ReasonReviewRejected || tb.ReversesEntryID != *r.EntryID {
				t.Errorf("take-back = %+v", tb)
			}
			if res := mustDeleteReview(t, svcAt(repo, nil, tc.at), "d1", spot, tc.at); res.Outcome != earn.OutcomeAlreadyProcessed {
				t.Errorf("delete after reject = %+v", res)
			}
		})
	}

	repo := newMemRepo()
	mustReview(t, svcAt(repo, nil, written), "c1", fullReview(spot))
	out, err := decide(t, repo, svcAt(repo, nil, written), ledger.ReviewDecision{ReviewID: spot, Approve: true, Actor: "s", Reason: "looks real"})
	if err != nil || out.Amount != 0 || repo.reviews[spot].SpotCheckedAt == nil || repo.reviews[spot].Status != ledger.ReviewApproved ||
		repo.wallets["u1"].Balance != 40 {
		t.Fatalf("spot approve = %+v %v %+v", out, err, repo.reviews[spot])
	}
	if list, _ := svcAt(repo, nil, written).Reviews(context.Background(), ledger.ReviewFilter{Kind: ledger.QueueSpotCheck}); len(list) != 0 {
		t.Errorf("checked item still queued: %+v", list)
	}
}

// TestDecideReviewNotQueued: unknown → 404; refused, unsampled or deleted → 409.
func TestDecideReviewNotQueued(t *testing.T) {
	repo := newMemRepo()
	svc := svcAt(repo, nil, written)
	mustReview(t, svc, "c1", fullReview(noSpot))
	mustDeleteReview(t, svc, "d1", "gone", occurred)
	for id, code := range map[string]string{"nope": ledger.CodeReviewNotFound, "gone": ledger.CodeReviewNotFound, noSpot: ledger.CodeReviewNotInQueue} {
		if _, err := decide(t, repo, svc, ledger.ReviewDecision{ReviewID: id, Approve: true, Actor: "s", Reason: "fine fine"}); !isCode(err, code) {
			t.Errorf("%s: %v, want %s", id, err, code)
		}
	}
	if r, err := svc.ReviewByID(context.Background(), noSpot); err != nil || r.Paid != 40 {
		t.Errorf("read = %+v %v", r, err)
	}
	repo.failOn = "LockReview"
	if _, err := decide(t, repo, svc, ledger.ReviewDecision{ReviewID: noSpot, Actor: "s", Reason: "fine fine"}); err == nil {
		t.Error("lock failure ignored")
	}
}

func TestReviewsListFilters(t *testing.T) {
	repo := newMemRepo()
	flagged(t, repo, noSpot)
	mustReview(t, svcAt(repo, nil, written.Add(time.Hour)), "c2", fullReview(spot))
	svc := svcAt(repo, nil, written)
	for kind, want := range map[string][]string{"": {noSpot, spot}, ledger.QueueFlagged: {noSpot}, ledger.QueueSpotCheck: {spot}} {
		list, err := svc.Reviews(context.Background(), ledger.ReviewFilter{Kind: kind, Limit: 500})
		var got []string
		for _, r := range list {
			got = append(got, r.ReviewID)
		}
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("kind %q: %v %v, want %v", kind, got, err, want)
		}
	}
	if _, err := svc.Reviews(context.Background(), ledger.ReviewFilter{Kind: "all"}); !isCode(err, "VALIDATION_ERROR") {
		t.Errorf("bad kind = %v", err)
	}
	if _, err := svc.Reviews(context.Background(), ledger.ReviewFilter{Limit: -1}); !isCode(err, "VALIDATION_ERROR") {
		t.Errorf("bad limit = %v", err)
	}
	if list, err := svc.Reviews(context.Background(), ledger.ReviewFilter{Limit: 1}); err != nil || len(list) != 1 {
		t.Errorf("limit 1 = %d %v", len(list), err)
	}
	repo.failOn = "ReviewQueue"
	if _, err := svc.Reviews(context.Background(), ledger.ReviewFilter{}); err == nil {
		t.Error("read failure ignored")
	}
	repo.failOn = "Review"
	if _, err := svc.ReviewByID(context.Background(), spot); err == nil {
		t.Error("read failure ignored")
	}
	if paused, err := svcAt(repo, offSwitches{"earn.category.create": true}, written).ReviewPaused(context.Background()); err != nil || !paused {
		t.Errorf("paused = %v %v", paused, err)
	}
}

// TestReelEarnsAsAPost: a reel is decided by the post rules and only its reason differs.
func TestReelEarnsAsAPost(t *testing.T) {
	repo := newMemRepo()
	svc := svcAt(repo, nil, written)
	data := `{"post_id":"p1","user_id":"u1","place_tagged":true,"new_media_count":1,"caption_length":12,"phone_verified":true,"kind":"reel"}`
	ev := ledger.Event{EventID: "e1", Type: ledger.EventPostCreated, OccurredAt: occurred, Data: []byte(data)}
	res, err := svc.HandleEvent(context.Background(), ev, []byte(`{"event_id":"e1","data":`+data+`}`))
	if err != nil || res.Outcome != earn.OutcomeAwarded || res.Amount != 10 || res.RuleKey != earn.PostRuleKey("p1", "u1") {
		t.Fatalf("reel = %+v %v", res, err)
	}
	if e, _ := entryByKey(repo, earn.PostRuleKey("p1", "u1")); e.Reason != ledger.ReasonReel || e.SourceType != ledger.SourcePost {
		t.Errorf("entry = %+v", e)
	}
	if del := mustDelete(t, repo, "d1", "p1", deletedAt); del.Outcome != ledger.OutcomeTakenBack || del.Amount != -10 {
		t.Errorf("reel deleted = %+v", del)
	}
	ev.Data = []byte(`{"post_id":"p2","user_id":"u1","kind":"story"}`)
	if _, err := svc.HandleEvent(context.Background(), ev, nil); !isCode(err, "VALIDATION_ERROR") {
		t.Errorf("unknown kind = %v", err)
	}
}

// TestReviewStorageFailures: every storage call on the review paths (event, deletion, staff
// decision) fails cleanly: an error and nothing written (money rule 4).
func TestReviewStorageFailures(t *testing.T) {
	methods := []string{"LockWallet", "LockReview", "InsertReview", "UpdateReview", "EarnToTakeBack", "InsertEntry",
		"ApplyToWallet", "InsertWriteOff", "PriorPosting", "UserBanned", "UserCanEarn", "SumCountingEarnOnDay",
		"CompleteInboundEvent", "Review", "ReviewSlots", "ReviewTextUsed", "ReviewMediaUsed", "ActiveVendorStaff"}
	steps := map[string]struct {
		setup func(t *testing.T, repo *memRepo)
		run   func(repo *memRepo) error
	}{
		"delete paid": {func(t *testing.T, repo *memRepo) {
			mustReview(t, svcAt(repo, nil, written), "c1", fullReview(spot))
			debit(t, repo, "v1", 30)
		}, func(repo *memRepo) error {
			ev, raw := reviewDeleteEvent("d1", spot, deletedAt)
			_, err := svcAt(repo, nil, deletedAt).HandleEvent(context.Background(), ev, raw)
			return err
		}},
		"delete first": {func(*testing.T, *memRepo) {}, func(repo *memRepo) error {
			ev, raw := reviewDeleteEvent("d1", spot, deletedAt)
			_, err := svcAt(repo, nil, deletedAt).HandleEvent(context.Background(), ev, raw)
			return err
		}},
		"delete flagged": {func(t *testing.T, repo *memRepo) { flagged(t, repo, spot) }, func(repo *memRepo) error {
			ev, raw := reviewDeleteEvent("d1", spot, deletedAt)
			_, err := svcAt(repo, nil, deletedAt).HandleEvent(context.Background(), ev, raw)
			return err
		}},
		"approve flagged": {func(t *testing.T, repo *memRepo) { flagged(t, repo, noSpot) }, func(repo *memRepo) error {
			_, err := decide(t, repo, svcAt(repo, nil, written), ledger.ReviewDecision{ReviewID: noSpot, Approve: true, Actor: "s", Reason: "fine fine"})
			return err
		}},
		"reject spot check": {func(t *testing.T, repo *memRepo) {
			mustReview(t, svcAt(repo, nil, written), "c1", fullReview(spot))
			debit(t, repo, "v1", 30)
		}, func(repo *memRepo) error {
			_, err := decide(t, repo, svcAt(repo, nil, written), ledger.ReviewDecision{ReviewID: spot, Actor: "s", Reason: "fine fine"})
			return err
		}},
		"approve spot check": {func(t *testing.T, repo *memRepo) {
			mustReview(t, svcAt(repo, nil, written), "c1", fullReview(spot))
		}, func(repo *memRepo) error {
			_, err := decide(t, repo, svcAt(repo, nil, written), ledger.ReviewDecision{ReviewID: spot, Approve: true, Actor: "s", Reason: "fine fine"})
			return err
		}},
		"create approved": {func(*testing.T, *memRepo) {}, func(repo *memRepo) error {
			c := fullReview(spot)
			c.VendorID = "v1"
			ev, raw := reviewEvent("c1", occurred, c)
			_, err := svcAt(repo, nil, written).HandleEvent(context.Background(), ev, raw)
			return err
		}},
	}
	for name, st := range steps {
		for _, m := range methods {
			t.Run(name+"/"+m, func(t *testing.T) {
				repo := newMemRepo()
				st.setup(t, repo)
				entries, writeOffs, wallet := len(repo.entries), len(repo.writeOffs), repo.wallets["u1"]
				reviews := fmt.Sprint(repo.reviews)
				repo.failOn = m
				err := st.run(repo)
				repo.failOn = ""
				if err == nil {
					return // this path does not call m
				}
				if len(repo.entries) != entries || len(repo.writeOffs) != writeOffs || repo.wallets["u1"] != wallet || fmt.Sprint(repo.reviews) != reviews {
					t.Errorf("left something behind after %s failed", m)
				}
			})
		}
	}
}

// TestReviewEntryAlreadyBooked: an earn entry under the review's rule_key that predates its row is
// "already applied" (money rule 3), never a second payment.
func TestReviewEntryAlreadyBooked(t *testing.T) {
	seed := func(repo *memRepo, id string) {
		mustPost(t, repo, ledger.NewEntry{UserID: "u1", Type: ledger.TypeEarn, Category: earn.CategoryCreate, Amount: 40,
			RuleKey: earn.ReviewRuleKey(id, "u1"), ActionDay: earn.LaoDay(occurred), FundedBy: ledger.FundedTripbuddy,
			Reason: ledger.ReasonReview, SourceType: ledger.SourceReview, SourceID: id})
	}
	repo := newMemRepo()
	seed(repo, noSpot)
	if res := mustReview(t, svcAt(repo, nil, written), "c1", fullReview(noSpot)); res.Outcome != earn.OutcomeAlreadyProcessed || res.Amount != 0 {
		t.Errorf("create = %+v", res)
	}
	repo = newMemRepo()
	flagged(t, repo, noSpot)
	seed(repo, noSpot)
	if _, err := decide(t, repo, svcAt(repo, nil, written), ledger.ReviewDecision{ReviewID: noSpot, Approve: true, Actor: "s", Reason: "fine fine"}); !isCode(err, ledger.CodeReviewNotInQueue) {
		t.Errorf("approve = %v", err)
	}
	if repo.wallets["u1"].Balance != 45 {
		t.Errorf("wallet %+v", repo.wallets["u1"])
	}
}

// A photo sent twice, or a video that is also a photo, is one hash in the review's media: the hashes
// are stored sorted and once each.
func TestReviewMediaDeduplicated(t *testing.T) {
	repo := newMemRepo()
	c := fullReview(noSpot)
	c.PhotoSHA256 = []string{sha(3), sha(1), sha(3), sha(2)}
	c.VideoSHA256 = []string{sha(1)}
	mustReview(t, svcAt(repo, nil, written), "ev", c)
	if got, want := repo.mediaIn[noSpot], []string{sha(1), sha(2), sha(3)}; !slices.Equal(got, want) {
		t.Errorf("media = %v, want %v", got, want)
	}
}
