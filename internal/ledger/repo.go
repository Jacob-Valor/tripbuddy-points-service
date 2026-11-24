package ledger

import (
	"context"
	"errors"
	"time"
)

// ErrBusy means the database gave up waiting (lock or statement timeout, deadlock, serialization
// failure); nothing was written and the caller may retry.
var ErrBusy = errors.New("ledger busy")

// Repo is the storage port; internal/ledger/pgrepo implements it with sqlc.
type Repo interface {
	// InTx runs fn in one database transaction; fn's error rolls it back.
	InTx(ctx context.Context, fn func(tx Tx) error) error
	// InSnapshot runs fn in one read-only REPEATABLE READ transaction, so every read sees the same snapshot.
	InSnapshot(ctx context.Context, fn func(r Reader) error) error
	Ping(ctx context.Context) error
}

// Reader is the set of reads allowed inside a snapshot.
type Reader interface {
	GetWallet(ctx context.Context, userID string) (Wallet, bool, error)
	LockedPoints(ctx context.Context, userID string, now time.Time) (int, error)
	// WalletMismatches lists wallets whose cache disagrees with their entries (Spec B.2).
	WalletMismatches(ctx context.Context) ([]WalletMismatch, error)
	// EntriesAfter lists up to limit entries with id > after and created_at < before, by id.
	EntriesAfter(ctx context.Context, after int64, limit int, before time.Time) ([]FeedEntry, error)
	// UserEntries lists up to limit of a user's entries newest first, id < before when before > 0.
	UserEntries(ctx context.Context, userID string, before int64, limit int) ([]FeedEntry, error)
}

// Switches reports which kill switches are off; internal/killswitch implements it. A key with no
// row is on.
type Switches interface {
	Off(ctx context.Context, keys ...string) ([]string, error)
}

// Tx is the set of operations allowed inside a write transaction.
type Tx interface {
	// InsertInboundEvent returns false when event_id was already received.
	InsertInboundEvent(ctx context.Context, e InboundEvent) (bool, error)
	// StoredInboundEvent returns the result and payload hash of an already received event.
	StoredInboundEvent(ctx context.Context, eventID string) (StoredEvent, error)
	CompleteInboundEvent(ctx context.Context, c InboundCompletion) error
	// LockWallet creates the wallet if missing and locks its row (SELECT … FOR UPDATE).
	LockWallet(ctx context.Context, userID string) (Wallet, error)
	PostDecidedBefore(ctx context.Context, userID, postID string) (bool, error)
	CountQualifiedPostsOnDay(ctx context.Context, userID string, day time.Time) (int, error)
	RecordPostDecision(ctx context.Context, d PostDecision) error
	SumCountingEarnOnDay(ctx context.Context, userID string, day time.Time, categories []string) (int, error)
	// InsertEntry returns false when rule_key already exists (already applied).
	InsertEntry(ctx context.Context, e NewEntry) (Entry, bool, error)
	ApplyToWallet(ctx context.Context, userID string, amount int, activityAt *time.Time) error
}

type Wallet struct {
	UserID         string
	Balance        int
	LastActivityAt *time.Time
}

type NewEntry struct {
	UserID         string
	Type           string
	Category       string
	Amount         int
	RuleKey        string
	ActionDay      time.Time
	FundedBy       string
	SpendableAfter *time.Time
	Reason         string
	SourceType     string
	SourceID       string
	ApprovalID     string    // set when a second person approved (Spec §6 P1 rule); "" otherwise
	PhoneID        string    // who, for the 1a anti-fraud checks (Spec B.1); "" when not sent
	DeviceID       string    // app install id (Spec §3.0); "" when not sent
	CreatedAt      time.Time // the transaction's write instant (Spec B.1 created_at)
}

type Entry struct {
	ID        int64
	CreatedAt time.Time
}

type InboundCompletion struct {
	EventID string
	Result  []byte
}

type InboundEvent struct {
	EventID       string
	Type          string
	Payload       []byte
	PayloadSHA256 []byte
}

type StoredEvent struct {
	Result        []byte
	PayloadSHA256 []byte // nil for events received before hashes were stored
}

// PostDecision is the one earn decision recorded per post; Qualified posts count toward the day's brackets.
type PostDecision struct {
	UserID    string
	PostID    string
	ActionDay time.Time
	Qualified bool
	Outcome   string
	EventID   string
}
