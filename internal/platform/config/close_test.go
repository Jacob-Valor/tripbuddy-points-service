package config_test

import (
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/config"
)

func TestLoadClose(t *testing.T) {
	t.Setenv("REPORT_DATABASE_URL", "postgres://points_report@localhost/points")
	t.Setenv("CLOSE_MONTH", "")
	t.Setenv("CLOSE_VERIFY", "")
	c, err := config.LoadClose()
	if err != nil || !c.Month.IsZero() || c.Verify {
		t.Fatalf("default: %+v %v", c, err)
	}
	t.Setenv("CLOSE_MONTH", "2026-11")
	t.Setenv("CLOSE_VERIFY", "true")
	if c, err = config.LoadClose(); err != nil || !c.Month.Equal(time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)) || !c.Verify {
		t.Errorf("month and verify: %+v %v", c, err)
	}
	t.Setenv("CLOSE_MONTH", "11/2026")
	if _, err := config.LoadClose(); err == nil {
		t.Error("CLOSE_MONTH=11/2026 accepted")
	}
	t.Setenv("CLOSE_MONTH", "")
	t.Setenv("REPORT_DATABASE_URL", "")
	if _, err := config.LoadClose(); err == nil {
		t.Error("missing REPORT_DATABASE_URL accepted")
	}
}
