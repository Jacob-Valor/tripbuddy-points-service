package report

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// FarmingSettings are the weekly farming report's values (Spec D.8, App. A "Fraud": 4 redemptions /
// 60 days / 50%).
type FarmingSettings struct {
	WindowDays      int   // Lao days before the report Monday
	MinRedemptions  int64 // a user's redeemed vouchers in the window, at least
	MinSharePercent int64 // one vendor's share of them, at least
	// MaxLinked caps the linked accounts listed per user (a shared vendor tablet can link hundreds);
	// LinkedTotal still counts them all.
	MaxLinked int
}

var FarmingDefault = FarmingSettings{WindowDays: 60, MinRedemptions: 4, MinSharePercent: 50, MaxLinked: 20}

// FarmingPair is one (user, vendor) pair of the window as stored (vouchers, vendor_staff).
type FarmingPair struct {
	UserID, VendorID string
	Redemptions      int64 // the user's redeemed vouchers at this vendor in the window
	UserRedemptions  int64 // the user's redeemed vouchers at every vendor in the window
	OnStaffList      bool  // the user is on this vendor's active staff list
}

// LinkedAccount is another user who wrote a ledger entry with the same phone or device id
// (point_entries.phone_id / device_id) as a listed user.
type LinkedAccount struct {
	UserID, LinkedUserID string
	SamePhone            bool
	SameDevice           bool
	StaffVendors         []string // vendors whose active staff list holds the linked user
}

// FarmingStore reads redeemed vouchers, staff lists and ledger ids; report/pgrepo implements it.
type FarmingStore interface {
	FarmingPairs(ctx context.Context, from, to time.Time, minTotal, minSharePercent int64) ([]FarmingPair, error)
	LinkedAccounts(ctx context.Context, users []string) ([]LinkedAccount, error)
}

// FarmingLink is a linked account as the report shows it for one row.
type FarmingLink struct {
	UserID      string
	SamePhone   bool
	SameDevice  bool
	VendorStaff bool // on the active staff list of the row's vendor: the strongest sign
}

// FarmingRow is one user and the vendor holding at least the share of their redemptions.
type FarmingRow struct {
	UserID, VendorID string
	Redemptions      int64
	UserRedemptions  int64
	SharePermille    int64 // redemptions / user redemptions, in tenths of a percent, rounded half up
	OnStaffList      bool
	Linked           []FarmingLink
	LinkedTotal      int
}

// FarmingReport is the weekly farming report for the Monday Week (a Lao date, as a UTC date).
type FarmingReport struct {
	Week     time.Time
	From, To time.Time // the WindowDays Lao days before Week, as UTC instants, [From, To)
	Settings FarmingSettings
	Rows     []FarmingRow
}

// Farming builds the weekly farming report (Spec D.8, §4.1, §6).
type Farming struct {
	store FarmingStore
	set   FarmingSettings
	now   func() time.Time
}

func NewFarming(st FarmingStore, set FarmingSettings, now func() time.Time) *Farming {
	if now == nil {
		now = time.Now
	}
	return &Farming{store: st, set: set, now: now}
}

// LatestMonday is the Lao date of the last Monday on or before now's Lao date.
func LatestMonday(now time.Time) time.Time {
	day := earn.LaoDay(now)
	return day.AddDate(0, 0, -((int(day.Weekday()) + 6) % 7))
}

// Week is the report for the Monday week (a Lao date; zero: LatestMonday). Its window is the
// WindowDays Lao days before that Monday, so it is complete once the Monday has started in Laos.
func (f *Farming) Week(ctx context.Context, week time.Time) (FarmingReport, error) {
	if week.IsZero() {
		week = LatestMonday(f.now())
	}
	week = time.Date(week.Year(), week.Month(), week.Day(), 0, 0, 0, 0, time.UTC)
	if week.Weekday() != time.Monday {
		return FarmingReport{}, apperr.Validation("week must be a Monday (YYYY-MM-DD)")
	}
	if week.After(earn.LaoDay(f.now())) {
		return FarmingReport{}, apperr.New(apperr.Invalid, "WEEK_NOT_STARTED", "That Monday has not started in Lao time yet")
	}
	to := earn.LaoMidnight(week).UTC()
	from := to.AddDate(0, 0, -f.set.WindowDays)
	pairs, err := f.store.FarmingPairs(ctx, from, to, f.set.MinRedemptions, f.set.MinSharePercent)
	if err != nil {
		return FarmingReport{}, err
	}
	rows := FarmingRows(pairs, f.set)
	users := make([]string, 0, len(rows))
	for _, r := range rows {
		users = append(users, r.UserID)
	}
	slices.Sort(users)
	users = slices.Compact(users)
	if len(users) > 0 {
		links, err := f.store.LinkedAccounts(ctx, users)
		if err != nil {
			return FarmingReport{}, err
		}
		attachLinks(rows, links, f.set.MaxLinked)
	}
	return FarmingReport{Week: week, From: from, To: to, Settings: f.set, Rows: rows}, nil
}

// FarmingRows keeps the pairs D.8 lists (user total ≥ MinRedemptions, the vendor's share ≥
// MinSharePercent), computes the share and orders them as D.8: share, then redemptions, descending;
// then user and vendor so the order is stable.
func FarmingRows(pairs []FarmingPair, set FarmingSettings) []FarmingRow {
	rows := []FarmingRow{}
	for _, p := range pairs {
		if p.UserRedemptions < set.MinRedemptions || p.UserRedemptions <= 0 || p.Redemptions*100 < p.UserRedemptions*set.MinSharePercent {
			continue
		}
		rows = append(rows, FarmingRow{UserID: p.UserID, VendorID: p.VendorID, Redemptions: p.Redemptions, UserRedemptions: p.UserRedemptions,
			SharePermille: (p.Redemptions*2000 + p.UserRedemptions) / (2 * p.UserRedemptions), OnStaffList: p.OnStaffList})
	}
	slices.SortFunc(rows, func(a, b FarmingRow) int {
		return cmp.Or(cmp.Compare(b.SharePermille, a.SharePermille), cmp.Compare(b.Redemptions, a.Redemptions),
			strings.Compare(a.UserID, b.UserID), strings.Compare(a.VendorID, b.VendorID))
	})
	return rows
}

// attachLinks gives each row its user's linked accounts, at most max, those on the row vendor's
// staff list first.
func attachLinks(rows []FarmingRow, links []LinkedAccount, maxLinked int) {
	byUser := map[string][]LinkedAccount{}
	for _, l := range links {
		byUser[l.UserID] = append(byUser[l.UserID], l)
	}
	for i := range rows {
		r := &rows[i]
		r.Linked = []FarmingLink{}
		for _, l := range byUser[r.UserID] {
			r.Linked = append(r.Linked, FarmingLink{UserID: l.LinkedUserID, SamePhone: l.SamePhone, SameDevice: l.SameDevice,
				VendorStaff: slices.Contains(l.StaffVendors, r.VendorID)})
		}
		slices.SortStableFunc(r.Linked, func(a, b FarmingLink) int {
			if a.VendorStaff != b.VendorStaff {
				if a.VendorStaff {
					return -1
				}
				return 1
			}
			return strings.Compare(a.UserID, b.UserID)
		})
		r.LinkedTotal = len(r.Linked)
		if len(r.Linked) > maxLinked {
			r.Linked = r.Linked[:maxLinked]
		}
	}
}
