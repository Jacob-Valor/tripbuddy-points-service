package earn

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"time"
)

// Account lifecycle outcomes (intents 0041-0043), set by the ledger after not_eligible, in this
// order: deletion_pending, then under_age / age_unknown, then test_group. Each refuses the action
// the same way as paused: decided, never paid later.
const (
	// OutcomeDeletionPending: the user asked to delete the account (user.deletion_requested) and
	// has not cancelled (Spec §3.2).
	OutcomeDeletionPending = "deletion_pending"
	// OutcomeUnderAge: the user is younger than the rule's minimum age on the action's Lao day
	// (Spec §3.3: points [13]+, sponsor games [18]+).
	OutcomeUnderAge = "under_age"
	// OutcomeAgeUnknown: no birth date is known for the user and Settings.RefuseUnknownAge is on
	// (Spec §3.3: asked once before the first earn).
	OutcomeAgeUnknown = "age_unknown"
	// OutcomeTestGroup: the user is in the no-points test group of the running test (RM §8.1).
	OutcomeTestGroup = "test_group"
)

// The two minimum ages a user.age_changed event answers (Spec §3.3, Appendix A): Buddy Point and
// the Lucky Wheel [13], sponsor games and creator cash [18].
const (
	AgePoints = 13
	AgeAdult  = 18
)

// Age is what points knows of a user's age: the Lao dates the user turns AgePoints and AgeAdult
// (stored as midnight UTC of that date, like LaoDay). Not Known: no birth date on file.
type Age struct {
	Known     bool
	Turns13On time.Time
	Turns18On time.Time
}

// ErrAgeUnsupported: a minimum age above AgeAdult, which the stored dates cannot answer.
var ErrAgeUnsupported = errors.New("earn: minimum age above 18 is not supported")

// DecideAge returns "" when a user of age a may take an action that needs minAge on Lao day day,
// else under_age or age_unknown. minAge <= 13 needs the 13th birthday; 14..18 needs the 18th (the
// only later date points holds, so a 16+ reward is refused to a 16-year-old: the safe side). An
// unknown age is refused only with RefuseUnknownAge.
func (s Settings) DecideAge(a Age, minAge int, day time.Time) (string, error) {
	if minAge > AgeAdult {
		return "", ErrAgeUnsupported
	}
	if !a.Known {
		if s.RefuseUnknownAge {
			return OutcomeAgeUnknown, nil
		}
		return "", nil
	}
	from := a.Turns13On
	if minAge > AgePoints {
		from = a.Turns18On
	}
	if day.Before(from) {
		return OutcomeUnderAge, nil
	}
	return "", nil
}

// Test group splits (RM §8.1, Spec Appendix A "Test group"): standard is [50%] of new users until
// both groups hold [1,570], then [5%]; small (below [5,000] monthly users at launch) is [20%] for
// the whole test.
const (
	SplitStandard = "standard"
	SplitSmall    = "small"
)

// TestGroupSplits is the test_group_changes.split vocabulary (db vocabulary test).
var TestGroupSplits = []string{SplitStandard, SplitSmall}

// TestGroupBuckets is the size of the assignment space: a user's bucket is 0..9999, so a split is
// in basis points.
const TestGroupBuckets = 10000

// TestGroupSettings are the bracketed test group values of Appendix A.
type TestGroupSettings struct {
	Length      time.Duration // a test user earns nothing for this long from assignment [90 days]
	MinPerGroup int           // standard split fills both groups to this before dropping [1,570]
	FillBP      int           // standard split until full [5000 = 50%]
	AfterFullBP int           // standard split once full [500 = 5%]
	SmallBP     int           // small split, the whole test [2000 = 20%]
}

// TestGroupBucket is the user's fixed place in 0..TestGroupBuckets-1: the first 8 bytes of
// SHA-256(user_id). The same user always lands in the same bucket, so the assignment can be
// recomputed from the stored split.
func TestGroupBucket(userID string) int {
	sum := sha256.Sum256([]byte(userID))
	return int(binary.BigEndian.Uint64(sum[:8]) % TestGroupBuckets)
}

// SplitBP is the share of new users (basis points) the test group takes now, given the members
// assigned so far in this run. An unknown split takes nobody.
func (t TestGroupSettings) SplitBP(split string, inTest, inControl int) int {
	switch split {
	case SplitSmall:
		return t.SmallBP
	case SplitStandard:
		if inTest < t.MinPerGroup || inControl < t.MinPerGroup {
			return t.FillBP
		}
		return t.AfterFullBP
	}
	return 0
}

// InTestGroup reports whether a bucket falls in the test group at split splitBP.
func InTestGroup(bucket, splitBP int) bool { return bucket < splitBP }

// Withheld reports whether a test user assigned at assignedAt still earns nothing at now.
func (t TestGroupSettings) Withheld(assignedAt, now time.Time) bool {
	return now.Before(assignedAt.Add(t.Length))
}
