package config

import (
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/caarlos0/env/v11"

	"github.com/paperplanehq/tripbuddy-points-service/internal/clients/github"
	"github.com/paperplanehq/tripbuddy-points-service/internal/clients/telbiz"
	"github.com/paperplanehq/tripbuddy-points-service/internal/monitor"
)

const (
	SinkLog      = "log"
	SinkTelegram = "telegram"
)

// Monitor is the cmd/monitor configuration (spec 0002 §5–10). Secrets (bot token, Telbiz secret) and
// phone numbers never appear in errors or logs.
type Monitor struct {
	DatabaseURL    string        `env:"DATABASE_URL,required,notEmpty"`
	Sink           string        `env:"MONITOR_SINK" envDefault:"telegram"`
	Interval       time.Duration `env:"MONITOR_INTERVAL"`
	AckTimeout     time.Duration `env:"ACK_TIMEOUT"`
	BotToken       string        `env:"TELEGRAM_BOT_TOKEN"`
	OncallChatID   int64         `env:"TELEGRAM_ONCALL_CHAT_ID"`
	P2ChatID       int64         `env:"TELEGRAM_P2_CHAT_ID"`
	OncallPhones   []string      `env:"ONCALL_PHONES" envSeparator:","`
	TelbizClientID string        `env:"TELBIZ_CLIENT_ID"`
	TelbizSecret   string        `env:"TELBIZ_SECRET"`
	RunbookURL     string        `env:"RUNBOOK_URL"`
	TelegramAPIURL string        `env:"TELEGRAM_API_URL" envDefault:"https://api.telegram.org"`
	TelbizAPIURL   string        `env:"TELBIZ_API_URL" envDefault:"https://api.telbiz.la"`
	LogLevel       slog.Level    `env:"LOG_LEVEL" envDefault:"info"`
	// Band-breach loop: with both set, every newly opened alert is sent as a repository_dispatch
	// (band-breach.yml writes the draft intent). Both unset: no dispatch (dev, log sink).
	GitHubDispatchToken string `env:"GITHUB_DISPATCH_TOKEN"`
	GitHubRepository    string `env:"GITHUB_REPOSITORY"`
	GitHubAPIURL        string `env:"GITHUB_API_URL" envDefault:"https://api.github.com"`
	// ApprovalThreshold is the staff API's second-approver threshold (LoadAdmin): the
	// unapproved_admin_change rule must flag exactly what the staff API lets through without one.
	ApprovalThreshold int `env:"ADJUST_APPROVAL_THRESHOLD"`
	// Voucher rule bands (intent 0055, Spec App. A: settings change without an app release); each
	// defaults to monitor.DefaultVoucher and must be at least 1.
	VendorSpikeFactor int `env:"MONITOR_VENDOR_SPIKE_FACTOR"`
	VendorSpikeMin    int `env:"MONITOR_VENDOR_SPIKE_MIN"`
	VendorDayFactor   int `env:"MONITOR_VENDOR_DAY_FACTOR"`
	VendorDayMin      int `env:"MONITOR_VENDOR_DAY_MIN"`
	VoucherUserDayMax int `env:"MONITOR_VOUCHER_USER_DAY_MAX"`
}

func (c Monitor) Dispatches() bool {
	return c.GitHubDispatchToken != "" && c.GitHubRepository != ""
}

func (c Monitor) Settings() monitor.Settings {
	s := monitor.Default
	s.Interval, s.AckTimeout, s.ApprovalThreshold = c.Interval, c.AckTimeout, int64(c.ApprovalThreshold)
	s.VendorSpikeFactor, s.VendorSpikeMin = int64(c.VendorSpikeFactor), int64(c.VendorSpikeMin)
	s.VendorDayFactor, s.VendorDayMin = int64(c.VendorDayFactor), int64(c.VendorDayMin)
	s.VoucherUserDayMax = int64(c.VoucherUserDayMax)
	return s
}

// LoadMonitor reads and validates Monitor from the environment. MONITOR_INTERVAL, ACK_TIMEOUT and
// ADJUST_APPROVAL_THRESHOLD and the MONITOR_VENDOR_* / MONITOR_VOUCHER_* bands default to
// monitor.Default; the envDefault URLs on Monitor are the one
// definition of the third-party base URLs.
func LoadMonitor() (Monitor, error) {
	v := monitor.Default.VoucherSettings
	c := Monitor{Interval: monitor.Default.Interval, AckTimeout: monitor.Default.AckTimeout,
		ApprovalThreshold: int(monitor.Default.ApprovalThreshold),
		VendorSpikeFactor: int(v.VendorSpikeFactor), VendorSpikeMin: int(v.VendorSpikeMin),
		VendorDayFactor: int(v.VendorDayFactor), VendorDayMin: int(v.VendorDayMin), VoucherUserDayMax: int(v.VoucherUserDayMax)}
	if err := env.Parse(&c); err != nil {
		return Monitor{}, fmt.Errorf("config: %w", err)
	}
	if err := c.validate(); err != nil {
		return Monitor{}, fmt.Errorf("config: %w", err)
	}
	return c, nil
}

func (c Monitor) validate() error {
	var errs []error
	if c.Interval <= 0 {
		errs = append(errs, errors.New("MONITOR_INTERVAL must be positive"))
	}
	if c.AckTimeout <= 0 {
		errs = append(errs, errors.New("ACK_TIMEOUT must be positive"))
	}
	if c.ApprovalThreshold < 1 {
		errs = append(errs, errors.New("ADJUST_APPROVAL_THRESHOLD must be at least 1"))
	}
	for _, b := range []struct {
		name  string
		value int
	}{
		{"MONITOR_VENDOR_SPIKE_FACTOR", c.VendorSpikeFactor}, {"MONITOR_VENDOR_SPIKE_MIN", c.VendorSpikeMin},
		{"MONITOR_VENDOR_DAY_FACTOR", c.VendorDayFactor}, {"MONITOR_VENDOR_DAY_MIN", c.VendorDayMin},
		{"MONITOR_VOUCHER_USER_DAY_MAX", c.VoucherUserDayMax},
	} {
		if b.value < 1 {
			errs = append(errs, fmt.Errorf("%s must be at least 1", b.name))
		}
	}
	switch c.Sink {
	case SinkLog:
	case SinkTelegram:
		for name, missing := range map[string]bool{
			"TELEGRAM_BOT_TOKEN":      c.BotToken == "",
			"TELEGRAM_ONCALL_CHAT_ID": c.OncallChatID == 0,
			"TELEGRAM_P2_CHAT_ID":     c.P2ChatID == 0,
			"ONCALL_PHONES":           len(c.OncallPhones) == 0,
			"TELBIZ_CLIENT_ID":        c.TelbizClientID == "",
			"TELBIZ_SECRET":           c.TelbizSecret == "",
			"RUNBOOK_URL":             c.RunbookURL == "",
		} {
			if missing {
				errs = append(errs, fmt.Errorf("%s is required with MONITOR_SINK=telegram", name))
			}
		}
		for i, p := range c.OncallPhones {
			if _, err := telbiz.NormalisePhone(p); err != nil {
				errs = append(errs, fmt.Errorf("ONCALL_PHONES entry %d is not a Lao mobile number", i+1))
			}
		}
	default:
		errs = append(errs, fmt.Errorf("MONITOR_SINK must be %q or %q", SinkLog, SinkTelegram))
	}
	switch {
	case (c.GitHubDispatchToken == "") != (c.GitHubRepository == ""):
		errs = append(errs, errors.New("GITHUB_DISPATCH_TOKEN and GITHUB_REPOSITORY are set together or not at all"))
	case c.GitHubRepository != "" && !github.ValidRepository(c.GitHubRepository):
		errs = append(errs, errors.New("GITHUB_REPOSITORY must be owner/name"))
	}
	return errors.Join(errs...)
}
