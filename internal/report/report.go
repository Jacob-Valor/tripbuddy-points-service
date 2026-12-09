// Package report builds the monthly points-outstanding report (Business §7.4, Spec Appendix D.9):
// movement that must add up to the closing balance, the closing split, value, expiry outlook and
// trend, as a CSV stored once per Lao month.
package report

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
)

// Movement is Spec D.9a: debit lines are negative, so opening + lines = closing.
type Movement struct {
	Opening, EarnedDaily, EarnedCreate, EarnedVisit, EarnedPlay, EarnedAdmin int64
	Refunded, Spent, TakenBack, AdminDebits, Expired                         int64
	Closing, ClosingLocked, WrittenOff                                       int64
}

// Funder is Spec D.9b: net credits of one funded_by value, all time to the month end.
type Funder struct {
	FundedBy   string
	NetCredits int64
}

// VendorPayables is the vendors' LAK accounts for the month (intent 0026): what TripBuddy owes
// vendors for redeemed vouchers. LAK only, on its own lines, never added to points (like creator
// cash, Business §7.4). Paid is negative, so opening + owed + paid + refunded = closing.
type VendorPayables struct {
	Opening, Owed, Paid, Refunded, Closing int64
	Held                                   int64 // lines held by open disputes, as of the run
	Unposted                               int64 // redeemed before the month end, no owed line yet; must be 0
}

// Facts is everything the report reads for one Lao month.
type Facts struct {
	Month           time.Time // first day of the Lao month, as a UTC date
	Movement        Movement
	Funders         []Funder
	CacheDifference int64   // D.9c: wallet cache minus ledger, as of the run
	ExpiringSoon    int64   // D.9c: balances of users last active 9-12 months ago
	PrevClosings    []int64 // closing of the two months before, oldest first
	Vendors         VendorPayables
}

// Settings are the Business §7.4 values; bracketed values in the spec.
type Settings struct {
	PointValueLAK int64 // [10]
	SpendSharePct int64 // [60]
	VoucherMixPct int64 // [80]
}

// Default is the Business §7.4 values.
var Default = Settings{PointValueLAK: 10, SpendSharePct: 60, VoucherMixPct: 80}

const (
	// tripbuddySharePct [50] is 100 while Phase 1a runs: Tripbuddy pays all vouchers.
	tripbuddySharePct = 100
	growthAlertPct    = 20         // [20]
	alertFloorLAK     = 10_000_000 // [10 M]
)

type Run struct {
	Month      time.Time
	CSV        []byte
	SHA256     []byte
	Rows       int
	Closing    int64
	Difference int64 // D.9a; must be 0 before sign-off
	Alert      bool  // growth alert for finance
	CreatedAt  time.Time
	CreatedBy  string
}

// Build lays out the CSV: section, line, points, LAK at face value.
func Build(f Facts, s Settings, at time.Time, by string) Run {
	m := f.Movement
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	rows := 0
	add := func(section, line string, points, lak int64) {
		_ = w.Write([]string{section, line, strconv.FormatInt(points, 10), strconv.FormatInt(lak, 10)})
		rows++
	}
	face := func(p int64) int64 { return p * s.PointValueLAK }
	point := func(section, line string, p int64) { add(section, line, p, face(p)) }

	_ = w.Write([]string{"section", "line", "points", "lak"})
	lines := []struct {
		name string
		v    int64
	}{
		{"earned_daily", m.EarnedDaily}, {"earned_create", m.EarnedCreate}, {"earned_visit", m.EarnedVisit},
		{"earned_play", m.EarnedPlay}, {"earned_admin", m.EarnedAdmin}, {"refunded", m.Refunded},
		{"spent", m.Spent}, {"taken_back", m.TakenBack}, {"admin_debits", m.AdminDebits}, {"expired", m.Expired},
	}
	point("movement", "opening", m.Opening)
	sum := m.Opening
	for _, l := range lines {
		point("movement", l.name, l.v)
		sum += l.v
	}
	point("movement", "closing", m.Closing)
	diff := m.Closing - sum
	point("movement", "difference", diff)
	point("written_off", "written_off", m.WrittenOff)
	point("closing_split", "spendable", m.Closing-m.ClosingLocked)
	point("closing_split", "locked", m.ClosingLocked)

	var credits int64
	for _, fu := range f.Funders {
		credits += fu.NetCredits
	}
	for _, fu := range f.Funders {
		if credits > 0 {
			point("funded_by_estimate", fu.FundedBy, int64(math.Round(float64(m.Closing)*float64(fu.NetCredits)/float64(credits))))
		}
	}

	closingLAK := face(m.Closing)
	add("value", "face_value", m.Closing, closingLAK)
	add("value", "expected_cash_cost", m.Closing, closingLAK*s.SpendSharePct*s.VoucherMixPct*tripbuddySharePct/1_000_000)
	point("expiry", "expiring_within_3_months", f.ExpiringSoon)
	point("expiry", "expired_this_month", -m.Expired)

	closings := append(append([]int64{}, f.PrevClosings...), m.Closing)
	for i, c := range closings {
		point("trend", f.Month.AddDate(0, i-len(closings)+1, 0).Format("2006-01"), c)
	}
	point("check", "cache_difference", f.CacheDifference)
	// LAK lines: the points column is 0, so no one adds them to points.
	v := f.Vendors
	lakLine := func(section, line string, lak int64) { add(section, line, 0, lak) }
	lakLine("vendor_payables", "opening", v.Opening)
	lakLine("vendor_payables", "owed", v.Owed)
	lakLine("vendor_payables", "paid", v.Paid)
	lakLine("vendor_payables", "refunded", v.Refunded)
	lakLine("vendor_payables", "closing", v.Closing)
	lakLine("vendor_payables", "difference", v.Closing-(v.Opening+v.Owed+v.Paid+v.Refunded))
	lakLine("vendor_payables", "held_in_dispute", v.Held)
	lakLine("check", "vendor_unposted", v.Unposted)
	w.Flush()

	var prev int64
	if n := len(f.PrevClosings); n > 0 {
		prev = f.PrevClosings[n-1]
	}
	alert := closingLAK > alertFloorLAK && (prev <= 0 || (m.Closing-prev)*100 > prev*growthAlertPct)

	data := b.Bytes()
	h := sha256.Sum256(data)
	return Run{Month: f.Month, CSV: data, SHA256: h[:], Rows: rows, Closing: m.Closing, Difference: diff,
		Alert: alert, CreatedAt: at.UTC(), CreatedBy: by}
}

// Store reads the ledger for the report and keeps the runs; report/pgrepo implements it.
type Store interface {
	Movement(ctx context.Context, t0, t1 time.Time) (Movement, error)
	Funders(ctx context.Context, t1 time.Time) ([]Funder, error)
	CacheAndExpiry(ctx context.Context, now time.Time) (cacheDifference, expiringSoon int64, err error)
	// VendorPayables reads the vendor payable for the month (first day) ending at t1.
	VendorPayables(ctx context.Context, month, t1 time.Time) (VendorPayables, error)
	// Save stores r unless the month already has a run; it returns the stored run.
	Save(ctx context.Context, r Run) (Run, error)
	Get(ctx context.Context, month time.Time) (Run, bool, error)
	List(ctx context.Context) ([]Run, error)
}

type Service struct {
	store    Store
	settings Settings
	now      func() time.Time
}

func NewService(st Store, s Settings, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{store: st, settings: s, now: now}
}

// Monthly returns the month's run, building and storing it the first time. A stored run is never
// replaced: finance signs off that file.
func (s *Service) Monthly(ctx context.Context, month time.Time, by string) (Run, error) {
	if r, ok, err := s.store.Get(ctx, month); err != nil || ok {
		return r, err
	}
	t0, t1 := earn.LaoMonthBounds(month)
	if s.now().Before(t1) {
		return Run{}, fmt.Errorf("report: %s has not ended in Lao time; a stored run is final", month.Format("2006-01"))
	}
	f := Facts{Month: month}
	var err error
	if f.Movement, err = s.store.Movement(ctx, t0, t1); err != nil {
		return Run{}, err
	}
	if f.Funders, err = s.store.Funders(ctx, t1); err != nil {
		return Run{}, err
	}
	now := s.now()
	if f.CacheDifference, f.ExpiringSoon, err = s.store.CacheAndExpiry(ctx, now); err != nil {
		return Run{}, err
	}
	if f.Vendors, err = s.store.VendorPayables(ctx, month, t1); err != nil {
		return Run{}, err
	}
	for back := 2; back >= 1; back-- {
		p0, p1 := earn.LaoMonthBounds(month.AddDate(0, -back, 0))
		pm, err := s.store.Movement(ctx, p0, p1)
		if err != nil {
			return Run{}, err
		}
		f.PrevClosings = append(f.PrevClosings, pm.Closing)
	}
	return s.store.Save(ctx, Build(f, s.settings, now, by))
}

func (s *Service) Get(ctx context.Context, month time.Time) (Run, bool, error) {
	return s.store.Get(ctx, month)
}

func (s *Service) List(ctx context.Context) ([]Run, error) { return s.store.List(ctx) }
