package config_test

import (
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/config"
)

// TestLoadGuarantee: the month defaults to empty (the previous Lao month); CREATOR_LAUNCH_DAY and
// DATABASE_URL are required; a malformed month or launch day is refused.
func TestLoadGuarantee(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://points_app@localhost/points")
	t.Setenv("GUARANTEE_MONTH", "")
	t.Setenv("CREATOR_LAUNCH_DAY", "2026-12-17")
	c, err := config.LoadGuarantee()
	if err != nil || !c.Month.IsZero() || !c.LaunchDay.Equal(time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("default: %+v %v", c, err)
	}
	t.Setenv("GUARANTEE_MONTH", "2027-01")
	if c, err = config.LoadGuarantee(); err != nil || !c.Month.Equal(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("month: %+v %v", c, err)
	}
	for name, env := range map[string][2]string{
		"no launch day":  {"CREATOR_LAUNCH_DAY", ""},
		"bad launch day": {"CREATOR_LAUNCH_DAY", "17/12/2026"},
		"bad month":      {"GUARANTEE_MONTH", "01/2027"},
		"no database":    {"DATABASE_URL", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(env[0], env[1])
			if _, err := config.LoadGuarantee(); err == nil {
				t.Errorf("%s=%q accepted", env[0], env[1])
			}
		})
	}
}
