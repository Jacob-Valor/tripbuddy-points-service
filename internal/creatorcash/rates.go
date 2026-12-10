package creatorcash

import (
	"errors"
	"fmt"
	"math/big"
	"regexp"
)

// Rate is LAK per view or click in ten-thousandths of a LAK: the numeric(12,4) the rate columns
// store, held as an exact integer (5.0000 LAK is 50000).
type Rate int64

// RateScale is one LAK in Rate units.
const RateScale = 10_000

// maxRate is the largest numeric(12,4): 99,999,999.9999 LAK.
const maxRate = Rate(999_999_999_999)

// String is the numeric(12,4) text of r, e.g. "1.2500".
func (r Rate) String() string {
	return fmt.Sprintf("%d.%04d", int64(r)/RateScale, int64(r)%RateScale)
}

// ParseRate reads a stored numeric(12,4) (as Postgres prints it) back into a Rate.
func ParseRate(s string) (Rate, error) {
	r, err := decimal(s, 1)
	if err != nil {
		return 0, fmt.Errorf("rate %q: %w", s, err)
	}
	return r, nil
}

// Amount is floor(quantity × rate) in whole LAK (req. 6, 14): the post_day CHECK computes the same.
func Amount(quantity int64, r Rate) int64 {
	return quantity * int64(r) / RateScale
}

// RateSettings are the raw values of req. 11 as cmd/* reads them from the environment:
// CREATOR_REEL_RATE_LAK_PER_1000, CREATOR_REEL_FLOOR_LAK_PER_1000, CREATOR_PHOTO_RATE_LAK,
// CREATOR_PHOTO_FLOOR_LAK and CREATOR_MONTHLY_CAP_LAK.
type RateSettings struct {
	ReelRatePer1000  string
	ReelFloorPer1000 string
	PhotoRate        string
	PhotoFloor       string
	MonthlyCap       int64
}

// Rates are the checked settings, per unit.
type Rates struct {
	Reel, ReelFloor, Photo, PhotoFloor Rate
	Cap                                int64
}

var decimalText = regexp.MustCompile(`^[0-9]{1,15}(\.[0-9]{1,15})?$`)

// decimal reads a plain decimal, divides it by per (1 or 1000) and returns it in Rate units; it
// refuses a value that needs more than 4 decimals per unit or does not fit numeric(12,4).
func decimal(s string, per int64) (Rate, error) {
	if !decimalText.MatchString(s) {
		return 0, errors.New("must be a plain decimal number")
	}
	v, ok := new(big.Rat).SetString(s)
	if !ok {
		return 0, errors.New("must be a plain decimal number")
	}
	v.Mul(v, big.NewRat(RateScale, per))
	if !v.IsInt() {
		return 0, errors.New("needs more than 4 decimals per unit (numeric(12,4))")
	}
	if !v.Num().IsInt64() || Rate(v.Num().Int64()) > maxRate {
		return 0, errors.New("is too large for numeric(12,4)")
	}
	return Rate(v.Num().Int64()), nil
}

// NewRates is the one config check cmd/api, cmd/admin and cmd/creatorclose run before they start
// (req. 11): rates > 0, floors not above their rate, at most 4 decimals per unit, one floor ratio
// for both metrics, and a cap > 0.
func NewRates(s RateSettings) (Rates, error) {
	var r Rates
	var errs []error
	read := func(dst *Rate, name, raw string, per int64) {
		v, err := decimal(raw, per)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s %q %w", name, raw, err))
		}
		*dst = v
	}
	read(&r.Reel, "CREATOR_REEL_RATE_LAK_PER_1000", s.ReelRatePer1000, 1000)
	read(&r.ReelFloor, "CREATOR_REEL_FLOOR_LAK_PER_1000", s.ReelFloorPer1000, 1000)
	read(&r.Photo, "CREATOR_PHOTO_RATE_LAK", s.PhotoRate, 1)
	read(&r.PhotoFloor, "CREATOR_PHOTO_FLOOR_LAK", s.PhotoFloor, 1)
	if len(errs) > 0 {
		return Rates{}, errors.Join(errs...)
	}
	if r.Reel <= 0 {
		errs = append(errs, errors.New("CREATOR_REEL_RATE_LAK_PER_1000 must be > 0"))
	}
	if r.Photo <= 0 {
		errs = append(errs, errors.New("CREATOR_PHOTO_RATE_LAK must be > 0"))
	}
	if r.ReelFloor > r.Reel {
		errs = append(errs, errors.New("CREATOR_REEL_FLOOR_LAK_PER_1000 must not be above CREATOR_REEL_RATE_LAK_PER_1000"))
	}
	if r.PhotoFloor > r.Photo {
		errs = append(errs, errors.New("CREATOR_PHOTO_FLOOR_LAK must not be above CREATOR_PHOTO_RATE_LAK"))
	}
	if s.MonthlyCap <= 0 {
		errs = append(errs, errors.New("CREATOR_MONTHLY_CAP_LAK must be > 0"))
	}
	if len(errs) == 0 && r.Reel > 0 && r.Photo > 0 {
		reel := new(big.Int).Mul(big.NewInt(int64(r.ReelFloor)), big.NewInt(int64(r.Photo)))
		photo := new(big.Int).Mul(big.NewInt(int64(r.PhotoFloor)), big.NewInt(int64(r.Reel)))
		if reel.Cmp(photo) != 0 {
			errs = append(errs, fmt.Errorf("the reel floor-to-rate ratio %s/%s differs from the photo one %s/%s: rates drop equally (Business:244)",
				r.ReelFloor, r.Reel, r.PhotoFloor, r.Photo))
		}
	}
	if len(errs) > 0 {
		return Rates{}, errors.Join(errs...)
	}
	r.Cap = s.MonthlyCap
	return r, nil
}

// For is the rate per unit of metric.
func (r Rates) For(metric string) Rate {
	if metric == MetricPhoto {
		return r.Photo
	}
	return r.Reel
}

// FloorRatio is floor ÷ rate as a reduced fraction, the same for both metrics (NewRates).
func (r Rates) FloorRatio() (num, den int64) {
	return reduce(int64(r.ReelFloor), int64(r.Reel))
}

func reduce(num, den int64) (int64, int64) {
	g := new(big.Int).GCD(nil, nil, big.NewInt(num), big.NewInt(den)).Int64()
	if g == 0 {
		return num, den
	}
	return num / g, den / g
}
