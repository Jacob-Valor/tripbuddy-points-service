package pgrepo_test

import (
	"bytes"
	"context"
	"encoding/csv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/payout"
)

func lineIn(t *testing.T, s *payout.Service, batch, u string) payout.Line {
	t.Helper()
	b, err := s.Get(context.Background(), batch)
	if err != nil {
		t.Fatal(err)
	}
	return lineOf(b, u)
}

func payoutRow(t *testing.T, batch, u string) (amount int64, ref string) {
	t.Helper()
	if err := owner.QueryRow(context.Background(), `SELECT amount_lak, bank_reference FROM creator_earnings
		WHERE kind = 'payout' AND idempotency_key = 'payout:' || $1 || ':' || $2`, batch, u).Scan(&amount, &ref); err != nil {
		t.Fatalf("payout row of %s: %v", u, err)
	}
	return amount, ref
}

// lineNos reads a downloaded file: user_id → line_no.
func lineNos(t *testing.T, f payout.File) map[string]string {
	t.Helper()
	recs, err := csv.NewReader(bytes.NewReader(f.Body)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, r := range recs[1:] {
		out[r[3]] = r[2]
	}
	return out
}

// TestExportAndRecordOnPostgres walks one month through export and transfers: the first file fixes
// its lines, a hold or a bank change (other digits, or another bank with the same last 4) keeps a
// line out, a re-download repeats the file without the failed line, records write one payout row
// each, a failed line paid after all supersedes its later line unless that one is already
// exported, and nothing ends in v_payout_batch_mismatch.
func TestExportAndRecordOnPostgres(t *testing.T) {
	ctx := context.Background()
	closeMonth(t, "2027-08")
	readyAt := time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC)
	paid, failed, changed, banned, exported, heldLater, moved := user(t), user(t), user(t), user(t), user(t), user(t), user(t)
	ids := identity{}
	for i, u := range []string{paid, failed, changed, banned, exported, heldLater, moved} {
		creator(t, u, &readyAt)
		migration(t, u, int64(100_000+i*1_000))
		ids[u] = payout.Account{Bank: "BCEL", AccountName: "Creator " + u, AccountNumber: "01000012345" + string(rune('0'+i))}
	}
	c := &clock{t: time.Date(2027, 9, 21, 2, 0, 0, 0, time.UTC)}
	off := &atomic.Bool{}
	s := payout.NewService(newRepo(), ids, switches{off}, settings, c.now)
	b, err := s.Build(ctx, payout.KindMonthly, "2027-08", "staff-a")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Approve(ctx, b.ID, "staff-b", b.TotalLAK); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RecordPaid(ctx, payout.Paid{BatchID: b.ID, UserID: paid, BankReference: "FT-1", Actor: "staff-a"}); code(err) != "EXPORT_REQUIRED" {
		t.Fatalf("record before export: %v", err)
	}
	ban(t, banned)
	ids[changed] = payout.Account{Bank: "BCEL", AccountName: "Creator " + changed, AccountNumber: "0200009999999"}
	ids[moved] = payout.Account{Bank: "LDB", AccountName: "Creator " + moved, AccountNumber: ids[moved].AccountNumber}
	off.Store(true)
	if _, err := s.Export(ctx, b.ID, "staff-a"); code(err) != "PAYOUTS_PAUSED" {
		t.Fatalf("export while payout.all is off: %v", err)
	}
	off.Store(false)

	first, err := s.Export(ctx, b.ID, "staff-a")
	if err != nil {
		t.Fatal(err)
	}
	body := string(first.Body)
	for _, u := range []string{paid, failed, exported, heldLater} {
		if !strings.Contains(body, ","+u+",") {
			t.Errorf("first file misses %s:\n%s", u, body)
		}
	}
	if strings.Contains(body, changed) || strings.Contains(body, banned) || strings.Contains(body, moved) ||
		first.Name != "payout-2027-08-"+b.ID[:8]+".csv" {
		t.Errorf("first file %s:\n%s", first.Name, body)
	}
	for _, u := range []string{changed, moved} {
		if l := lineIn(t, s, b.ID, u); l.Status != payout.LineCancelled || *l.CancelCause != payout.CauseBankChanged {
			t.Errorf("changed account line = %+v", l)
		}
	}
	if l := lineIn(t, s, b.ID, banned); l.Status != payout.LineCancelled || *l.CancelCause != payout.CauseHold || l.ExportID != nil {
		t.Errorf("banned line = %+v", l)
	}

	got, err := s.RecordPaid(ctx, payout.Paid{BatchID: b.ID, UserID: paid, BankReference: "FT-1", Actor: "staff-a"})
	if err != nil || got.Status != payout.LinePaid || got.PayoutEntryID == nil {
		t.Fatalf("record paid: %+v %v", got, err)
	}
	if amount, ref := payoutRow(t, b.ID, paid); amount != -100_000 || ref != "FT-1" {
		t.Errorf("payout row = %d %s", amount, ref)
	}
	if again, err := s.RecordPaid(ctx, payout.Paid{BatchID: b.ID, UserID: paid, BankReference: "FT-1", Actor: "staff-c"}); err != nil ||
		*again.PayoutEntryID != *got.PayoutEntryID {
		t.Errorf("retry: %+v %v", again, err)
	}
	if _, err := s.RecordPaid(ctx, payout.Paid{BatchID: b.ID, UserID: paid, BankReference: "FT-2", Actor: "staff-a"}); code(err) != "ALREADY_RECORDED" {
		t.Errorf("other reference: %v", err)
	}
	if _, err := s.RecordFailed(ctx, b.ID, failed, "account closed", "staff-a"); err != nil {
		t.Fatal(err)
	}
	ban(t, heldLater)
	if _, err := s.RecordPaid(ctx, payout.Paid{BatchID: b.ID, UserID: heldLater, BankReference: "FT-7", Actor: "staff-a"}); code(err) != "CREATOR_HELD" {
		t.Errorf("plain record of a banned creator: %v", err)
	}
	if l, err := s.RecordPaid(ctx, payout.Paid{BatchID: b.ID, UserID: heldLater, BankReference: "FT-7", ConfirmReason: "left the bank before the ban",
		Actor: "staff-b"}); err != nil || l.Status != payout.LinePaid || *l.ConfirmReason != "left the bank before the ban" {
		t.Errorf("confirmed record of a banned creator: %+v %v", l, err)
	}

	c.t = c.t.Add(time.Hour)
	second, err := s.Export(ctx, b.ID, "staff-a")
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Split(body, "\n")
	if !strings.Contains(string(second.Body), ","+paid+",BCEL,,,100000,0,100000,"+payout.AlreadyPaidNote) || strings.Contains(string(second.Body), ","+failed+",") ||
		!strings.Contains(string(second.Body), ","+exported+",") || strings.Split(string(second.Body), "\n")[0] != want[0] {
		t.Errorf("second file:\n%s", second.Body)
	}

	// The failed line goes to an extra batch; paid after all, it supersedes that later line.
	x1, err := s.Build(ctx, payout.KindExtra, "2027-08", "staff-a")
	if err != nil || x1.LineCount != 1 || lineOf(x1, failed).GrossLAK != 101_000 {
		t.Fatalf("extra batch: %+v %v", x1, err)
	}
	if _, err := s.Approve(ctx, x1.ID, "staff-b", x1.TotalLAK); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RecordFailed(ctx, b.ID, exported, "wrong name at the bank", "staff-a"); err != nil {
		t.Fatal(err)
	}
	x2, err := s.Build(ctx, payout.KindExtra, "2027-08", "staff-a")
	if err != nil || x2.LineCount != 1 || lineOf(x2, exported).UserID == "" {
		t.Fatalf("second extra batch: %+v %v", x2, err)
	}
	if _, err := s.Approve(ctx, x2.ID, "staff-b", x2.TotalLAK); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Export(ctx, x2.ID, "staff-a"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RecordPaid(ctx, payout.Paid{BatchID: b.ID, UserID: exported, BankReference: "FT-5", ConfirmReason: "landed after all", Actor: "staff-b"}); code(err) != "LATER_LINE_EXPORTED" {
		t.Errorf("confirmed record with an exported later line: %v", err)
	}
	if _, err := s.RecordPaid(ctx, payout.Paid{BatchID: b.ID, UserID: failed, BankReference: "FT-2", ConfirmReason: "landed after all", Actor: "staff-b"}); err != nil {
		t.Fatal(err)
	}
	if l := lineIn(t, s, x1.ID, failed); l.Status != payout.LineCancelled || *l.CancelCause != payout.CauseSuperseded {
		t.Errorf("later line = %+v", l)
	}
	if _, err := s.RecordPaid(ctx, payout.Paid{BatchID: x1.ID, UserID: failed, BankReference: "FT-3", ConfirmReason: "never transfer this", Actor: "staff-b"}); code(err) != "LINE_NOT_OPEN" {
		t.Errorf("record a superseded line: %v", err)
	}
	for _, id := range []string{b.ID, x1.ID} {
		if got, _ := s.Get(ctx, id); got.Status != payout.StatusClosed || got.ClosedAt == nil {
			t.Errorf("batch %s = %s", id, got.Status)
		}
	}
	if got, _ := s.Get(ctx, b.ID); len(got.Exports) != 2 || !got.Exports[0].Matched || got.Exports[0].RowCount != 4 || got.Exports[1].RowCount != 3 {
		t.Errorf("exports = %+v", got.Exports)
	}
	var mismatches int
	if err := app.QueryRow(ctx, `SELECT count(*) FROM v_payout_batch_mismatch WHERE batch_id IN ($1, $2, $3)`, b.ID, x1.ID, x2.ID).Scan(&mismatches); err != nil || mismatches != 0 {
		t.Errorf("v_payout_batch_mismatch: %d %v", mismatches, err)
	}
}

// TestLineNumbersStayOnPostgres (spec req. 10, the same rows in the same order): a re-download
// after a line failed leaves that row out and keeps every other row's line_no from the first file.
func TestLineNumbersStayOnPostgres(t *testing.T) {
	ctx := context.Background()
	closeMonth(t, "2027-06")
	readyAt := time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC)
	p := user(t)
	first, second, third := p+"a", p+"b", p+"c" // user_id order
	for _, u := range []string{first, second, third} {
		creator(t, u, &readyAt)
		migration(t, u, 100_000)
	}
	s := newService(&clock{t: time.Date(2027, 7, 21, 2, 0, 0, 0, time.UTC)}, accounts{first: true, second: true, third: true}, nil)
	b, err := s.Build(ctx, payout.KindMonthly, "2027-06", "staff-a")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Approve(ctx, b.ID, "staff-b", b.TotalLAK); err != nil {
		t.Fatal(err)
	}
	f1, err := s.Export(ctx, b.ID, "staff-a")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := lineNos(t, f1), map[string]string{first: "1", second: "2", third: "3"}; !maps(got, want) {
		t.Fatalf("first file line_no = %v, want %v", got, want)
	}
	if _, err := s.RecordFailed(ctx, b.ID, first, "account closed", "staff-a"); err != nil {
		t.Fatal(err)
	}
	f2, err := s.Export(ctx, b.ID, "staff-a")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := lineNos(t, f2), map[string]string{second: "2", third: "3"}; !maps(got, want) {
		t.Errorf("second file line_no = %v, want %v", got, want)
	}
}

// TestMismatchViewOnPostgres: an unmatched export and a payout row of no approved batch reach the
// monitor's view, which points_app reads.
func TestMismatchViewOnPostgres(t *testing.T) {
	ctx := context.Background()
	closeMonth(t, "2027-10")
	readyAt := time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC)
	u := user(t)
	creator(t, u, &readyAt)
	migration(t, u, 100_000)
	s := newService(&clock{t: time.Date(2027, 11, 21, 2, 0, 0, 0, time.UTC)}, accounts{u: true}, nil)
	b, err := s.Build(ctx, payout.KindMonthly, "2027-10", "staff-a")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Approve(ctx, b.ID, "staff-b", 100_000); err != nil {
		t.Fatal(err)
	}
	exec(t, `INSERT INTO creator_payout_exports (batch_id, format, row_count, file_gross_lak, file_net_lak, file_sha256, matched, exported_by, exported_at)
		VALUES ($1, 'csv', 1, 90000, 90000, repeat('a', 64), false, 'staff-a', now())`, b.ID)
	exec(t, `INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, payout_batch_id, bank_reference, approval_id, created_by, created_at)
		VALUES ($1, 'payout', -5000, 'payout:nobatch-' || $1 || ':' || $1, 'nobatch-' || $1, 'FT-9', 'x', 'staff-a', now())`, u)
	rows, err := app.Query(ctx, `SELECT problem FROM v_payout_batch_mismatch WHERE batch_id IN ($1, 'nobatch-' || $2) ORDER BY problem`, b.ID, u)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			t.Fatal(err)
		}
		got = append(got, p)
	}
	if strings.Join(got, ",") != "export_total,payout_without_batch" {
		t.Errorf("problems = %v", got)
	}
}
