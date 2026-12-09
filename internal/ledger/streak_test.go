package ledger_test

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// streakMonday is 10:00 Lao time on Monday 2026-11-23.
var streakMonday = time.Date(2026, 11, 23, 3, 0, 0, 0, time.UTC)

// streakRig is a ledger whose clock the test moves day by day.
type streakRig struct {
	repo *memRepo
	svc  *ledger.Service
	now  time.Time
	n    int
}

func newStreakRig(off offSwitches) *streakRig {
	r := &streakRig{repo: newMemRepo(), now: streakMonday}
	r.svc = ledger.NewService(r.repo, off, earn.Default, func() time.Time { return r.now })
	return r
}

// day moves the clock to 10:00 Lao on Monday + n days.
func (r *streakRig) day(n int) { r.now = streakMonday.AddDate(0, 0, n) }

func appOpened(eventID, data string, at time.Time) (ledger.Event, []byte) {
	raw := fmt.Sprintf(`{"event_id":%q,"type":"app.opened","occurred_at":%q,"data":%s}`, eventID, at.Format(time.RFC3339Nano), data)
	return ledger.Event{EventID: eventID, Type: ledger.EventAppOpened, OccurredAt: at, Data: []byte(data)}, []byte(raw)
}

func openData(user string, secs int, verified bool) string {
	return fmt.Sprintf(`{"user_id":%q,"foreground_seconds":%d,"phone_verified":%t,"device_id":"inst_7"}`, user, secs, verified)
}

// open sends one counted, verified open of user a minute ago.
func (r *streakRig) open(t *testing.T, user string) ledger.EventResult {
	t.Helper()
	return r.send(t, openData(user, 5, true))
}

func (r *streakRig) send(t *testing.T, data string) ledger.EventResult {
	t.Helper()
	r.n++
	ev, raw := appOpened(fmt.Sprintf("e%d", r.n), data, r.now.Add(-time.Minute))
	res, err := r.svc.HandleEvent(context.Background(), ev, raw)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestStreakFirstOpenPaysFiveOncePerLaoDay(t *testing.T) {
	r := newStreakRig(nil)
	res := r.open(t, "u1")
	if res.Outcome != earn.OutcomeAwarded || res.Amount != 5 || res.StreakDay != 1 || res.RuleKey != "streak:2026-11-23:earn:u1:1" ||
		res.EntryID == nil || res.ActionDay != "2026-11-23" {
		t.Fatalf("res = %+v", res)
	}
	e := r.repo.entries[0]
	if e.Category != earn.CategoryDaily || e.SpendableAfter != nil || e.FundedBy != ledger.FundedTripbuddy || e.SourceType != ledger.SourceStreak ||
		e.SourceID != "2026-11-23" || e.Reason != ledger.ReasonStreak || e.DeviceID != "inst_7" {
		t.Errorf("entry = %+v", e)
	}
	w := r.repo.wallets["u1"]
	if w.Balance != 5 || w.LastActivityAt == nil {
		t.Errorf("wallet = %+v", w)
	}
	// A second open the same Lao day (another event id), even late in the evening, pays nothing.
	r.now = r.now.Add(13*time.Hour + 30*time.Minute) // 23:30 Lao
	if res := r.open(t, "u1"); res.Outcome != earn.OutcomeAlreadyProcessed || res.Amount != 0 {
		t.Errorf("second open = %+v", res)
	}
	if len(r.repo.entries) != 1 || len(r.repo.streaks) != 1 || r.repo.wallets["u1"].Balance != 5 {
		t.Errorf("entries %d streak rows %d", len(r.repo.entries), len(r.repo.streaks))
	}
}

// TestStreakWeekWithDay7: seven days in a row pay 5 a day and +20 on Day 7 (two entries), Day 8
// starts a new cycle.
func TestStreakWeekWithDay7(t *testing.T) {
	r := newStreakRig(nil)
	for i := range 8 {
		r.day(i)
		res := r.open(t, "u1")
		want := 5
		if i == 6 {
			want = 25
		}
		if res.Outcome != earn.OutcomeAwarded || res.Amount != want || res.StreakDay != i+1 || res.Day7 != (i == 6) {
			t.Fatalf("day %d: %+v", i+1, res)
		}
	}
	if r.repo.wallets["u1"].Balance != 60 || len(r.repo.entries) != 9 {
		t.Fatalf("balance %d entries %d", r.repo.wallets["u1"].Balance, len(r.repo.entries))
	}
	bonus := r.repo.entries[7]
	if bonus.RuleKey != "streak:2026-11-29:earn:u1:2" || bonus.Amount != 20 || bonus.Reason != ledger.ReasonStreakDay7 || bonus.Category != earn.CategoryDaily {
		t.Errorf("bonus entry = %+v", bonus)
	}
	d7 := r.repo.streaks[6]
	if !d7.Day7 || d7.Points != 25 || d7.EntryID == nil || d7.BonusEntryID == nil || d7.Version != 7 {
		t.Errorf("Day 7 row = %+v", d7)
	}
	if r.repo.streaks[7].Days != 8 || r.repo.streaks[7].Day7 {
		t.Errorf("Day 8 row = %+v", r.repo.streaks[7])
	}
}

// TestStreakFreezes: a missed day is saved by the week's free freeze (a streak day, no points); a
// second miss the same week restarts at Day 1; the next week has a free freeze again.
func TestStreakFreezes(t *testing.T) {
	r := newStreakRig(nil)
	r.open(t, "u1") // Mon: Day 1
	r.day(1)
	r.open(t, "u1") // Tue: Day 2
	r.day(3)        // Wed missed
	res := r.open(t, "u1")
	if res.StreakDay != 4 || res.FreezesUsed != 1 || res.Amount != 5 {
		t.Fatalf("Thu = %+v", res)
	}
	saved := r.repo.streaks[2]
	if saved.Kind != earn.StreakSaved || saved.Freeze != earn.FreezeFree || saved.Points != 0 || saved.Days != 3 ||
		saved.LaoDay.Format(time.DateOnly) != "2026-11-25" || saved.EntryID != nil {
		t.Errorf("saved row = %+v", saved)
	}
	r.day(5) // Fri missed, free freeze used this week
	if res := r.open(t, "u1"); res.StreakDay != 1 || res.FreezesUsed != 0 || res.Amount != 5 {
		t.Fatalf("Sat = %+v", res)
	}
	r.day(6)
	r.open(t, "u1") // Sun: Day 2
	r.day(8)        // Mon missed: a new week's free freeze
	if res := r.open(t, "u1"); res.StreakDay != 4 || res.FreezesUsed != 1 {
		t.Fatalf("Tue = %+v", res)
	}
	// Six counted opens paid 5 each; the saved days paid nothing.
	if got := r.repo.wallets["u1"].Balance; got != 30 {
		t.Errorf("balance = %d, want 30", got)
	}
}

// TestStreakRefusals: kill switch, ban and eligibility answer in the post order; a paused day still
// counts for the streak with no points; a banned or ineligible day is decided without a streak day;
// an unverified phone decides nothing.
func TestStreakRefusals(t *testing.T) {
	for _, key := range []string{earn.RuleSwitchKey(earn.RuleStreak), earn.CategorySwitchKey(earn.CategoryDaily)} {
		t.Run("paused by "+key, func(t *testing.T) {
			r := newStreakRig(offSwitches{key: true})
			res := r.open(t, "u1")
			if res.Outcome != earn.OutcomePaused || res.Amount != 0 || res.StreakDay != 1 || len(r.repo.entries) != 0 {
				t.Fatalf("res = %+v", res)
			}
			if row := r.repo.streaks[0]; row.Kind != earn.StreakCounted || row.Outcome != earn.OutcomePaused || row.Points != 0 {
				t.Errorf("row = %+v", row)
			}
		})
	}
	t.Run("paused day is never paid later", func(t *testing.T) {
		off := offSwitches{earn.RuleSwitchKey(earn.RuleStreak): true}
		r := newStreakRig(off)
		r.open(t, "u1")
		delete(off, earn.RuleSwitchKey(earn.RuleStreak))
		if res := r.open(t, "u1"); res.Outcome != earn.OutcomeAlreadyProcessed || len(r.repo.entries) != 0 {
			t.Errorf("after the switch = %+v", res)
		}
		r.day(1)
		if res := r.open(t, "u1"); res.StreakDay != 2 || res.Amount != 5 {
			t.Errorf("next day = %+v", res)
		}
	})
	t.Run("banned beats not eligible; refused day is no streak day", func(t *testing.T) {
		r := newStreakRig(nil)
		r.open(t, "u1")
		r.day(1)
		r.repo.statuses["u1"] = ledger.UserStatus{UserID: "u1", Banned: true, Version: 1}
		r.repo.eligible["u1"] = ledger.EarnEligibility{UserID: "u1", CanEarn: false, Version: 1}
		if res := r.open(t, "u1"); res.Outcome != earn.OutcomeUserBanned || res.Amount != 0 {
			t.Fatalf("res = %+v", res)
		}
		if row := r.repo.streaks[1]; row.Kind != earn.StreakRefused || row.Outcome != earn.OutcomeUserBanned || row.Days != 0 {
			t.Errorf("row = %+v", row)
		}
		r.repo.statuses["u1"] = ledger.UserStatus{UserID: "u1", Version: 2}
		if res := r.open(t, "u1"); res.Outcome != earn.OutcomeAlreadyProcessed {
			t.Errorf("unbanned the same day = %+v", res)
		}
		r.day(2)
		if res := r.open(t, "u1"); res.Outcome != earn.OutcomeNotEligible || r.repo.streaks[2].Outcome != earn.OutcomeNotEligible {
			t.Errorf("not eligible = %+v", res)
		}
		r.repo.eligible["u1"] = ledger.EarnEligibility{UserID: "u1", CanEarn: true, Version: 2}
		r.day(3)
		// Tue and Wed were refused: a refused day is decided already, no freeze saves it, the run breaks.
		if res := r.open(t, "u1"); res.Outcome != earn.OutcomeAwarded || res.StreakDay != 1 {
			t.Errorf("eligible again = %+v", res)
		}
	})
	t.Run("Mon counted, Tue not eligible, Wed eligible: the refused Tue breaks the run", func(t *testing.T) {
		r := newStreakRig(nil)
		r.open(t, "u1")
		r.day(1)
		r.repo.eligible["u1"] = ledger.EarnEligibility{UserID: "u1", CanEarn: false, Version: 1}
		if res := r.open(t, "u1"); res.Outcome != earn.OutcomeNotEligible {
			t.Fatalf("Tue = %+v", res)
		}
		r.repo.eligible["u1"] = ledger.EarnEligibility{UserID: "u1", CanEarn: true, Version: 2}
		r.day(2)
		res := r.open(t, "u1")
		if res.Outcome != earn.OutcomeAwarded || res.StreakDay != 1 || res.FreezesUsed != 0 || res.Amount != 5 {
			t.Fatalf("Wed = %+v", res)
		}
		if len(r.repo.streaks) != 3 || r.repo.streaks[2].Kind != earn.StreakCounted {
			t.Errorf("rows = %+v", r.repo.streaks)
		}
		if v, _ := r.svc.Streak(context.Background(), "u1"); !v.FreeFreezeAvailable {
			t.Errorf("free freeze used on a refused day: %+v", v)
		}
	})
	t.Run("paused answers first, the ban decides the day", func(t *testing.T) {
		r := newStreakRig(offSwitches{earn.RuleSwitchKey(earn.RuleStreak): true})
		r.repo.statuses["u1"] = ledger.UserStatus{UserID: "u1", Banned: true, Version: 1}
		if res := r.open(t, "u1"); res.Outcome != earn.OutcomePaused || r.repo.streaks[0].Kind != earn.StreakRefused {
			t.Errorf("res = %+v rows %+v", res, r.repo.streaks)
		}
	})
	t.Run("phone unverified decides nothing", func(t *testing.T) {
		r := newStreakRig(nil)
		if res := r.send(t, openData("u1", 5, false)); res.Outcome != earn.OutcomePhoneUnverified || len(r.repo.streaks) != 0 {
			t.Fatalf("res = %+v", res)
		}
		if res := r.open(t, "u1"); res.Outcome != earn.OutcomeAwarded || res.StreakDay != 1 {
			t.Errorf("verified later the same day = %+v", res)
		}
	})
	t.Run("paused and unverified decides nothing", func(t *testing.T) {
		r := newStreakRig(offSwitches{earn.CategorySwitchKey(earn.CategoryDaily): true})
		if res := r.send(t, openData("u1", 5, false)); res.Outcome != earn.OutcomePaused || len(r.repo.streaks) != 0 {
			t.Errorf("res = %+v", res)
		}
	})
}

func TestStreakNotCountedAndStaleDay(t *testing.T) {
	r := newStreakRig(nil)
	if res := r.send(t, openData("u1", 2, true)); res.Outcome != earn.OutcomeNotCounted || len(r.repo.streaks) != 0 || len(r.repo.wallets) != 0 {
		t.Fatalf("2 s open = %+v", res)
	}
	r.day(1)
	r.open(t, "u1")
	// A late delivery of Monday's open, after Tuesday was decided.
	r.n++
	ev, raw := appOpened("late", openData("u1", 5, true), streakMonday)
	res, err := r.svc.HandleEvent(context.Background(), ev, raw)
	if err != nil || res.Outcome != earn.OutcomeStaleDay || res.Amount != 0 || len(r.repo.streaks) != 1 {
		t.Errorf("late open = %+v, %v", res, err)
	}
}

// TestStreakDailyCap: the streak counts toward the [150] cap; Day 7's bonus takes what is left.
func TestStreakDailyCap(t *testing.T) {
	r := newStreakRig(nil)
	for i := range 6 {
		r.day(i)
		r.open(t, "u1")
	}
	r.day(6)
	day := earn.LaoDay(r.now)
	r.repo.entries = append(r.repo.entries, ledger.NewEntry{UserID: "u1", Type: ledger.TypeEarn, Category: earn.CategoryCreate,
		Amount: 135, ActionDay: day, RuleKey: "seed"})
	res := r.open(t, "u1")
	if res.Outcome != earn.OutcomeAwarded || res.Amount != 15 || !res.Day7 {
		t.Fatalf("Day 7 near the cap = %+v", res)
	}
	r.day(7)
	r.repo.entries = append(r.repo.entries, ledger.NewEntry{UserID: "u1", Type: ledger.TypeEarn, Category: earn.CategoryCreate,
		Amount: 150, ActionDay: earn.LaoDay(r.now), RuleKey: "seed2"})
	res = r.open(t, "u1")
	if res.Outcome != earn.OutcomeDailyCapReached || res.Amount != 0 || res.StreakDay != 8 || res.EntryID != nil {
		t.Errorf("at the cap = %+v", res)
	}
	if row := r.repo.streaks[len(r.repo.streaks)-1]; row.Kind != earn.StreakCounted || row.Outcome != earn.OutcomeDailyCapReached {
		t.Errorf("row = %+v", row)
	}
}

func TestStreakDuplicateEventReplays(t *testing.T) {
	r := newStreakRig(nil)
	ev, raw := appOpened("same", openData("u1", 5, true), r.now.Add(-time.Minute))
	first, err := r.svc.HandleEvent(context.Background(), ev, raw)
	if err != nil {
		t.Fatal(err)
	}
	again, err := r.svc.HandleEvent(context.Background(), ev, raw)
	if err != nil || !again.Duplicate || again.Amount != first.Amount || again.StreakDay != 1 || len(r.repo.entries) != 1 {
		t.Errorf("redelivery = %+v, %v", again, err)
	}
}

func TestStreakFailureRollsBack(t *testing.T) {
	for _, method := range []string{"LockWallet", "StreakState", "UserBanned", "UserCanEarn", "SumCountingEarnOnDay", "InsertEntry", "InsertStreakDay"} {
		t.Run(method, func(t *testing.T) {
			r := newStreakRig(nil)
			r.open(t, "u1")
			r.day(2) // a saved day is written before the failing step
			r.repo.failOn = method
			ev, raw := appOpened("x", openData("u1", 5, true), r.now.Add(-time.Minute))
			if _, err := r.svc.HandleEvent(context.Background(), ev, raw); err == nil {
				t.Fatal("no error")
			}
			if len(r.repo.entries) != 1 || len(r.repo.streaks) != 1 || r.repo.wallets["u1"].Balance != 5 || len(r.repo.events) != 1 {
				t.Errorf("entries %d rows %d events %d", len(r.repo.entries), len(r.repo.streaks), len(r.repo.events))
			}
		})
	}
	t.Run("switch read", func(t *testing.T) {
		r := newStreakRig(offSwitches{failing: true})
		ev, raw := appOpened("x", openData("u1", 5, true), r.now)
		if _, err := r.svc.HandleEvent(context.Background(), ev, raw); err == nil || len(r.repo.events) != 0 {
			t.Errorf("err = %v", err)
		}
	})
}

func TestStreakRejects(t *testing.T) {
	long := string(make([]byte, ledger.MaxIDLen+1))
	for name, data := range map[string]string{
		"not json":              `[1]`,
		"no user":               `{"foreground_seconds":5,"phone_verified":true}`,
		"no foreground":         `{"user_id":"u1","phone_verified":true}`,
		"negative foreground":   `{"user_id":"u1","foreground_seconds":-1,"phone_verified":true}`,
		"no phone_verified":     `{"user_id":"u1","foreground_seconds":5}`,
		"device id too long":    fmt.Sprintf(`{"user_id":"u1","foreground_seconds":5,"phone_verified":true,"device_id":%q}`, long),
		"fractional foreground": `{"user_id":"u1","foreground_seconds":3.5,"phone_verified":true}`,
	} {
		t.Run(name, func(t *testing.T) {
			r := newStreakRig(nil)
			ev, raw := appOpened("x", data, r.now)
			_, err := r.svc.HandleEvent(context.Background(), ev, raw)
			if be, _ := apperr.As(err); be == nil || be.Code != "VALIDATION_ERROR" || len(r.repo.events) != 0 {
				t.Errorf("err = %v", err)
			}
		})
	}
}

func TestStreakView(t *testing.T) {
	r := newStreakRig(nil)
	v, err := r.svc.Streak(context.Background(), "u1")
	if err != nil || v != (ledger.StreakView{Today: "2026-11-23", FreeFreezeAvailable: true}) {
		t.Fatalf("no streak = %+v, %v", v, err)
	}
	r.open(t, "u1")
	r.day(1)
	r.open(t, "u1")
	v, _ = r.svc.Streak(context.Background(), "u1")
	if v != (ledger.StreakView{Today: "2026-11-24", StreakDays: 2, CycleDay: 2, CountedToday: true, FreeFreezeAvailable: true}) {
		t.Errorf("counted today = %+v", v)
	}
	r.day(2)
	v, _ = r.svc.Streak(context.Background(), "u1")
	if !v.ReminderDue || v.CountedToday || v.StreakDays != 2 {
		t.Errorf("not opened today = %+v", v)
	}
	r.repo.failOn = "StreakState"
	if _, err := r.svc.Streak(context.Background(), "u1"); err == nil {
		t.Error("no error")
	}
}

// TestStreakReminders: users with a run of 2+ days not opened today, in user order, paged.
func TestStreakReminders(t *testing.T) {
	r := newStreakRig(nil)
	for _, u := range []string{"a", "b", "c", "d"} {
		r.open(t, u)
	}
	r.day(1)
	r.open(t, "a")
	r.open(t, "b")
	r.open(t, "d")
	r.open(t, "e")
	r.day(2)
	r.open(t, "d") // opened today: no push
	r.now = r.now.Add(10 * time.Hour)
	page, err := r.svc.StreakReminders(context.Background(), "", 0)
	if err != nil {
		t.Fatal(err)
	}
	// a and b: runs of 2 through yesterday; c: Monday plus Tuesday the free freeze will save; d:
	// opened today; e: a run of 1.
	if page.Day != "2026-11-25" || len(page.Items) != 3 || page.Items[0] != (ledger.StreakReminder{UserID: "a", StreakDays: 2}) ||
		page.Items[1].UserID != "b" || page.Items[2] != (ledger.StreakReminder{UserID: "c", StreakDays: 2}) || page.NextAfter != "e" || page.More {
		t.Fatalf("page = %+v", page)
	}
	page, _ = r.svc.StreakReminders(context.Background(), "a", 1)
	if len(page.Items) != 1 || page.Items[0].UserID != "b" || page.NextAfter != "b" || !page.More {
		t.Errorf("second page = %+v", page)
	}
	// d opened today and e has a run of 1: a full page with no item still has more after it.
	page, _ = r.svc.StreakReminders(context.Background(), "c", 1)
	if len(page.Items) != 0 || page.NextAfter != "e" || !page.More {
		t.Errorf("filtered page = %+v", page)
	}
	page, _ = r.svc.StreakReminders(context.Background(), "e", 10)
	if len(page.Items) != 0 || page.NextAfter != "e" || page.More {
		t.Errorf("past the end = %+v", page)
	}
	for _, bad := range []int{-1, ledger.MaxReminderLimit + 1} {
		if _, err := r.svc.StreakReminders(context.Background(), "", bad); err == nil {
			t.Errorf("limit %d accepted", bad)
		}
	}
	r.repo.failOn = "StreakCandidates"
	if _, err := r.svc.StreakReminders(context.Background(), "", 10); err == nil {
		t.Error("no error")
	}
}

func TestAppOpenedVectors(t *testing.T) {
	runVectors(t, "../../contracts/events/vectors/app.opened.*.json", 4)
}

// The app.opened schema lists exactly the payload's fields; the required ones are those without
// omitempty.
func TestAppOpenedSchemaMatchesPayload(t *testing.T) {
	raw, err := os.ReadFile("../../contracts/events/app.opened.v1.schema.json")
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
	var all, required []string
	for f := range reflect.TypeFor[earn.AppOpened]().Fields() {
		name, opts, _ := strings.Cut(f.Tag.Get("json"), ",")
		all = append(all, name)
		if opts != "omitempty" {
			required = append(required, name)
		}
	}
	if schema.Properties.Type.Const != ledger.EventAppOpened {
		t.Errorf("type const = %q", schema.Properties.Type.Const)
	}
	if got := slices.Sorted(maps.Keys(schema.Properties.Data.Properties)); !slices.Equal(got, slices.Sorted(slices.Values(all))) {
		t.Errorf("data properties %v, AppOpened fields %v", got, all)
	}
	if got := slices.Sorted(slices.Values(schema.Properties.Data.Required)); !slices.Equal(got, slices.Sorted(slices.Values(required))) {
		t.Errorf("data required %v, AppOpened required %v", got, required)
	}
}
