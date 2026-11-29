package ledger

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

const (
	DefaultFeedLimit = 100
	MaxFeedLimit     = 500
	// DefaultEntriesLimit is the page of UserEntries when the caller names no usable size (a larger
	// one is clamped to MaxFeedLimit); the staff wallet page asks for exactly this many.
	DefaultEntriesLimit = 50
	// FeedHorizon hides rows written in the last moments: ids are taken before commit, so a row with
	// a lower id can commit after a higher one, and a reader's cursor must not pass it first. It
	// exceeds the API's statement_timeout (10 s), the longest a statement after created_at can run;
	// created_at is taken after the wallet lock, so lock waits do not count.
	FeedHorizon = 15 * time.Second
)

// FeedEntry is a ledger row as the repo reads it (feed, staff wallet view). SpendableAfter is set on
// the entries that carry a lock (earn, refund) and only the staff wallet view reads it.
type FeedEntry struct {
	ID             int64      `json:"id"`
	UserID         string     `json:"user_id"`
	Type           string     `json:"type"`
	Category       string     `json:"category,omitempty"`
	Amount         int        `json:"amount"`
	RuleKey        string     `json:"rule_key"`
	Reason         string     `json:"reason"`
	SourceType     string     `json:"source_type"`
	SourceID       string     `json:"source_id"`
	CreatedAt      time.Time  `json:"created_at"`
	SpendableAfter *time.Time `json:"spendable_after,omitempty"`
}

// UserEntries lists a user's entries newest first, with id < before when before > 0 (staff view).
func (s *Service) UserEntries(ctx context.Context, userID string, before int64, limit int) ([]FeedEntry, error) {
	if userID == "" {
		return nil, apperr.Validation("user_id is required")
	}
	switch {
	case limit <= 0:
		limit = DefaultEntriesLimit
	case limit > MaxFeedLimit:
		limit = MaxFeedLimit
	}
	var rows []FeedEntry
	err := s.repo.InSnapshot(ctx, func(r Reader) error {
		var err error
		rows, err = r.UserEntries(ctx, userID, before, limit)
		return err
	})
	return rows, err
}

// FeedItem is one feed row as the backend reads it: Type is the event name, not the entry type.
type FeedItem struct {
	ID         int64     `json:"id"`
	Type       string    `json:"type"`
	UserID     string    `json:"user_id"`
	Amount     int       `json:"amount"`
	RuleKey    string    `json:"rule_key"`
	SourceType string    `json:"source_type"`
	SourceID   string    `json:"source_id"`
	CreatedAt  time.Time `json:"created_at"`
}

// feedTypes names each entry type's event in the pull feed (contracts/events/points.feed-item.v1).
var feedTypes = map[string]string{
	TypeEarn:     "points.earned",
	TypeSpend:    "points.spent",
	TypeTakeBack: "points.taken_back",
	TypeExpiry:   "points.expired",
	TypeRefund:   "points.refunded",
	TypeAdmin:    "points.adjusted",
}

// Feed returns ledger entries with id > after, oldest first; limit 0 means DefaultFeedLimit.
func (s *Service) Feed(ctx context.Context, after int64, limit int) ([]FeedItem, error) {
	if after < 0 {
		return nil, apperr.Validation("after must be 0 or more")
	}
	if limit == 0 {
		limit = DefaultFeedLimit
	}
	if limit < 0 || limit > MaxFeedLimit {
		return nil, apperr.Validation("limit must be between 1 and 500")
	}
	// Taken before the snapshot: a row still committing then is not in the page, and only a horizon
	// from before the read keeps rows younger than it out.
	horizon := s.now().Add(-FeedHorizon)
	var rows []FeedEntry
	err := s.repo.InSnapshot(ctx, func(r Reader) error {
		var err error
		rows, err = r.EntriesAfter(ctx, after, limit)
		return err
	})
	if err != nil {
		return nil, err
	}
	// Stop at the first fresh row, never skip it: created_at is taken before the id, so a later id
	// can be older, and serving it would move the reader's cursor past the fresh one.
	if i := slices.IndexFunc(rows, func(e FeedEntry) bool { return !e.CreatedAt.Before(horizon) }); i >= 0 {
		rows = rows[:i]
	}
	items := make([]FeedItem, len(rows))
	for i, e := range rows {
		name, ok := feedTypes[e.Type]
		if !ok {
			return nil, fmt.Errorf("feed: entry %d has type %q with no feed event", e.ID, e.Type)
		}
		items[i] = FeedItem{ID: e.ID, Type: name, UserID: e.UserID, Amount: e.Amount,
			RuleKey: e.RuleKey, SourceType: e.SourceType, SourceID: e.SourceID, CreatedAt: e.CreatedAt.UTC()}
	}
	return items, nil
}
