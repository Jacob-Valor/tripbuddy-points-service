package config_test

import (
	"strings"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/config"
)

func setAdmin(t *testing.T) {
	t.Setenv("ADMIN_DATABASE_URL", "postgres://points_admin@localhost/points")
	t.Setenv("JWKS_URL", "https://api.tripbuddy.la/.well-known/jwks.json")
	t.Setenv("JWT_ISSUER", "https://identity.tripbuddy.la")
	t.Setenv("CREATOR_LAUNCH_DAY", "2026-12-17")
	t.Setenv("IDENTITY_URL", "https://identity.tripbuddy.la")
	t.Setenv("IDENTITY_SECRET", strings.Repeat("i", 32))
	for _, k := range []string{"PORT", "LOG_LEVEL", "SHUTDOWN_TIMEOUT", "DB_MAX_CONNS", "ADJUST_APPROVAL_THRESHOLD",
		"JWKS_STALE_IF_ERROR", "STAFF_REQUIRE_TOTP", "STEP_UP_MAX_AGE",
		"STAFF_WRITES_PER_MINUTE", "STAFF_WRITE_BURST", "STAFF_READS_PER_MINUTE", "DELETION_GRACE_DAYS",
		"PAYOUT_MINIMUM_LAK", "PAYOUT_DELETION_MINIMUM_LAK", "PAYOUT_CARRY_MONTHS", "PAYOUT_BUILD_DAY"} {
		t.Setenv(k, "")
	}
}

func TestLoadAdminDefaults(t *testing.T) {
	setAdmin(t)
	c, err := config.LoadAdmin()
	if err != nil {
		t.Fatal(err)
	}
	if c.Port != 8081 || c.ApprovalThreshold != 1000 || c.DBMaxConns != 5 || c.JWKS.StaleIfError != 24*time.Hour ||
		c.StaffRequireTOTP || c.StepUpMaxAge != 5*time.Minute || c.JWKS.Issuer != "https://identity.tripbuddy.la" ||
		c.StaffWritesPerMinute != 10 || c.StaffWriteBurst != 5 || c.StaffReadsPerMinute != 120 || c.DeletionGraceDays != 30 {
		t.Errorf("defaults = %+v", c)
	}
	if p := c.Payout; p.MinimumLAK != 100_000 || p.DeletionMinimumLAK != 20_000 || p.CarryMonths != 6 || p.BuildDay != 21 ||
		!c.CreatorLaunchDay.Equal(time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("payout = %+v, launch day %v", p, c.CreatorLaunchDay)
	}
}

func TestLoadAdminRejects(t *testing.T) {
	for _, tc := range []struct{ key, value, want string }{
		{"ADMIN_DATABASE_URL", "", "ADMIN_DATABASE_URL"},
		{"JWKS_URL", "", "JWKS_URL"},
		{"JWKS_URL", "jwks.json", "JWKS_URL"},
		{"JWT_ISSUER", "", "JWT_ISSUER"},
		{"JWT_ISSUER", "identity", "JWT_ISSUER"},
		{"JWKS_STALE_IF_ERROR", "9m", "JWKS_STALE_IF_ERROR"},
		{"STEP_UP_MAX_AGE", "0s", "STEP_UP_MAX_AGE"},
		{"STAFF_REQUIRE_TOTP", "maybe", "StaffRequireTOTP"},
		{"ADJUST_APPROVAL_THRESHOLD", "0", "ADJUST_APPROVAL_THRESHOLD"},
		{"DB_MAX_CONNS", "0", "DB_MAX_CONNS"},
		{"STAFF_WRITES_PER_MINUTE", "0", "STAFF_WRITES_PER_MINUTE"},
		{"STAFF_WRITE_BURST", "0", "STAFF_WRITE_BURST"},
		{"STAFF_READS_PER_MINUTE", "-1", "STAFF_READS_PER_MINUTE"},
		{"DELETION_GRACE_DAYS", "0", "DELETION_GRACE_DAYS"},
		{"DELETION_GRACE_DAYS", "366", "DELETION_GRACE_DAYS"},
		{"CREATOR_LAUNCH_DAY", "", "CREATOR_LAUNCH_DAY"},
		{"IDENTITY_URL", "identity", "IDENTITY_URL"},
		{"IDENTITY_SECRET", "short", "IDENTITY_SECRET"},
		{"PAYOUT_MINIMUM_LAK", "0", "PAYOUT_MINIMUM_LAK"},
		{"PAYOUT_DELETION_MINIMUM_LAK", "200000", "PAYOUT_DELETION_MINIMUM_LAK"},
		{"PAYOUT_CARRY_MONTHS", "0", "PAYOUT_CARRY_MONTHS"},
		{"PAYOUT_BUILD_DAY", "29", "PAYOUT_BUILD_DAY"},
	} {
		setAdmin(t)
		t.Setenv(tc.key, tc.value)
		if _, err := config.LoadAdmin(); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s=%q: err = %v", tc.key, tc.value, err)
		}
	}
}
