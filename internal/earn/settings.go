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
}

const (
	CategoryDaily  = "daily"
	CategoryCreate = "create"
	CategoryVisit  = "visit"
	CategoryPlay   = "play"
)
