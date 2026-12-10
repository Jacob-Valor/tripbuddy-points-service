package payout

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/audit"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// MaxBankReference is the longest bank reference stored (the line and creator_earnings CHECKs).
const MaxBankReference = 128

var (
	errNotApproved       = apperr.New(apperr.Conflict, "BATCH_NOT_APPROVED", "only an approved payout batch can be exported")
	errExportMismatch    = apperr.New(apperr.Conflict, "EXPORT_TOTAL_MISMATCH", "the export file does not add up to the approved total; nothing was sent and on-call is paged")
	errLineNotFound      = apperr.New(apperr.NotFound, "NOT_FOUND", "this creator has no line in the payout batch")
	errLineNotOpen       = apperr.New(apperr.Conflict, "LINE_NOT_OPEN", "this line cannot be recorded: it is not open (a transfer already made needs the confirmed record)")
	errAlreadyRecorded   = apperr.New(apperr.Conflict, "ALREADY_RECORDED", "this line is already recorded paid with another bank reference")
	errExportRequired    = apperr.New(apperr.Conflict, "EXPORT_REQUIRED", "this line was never in a matched export file")
	errCreatorHeld       = apperr.New(apperr.Conflict, "CREATOR_HELD", "the creator is held or banned: record a transfer already made with the confirmed record")
	errLaterLineExported = apperr.New(apperr.Conflict, "LATER_LINE_EXPORTED", "the creator's later line is in an export file: record it failed first")
	errBankReference     = apperr.Validation(fmt.Sprintf("bank_reference must be 1 to %d characters", MaxBankReference))
)

// Export writes the batch's file (spec req. 10). The first download fixes the file's lines; every
// download leaves out lines cancelled or failed since, cancels the open lines of creators held or
// banned since (cause hold) and of creators whose account changed (cause bank_changed), checks the
// file against the approved total and stores an export row. A file that does not match is refused
// after its row is stored, so the monitor pages.
func (s *Service) Export(ctx context.Context, id, actor string) (File, error) {
	if strings.TrimSpace(actor) == "" {
		return File{}, errActorRequired
	}
	if err := s.paused(ctx); err != nil {
		return File{}, err
	}
	b, ok, err := s.repo.Get(ctx, id)
	if err != nil {
		return File{}, err
	}
	if !ok {
		return File{}, errNotFound
	}
	var open []string
	for _, l := range b.Lines {
		if l.Status == LineOpen {
			open = append(open, l.UserID)
		}
	}
	// Read before the lock, as the build does: no network call while the batch row is locked.
	accounts, err := s.lookup(ctx, open)
	if err != nil {
		return File{}, err
	}
	now := s.now().UTC()
	var out File
	var mismatch bool
	err = s.repo.InTx(ctx, func(tx Tx) error {
		b, ok, err := tx.LockBatch(ctx, id)
		if err != nil {
			return err
		}
		if !ok {
			return errNotFound
		}
		if b.Status != StatusApproved && b.Status != StatusClosed {
			return errNotApproved
		}
		lines, err := tx.Lines(ctx, b.ID)
		if err != nil {
			return err
		}
		if lines, err = s.dropHeldAndChanged(ctx, tx, b.ID, lines, accounts, actor, now); err != nil {
			return err
		}
		first := !slices.ContainsFunc(lines, func(l Line) bool { return l.ExportID != nil })
		var rows []fileRow
		var fresh []string
		no := 0
		for _, l := range lines {
			// The first file's lines are the open ones now, later ones those with an export_id;
			// line_no is the row's place in the first file, kept by every later download.
			inFirst := l.ExportID != nil || (first && l.Status == LineOpen)
			if !inFirst {
				continue
			}
			no++
			switch l.Status {
			case LineOpen:
				rows = append(rows, fileRow{no: no, line: l, acct: acct(accounts, l.UserID)})
				fresh = append(fresh, l.UserID)
			case LinePaid:
				rows = append(rows, fileRow{no: no, line: l})
			}
		}
		raw := writeCSV(b, rows)
		e := checkFile(raw, lines, *b.ApprovedTotalLAK)
		e.BatchID, e.ExportedBy, e.ExportedAt = b.ID, actor, now
		if e, err = tx.InsertExport(ctx, e); err != nil {
			return err
		}
		if first && e.Matched && len(fresh) > 0 {
			if err := tx.SetExportID(ctx, b.ID, fresh, e.ID); err != nil {
				return err
			}
		}
		reason := fmt.Sprintf("export %s, %d rows, matched %t", e.FileSHA256, e.RowCount, e.Matched)
		if err := tx.Audit(ctx, audit.Entry{Actor: actor, Action: "payout_batch.exported", SubjectType: "payout_batch", SubjectID: b.ID,
			Reason: reason, After: e, At: now}); err != nil {
			return err
		}
		mismatch = !e.Matched
		out = File{Name: b.fileName(), Body: raw}
		return tx.CloseDone(ctx, []string{b.ID}, now)
	})
	if err == nil && mismatch {
		return File{}, errExportMismatch
	}
	return out, err
}

// dropHeldAndChanged cancels the open lines of held or banned creators (hold) and of creators
// whose verified account is gone, at another bank or ends in other digits (bank_changed); it
// returns the lines as they are now.
func (s *Service) dropHeldAndChanged(ctx context.Context, tx Tx, batchID string, lines []Line, accounts map[string]Account, actor string, now time.Time) ([]Line, error) {
	var open []string
	for _, l := range lines {
		if l.Status == LineOpen {
			open = append(open, l.UserID)
		}
	}
	held, err := tx.Held(ctx, open)
	if err != nil {
		return nil, err
	}
	var changed []string
	for _, l := range lines {
		a, ok := accounts[l.UserID]
		if l.Status == LineOpen && !slices.Contains(held, l.UserID) && (!ok || a.Bank != l.Bank || a.last4() != l.AccountLast4) {
			changed = append(changed, l.UserID)
		}
	}
	if len(held) == 0 && len(changed) == 0 {
		return lines, nil
	}
	if len(held) > 0 {
		if err := s.cancel(ctx, tx, batchID, held, CauseHold, actor, now); err != nil {
			return nil, err
		}
	}
	if len(changed) > 0 {
		if err := s.cancel(ctx, tx, batchID, changed, CauseBankChanged, actor, now); err != nil {
			return nil, err
		}
	}
	return tx.Lines(ctx, batchID)
}

// Paid is a transfer to record: plain, or confirmed (ConfirmReason set: a transfer already made
// for a failed line, a line cancelled by a hold or a bank change after export, or a held
// creator's line; the route asks bp.approve and a fresh sign-in for it).
type Paid struct {
	BatchID, UserID, BankReference, ConfirmReason, Actor string
}

// RecordPaid writes the creator's payout row and marks the line paid (spec req. 11), in one
// transaction under the creators lock, then the batch rows in id order. A retry with the same bank
// reference returns the recorded line. payout.all never blocks it: the money already left the bank.
func (s *Service) RecordPaid(ctx context.Context, p Paid) (Line, error) {
	p.BankReference, p.ConfirmReason = strings.TrimSpace(p.BankReference), strings.TrimSpace(p.ConfirmReason)
	if p.BankReference == "" || len(p.BankReference) > MaxBankReference {
		return Line{}, errBankReference
	}
	confirmed := p.ConfirmReason != ""
	if confirmed {
		if err := audit.ValidReason(p.ConfirmReason); err != nil {
			return Line{}, err
		}
	}
	if strings.TrimSpace(p.Actor) == "" {
		return Line{}, errActorRequired
	}
	now := s.now().UTC()
	var out Line
	err := s.record(ctx, p.BatchID, p.UserID, func(tx Tx, l Line, later *Line) error {
		if l.Status == LinePaid {
			if l.BankReference != nil && *l.BankReference == p.BankReference {
				out = l
				return nil
			}
			return errAlreadyRecorded
		}
		if !lineCan(l, LinePaid, "") || (!confirmed && l.Status != LineOpen) {
			return errLineNotOpen
		}
		if l.ExportID == nil {
			return errExportRequired
		}
		if !confirmed {
			held, err := tx.Held(ctx, []string{l.UserID})
			if err != nil {
				return err
			}
			if len(held) > 0 {
				return errCreatorHeld
			}
		}
		if err := s.supersede(ctx, tx, l, later, p.Actor, now); err != nil {
			return err
		}
		entry, err := tx.InsertPayout(ctx, l, p.BankReference, p.Actor, now)
		if err != nil {
			return err
		}
		before := l
		l.Status, l.CancelCause, l.PayoutEntryID, l.BankReference, l.RecordedBy, l.RecordedAt = LinePaid, nil, &entry, &p.BankReference, &p.Actor, &now
		action, reason := "payout_line.paid", "transfer "+p.BankReference
		if confirmed {
			l.ConfirmReason = &p.ConfirmReason
			action, reason = "payout_line.paid_confirmed", p.ConfirmReason
		}
		if out, err = tx.RecordLine(ctx, l); err != nil {
			return err
		}
		return tx.Audit(ctx, lineEntry(out, p.Actor, action, reason, before, now))
	})
	return out, err
}

// RecordFailed marks an open line failed: no money row; the amount stays owed for a later batch.
func (s *Service) RecordFailed(ctx context.Context, batchID, userID, reason, actor string) (Line, error) {
	if err := audit.ValidReason(reason); err != nil {
		return Line{}, err
	}
	if strings.TrimSpace(actor) == "" {
		return Line{}, errActorRequired
	}
	reason = strings.TrimSpace(reason)
	now := s.now().UTC()
	var out Line
	err := s.record(ctx, batchID, userID, func(tx Tx, l Line, _ *Line) error {
		if !lineCan(l, LineFailed, "") {
			return errLineNotOpen
		}
		before := l
		l.Status, l.FailedReason, l.RecordedBy, l.RecordedAt = LineFailed, &reason, &actor, &now
		var err error
		if out, err = tx.RecordLine(ctx, l); err != nil {
			return err
		}
		return tx.Audit(ctx, lineEntry(out, actor, "payout_line.failed", reason, before, now))
	})
	return out, err
}

// record locks the creator, then the line's batch and the batch of the creator's open line in
// another batch (id order), re-reads both lines and runs fn; batches left with no open line close.
func (s *Service) record(ctx context.Context, batchID, userID string, fn func(tx Tx, l Line, later *Line) error) error {
	now := s.now().UTC()
	return s.repo.InTx(ctx, func(tx Tx) error {
		if err := tx.LockCreators(ctx, []string{userID}); err != nil {
			return err
		}
		l, ok, err := tx.Line(ctx, batchID, userID)
		if err != nil {
			return err
		}
		if !ok {
			return errLineNotFound
		}
		ids := []string{l.BatchID}
		later, hasLater, err := tx.OpenLine(ctx, userID)
		if err != nil {
			return err
		}
		if hasLater && later.BatchID != l.BatchID {
			ids = append(ids, later.BatchID)
		}
		slices.Sort(ids)
		if err := tx.LockBatches(ctx, ids); err != nil {
			return err
		}
		// Re-read under the batch locks: export and approve change lines only under them.
		if l, _, err = tx.Line(ctx, batchID, userID); err != nil {
			return err
		}
		var other *Line
		if later, hasLater, err = tx.OpenLine(ctx, userID); err != nil {
			return err
		}
		if hasLater && later.BatchID != l.BatchID {
			other = &later
		}
		if err := fn(tx, l, other); err != nil {
			return err
		}
		return tx.CloseDone(ctx, ids, now)
	})
}

// supersede (spec req. 11): recording a line that is not open while the creator has an open line
// in another batch cancels that later line (superseded), unless it is already in an export file.
func (s *Service) supersede(ctx context.Context, tx Tx, l Line, later *Line, actor string, now time.Time) error {
	if l.Status == LineOpen || later == nil {
		return nil
	}
	if later.ExportID != nil {
		return errLaterLineExported
	}
	return s.cancel(ctx, tx, later.BatchID, []string{later.UserID}, CauseSuperseded, actor, now)
}
