package config

import (
	"fmt"
	"log/slog"
	"time"

	"github.com/caarlos0/env/v11"
)

// Guarantee is the cmd/guarantee configuration (intent 0044 Part 2): the points_app role, the Lao
// month (GUARANTEE_MONTH=YYYY-MM; empty means the previous month) and CREATOR_LAUNCH_DAY (required).
type Guarantee struct {
	DatabaseURL string     `env:"DATABASE_URL,required,notEmpty"`
	MonthRaw    string     `env:"GUARANTEE_MONTH"`
	LogLevel    slog.Level `env:"LOG_LEVEL" envDefault:"info"`
	Month       time.Time  `env:"-"`
	LaunchDay   time.Time  `env:"-"`
}

func LoadGuarantee() (Guarantee, error) {
	c, err := env.ParseAs[Guarantee]()
	if err != nil {
		return Guarantee{}, fmt.Errorf("config: %w", err)
	}
	if c.LaunchDay, err = LaunchDay(); err != nil {
		return Guarantee{}, fmt.Errorf("config: %w", err)
	}
	if c.Month, err = parseMonth("GUARANTEE_MONTH", c.MonthRaw); err != nil {
		return Guarantee{}, err
	}
	return c, nil
}
