// Package handler is creator cash's routes (intent 0042 req. 19-20): the creator's own month in
// cmd/api (Bearer JWT, user = sub) and the staff reads in cmd/admin (bp.read, bp.report). LAK only,
// never points.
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

// Months is what the routes need from creatorcash.Months.
type Months interface {
	Creator(ctx context.Context, userID string, month time.Time) (creatorcash.CreatorMonth, error)
	Close(ctx context.Context, month time.Time) (creatorcash.Run, []creatorcash.Line, bool, error)
	Closes(ctx context.Context) ([]creatorcash.Run, error)
	Holds(ctx context.Context, userID string) ([]creatorcash.Hold, error)
}

// Hold states: open until an approved request (intent 0045) decides it.
const (
	HoldOpen    = "open"
	HoldDecided = "decided"
)

// HoldStates is the state vocabulary (the staff contract's HoldState enum).
var HoldStates = []string{HoldOpen, HoldDecided}

type dayView struct {
	PostID    string `json:"post_id"`
	EarnDay   string `json:"earn_day"`
	Metric    string `json:"metric"`
	Quantity  int64  `json:"quantity"`
	Revision  int64  `json:"revision"`
	Outcome   string `json:"outcome"`
	AmountLAK int64  `json:"amount_lak"`
}

type monthView struct {
	Month             string    `json:"month"`
	Closed            bool      `json:"closed"`
	Days              []dayView `json:"days"`
	EstimateLAK       int64     `json:"estimate_lak"`
	EstimateCappedLAK int64     `json:"estimate_capped_lak"`
	FullLAK           *int64    `json:"full_lak"`
	FinalLAK          *int64    `json:"final_lak"`
	HeldLAK           *int64    `json:"held_lak"`
	OverCapLAK        *int64    `json:"over_cap_lak"`
}

func month(m creatorcash.CreatorMonth) monthView {
	v := monthView{Month: m.Month.Format("2006-01"), Closed: m.Closed, Days: make([]dayView, 0, len(m.Days)),
		EstimateLAK: m.Estimate, EstimateCappedLAK: m.EstimateCapped}
	for _, d := range m.Days {
		v.Days = append(v.Days, dayView{PostID: d.PostID, EarnDay: d.EarnDay.Format(time.DateOnly), Metric: d.Metric, Quantity: d.Quantity,
			Revision: d.Revision, Outcome: d.Outcome, AmountLAK: d.AmountLAK})
	}
	if l := m.Line; l != nil {
		v.FullLAK, v.FinalLAK, v.HeldLAK, v.OverCapLAK = new(l.Full), new(l.Final), new(l.Held), new(l.OverCap())
	}
	return v
}

// Public is the app route.
type Public struct {
	Months Months
	Log    *slog.Logger
}

// Month is GET /api/v1/creator-cash/months/{month}: the caller's own month.
func (h Public) Month(w http.ResponseWriter, r *http.Request) {
	m, err := creatorcash.ParseMonth(chi.URLParam(r, "month"))
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	v, err := creatorMonth(r.Context(), h.Months, auth.UserID(r.Context()), m)
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, v, "Creator cash month retrieved successfully")
}

// creatorMonth: a creator without a counted day has no line, so its post-close amounts stay null.
func creatorMonth(ctx context.Context, ms Months, userID string, m time.Time) (monthView, error) {
	cm, err := ms.Creator(ctx, userID, m)
	return month(cm), err
}

// Staff is the staff routes.
type Staff struct {
	Months Months
	Log    *slog.Logger
}

type runView struct {
	Month         string    `json:"month"`
	BudgetLAK     int64     `json:"budget_lak"`
	CapLAK        int64     `json:"cap_lak"`
	ReelRateLAK   string    `json:"reel_rate_lak"`
	ReelFloorLAK  string    `json:"reel_floor_lak"`
	PhotoRateLAK  string    `json:"photo_rate_lak"`
	PhotoFloorLAK string    `json:"photo_floor_lak"`
	FloorRatioNum int64     `json:"floor_ratio_num"`
	FloorRatioDen int64     `json:"floor_ratio_den"`
	FactorNum     int64     `json:"factor_num"`
	FactorDen     int64     `json:"factor_den"`
	FullLAK       int64     `json:"full_lak"`
	CappedLAK     int64     `json:"capped_lak"`
	CutLAK        int64     `json:"cut_lak"`
	HeldLAK       int64     `json:"held_lak"`
	FinalLAK      int64     `json:"final_lak"`
	StartedAt     time.Time `json:"started_at"`
	FinishedAt    time.Time `json:"finished_at"`
}

type lineView struct {
	UserID        string `json:"user_id"`
	FullLAK       int64  `json:"full_lak"`
	CappedLAK     int64  `json:"capped_lak"`
	CutLAK        int64  `json:"cut_lak"`
	HeldLAK       int64  `json:"held_lak"`
	FinalLAK      int64  `json:"final_lak"`
	EstimateLAK   int64  `json:"estimate_lak"`
	MonthCloseLAK int64  `json:"month_close_lak"`
	EntryID       int64  `json:"month_close_entry_id"`
}

type closeView struct {
	runView
	Lines []lineView `json:"lines"`
}

// holdView: request_* is the hold's live request (the approved one, or a pending one), absent when none.
type holdView struct {
	ID            int64     `json:"id"`
	Month         string    `json:"month"`
	UserID        string    `json:"user_id"`
	AmountLAK     int64     `json:"amount_lak"`
	State         string    `json:"state"`
	CreatedAt     time.Time `json:"created_at"`
	RequestID     string    `json:"request_id,omitempty"`
	RequestStatus string    `json:"request_status,omitempty"`
	RequestKind   string    `json:"request_kind,omitempty"`
}

type creatorView struct {
	UserID string `json:"user_id"`
	monthView
	Holds []holdView `json:"holds"`
}

func runOf(r creatorcash.Run) runView {
	return runView{Month: r.Month.Format("2006-01"), BudgetLAK: r.Budget, CapLAK: r.Cap, ReelRateLAK: r.Reel.String(),
		ReelFloorLAK: r.ReelFloor.String(), PhotoRateLAK: r.Photo.String(), PhotoFloorLAK: r.PhotoFloor.String(),
		FloorRatioNum: r.FloorNum, FloorRatioDen: r.FloorDen, FactorNum: r.FactorNum, FactorDen: r.FactorDen, FullLAK: r.Full,
		CappedLAK: r.Capped, CutLAK: r.Cut, HeldLAK: r.Held, FinalLAK: r.Final, StartedAt: r.StartedAt, FinishedAt: r.FinishedAt}
}

// holdsOf shows the holds in state, every hold when state is empty.
func holdsOf(hs []creatorcash.Hold, state string) []holdView {
	out := make([]holdView, 0, len(hs))
	for _, h := range hs {
		v := holdView{ID: h.ID, Month: h.Month.Format("2006-01"), UserID: h.UserID, AmountLAK: h.AmountLAK, State: HoldOpen, CreatedAt: h.CreatedAt,
			RequestID: h.RequestID, RequestStatus: h.RequestStatus, RequestKind: h.RequestKind}
		if h.Decided() {
			v.State = HoldDecided
		}
		if state == "" || v.State == state {
			out = append(out, v)
		}
	}
	return out
}

// Closes is GET /api/v1/admin/creator-cash/closes (bp.report): every run row, newest first.
func (h Staff) Closes(w http.ResponseWriter, r *http.Request) {
	runs, err := h.Months.Closes(r.Context())
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	out := make([]runView, 0, len(runs))
	for _, run := range runs {
		out = append(out, runOf(run))
	}
	httpx.WriteSuccess(w, r, http.StatusOK, out, "Creator cash closes retrieved successfully")
}

// Close is GET /api/v1/admin/creator-cash/closes/{month} (bp.report): the run row and its lines.
func (h Staff) Close(w http.ResponseWriter, r *http.Request) {
	m, err := creatorcash.ParseMonth(chi.URLParam(r, "month"))
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	run, lines, ok, err := h.Months.Close(r.Context(), m)
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	if !ok {
		httpx.Fail(w, r, h.Log, apperr.New(apperr.NotFound, "NOT_FOUND", "Month not closed"))
		return
	}
	v := closeView{runView: runOf(run), Lines: make([]lineView, 0, len(lines))}
	for _, l := range lines {
		v.Lines = append(v.Lines, lineView{UserID: l.UserID, FullLAK: l.Full, CappedLAK: l.Capped, CutLAK: l.Cut, HeldLAK: l.Held,
			FinalLAK: l.Final, EstimateLAK: l.Estimate, MonthCloseLAK: l.MonthClose(), EntryID: l.EntryID})
	}
	httpx.WriteSuccess(w, r, http.StatusOK, v, "Creator cash close retrieved successfully")
}

// Creator is GET /api/v1/admin/creator-cash/creators/{user_id}?month=YYYY-MM (bp.read): the app's
// month view of one creator plus their holds.
func (h Staff) Creator(w http.ResponseWriter, r *http.Request) {
	// chi hands over the raw path segment when the client escaped it (RawPath).
	userID, err := url.PathUnescape(chi.URLParam(r, "user_id"))
	if err != nil || userID == "" {
		httpx.Fail(w, r, h.Log, apperr.Validation("user_id is not a valid path segment"))
		return
	}
	m, err := creatorcash.ParseMonth(r.URL.Query().Get("month"))
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	mv, err := creatorMonth(r.Context(), h.Months, userID, m)
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	holds, err := h.Months.Holds(r.Context(), userID)
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, creatorView{UserID: userID, monthView: mv, Holds: holdsOf(holds, "")}, "Creator cash retrieved successfully")
}

// Holds is GET /api/v1/admin/creator-cash/holds?state=open|decided (bp.report).
func (h Staff) Holds(w http.ResponseWriter, r *http.Request) {
	state := r.URL.Query().Get("state")
	if state != "" && state != HoldOpen && state != HoldDecided {
		httpx.Fail(w, r, h.Log, apperr.Validation("state must be open or decided"))
		return
	}
	holds, err := h.Months.Holds(r.Context(), "")
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, holdsOf(holds, state), "Creator cash holds retrieved successfully")
}
