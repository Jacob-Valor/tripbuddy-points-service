package ledger

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

// MigrationCSVHeader is the export's header (ops/wallet-migration.md), in this order.
var MigrationCSVHeader = []string{"user_id", "old_balance", "creator_points", "creator_lak"}

// maxRowErrors caps the listed bad rows; the count says how many there were.
const maxRowErrors = 20

// ParseOldWallets reads the backend export and plans every row. Any bad row refuses the whole file
// (the error lists the lines), so a partial or edited export never writes anything.
func ParseOldWallets(r io.Reader) ([]WalletMigration, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = len(MigrationCSVHeader)
	header, err := cr.Read()
	if errors.Is(err, io.EOF) {
		return nil, errors.New("empty file: want the header " + strings.Join(MigrationCSVHeader, ","))
	}
	if err != nil || !slices.Equal(header, MigrationCSVHeader) {
		return nil, errors.New("line 1: the header must be exactly " + strings.Join(MigrationCSVHeader, ","))
	}
	var out []WalletMigration
	var bad []string
	seen := map[string]int{} // user_id → line
	for {
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var pe *csv.ParseError
			if !errors.As(err, &pe) || !errors.Is(pe.Err, csv.ErrFieldCount) {
				return nil, fmt.Errorf("not a valid CSV file: %w", err)
			}
			bad = append(bad, fmt.Sprintf("line %d: want %d fields, got %d", pe.Line, len(MigrationCSVHeader), len(rec)))
			continue
		}
		line, _ := cr.FieldPos(0)
		m, err := parseOldWallet(rec)
		if err == nil {
			if first, dup := seen[m.UserID]; dup {
				err = fmt.Errorf("user_id repeats line %d", first)
			}
		}
		if err != nil {
			bad = append(bad, fmt.Sprintf("line %d: %v", line, err))
			continue
		}
		seen[m.UserID] = line
		out = append(out, m)
	}
	if len(bad) > 0 {
		n := len(bad)
		if n > maxRowErrors {
			bad = append(bad[:maxRowErrors], fmt.Sprintf("… and %d more", n-maxRowErrors))
		}
		return nil, fmt.Errorf("%d bad rows, nothing written:\n%s", n, strings.Join(bad, "\n"))
	}
	if len(out) == 0 {
		return nil, errors.New("no rows: when buddy_point_transactions is empty the migration is skipped (Spec B.0 step 0)")
	}
	return out, nil
}

func parseOldWallet(rec []string) (WalletMigration, error) {
	w := OldWallet{UserID: rec[0]}
	if strings.TrimSpace(w.UserID) != w.UserID {
		return WalletMigration{}, errors.New("user_id has surrounding spaces")
	}
	for i, dst := range []*int64{&w.OldBalance, &w.CreatorPoints, &w.CreatorLAK} {
		v, err := strconv.ParseInt(rec[i+1], 10, 64)
		if err != nil {
			return WalletMigration{}, fmt.Errorf("%s is not an integer", MigrationCSVHeader[i+1])
		}
		*dst = v
	}
	return PlanMigration(w)
}
