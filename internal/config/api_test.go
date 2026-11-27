package config_test

import (
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/config"
)

const (
	jwtSecret    = "jwt-secret-0123456789abcdef0123456789"
	eventsSecret = "events-secret-0123456789abcdef012345"
	adminSecret  = "admin-secret-0123456789abcdef0123456"
)

func setValid(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://app@localhost/points")
	t.Setenv("JWT_SECRET", jwtSecret)
	t.Setenv("EVENTS_SECRET", eventsSecret)
	t.Setenv("ADMIN_SECRET", adminSecret)
	for _, k := range []string{"CREATOR_LAK_PER_POINT", "CREATOR_MIN_CASH_OUT_POINTS", "CREATOR_PAYOUT_DAYS_MIN", "CREATOR_PAYOUT_DAYS_MAX",
		"CREATOR_VIEW_POINTS_PER_1000", "CREATOR_CLICK_POINTS", "CREATOR_MIN_WATCH_SECONDS", "PORT", "LOG_LEVEL", "SHUTDOWN_TIMEOUT", "DB_MAX_CONNS", "MIGRATE_DATABASE_URL", "JWKS_URL"} {
		t.Setenv(k, "")
	}
}

func TestLoadDefaults(t *testing.T) {
	setValid(t)
	c, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.Port != 8080 || c.LogLevel != slog.LevelInfo || c.ShutdownTimeout != 10*time.Second || c.DBMaxConns != 10 {
		t.Errorf("defaults = %+v", c)
	}
}

func TestLoadCreatorPointsDefaults(t *testing.T) {
	setValid(t)
	c, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.CreatorLAKPerPoint != 10 || c.CreatorMinCashOutPoints != 5000 || c.CreatorPayoutDaysMin != 1 || c.CreatorPayoutDaysMax != 3 ||
		c.CreatorViewPointsPer1000 != 100 || c.CreatorClickPoints != 2 || c.CreatorMinWatchSeconds != 10 {
		t.Errorf("creator defaults = %+v", c)
	}
}

func TestLoadOverrides(t *testing.T) {
	setValid(t)
	t.Setenv("PORT", "9090")
	t.Setenv("LOG_LEVEL", "debug")
	t.Setenv("SHUTDOWN_TIMEOUT", "3s")
	t.Setenv("DB_MAX_CONNS", "4")
	c, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.Port != 9090 || c.LogLevel != slog.LevelDebug || c.ShutdownTimeout != 3*time.Second || c.DBMaxConns != 4 {
		t.Errorf("config = %+v", c)
	}
}

func TestLoadRejects(t *testing.T) {
	tests := []struct {
		name    string
		key     string
		value   string
		wantErr string
	}{
		{"missing database url", "DATABASE_URL", "", "DATABASE_URL"},
		{"missing jwt secret", "JWT_SECRET", "", "JWT_SECRET"},
		{"missing events secret", "EVENTS_SECRET", "", "EVENTS_SECRET"},
		{"short events secret", "EVENTS_SECRET", strings.Repeat("x", 31), "EVENTS_SECRET must be at least 32"},
		{"placeholder any case", "EVENTS_SECRET", "CHANGE-ME-0123456789abcdef0123456789", "change-me placeholder"},
		{"same secrets", "EVENTS_SECRET", jwtSecret, "must differ"},
		{"missing admin secret", "ADMIN_SECRET", "", "ADMIN_SECRET"},
		{"short admin secret", "ADMIN_SECRET", strings.Repeat("a", 31), "ADMIN_SECRET must be at least 32"},
		{"admin same as jwt", "ADMIN_SECRET", jwtSecret, "ADMIN_SECRET must differ"},
		{"admin same as events", "ADMIN_SECRET", eventsSecret, "ADMIN_SECRET must differ"},
		{"zero max conns", "DB_MAX_CONNS", "0", "DB_MAX_CONNS"},
		{"zero lak per point", "CREATOR_LAK_PER_POINT", "0", "CREATOR_LAK_PER_POINT must be at least 1"},
		{"zero minimum", "CREATOR_MIN_CASH_OUT_POINTS", "0", "CREATOR_MIN_CASH_OUT_POINTS must be at least 1"},
		{"payout days reversed", "CREATOR_PAYOUT_DAYS_MAX", "0", "CREATOR_PAYOUT_DAYS_MAX must be at least"},
		{"bad log level", "LOG_LEVEL", "loud", "LogLevel"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			setValid(t)
			t.Setenv(tc.key, tc.value)
			_, err := config.Load()
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want it to mention %q", err, tc.wantErr)
			}
		})
	}
}

func TestLoadMigrate(t *testing.T) {
	setValid(t)
	url, fellBack, err := config.LoadMigrate()
	if err != nil || url != "postgres://app@localhost/points" || !fellBack {
		t.Errorf("fallback: %q %v %v", url, fellBack, err)
	}

	t.Setenv("MIGRATE_DATABASE_URL", "postgres://owner@localhost/points")
	url, fellBack, err = config.LoadMigrate()
	if err != nil || url != "postgres://owner@localhost/points" || fellBack {
		t.Errorf("owner url: %q %v %v", url, fellBack, err)
	}

	t.Setenv("MIGRATE_DATABASE_URL", "")
	t.Setenv("DATABASE_URL", "")
	if _, _, err := config.LoadMigrate(); err == nil {
		t.Error("want an error with no database url")
	}
}

func TestJWKSURLReplacesJWTSecret(t *testing.T) {
	setValid(t)
	t.Setenv("JWT_SECRET", "")
	t.Setenv("JWKS_URL", "https://api.tripbuddy.la/.well-known/jwks.json")
	c, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.JWKSURL != "https://api.tripbuddy.la/.well-known/jwks.json" {
		t.Errorf("JWKSURL = %q", c.JWKSURL)
	}
}

func TestJWKSURLMustBeAbsolute(t *testing.T) {
	for _, bad := range []string{"jwks.json", "ftp://x/jwks.json", "https://"} {
		setValid(t)
		t.Setenv("JWKS_URL", bad)
		if _, err := config.Load(); err == nil || !strings.Contains(err.Error(), "JWKS_URL") {
			t.Errorf("%q: err = %v", bad, err)
		}
	}
}

// UsesJWKS is the one rule that picks the verifier: with JWKS_URL set, JWT_SECRET is neither
// used nor checked; without it, the secret is required.
func TestUsesJWKSDecidesWhatIsChecked(t *testing.T) {
	setValid(t)
	c, err := config.Load()
	if err != nil || c.UsesJWKS() {
		t.Fatalf("HS256 config: %v %v", c.UsesJWKS(), err)
	}
	t.Setenv("JWKS_URL", "https://api.tripbuddy.la/.well-known/jwks.json")
	t.Setenv("JWT_SECRET", "short")
	if c, err = config.Load(); err != nil || !c.UsesJWKS() {
		t.Errorf("JWKS config with an unused short JWT_SECRET: %v %v", c.UsesJWKS(), err)
	}
}
