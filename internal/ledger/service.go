// Package ledger owns the Buddy Point money rules (Spec Appendix B). No net/http, no SQL:
// storage goes through Repo, implemented in internal/ledger/pgrepo.
package ledger

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

const (
	EventPostCreated        = "post.created"
	EventPostDeleted        = "post.deleted"
	EventUserBanned         = "user.banned"
	EventUserUnbanned       = "user.unbanned"
	EventUserEarningChanged = "user.earning_changed"
	// EventCreatorEligibilityChanged is identity's creator snapshot (intent 0041), stored by
	// internal/creator through the CreatorEvents port.
	EventCreatorEligibilityChanged = "creator.eligibility_changed"
	// EventCreatorViewsQualified is the backend's daily count of a post's qualified views or clicks
	// (intent 0042), stored by internal/creatorcash through the CreatorCashEvents port.
	EventCreatorViewsQualified = "creator.views_qualified"
	// CreatorEarnSwitch stops new creator cash earning (intent 0042 req. 21; creatorcash.SwitchKey).
	CreatorEarnSwitch = "creator.earn"

	// Outcomes of the user events (user.banned, user.unbanned, user.earning_changed,
	// user.age_changed, user.deletion_*): applied, or ignored because the stored version is equal or
	// newer (T37).
	OutcomeApplied      = "applied"
	OutcomeStaleVersion = "stale_version"

	FundedTripbuddy = "tripbuddy"
	SourcePost      = "post"
	ReasonPost      = "Post"

	// MaxIDLen bounds phone_id and device_id (the column CHECK says the same).
	MaxIDLen = 128
)

// UserEvent is the data of user.banned and user.unbanned. Version only goes up per user (T37).
type UserEvent struct {
	UserID  string `json:"user_id"`
	Version int64  `json:"version"`
}

// BanEvent is the data of user.banned: UserEvent plus the backend's optional ban kind and end
// (intent 0043 proposal 7, the names of contracts/http/backend-ban.proposal.md).
type BanEvent struct {
	UserEvent
	Kind  string     `json:"kind,omitempty"`
	Until *time.Time `json:"until,omitempty"`
}

// Ban kinds of user.banned. No kind, null or a kind points does not know is a ban whose reason
// points was not told.
const (
	BanCheating = "cheating"
	BanTimed    = "timed"
)

// normalized validates a timed ban's until against occurred_at and returns the ban the hold port
// gets. Any other kind still bans (spec req. 15, the safe side, owner 2026-12-10): an unknown kind
// becomes no kind, and until is dropped.
func (b BanEvent) normalized(occurredAt time.Time) (BanEvent, error) {
	switch b.Kind {
	case BanTimed:
		if b.Until == nil {
			return b, apperr.Validation("data.until is required for a timed ban")
		}
		if !b.Until.After(occurredAt) {
			return b, apperr.Validation("data.until must be after occurred_at")
		}
		return b, nil
	case BanCheating:
	default:
		b.Kind = ""
	}
	b.Until = nil
	return b, nil
}

// EarningEvent is the data of user.earning_changed (identity, intent 0018). Version is identity's
// accounts.status_version, so it only goes up per user. user.banned and user.unbanned carry their
// sender's own counter: points orders each in its own table (earn_eligibility, user_status).
type EarningEvent struct {
	UserID  string `json:"user_id"`
	CanEarn *bool  `json:"can_earn"`
	Reason  string `json:"reason"`
	Version int64  `json:"version"`
}

// EarnReasons is the reason vocabulary of user.earning_changed (the earn_eligibility CHECK says
// the same).
var EarnReasons = []string{"vendor_member", "sponsor_member", "staff_account", "none"}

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
	// WrittenOff is the part of a take-back the balance no longer held, recorded in fraud_write_offs.
	WrittenOff int `json:"written_off,omitempty"`
	// app.opened (intent 0051): the run length on the day, the missed days a freeze saved first,
	// and whether the day completed a 7-day cycle.
	StreakDay   int  `json:"streak_day,omitempty"`
	FreezesUsed int  `json:"freezes_used,omitempty"`
	Day7        bool `json:"day7,omitempty"`
	// AmountLAK is creator.views_qualified's post_day amount in LAK (0 when no row was written);
	// absent for every other type. Creator cash is never points.
	AmountLAK *int64 `json:"amount_lak,omitempty"`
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

// earnPauseKeys are the kill switches that pause post earning (intent 0002, spec req. 2): the post
// rule and the category it pays.
var earnPauseKeys = []string{earn.RuleSwitchKey(earn.RulePost), earn.CategorySwitchKey(earn.CategoryCreate)}

// applyFn writes one validated event inside the event transaction.
type applyFn func(ctx context.Context, tx Tx) (EventResult, error)

// eventTypes validates each handled type's data and returns how to apply it. Any other type is
// UNKNOWN_EVENT_TYPE.
var eventTypes = map[string]func(s *Service, ctx context.Context, ev Event) (applyFn, error){
	EventPostCreated:               (*Service).preparePost,
	EventPostDeleted:               (*Service).preparePostDeleted,
	EventUserBanned:                (*Service).prepareUserStatus,
	EventUserUnbanned:              (*Service).prepareUserStatus,
	EventUserEarningChanged:        (*Service).prepareEarnEligibility,
	EventCampaignActivity:          (*Service).prepareCampaign,
	EventCreatorEligibilityChanged: (*Service).prepareCreatorEligibility,
	EventReviewCreated:             (*Service).prepareReview,
	EventReviewDeleted:             (*Service).prepareReviewDeleted,
	EventAppOpened:                 (*Service).prepareAppOpened,
	EventUserAgeChanged:            (*Service).prepareUserAge,
	EventUserDeletionRequested:     (*Service).prepareAccountDeletion,
	EventUserDeletionCancelled:     (*Service).prepareAccountDeletion,
	EventCreatorViewsQualified:     (*Service).prepareCreatorViews,
}

// HandleEvent applies one inbound event in a single transaction. raw is stored for audit.
func (s *Service) HandleEvent(ctx context.Context, ev Event, raw []byte) (EventResult, error) {
	if ev.EventID == "" {
		return EventResult{}, apperr.Validation("event_id is required")
	}
	prepare, ok := eventTypes[ev.Type]
	if !ok {
		return EventResult{}, apperr.New(apperr.Invalid, "UNKNOWN_EVENT_TYPE", fmt.Sprintf("Unknown event type %q", ev.Type))
	}
	if ev.OccurredAt.IsZero() {
		return EventResult{}, apperr.Validation("occurred_at is required")
	}
	// Checked before any write, so a corrected re-send with the same event_id is still accepted.
	now := s.now()
	if ev.OccurredAt.After(now.Add(s.settings.MaxFutureSkew)) {
		return EventResult{}, apperr.Validation("occurred_at is in the future")
	}
	if ev.OccurredAt.Before(now.Add(-s.settings.MaxEventAge)) {
		return EventResult{}, apperr.Validation("occurred_at is too old")
	}
	apply, err := prepare(s, ctx, ev)
	if err != nil {
		return EventResult{}, err
	}
	hash, err := payloadHash(raw)
	if err != nil {
		return EventResult{}, err
	}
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
				return apperr.Validation("event_id reused with a different payload")
			}
			if err := json.Unmarshal(stored.Result, &res); err != nil {
				return fmt.Errorf("decode stored result: %w", err)
			}
			res.Duplicate = true
			return nil
		}
		res, err = apply(ctx, tx)
		return err
	})
	return res, err
}

func (s *Service) preparePost(ctx context.Context, ev Event) (applyFn, error) {
	var p earn.PostCreated
	if err := json.Unmarshal(ev.Data, &p); err != nil {
		return nil, apperr.Validation("data is not a valid post.created payload")
	}
	if p.PostID == "" || p.UserID == "" {
		return nil, apperr.Validation("data.post_id and data.user_id are required")
	}
	if p.NewMediaCount < 0 || p.CaptionLength < 0 {
		return nil, apperr.Validation("data.new_media_count and data.caption_length must be >= 0")
	}
	if len(p.PhoneID) > MaxIDLen || len(p.DeviceID) > MaxIDLen {
		return nil, apperr.Validation(fmt.Sprintf("data.phone_id and data.device_id must be at most %d bytes", MaxIDLen))
	}
	if p.Kind != "" && p.Kind != earn.KindPost && p.Kind != earn.KindReel {
		return nil, apperr.Validation("data.kind must be post or reel")
	}
	// Read before the transaction: a switch applies to events received after its change commits.
	off, err := s.switches.Off(ctx, earnPauseKeys...)
	if err != nil {
		return nil, err
	}
	paused := len(off) > 0
	return func(ctx context.Context, tx Tx) (EventResult, error) { return s.applyPost(ctx, tx, ev, p, paused) }, nil
}

func (s *Service) prepareUserStatus(_ context.Context, ev Event) (applyFn, error) {
	var b BanEvent
	var data any = &b.UserEvent // user.unbanned has neither kind nor until
	if ev.Type == EventUserBanned {
		data = &b
	}
	if err := json.Unmarshal(ev.Data, data); err != nil {
		return nil, apperr.Validation(fmt.Sprintf("data is not a valid %s payload", ev.Type))
	}
	if b.UserID == "" {
		return nil, apperr.Validation("data.user_id is required")
	}
	if b.Version <= 0 {
		return nil, apperr.Validation("data.version must be > 0")
	}
	b, err := b.normalized(ev.OccurredAt)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, tx Tx) (EventResult, error) { return s.applyUserStatus(ctx, tx, ev, b) }, nil
}

// applyUserStatus stores the ban state when its version is newer than the stored one (T37); an
// equal or older version changes nothing and answers stale_version. No entry is written, so the
// pull feed shows nothing. Only an applied change moves a creator payout ban hold, so a late, older
// ban never opens one after a newer unban (intent 0043 req. 13).
func (s *Service) applyUserStatus(ctx context.Context, tx Tx, ev Event, b BanEvent) (EventResult, error) {
	res := EventResult{EventID: ev.EventID, Type: ev.Type, Outcome: OutcomeApplied}
	banned := ev.Type == EventUserBanned
	applied, err := tx.ApplyUserStatus(ctx, UserStatus{UserID: b.UserID, Banned: banned, Version: b.Version, EventID: ev.EventID})
	if err != nil {
		return res, err
	}
	if !applied {
		res.Outcome = OutcomeStaleVersion
		return res, s.complete(ctx, tx, res)
	}
	now := s.now().UTC()
	if banned {
		err = tx.BanHolds().Banned(ctx, b.UserID, ev.EventID, b.Kind, b.Until, ev.OccurredAt, now)
	} else {
		err = tx.BanHolds().Unbanned(ctx, b.UserID, ev.EventID, now)
	}
	if err != nil {
		return res, err
	}
	return res, s.complete(ctx, tx, res)
}

func (s *Service) prepareEarnEligibility(_ context.Context, ev Event) (applyFn, error) {
	var e EarningEvent
	if err := json.Unmarshal(ev.Data, &e); err != nil {
		return nil, apperr.Validation(fmt.Sprintf("data is not a valid %s payload", ev.Type))
	}
	if e.UserID == "" {
		return nil, apperr.Validation("data.user_id is required")
	}
	if e.CanEarn == nil {
		return nil, apperr.Validation("data.can_earn is required")
	}
	if !slices.Contains(EarnReasons, e.Reason) {
		return nil, apperr.Validation(fmt.Sprintf("data.reason must be one of %v", EarnReasons))
	}
	if e.Version <= 0 {
		return nil, apperr.Validation("data.version must be > 0")
	}
	return func(ctx context.Context, tx Tx) (EventResult, error) { return s.applyEarnEligibility(ctx, tx, ev, e) }, nil
}

// applyEarnEligibility stores whether the user may earn when its version is newer than the stored
// one (T37); an equal or older version changes nothing and answers stale_version. No entry is
// written, so the pull feed shows nothing.
func (s *Service) applyEarnEligibility(ctx context.Context, tx Tx, ev Event, e EarningEvent) (EventResult, error) {
	res := EventResult{EventID: ev.EventID, Type: ev.Type, Outcome: OutcomeApplied}
	applied, err := tx.ApplyEarnEligibility(ctx, EarnEligibility{
		UserID: e.UserID, CanEarn: *e.CanEarn, Reason: e.Reason, Version: e.Version, EventID: ev.EventID,
	})
	if err != nil {
		return res, err
	}
	if !applied {
		res.Outcome = OutcomeStaleVersion
	}
	return res, s.complete(ctx, tx, res)
}

// prepareCreatorEligibility hands the data to the creator port inside the event transaction, after
// the inbound_events row: the port validates it (an invalid payload rolls the transaction back, 422)
// and stores the snapshot under its version guard. No entry is written, so the pull feed shows nothing.
func (s *Service) prepareCreatorEligibility(_ context.Context, ev Event) (applyFn, error) {
	return func(ctx context.Context, tx Tx) (EventResult, error) {
		res := EventResult{EventID: ev.EventID, Type: ev.Type, Outcome: OutcomeApplied}
		applied, err := tx.Creators().ApplyEligibility(ctx, ev.EventID, ev.OccurredAt.UTC(), s.now().UTC(), ev.Data)
		if err != nil {
			return res, err
		}
		if !applied {
			res.Outcome = OutcomeStaleVersion
		}
		return res, s.complete(ctx, tx, res)
	}, nil
}

// prepareCreatorViews reads creator.earn before the transaction, as posts read theirs, then hands
// the data to the creator cash port inside it, after the inbound_events row: the port validates it
// (422 rolls the transaction back) and decides the count. amount is 0: no points move.
func (s *Service) prepareCreatorViews(ctx context.Context, ev Event) (applyFn, error) {
	off, err := s.switches.Off(ctx, CreatorEarnSwitch)
	if err != nil {
		return nil, err
	}
	paused := len(off) > 0
	return func(ctx context.Context, tx Tx) (EventResult, error) {
		res := EventResult{EventID: ev.EventID, Type: ev.Type}
		outcome, lak, err := tx.CreatorCash().ApplyViews(ctx, ev.EventID, s.now().UTC(), paused, ev.Data)
		if err != nil {
			return res, err
		}
		res.Outcome, res.AmountLAK = outcome, &lak
		return res, s.complete(ctx, tx, res)
	}, nil
}

// payloadHash is the SHA-256 of the body's canonical JSON (keys sorted, no insignificant whitespace,
// numbers kept verbatim), so a relay that re-encodes the same event on retry still matches.
func payloadHash(raw []byte) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, apperr.Validation("body is not valid JSON")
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
	w, err := tx.LockWallet(ctx, p.UserID)
	if err != nil {
		return res, err
	}
	// The entry's created_at, taken once the lock is held: the feed hides rows newer than
	// FeedHorizon, so the time from created_at to commit must not include a lock wait.
	now := s.now().UTC()

	decided, err := tx.PostDecidedBefore(ctx, p.UserID, p.PostID)
	if err != nil {
		return res, err
	}
	if decided {
		// The post was decided by an earlier delivery (another event_id); edits earn nothing extra.
		res.Outcome = earn.OutcomeAlreadyProcessed
		return res, s.complete(ctx, tx, res)
	}

	// A kill switch or the author's state (EarnRefusal) refuses the post: it is decided now (not
	// qualified), so it is never paid later, even after the switch is on again or the state changes,
	// and it does not use a daily bracket slot.
	refused, err := s.EarnRefusal(ctx, tx, EarnCheck{UserID: p.UserID, Paused: paused, Day: day, MinAge: earn.AgePoints, Wallet: w, Now: now})
	if err != nil {
		return res, err
	}
	if refused != "" {
		res.Outcome = refused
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
	dec := s.settings.DecidePost(p, now, earn.DayState{QualifiedPostsBefore: posts, EarnedCounting: earned})
	res.Outcome = dec.Outcome

	if dec.Amount > 0 {
		reason := ReasonPost
		if p.Kind == earn.KindReel { // same rules; only History tells it apart (intent 0050)
			reason = ReasonReel
		}
		spendable := dec.SpendableAfter
		e := NewEntry{
			UserID: p.UserID, Type: TypeEarn, Category: earn.CategoryCreate, Amount: dec.Amount,
			RuleKey: res.RuleKey, ActionDay: day, FundedBy: FundedTripbuddy, SpendableAfter: &spendable,
			Reason: reason, SourceType: SourcePost, SourceID: p.PostID, CreatedAt: now,
			PhoneID: p.PhoneID, DeviceID: p.DeviceID,
		}
		entry, inserted, err := tx.InsertEntry(ctx, e)
		if err != nil {
			return res, err
		}
		if inserted {
			if err := tx.ApplyToWallet(ctx, p.UserID, dec.Amount, activityAt(TypeEarn, dec.Amount, now)); err != nil {
				return res, err
			}
			if err := applyShadow(ctx, tx, w.Balance, e, entry.ID); err != nil {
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
	w, lockedRaw, ok, err := s.repo.Wallet(ctx, userID, s.now())
	if err != nil || !ok {
		return WalletView{}, err
	}
	return walletView(w, lockedRaw), nil
}

// walletView clamps the locked points to the balance (a take-back may have spent them).
func walletView(w Wallet, lockedRaw int) WalletView {
	locked := max(min(w.Balance, lockedRaw), 0)
	return WalletView{
		Balance:        w.Balance,
		Locked:         locked,
		Spendable:      max(0, w.Balance-locked),
		LastActivityAt: w.LastActivityAt,
	}
}
