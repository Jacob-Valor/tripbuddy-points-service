package config

import (
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/caarlos0/env/v11"
)

// CreatorRates are the creator cash rates, floors and cap (intent 0042 req. 11), read by cmd/api,
// cmd/admin and cmd/creatorclose. The defaults are Business:241-242; the values are open (#5).
// cmd/* checks them with creatorcash.NewRates (the one config check) before it starts.
type CreatorRates struct {
	ReelRatePer1000  string `env:"CREATOR_REEL_RATE_LAK_PER_1000" envDefault:"5000"`
	ReelFloorPer1000 string `env:"CREATOR_REEL_FLOOR_LAK_PER_1000" envDefault:"3000"`
	PhotoRate        string `env:"CREATOR_PHOTO_RATE_LAK" envDefault:"1.25"`
	PhotoFloor       string `env:"CREATOR_PHOTO_FLOOR_LAK" envDefault:"0.75"`
	MonthlyCap       int64  `env:"CREATOR_MONTHLY_CAP_LAK" envDefault:"2000000"`
}

// CreatorClose is the cmd/creatorclose configuration (intent 0042 req. 13): the points_app role,
// the Lao month (CREATOR_CLOSE_MONTH=YYYY-MM; empty means the previous month), the budget X
// (required, no default) and the rates.
type CreatorClose struct {
	DatabaseURL  string     `env:"DATABASE_URL,required,notEmpty"`
	MonthRaw     string     `env:"CREATOR_CLOSE_MONTH"`
	BudgetLAK    int64      `env:"CREATOR_MONTHLY_BUDGET_LAK,required,notEmpty"`
	LogLevel     slog.Level `env:"LOG_LEVEL" envDefault:"info"`
	CreatorRates CreatorRates
	Month        time.Time `env:"-"`
}

func LoadCreatorClose() (CreatorClose, error) {
	c, err := env.ParseAs[CreatorClose]()
	if err != nil {
		return CreatorClose{}, fmt.Errorf("config: %w", err)
	}
	if c.BudgetLAK <= 0 {
		return CreatorClose{}, errors.New("config: CREATOR_MONTHLY_BUDGET_LAK must be whole LAK > 0")
	}
	if c.Month, err = parseMonth("CREATOR_CLOSE_MONTH", c.MonthRaw); err != nil {
		return CreatorClose{}, err
	}
	return c, nil
}
