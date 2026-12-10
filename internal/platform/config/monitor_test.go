package config_test

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/monitor"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/config"
)

const botToken = "999:BOT-SECRET-TOKEN" //nolint:gosec // G101: fake token

func setTelegramEnv(t *testing.T) {
	t.Helper()
	for k, v := range map[string]string{ //nolint:gosec // G101: fake credentials
		"MONITOR_SINK": "telegram", "TELEGRAM_BOT_TOKEN": botToken, "TELEGRAM_ONCALL_CHAT_ID": "-1001",
		"TELEGRAM_P2_CHAT_ID": "-1002", "ONCALL_PHONES": "2055550001,+8562055550002", "TELBIZ_CLIENT_ID": "client",
		"TELBIZ_SECRET": "telbiz-secret-value", "RUNBOOK_URL": "https://runbook.example/monitor",
		"TELEGRAM_API_URL": "http://tg", "TELBIZ_API_URL": "http://telbiz", "MONITOR_INTERVAL": "20ms",
	} {
		t.Setenv(k, v)
	}
}

// unsetMonitorEnv clears what LoadMonitor reads; GitHub Actions sets GITHUB_REPOSITORY in CI.
func unsetMonitorEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{"MONITOR_INTERVAL", "ACK_TIMEOUT", "TELEGRAM_API_URL", "TELBIZ_API_URL", "LOG_LEVEL",
		"TELEGRAM_BOT_TOKEN", "TELEGRAM_ONCALL_CHAT_ID", "TELEGRAM_P2_CHAT_ID", "ONCALL_PHONES", "TELBIZ_CLIENT_ID", "TELBIZ_SECRET", "RUNBOOK_URL",
		"GITHUB_DISPATCH_TOKEN", "GITHUB_REPOSITORY", "GITHUB_API_URL"} {
		t.Setenv(k, "")
		os.Unsetenv(k) //nolint:errcheck // t.Setenv restores it
	}
}

func TestLoadMonitor(t *testing.T) {
	unsetMonitorEnv(t)
	t.Setenv("DATABASE_URL", "postgres://x")
	t.Setenv("MONITOR_SINK", "log")
	cfg, err := config.LoadMonitor()
	if err != nil || cfg.Sink != config.SinkLog || cfg.Interval != 5*time.Minute || cfg.AckTimeout != 15*time.Minute ||
		cfg.TelegramAPIURL != "https://api.telegram.org" || cfg.TelbizAPIURL != "https://api.telbiz.la" ||
		cfg.Dispatches() || cfg.GitHubAPIURL != "https://api.github.com" {
		t.Fatalf("log sink without credentials: %+v %v", cfg, err)
	}

	// Band-breach dispatch: both settings or neither; the repository is owner/name.
	t.Setenv("GITHUB_REPOSITORY", "paperplanehq/tripbuddy-points-service")
	if _, err := config.LoadMonitor(); err == nil || !strings.Contains(err.Error(), "set together") {
		t.Errorf("repository without token: %v", err)
	}
	t.Setenv("GITHUB_DISPATCH_TOKEN", "ghp_secret-dispatch-token")
	if cfg, err := config.LoadMonitor(); err != nil || !cfg.Dispatches() {
		t.Errorf("dispatch config: %v %v", cfg.Dispatches(), err)
	}
	t.Setenv("GITHUB_REPOSITORY", "not a repo")
	if _, err := config.LoadMonitor(); err == nil || !strings.Contains(err.Error(), "owner/name") || strings.Contains(err.Error(), "ghp_secret") {
		t.Errorf("bad repository: %v", err)
	}
	t.Setenv("GITHUB_REPOSITORY", "")
	if _, err := config.LoadMonitor(); err == nil || !strings.Contains(err.Error(), "set together") {
		t.Errorf("token without repository: %v", err)
	}
	t.Setenv("GITHUB_DISPATCH_TOKEN", "")

	// The default sink is telegram, and it refuses to start without its settings.
	t.Setenv("MONITOR_SINK", "")
	os.Unsetenv("MONITOR_SINK") //nolint:errcheck // t.Setenv restores it
	_, err = config.LoadMonitor()
	for _, name := range []string{"TELEGRAM_BOT_TOKEN", "TELEGRAM_ONCALL_CHAT_ID", "TELEGRAM_P2_CHAT_ID", "ONCALL_PHONES", "TELBIZ_CLIENT_ID", "TELBIZ_SECRET", "RUNBOOK_URL"} {
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("telegram sink without %s: %v", name, err)
		}
	}

	setTelegramEnv(t)
	t.Setenv("ONCALL_PHONES", "2055550001,12345")
	_, err = config.LoadMonitor()
	if err == nil || !strings.Contains(err.Error(), "ONCALL_PHONES entry 2") || strings.Contains(err.Error(), "12345") ||
		strings.Contains(err.Error(), "BOT-SECRET") || strings.Contains(err.Error(), "telbiz-secret") {
		t.Errorf("bad phone: %v", err)
	}
	t.Setenv("ONCALL_PHONES", "2055550001, +856 20 5555 0002")
	if cfg, err := config.LoadMonitor(); err != nil || len(cfg.OncallPhones) != 2 || cfg.OncallChatID != -1001 {
		t.Errorf("valid telegram config: %+v %v", cfg, err)
	}

	for env, want := range map[string]string{
		"MONITOR_SINK=slack":    "MONITOR_SINK must be",
		"MONITOR_INTERVAL=0s":   "MONITOR_INTERVAL must be positive",
		"ACK_TIMEOUT=-1m":       "ACK_TIMEOUT must be positive",
		"MONITOR_INTERVAL=soon": "Interval",
		"DATABASE_URL=":         "DATABASE_URL",
	} {
		k, v, _ := strings.Cut(env, "=")
		t.Run(env, func(t *testing.T) {
			t.Setenv(k, v)
			if _, err := config.LoadMonitor(); err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("%s: %v", env, err)
			}
		})
	}
}

// TestMonitorApprovalThresholdMatchesAdmin: cmd/monitor flags what cmd/admin let through without a
// second person, so both read ADJUST_APPROVAL_THRESHOLD with the same default and the same check.
func TestMonitorApprovalThresholdMatchesAdmin(t *testing.T) {
	setAdmin(t)
	unsetMonitorEnv(t)
	t.Setenv("DATABASE_URL", "postgres://x")
	t.Setenv("MONITOR_SINK", "log")
	for _, v := range []string{"", "2500"} {
		t.Setenv("ADJUST_APPROVAL_THRESHOLD", v)
		admin, err := config.LoadAdmin()
		if err != nil {
			t.Fatal(err)
		}
		mon, err := config.LoadMonitor()
		if err != nil {
			t.Fatal(err)
		}
		if got := mon.Settings().ApprovalThreshold; got != int64(admin.ApprovalThreshold) {
			t.Errorf("ADJUST_APPROVAL_THRESHOLD=%q: monitor %d, staff API %d", v, got, admin.ApprovalThreshold)
		}
	}
	t.Setenv("ADJUST_APPROVAL_THRESHOLD", "0")
	if _, err := config.LoadMonitor(); err == nil || !strings.Contains(err.Error(), "ADJUST_APPROVAL_THRESHOLD must be at least 1") {
		t.Errorf("threshold 0: %v", err)
	}
}

// TestMonitorVoucherBands: the voucher rule bands (intent 0055) default to monitor.DefaultVoucher,
// can be set without a release, and each must be at least 1.
func TestMonitorVoucherBands(t *testing.T) {
	unsetMonitorEnv(t)
	t.Setenv("DATABASE_URL", "postgres://x")
	t.Setenv("MONITOR_SINK", "log")
	names := []string{"MONITOR_VENDOR_SPIKE_FACTOR", "MONITOR_VENDOR_SPIKE_MIN", "MONITOR_VENDOR_DAY_FACTOR",
		"MONITOR_VENDOR_DAY_MIN", "MONITOR_VOUCHER_USER_DAY_MAX"}
	for _, k := range names {
		t.Setenv(k, "")
		os.Unsetenv(k) //nolint:errcheck // t.Setenv restores it
	}
	cfg, err := config.LoadMonitor()
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Settings().VoucherSettings; got != monitor.DefaultVoucher {
		t.Errorf("defaults = %+v, want %+v", got, monitor.DefaultVoucher)
	}
	for i, k := range names {
		t.Setenv(k, strconv.Itoa(10+i))
	}
	cfg, err = config.LoadMonitor()
	if err != nil {
		t.Fatal(err)
	}
	if v := cfg.Settings().VoucherSettings; v.VendorSpikeFactor != 10 || v.VendorSpikeMin != 11 || v.VendorDayFactor != 12 ||
		v.VendorDayMin != 13 || v.VoucherUserDayMax != 14 || v.VendorSpikeHistoryDays != monitor.DefaultVoucher.VendorSpikeHistoryDays {
		t.Errorf("set from env: %+v", v)
	}
	for _, k := range names {
		t.Run(k, func(t *testing.T) {
			t.Setenv(k, "0")
			if _, err := config.LoadMonitor(); err == nil || !strings.Contains(err.Error(), k+" must be at least 1") {
				t.Errorf("%s=0: %v", k, err)
			}
		})
	}
}

func TestLoadReconcile(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://app@localhost/points")
	if c, err := config.LoadReconcile(); err != nil || c.DatabaseURL != "postgres://app@localhost/points" {
		t.Errorf("LoadReconcile = %+v %v", c, err)
	}
	t.Setenv("DATABASE_URL", "")
	if _, err := config.LoadReconcile(); err == nil {
		t.Error("want an error without DATABASE_URL")
	}
}
