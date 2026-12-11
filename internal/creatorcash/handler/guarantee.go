package handler

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/auth"
	"github.com/paperplanehq/tripbuddy-points-service/internal/creatorcash"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
)

// Guarantees is what the guarantee routes need from creatorcash.GuaranteeReview (intent 0044).
type Guarantees interface {
	Creators(ctx context.Context) (creatorcash.GuaranteeSummary, error)
	Month(ctx context.Context, month time.Time) (creatorcash.GuaranteeMonth, error)
	Approve(ctx context.Context, month time.Time, userID string, by creatorcash.Decider) (creatorcash.GuaranteeLine, error)
	Exclude(ctx context.Context, month time.Time, userID string, by creatorcash.Decider, reason string) (creatorcash.GuaranteeLine, error)
}

// GuaranteeStaff is the staff guarantee routes: reads with bp.read, decisions with bp.approve and a
// fresh sign-in (mounted in internal/server/staff).
type GuaranteeStaff struct {
	Guarantees Guarantees
	Log        *slog.Logger
}

type guaranteeLineView struct {
	UserID       string     `json:"user_id"`
	Month        string     `json:"month"`
	Posts        int64      `json:"posts"`
	EarnedLAK    int64      `json:"earned_lak"`
	GuaranteeLAK int64      `json:"guarantee_lak"`
	TopupLAK     *int64     `json:"topup_lak"`
	Outcome      string     `json:"outcome"`
	DecidedBy    *string    `json:"decided_by"`
	DecidedAt    *time.Time `json:"decided_at"`
	Reason       *string    `json:"reason"`
	EntryID      *int64     `json:"entry_id"`
}

func guaranteeLineOf(l creatorcash.GuaranteeLine) guaranteeLineView {
	v := guaranteeLineView{UserID: l.UserID, Month: l.Month.Format("2006-01"), Posts: l.Posts, EarnedLAK: l.EarnedLAK,
		GuaranteeLAK: l.GuaranteeLAK, Outcome: l.Outcome, DecidedAt: l.DecidedAt, EntryID: l.EntryID}
	if l.TopupLAK > 0 {
		v.TopupLAK = new(l.TopupLAK)
	}
	if l.DecidedBy != "" {
		v.DecidedBy = new(l.DecidedBy)
	}
	if l.Reason != "" {
		v.Reason = new(l.Reason)
	}
	return v
}

type guaranteeTotalsView struct {
	ApprovedCount    int   `json:"approved_count"`
	ApprovedLAK      int64 `json:"approved_lak"`
	PendingCount     int   `json:"pending_count"`
	PendingLAK       int64 `json:"pending_lak"`
	MaxApprovedLines int   `json:"max_approved_lines"`
	MonthCapLAK      int64 `json:"month_cap_lak"`
}

type guaranteeMonthView struct {
	Month    string              `json:"month"`
	SwitchOn bool                `json:"switch_on"`
	Lines    []guaranteeLineView `json:"lines"`
	Totals   guaranteeTotalsView `json:"totals"`
}

type guaranteeMonthOutcome struct {
	Month    string  `json:"month"`
	Outcome  *string `json:"outcome"`
	TopupLAK *int64  `json:"topup_lak"`
}

type guaranteeCreatorView struct {
	UserID          string                  `json:"user_id"`
	FoundingFrom    *string                 `json:"founding_from"`
	FoundingUntil   *string                 `json:"founding_until"`
	GuaranteeMonths []string                `json:"guarantee_months"`
	Months          []guaranteeMonthOutcome `json:"months"`
	ApprovedCount   int                     `json:"approved_count"`
}

type guaranteeSummaryView struct {
	Creators         []guaranteeCreatorView `json:"creators"`
	ApprovedCreators int                    `json:"approved_creators"`
	MaxCreators      int                    `json:"max_creators"`
	ApprovedLAK      int64                  `json:"approved_lak"`
}

func dateOrNil(t *time.Time) *string {
	if t == nil {
		return nil
	}
	return new(t.Format(time.DateOnly))
}

// Creators is GET /api/v1/admin/guarantee/creators (bp.read, req. 3).
func (h GuaranteeStaff) Creators(w http.ResponseWriter, r *http.Request) {
	s, err := h.Guarantees.Creators(r.Context())
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	v := guaranteeSummaryView{Creators: make([]guaranteeCreatorView, 0, len(s.Creators)), ApprovedCreators: s.ApprovedCreators,
		MaxCreators: creatorcash.GuaranteeMaxCreators, ApprovedLAK: s.ApprovedLAK}
	for _, c := range s.Creators {
		cv := guaranteeCreatorView{UserID: c.UserID, FoundingFrom: dateOrNil(c.From), FoundingUntil: dateOrNil(c.Until),
			GuaranteeMonths: make([]string, 0, len(c.GuaranteeMonths)), Months: make([]guaranteeMonthOutcome, 0, len(c.Months)),
			ApprovedCount: c.ApprovedCount}
		for _, m := range c.GuaranteeMonths {
			cv.GuaranteeMonths = append(cv.GuaranteeMonths, m.Format("2006-01"))
		}
		for _, m := range c.Months {
			mo := guaranteeMonthOutcome{Month: m.Month.Format("2006-01")}
			if m.Line != nil {
				mo.Outcome = new(m.Line.Outcome)
				if m.Line.TopupLAK > 0 {
					mo.TopupLAK = new(m.Line.TopupLAK)
				}
			}
			cv.Months = append(cv.Months, mo)
		}
		v.Creators = append(v.Creators, cv)
	}
	httpx.WriteSuccess(w, r, http.StatusOK, v, "Founding Creator guarantee retrieved successfully")
}

// Month is GET /api/v1/admin/guarantee/{month} (bp.read, req. 12).
func (h GuaranteeStaff) Month(w http.ResponseWriter, r *http.Request) {
	m, err := creatorcash.ParseMonth(chi.URLParam(r, "month"))
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	g, err := h.Guarantees.Month(r.Context(), m)
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	v := guaranteeMonthView{Month: g.Month.Format("2006-01"), SwitchOn: g.SwitchOn, Lines: make([]guaranteeLineView, 0, len(g.Lines)),
		Totals: guaranteeTotalsView{ApprovedCount: g.Totals.ApprovedCount, ApprovedLAK: g.Totals.ApprovedLAK, PendingCount: g.Totals.PendingCount,
			PendingLAK: g.Totals.PendingLAK, MaxApprovedLines: creatorcash.GuaranteeMaxCreators, MonthCapLAK: creatorcash.GuaranteeMonthCapLAK}}
	for _, l := range g.Lines {
		v.Lines = append(v.Lines, guaranteeLineOf(l))
	}
	httpx.WriteSuccess(w, r, http.StatusOK, v, "Founding Creator guarantee month retrieved successfully")
}

// Approve is POST /api/v1/admin/guarantee/{month}/lines/{user_id}/approve (bp.approve, step-up, req. 9).
func (h GuaranteeStaff) Approve(w http.ResponseWriter, r *http.Request) {
	m, userID, ok := h.line(w, r)
	if !ok {
		return
	}
	staff := auth.Staff(r.Context())
	l, err := h.Guarantees.Approve(r.Context(), m, userID, creatorcash.Decider{Subject: staff.Subject, AppUser: staff.AppUser})
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, guaranteeLineOf(l), "Founding Creator top-up approved")
}

// Exclude is POST /api/v1/admin/guarantee/{month}/lines/{user_id}/exclude (bp.approve, step-up, req. 10).
func (h GuaranteeStaff) Exclude(w http.ResponseWriter, r *http.Request) {
	m, userID, ok := h.line(w, r)
	if !ok {
		return
	}
	var b struct {
		Reason string `json:"reason"`
	}
	if !httpx.Decode(w, r, h.Log, &b) {
		return
	}
	staff := auth.Staff(r.Context())
	l, err := h.Guarantees.Exclude(r.Context(), m, userID, creatorcash.Decider{Subject: staff.Subject, AppUser: staff.AppUser}, b.Reason)
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, guaranteeLineOf(l), "Founding Creator guarantee line excluded")
}

// line reads the month and the (possibly escaped) user_id of a line route.
func (h GuaranteeStaff) line(w http.ResponseWriter, r *http.Request) (time.Time, string, bool) {
	m, err := creatorcash.ParseMonth(chi.URLParam(r, "month"))
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return time.Time{}, "", false
	}
	userID, err := url.PathUnescape(chi.URLParam(r, "user_id"))
	if err != nil || userID == "" {
		httpx.Fail(w, r, h.Log, apperr.Validation("user_id is not a valid path segment"))
		return time.Time{}, "", false
	}
	return m, userID, true
}
