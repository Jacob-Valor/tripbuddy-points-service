package payout

import (
	"bytes"
	"testing"
)

var (
	exportBatch = Batch{ID: "0b6a3c2e-1111-4222-8333-944455556666", Month: "2027-01"}
	lineA       = Line{UserID: "a", GrossLAK: 150_000, NetLAK: 150_000, Bank: "BCEL", AccountLast4: "6789", Status: LineOpen}
	lineB       = Line{UserID: "b", GrossLAK: 120_000, NetLAK: 120_000, Bank: "LDB", AccountLast4: "0001", Status: LinePaid}
	lineC       = Line{UserID: "c", GrossLAK: 30_000, NetLAK: 30_000, Bank: "BCEL", AccountLast4: "4321", Status: LineCancelled}
)

// TestWriteCSV: each row carries its line_no from the first file (row 2 of it failed since).
func TestWriteCSV(t *testing.T) {
	raw := writeCSV(exportBatch, []fileRow{{no: 1, line: lineA, acct: account}, {no: 3, line: lineB}})
	want := "batch_id,period_month,line_no,user_id,bank,account_name,account_number,gross_lak,withholding_lak,net_lak,transfer_note\n" +
		"0b6a3c2e-1111-4222-8333-944455556666,2027-01,1,a,BCEL,Noy,0101000123456789,150000,0,150000,TripBuddy creator 2027-01 0b6a3c2e\n" +
		"0b6a3c2e-1111-4222-8333-944455556666,2027-01,3,b,LDB,,,120000,0,120000,already paid: do not transfer again\n"
	if string(raw) != want {
		t.Errorf("file =\n%s\nwant\n%s", raw, want)
	}
	if got := exportBatch.fileName(); got != "payout-2027-01-0b6a3c2e.csv" {
		t.Errorf("file name = %q", got)
	}
}

// TestCheckFile (spec req. 10): the sums come from the bytes; a row that differs from its line, a
// row of no line, a repeated row or a total that misses the approved one is not a match.
func TestCheckFile(t *testing.T) {
	lines := []Line{lineA, lineB, lineC}
	good := writeCSV(exportBatch, []fileRow{{no: 1, line: lineA, acct: account}, {no: 2, line: lineB}})
	for name, tc := range map[string]struct {
		raw      []byte
		approved int64
		matched  bool
		rows     int
		gross    int64
	}{
		"file plus lines left out is the approved total": {good, 300_000, true, 2, 270_000},
		"approved total differs":                         {good, 299_999, false, 2, 270_000},
		"a row's amount edited":                          {bytes.Replace(good, []byte(",150000,0,150000,"), []byte(",151000,0,151000,"), 1), 301_000, false, 2, 271_000},
		"a row repeated":                                 {append(bytes.Clone(good), good[bytes.IndexByte(good, '\n')+1:]...), 570_000, false, 4, 540_000},
		"a row of no line":                               {bytes.Replace(good, []byte(",a,BCEL,"), []byte(",z,BCEL,"), 1), 300_000, false, 2, 270_000},
		"not a CSV of the columns":                       {[]byte("a,b\n1,2\n"), 300_000, false, 0, 0},
	} {
		e := checkFile(tc.raw, lines, tc.approved)
		if e.Matched != tc.matched || e.RowCount != tc.rows || e.FileGrossLAK != tc.gross || len(e.FileSHA256) != 64 {
			t.Errorf("%s: %+v", name, e)
		}
	}
}

// TestLineMoves: the line transition table (plan "Data shapes"), as the guard trigger has it.
func TestLineMoves(t *testing.T) {
	cancelled := func(cause string) Line { return Line{Status: LineCancelled, CancelCause: new(cause)} }
	for _, tc := range []struct {
		from      Line
		to, cause string
		ok        bool
	}{
		{Line{Status: LineOpen}, LinePaid, "", true},
		{Line{Status: LineOpen}, LineFailed, "", true},
		{Line{Status: LineOpen}, LineCancelled, CauseSuperseded, true},
		{Line{Status: LineOpen}, LineCancelled, "other", false},
		{Line{Status: LineFailed}, LinePaid, "", true},
		{Line{Status: LineFailed}, LineCancelled, CauseHold, false},
		{cancelled(CauseHold), LinePaid, "", true},
		{cancelled(CauseBankChanged), LinePaid, "", true},
		{cancelled(CauseSuperseded), LinePaid, "", false},
		{cancelled(CauseBatchNotApproved), LinePaid, "", false},
		{Line{Status: LinePaid}, LineCancelled, CauseHold, false},
		{Line{Status: LinePaid}, LineFailed, "", false},
	} {
		if got := lineCan(tc.from, tc.to, tc.cause); got != tc.ok {
			t.Errorf("%s(%v) → %s %s = %v", tc.from.Status, tc.from.CancelCause, tc.to, tc.cause, got)
		}
	}
}
