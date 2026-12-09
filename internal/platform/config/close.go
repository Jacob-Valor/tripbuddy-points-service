package config

import (
	"fmt"
	"log/slog"
	"time"

	"github.com/caarlos0/env/v11"
)

// Close is the cmd/close configuration (intent 0031): the points_report role (it reads the ledger
// and appends period_closes), the Lao month (CLOSE_MONTH=YYYY-MM; empty means the previous month)
// and CLOSE_VERIFY=true to only verify a stored close.
type Close struct {
	DatabaseURL string     `env:"REPORT_DATABASE_URL,required,notEmpty"`
	MonthRaw    string     `env:"CLOSE_MONTH"`
	Verify      bool       `env:"CLOSE_VERIFY" envDefault:"false"`
	LogLevel    slog.Level `env:"LOG_LEVEL" envDefault:"info"`
	Month       time.Time  `env:"-"`
}

func LoadClose() (Close, error) {
	c, err := env.ParseAs[Close]()
	if err != nil {
		return Close{}, fmt.Errorf("config: %w", err)
	}
	if c.Month, err = parseMonth("CLOSE_MONTH", c.MonthRaw); err != nil {
		return Close{}, err
	}
	return c, nil
}
