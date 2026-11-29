package ledger_test

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
)

// memRepo is an in-memory ledger.Repo for the service's unit tests. InTx restores the previous
// state when fn fails, like a rolled-back transaction. failOn makes the named method fail.
type memRepo struct {
	events     map[string]ledger.StoredEvent
	decisions  map[string]ledger.PostDecision // user|post
	statuses   map[string]ledger.UserStatus
	eligible   map[string]ledger.EarnEligibility
	entries    []ledger.NewEntry
	wallets    map[string]ledger.Wallet
	mismatches []ledger.WalletMismatch
	failOn     string
	onLock     func() // runs inside LockWallet: a writer waiting on the wallet row
	onRead     func() // runs inside EntriesAfter: a feed read that takes time
}

var errFail = errors.New("injected repo failure")

func newMemRepo() *memRepo {
	return &memRepo{
		events:    map[string]ledger.StoredEvent{},
		decisions: map[string]ledger.PostDecision{},
		statuses:  map[string]ledger.UserStatus{},
		eligible:  map[string]ledger.EarnEligibility{},
		wallets:   map[string]ledger.Wallet{},
	}
}

// offSwitches is a ledger.Switches: the keys mapped to true are off; failing makes Off fail.
type offSwitches map[string]bool

const failing = "<fail>"

func (o offSwitches) Off(_ context.Context, keys ...string) ([]string, error) {
	if o[failing] {
		return nil, errFail
	}
	var off []string
	for _, k := range keys {
		if o[k] {
			off = append(off, k)
		}
	}
	return off, nil
}

func (m *memRepo) fail(method string) error {
	if m.failOn == method {
		return errFail
	}
	return nil
}

func (m *memRepo) InTx(_ context.Context, fn func(ledger.Tx) error) error {
	if err := m.fail("InTx"); err != nil {
		return err
	}
	saved := memRepo{
		events: maps.Clone(m.events), decisions: maps.Clone(m.decisions), statuses: maps.Clone(m.statuses),
		eligible: maps.Clone(m.eligible), entries: slices.Clone(m.entries), wallets: maps.Clone(m.wallets),
	}
	if err := fn(m); err != nil {
		m.events, m.decisions, m.statuses, m.eligible, m.entries, m.wallets = saved.events, saved.decisions, saved.statuses, saved.eligible, saved.entries, saved.wallets
		return err
	}
	return nil
}

func (m *memRepo) UserBanned(_ context.Context, userID string) (bool, error) {
	return m.statuses[userID].Banned, m.fail("UserBanned")
}

func (m *memRepo) ApplyUserStatus(_ context.Context, s ledger.UserStatus) (bool, error) {
	if err := m.fail("ApplyUserStatus"); err != nil {
		return false, err
	}
	if old, ok := m.statuses[s.UserID]; ok && old.Version >= s.Version {
		return false, nil
	}
	m.statuses[s.UserID] = s
	return true, nil
}

func (m *memRepo) UserCanEarn(_ context.Context, userID string) (bool, error) {
	e, ok := m.eligible[userID]
	return !ok || e.CanEarn, m.fail("UserCanEarn")
}

func (m *memRepo) ApplyEarnEligibility(_ context.Context, e ledger.EarnEligibility) (bool, error) {
	if err := m.fail("ApplyEarnEligibility"); err != nil {
		return false, err
	}
	if old, ok := m.eligible[e.UserID]; ok && old.Version >= e.Version {
		return false, nil
	}
	m.eligible[e.UserID] = e
	return true, nil
}

func (m *memRepo) InSnapshot(_ context.Context, fn func(ledger.Reader) error) error {
	if err := m.fail("InSnapshot"); err != nil {
		return err
	}
	return fn(m)
}

func (m *memRepo) GetWallet(_ context.Context, userID string) (ledger.Wallet, bool, error) {
	w, ok := m.wallets[userID]
	return w, ok, m.fail("GetWallet")
}

func (m *memRepo) LockedPoints(_ context.Context, userID string, now time.Time) (int, error) {
	locked := 0
	for _, e := range m.entries {
		if e.UserID == userID && e.SpendableAfter != nil && e.SpendableAfter.After(now) {
			locked += e.Amount
		}
	}
	return locked, m.fail("LockedPoints")
}

func (m *memRepo) InsertInboundEvent(_ context.Context, e ledger.InboundEvent) (bool, error) {
	if err := m.fail("InsertInboundEvent"); err != nil {
		return false, err
	}
	if _, ok := m.events[e.EventID]; ok {
		return false, nil
	}
	m.events[e.EventID] = ledger.StoredEvent{PayloadSHA256: e.PayloadSHA256}
	return true, nil
}

func (m *memRepo) StoredInboundEvent(_ context.Context, eventID string) (ledger.StoredEvent, error) {
	return m.events[eventID], m.fail("StoredInboundEvent")
}

func (m *memRepo) CompleteInboundEvent(_ context.Context, c ledger.InboundCompletion) error {
	if err := m.fail("CompleteInboundEvent"); err != nil {
		return err
	}
	e := m.events[c.EventID]
	e.Result = c.Result
	m.events[c.EventID] = e
	return nil
}

func (m *memRepo) LockWallet(_ context.Context, userID string) (ledger.Wallet, error) {
	if err := m.fail("LockWallet"); err != nil {
		return ledger.Wallet{}, err
	}
	if m.onLock != nil {
		m.onLock()
	}
	w, ok := m.wallets[userID]
	if !ok {
		w = ledger.Wallet{UserID: userID}
		m.wallets[userID] = w
	}
	return w, nil
}

func (m *memRepo) PostDecidedBefore(_ context.Context, userID, postID string) (bool, error) {
	_, ok := m.decisions[userID+"|"+postID]
	return ok, m.fail("PostDecidedBefore")
}

func (m *memRepo) CountQualifiedPostsOnDay(_ context.Context, userID string, day time.Time) (int, error) {
	n := 0
	for _, d := range m.decisions {
		if d.UserID == userID && d.Qualified && d.ActionDay.Equal(day) {
			n++
		}
	}
	return n, m.fail("CountQualifiedPostsOnDay")
}

func (m *memRepo) SumCountingEarnOnDay(_ context.Context, userID string, day time.Time, categories []string) (int, error) {
	sum := 0
	for _, e := range m.entries {
		if e.UserID == userID && e.ActionDay.Equal(day) && e.Type == ledger.TypeEarn && slices.Contains(categories, e.Category) {
			sum += e.Amount
		}
	}
	return sum, m.fail("SumCountingEarnOnDay")
}

func (m *memRepo) RecordPostDecision(_ context.Context, d ledger.PostDecision) error {
	if err := m.fail("RecordPostDecision"); err != nil {
		return err
	}
	m.decisions[d.UserID+"|"+d.PostID] = d
	return nil
}

func (m *memRepo) InsertEntry(_ context.Context, e ledger.NewEntry) (ledger.Entry, bool, error) {
	if err := m.fail("InsertEntry"); err != nil {
		return ledger.Entry{}, false, err
	}
	for _, x := range m.entries {
		if x.RuleKey == e.RuleKey {
			return ledger.Entry{}, false, nil
		}
	}
	m.entries = append(m.entries, e)
	return ledger.Entry{ID: int64(len(m.entries))}, true, nil
}

func (m *memRepo) ApplyToWallet(_ context.Context, userID string, amount int, activityAt *time.Time) error {
	if err := m.fail("ApplyToWallet"); err != nil {
		return err
	}
	w := m.wallets[userID]
	w.Balance += amount
	if activityAt != nil && (w.LastActivityAt == nil || activityAt.After(*w.LastActivityAt)) {
		t := *activityAt
		w.LastActivityAt = &t
	}
	m.wallets[userID] = w
	return nil
}

func (m *memRepo) WalletMismatches(context.Context) ([]ledger.WalletMismatch, error) {
	return m.mismatches, m.fail("WalletMismatches")
}

func (m *memRepo) EntriesAfter(_ context.Context, after int64, limit int) ([]ledger.FeedEntry, error) {
	if m.onRead != nil {
		m.onRead()
	}
	var out []ledger.FeedEntry
	for i, e := range m.entries {
		id := int64(i + 1)
		if id <= after || len(out) == limit {
			continue
		}
		out = append(out, ledger.FeedEntry{ID: id, UserID: e.UserID, Type: e.Type, Amount: e.Amount,
			RuleKey: e.RuleKey, SourceType: e.SourceType, SourceID: e.SourceID, CreatedAt: e.CreatedAt})
	}
	return out, m.fail("EntriesAfter")
}

func (m *memRepo) UserEntries(_ context.Context, userID string, before int64, limit int) ([]ledger.FeedEntry, error) {
	var out []ledger.FeedEntry
	for i := len(m.entries) - 1; i >= 0 && len(out) < limit; i-- {
		e, id := m.entries[i], int64(i+1)
		if e.UserID != userID || (before > 0 && id >= before) {
			continue
		}
		out = append(out, ledger.FeedEntry{ID: id, UserID: e.UserID, Type: e.Type, Amount: e.Amount,
			RuleKey: e.RuleKey, SourceType: e.SourceType, SourceID: e.SourceID, CreatedAt: e.CreatedAt})
	}
	return out, m.fail("UserEntries")
}
