package ledger_test

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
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
	funders    map[string][]ledger.FunderBalance // user → accounts, in lock order
	gaps       []ledger.ShadowGap
	moves      []memMove
	shadow     bool // ledger.funder_shadow on
	writeOffs  []ledger.WriteOff
	budgets    map[string][ledger.Slices]int // budget account → slice balances
	draws      []ledger.BudgetDraw
	accounts   []ledger.AccountMismatch
	ends       map[string][ledger.Slices]int // end account → slice balances
	endGaps    []ledger.EndSliceGap
	endLocks   int // LockEndSlices calls: one per move out of an end account
	raceSlices int // DrawSlice finds this many picked slices emptied by another earn first
	camps      map[string]ledger.Campaign
	cdecisions map[string]ledger.CampaignDecision // user|activity
	gated      []string                           // GateSponsor calls, in order
	creators   ledger.CreatorEvents               // the creator port; nil when a test sends no creator event
	vs         memVouchers                        // voucher rows (memvoucher_test.go)
	reviews    map[string]ledger.Review
	media      map[string]string   // user|sha256 → first review id
	mediaIn    map[string][]string // review id → the hashes InsertReview was given
	staff      map[string]bool     // vendor|user → active vendor_staff
	streaks    []ledger.StreakDay  // streak_days rows, in insert order
	ages       map[string]ledger.UserAge
	deletions  map[string]ledger.AccountDeletion
	runs       []ledger.TestGroupRun // test_group_changes, by id
	members    map[string]ledger.TestGroupMember
	cash       ledger.CreatorCashEvents // the creator cash port; nil when a test sends no count
	bans       []banCall                // the ban hold port's calls, in order
	failOn     string
	onLock     func() // runs inside LockWallet: a writer waiting on the wallet row
	onRead     func() // runs inside EntriesAfter: a feed read that takes time
}

var errFail = errors.New("injected repo failure")

func newMemRepo() *memRepo {
	return &memRepo{
		events:     map[string]ledger.StoredEvent{},
		decisions:  map[string]ledger.PostDecision{},
		statuses:   map[string]ledger.UserStatus{},
		eligible:   map[string]ledger.EarnEligibility{},
		wallets:    map[string]ledger.Wallet{},
		funders:    map[string][]ledger.FunderBalance{},
		budgets:    map[string][ledger.Slices]int{},
		camps:      map[string]ledger.Campaign{},
		cdecisions: map[string]ledger.CampaignDecision{},
		ends:       map[string][ledger.Slices]int{},
		reviews:    map[string]ledger.Review{},
		media:      map[string]string{},
		mediaIn:    map[string][]string{},
		staff:      map[string]bool{},
		ages:       map[string]ledger.UserAge{},
		deletions:  map[string]ledger.AccountDeletion{},
		members:    map[string]ledger.TestGroupMember{},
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
		funders: map[string][]ledger.FunderBalance{}, gaps: slices.Clone(m.gaps), writeOffs: slices.Clone(m.writeOffs),
		moves: slices.Clone(m.moves), budgets: maps.Clone(m.budgets), draws: slices.Clone(m.draws),
		cdecisions: maps.Clone(m.cdecisions), ends: maps.Clone(m.ends), endGaps: slices.Clone(m.endGaps),
		reviews: maps.Clone(m.reviews), media: maps.Clone(m.media),
		streaks: slices.Clone(m.streaks), bans: slices.Clone(m.bans),
		ages: maps.Clone(m.ages), deletions: maps.Clone(m.deletions), members: maps.Clone(m.members),
	}
	for u, accts := range m.funders {
		saved.funders[u] = slices.Clone(accts)
	}
	savedVS := m.vs.clone()
	if err := fn(m); err != nil {
		m.vs = savedVS
		m.events, m.decisions, m.statuses, m.eligible, m.entries, m.wallets = saved.events, saved.decisions, saved.statuses, saved.eligible, saved.entries, saved.wallets
		m.funders, m.gaps, m.writeOffs, m.moves = saved.funders, saved.gaps, saved.writeOffs, saved.moves
		m.budgets, m.draws, m.cdecisions = saved.budgets, saved.draws, saved.cdecisions
		m.ends, m.endGaps = saved.ends, saved.endGaps
		m.reviews, m.media = saved.reviews, saved.media
		m.streaks, m.bans = saved.streaks, saved.bans
		m.ages, m.deletions, m.members = saved.ages, saved.deletions, saved.members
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

func (m *memRepo) Wallet(_ context.Context, userID string, now time.Time) (ledger.Wallet, int, bool, error) {
	if err := m.fail("Wallet"); err != nil {
		return ledger.Wallet{}, 0, false, err
	}
	w, ok := m.wallets[userID]
	locked := 0
	for i, e := range m.entries {
		if e.UserID == userID && e.SpendableAfter != nil && e.SpendableAfter.After(now) {
			locked += max(e.Amount+m.takenBack(int64(i+1))-m.writtenOff(e), 0)
		}
	}
	return w, locked, ok, nil
}

// writtenOff is the write-off of entry e's take-back (source = its take-back rule_key), as
// WalletWithLocked.
func (m *memRepo) writtenOff(e ledger.NewEntry) int {
	key := e.SourceType + ":" + e.SourceID + ":take_back:" + e.UserID + ":1"
	n := 0
	for _, w := range m.writeOffs {
		if w.UserID == e.UserID && w.Source == key {
			n += w.Amount
		}
	}
	return n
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

func (m *memRepo) LockFunderAccounts(_ context.Context, userID string) ([]ledger.FunderBalance, error) {
	return slices.Clone(m.funders[userID]), m.fail("LockFunderAccounts")
}

func (m *memRepo) CreditFunder(_ context.Context, userID string, b ledger.FunderBalance) error {
	if err := m.fail("CreditFunder"); err != nil {
		return err
	}
	for i, x := range m.funders[userID] {
		if x.Funder == b.Funder && x.LaoDay.Equal(b.LaoDay) {
			m.funders[userID][i].Balance += b.Balance
			if b.SpendableAfter != nil && (x.SpendableAfter == nil || b.SpendableAfter.After(*x.SpendableAfter)) {
				m.funders[userID][i].SpendableAfter = b.SpendableAfter
			}
			return nil
		}
	}
	m.funders[userID] = append(m.funders[userID], b)
	return nil
}

func (m *memRepo) DebitFunder(_ context.Context, userID string, d ledger.Draw) error {
	if err := m.fail("DebitFunder"); err != nil {
		return err
	}
	for i, x := range m.funders[userID] {
		if x.Funder == d.Funder && x.LaoDay.Equal(d.LaoDay) {
			m.funders[userID][i].Balance -= d.Amount
			return nil
		}
	}
	return errors.New("no such funder account")
}

func (m *memRepo) InsertShadowGap(_ context.Context, g ledger.ShadowGap) error {
	if err := m.fail("InsertShadowGap"); err != nil {
		return err
	}
	m.gaps = append(m.gaps, g)
	return nil
}

func (m *memRepo) FunderMismatches(context.Context) ([]ledger.FunderMismatch, error) {
	var out []ledger.FunderMismatch
	for user, accts := range m.funders {
		sum, neg := 0, 0
		for _, b := range accts {
			sum += b.Balance
			if b.Balance < 0 {
				neg++
			}
		}
		if w := m.wallets[user]; w.Balance != sum || neg > 0 {
			out = append(out, ledger.FunderMismatch{UserID: user, WalletBalance: w.Balance, FunderBalance: sum, NegativeAccounts: neg})
		}
	}
	slices.SortFunc(out, func(a, b ledger.FunderMismatch) int { return strings.Compare(a.UserID, b.UserID) })
	return out, m.fail("FunderMismatches")
}

func (m *memRepo) ShadowGaps(context.Context, time.Time) ([]ledger.ShadowGap, error) {
	return m.gaps, m.fail("ShadowGaps")
}

func (m *memRepo) ShadowOn(context.Context) (bool, error) { return m.shadow, m.fail("ShadowOn") }

func (m *memRepo) PriorPosting(_ context.Context, userID, ruleKey string) (ledger.Posted, bool, error) {
	if err := m.fail("PriorPosting"); err != nil {
		return ledger.Posted{}, false, err
	}
	var p ledger.Posted
	found := false
	for i, e := range m.entries {
		if e.RuleKey == ruleKey {
			p.Entry, p.Amount, found = ledger.Entry{ID: int64(i + 1)}, e.Amount, true
		}
	}
	for _, w := range m.writeOffs {
		if w.UserID == userID && w.Source == ruleKey {
			p.WrittenOff += w.Amount
			found = true
		}
	}
	return p, found, nil
}

func (m *memRepo) InsertWriteOff(_ context.Context, w ledger.WriteOff) error {
	if err := m.fail("InsertWriteOff"); err != nil {
		return err
	}
	m.writeOffs = append(m.writeOffs, w)
	return nil
}

// takenBack is the (negative) sum of the take_back entries reversing entry id, as WalletWithLocked.
func (m *memRepo) takenBack(id int64) int {
	n := 0
	for _, t := range m.entries {
		if t.Type == ledger.TypeTakeBack && t.ReversesEntryID == id {
			n += t.Amount
		}
	}
	return n
}

func (m *memRepo) EarnToTakeBack(_ context.Context, earnKey, takeBackKey string) (ledger.Earned, bool, error) {
	if err := m.fail("EarnToTakeBack"); err != nil {
		return ledger.Earned{}, false, err
	}
	for i, e := range m.entries {
		if e.RuleKey != earnKey {
			continue
		}
		id := int64(i + 1)
		taken := m.takenBack(id) != 0 || slices.ContainsFunc(m.writeOffs, func(w ledger.WriteOff) bool {
			return w.UserID == e.UserID && w.Source == takeBackKey
		})
		return ledger.Earned{ID: id, Amount: e.Amount, ActionDay: e.ActionDay, FundedBy: e.FundedBy, SpendableAfter: e.SpendableAfter, TakenBack: taken}, true, nil
	}
	return ledger.Earned{}, false, nil
}

// memMove is a stored entry_moves row.
type memMove struct {
	ledger.EntryMove
	EntryID int64
	Seq     int
	At      time.Time
}

func (m *memRepo) InsertEntryMoves(_ context.Context, entryID int64, at time.Time, moves []ledger.EntryMove) error {
	if err := m.fail("InsertEntryMoves"); err != nil {
		return err
	}
	for i, mv := range moves {
		m.moves = append(m.moves, memMove{EntryMove: mv, EntryID: entryID, Seq: i + 1, At: at})
	}
	return nil
}

// MoveMismatches is the SQL query's rule: per (user of the entry, funder), moves into the user
// account minus moves out equal the funder accounts' balance.
func (m *memRepo) MoveMismatches(context.Context) ([]ledger.MoveMismatch, error) {
	type key struct{ user, funder string }
	net, held := map[key]int{}, map[key]int{}
	for _, mv := range m.moves {
		k := key{m.entries[mv.EntryID-1].UserID, mv.Funder}
		if mv.To.Kind == ledger.KindUser {
			net[k] += mv.Amount
		} else {
			net[k] -= mv.Amount
		}
	}
	for u, accts := range m.funders {
		for _, b := range accts {
			held[key{u, b.Funder}] += b.Balance
		}
	}
	var out []ledger.MoveMismatch
	for _, src := range []map[key]int{held, net} {
		for k := range src {
			if held[k] != net[k] && !slices.ContainsFunc(out, func(x ledger.MoveMismatch) bool { return x.UserID == k.user && x.Funder == k.funder }) {
				out = append(out, ledger.MoveMismatch{UserID: k.user, Funder: k.funder, AccountBalance: held[k], MovesNet: net[k]})
			}
		}
	}
	return out, m.fail("MoveMismatches")
}

func (m *memRepo) BudgetSlices(_ context.Context, account string) ([ledger.Slices]int, error) {
	return m.budgets[account], m.fail("BudgetSlices")
}

func (m *memRepo) DrawSlice(_ context.Context, account string, slice, amount int) (bool, error) {
	if err := m.fail("DrawSlice"); err != nil {
		return false, err
	}
	b := m.budgets[account]
	if m.raceSlices > 0 { // another earn took this slice between the read and the update
		m.raceSlices--
		b[slice] = 0
	}
	if b[slice] < amount {
		m.budgets[account] = b
		return false, nil
	}
	b[slice] -= amount
	m.budgets[account] = b
	return true, nil
}

func (m *memRepo) InsertBudgetDraw(_ context.Context, d ledger.BudgetDraw) error {
	if err := m.fail("InsertBudgetDraw"); err != nil {
		return err
	}
	m.draws = append(m.draws, d)
	return nil
}

func (m *memRepo) AccountMismatches(context.Context) ([]ledger.AccountMismatch, error) {
	return m.accounts, m.fail("AccountMismatches")
}

func (m *memRepo) BudgetGaps(context.Context, time.Time) ([]ledger.BudgetDraw, error) {
	var out []ledger.BudgetDraw
	for _, d := range m.draws {
		if d.Slice == nil {
			out = append(out, d)
		}
	}
	return out, m.fail("BudgetGaps")
}

func (m *memRepo) CreditEndSlice(_ context.Context, account string, slice, amount int) error {
	if err := m.fail("CreditEndSlice"); err != nil {
		return err
	}
	b := m.ends[account]
	b[slice] += amount
	m.ends[account] = b
	return nil
}

func (m *memRepo) LockEndSlices(_ context.Context, account string) ([ledger.Slices]int, error) {
	m.endLocks++
	return m.ends[account], m.fail("LockEndSlices")
}

// errSliceBelowZero is the CHECK (balance >= 0) of account_slices.
var errSliceBelowZero = errors.New("account_slices_balance_check")

func (m *memRepo) DebitEndSlice(_ context.Context, account string, slice, amount int) error {
	if err := m.fail("DebitEndSlice"); err != nil {
		return err
	}
	b := m.ends[account]
	if b[slice] < amount {
		return errSliceBelowZero
	}
	b[slice] -= amount
	m.ends[account] = b
	return nil
}

func (m *memRepo) InsertEndSliceGap(_ context.Context, g ledger.EndSliceGap) error {
	if err := m.fail("InsertEndSliceGap"); err != nil {
		return err
	}
	if slices.ContainsFunc(m.endGaps, func(x ledger.EndSliceGap) bool { return x.EntryID == g.EntryID }) {
		return errors.New("end_slice_gaps_pkey") // one gap per entry
	}
	m.endGaps = append(m.endGaps, g)
	return nil
}

// EndAccountMismatches is the view's rule: per end account, slices = moves in − moves out + gaps.
func (m *memRepo) EndAccountMismatches(context.Context) ([]ledger.EndMismatch, error) {
	var out []ledger.EndMismatch
	for _, name := range ledger.EndAccounts {
		account := "end:" + name
		var mm ledger.EndMismatch
		mm.Account = account
		for _, b := range m.ends[account] {
			mm.Slices += int64(b)
		}
		for _, mv := range m.moves {
			if mv.To.String() == account {
				mm.MovesNet += int64(mv.Amount)
			}
			if mv.From.String() == account {
				mm.MovesNet -= int64(mv.Amount)
			}
		}
		for _, g := range m.endGaps {
			if g.Account == account {
				mm.Gaps += int64(g.Missing)
			}
		}
		if mm.Slices != mm.MovesNet+mm.Gaps {
			out = append(out, mm)
		}
	}
	return out, m.fail("EndAccountMismatches")
}

func (m *memRepo) EndSliceGaps(context.Context, time.Time) ([]ledger.EndSliceGap, error) {
	return slices.Clone(m.endGaps), m.fail("EndSliceGaps")
}

func (m *memRepo) Campaign(_ context.Context, id string) (ledger.Campaign, bool, error) {
	c, ok := m.camps[id]
	return c, ok, m.fail("Campaign")
}

func (m *memRepo) GateSponsor(_ context.Context, account string) error {
	m.gated = append(m.gated, account)
	return m.fail("GateSponsor")
}

func (m *memRepo) CampaignDecided(_ context.Context, userID, activityID string) (bool, error) {
	_, ok := m.cdecisions[userID+"|"+activityID]
	return ok, m.fail("CampaignDecided")
}

func (m *memRepo) CampaignPaidOnDay(_ context.Context, campaignID, userID string, day time.Time) (int, error) {
	n := 0
	for _, d := range m.cdecisions {
		if d.CampaignID == campaignID && d.UserID == userID && d.LaoDay.Equal(day) {
			n += d.Amount
		}
	}
	return n, m.fail("CampaignPaidOnDay")
}

func (m *memRepo) InsertCampaignDecision(_ context.Context, d ledger.CampaignDecision) error {
	if err := m.fail("InsertCampaignDecision"); err != nil {
		return err
	}
	key := d.UserID + "|" + d.ActivityID
	if _, ok := m.cdecisions[key]; ok {
		return errors.New("campaign_decisions primary key")
	}
	if (d.Outcome == "awarded") != (d.EntryID != nil && d.Amount > 0) {
		return errors.New("campaign_decisions_awarded CHECK")
	}
	m.cdecisions[key] = d
	return nil
}

func (m *memRepo) LockSponsorSlices(_ context.Context, account string) ([ledger.Slices]int, error) {
	return m.budgets[account], m.fail("LockSponsorSlices")
}

func (m *memRepo) TakeSponsorSlices(_ context.Context, account string, take [ledger.Slices]int) error {
	b := m.budgets[account]
	for i, v := range take {
		if b[i] < v {
			return errors.New("account_slices balance CHECK")
		}
		b[i] -= v
	}
	m.budgets[account] = b
	return m.fail("TakeSponsorSlices")
}

func (m *memRepo) Creators() ledger.CreatorEvents { return m.creators }

func (m *memRepo) CreatorCash() ledger.CreatorCashEvents { return m.cash }

// banCall is one call of the ban hold port: banned (with kind, until and the ban time) or unbanned.
type banCall struct {
	op, user, event, kind string
	until                 *time.Time
	at                    time.Time
}

func (m *memRepo) BanHolds() ledger.BanHolds { return m }

func (m *memRepo) Banned(_ context.Context, userID, eventID, kind string, until *time.Time, bannedAt, _ time.Time) error {
	if err := m.fail("Banned"); err != nil {
		return err
	}
	m.bans = append(m.bans, banCall{op: "banned", user: userID, event: eventID, kind: kind, until: until, at: bannedAt})
	return nil
}

func (m *memRepo) Unbanned(_ context.Context, userID, eventID string, at time.Time) error {
	m.bans = append(m.bans, banCall{op: "unbanned", user: userID, event: eventID, at: at})
	return nil
}
