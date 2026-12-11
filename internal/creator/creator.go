// Package creator is creator eligibility (intent 0041): identity's creator.eligibility_changed
// snapshot, its validation, the rule of who earns creator cash on a Lao day, and the launch-day
// deadline. Pure: it imports no other module and writes no money; callers pass the Lao zone.
package creator

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"time"
)

const (
	// Basis of an eligibility on a day (req. 7).
	BasisFounding = "founding"
	BasisTarget   = "target"
	BasisNone     = "none"

	// ReasonNotCreator: no snapshot in force on the day (never a creator, or not yet).
	ReasonNotCreator = "not_creator"

	// The target floors [100] followers and [1,500] views (Business :223); the columns' CHECKs say the same.
	MinFollowersTarget = 100
	MinViewsTarget     = 1500

	// MaxUserIDLen bounds user_id (req. 1).
	MaxUserIDLen = 128

	monthLayout = "2006-01"
)

// Bases is the basis vocabulary (the staff contract's CreatorBasis enum).
var Bases = []string{BasisFounding, BasisTarget, BasisNone}

// Target is the latest month-close result: Month is the first day of the closed month.
type Target struct {
	Month           time.Time
	Met             bool
	Followers       int64
	FollowersTarget int64
	Views30d        int64
	ViewsTarget     int64
}

// Snapshot is a user's whole creator state at Version. Dates (FoundingFrom, FoundingUntil,
// EffectiveOn, Target.Month) are Lao calendar dates held as midnight UTC.
type Snapshot struct {
	UserID        string
	Version       int64
	PayoutReady   bool
	FoundingFrom  *time.Time
	FoundingUntil *time.Time
	Target        *Target
	OccurredAt    time.Time
	// EffectiveOn is the Lao day of OccurredAt: the first day this snapshot applies.
	EffectiveOn time.Time
	// EventID and ReceivedAt are set on stored snapshots (the staff history).
	EventID    string
	ReceivedAt time.Time
}

// Eligibility is EligibleOn's answer for one day.
type Eligibility struct {
	Eligible bool
	Basis    string
	Reason   string
	Version  int64 // the snapshot's version; 0 when none was in force
}

// EligibleOn says whether the creator earns on day d (a date), given s, the snapshot in force on d
// (the highest version with EffectiveOn <= d; nil when none). payout_ready does not gate earning
// (Business #22); a Founding Creator needs no target inside the window.
func EligibleOn(s *Snapshot, d time.Time) Eligibility {
	if s == nil {
		return Eligibility{Basis: BasisNone, Reason: ReasonNotCreator}
	}
	e := Eligibility{Basis: BasisNone, Version: s.Version}
	day := dateOf(d)
	switch {
	case s.FoundingFrom != nil && s.FoundingUntil != nil && !day.Before(dateOf(*s.FoundingFrom)) && !day.After(dateOf(*s.FoundingUntil)):
		e.Basis = BasisFounding
	case s.Target != nil && s.Target.Met:
		e.Basis = BasisTarget
	}
	e.Eligible = e.Basis != BasisNone
	return e
}

// InForce is the snapshot in force on day d among snaps: the highest version with EffectiveOn <= d;
// nil when none is.
func InForce(snaps []Snapshot, d time.Time) *Snapshot {
	var s *Snapshot
	day := dateOf(d)
	for i := range snaps {
		if !snaps[i].EffectiveOn.After(day) && (s == nil || snaps[i].Version > s.Version) {
			s = &snaps[i]
		}
	}
	return s
}

// FoundingEveryDay: EligibleOn's basis is founding on every day from first to last (dates), each
// day decided by the snapshot in force on it.
func FoundingEveryDay(snaps []Snapshot, first, last time.Time) bool {
	for d := dateOf(first); !d.After(dateOf(last)); d = d.AddDate(0, 0, 1) {
		if EligibleOn(InForce(snaps, d), d).Basis != BasisFounding {
			return false
		}
	}
	return true
}

// Deadline is CREATOR_LAUNCH_DAY + 6 calendar months at 00:00 in loc, clamped to the month's last
// day when that day does not exist (Business :245, Spec A :421; intents 0043, 0044, 0046).
func Deadline(launchDay time.Time, loc *time.Location) time.Time {
	y, m, d := launchDay.Date()
	first := time.Date(y, m+6, 1, 0, 0, 0, 0, loc)
	if last := first.AddDate(0, 1, -1).Day(); d > last {
		d = last
	}
	return time.Date(first.Year(), first.Month(), d, 0, 0, 0, 0, loc)
}

// Invalid is a payload Validate refuses (the event answers 422 VALIDATION_ERROR, nothing stored).
type Invalid struct{ Msg string }

func (e *Invalid) Error() string { return e.Msg }

func invalid(format string, args ...any) error { return &Invalid{Msg: fmt.Sprintf(format, args...)} }

type wireTarget struct {
	Month           *string `json:"month"`
	Met             *bool   `json:"met"`
	Followers       *int64  `json:"followers"`
	FollowersTarget *int64  `json:"followers_target"`
	Views30d        *int64  `json:"views_30d"`
	ViewsTarget     *int64  `json:"views_target"`
}

// requiredKeys must each be present in data, null where the field allows it (req. 1).
var requiredKeys = []string{"user_id", "version", "payout_ready", "founding_from", "founding_until", "target"}

// Validate checks the data of creator.eligibility_changed received with occurredAt (req. 1-2) and
// returns its snapshot; launchDay is CREATOR_LAUNCH_DAY and loc the Lao zone (EffectiveOn).
// Any refusal is an *Invalid.
func Validate(data []byte, occurredAt, launchDay time.Time, loc *time.Location) (Snapshot, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil || fields == nil {
		return Snapshot{}, invalid("data is not a valid creator.eligibility_changed payload")
	}
	for _, k := range requiredKeys {
		if _, ok := fields[k]; !ok {
			return Snapshot{}, invalid("data.%s is required", k)
		}
	}
	s := Snapshot{OccurredAt: occurredAt.UTC(), EffectiveOn: dateOf(occurredAt.In(loc))}

	var userID *string
	if decode(fields["user_id"], &userID) != nil || userID == nil || *userID == "" || len(*userID) > MaxUserIDLen {
		return Snapshot{}, invalid("data.user_id must be a string of 1-%d bytes", MaxUserIDLen)
	}
	s.UserID = *userID
	var version *int64
	if decode(fields["version"], &version) != nil || version == nil || *version < 1 {
		return Snapshot{}, invalid("data.version must be an integer >= 1")
	}
	s.Version = *version
	var ready *bool
	if decode(fields["payout_ready"], &ready) != nil || ready == nil {
		return Snapshot{}, invalid("data.payout_ready must be a boolean")
	}
	s.PayoutReady = *ready

	from, err := optDate(fields["founding_from"], "founding_from")
	if err != nil {
		return Snapshot{}, err
	}
	until, err := optDate(fields["founding_until"], "founding_until")
	if err != nil {
		return Snapshot{}, err
	}
	switch {
	case (from == nil) != (until == nil):
		return Snapshot{}, invalid("data.founding_from and data.founding_until must both be dates or both null")
	case from != nil && until.Before(*from):
		return Snapshot{}, invalid("data.founding_until must not be before data.founding_from")
	case from != nil && from.Before(dateOf(launchDay)):
		return Snapshot{}, invalid("data.founding_from must not be before CREATOR_LAUNCH_DAY %s", launchDay.Format(time.DateOnly))
	}
	s.FoundingFrom, s.FoundingUntil = from, until

	if s.Target, err = target(fields["target"]); err != nil {
		return Snapshot{}, err
	}
	return s, nil
}

func target(raw json.RawMessage) (*Target, error) {
	if isNull(raw) {
		return nil, nil
	}
	var w *wireTarget
	if decode(raw, &w) != nil || w == nil {
		return nil, invalid("data.target must be an object or null")
	}
	if w.Month == nil || w.Met == nil || w.Followers == nil || w.FollowersTarget == nil || w.Views30d == nil || w.ViewsTarget == nil {
		return nil, invalid("data.target needs month, met, followers, followers_target, views_30d and views_target")
	}
	month, err := time.Parse(monthLayout, *w.Month)
	if err != nil {
		return nil, invalid("data.target.month must be YYYY-MM")
	}
	t := &Target{Month: month, Met: *w.Met, Followers: *w.Followers, FollowersTarget: *w.FollowersTarget,
		Views30d: *w.Views30d, ViewsTarget: *w.ViewsTarget}
	switch {
	case t.Followers < 0 || t.Views30d < 0:
		return nil, invalid("data.target.followers and data.target.views_30d must be >= 0")
	case t.FollowersTarget < MinFollowersTarget:
		return nil, invalid("data.target.followers_target must be >= %d", MinFollowersTarget)
	case t.ViewsTarget < MinViewsTarget:
		return nil, invalid("data.target.views_target must be >= %d", MinViewsTarget)
	case t.Followers > math.MaxInt32 || t.FollowersTarget > math.MaxInt32:
		return nil, invalid("data.target.followers and data.target.followers_target must be at most %d", math.MaxInt32)
	case t.Met != (t.Followers >= t.FollowersTarget && t.Views30d >= t.ViewsTarget):
		return nil, invalid("data.target.met must equal followers >= followers_target and views_30d >= views_target")
	}
	return t, nil
}

func optDate(raw json.RawMessage, name string) (*time.Time, error) {
	if isNull(raw) {
		return nil, nil
	}
	var s string
	if decode(raw, &s) != nil {
		return nil, invalid("data.%s must be a YYYY-MM-DD date or null", name)
	}
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return nil, invalid("data.%s must be a YYYY-MM-DD date or null", name)
	}
	return &d, nil
}

// decode reads one JSON value into v: a fraction or a string where an integer belongs is refused.
func decode(raw json.RawMessage, v any) error {
	return json.NewDecoder(bytes.NewReader(raw)).Decode(v)
}

func isNull(raw json.RawMessage) bool { return bytes.Equal(bytes.TrimSpace(raw), []byte("null")) }

// dateOf is t's calendar date (in t's own zone) as midnight UTC.
func dateOf(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}
