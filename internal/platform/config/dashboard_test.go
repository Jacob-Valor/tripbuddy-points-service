package config_test

import (
	"testing"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/config"
)

func TestLoadDashboard(t *testing.T) {
	t.Setenv("BACKEND_URL", "https://api.tripbuddy.la")
	t.Setenv("IDENTITY_URL", "https://identity.tripbuddy.la")
	for _, k := range []string{"ENVIRONMENT", "PORT", "RUNBOOK_URL", "IDENTITY_INVITE_URL"} {
		t.Setenv(k, "")
	}
	c, err := config.LoadDashboard()
	if err != nil || c.Port != 8082 || c.Environment != "dev" || c.RunbookURL == "" {
		t.Fatalf("defaults: %+v %v", c, err)
	}
	for k, v := range map[string]string{"BACKEND_URL": "api.tripbuddy.la", "IDENTITY_URL": "identity.tripbuddy.la", "ENVIRONMENT": "staging", "IDENTITY_INVITE_URL": "identity.tripbuddy.la/invites"} {
		t.Run(k, func(t *testing.T) {
			t.Setenv(k, v)
			if _, err := config.LoadDashboard(); err == nil {
				t.Errorf("%s=%q accepted", k, v)
			}
		})
	}
	// The invite URL is rendered as an <a href>, so a script scheme must never reach the browser.
	for _, v := range []string{"javascript:alert(1)", "data:text/html,x"} {
		t.Run("IDENTITY_INVITE_URL="+v, func(t *testing.T) {
			t.Setenv("IDENTITY_INVITE_URL", v)
			if _, err := config.LoadDashboard(); err == nil {
				t.Errorf("IDENTITY_INVITE_URL=%q accepted", v)
			}
		})
	}
}
