package config_test

import (
	"testing"

	"github.com/paperplanehq/tripbuddy-points-service/internal/config"
)

func TestLoadDashboard(t *testing.T) {
	t.Setenv("BACKEND_URL", "https://api.tripbuddy.la")
	for _, k := range []string{"ADMIN_API_BASE", "ENVIRONMENT", "PORT"} {
		t.Setenv(k, "")
	}
	c, err := config.LoadDashboard()
	if err != nil || c.Port != 8082 || c.AdminAPIBase != "/api/v1/admin" || c.Environment != "dev" {
		t.Fatalf("defaults: %+v %v", c, err)
	}
	for k, v := range map[string]string{"BACKEND_URL": "api.tripbuddy.la", "ENVIRONMENT": "staging", "ADMIN_API_BASE": "https://x/api"} {
		t.Run(k, func(t *testing.T) {
			t.Setenv(k, v)
			if _, err := config.LoadDashboard(); err == nil {
				t.Errorf("%s=%q accepted", k, v)
			}
		})
	}
}
