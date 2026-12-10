// Package earn turns product events into earn decisions. Pure rules: no I/O.
package earn

import "time"

// Bracket is one per-day post band: posts numbered From..To (1-based, inclusive) earn Points.
type Bracket struct {
	From, To int
	Points   int
}

// Settings holds the bracketed values from Business §3 / Spec Appendix A.
type Settings struct {
	MinCaptionLength int
	PostBrackets     []Bracket
	DailyCap         int
	PostLock         time.Duration
	// CountingCategories count toward DailyCap (Play does not).
	CountingCategories []string
	// MaxFutureSkew is how far past the service clock occurred_at may be (producer clock drift).
	MaxFutureSkew time.Duration
	// MaxEventAge is the oldest occurred_at accepted; the relay retries for about a day.
	MaxEventAge time.Duration
	// Review holds the review rule's values (intent 0050).
	Review ReviewSettings
	// Streak is the daily streak (Spec §1.1, Appendix A "Earn · Daily"; intent 0051).
	Streak StreakSettings
	// RefuseUnknownAge refuses an earn of a user with no known birth date (age_unknown, Spec §3.3,
	// intent 0052). Off in Default so a caller that sends no ages keeps paying; cmd/api sets it from
	// EARN_AGE_UNKNOWN (default allow until the age backfill, then refuse: ops/age-check.md).
	RefuseUnknownAge bool
	// TestGroup is the no-points test group (RM §8.1, intent 0054).
	TestGroup TestGroupSettings
}

// Default is the product spec (docs/spec-source.md).
var Default = Settings{
	MinCaptionLength: 10,
	PostBrackets: []Bracket{
		{From: 1, To: 3, Points: 10},
		{From: 4, To: 5, Points: 5},
	},
	DailyCap:           150,
	PostLock:           7 * 24 * time.Hour,
	CountingCategories: []string{CategoryDaily, CategoryCreate, CategoryVisit},
	MaxFutureSkew:      5 * time.Minute,
	MaxEventAge:        7 * 24 * time.Hour,
	Review:             DefaultReview,
	Streak: StreakSettings{
		DayPoints: 5, Day7Bonus: 20, CycleDays: 7, CountedOpen: 3 * time.Second, MaxBoughtFreezes: 2,
	},
	TestGroup: TestGroupSettings{
		Length:      90 * 24 * time.Hour,
		MinPerGroup: 1570,
		FillBP:      5000,
		AfterFullBP: 500,
		SmallBP:     2000,
	},
}

const (
	CategoryDaily  = "daily"
	CategoryCreate = "create"
	CategoryVisit  = "visit"
	CategoryPlay   = "play"
)

// Categories lists every earn category (the point_entries.category CHECK also allows "admin").
var Categories = []string{CategoryDaily, CategoryCreate, CategoryVisit, CategoryPlay}

// RulePost is the earn rule of post.created; its kill switch is RuleSwitchKey(RulePost).
const RulePost = "post"

// Kill switch keys that pause earning (intent 0002): earn.rule.<rule> and earn.category.<category>.
const (
	RuleSwitchPrefix     = "earn.rule."
	CategorySwitchPrefix = "earn.category."
)

func RuleSwitchKey(rule string) string { return RuleSwitchPrefix + rule }

func CategorySwitchKey(category string) string { return CategorySwitchPrefix + category }
