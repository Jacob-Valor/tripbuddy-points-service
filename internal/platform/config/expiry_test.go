package config_test

import (
	"testing"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/config"
)

func TestLoadExpiry(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://points_app@localhost/points")
	for _, k := range []string{"EXPIRY_APPLY", "EXPIRY_INACTIVE_MONTHS", "EXPIRY_MAX_USERS"} {
		t.Setenv(k, "")
	}
	c, err := config.LoadExpiry()
	if err != nil || c.Apply || c.Months != 12 || c.MaxUsers != 5000 {
		t.Fatalf("default: %+v %v (want a dry run, 12 months, 5000 users)", c, err)
	}
	t.Setenv("EXPIRY_APPLY", "true")
	if c, err = config.LoadExpiry(); err != nil || !c.Apply {
		t.Errorf("EXPIRY_APPLY=true: %+v %v", c, err)
	}
	for k, bad := range map[string]string{"EXPIRY_APPLY": "yes please", "EXPIRY_INACTIVE_MONTHS": "0", "EXPIRY_MAX_USERS": "-1"} {
		t.Setenv(k, bad)
		if _, err := config.LoadExpiry(); err == nil {
			t.Errorf("%s=%s accepted", k, bad)
		}
		t.Setenv(k, "")
	}
	t.Setenv("EXPIRY_INACTIVE_MONTHS", "121")
	if _, err := config.LoadExpiry(); err == nil {
		t.Error("EXPIRY_INACTIVE_MONTHS=121 accepted")
	}
	t.Setenv("EXPIRY_INACTIVE_MONTHS", "")
	t.Setenv("DATABASE_URL", "")
	if _, err := config.LoadExpiry(); err == nil {
		t.Error("missing DATABASE_URL accepted")
	}
}
