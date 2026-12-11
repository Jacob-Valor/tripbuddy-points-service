package payout

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/audit"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// Tx is one database transaction; every write of a call and its audit rows commit together. Lock
// order: creators rows (user_id order), then batch rows (id order), then lines.
type Tx interface {
	// LockCreators locks the creators rows of ids, in the order given; ids with no row are skipped.
	LockCreators(ctx context.Context, ids []string) error
	// Candidates are the creators a batch of kind for month considers, in user_id byte order (the
	// month close's lock order).
	Candidates(ctx context.Context, kind string, month time.Time) ([]string, error)
	// Facts reads the creators of ids for month M (one per id, same order).
	Facts(ctx context.Context, ids []string, month, now time.Time, grace time.Duration) ([]Facts, error)
	MonthClosed(ctx context.Context, month time.Time) (bool, error)
	LiveMonthly(ctx context.Context, month time.Time) (bool, error)
	OpenDisputes(ctx context.Context, month time.Time) (int, error)
	InsertBatch(ctx context.Context, b Batch) (Batch, error)
	LockBatch(ctx context.Context, id string) (Batch, bool, error)
	// LockBatches locks the batch rows of ids in id order.
	LockBatches(ctx context.Context, ids []string) error
	// Decide stores b's status and decision columns.
	Decide(ctx context.Context, b Batch) (Batch, error)
	Lines(ctx context.Context, batchID string) ([]Line, error)
	// Held is the subset of users with an open hold or a ban.
	Held(ctx context.Context, users []string) ([]string, error)
	// CancelLines cancels the open lines of users in batch (every open line when users is nil).
	CancelLines(ctx context.Context, batchID string, users []string, cause string) ([]Line, error)
	// CloseDone closes each approved batch of ids that has no open line left.
	CloseDone(ctx context.Context, ids []string, now time.Time) error
	// ExpireStale stores every batch pending since before cutoff as expired, in id order.
	ExpireStale(ctx context.Context, cutoff time.Time, reason string) ([]Batch, error)
	// Line is the creator's line in batch; OpenLine the creator's open line in any batch.
	Line(ctx context.Context, batchID, userID string) (Line, bool, error)
	OpenLine(ctx context.Context, userID string) (Line, bool, error)
	InsertExport(ctx context.Context, e Export) (Export, error)
	// SetExportID ties the open lines of users in batch to the first matched export.
	SetExportID(ctx context.Context, batchID string, users []string, exportID string) error
	// InsertPayout appends the line's payout row to creator_earnings and returns its id.
	InsertPayout(ctx context.Context, l Line, bankReference, actor string, at time.Time) (int64, error)
	// RecordLine stores l's status and record columns.
	RecordLine(ctx context.Context, l Line) (Line, error)
	// OpenHolds are the holds with no outcome, oldest first.
	OpenHolds(ctx context.Context) ([]Hold, error)
	// Hold reads one hold; LockHold reads it FOR UPDATE.
	Hold(ctx context.Context, id string) (Hold, bool, error)
	LockHold(ctx context.Context, id string) (Hold, bool, error)
	// KnownCreator: the user has a creators row or creator_earnings rows.
	KnownCreator(ctx context.Context, userID string) (bool, error)
	InsertHold(ctx context.Context, h Hold) (Hold, error)
	// ReleaseHold stores h's outcome and release columns.
	ReleaseHold(ctx context.Context, h Hold) (Hold, error)
	// ApprovedFraudDeduction: requestID is an approved creator cash fraud_deduction of userID (0045).
	ApprovedFraudDeduction(ctx context.Context, requestID, userID string) (bool, error)
	// LatestClosedMonth is the newest month in creator_month_closes; ok is false when none is.
	LatestClosedMonth(ctx context.Context) (time.Time, bool, error)
	Audit(ctx context.Context, e audit.Entry) error
}

type Filter struct {
	Status string
	Month  string
	Limit  int
}

// Repo is the storage port; internal/payout/pgrepo implements it.
type Repo interface {
	InTx(ctx context.Context, fn func(Tx) error) error
	Get(ctx context.Context, id string) (Batch, bool, error)
	List(ctx context.Context, f Filter) ([]Batch, error)
}

// Accounts is identity's payout-account lookup (internal/clients/identity); ok is false when the
// creator has no verified payout account. Any other failure is an error, never "no account".
type Accounts interface {
	PayoutAccount(ctx context.Context, userID string) (Account, bool, error)
}

// PayoutSwitch is the kill switch that stops creator payout batches: build, approve and export
// (spec req. 17). It also stops vendor payments (internal/payable).
const PayoutSwitch = "payout.all"

// Switches is the kill switch port (internal/killswitch/pgrepo implements it).
type Switches interface {
	Off(ctx context.Context, keys ...string) ([]string, error)
}

type Service struct {
	repo     Repo
	accounts Accounts
	switches Switches
	settings Settings
	now      func() time.Time
}

func NewService(repo Repo, accounts Accounts, switches Switches, s Settings, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{repo: repo, accounts: accounts, switches: switches, settings: s, now: now}
}

var (
	errNotFound        = apperr.New(apperr.NotFound, "NOT_FOUND", "payout batch not found")
	errPaused          = apperr.New(apperr.Conflict, "PAYOUTS_PAUSED", "creator payouts are switched off (kill switch payout.all)")
	errMonthNotClosed  = apperr.New(apperr.Conflict, "MONTH_NOT_CLOSED", "the creator cash month is not closed yet")
	errTooEarly        = apperr.New(apperr.Conflict, "PAYOUT_TOO_EARLY", "a monthly payout batch waits until disputes close")
	errMonthlyExists   = apperr.New(apperr.Conflict, "MONTHLY_BATCH_EXISTS", "this month already has a monthly payout batch that is pending, approved or closed")
	errNothingToPay    = apperr.New(apperr.Conflict, "NOTHING_TO_PAY", "no creator can be paid in this batch")
	errSameApprover    = apperr.New(apperr.Forbidden, "SAME_APPROVER", "payout batches need a second person: the requester cannot approve")
	errExpired         = apperr.New(apperr.Conflict, "PAYOUT_BATCH_EXPIRED", "this payout batch expired: nobody decided it within 72 h")
	errDecided         = apperr.New(apperr.Conflict, "ALREADY_DECIDED", "this payout batch was already decided")
	errTotalChanged    = apperr.New(apperr.Conflict, "BATCH_TOTAL_CHANGED", "expected_total_lak is not the batch total: reload the batch")
	errIdentity        = apperr.New(apperr.Busy, "IDENTITY_UNAVAILABLE", "identity did not answer the payout account lookup; retry")
	errActorRequired   = apperr.Validation("actor is required")
	errKind            = apperr.Validation("kind must be monthly or extra")
	errExpectedMissing = apperr.Validation("expected_total_lak must be a positive whole number")
)

// ParseMonth reads YYYY-MM as the first day of that month (UTC date).
func ParseMonth(v string) (time.Time, error) {
	m, err := time.Parse("2006-01", v)
	if err != nil {
		return time.Time{}, apperr.Validation("month must be YYYY-MM")
	}
	return m, nil
}

func FormatMonth(m time.Time) string { return m.Format("2006-01") }

func (s *Service) paused(ctx context.Context) error {
	off, err := s.switches.Off(ctx, PayoutSwitch)
	if err != nil {
		return err
	}
	if len(off) > 0 {
		return errPaused
	}
	return nil
}

// buildOpens is the first instant a monthly batch for month may be built: the BuildDay of M+1,
// 00:00 Lao time.
func (s Settings) buildOpens(month time.Time) time.Time {
	return time.Date(month.Year(), month.Month()+1, s.BuildDay, 0, 0, 0, 0, s.Loc)
}

// refuse is the build's checks after the switch (spec req. 4.2-4.3); each writes nothing.
func (s *Service) refuse(ctx context.Context, tx Tx, kind string, month, now time.Time) error {
	closed, err := tx.MonthClosed(ctx, month)
	if err != nil {
		return err
	}
	if !closed {
		return errMonthNotClosed
	}
	if kind != KindMonthly {
		return nil
	}
	if now.Before(s.settings.buildOpens(month)) {
		return errTooEarly
	}
	live, err := tx.LiveMonthly(ctx, month)
	if err != nil {
		return err
	}
	if live {
		return errMonthlyExists
	}
	return nil
}

func parseBuild(kind, month string) (time.Time, error) {
	if !slices.Contains(Kinds, kind) {
		return time.Time{}, errKind
	}
	return ParseMonth(month)
}

// preview reads the candidates and their facts without locks, and identity's account for each
// creator the rules would pay. The build reads the accounts here so no network call runs while
// it holds creators locks.
func (s *Service) preview(ctx context.Context, kind string, month, now time.Time) (int, []Facts, map[string]Account, error) {
	var facts []Facts
	var disputes int
	err := s.repo.InTx(ctx, func(tx Tx) error {
		if err := s.refuse(ctx, tx, kind, month, now); err != nil {
			return err
		}
		ids, err := tx.Candidates(ctx, kind, month)
		if err != nil {
			return err
		}
		if facts, err = tx.Facts(ctx, ids, month, now, s.settings.DeletionGrace); err != nil {
			return err
		}
		disputes, err = tx.OpenDisputes(ctx, month)
		return err
	})
	if err != nil {
		return 0, nil, nil, err
	}
	var need []string
	for _, f := range facts {
		if reason, _ := s.settings.gate(kind, month, f, now); reason == "" {
			need = append(need, f.UserID)
		}
	}
	accounts, err := s.lookup(ctx, need)
	return disputes, facts, accounts, err
}

// lookupWorkers bounds the concurrent calls to identity.
const lookupWorkers = 8

func (s *Service) lookup(ctx context.Context, users []string) (map[string]Account, error) {
	out := make(map[string]Account, len(users))
	var mu sync.Mutex
	var first error
	sem := make(chan struct{}, lookupWorkers)
	var wg sync.WaitGroup
	for _, u := range users {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			a, ok, err := s.accounts.PayoutAccount(ctx, u)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err != nil && first == nil:
				first = fmt.Errorf("%w: %w", errIdentity, err)
			case ok:
				out[u] = a
			}
		}()
	}
	wg.Wait()
	return out, first
}

func acct(accounts map[string]Account, user string) *Account {
	if a, ok := accounts[user]; ok {
		return &a
	}
	return nil
}

// Candidates is what Build would write now, and why each other creator is left out. Read-only
// apart from expiring stale batches first.
func (s *Service) Candidates(ctx context.Context, kind, month string) (Candidates, error) {
	m, err := parseBuild(kind, month)
	if err != nil {
		return Candidates{}, err
	}
	if err := s.expireStale(ctx); err != nil {
		return Candidates{}, err
	}
	now := s.now().UTC()
	disputes, facts, accounts, err := s.preview(ctx, kind, m, now)
	if err != nil {
		return Candidates{}, err
	}
	out := Candidates{Month: month, Kind: kind, Lines: []Line{}, LeftOut: []LeftOut{}, OpenDisputes: disputes}
	for _, f := range facts {
		d := s.settings.decide(kind, m, f, acct(accounts, f.UserID), now)
		if d.Line == nil {
			out.LeftOut = append(out.LeftOut, LeftOut{UserID: f.UserID, Reason: d.Reason, OwedLAK: d.OwedLAK})
			continue
		}
		out.Lines = append(out.Lines, *d.Line)
		out.TotalLAK += d.Line.GrossLAK
	}
	out.LineCount = len(out.Lines)
	return out, nil
}

// Build stores a pending batch of kind for month (spec req. 4): one line per creator the rules
// pay, under each creator's lock. A held creator's open line in another batch is cancelled.
func (s *Service) Build(ctx context.Context, kind, month, actor string) (Batch, error) {
	m, err := parseBuild(kind, month)
	if err != nil {
		return Batch{}, err
	}
	if strings.TrimSpace(actor) == "" {
		return Batch{}, errActorRequired
	}
	if err := s.expireStale(ctx); err != nil {
		return Batch{}, err
	}
	if err := s.paused(ctx); err != nil {
		return Batch{}, err
	}
	now := s.now().UTC()
	_, _, accounts, err := s.preview(ctx, kind, m, now)
	if err != nil {
		return Batch{}, err
	}
	var out Batch
	err = s.repo.InTx(ctx, func(tx Tx) error {
		if err := s.refuse(ctx, tx, kind, m, now); err != nil {
			return err
		}
		ids, err := tx.Candidates(ctx, kind, m)
		if err != nil {
			return err
		}
		if err := tx.LockCreators(ctx, ids); err != nil {
			return err
		}
		facts, err := tx.Facts(ctx, ids, m, now, s.settings.DeletionGrace)
		if err != nil {
			return err
		}
		b := Batch{Kind: kind, Month: month, Status: StatusPending, RequestedBy: actor, RequestedAt: now}
		heldOpen := map[string][]string{} // batch → held creators with an open line there
		for _, f := range facts {
			d := s.settings.decide(kind, m, f, acct(accounts, f.UserID), now)
			if d.Reason == ReasonHeld && f.OpenLineBatch != "" {
				heldOpen[f.OpenLineBatch] = append(heldOpen[f.OpenLineBatch], f.UserID)
			}
			if d.Line != nil {
				b.Lines = append(b.Lines, *d.Line)
				b.TotalLAK += d.Line.GrossLAK
			}
		}
		if len(b.Lines) == 0 {
			return errNothingToPay
		}
		if err := s.cancelHeld(ctx, tx, heldOpen, actor, now); err != nil {
			return err
		}
		b.LineCount = len(b.Lines)
		if out, err = tx.InsertBatch(ctx, b); err != nil {
			return err
		}
		return tx.Audit(ctx, batchEntry(out, actor, "payout_batch.requested", kind+" payout batch "+month, nil, now))
	})
	return out, err
}

// cancelHeld cancels the open lines of held creators in other batches (cause hold), locking those
// batch rows in id order first, and closes each approved batch left with no open line.
func (s *Service) cancelHeld(ctx context.Context, tx Tx, byBatch map[string][]string, actor string, now time.Time) error {
	if len(byBatch) == 0 {
		return nil
	}
	ids := make([]string, 0, len(byBatch))
	for id := range byBatch {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	if err := tx.LockBatches(ctx, ids); err != nil {
		return err
	}
	for _, id := range ids {
		if err := s.cancel(ctx, tx, id, byBatch[id], CauseHold, actor, now); err != nil {
			return err
		}
	}
	return tx.CloseDone(ctx, ids, now)
}

// cancel cancels lines and audits each with payout_line.cancelled.
func (s *Service) cancel(ctx context.Context, tx Tx, batchID string, users []string, cause, actor string, now time.Time) error {
	lines, err := tx.CancelLines(ctx, batchID, users, cause)
	if err != nil {
		return err
	}
	for _, l := range lines {
		before := l
		before.Status, before.CancelCause = LineOpen, nil
		if err := tx.Audit(ctx, lineEntry(l, actor, "payout_line.cancelled", "line cancelled: "+cause, before, now)); err != nil {
			return err
		}
	}
	return nil
}

// Approve is the second person's decision (spec req. 6). Refusal order: switch, requester, expiry,
// status, nothing payable, total. The lines of creators held since the build are cancelled.
func (s *Service) Approve(ctx context.Context, id, approver string, expectedTotal int64) (Batch, error) {
	if strings.TrimSpace(approver) == "" {
		return Batch{}, errActorRequired
	}
	if expectedTotal <= 0 {
		return Batch{}, errExpectedMissing
	}
	if err := s.paused(ctx); err != nil {
		return Batch{}, err
	}
	now := s.now().UTC()
	sameApprover := func(b Batch) error {
		if b.RequestedBy == approver {
			return errSameApprover
		}
		return nil
	}
	return s.decide(ctx, id, StatusApproved, now, sameApprover, func(tx Tx, b Batch) (Batch, error) {
		lines, err := tx.Lines(ctx, b.ID)
		if err != nil {
			return Batch{}, err
		}
		var open []string
		for _, l := range lines {
			if l.Status == LineOpen {
				open = append(open, l.UserID)
			}
		}
		held, err := tx.Held(ctx, open)
		if err != nil {
			return Batch{}, err
		}
		if len(open) == len(held) {
			return Batch{}, errNothingToPay
		}
		if expectedTotal != b.TotalLAK {
			return Batch{}, errTotalChanged
		}
		before := b
		b.Status, b.DecidedBy, b.DecidedAt, b.ApprovedTotalLAK = StatusApproved, new(approver), new(now), new(expectedTotal)
		if b, err = tx.Decide(ctx, b); err != nil {
			return Batch{}, err
		}
		if err := tx.Audit(ctx, batchEntry(b, approver, "payout_batch.approved", fmt.Sprintf("approved total %d LAK", expectedTotal), &before, now)); err != nil {
			return Batch{}, err
		}
		if len(held) > 0 {
			if err := s.cancel(ctx, tx, b.ID, held, CauseHold, approver, now); err != nil {
				return Batch{}, err
			}
		}
		return b, nil
	})
}

// Reject closes a pending batch without paying (spec req. 8): by its requester it is withdrawn,
// by anyone else rejected. Its open lines are cancelled.
func (s *Service) Reject(ctx context.Context, id, actor, reason string) (Batch, error) {
	if err := audit.ValidReason(reason); err != nil {
		return Batch{}, err
	}
	if strings.TrimSpace(actor) == "" {
		return Batch{}, errActorRequired
	}
	now := s.now().UTC()
	reason = strings.TrimSpace(reason)
	return s.decide(ctx, id, StatusRejected, now, nil, func(tx Tx, b Batch) (Batch, error) {
		status, action := StatusRejected, "payout_batch.rejected"
		if actor == b.RequestedBy {
			status, action = StatusWithdrawn, "payout_batch.withdrawn"
		}
		before := b
		b.Status, b.DecidedBy, b.DecidedAt, b.DecisionReason = status, new(actor), new(now), new(reason)
		b, err := tx.Decide(ctx, b)
		if err != nil {
			return Batch{}, err
		}
		if _, err := tx.CancelLines(ctx, b.ID, nil, CauseBatchNotApproved); err != nil {
			return Batch{}, err
		}
		return b, tx.Audit(ctx, batchEntry(b, actor, action, reason, &before, now))
	})
}

// decide locks batch id and runs fn on it while it may move to to. check runs first (approve's
// requester check). A pending batch past BatchTTL is stored as expired and refused.
func (s *Service) decide(ctx context.Context, id, to string, now time.Time, check func(Batch) error, fn func(Tx, Batch) (Batch, error)) (Batch, error) {
	var out Batch
	var expired bool
	err := s.repo.InTx(ctx, func(tx Tx) error {
		b, ok, err := tx.LockBatch(ctx, id)
		if err != nil {
			return err
		}
		if !ok {
			return errNotFound
		}
		if check != nil {
			if err := check(b); err != nil {
				return err
			}
		}
		switch {
		case b.Status == StatusExpired:
			return errExpired
		case !batchCan(b.Status, to):
			return errDecided
		case !now.Before(b.expiresAt()):
			expired = true
			return expire(ctx, tx, b, now)
		}
		out, err = fn(tx, b)
		return err
	})
	if err == nil && expired {
		return Batch{}, errExpired
	}
	return out, err
}

func expire(ctx context.Context, tx Tx, b Batch, now time.Time) error {
	b.Status, b.DecidedBy, b.DecidedAt, b.DecisionReason = StatusExpired, new(SystemActor), new(b.expiresAt()), new(ExpiredReason)
	b, err := tx.Decide(ctx, b)
	if err != nil {
		return err
	}
	return expired(ctx, tx, b, now)
}

// expired cancels the lines of a batch just stored as expired and audits it.
func expired(ctx context.Context, tx Tx, b Batch, now time.Time) error {
	if _, err := tx.CancelLines(ctx, b.ID, nil, CauseBatchNotApproved); err != nil {
		return err
	}
	before := b
	before.Status, before.DecidedBy, before.DecidedAt, before.DecisionReason = StatusPending, nil, nil, nil
	return tx.Audit(ctx, batchEntry(b, SystemActor, "payout_batch.expired", ExpiredReason, &before, now))
}

// expireStale stores every batch pending for BatchTTL or longer as expired (lazy, as intent 0022).
func (s *Service) expireStale(ctx context.Context) error {
	now := s.now().UTC()
	return s.repo.InTx(ctx, func(tx Tx) error {
		list, err := tx.ExpireStale(ctx, now.Add(-BatchTTL), ExpiredReason)
		if err != nil {
			return err
		}
		for _, b := range list {
			if err := expired(ctx, tx, b, now); err != nil {
				return err
			}
		}
		return nil
	})
}

// Get is one batch with its lines; stale batches are expired first.
func (s *Service) Get(ctx context.Context, id string) (Batch, error) {
	if err := s.expireStale(ctx); err != nil {
		return Batch{}, err
	}
	b, ok, err := s.repo.Get(ctx, id)
	if err == nil && !ok {
		err = errNotFound
	}
	return b, err
}

// List is the newest batches first, without lines; stale batches are expired first.
func (s *Service) List(ctx context.Context, f Filter) ([]Batch, error) {
	if f.Status != "" && !slices.Contains(Statuses, f.Status) {
		return nil, apperr.Validation("status must be one of " + strings.Join(Statuses, ", "))
	}
	if f.Month != "" {
		if _, err := ParseMonth(f.Month); err != nil {
			return nil, err
		}
	}
	f.Limit = min(f.Limit, MaxListLimit)
	if f.Limit < 1 {
		f.Limit = DefaultListLimit
	}
	if err := s.expireStale(ctx); err != nil {
		return nil, err
	}
	return s.repo.List(ctx, f)
}
