package config_test

import (
	"testing"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/config"
)

func TestLoadDeletion(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://points_app@localhost/points")
	for _, k := range []string{"DELETION_APPLY", "DELETION_GRACE_DAYS", "DELETION_MAX_USERS"} {
		t.Setenv(k, "")
	}
	c, err := config.LoadDeletion()
	if err != nil || c.Apply || c.GraceDays != 30 || c.MaxUsers != 5000 {
		t.Fatalf("default: %+v %v (want a dry run, 30 days, 5000 users)", c, err)
	}
	for k, bad := range map[string]string{"DELETION_APPLY": "maybe", "DELETION_GRACE_DAYS": "366", "DELETION_MAX_USERS": "0"} {
		t.Setenv(k, bad)
		if _, err := config.LoadDeletion(); err == nil {
			t.Errorf("%s=%s accepted", k, bad)
		}
		t.Setenv(k, "")
	}
}

// EARN_AGE_UNKNOWN defaults to allow until the backend sends user.age_changed for every user
// (ops/age-check.md); refuse (the Spec §3.3 rule) is the only other value.
func TestAgeUnknownSetting(t *testing.T) {
	setValid(t)
	t.Setenv("EARN_AGE_UNKNOWN", "")
	c, err := config.Load()
	if err != nil || c.RefuseUnknownAge() {
		t.Fatalf("default: %+v %v", c.AgeUnknown, err)
	}
	t.Setenv("EARN_AGE_UNKNOWN", "refuse")
	if c, err = config.Load(); err != nil || !c.RefuseUnknownAge() {
		t.Errorf("refuse: %v %v", c.AgeUnknown, err)
	}
	t.Setenv("EARN_AGE_UNKNOWN", "sometimes")
	if _, err := config.Load(); err == nil {
		t.Error("EARN_AGE_UNKNOWN=sometimes accepted")
	}
}
