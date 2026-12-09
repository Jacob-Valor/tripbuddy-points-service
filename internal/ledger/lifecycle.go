package ledger

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// Account lifecycle (intents 0052-0054): per-user age and deletion state from versioned user
// events, the no-points test group, and the refusal every earn rule and the voucher spend read
// inside their write transaction after the wallet lock.

const (
	// EventUserAgeChanged: the Lao dates a user turns 13 and 18 (intent 0052), null when no birth
	// date is on file.
	EventUserAgeChanged = "user.age_changed"
	// EventUserDeletionRequested / EventUserDeletionCancelled: the user asked to delete the account,
	// or undid it within the grace period (intent 0053, Spec §3.2).
	EventUserDeletionRequested = "user.deletion_requested"
	EventUserDeletionCancelled = "user.deletion_cancelled"
)

// AgeEvent is the data of user.age_changed. Both dates are YYYY-MM-DD Lao dates, both null when
// the age is unknown. Points never receives the birth date itself.
type AgeEvent struct {
	UserID    string  `json:"user_id"`
	Turns13On *string `json:"turns_13_on"`
	Turns18On *string `json:"turns_18_on"`
	Version   int64   `json:"version"`
}

// UserAge is one user.age_changed to store under the version guard.
type UserAge struct {
	UserID  string
	Age     earn.Age
	Version int64
	EventID string
}

// AccountDeletion is a user's deletion state: Pending from user.deletion_requested (RequestedAt is
// its occurred_at) until a newer user.deletion_cancelled.
type AccountDeletion struct {
	UserID      string
	Pending     bool
	RequestedAt time.Time // zero when not pending
	Version     int64
	EventID     string
}

// TestGroupRun is one test_group_changes row: a start (Running, with its split) or an end. The ID
// of a start is the run id its members carry.
type TestGroupRun struct {
	ID        int64
	Running   bool
	Split     string
	ChangedAt time.Time
}

// TestGroupMember is a user's one assignment (test_group_members); it never changes.
type TestGroupMember struct {
	UserID     string
	RunID      int64
	InTest     bool
	Bucket     int
	SplitBP    int
	AssignedAt time.Time
}

// LifecycleTx is the part of the event transaction the lifecycle state needs.
type LifecycleTx interface {
	// UserAge is the user's age; Known false when no row or no birth date.
	UserAge(ctx context.Context, userID string) (earn.Age, error)
	// ApplyUserAge stores a when its version is higher than the stored one (T37).
	ApplyUserAge(ctx context.Context, a UserAge) (bool, error)
	// AccountDeletion is the user's deletion state; ok false when none was ever received.
	AccountDeletion(ctx context.Context, userID string) (d AccountDeletion, ok bool, err error)
	// ApplyAccountDeletion stores d when its version is higher than the stored one (T37).
	ApplyAccountDeletion(ctx context.Context, d AccountDeletion) (bool, error)
	// TestGroupRun is the latest test group change; ok false when no test ever ran.
	TestGroupRun(ctx context.Context) (r TestGroupRun, ok bool, err error)
	TestGroupMember(ctx context.Context, userID string) (m TestGroupMember, ok bool, err error)
	// TestGroupCounts is how many members of run are in the test and in the control group.
	TestGroupCounts(ctx context.Context, runID int64) (inTest, inControl int, err error)
	// InsertTestGroupMember stores m unless the user already has an assignment.
	InsertTestGroupMember(ctx context.Context, m TestGroupMember) error
}

func (s *Service) prepareUserAge(_ context.Context, ev Event) (applyFn, error) {
	var keys map[string]json.RawMessage
	var a AgeEvent
	if json.Unmarshal(ev.Data, &keys) != nil || json.Unmarshal(ev.Data, &a) != nil {
		return nil, apperr.Validation("data is not a valid user.age_changed payload")
	}
	if _, ok13 := keys["turns_13_on"]; !ok13 {
		return nil, apperr.Validation("data.turns_13_on is required (null when unknown)")
	}
	if _, ok18 := keys["turns_18_on"]; !ok18 {
		return nil, apperr.Validation("data.turns_18_on is required (null when unknown)")
	}
	if a.UserID == "" {
		return nil, apperr.Validation("data.user_id is required")
	}
	if a.Version <= 0 {
		return nil, apperr.Validation("data.version must be > 0")
	}
	age, err := parseAge(a)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, tx Tx) (EventResult, error) {
		res := EventResult{EventID: ev.EventID, Type: ev.Type, Outcome: OutcomeApplied}
		applied, err := tx.ApplyUserAge(ctx, UserAge{UserID: a.UserID, Age: age, Version: a.Version, EventID: ev.EventID})
		if err != nil {
			return res, err
		}
		if !applied {
			res.Outcome = OutcomeStaleVersion
		}
		return res, s.complete(ctx, tx, res)
	}, nil
}

// parseAge checks the two dates: both null (unknown) or both dates, the 18th after the 13th.
func parseAge(a AgeEvent) (earn.Age, error) {
	if (a.Turns13On == nil) != (a.Turns18On == nil) {
		return earn.Age{}, apperr.Validation("data.turns_13_on and data.turns_18_on are both null or both dates")
	}
	if a.Turns13On == nil {
		return earn.Age{}, nil
	}
	t13, err13 := time.Parse(time.DateOnly, *a.Turns13On)
	t18, err18 := time.Parse(time.DateOnly, *a.Turns18On)
	if err13 != nil || err18 != nil {
		return earn.Age{}, apperr.Validation("data.turns_13_on and data.turns_18_on must be YYYY-MM-DD")
	}
	if !t18.After(t13) {
		return earn.Age{}, apperr.Validation("data.turns_18_on must be after data.turns_13_on")
	}
	return earn.Age{Known: true, Turns13On: t13, Turns18On: t18}, nil
}

func (s *Service) prepareAccountDeletion(_ context.Context, ev Event) (applyFn, error) {
	var u UserEvent
	if err := json.Unmarshal(ev.Data, &u); err != nil {
		return nil, apperr.Validation(fmt.Sprintf("data is not a valid %s payload", ev.Type))
	}
	if u.UserID == "" {
		return nil, apperr.Validation("data.user_id is required")
	}
	if u.Version <= 0 {
		return nil, apperr.Validation("data.version must be > 0")
	}
	d := AccountDeletion{UserID: u.UserID, Version: u.Version, EventID: ev.EventID}
	if ev.Type == EventUserDeletionRequested {
		// The grace period counts from when the user asked, not from when the event arrived.
		d.Pending, d.RequestedAt = true, ev.OccurredAt.UTC()
	}
	return func(ctx context.Context, tx Tx) (EventResult, error) {
		res := EventResult{EventID: ev.EventID, Type: ev.Type, Outcome: OutcomeApplied}
		applied, err := tx.ApplyAccountDeletion(ctx, d)
		if err != nil {
			return res, err
		}
		if !applied {
			res.Outcome = OutcomeStaleVersion
		}
		return res, s.complete(ctx, tx, res)
	}, nil
}

// EarnCheck is what an earn rule tells EarnRefusal about the action.
type EarnCheck struct {
	UserID string
	Paused bool      // a kill switch of the rule was off when the event was received
	Day    time.Time // the action's Lao day (earn.LaoDay): the age is checked on it
	MinAge int       // earn.AgePoints, or earn.AgeAdult for sponsor games (Spec §3.3)
	Wallet Wallet    // as LockWallet returned it, before this action: a wallet never used is a new user
	Now    time.Time // the write instant (test group assignment and window)
}

// EarnRefusal is the outcome that stops an earn before its rule, or "" when nothing does. Every
// earn rule (post, campaign; streak and review when they ship) calls it inside its write
// transaction after LockWallet, so a state change committed before the lock is seen. Order: kill
// switch, ban, not eligible, deletion pending, age, test group (intents 0017, 0018, 0052-0054).
// The test group step may assign the user (one row, first sight during a run).
func (s *Service) EarnRefusal(ctx context.Context, tx Tx, c EarnCheck) (string, error) {
	if c.Paused {
		return earn.OutcomePaused, nil
	}
	return s.stateRefusal(ctx, tx, c)
}

// stateRefusal is EarnRefusal after the kill switch step, for a rule that stores the user's state
// even while paused (the streak). A paused check assigns nobody to the test group: only a paid
// earn's first sight may; an existing member is still withheld.
func (s *Service) stateRefusal(ctx context.Context, tx Tx, c EarnCheck) (string, error) {
	if out, err := s.userRefusal(ctx, tx, c.UserID, c.MinAge, c.Day); err != nil || out != "" {
		return out, err
	}
	in, err := s.inTestGroup(ctx, tx, c)
	if err != nil || !in {
		return "", err
	}
	return earn.OutcomeTestGroup, nil
}

// SpendRefusal is the per-user check the 1a voucher spend makes inside its write transaction after
// LockWallet, before any entry: "" when the user may spend on a reward of minAge (reward_snapshots
// .min_age) on Lao day day, else user_banned, not_eligible, deletion_pending, under_age or
// age_unknown. The test group is not checked: a test user has no points to spend.
func (s *Service) SpendRefusal(ctx context.Context, tx Tx, userID string, minAge int, day time.Time) (string, error) {
	return s.userRefusal(ctx, tx, userID, max(minAge, earn.AgePoints), day)
}

// userRefusal is the per-user state shared by earn and spend.
func (s *Service) userRefusal(ctx context.Context, tx Tx, userID string, minAge int, day time.Time) (string, error) {
	banned, err := tx.UserBanned(ctx, userID)
	if err != nil || banned {
		return refusedIf(banned, earn.OutcomeUserBanned), err
	}
	canEarn, err := tx.UserCanEarn(ctx, userID)
	if err != nil || !canEarn {
		return refusedIf(!canEarn, earn.OutcomeNotEligible), err
	}
	d, _, err := tx.AccountDeletion(ctx, userID)
	if err != nil || d.Pending {
		return refusedIf(d.Pending, earn.OutcomeDeletionPending), err
	}
	return s.AgeRefusal(ctx, tx, userID, minAge, day)
}

func refusedIf(refused bool, outcome string) string {
	if refused {
		return outcome
	}
	return ""
}

// AgeRefusal is the age step alone (Spec §3.3): "" when the user is at least minAge on Lao day
// day, under_age when not, age_unknown when no birth date is known and the setting refuses it.
// A minAge above 18 is refused with an error (points holds only the 13th and 18th birthdays).
func (s *Service) AgeRefusal(ctx context.Context, tx LifecycleTx, userID string, minAge int, day time.Time) (string, error) {
	age, err := tx.UserAge(ctx, userID)
	if err != nil {
		return "", err
	}
	return s.settings.DecideAge(age, minAge, day)
}

// inTestGroup reports whether the user earns nothing because of the running test (RM §8.1). A
// user seen for the first time during a run is assigned once: a new user (wallet never used) by
// bucket against the split of the moment; a user with points or past activity is not in the test
// and gets no row, and so does any user while the rule is paused. A member of an ended run, or past
// the [90] days, earns again.
func (s *Service) inTestGroup(ctx context.Context, tx Tx, c EarnCheck) (bool, error) {
	run, ok, err := tx.TestGroupRun(ctx)
	if err != nil || !ok || !run.Running {
		return false, err
	}
	m, ok, err := tx.TestGroupMember(ctx, c.UserID)
	if err != nil {
		return false, err
	}
	if !ok {
		if c.Paused || c.Wallet.Balance != 0 || c.Wallet.LastActivityAt != nil {
			return false, nil
		}
		inTest, inControl, err := tx.TestGroupCounts(ctx, run.ID)
		if err != nil {
			return false, err
		}
		bucket := earn.TestGroupBucket(c.UserID)
		split := s.settings.TestGroup.SplitBP(run.Split, inTest, inControl)
		m = TestGroupMember{UserID: c.UserID, RunID: run.ID, InTest: earn.InTestGroup(bucket, split), Bucket: bucket,
			SplitBP: split, AssignedAt: c.Now}
		if err := tx.InsertTestGroupMember(ctx, m); err != nil {
			return false, err
		}
	}
	return m.RunID == run.ID && m.InTest && s.settings.TestGroup.Withheld(m.AssignedAt, c.Now), nil
}
