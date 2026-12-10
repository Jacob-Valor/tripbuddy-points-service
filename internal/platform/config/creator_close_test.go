package config_test

import (
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/config"
)

// TestLoadCreatorClose: the budget is required with no default and must be > 0; the rates default
// to Business:241-242; the month defaults to empty (the previous Lao month).
func TestLoadCreatorClose(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://points_app@localhost/points")
	t.Setenv("CREATOR_CLOSE_MONTH", "")
	t.Setenv("CREATOR_MONTHLY_BUDGET_LAK", "50000000")
	c, err := config.LoadCreatorClose()
	if err != nil || !c.Month.IsZero() || c.BudgetLAK != 50_000_000 {
		t.Fatalf("default: %+v %v", c, err)
	}
	want := config.CreatorRates{ReelRatePer1000: "5000", ReelFloorPer1000: "3000", PhotoRate: "1.25", PhotoFloor: "0.75", MonthlyCap: 2_000_000}
	if c.CreatorRates != want {
		t.Errorf("rates %+v", c.CreatorRates)
	}
	t.Setenv("CREATOR_CLOSE_MONTH", "2027-01")
	if c, err = config.LoadCreatorClose(); err != nil || !c.Month.Equal(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("month: %+v %v", c, err)
	}
	for name, env := range map[string][2]string{
		"no budget":       {"CREATOR_MONTHLY_BUDGET_LAK", ""},
		"zero budget":     {"CREATOR_MONTHLY_BUDGET_LAK", "0"},
		"negative budget": {"CREATOR_MONTHLY_BUDGET_LAK", "-5"},
		"budget decimals": {"CREATOR_MONTHLY_BUDGET_LAK", "1.5"},
		"bad month":       {"CREATOR_CLOSE_MONTH", "01/2027"},
		"no database":     {"DATABASE_URL", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(env[0], env[1])
			if _, err := config.LoadCreatorClose(); err == nil {
				t.Errorf("%s=%q accepted", env[0], env[1])
			}
		})
	}
}
