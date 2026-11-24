package config_test

import (
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/config"
)

func TestLoadReport(t *testing.T) {
	t.Setenv("REPORT_DATABASE_URL", "postgres://points_report@localhost/points")
	t.Setenv("REPORT_MONTH", "")
	c, err := config.LoadReport()
	if err != nil || !c.Month.IsZero() {
		t.Fatalf("default: %+v %v", c, err)
	}
	t.Setenv("REPORT_MONTH", "2026-11")
	if c, err = config.LoadReport(); err != nil || !c.Month.Equal(time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("month: %+v %v", c, err)
	}
	for _, bad := range []string{"2026-13", "11/2026", "2026-11-01"} {
		t.Setenv("REPORT_MONTH", bad)
		if _, err := config.LoadReport(); err == nil {
			t.Errorf("REPORT_MONTH=%q accepted", bad)
		}
	}
	t.Setenv("REPORT_MONTH", "")
	t.Setenv("REPORT_DATABASE_URL", "")
	if _, err := config.LoadReport(); err == nil {
		t.Error("missing REPORT_DATABASE_URL accepted")
	}
}
