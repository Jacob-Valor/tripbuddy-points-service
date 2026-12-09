package ledger

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

const (
	// EventAppOpened: the backend received one app session of a user (intent 0051, Spec §1.1).
	EventAppOpened   = "app.opened"
	SourceStreak     = "streak"
	ReasonStreak     = "Streak"
	ReasonStreakDay7 = "StreakDay7"

	DefaultReminderLimit = 100
	MaxReminderLimit     = 500
)

// StreakRecord is a user's streak state plus what orders their streak_days rows.
type StreakRecord struct {
	earn.StreakState
	Version     int       // highest version stored; 0 when none
	LastDecided time.Time // latest day of any kind (refused included); zero when none
}

// StreakDay is one streak_days row.
type StreakDay struct {
	UserID        string
	Version       int
	LaoDay        time.Time
	Kind          string
	Outcome       string
	Days          int    // run length; 0 on a refused day (NULL)
	Freeze        string // saved days only
	BoughtFreezes int
	Day7          bool
	Points        int
	EntryID       *int64
	BonusEntryID  *int64
	EventID       string
}

// StreakCandidate is a user whose latest streak day is recent, for the 8 PM reminder.
type StreakCandidate struct {
	UserID string
	State  earn.StreakState
}

// StreakTx is the part of the event transaction the streak needs.
type StreakTx interface {
	StreakState(ctx context.Context, userID string) (StreakRecord, error)
	InsertStreakDay(ctx context.Context, d StreakDay) error
}

// StreakView is GET /api/v1/buddy-points/streak.
type StreakView struct {
	Today               string `json:"today"`
	StreakDays          int    `json:"streak_days"`
	CycleDay            int    `json:"cycle_day"`
	CountedToday        bool   `json:"counted_today"`
	FreeFreezeAvailable bool   `json:"free_freeze_available"`
	BoughtFreezes       int    `json:"bought_freezes"`
	NextOpenIsDay7      bool   `json:"next_open_is_day7"`
	ReminderDue         bool   `json:"reminder_due"`
}

// StreakReminder is one user the backend may push at 8 PM.
type StreakReminder struct {
	UserID     string `json:"user_id"`
	StreakDays int    `json:"streak_days"`
}

// ReminderPage is GET /internal/v1/streak-reminders.
type ReminderPage struct {
	Day       string           `json:"day"`
	Items     []StreakReminder `json:"items"`
	NextAfter string           `json:"next_after"`
	// More: the page was full, so users after NextAfter may follow; false is the end. NextAfter
	// passes users the page looked at and left out (run under 2), so an empty page can have more.
	More bool `json:"more"`
}

// streakPauseKeys are the switches that pause streak earning: the rule and the daily category.
var streakPauseKeys = []string{earn.RuleSwitchKey(earn.RuleStreak), earn.CategorySwitchKey(earn.CategoryDaily)}

func (s *Service) prepareAppOpened(ctx context.Context, ev Event) (applyFn, error) {
	var o earn.AppOpened
	if err := json.Unmarshal(ev.Data, &o); err != nil {
		return nil, apperr.Validation("data is not a valid app.opened payload")
	}
	switch {
	case o.UserID == "":
		return nil, apperr.Validation("data.user_id is required")
	case o.ForegroundSeconds == nil || *o.ForegroundSeconds < 0:
		return nil, apperr.Validation("data.foreground_seconds is required and must be >= 0")
	case o.PhoneVerified == nil:
		return nil, apperr.Validation("data.phone_verified is required")
	case len(o.PhoneID) > MaxIDLen || len(o.DeviceID) > MaxIDLen:
		return nil, apperr.Validation(fmt.Sprintf("data.phone_id and data.device_id must be at most %d bytes", MaxIDLen))
	}
	// Read before the transaction: a switch applies to events received after its change commits.
	off, err := s.switches.Off(ctx, streakPauseKeys...)
	if err != nil {
		return nil, err
	}
	paused := len(off) > 0
	return func(ctx context.Context, tx Tx) (EventResult, error) { return s.applyAppOpened(ctx, tx, ev, o, paused) }, nil
}

// applyAppOpened decides a user's Lao day of occurred_at from one open (intent 0051). Under the
// wallet lock: an open under the counted-open time is not_counted; a day already decided answers
// already_processed (a day before it stale_day); a kill switch or the user's state (EarnRefusal:
// ban, eligibility, deletion, age, test group) decides the day without points (paused still counts
// as a streak day for an otherwise qualifying user); an unverified phone decides nothing. Otherwise
// the missed days a freeze saves are written, then the day with +5 and, on Day 7, the +20 bonus,
// under the [150] daily cap.
func (s *Service) applyAppOpened(ctx context.Context, tx Tx, ev Event, o earn.AppOpened, paused bool) (EventResult, error) {
	day := earn.LaoDay(ev.OccurredAt.UTC())
	res := EventResult{EventID: ev.EventID, Type: ev.Type, ActionDay: day.Format(time.DateOnly)}
	if !s.settings.Streak.Counted(o) {
		res.Outcome = earn.OutcomeNotCounted
		return res, s.complete(ctx, tx, res)
	}

	// Serialises this user's writes: the streak state and the day's cap sum cannot race.
	w, err := tx.LockWallet(ctx, o.UserID)
	if err != nil {
		return res, err
	}
	rec, err := tx.StreakState(ctx, o.UserID)
	if err != nil {
		return res, err
	}
	if res.Outcome = streakDayDecided(rec, day); res.Outcome != "" {
		return res, s.complete(ctx, tx, res)
	}

	// The user's state decides what is stored even while paused; a paused open assigns nobody to
	// the test group (stateRefusal).
	refused, err := s.stateRefusal(ctx, tx, EarnCheck{UserID: o.UserID, Paused: paused, Day: day, MinAge: earn.AgePoints, Wallet: w, Now: s.now().UTC()})
	if err != nil {
		return res, err
	}
	row := streakRows(ctx, tx, ev, o.UserID, rec.Version)
	res.Outcome = streakRefusal(paused, refused, *o.PhoneVerified)
	if refused != "" || !*o.PhoneVerified {
		return res, s.refuseStreakDay(ctx, tx, res, rec, day, refused, row)
	}
	return s.countStreakDay(ctx, tx, res, o, rec, day, paused, row)
}

// streakDayDecided is the outcome of an open on a day already decided (or before it), "" for a new day.
func streakDayDecided(rec StreakRecord, day time.Time) string {
	switch {
	case rec.LastDecided.IsZero():
		return ""
	case rec.LastDecided.Equal(day):
		return earn.OutcomeAlreadyProcessed
	case day.Before(rec.LastDecided):
		return earn.OutcomeStaleDay
	}
	return ""
}

// streakRows writes this event's streak_days rows, numbering versions on from version.
func streakRows(ctx context.Context, tx Tx, ev Event, userID string, version int) func(StreakDay) error {
	return func(d StreakDay) error {
		version++
		d.UserID, d.Version, d.EventID = userID, version, ev.EventID
		return tx.InsertStreakDay(ctx, d)
	}
}

// streakRefusal is the answer in the refusal order of posts, "" when nothing refuses. What is
// stored follows the user instead: a refused user's day is decided without a streak day, an
// unverified phone decides nothing (no streak before phone verification), and a paused qualifying
// day still counts.
func streakRefusal(paused bool, refused string, phoneVerified bool) string {
	switch {
	case paused:
		return earn.OutcomePaused
	case refused != "":
		return refused
	case !phoneVerified:
		return earn.OutcomePhoneUnverified
	}
	return ""
}

// refuseStreakDay stores a refused user's day as refused; an unverified phone stores no day.
func (s *Service) refuseStreakDay(ctx context.Context, tx Tx, res EventResult, rec StreakRecord, day time.Time, refused string, row func(StreakDay) error) error {
	if refused != "" {
		if err := row(StreakDay{LaoDay: day, Kind: earn.StreakRefused, Outcome: refused, BoughtFreezes: rec.BoughtFreezes}); err != nil {
			return err
		}
	}
	return s.complete(ctx, tx, res)
}

// countStreakDay writes the missed days a freeze saves, then the counted day: paid unless paused,
// in which case it counts for the streak, pays nothing and is never paid later.
func (s *Service) countStreakDay(ctx context.Context, tx Tx, res EventResult, o earn.AppOpened, rec StreakRecord, day time.Time, paused bool, row func(StreakDay) error) (EventResult, error) {
	step := s.settings.Streak.Advance(rec.StreakState, day)
	for _, sv := range step.Saved {
		err := row(StreakDay{LaoDay: sv.Day, Kind: earn.StreakSaved, Outcome: earn.OutcomeSaved, Days: sv.Days,
			Freeze: sv.Freeze, BoughtFreezes: rec.BoughtFreezes})
		if err != nil {
			return res, err
		}
	}
	res.StreakDay, res.FreezesUsed = step.Days, len(step.Saved)
	d := StreakDay{LaoDay: day, Kind: earn.StreakCounted, Days: step.Days, BoughtFreezes: step.BoughtFreezes}
	if paused {
		d.Outcome = earn.OutcomePaused
		return res, s.finishStreak(ctx, tx, res, d, row)
	}
	d.Day7, res.Day7 = step.Day7, step.Day7
	if err := s.payStreakDay(ctx, tx, o, day, step, &res, &d); err != nil {
		return res, err
	}
	return res, s.finishStreak(ctx, tx, res, d, row)
}

// payStreakDay posts the day's points and the Day 7 bonus under the daily cap, filling res and d.
func (s *Service) payStreakDay(ctx context.Context, tx Tx, o earn.AppOpened, day time.Time, step earn.StreakStep, res *EventResult, d *StreakDay) error {
	earned, err := tx.SumCountingEarnOnDay(ctx, o.UserID, day, s.settings.CountingCategories)
	if err != nil {
		return err
	}
	dayPts, bonus := s.settings.StreakPoints(step, earned)
	res.Outcome = earn.OutcomeDailyCapReached
	if dayPts > 0 {
		res.Outcome, res.RuleKey = earn.OutcomeAwarded, earn.StreakRuleKey(day, o.UserID, 1)
		id, err := s.postStreak(ctx, tx, o, day, dayPts, 1, ReasonStreak)
		if err != nil {
			return err
		}
		d.EntryID, res.EntryID = id, id
	}
	if bonus > 0 {
		id, err := s.postStreak(ctx, tx, o, day, bonus, 2, ReasonStreakDay7)
		if err != nil {
			return err
		}
		d.BonusEntryID = id
	}
	res.Amount, d.Points, d.Outcome = dayPts+bonus, dayPts+bonus, res.Outcome
	return nil
}

func (s *Service) finishStreak(ctx context.Context, tx Tx, res EventResult, d StreakDay, row func(StreakDay) error) error {
	if err := row(d); err != nil {
		return err
	}
	return s.complete(ctx, tx, res)
}

// postStreak books one streak earn through PostEntry: category daily (counts toward the cap),
// TripBuddy-funded, never locked (Spec B.1), rule_key streak:{lao date}:earn:{user}:{seq}.
func (s *Service) postStreak(ctx context.Context, tx Tx, o earn.AppOpened, day time.Time, amount, seq int, reason string) (*int64, error) {
	key := earn.StreakRuleKey(day, o.UserID, seq)
	p, err := s.PostEntry(ctx, tx, NewEntry{
		UserID: o.UserID, Type: TypeEarn, Category: earn.CategoryDaily, Amount: amount, RuleKey: key,
		ActionDay: day, FundedBy: FundedTripbuddy, Reason: reason, SourceType: SourceStreak,
		SourceID: day.Format(time.DateOnly), PhoneID: o.PhoneID, DeviceID: o.DeviceID,
	})
	if err != nil {
		return nil, err
	}
	if p.Duplicate { // the day row is checked first under the same lock; kept as the database's word
		return nil, fmt.Errorf("streak entry %s exists without its streak day", key)
	}
	return &p.Entry.ID, nil
}

// Streak is the signed-in user's streak on today's Lao date (GET /api/v1/buddy-points/streak).
func (s *Service) Streak(ctx context.Context, userID string) (StreakView, error) {
	rec, err := s.repo.StreakState(ctx, userID)
	if err != nil {
		return StreakView{}, err
	}
	today := earn.LaoDay(s.now())
	st := s.settings.Streak.Status(rec.StreakState, today)
	return StreakView{
		Today: today.Format(time.DateOnly), StreakDays: st.Days, CycleDay: st.CycleDay, CountedToday: st.CountedToday,
		FreeFreezeAvailable: st.FreeFreezeAvailable, BoughtFreezes: st.BoughtFreezes,
		NextOpenIsDay7: st.NextOpenIsDay7, ReminderDue: st.ReminderDue,
	}, nil
}

// StreakReminders lists, in user order after the cursor, the users due the 8 PM push today (Spec
// §1.1: a run of 2+ days, no counted open today). The backend applies the user's push setting.
func (s *Service) StreakReminders(ctx context.Context, after string, limit int) (ReminderPage, error) {
	switch {
	case limit == 0:
		limit = DefaultReminderLimit
	case limit < 1 || limit > MaxReminderLimit:
		return ReminderPage{}, apperr.Validation(fmt.Sprintf("limit must be between 1 and %d", MaxReminderLimit))
	}
	st := s.settings.Streak
	today := earn.LaoDay(s.now())
	since := today.AddDate(0, 0, -st.StreakLookbackDays())
	cands, err := s.repo.StreakCandidates(ctx, today, since, after, limit)
	if err != nil {
		return ReminderPage{}, err
	}
	page := ReminderPage{Day: today.Format(time.DateOnly), Items: []StreakReminder{}, NextAfter: after}
	for _, c := range cands {
		if v := st.Status(c.State, today); v.ReminderDue {
			page.Items = append(page.Items, StreakReminder{UserID: c.UserID, StreakDays: v.Days})
		}
		page.NextAfter = c.UserID
	}
	page.More = len(cands) == limit
	return page, nil
}
