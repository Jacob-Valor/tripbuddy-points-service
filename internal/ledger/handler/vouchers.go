package handler

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/auth"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
)

// Vouchers is what the app's voucher routes need from ledger.Vouchers (intent 0034).
type Vouchers interface {
	Issue(ctx context.Context, r ledger.IssueRequest) (ledger.IssueResult, error)
	UserVouchers(ctx context.Context, userID string, before int64, limit int) ([]ledger.Voucher, error)
	Cancel(ctx context.Context, userID string, voucherID int64) (ledger.Voucher, error)
	Redeem(ctx context.Context, r ledger.RedeemRequest) (ledger.RedeemResult, error)
}

// History is the user's own entries, for the app's wallet history and "pending until" dates.
type History interface {
	UserEntries(ctx context.Context, userID string, before int64, limit int) ([]ledger.FeedEntry, error)
}

// UserRoutes serves the routes behind auth.RequireUser that act on the token's own user.
type UserRoutes struct {
	Vouchers Vouchers
	History  History
	Log      *slog.Logger
}

type issueBody struct {
	RequestID string `json:"request_id"`
	RewardID  string `json:"reward_id"`
	DeviceID  string `json:"device_id"`
}

// PostVoucher issues a voucher for the signed-in user: 201 when new, 200 when request_id had
// already issued it (a retry).
func (h UserRoutes) PostVoucher(w http.ResponseWriter, r *http.Request) {
	var b issueBody
	if !httpx.Decode(w, r, h.Log, &b) {
		return
	}
	res, err := h.Vouchers.Issue(r.Context(), ledger.IssueRequest{
		UserID: auth.UserID(r.Context()), RequestID: b.RequestID, RewardID: b.RewardID, DeviceID: b.DeviceID,
	})
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	if res.Duplicate {
		httpx.WriteSuccess(w, r, http.StatusOK, res.Voucher, "Voucher already issued")
		return
	}
	httpx.WriteSuccess(w, r, http.StatusCreated, res.Voucher, "Voucher issued")
}

type voucherPage struct {
	Vouchers   []ledger.Voucher `json:"vouchers"`
	NextBefore int64            `json:"next_before,omitempty"`
}

const voucherPageSize = ledger.DefaultEntriesLimit

// GetVouchers lists the signed-in user's vouchers newest first, one page per call.
func (h UserRoutes) GetVouchers(w http.ResponseWriter, r *http.Request) {
	before, ok := beforeParam(w, r, h.Log)
	if !ok {
		return
	}
	vs, err := h.Vouchers.UserVouchers(r.Context(), auth.UserID(r.Context()), before, voucherPageSize+1)
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	page := voucherPage{Vouchers: vs}
	if len(vs) > voucherPageSize {
		page.Vouchers = vs[:voucherPageSize]
		page.NextBefore = page.Vouchers[voucherPageSize-1].ID
	}
	if page.Vouchers == nil {
		page.Vouchers = []ledger.Voucher{}
	}
	httpx.WriteSuccess(w, r, http.StatusOK, page, "Vouchers retrieved successfully")
}

// PostCancel cancels one of the signed-in user's vouchers within the cancel window.
func (h UserRoutes) PostCancel(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "voucherID"), 10, 64)
	if err != nil || id <= 0 {
		httpx.Fail(w, r, h.Log, apperr.New(apperr.NotFound, ledger.CodeVoucherNotFound, "No voucher of yours has this id"))
		return
	}
	v, err := h.Vouchers.Cancel(r.Context(), auth.UserID(r.Context()), id)
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, v, "Voucher cancelled")
}

type redeemBody struct {
	ScanID        string     `json:"scan_id"`
	VendorID      string     `json:"vendor_id"`
	Code          string     `json:"code"`
	BillAmountLAK int64      `json:"bill_amount_lak"`
	ScannedAt     *time.Time `json:"scanned_at"`
	DeviceID      string     `json:"device_id"`
}

// PostRedeem is vendor mode's scan: the token's user is the staff member; whether they may redeem
// at vendor_id is read from the staff list the backend sends (Spec §4.1), never from the token.
// Every business answer is 200 with scan.result; the vendor app branches on it.
func (h UserRoutes) PostRedeem(w http.ResponseWriter, r *http.Request) {
	var b redeemBody
	if !httpx.Decode(w, r, h.Log, &b) {
		return
	}
	res, err := h.Vouchers.Redeem(r.Context(), ledger.RedeemRequest{
		ScanID: b.ScanID, VendorID: b.VendorID, StaffUserID: auth.UserID(r.Context()), Code: b.Code,
		BillAmountLAK: b.BillAmountLAK, ScannedAt: b.ScannedAt, DeviceID: b.DeviceID,
	})
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	h.Log.InfoContext(r.Context(), "voucher scan",
		slog.String("request_id", httpx.RequestID(r.Context())), slog.String("scan_id", res.Scan.ScanID),
		slog.String("vendor_id", res.Scan.VendorID), slog.String("result", res.Scan.Result), slog.Bool("duplicate", res.Duplicate))
	httpx.WriteSuccess(w, r, http.StatusOK, res, "Scan answered")
}

type historyPage struct {
	Entries    []ledger.FeedEntry `json:"entries"`
	NextBefore int64              `json:"next_before,omitempty"`
}

// GetHistory is the signed-in user's own ledger entries newest first; spendable_after on an earn
// or refund is its "pending until" date (Spec §1.2).
func (h UserRoutes) GetHistory(w http.ResponseWriter, r *http.Request) {
	before, ok := beforeParam(w, r, h.Log)
	if !ok {
		return
	}
	es, err := h.History.UserEntries(r.Context(), auth.UserID(r.Context()), before, walletPageSize+1)
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	page := historyPage{Entries: es}
	if len(es) > walletPageSize {
		page.Entries = es[:walletPageSize]
		page.NextBefore = page.Entries[walletPageSize-1].ID
	}
	if page.Entries == nil {
		page.Entries = []ledger.FeedEntry{}
	}
	httpx.WriteSuccess(w, r, http.StatusOK, page, "History retrieved successfully")
}

func beforeParam(w http.ResponseWriter, r *http.Request, log *slog.Logger) (int64, bool) {
	v := r.URL.Query().Get("before")
	if v == "" {
		return 0, true
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < 0 {
		httpx.Fail(w, r, log, apperr.Validation("before must be an id"))
		return 0, false
	}
	return n, true
}
