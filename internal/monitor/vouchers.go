package monitor

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
)

// VoucherSettings are the voucher rules' bands (intent 0055, Spec §6 and App. A "Operations").
// Counts are vouchers; days and hours are Lao time.
type VoucherSettings struct {
	// vendor_spike (P1): one vendor's redemptions in the last VendorSpikeWindow ≥ VendorSpikeMin and
	// > VendorSpikeFactor × its hourly average over the VendorSpikeHistoryDays days before that
	// window. The docs say only "its hourly average": a rolling 7-day average over every hour is
	// assumed (spec 0055, to confirm with the product owner).
	VendorSpikeWindow      time.Duration
	VendorSpikeHistoryDays int
	VendorSpikeFactor      int64
	VendorSpikeMin         int64

	// vendor_day_high (P2): one vendor's redemptions so far today > VendorDayFactor × its daily
	// average over the previous VendorDayHistoryDays Lao days, and ≥ VendorDayMin (an assumed floor,
	// so a new vendor's first redemptions do not alert; spec 0055).
	VendorDayHistoryDays int
	VendorDayFactor      int64
	VendorDayMin         int64

	// voucher_user_day_high (P2): one user issued > VoucherUserDayMax vouchers in a Lao day, today or
	// one of the previous VoucherLookbackDays Lao days (so a P2 opened on a Friday evening is still
	// open when the P2 window opens on Monday).
	VoucherUserDayMax   int64
	VoucherLookbackDays int
}

// DefaultVoucher is spec 0055: Spec §6 and App. A values; VendorSpikeHistoryDays and VendorDayMin
// are assumptions listed in the spec.
var DefaultVoucher = VoucherSettings{
	VendorSpikeWindow:      time.Hour,
	VendorSpikeHistoryDays: 7,
	VendorSpikeFactor:      5,
	VendorSpikeMin:         5,
	VendorDayHistoryDays:   30,
	VendorDayFactor:        3,
	VendorDayMin:           5,
	VoucherUserDayMax:      5,
	VoucherLookbackDays:    7,
}

// VoucherMetrics are the voucher counts the rules read (views v_voucher_redemptions and
// v_voucher_issues, migration 00060). The history maps hold only vendors of the matching current map.
type VoucherMetrics struct {
	VendorSpikeCount   map[string]int64 // vendor → redemptions in the current spike window
	VendorSpikeHistory map[string]int64 // vendor → redemptions in the spike history window
	VendorToday        map[string]int64 // vendor → redemptions so far today (Lao)
	VendorDayHistory   map[string]int64 // vendor → redemptions over the previous history days
	// UserDays are the (user, Lao day) pairs since VoucherSince with more than VoucherUserDayMax
	// vouchers issued.
	UserDays []VoucherUserDay
}

// VoucherUserDay is how many vouchers one user was issued on one Lao day (Day: midnight UTC of
// that Lao date).
type VoucherUserDay struct {
	UserID string
	Day    time.Time
	Issued int64
}

// VendorSpikeWindows returns the current window and the history window just before it.
func (s VoucherSettings) VendorSpikeWindows(now time.Time) (current, history Window) {
	current = Window{From: now.Add(-s.VendorSpikeWindow), To: now}
	return current, Window{From: current.From.AddDate(0, 0, -s.VendorSpikeHistoryDays), To: current.From}
}

// VendorDayWindows returns today so far (Lao day) and the previous VendorDayHistoryDays Lao days.
func (s VoucherSettings) VendorDayWindows(now time.Time) (today, history Window) {
	start := earn.LaoMidnight(now)
	return Window{From: start, To: now}, Window{From: start.AddDate(0, 0, -s.VendorDayHistoryDays), To: start}
}

// VoucherSince is the first instant voucher_user_day_high reads: a Lao midnight, so each day is whole.
func (s VoucherSettings) VoucherSince(now time.Time) time.Time {
	return earn.LaoMidnight(now).AddDate(0, 0, -s.VoucherLookbackDays)
}

// evaluateVouchers adds the voucher rules' breaches. Vendor and user ids are the subject: the
// on-call summary names them, the public one (band-breach dispatch) does not.
func (s VoucherSettings) evaluateVouchers(now time.Time, m VoucherMetrics, add func(rule string, sev Severity, subject, summary, public string)) {
	// The average is history / hours; compare count × hours with factor × history to stay in integers.
	hours := int64(s.VendorSpikeHistoryDays) * 24 * int64(time.Hour) / int64(s.VendorSpikeWindow)
	for _, v := range slices.Sorted(maps.Keys(m.VendorSpikeCount)) {
		n, hist := m.VendorSpikeCount[v], m.VendorSpikeHistory[v]
		if n >= s.VendorSpikeMin && n*hours > s.VendorSpikeFactor*hist {
			avg := average(hist, hours)
			add(RuleVendorSpike, P1, v,
				fmt.Sprintf("Vendor %s: %d redemptions in the last %s; its hourly average over the previous %d days was %s.",
					v, n, s.VendorSpikeWindow, s.VendorSpikeHistoryDays, avg),
				fmt.Sprintf("One vendor had %d redemptions in the last %s; its hourly average over the previous %d days was %s (vendor id withheld; see monitor_alerts).",
					n, s.VendorSpikeWindow, s.VendorSpikeHistoryDays, avg))
		}
	}

	days := int64(s.VendorDayHistoryDays)
	today := earn.LaoDay(now).Format(time.DateOnly)
	for _, v := range slices.Sorted(maps.Keys(m.VendorToday)) {
		n, hist := m.VendorToday[v], m.VendorDayHistory[v]
		if n >= s.VendorDayMin && n*days > s.VendorDayFactor*hist {
			avg := average(hist, days)
			add(RuleVendorDayHigh, P2, v+":"+today,
				fmt.Sprintf("Vendor %s: %d redemptions so far today (%s Lao); the previous %d days averaged %s a day.", v, n, today, days, avg),
				fmt.Sprintf("One vendor had %d redemptions so far today (%s Lao); the previous %d days averaged %s a day (vendor id withheld; see monitor_alerts).",
					n, today, days, avg))
		}
	}

	userDays := slices.Clone(m.UserDays)
	slices.SortFunc(userDays, func(a, b VoucherUserDay) int {
		return cmp.Or(strings.Compare(a.UserID, b.UserID), a.Day.Compare(b.Day))
	})
	for _, d := range userDays {
		if d.Issued > s.VoucherUserDayMax {
			day := d.Day.Format(time.DateOnly)
			add(RuleVoucherUserDayHigh, P2, d.UserID+":"+day,
				fmt.Sprintf("User %s was issued %d vouchers on %s (Lao), above %d.", d.UserID, d.Issued, day, s.VoucherUserDayMax),
				fmt.Sprintf("A user was issued %d vouchers on %s (Lao), above %d (user id withheld; see monitor_alerts).", d.Issued, day, s.VoucherUserDayMax))
		}
	}
}

// average is total / units with two decimals, cut not rounded (integers only: 14 over 168 hours is
// 0.08, 20 over 30 days is 0.66), so a history below one a unit never reads as 0.
func average(total, units int64) string {
	c := total * 100 / units
	return fmt.Sprintf("%d.%02d", c/100, c%100)
}
