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
	if c.MonthRaw != "" {
		if c.Month, err = time.Parse("2006-01", c.MonthRaw); err != nil {
			return Report{}, fmt.Errorf("config: REPORT_MONTH must be YYYY-MM: %w", err)
		}
	}
	return c, nil
}
