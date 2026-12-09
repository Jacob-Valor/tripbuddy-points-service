package monitor

import (
	"strings"
	"testing"
	"time"
)

func TestEvaluateVoucherRules(t *testing.T) {
	s := Default
	const spike, dayHigh, userDay = RuleVendorSpike + ":", RuleVendorDayHigh + ":", RuleVoucherUserDayHigh + ":"
	// 7 days × 24 one-hour windows: an hourly average of 1 is 168 in the history.
	tests := []struct {
		name string
		m    VoucherMetrics
		want []string
	}{
		{"quiet", VoucherMetrics{}, nil},
		// vendor_spike: ≥ 5 in the hour and > 5× the 7-day hourly average.
		{"spike with no history", VoucherMetrics{VendorSpikeCount: map[string]int64{"v1": 5}}, []string{spike + "v1"}},
		{"spike under the floor", VoucherMetrics{VendorSpikeCount: map[string]int64{"v1": 4}}, nil},
		{"spike at exactly 5x", VoucherMetrics{VendorSpikeCount: map[string]int64{"v1": 10}, VendorSpikeHistory: map[string]int64{"v1": 2 * 168}}, nil},
		{"spike above 5x", VoucherMetrics{VendorSpikeCount: map[string]int64{"v1": 11}, VendorSpikeHistory: map[string]int64{"v1": 2 * 168}},
			[]string{spike + "v1"}},
		{"spike is per vendor", VoucherMetrics{VendorSpikeCount: map[string]int64{"v2": 6, "v1": 6, "v3": 6},
			VendorSpikeHistory: map[string]int64{"v3": 2 * 168}}, []string{spike + "v1", spike + "v2"}},
		// vendor_day_high: ≥ 5 today and > 3× the 30-day daily average.
		{"day high with no history", VoucherMetrics{VendorToday: map[string]int64{"v1": 5}}, []string{dayHigh + "v1:2026-11-23"}},
		{"day high under the floor", VoucherMetrics{VendorToday: map[string]int64{"v1": 4}}, nil},
		{"day high at exactly 3x", VoucherMetrics{VendorToday: map[string]int64{"v1": 30}, VendorDayHistory: map[string]int64{"v1": 30 * 10}}, nil},
		{"day high above 3x", VoucherMetrics{VendorToday: map[string]int64{"v1": 31}, VendorDayHistory: map[string]int64{"v1": 30 * 10}},
			[]string{dayHigh + "v1:2026-11-23"}},
		// voucher_user_day_high: > 5 vouchers issued to one user in a Lao day.
		{"user at 5", VoucherMetrics{UserDays: []VoucherUserDay{{UserID: "u1", Day: date(2026, 11, 23), Issued: 5}}}, nil},
		{"user at 6", VoucherMetrics{UserDays: []VoucherUserDay{{UserID: "u1", Day: date(2026, 11, 23), Issued: 6}}},
			[]string{userDay + "u1:2026-11-23"}},
		{"one alert per user and day", VoucherMetrics{UserDays: []VoucherUserDay{
			{UserID: "u2", Day: date(2026, 11, 23), Issued: 9},
			{UserID: "u1", Day: date(2026, 11, 23), Issued: 6},
			{UserID: "u1", Day: date(2026, 11, 20), Issued: 7},
		}}, []string{userDay + "u1:2026-11-20", userDay + "u1:2026-11-23", userDay + "u2:2026-11-23"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := s.Evaluate(monday10, Metrics{LastEventAt: monday10, VoucherMetrics: tt.m})
			if got := fingerprints(r); strings.Join(got, ",") != strings.Join(tt.want, ",") {
				t.Fatalf("breaches = %v, want %v", got, tt.want)
			}
			for _, b := range r.Breaches {
				sev := P2
				if b.Rule == RuleVendorSpike {
					sev = P1
				}
				id, _, _ := strings.Cut(b.Subject, ":")
				e := b.Event(monday10)
				switch {
				case b.Severity != sev:
					t.Errorf("%s: severity %s, want %s", b.Fingerprint, b.Severity, sev)
				case !strings.Contains(b.Summary, id):
					t.Errorf("%s: on-call summary %q lacks %q", b.Fingerprint, b.Summary, id)
				case strings.Contains(b.PublicSummary, id) || strings.Contains(e.Summary+e.Fingerprint, id):
					t.Errorf("%s: %q leaves the service in %+v", b.Fingerprint, id, e)
				}
			}
		})
	}
}

// The spike summary shows the hourly average with two decimals: 2 a day is 0.08 an hour.
func TestVendorSpikeSummary(t *testing.T) {
	r := Default.Evaluate(monday10, Metrics{LastEventAt: monday10, VoucherMetrics: VoucherMetrics{
		VendorSpikeCount: map[string]int64{"v1": 6}, VendorSpikeHistory: map[string]int64{"v1": 14}}})
	if len(r.Breaches) != 1 || !strings.Contains(r.Breaches[0].Summary, "was 0.08.") {
		t.Fatalf("breaches %+v", r.Breaches)
	}
}

// The day-high summary shows the daily average with two decimals: 20 over 30 days is 0.66 a day,
// never 0.
func TestVendorDayHighSummary(t *testing.T) {
	r := Default.Evaluate(monday10, Metrics{LastEventAt: monday10, VoucherMetrics: VoucherMetrics{
		VendorToday: map[string]int64{"v1": 5}, VendorDayHistory: map[string]int64{"v1": 20}}})
	if len(r.Breaches) != 1 || !strings.Contains(r.Breaches[0].Summary, "averaged 0.66 a day.") ||
		!strings.Contains(r.Breaches[0].PublicSummary, "averaged 0.66 a day") {
		t.Fatalf("breaches %+v", r.Breaches)
	}
}

func TestVoucherWindows(t *testing.T) {
	s := Default.VoucherSettings
	// 00:30 Lao on the 23rd is 17:30 UTC on the 22nd; the Lao day starts at 17:00 UTC.
	now := lao(2026, 11, 23, 0, 30)
	cur, hist := s.VendorSpikeWindows(now)
	if !cur.To.Equal(now) || cur.To.Sub(cur.From) != time.Hour || !hist.To.Equal(cur.From) || !hist.From.Equal(cur.From.AddDate(0, 0, -7)) {
		t.Errorf("spike windows %v %v", cur, hist)
	}
	today, days := s.VendorDayWindows(now)
	start := time.Date(2026, 11, 22, 17, 0, 0, 0, time.UTC)
	if !today.From.Equal(start) || !today.To.Equal(now) || !days.To.Equal(start) || !days.From.Equal(start.AddDate(0, 0, -30)) {
		t.Errorf("day windows %v %v", today, days)
	}
	if got, want := s.VoucherSince(now), lao(2026, 11, 16, 0, 0); !got.Equal(want) {
		t.Errorf("VoucherSince = %v, want %v", got, want)
	}
}
