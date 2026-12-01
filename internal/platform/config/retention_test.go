package config_test

import (
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/config"
)

func TestLoadRetention(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://points_app@localhost/points")
	t.Setenv("INBOUND_PAYLOAD_RETENTION", "")
	c, err := config.LoadRetention()
	if err != nil || c.PayloadRetention != 90*24*time.Hour {
		t.Fatalf("default: %+v %v", c, err)
	}
	t.Setenv("INBOUND_PAYLOAD_RETENTION", "720h")
	if c, err = config.LoadRetention(); err != nil || c.PayloadRetention != 30*24*time.Hour {
		t.Errorf("720h: %+v %v", c, err)
	}
	for _, bad := range []string{"0s", "-1h", "90d"} {
		t.Setenv("INBOUND_PAYLOAD_RETENTION", bad)
		if _, err := config.LoadRetention(); err == nil {
			t.Errorf("INBOUND_PAYLOAD_RETENTION=%s accepted", bad)
		}
	}
	t.Setenv("INBOUND_PAYLOAD_RETENTION", "")
	t.Setenv("DATABASE_URL", "")
	if _, err := config.LoadRetention(); err == nil {
		t.Error("missing DATABASE_URL accepted")
	}
}
