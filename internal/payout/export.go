package payout

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"fmt"
	"io"
	"strconv"
	"time"
)

// ExportCSV is the only file format until Finance sends BCEL One's bulk template (spec Design).
const ExportCSV = "csv"

// AlreadyPaidNote marks a row recorded paid since the first download: never transfer it again.
const AlreadyPaidNote = "already paid: do not transfer again"

var exportHeader = []string{"batch_id", "period_month", "line_no", "user_id", "bank", "account_name", "account_number",
	"gross_lak", "withholding_lak", "net_lak", "transfer_note"}

// Export is one download of a batch's file (creator_payout_exports).
type Export struct {
	ID           string    `json:"id"`
	BatchID      string    `json:"batch_id"`
	Format       string    `json:"format"`
	RowCount     int       `json:"row_count"`
	FileGrossLAK int64     `json:"file_gross_lak"`
	FileNetLAK   int64     `json:"file_net_lak"`
	FileSHA256   string    `json:"file_sha256"`
	Matched      bool      `json:"matched"`
	ExportedBy   string    `json:"exported_by"`
	ExportedAt   time.Time `json:"exported_at"`
}

// File is what a download sends.
type File struct {
	Name string
	Body []byte
}

func (b Batch) fileName() string {
	return fmt.Sprintf("payout-%s-%s.csv", b.Month, shortID(b.ID))
}

func shortID(id string) string { return id[:min(8, len(id))] }

// fileRow is one line in the file: no is its line_no, its place in the batch's first file; acct is
// identity's account for an open line, nil for a line already recorded paid (no account is written
// for it).
type fileRow struct {
	no   int
	line Line
	acct *Account
}

// writeCSV writes rows in order (by user_id), LAK as integers. The bank pays Σ net_lak.
func writeCSV(b Batch, rows []fileRow) []byte {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write(exportHeader)
	note := fmt.Sprintf("TripBuddy creator %s %s", b.Month, shortID(b.ID))
	for _, r := range rows {
		name, number, n := "", "", note
		if r.acct != nil {
			name, number = r.acct.AccountName, r.acct.AccountNumber
		} else {
			n = AlreadyPaidNote
		}
		_ = w.Write([]string{b.ID, b.Month, strconv.Itoa(r.no), r.line.UserID, r.line.Bank, name, number,
			strconv.FormatInt(r.line.GrossLAK, 10), strconv.FormatInt(r.line.WithholdingLAK, 10), strconv.FormatInt(r.line.NetLAK, 10), n})
	}
	w.Flush()
	return buf.Bytes()
}

// checkFile parses the bytes about to be sent (spec req. 10): it matches when every row's gross
// and net equal its line's and the file's gross plus the gross of the batch's lines not in the file
// is the approved total. The sums come from the file itself, never from the lines.
func checkFile(raw []byte, lines []Line, approved int64) Export {
	e := Export{Format: ExportCSV}
	sum := sha256.Sum256(raw)
	e.FileSHA256 = hex.EncodeToString(sum[:])
	byUser := make(map[string]Line, len(lines))
	for _, l := range lines {
		byUser[l.UserID] = l
	}
	r := csv.NewReader(bytes.NewReader(raw))
	r.FieldsPerRecord = len(exportHeader)
	matched := true
	inFile := map[string]bool{}
	for first := true; ; first = false {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return e
		}
		if first {
			continue
		}
		gross, gerr := strconv.ParseInt(rec[7], 10, 64)
		net, nerr := strconv.ParseInt(rec[9], 10, 64)
		l, ok := byUser[rec[3]]
		if gerr != nil || nerr != nil || !ok || inFile[rec[3]] || gross != l.GrossLAK || net != l.NetLAK {
			matched = false
		}
		inFile[rec[3]] = true
		e.RowCount++
		e.FileGrossLAK += gross
		e.FileNetLAK += net
	}
	out := int64(0)
	for _, l := range lines {
		if !inFile[l.UserID] {
			out += l.GrossLAK
		}
	}
	e.Matched = matched && e.FileGrossLAK+out == approved
	return e
}
