package ledger

import (
	"context"
	"time"
)

// Repo is the storage port; internal/ledger/pgrepo implements it with sqlc.
type Repo interface {
	// InTx runs fn in one database transaction; fn's error rolls it back.
	InTx(ctx context.Context, fn func(tx Tx) error) error
	// InSnapshot runs fn in one read-only REPEATABLE READ transaction, so every read sees the same snapshot.
	InSnapshot(ctx context.Context, fn func(r Reader) error) error
	// Wallet reads a user's wallet and the points still locked at now in one statement (one
	// snapshot); ok is false when the user has no wallet.
	Wallet(ctx context.Context, userID string, now time.Time) (w Wallet, locked int, ok bool, err error)
	// Campaign reads a campaign outside any transaction (event validation); ok is false when none
	// has that id.
	Campaign(ctx context.Context, id string) (Campaign, bool, error)
	// StreakState reads a user's streak outside any transaction (the app's streak read).
	StreakState(ctx context.Context, userID string) (StreakRecord, error)
	// StreakCandidates lists up to limit users after the cursor whose latest streak day is in
	// [since, day) and who have no streak_days row on day or later (8 PM reminder).
	StreakCandidates(ctx context.Context, day, since time.Time, after string, limit int) ([]StreakCandidate, error)
}

type Reader interface {
	// WalletMismatches lists wallets whose cache disagrees with their entries (Spec B.2).
	WalletMismatches(ctx context.Context) ([]WalletMismatch, error)
	// EntriesAfter lists up to limit entries with id > after, by id.
	EntriesAfter(ctx context.Context, after int64, limit int) ([]FeedEntry, error)
	// UserEntries lists up to limit of a user's entries newest first, id < before when before > 0.
	UserEntries(ctx context.Context, userID string, before int64, limit int) ([]FeedEntry, error)
	// FunderMismatches lists users whose funder accounts do not add up to the wallet (intent 0028).
	FunderMismatches(ctx context.Context) ([]FunderMismatch, error)
	// MoveMismatches lists user funder accounts whose balance differs from their entry moves (intent 0033).
	MoveMismatches(ctx context.Context) ([]MoveMismatch, error)
	// ShadowGaps lists shadow debits recorded at or after since that fell short or hit locked points.
	ShadowGaps(ctx context.Context, since time.Time) ([]ShadowGap, error)
	// AccountMismatches lists budget and sponsor accounts whose slices do not hold what the approved
	// issue log put in minus what earns drew out (intent 0030).
	AccountMismatches(ctx context.Context) ([]AccountMismatch, error)
	// BudgetGaps lists earns recorded at or after since that no budget slice could pay.
	BudgetGaps(ctx context.Context, since time.Time) ([]BudgetDraw, error)
	// ShadowOn reads ShadowSwitchKey in the snapshot; a key with no row is on.
	ShadowOn(ctx context.Context) (bool, error)
	// EndAccountMismatches lists end accounts whose slices differ from their entry moves plus
	// their gaps (intent 0036).
	EndAccountMismatches(ctx context.Context) ([]EndMismatch, error)
	// ReviewQueue lists pending staff review items of q.Kind ("" both), earliest due first
	// (Review.Due with q's durations), then by review id.
	ReviewQueue(ctx context.Context, q ReviewQueueQuery) ([]Review, error)
	// Review reads one review row; ok is false when none has that id.
	Review(ctx context.Context, reviewID string) (Review, bool, error)
	// EndSliceGaps lists moves out of end accounts recorded at or after since that the slices
	// could not give.
	EndSliceGaps(ctx context.Context, since time.Time) ([]EndSliceGap, error)
}

// Switches reports which kill switches are off; internal/killswitch implements it. A key with no
// row is on.
type Switches interface {
	Off(ctx context.Context, keys ...string) ([]string, error)
}

// AdjustmentTx is the part of a write transaction a staff adjustment needs: lock the wallet, add
// the entry, move the balance and, in shadow, the funder accounts (Service.ApplyAdjustment).
type AdjustmentTx interface {
	FunderTx
	// LockWallet creates the wallet if missing and locks its row (SELECT … FOR UPDATE).
	LockWallet(ctx context.Context, userID string) (Wallet, error)
	// InsertEntry returns false when rule_key already exists (already applied).
	InsertEntry(ctx context.Context, e NewEntry) (Entry, bool, error)
	ApplyToWallet(ctx context.Context, userID string, amount int, activityAt *time.Time) error
}

type Tx interface {
	AdjustmentTx
	CampaignTx
	ReviewTx
	StreakTx
	LifecycleTx
	// InsertInboundEvent returns false when event_id was already received.
	InsertInboundEvent(ctx context.Context, e InboundEvent) (bool, error)
	// StoredInboundEvent returns the result and payload hash of an already received event.
	StoredInboundEvent(ctx context.Context, eventID string) (StoredEvent, error)
	CompleteInboundEvent(ctx context.Context, c InboundCompletion) error
	// UserBanned reports whether the user's latest status is banned; no row is not banned.
	UserBanned(ctx context.Context, userID string) (bool, error)
	// ApplyUserStatus stores s when its version is higher than the stored one (or none is stored);
	// false means the stored version is equal or higher and nothing changed (T37).
	ApplyUserStatus(ctx context.Context, s UserStatus) (bool, error)
	// UserCanEarn reports whether the user's latest earn eligibility allows earning; no row can earn.
	UserCanEarn(ctx context.Context, userID string) (bool, error)
	// ApplyEarnEligibility stores e when its version is higher than the stored one (or none is
	// stored); false means the stored version is equal or higher and nothing changed (T37).
	ApplyEarnEligibility(ctx context.Context, e EarnEligibility) (bool, error)
	PostDecidedBefore(ctx context.Context, userID, postID string) (bool, error)
	CountQualifiedPostsOnDay(ctx context.Context, userID string, day time.Time) (int, error)
	RecordPostDecision(ctx context.Context, d PostDecision) error
	SumCountingEarnOnDay(ctx context.Context, userID string, day time.Time, categories []string) (int, error)
	// PriorPosting returns what PostEntry booked for ruleKey (entry and write-off); ok is false
	// when nothing was.
	PriorPosting(ctx context.Context, userID, ruleKey string) (p Posted, ok bool, err error)
	InsertWriteOff(ctx context.Context, w WriteOff) error
	// EarnToTakeBack returns the entry booked under earnKey and whether it was already taken back
	// (a take_back reversing it, or a write-off under takeBackKey); ok is false when none exists.
	EarnToTakeBack(ctx context.Context, earnKey, takeBackKey string) (e Earned, ok bool, err error)
	// Creators is the creator module's event port bound to this transaction (intent 0041).
	Creators() CreatorEvents
	// CreatorCash is the creator cash module's event port bound to this transaction (intent 0042).
	CreatorCash() CreatorCashEvents
	// BanHolds is the creator payout module's ban port bound to this transaction (intent 0043).
	BanHolds() BanHolds
}

// BanHolds keeps creator payout ban holds in step with user.banned and user.unbanned, in the event
// transaction after user_status (intent 0043 req. 13); cmd/api wires internal/payout's adapter, so
// the ledger imports no payout code.
type BanHolds interface {
	// Banned opens the user's ban hold, or moves the open one to this ban, when the user has creator
	// cash. kind is "", BanCheating or BanTimed; until is set for a timed ban only.
	Banned(ctx context.Context, userID, eventID, kind string, until *time.Time, bannedAt, receivedAt time.Time) error
	// Unbanned releases the user's open ban hold, if any.
	Unbanned(ctx context.Context, userID, eventID string, at time.Time) error
}

// CreatorEvents stores creator events in the event transaction; cmd/api wires internal/creator's
// adapter (ledger/pgrepo calls the factory with its transaction), so the ledger imports no creator code.
type CreatorEvents interface {
	// ApplyEligibility validates the data of one creator.eligibility_changed (an invalid payload is
	// an apperr.Invalid) and stores it; false means its version was already stored or is lower
	// than the creator's current one (stale_version).
	ApplyEligibility(ctx context.Context, eventID string, occurredAt, receivedAt time.Time, data []byte) (bool, error)
}

// CreatorCashEvents stores creator.views_qualified in the event transaction; cmd/api wires
// internal/creatorcash's adapter, so the ledger imports no creator cash code.
type CreatorCashEvents interface {
	// ApplyViews validates one count (an invalid payload is an apperr.Invalid) and decides it;
	// paused is the creator.earn switch read before the transaction. It returns the outcome and
	// the post_day amount in LAK (0 when no row was written).
	ApplyViews(ctx context.Context, eventID string, receivedAt time.Time, paused bool, data []byte) (string, int64, error)
}

// Earned is an earn entry a take-back may reverse (post.deleted, intent 0032).
type Earned struct {
	ID             int64
	Amount         int
	ActionDay      time.Time // the Lao day whose funder account it credited (shadow)
	FundedBy       string
	SpendableAfter *time.Time
	TakenBack      bool
}

type Wallet struct {
	UserID         string
	Balance        int
	LastActivityAt *time.Time
}

type NewEntry struct {
	UserID          string
	Type            string
	Category        string
	Amount          int
	RuleKey         string
	ActionDay       time.Time
	FundedBy        string
	SpendableAfter  *time.Time
	Reason          string
	SourceType      string
	SourceID        string
	ApprovalID      string    // set when a second person approved (Spec §6 P1 rule); "" otherwise
	ReversesEntryID int64     // the entry a take-back or refund corrects (money rule 1); 0 for none
	ReversesDay     time.Time // that entry's action_day: the shadow debits its day account first
	PhoneID         string    // who, for the 1a anti-fraud checks (Spec B.1); "" when not sent
	DeviceID        string    // app install id (Spec §3.0); "" when not sent
	CreatedAt       time.Time // the transaction's write instant (Spec B.1 created_at)
}

type Entry struct {
	ID int64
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

// UserStatus is one user.banned / user.unbanned to store under the version guard.
type UserStatus struct {
	UserID  string
	Banned  bool
	Version int64
	EventID string
}

// EarnEligibility is one user.earning_changed to store under the version guard.
type EarnEligibility struct {
	UserID  string
	CanEarn bool
	Reason  string
	Version int64
	EventID string
}
