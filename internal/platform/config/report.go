package config

import (
	"fmt"
	"log/slog"
	"time"

	"github.com/caarlos0/env/v11"
)

// Report is the cmd/report configuration: the points_report role, and the Lao month to report
// (REPORT_MONTH=YYYY-MM; empty means the previous month).
type Report struct {
	DatabaseURL string     `env:"REPORT_DATABASE_URL,required,notEmpty"`
	MonthRaw    string     `env:"REPORT_MONTH"`
	LogLevel    slog.Level `env:"LOG_LEVEL" envDefault:"info"`
	Month       time.Time  `env:"-"`
}

func LoadReport() (Report, error) {
	c, err := env.ParseAs[Report]()
	if err != nil {
		return Report{}, fmt.Errorf("config: %w", err)
	}
	if c.Month, err = parseMonth("REPORT_MONTH", c.MonthRaw); err != nil {
		return Report{}, err
	}
	return c, nil
}

// parseMonth reads a YYYY-MM setting as the first day of that month (UTC date); empty is zero.
func parseMonth(name, raw string) (time.Time, error) {
	if raw == "" {
		return time.Time{}, nil
	}
	m, err := time.Parse("2006-01", raw)
	if err != nil {
		return time.Time{}, fmt.Errorf("config: %s must be YYYY-MM: %w", name, err)
	}
	return m, nil
}
