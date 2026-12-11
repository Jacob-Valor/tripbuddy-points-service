// Package pgrepo implements monitor.Store, monitor.ReportStore and notify.Store with pgx and sqlc
// (monitordb, from db/queries/monitor.sql), plus the single-instance advisory lock. It reads the
// ledger only through the v_* views.
package pgrepo

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/monitor"
	"github.com/paperplanehq/tripbuddy-points-service/internal/monitor/notify"
	"github.com/paperplanehq/tripbuddy-points-service/internal/monitor/pgrepo/monitordb"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
)

type Store struct{ q *monitordb.Queries }

var (
	_ monitor.Store       = (*Store)(nil)
	_ monitor.ReportStore = (*Store)(nil)
	_ notify.Store        = (*Store)(nil)
)

func New(pool *pgxpool.Pool) *Store { return &Store{q: monitordb.New(pool)} }

func ts(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

func (s *Store) earnBetween(ctx context.Context, w monitor.Window) (int64, error) {
	return s.q.MonitorEarnBetween(ctx, monitordb.MonitorEarnBetweenParams{FromAt: ts(w.From), ToAt: ts(w.To)})
}

// Every method wraps its errors through pgutil.Busy, so a lock or statement timeout is a 503 at the
// edge (the staff alerts list) and never a 500.
func (s *Store) Metrics(ctx context.Context, set monitor.Settings, now time.Time) (monitor.Metrics, error) {
	m, err := s.metrics(ctx, set, now)
	return m, pgutil.Busy(ctx, err)
}

func (s *Store) metrics(ctx context.Context, set monitor.Settings, now time.Time) (monitor.Metrics, error) {
	var m monitor.Metrics
	var err error
	spike, history := set.SpikeWindows(now)
	if m.EarnSpikeWindow, err = s.earnBetween(ctx, spike); err != nil {
		return m, fmt.Errorf("spike window: %w", err)
	}
	for _, w := range history {
		n, err := s.earnBetween(ctx, w)
		if err != nil {
			return m, fmt.Errorf("spike history: %w", err)
		}
		m.EarnSpikeHistory += n
	}
	today, days := set.DayWindows(now)
	if m.EarnToday, err = s.earnBetween(ctx, today); err != nil {
		return m, fmt.Errorf("today: %w", err)
	}
	if m.EarnDayHistory, err = s.earnBetween(ctx, days); err != nil {
		return m, fmt.Errorf("day history: %w", err)
	}

	mismatched, err := s.q.MonitorMismatchedWallets(ctx)
	if err != nil {
		return m, fmt.Errorf("reconcile: %w", err)
	}
	m.MismatchedWallets = int(mismatched)

	since := set.CapStreakSince(now)
	rows, err := s.q.MonitorCappedUserDays(ctx, monitordb.MonitorCappedUserDaysParams{
		Categories: set.CountingCategories,
		SinceDay:   pgtype.Date{Time: since, Valid: true},
		// since is a Lao date; an hour before its first instant covers clock skew.
		CreatedSince: ts(earn.LaoMidnight(since).Add(-time.Hour)),
		DailyCap:     int32(set.DailyCap), //nolint:gosec // a small configured constant
	})
	if err != nil {
		return m, fmt.Errorf("capped days: %w", err)
	}
	m.CappedDays = map[string][]time.Time{}
	for _, r := range rows {
		m.CappedDays[r.UserID] = append(m.CappedDays[r.UserID], r.ActionDay.Time)
	}

	last, err := s.q.MonitorLastEventSince(ctx, ts(set.StallSince(now)))
	if err != nil {
		return m, fmt.Errorf("last event: %w", err)
	}
	if last.Valid {
		m.LastEventAt = last.Time
	}

	admin, err := s.q.MonitorAdminEntriesSince(ctx, ts(set.AdminSince(now)))
	if err != nil {
		return m, fmt.Errorf("admin entries: %w", err)
	}
	m.AdminEntries = make([]monitor.AdminEntry, len(admin))
	for i, r := range admin {
		m.AdminEntries[i] = monitor.AdminEntry{EntryID: r.EntryID, Amount: int64(r.Amount), CreatedAt: r.CreatedAt.Time,
			RequestedBy: r.RequestedBy, Problem: r.ApprovalProblem}
	}

	queue, err := s.q.MonitorReviewQueue(ctx, monitordb.MonitorReviewQueueParams{
		EscalateBefore: ts(set.ReviewEscalatedBefore(now)), SpotCheckLateBefore: ts(set.ReviewSpotCheckLateBefore(now)),
	})
	if err != nil {
		return m, fmt.Errorf("review queue: %w", err)
	}
	if queue.OldestQueuedAt.Valid {
		m.ReviewQueueOldest = queue.OldestQueuedAt.Time
	}
	if queue.OldestFlaggedAt.Valid {
		m.ReviewFlaggedOldest = queue.OldestFlaggedAt.Time
	}
	if queue.OldestSpotCheckWrittenAt.Valid {
		m.ReviewSpotCheckOldest = queue.OldestSpotCheckWrittenAt.Time
	}
	m.ReviewQueuePending, m.ReviewEscalated, m.ReviewSpotCheckLate = int(queue.Pending), int(queue.Escalated), int(queue.SpotCheckLate)
	if m.VoucherMetrics, err = s.voucherMetrics(ctx, set.VoucherSettings, now); err != nil {
		return m, err
	}
	payouts, err := s.q.MonitorPayoutMismatches(ctx)
	if err != nil {
		return m, fmt.Errorf("payout mismatches: %w", err)
	}
	for _, p := range payouts {
		m.PayoutMismatches = append(m.PayoutMismatches, monitor.PayoutMismatch{BatchID: p.BatchID, Problem: p.Problem,
			Approved: p.ApprovedTotalLak, Lines: p.LinesTotalLak, Recorded: p.RecordedTotalLak})
	}
	return m, nil
}

// vendorCounts is redemptions per vendor in w: for every vendor, or only for vendors when not nil.
func (s *Store) vendorCounts(ctx context.Context, w monitor.Window, vendors map[string]int64) (map[string]int64, error) {
	out := map[string]int64{}
	if vendors == nil {
		rows, err := s.q.MonitorVendorRedemptions(ctx, monitordb.MonitorVendorRedemptionsParams{FromAt: ts(w.From), ToAt: ts(w.To)})
		for _, r := range rows {
			out[r.VendorID] = r.Redemptions
		}
		return out, err
	}
	if len(vendors) == 0 {
		return out, nil
	}
	ids := slices.Sorted(maps.Keys(vendors))
	rows, err := s.q.MonitorVendorRedemptionsFor(ctx, monitordb.MonitorVendorRedemptionsForParams{VendorIds: ids, FromAt: ts(w.From), ToAt: ts(w.To)})
	for _, r := range rows {
		out[r.VendorID] = r.Redemptions
	}
	return out, err
}

// voucherMetrics reads the voucher rules' counts through v_voucher_redemptions and v_voucher_issues.
func (s *Store) voucherMetrics(ctx context.Context, set monitor.VoucherSettings, now time.Time) (monitor.VoucherMetrics, error) {
	var m monitor.VoucherMetrics
	var err error
	spike, spikeHistory := set.VendorSpikeWindows(now)
	if m.VendorSpikeCount, err = s.vendorCounts(ctx, spike, nil); err != nil {
		return m, fmt.Errorf("vendor spike window: %w", err)
	}
	if m.VendorSpikeHistory, err = s.vendorCounts(ctx, spikeHistory, m.VendorSpikeCount); err != nil {
		return m, fmt.Errorf("vendor spike history: %w", err)
	}
	today, dayHistory := set.VendorDayWindows(now)
	if m.VendorToday, err = s.vendorCounts(ctx, today, nil); err != nil {
		return m, fmt.Errorf("vendor today: %w", err)
	}
	if m.VendorDayHistory, err = s.vendorCounts(ctx, dayHistory, m.VendorToday); err != nil {
		return m, fmt.Errorf("vendor day history: %w", err)
	}
	rows, err := s.q.MonitorVoucherUserDays(ctx, monitordb.MonitorVoucherUserDaysParams{Since: ts(set.VoucherSince(now)), MoreThan: set.VoucherUserDayMax})
	if err != nil {
		return m, fmt.Errorf("voucher user days: %w", err)
	}
	for _, r := range rows {
		m.UserDays = append(m.UserDays, monitor.VoucherUserDay{UserID: r.UserID, Day: r.IssueDay.Time, Issued: r.Issued})
	}
	return m, nil
}

func (s *Store) ActiveAlerts(ctx context.Context) ([]monitor.Alert, error) {
	rows, err := s.q.ActiveMonitorAlerts(ctx)
	if err != nil {
		return nil, pgutil.Busy(ctx, err)
	}
	out := make([]monitor.Alert, len(rows))
	for i, r := range rows {
		out[i] = toAlert(r)
	}
	return out, nil
}

func (s *Store) OpenAlert(ctx context.Context, b monitor.Breach, now time.Time) (bool, error) {
	_, err := s.q.InsertMonitorAlert(ctx, monitordb.InsertMonitorAlertParams{
		Fingerprint: b.Fingerprint, Rule: b.Rule, Severity: string(b.Severity), Summary: b.Summary, At: ts(now),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil // already open
	}
	return err == nil, pgutil.Busy(ctx, err)
}

func (s *Store) TouchAlert(ctx context.Context, t monitor.Touch, now time.Time) error {
	return pgutil.Busy(ctx, s.q.TouchMonitorAlert(ctx, monitordb.TouchMonitorAlertParams{At: ts(now), Summary: t.Summary, ID: t.ID}))
}

func (s *Store) ResolveAlert(ctx context.Context, id int64, now time.Time) error {
	return pgutil.Busy(ctx, s.q.ResolveMonitorAlert(ctx, monitordb.ResolveMonitorAlertParams{At: ts(now), ID: id}))
}

func (s *Store) ResolveStaleAlert(ctx context.Context, id int64, seenBefore, now time.Time) (bool, error) {
	_, err := s.q.ResolveStaleMonitorAlert(ctx, monitordb.ResolveStaleMonitorAlertParams{At: ts(now), ID: id, SeenBefore: ts(seenBefore)})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil // touched since, or already resolved
	}
	return err == nil, pgutil.Busy(ctx, err)
}

func (s *Store) FireExternal(ctx context.Context, b monitor.Breach, now time.Time) (int64, bool, error) {
	row, err := s.q.FireExternalMonitorAlert(ctx, monitordb.FireExternalMonitorAlertParams{
		Fingerprint: b.Fingerprint, Rule: b.Rule, Severity: string(b.Severity), Summary: b.Summary, At: ts(now),
	})
	if err != nil {
		return 0, false, pgutil.Busy(ctx, err)
	}
	return row.ID, row.Opened, nil
}

func (s *Store) ResolveExternal(ctx context.Context, rule, fingerprint string, now time.Time) (int64, bool, error) {
	id, err := s.q.ResolveExternalMonitorAlert(ctx, monitordb.ResolveExternalMonitorAlertParams{At: ts(now), Fingerprint: fingerprint, Rule: rule})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, pgutil.Busy(ctx, err)
	}
	return id, true, nil
}

func (s *Store) MarkNotified(ctx context.Context, id int64, now time.Time, msg monitor.MessageRef) error {
	return pgutil.Busy(ctx, s.q.MarkMonitorAlertNotified(ctx, monitordb.MarkMonitorAlertNotifiedParams{
		At: ts(now), ID: id,
		ChatID:    pgtype.Int8{Int64: msg.ChatID, Valid: msg.ChatID != 0},
		MessageID: pgtype.Int8{Int64: msg.MessageID, Valid: msg.MessageID != 0},
	}))
}

func (s *Store) MarkResolveNotified(ctx context.Context, id int64, now time.Time) error {
	return pgutil.Busy(ctx, s.q.MarkMonitorAlertResolveNotified(ctx, monitordb.MarkMonitorAlertResolveNotifiedParams{At: ts(now), ID: id}))
}

func (s *Store) MarkEscalated(ctx context.Context, id int64, now time.Time) error {
	return pgutil.Busy(ctx, s.q.MarkMonitorAlertEscalated(ctx, monitordb.MarkMonitorAlertEscalatedParams{At: ts(now), ID: id}))
}

func (s *Store) AckAlert(ctx context.Context, id int64, by string, now time.Time) (monitor.Alert, bool, error) {
	row, err := s.q.AckMonitorAlert(ctx, monitordb.AckMonitorAlertParams{At: ts(now), AckedBy: pgtype.Text{String: by, Valid: true}, ID: id})
	if err == nil {
		return toAlert(row), true, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return monitor.Alert{}, false, pgutil.Busy(ctx, err)
	}
	row, err = s.q.GetMonitorAlert(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return monitor.Alert{}, false, monitor.ErrNotFound
	}
	if err != nil {
		return monitor.Alert{}, false, pgutil.Busy(ctx, err)
	}
	return toAlert(row), false, nil
}

func (s *Store) State(ctx context.Context, key string) (string, bool, error) {
	v, err := s.q.GetMonitorState(ctx, key)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, pgutil.Busy(ctx, err)
	}
	return v, true, nil
}

func (s *Store) SetState(ctx context.Context, key, value string) error {
	return pgutil.Busy(ctx, s.q.SetMonitorState(ctx, monitordb.SetMonitorStateParams{Key: key, Value: value}))
}

func toAlert(r monitordb.MonitorAlert) monitor.Alert {
	return monitor.Alert{
		ID:                r.ID,
		Fingerprint:       r.Fingerprint,
		Rule:              r.Rule,
		Severity:          monitor.Severity(r.Severity),
		Summary:           r.Summary,
		OpenedAt:          r.OpenedAt.Time,
		LastSeenAt:        r.LastSeenAt.Time,
		NotifiedAt:        r.NotifiedAt.Time,
		Message:           monitor.MessageRef{ChatID: r.ChatID.Int64, MessageID: r.MessageID.Int64},
		AckedAt:           r.AckedAt.Time,
		AckedBy:           r.AckedBy.String,
		EscalatedAt:       r.EscalatedAt.Time,
		ResolvedAt:        r.ResolvedAt.Time,
		ResolveNotifiedAt: r.ResolveNotifiedAt.Time,
	}
}

// lockKey identifies the monitor's advisory lock ("pointsmo").
const lockKey int64 = 0x706f696e74736d6f

// Lock is the single-instance lock: a session advisory lock held on one dedicated connection.
type Lock struct{ conn *pgxpool.Conn }

// TryLock takes the lock if free; nil, nil when another session holds it.
func TryLock(ctx context.Context, pool *pgxpool.Pool) (*Lock, error) {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	ok, err := monitordb.New(conn).TryMonitorLock(ctx, lockKey)
	if err != nil || !ok {
		conn.Release()
		return nil, err
	}
	return &Lock{conn: conn}, nil
}

// WaitLock retries TryLock every retry until it gets the lock or ctx ends; waiting is called once.
func WaitLock(ctx context.Context, pool *pgxpool.Pool, retry time.Duration, waiting func()) (*Lock, error) {
	for first := true; ; first = false {
		l, err := TryLock(ctx, pool)
		if err != nil || l != nil {
			return l, err
		}
		if first {
			waiting()
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(retry):
		}
	}
}

// Check fails when the lock's session is gone (connection lost: another instance may now run).
func (l *Lock) Check(ctx context.Context) error {
	held, err := monitordb.New(l.conn).MonitorLockHeld(ctx, lockKey)
	if err != nil {
		return fmt.Errorf("monitor lock: %w", err)
	}
	if !held {
		return errors.New("monitor lock: no longer held")
	}
	return nil
}

func (l *Lock) Release(ctx context.Context) {
	_, _ = monitordb.New(l.conn).ReleaseMonitorLock(ctx, lockKey)
	l.conn.Release()
}
