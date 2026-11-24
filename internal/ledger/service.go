// Package ledger owns the Buddy Point money rules (Spec Appendix B). No net/http, no SQL:
// storage goes through Repo, implemented in internal/ledger/pgrepo.
package ledger

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
)

const (
	EventPostCreated = "post.created"

	TypeEarn        = "earn"
	FundedTripbuddy = "tripbuddy"
	SourcePost      = "post"
	ReasonPost      = "Post"

	// MaxIDLen bounds phone_id and device_id (the column CHECK says the same).
	MaxIDLen = 128
)

// Error is a rejected event with a stable code; the HTTP layer answers every *Error with 422.
type Error struct {
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

func invalid(msg string) error {
	return &Error{Code: "VALIDATION_ERROR", Message: msg}
}

// Event is one delivery from the Python outbox.
type Event struct {
	EventID    string          `json:"event_id"`
	Type       string          `json:"type"`
	OccurredAt time.Time       `json:"occurred_at"`
	Data       json.RawMessage `json:"data"`
}

// EventResult is returned for the first delivery and replayed for duplicates.
type EventResult struct {
	EventID   string `json:"event_id"`
	Type      string `json:"type"`
	Outcome   string `json:"outcome"`
	Amount    int    `json:"amount"`
	RuleKey   string `json:"rule_key,omitempty"`
	EntryID   *int64 `json:"entry_id,omitempty"`
	ActionDay string `json:"action_day,omitempty"`
	Duplicate bool   `json:"duplicate"`
}

// WalletView is GET /wallet.
type WalletView struct {
	Balance        int        `json:"balance"`
	Locked         int        `json:"locked"`
	Spendable      int        `json:"spendable"`
	LastActivityAt *time.Time `json:"last_activity_at"`
}

type Service struct {
	repo     Repo
	switches Switches
	settings earn.Settings
	now      func() time.Time
}

func NewService(repo Repo, switches Switches, s earn.Settings, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{repo: repo, switches: switches, settings: s, now: now}
}

// EarnPauseKeys are the kill switches that pause post earning (intent 0002, spec req. 2).
var EarnPauseKeys = []string{"earn.rule.post", "earn.category.create"}

func (s *Service) Ping(ctx context.Context) error { return s.repo.Ping(ctx) }

// HandleEvent applies one inbound event in a single transaction. raw is stored for audit.
func (s *Service) HandleEvent(ctx context.Context, ev Event, raw []byte) (EventResult, error) {
	if ev.EventID == "" {
		return EventResult{}, invalid("event_id is required")
	}
	if ev.Type != EventPostCreated {
		return EventResult{}, &Error{Code: "UNKNOWN_EVENT_TYPE", Message: fmt.Sprintf("Unknown event type %q", ev.Type)}
	}
	if ev.OccurredAt.IsZero() {
		return EventResult{}, invalid("occurred_at is required")
	}
	// Checked before any write, so a corrected re-send with the same event_id is still accepted.
	now := s.now()
	if ev.OccurredAt.After(now.Add(s.settings.MaxFutureSkew)) {
		return EventResult{}, invalid("occurred_at is in the future")
	}
	if ev.OccurredAt.Before(now.Add(-s.settings.MaxEventAge)) {
		return EventResult{}, invalid("occurred_at is too old")
	}
	var p earn.PostCreated
	if err := json.Unmarshal(ev.Data, &p); err != nil {
		return EventResult{}, invalid("data is not a valid post.created payload")
	}
	if p.PostID == "" || p.UserID == "" {
		return EventResult{}, invalid("data.post_id and data.user_id are required")
	}
	if p.NewMediaCount < 0 || p.CaptionLength < 0 {
		return EventResult{}, invalid("data.new_media_count and data.caption_length must be >= 0")
	}
	if len(p.PhoneID) > MaxIDLen || len(p.DeviceID) > MaxIDLen {
		return EventResult{}, invalid("data.phone_id and data.device_id must be at most 128 bytes")
	}

	hash, err := payloadHash(raw)
	if err != nil {
		return EventResult{}, err
	}
	// Read before the transaction: a switch applies to events received after its change commits.
	off, err := s.switches.Off(ctx, EarnPauseKeys...)
	if err != nil {
		return EventResult{}, err
	}
	paused := len(off) > 0
	var res EventResult
	err = s.repo.InTx(ctx, func(tx Tx) error {
		fresh, err := tx.InsertInboundEvent(ctx, InboundEvent{EventID: ev.EventID, Type: ev.Type, Payload: raw, PayloadSHA256: hash})
		if err != nil {
			return err
		}
		if !fresh {
			stored, err := tx.StoredInboundEvent(ctx, ev.EventID)
			if err != nil {
				return err
			}
			if stored.PayloadSHA256 != nil && !bytes.Equal(stored.PayloadSHA256, hash) {
				return invalid("event_id reused with a different payload")
			}
			if err := json.Unmarshal(stored.Result, &res); err != nil {
				return fmt.Errorf("decode stored result: %w", err)
			}
			res.Duplicate = true
			return nil
		}
		res, err = s.applyPost(ctx, tx, ev, p, paused)
		return err
	})
	return res, err
}

// payloadHash is the SHA-256 of the body's canonical JSON (keys sorted, no insignificant whitespace,
// numbers kept verbatim), so a relay that re-encodes the same event on retry still matches.
func payloadHash(raw []byte) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, invalid("body is not valid JSON")
	}
	canonical, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(canonical)
	return sum[:], nil
}

// applyPost decides and books one post. action_day is the user's Lao day of occurred_at. The entry's
// created_at is one write instant for the transaction; spendable_after and last_activity_at derive
// from it (Spec B.1/B.2), so a late delivery still stays locked for the full window.
func (s *Service) applyPost(ctx context.Context, tx Tx, ev Event, p earn.PostCreated, paused bool) (EventResult, error) {
	occurred := ev.OccurredAt.UTC()
	day := earn.LaoDay(occurred)
	res := EventResult{EventID: ev.EventID, Type: ev.Type, ActionDay: day.Format(time.DateOnly), RuleKey: earn.PostRuleKey(p.PostID, p.UserID)}

	// Serialises all writes for this user, so the day counts below cannot race.
	if _, err := tx.LockWallet(ctx, p.UserID); err != nil {
		return res, err
	}
	// The entry's created_at, taken once the lock is held: the feed hides rows newer than
	// FeedHorizon, so the time from created_at to commit must not include a lock wait.
	now := s.now().UTC().Truncate(time.Microsecond) // Postgres keeps microseconds

	decided, err := tx.PostDecidedBefore(ctx, p.UserID, p.PostID)
	if err != nil {
		return res, err
	}
	if decided {
		// The post was decided by an earlier delivery (another event_id); edits earn nothing extra.
		res.Outcome = earn.OutcomeAlreadyProcessed
		return res, s.complete(ctx, tx, res)
	}

	// A kill switch pauses earning: the post is decided now (not qualified), so it is never paid
	// later and does not use a daily bracket slot.
	if paused {
		res.Outcome = earn.OutcomePaused
		err := tx.RecordPostDecision(ctx, PostDecision{
			UserID: p.UserID, PostID: p.PostID, ActionDay: day, Qualified: false, Outcome: res.Outcome, EventID: ev.EventID,
		})
		if err != nil {
			return res, err
		}
		return res, s.complete(ctx, tx, res)
	}

	posts, err := tx.CountQualifiedPostsOnDay(ctx, p.UserID, day)
	if err != nil {
		return res, err
	}
	earned, err := tx.SumCountingEarnOnDay(ctx, p.UserID, day, s.settings.CountingCategories)
	if err != nil {
		return res, err
	}
	dec := s.settings.DecidePost(p, occurred, now, earn.DayState{QualifiedPostsBefore: posts, EarnedCounting: earned})
	res.Outcome = dec.Outcome

	if dec.Amount > 0 {
		spendable := dec.SpendableAfter
		entry, inserted, err := tx.InsertEntry(ctx, NewEntry{
			UserID: p.UserID, Type: TypeEarn, Category: earn.CategoryCreate, Amount: dec.Amount,
			RuleKey: dec.RuleKey, ActionDay: day, FundedBy: FundedTripbuddy, SpendableAfter: &spendable,
			Reason: ReasonPost, SourceType: SourcePost, SourceID: p.PostID, CreatedAt: now,
			PhoneID: p.PhoneID, DeviceID: p.DeviceID,
		})
		if err != nil {
			return res, err
		}
		if inserted {
			if err := tx.ApplyToWallet(ctx, p.UserID, dec.Amount, &now); err != nil {
				return res, err
			}
			res.Amount = dec.Amount
			res.EntryID = &entry.ID
		} else { // the entry predates post_decisions: already booked
			res.Outcome = earn.OutcomeAlreadyProcessed
		}
	}

	err = tx.RecordPostDecision(ctx, PostDecision{
		UserID: p.UserID, PostID: p.PostID, ActionDay: day, Qualified: dec.Qualified, Outcome: dec.Outcome, EventID: ev.EventID,
	})
	if err != nil {
		return res, err
	}
	return res, s.complete(ctx, tx, res)
}

// complete stores the result replayed for duplicate deliveries of the event.
func (s *Service) complete(ctx context.Context, tx Tx, res EventResult) error {
	stored, err := json.Marshal(res)
	if err != nil {
		return err
	}
	return tx.CompleteInboundEvent(ctx, InboundCompletion{EventID: res.EventID, Result: stored})
}

// Wallet returns the B.2 balance view for a user; a user with no wallet has all zeros.
// Balance and locked points are read in one snapshot so a concurrent earn cannot split them.
func (s *Service) Wallet(ctx context.Context, userID string) (WalletView, error) {
	var (
		w         Wallet
		ok        bool
		lockedRaw int
	)
	err := s.repo.InSnapshot(ctx, func(r Reader) error {
		var err error
		if w, ok, err = r.GetWallet(ctx, userID); err != nil || !ok {
			return err
		}
		lockedRaw, err = r.LockedPoints(ctx, userID, s.now())
		return err
	})
	if err != nil || !ok {
		return WalletView{}, err
	}
	locked := max(min(w.Balance, lockedRaw), 0)
	return WalletView{
		Balance:        w.Balance,
		Locked:         locked,
		Spendable:      max(0, w.Balance-locked),
		LastActivityAt: w.LastActivityAt,
	}, nil
}

// IsBusinessError reports whether err is a *Error.
func IsBusinessError(err error) (*Error, bool) {
	var e *Error
	ok := errors.As(err, &e)
	return e, ok
}
